package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"

	"subrosa/internal/config"
	"subrosa/internal/hub"
	"subrosa/internal/server"
	"subrosa/internal/store"
)

type testEnv struct {
	name    string
	ts      *httptest.Server
	st      store.Store
	logBuf  *bytes.Buffer
	cleanup func()
}

func runServerSuite(t *testing.T, fn func(t *testing.T, env *testEnv)) {
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			cfg := config.Default()
			cfg.AuthCooldown = 2 * time.Minute
			var (
				st      store.Store
				cleanup func()
			)
			if backend == "memory" {
				cfg.StoreBackend = "memory"
				ms := store.NewMemoryStore()
				st = ms
				cleanup = func() { _ = ms.Close() }
			} else {
				cfg.StoreBackend = "redis"
				mr := miniredis.RunT(t)
				cli := redis.NewClient(&redis.Options{Addr: mr.Addr()})
				rs := store.NewRedisStoreWithClient(cli)
				st = rs
				cleanup = func() {
					_ = rs.Close()
					_ = cli.Close()
				}
			}

			logBuf := &bytes.Buffer{}
			srv := server.New(cfg, st, server.Options{LogOut: logBuf})
			ts := httptest.NewServer(srv.Handler())
			defer func() {
				ts.Close()
				cleanup()
			}()

			fn(t, &testEnv{
				name:    backend,
				ts:      ts,
				st:      st,
				logBuf:  logBuf,
				cleanup: cleanup,
			})
		})
	}
}

func postJSON(t *testing.T, url string, body any) (*http.Response, map[string]any) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	_ = resp.Body.Close()
	return resp, out
}

func createRoom(t *testing.T, baseURL, mode string, maxMembers int, offlineTTLSec int64, authProof, ownerToken string) string {
	t.Helper()
	resp, out := postJSON(t, baseURL+"/api/rooms", map[string]any{
		"mode":          mode,
		"maxMembers":    maxMembers,
		"offlineTtlSec": offlineTTLSec,
		"authProof":     authProof,
		"ownerToken":    ownerToken,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create room status=%d body=%v", resp.StatusCode, out)
	}
	return out["roomId"].(string)
}

func joinAndDialWS(t *testing.T, baseURL, roomID, authProof, ownerToken string) (*websocket.Conn, hub.ServerFrame) {
	t.Helper()
	resp, out := postJSON(t, baseURL+"/api/rooms/"+roomID+"/join", map[string]any{
		"authProof":  authProof,
		"ownerToken": ownerToken,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("join room failed status=%d body=%v", resp.StatusCode, out)
	}
	ticket := out["ticket"].(string)

	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws/" + roomID
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	if err := conn.WriteJSON(hub.ClientFrame{Type: "auth", Ticket: ticket}); err != nil {
		t.Fatalf("send auth frame: %v", err)
	}
	var state hub.ServerFrame
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := conn.ReadJSON(&state); err != nil {
		t.Fatalf("read room_state: %v", err)
	}
	if state.Type != "room_state" {
		t.Fatalf("expected room_state, got %+v", state)
	}
	return conn, state
}

func readFrameOfType(t *testing.T, conn *websocket.Conn, wantType string) hub.ServerFrame {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_ = conn.SetReadDeadline(deadline)
		var f hub.ServerFrame
		if err := conn.ReadJSON(&f); err != nil {
			t.Fatalf("waiting for %q: read error: %v", wantType, err)
		}
		if f.Type == wantType {
			return f
		}
	}
}

func TestSecurityHeadersAndRateLimitFiveFailures(t *testing.T) {
	runServerSuite(t, func(t *testing.T, env *testEnv) {
		authProof := "proof_secret_0123456789abcdef0123456789"
		ownerTok := "owner_secret_0123456789abcdef0123456789"
		roomID := createRoom(t, env.ts.URL, "online_only", 2, 0, authProof, ownerTok)

		// Verify strict privacy headers on API response
		metaResp, err := http.Get(env.ts.URL + "/api/rooms/" + roomID + "/meta")
		if err != nil {
			t.Fatalf("GET meta: %v", err)
		}
		_ = metaResp.Body.Close()
		if got := metaResp.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("Referrer-Policy=%q", got)
		}
		if !strings.Contains(metaResp.Header.Get("Cache-Control"), "no-store") {
			t.Fatalf("Cache-Control=%q", metaResp.Header.Get("Cache-Control"))
		}
		if metaResp.Header.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("X-Frame-Options=%q", metaResp.Header.Get("X-Frame-Options"))
		}

		// 4 wrong passwords -> 401 with remaining count
		for i := 1; i <= 4; i++ {
			resp, out := postJSON(t, env.ts.URL+"/api/rooms/"+roomID+"/join", map[string]any{
				"authProof": "wrong_proof_0123456789abcdef0123456789",
			})
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("attempt %d: want 401, got %d (%v)", i, resp.StatusCode, out)
			}
			if int(out["attemptsRemaining"].(float64)) != 5-i {
				t.Fatalf("attempt %d: unexpected attemptsRemaining=%v", i, out["attemptsRemaining"])
			}
		}

		// 5th wrong password -> 429 Too Many Requests with retryAfterSec
		resp5, out5 := postJSON(t, env.ts.URL+"/api/rooms/"+roomID+"/join", map[string]any{
			"authProof": "wrong_proof_0123456789abcdef0123456789",
		})
		if resp5.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("5th failure: want 429, got %d (%v)", resp5.StatusCode, out5)
		}
		if resp5.Header.Get("Retry-After") == "" || out5["retryAfterSec"].(float64) < 1 {
			t.Fatalf("missing retryAfter info: hdr=%q body=%v", resp5.Header.Get("Retry-After"), out5)
		}

		// Even with CORRECT password while cooled down, still 429!
		resp6, _ := postJSON(t, env.ts.URL+"/api/rooms/"+roomID+"/join", map[string]any{
			"authProof": authProof,
		})
		if resp6.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("during cooldown with correct password: want 429, got %d", resp6.StatusCode)
		}
	})
}

func TestOnlineOnlyModeKMinusOneCapacityAndPurgeOnEmpty(t *testing.T) {
	runServerSuite(t, func(t *testing.T, env *testEnv) {
		authProof := "proof_online_0123456789abcdef0123456789"
		ownerTok := "owner_online_0123456789abcdef0123456789"
		// MaxMembers = 3
		roomID := createRoom(t, env.ts.URL, "online_only", 3, 0, authProof, ownerTok)

		// Alice joins alone (k=1)
		alice, stA := joinAndDialWS(t, env.ts.URL, roomID, authProof, ownerTok)
		defer alice.Close()
		if !stA.IsOwner || stA.OnlineCount != 1 {
			t.Fatalf("unexpected Alice state: %+v", stA)
		}

		// Sending when alone in online_only mode MUST fail with need_peer_online
		_ = alice.WriteJSON(hub.ClientFrame{
			Type:       "send_message",
			MsgID:      "msg_alone_0000000001",
			Kind:       store.KindText,
			Salt:       "s",
			IV:         "i",
			Ciphertext: "should-fail",
		})
		errFrame := readFrameOfType(t, alice, "error")
		if errFrame.Code != "need_peer_online" {
			t.Fatalf("expected need_peer_online, got %+v", errFrame)
		}

		// Bob and Charlie join (k=3 == MaxMembers)
		bob, _ := joinAndDialWS(t, env.ts.URL, roomID, authProof, "")
		defer bob.Close()
		charlie, stC := joinAndDialWS(t, env.ts.URL, roomID, authProof, "")
		defer charlie.Close()
		if stC.OnlineCount != 3 {
			t.Fatalf("expected onlineCount=3, got %d", stC.OnlineCount)
		}

		// 4th member Dave blocked by room capacity (409 room_full)
		respFull, outFull := postJSON(t, env.ts.URL+"/api/rooms/"+roomID+"/join", map[string]any{
			"authProof": authProof,
		})
		if respFull.StatusCode != http.StatusConflict || outFull["error"] != "room_full" {
			t.Fatalf("expected 409 room_full, got %d %v", respFull.StatusCode, outFull)
		}

		// Alice sends message while k=3 -> requiredReads MUST be k-1 = 2!
		_ = alice.WriteJSON(hub.ClientFrame{
			Type:       "send_message",
			MsgID:      "msg_group_0000000001",
			Kind:       store.KindText,
			Salt:       "salt-1",
			IV:         "iv-1",
			Ciphertext: "TOP_SECRET_CIPHERTEXT_PAYLOAD",
		})

		envA := readFrameOfType(t, alice, "envelope")
		envB := readFrameOfType(t, bob, "envelope")
		envC := readFrameOfType(t, charlie, "envelope")

		if !envA.Envelope.IsSelf || envB.Envelope.IsSelf || envC.Envelope.IsSelf {
			t.Fatalf("isSelf mismatch: A=%v B=%v C=%v", envA.Envelope.IsSelf, envB.Envelope.IsSelf, envC.Envelope.IsSelf)
		}
		if envB.Envelope.TotalReads != 2 || envB.Envelope.RemainingReads != 2 {
			t.Fatalf("expected k-1=2 reads, got total=%d rem=%d", envB.Envelope.TotalReads, envB.Envelope.RemainingReads)
		}
		// Envelope frame must NOT carry ciphertext!
		if envB.Ciphertext != "" {
			t.Fatalf("envelope leaked ciphertext!")
		}

		// Alice cannot unseal own message (error frame carries msgId)
		_ = alice.WriteJSON(hub.ClientFrame{Type: "unseal", MsgID: "msg_group_0000000001"})
		aliceErr := readFrameOfType(t, alice, "error")
		if aliceErr.Code != "sender_cannot_read" || aliceErr.MsgID != "msg_group_0000000001" {
			t.Fatalf("expected sender_cannot_read with msgId, got %+v", aliceErr)
		}

		// Bob unseals -> receives ciphertext once, remainingReads=1
		_ = bob.WriteJSON(hub.ClientFrame{Type: "unseal", MsgID: "msg_group_0000000001"})
		bobRes := readFrameOfType(t, bob, "unseal_result")
		if bobRes.Ciphertext != "TOP_SECRET_CIPHERTEXT_PAYLOAD" || bobRes.RemainingReads != 1 || bobRes.Burned {
			t.Fatalf("unexpected Bob unseal: %+v", bobRes)
		}
		updA := readFrameOfType(t, alice, "envelope_updated")
		if updA.RemainingReads != 1 {
			t.Fatalf("expected remaining=1 update, got %+v", updA)
		}

		// Bob tries to unseal a second time -> already_read with msgId
		_ = bob.WriteJSON(hub.ClientFrame{Type: "unseal", MsgID: "msg_group_0000000001"})
		bobErr := readFrameOfType(t, bob, "error")
		if bobErr.Code != "already_read" || bobErr.MsgID != "msg_group_0000000001" {
			t.Fatalf("expected already_read with msgId, got %+v", bobErr)
		}

		// Non-owner Bob cannot destroy room via WS even if guessing token
		_ = bob.WriteJSON(hub.ClientFrame{Type: "destroy_room", OwnerToken: ownerTok})
		bobDestroyErr := readFrameOfType(t, bob, "error")
		if bobDestroyErr.Code != "forbidden" {
			t.Fatalf("expected forbidden for non-owner ws destroy_room, got %+v", bobDestroyErr)
		}

		// Charlie unseals -> receives ciphertext once, burned=true!
		_ = charlie.WriteJSON(hub.ClientFrame{Type: "unseal", MsgID: "msg_group_0000000001"})
		charlieRes := readFrameOfType(t, charlie, "unseal_result")
		if charlieRes.Ciphertext != "TOP_SECRET_CIPHERTEXT_PAYLOAD" || !charlieRes.Burned || charlieRes.RemainingReads != 0 {
			t.Fatalf("unexpected Charlie unseal: %+v", charlieRes)
		}
		burnA := readFrameOfType(t, alice, "envelope_burned")
		if !burnA.Burned || burnA.RemainingReads != 0 {
			t.Fatalf("expected envelope_burned, got %+v", burnA)
		}

		// Close all members -> online_only room must be immediately purged!
		_ = alice.Close()
		_ = bob.Close()
		_ = charlie.Close()

		// Wait briefly for Leave handlers to execute
		deadline := time.Now().Add(2 * time.Second)
		purged := false
		for time.Now().Before(deadline) {
			resp, err := http.Get(env.ts.URL + "/api/rooms/" + roomID + "/meta")
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusNotFound {
					purged = true
					break
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
		if !purged {
			t.Fatalf("expected online_only room to be purged when last member left")
		}
	})
}

func TestOfflineMailboxFallbackOneReadAndOwnerDestroyAndZeroPIILogs(t *testing.T) {
	runServerSuite(t, func(t *testing.T, env *testEnv) {
		authProof := "proof_offline_0123456789abcdef012345678"
		ownerTok := "owner_offline_0123456789abcdef012345678"
		roomID := createRoom(t, env.ts.URL, "offline_mailbox", 2, 3600, authProof, ownerTok)

		// Alice connects alone (k=1) and sends an offline mailbox message -> fallback 1 read!
		alice, _ := joinAndDialWS(t, env.ts.URL, roomID, authProof, ownerTok)
		_ = alice.WriteJSON(hub.ClientFrame{
			Type:       "send_message",
			MsgID:      "msg_offline_00000001",
			Kind:       store.KindImage,
			Salt:       "off-salt",
			IV:         "off-iv",
			Ciphertext: "OFFLINE_SECRET_IMAGE_BLOB",
		})
		envA := readFrameOfType(t, alice, "envelope")
		if envA.Envelope.TotalReads != 1 || envA.Envelope.RemainingReads != 1 {
			t.Fatalf("expected offline k=1 fallback to 1 read, got %+v", envA.Envelope)
		}

		// Alice leaves completely!
		_ = alice.Close()
		time.Sleep(60 * time.Millisecond)

		// Room MUST still exist in offline_mailbox mode!
		metaResp, err := http.Get(env.ts.URL + "/api/rooms/" + roomID + "/meta")
		if err != nil || metaResp.StatusCode != http.StatusOK {
			t.Fatalf("offline room disappeared after Alice left: err=%v status=%d", err, metaResp.StatusCode)
		}
		_ = metaResp.Body.Close()

		// Bob arrives later -> sees sealed envelope in room_state, unseals once, message burns!
		bob, stB := joinAndDialWS(t, env.ts.URL, roomID, authProof, "")
		defer bob.Close()
		if len(stB.Envelopes) != 1 || stB.Envelopes[0].MsgID != "msg_offline_00000001" || stB.Envelopes[0].RemainingReads != 1 {
			t.Fatalf("Bob did not receive offline envelope: %+v", stB.Envelopes)
		}

		_ = bob.WriteJSON(hub.ClientFrame{Type: "unseal", MsgID: "msg_offline_00000001"})
		bobRes := readFrameOfType(t, bob, "unseal_result")
		if bobRes.Ciphertext != "OFFLINE_SECRET_IMAGE_BLOB" || !bobRes.Burned {
			t.Fatalf("unexpected Bob offline unseal: %+v", bobRes)
		}

		// Second unseal fails -> burned_or_not_found
		_ = bob.WriteJSON(hub.ClientFrame{Type: "unseal", MsgID: "msg_offline_00000001"})
		errF := readFrameOfType(t, bob, "error")
		if errF.Code != "burned_or_not_found" {
			t.Fatalf("expected burned_or_not_found, got %+v", errF)
		}

		// Wrong ownerToken rejected with 403
		badResp, _ := postJSON(t, env.ts.URL+"/api/rooms/"+roomID+"/destroy", map[string]any{
			"ownerToken": "wrong_owner_token_0123456789abcdef",
		})
		if badResp.StatusCode != http.StatusForbidden {
			t.Fatalf("wrong owner token: want 403, got %d", badResp.StatusCode)
		}

		// Owner one-click destroy clears everything & notifies Bob!
		okResp, outDestroy := postJSON(t, env.ts.URL+"/api/rooms/"+roomID+"/destroy", map[string]any{
			"ownerToken": ownerTok,
		})
		if okResp.StatusCode != http.StatusOK || outDestroy["destroyed"] != true {
			t.Fatalf("owner destroy failed: status=%d body=%v", okResp.StatusCode, outDestroy)
		}
		destroyedFrame := readFrameOfType(t, bob, "room_destroyed")
		if destroyedFrame.Reason != "owner_destroyed" {
			t.Fatalf("expected owner_destroyed notification, got %+v", destroyedFrame)
		}

		// Room is completely gone
		goneResp, _ := http.Get(env.ts.URL + "/api/rooms/" + roomID + "/meta")
		_ = goneResp.Body.Close()
		if goneResp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 after destroy, got %d", goneResp.StatusCode)
		}

		// Zero-PII log verification: no IP, roomID, msgID, ciphertext, or proofs in server logs!
		logs := env.logBuf.String()
		for _, sensitive := range []string{"127.0.0.1", roomID, "msg_offline_00000001", "OFFLINE_SECRET_IMAGE_BLOB", authProof, ownerTok} {
			if strings.Contains(logs, sensitive) {
				t.Fatalf("PII leaked into server logs (%q): %s", sensitive, logs)
			}
		}
	})
}

func TestStaticAssetExplicitMIMETypesAndSPAFallback(t *testing.T) {
	cfg := config.Default()
	ms := store.NewMemoryStore()
	defer ms.Close()

	staticFS := fstest.MapFS{
		"index.html":          {Data: []byte("<!doctype html><div id=\"root\"></div>")},
		"assets/app-1234.js":  {Data: []byte("export const ok = true;")},
		"assets/app-1234.css": {Data: []byte("body{color:#fff}")},
	}
	srv := server.New(cfg, ms, server.Options{StaticFS: staticFS})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// ES module .js MUST always be served as text/javascript (critical on Windows)
	jsResp, err := http.Get(ts.URL + "/assets/app-1234.js")
	if err != nil {
		t.Fatalf("GET js: %v", err)
	}
	_ = jsResp.Body.Close()
	if ct := jsResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("expected text/javascript for .js asset, got %q", ct)
	}

	// HEAD request succeeds without body
	headResp, err := http.Head(ts.URL + "/assets/app-1234.css")
	if err != nil {
		t.Fatalf("HEAD css: %v", err)
	}
	_ = headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK || !strings.HasPrefix(headResp.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("unexpected HEAD css response: status=%d ct=%q", headResp.StatusCode, headResp.Header.Get("Content-Type"))
	}

	// SPA route /r/{roomId} falls back to index.html
	spaResp, err := http.Get(ts.URL + "/r/room_spa_fallback_1234")
	if err != nil {
		t.Fatalf("GET spa route: %v", err)
	}
	_ = spaResp.Body.Close()
	if spaResp.StatusCode != http.StatusOK || !strings.HasPrefix(spaResp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("unexpected SPA fallback: status=%d ct=%q", spaResp.StatusCode, spaResp.Header.Get("Content-Type"))
	}
}

func TestWebSocketDestroyRateLimitConcurrentUnsealLargePayloadAndOrigin(t *testing.T) {
	runServerSuite(t, func(t *testing.T, env *testEnv) {
		authProof := "proof_ws_edge_0123456789abcdef01234567"
		ownerTok := "owner_ws_edge_0123456789abcdef01234567"
		roomID := createRoom(t, env.ts.URL, "offline_mailbox", 6, 3600, authProof, ownerTok)

		// 1. Cross-origin & null-origin WebSocket upgrades MUST be rejected.
		wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/ws/" + roomID
		for _, badOrigin := range []string{"https://evil.example.com", "null"} {
			hdr := http.Header{"Origin": []string{badOrigin}}
			_, resp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
			if err == nil {
				t.Fatalf("expected WS dial with Origin=%q to be rejected", badOrigin)
			}
			if resp != nil && resp.StatusCode != http.StatusForbidden {
				t.Fatalf("expected 403 for Origin=%q, got %d", badOrigin, resp.StatusCode)
			}
		}

		// 2. Owner connects alone and sends a max-bucket (~2.68 MiB base64) image payload over WS.
		alice, _ := joinAndDialWS(t, env.ts.URL, roomID, authProof, ownerTok)
		defer alice.Close()

		largeCiphertext := strings.Repeat("A", 2_807_148)
		if err := alice.WriteJSON(hub.ClientFrame{
			Type:       "send_message",
			MsgID:      "msg_large_img_0000001",
			Kind:       store.KindImage,
			Salt:       "0123456789abcdef01234567",
			IV:         "0123456789abcdef",
			Ciphertext: largeCiphertext,
		}); err != nil {
			t.Fatalf("write large image frame: %v", err)
		}
		envLarge := readFrameOfType(t, alice, "envelope")
		if envLarge.Envelope.TotalReads != 1 || envLarge.Envelope.RemainingReads != 1 {
			t.Fatalf("expected offline k=1 fallback 1 read for large image, got %+v", envLarge.Envelope)
		}

		// 3. 4 peers join concurrently and race to unseal the 1-read large image over live WebSockets.
		const numReaders = 4
		readers := make([]*websocket.Conn, numReaders)
		for i := 0; i < numReaders; i++ {
			c, _ := joinAndDialWS(t, env.ts.URL, roomID, authProof, "")
			defer c.Close()
			readers[i] = c
		}

		var winners atomic.Int32
		var losers atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < numReaders; i++ {
			wg.Add(1)
			go func(conn *websocket.Conn) {
				defer wg.Done()
				<-start
				_ = conn.WriteJSON(hub.ClientFrame{Type: "unseal", MsgID: "msg_large_img_0000001"})
				deadline := time.Now().Add(5 * time.Second)
				for {
					_ = conn.SetReadDeadline(deadline)
					var f hub.ServerFrame
					if err := conn.ReadJSON(&f); err != nil {
						return
					}
					if f.Type == "unseal_result" && f.MsgID == "msg_large_img_0000001" {
						if f.Ciphertext == largeCiphertext && f.Burned {
							winners.Add(1)
						}
						return
					}
					if f.Type == "error" && f.MsgID == "msg_large_img_0000001" && f.Code == "burned_or_not_found" {
						losers.Add(1)
						return
					}
				}
			}(readers[i])
		}
		close(start)
		wg.Wait()

		if winners.Load() != 1 || losers.Load() != numReaders-1 {
			t.Fatalf("concurrent WS unseal: want 1 winner & %d losers, got winners=%d losers=%d",
				numReaders-1, winners.Load(), losers.Load())
		}

		// 4. Owner WS destroy_room 5-failure rate limit: attempts 1-4 -> forbidden, 5th -> rate_limited!
		for i := 1; i <= 4; i++ {
			_ = alice.WriteJSON(hub.ClientFrame{
				Type:       "destroy_room",
				OwnerToken: "wrong_ws_owner_token_0123456789abcdef",
			})
			ef := readFrameOfType(t, alice, "error")
			if ef.Code != "forbidden" {
				t.Fatalf("ws destroy attempt %d: want forbidden, got %+v", i, ef)
			}
		}
		_ = alice.WriteJSON(hub.ClientFrame{
			Type:       "destroy_room",
			OwnerToken: "wrong_ws_owner_token_0123456789abcdef",
		})
		ef5 := readFrameOfType(t, alice, "error")
		if ef5.Code != "rate_limited" {
			t.Fatalf("ws destroy 5th failure: want rate_limited, got %+v", ef5)
		}

		// Even with real ownerToken while rate-limited, WS destroy_room MUST stay blocked!
		_ = alice.WriteJSON(hub.ClientFrame{
			Type:       "destroy_room",
			OwnerToken: ownerTok,
		})
		ef6 := readFrameOfType(t, alice, "error")
		if ef6.Code != "rate_limited" {
			t.Fatalf("ws destroy during cooldown with real token: want rate_limited, got %+v", ef6)
		}
	})
}
