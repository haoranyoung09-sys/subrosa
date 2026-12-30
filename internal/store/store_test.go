package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"subrosa/internal/store"
)

type storeHarness struct {
	name        string
	store       store.Store
	advanceTime func(d time.Duration)
	assertNoMsg func(t *testing.T, roomID, msgID string)
	cleanup     func()
}

func newMemoryHarness(t *testing.T) *storeHarness {
	t.Helper()
	var mu sync.Mutex
	cur := time.Now()
	nowFn := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
	ms := store.NewMemoryStoreWithClock(nowFn, 0)
	return &storeHarness{
		name:  "MemoryStore",
		store: ms,
		advanceTime: func(d time.Duration) {
			mu.Lock()
			cur = cur.Add(d)
			mu.Unlock()
			ms.SweepExpired()
		},
		assertNoMsg: func(t *testing.T, roomID, msgID string) {
			t.Helper()
			if ms.MessageExistsForTest(roomID, msgID) {
				t.Fatalf("expected message %s in room %s to be physically deleted from MemoryStore", msgID, roomID)
			}
		},
		cleanup: func() { _ = ms.Close() },
	}
}

func newRedisHarness(t *testing.T) *storeHarness {
	t.Helper()
	mr := miniredis.RunT(t)
	cli := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	rs := store.NewRedisStoreWithClient(cli)
	return &storeHarness{
		name:  "RedisStore(miniredis)",
		store: rs,
		advanceTime: func(d time.Duration) {
			mr.FastForward(d)
		},
		assertNoMsg: func(t *testing.T, roomID, msgID string) {
			t.Helper()
			msgKey := "sb:msg:" + roomID + ":" + msgID
			mrdKey := "sb:mrd:" + roomID + ":" + msgID
			if mr.Exists(msgKey) {
				t.Fatalf("expected redis key %s to be physically deleted", msgKey)
			}
			if mr.Exists(mrdKey) {
				t.Fatalf("expected redis readers key %s to be physically deleted", mrdKey)
			}
		},
		cleanup: func() {
			_ = rs.Close()
			_ = cli.Close()
		},
	}
}

func runForBothStores(t *testing.T, fn func(t *testing.T, h *storeHarness)) {
	for _, factory := range []func(*testing.T) *storeHarness{newMemoryHarness, newRedisHarness} {
		h := factory(t)
		t.Run(h.name, func(t *testing.T) {
			defer h.cleanup()
			fn(t, h)
		})
	}
}

func makeTestRoom(id string, mode store.RoomMode, ttl time.Duration) *store.Room {
	authSalt := []byte("0123456789abcdef")
	ownerSalt := []byte("fedcba9876543210")
	now := time.Now()
	return &store.Room{
		ID:         id,
		Mode:       mode,
		MaxMembers: 5,
		OfflineTTL: ttl,
		AuthSalt:   authSalt,
		AuthHash:   store.HashVerifier(authSalt, "valid-auth-proof-0123456789abcdef"),
		OwnerSalt:  ownerSalt,
		OwnerHash:  store.HashVerifier(ownerSalt, "valid-owner-token-0123456789abcdef"),
		CreatedAt:  now,
		ExpiresAt:  now.Add(ttl),
	}
}

func TestStoreRoomLifecycleAndVerifiers(t *testing.T) {
	runForBothStores(t, func(t *testing.T, h *storeHarness) {
		ctx := context.Background()
		room := makeTestRoom("room_lifecycle_1234", store.ModeOfflineMailbox, time.Hour)

		if err := h.store.CreateRoom(ctx, room); err != nil {
			t.Fatalf("CreateRoom failed: %v", err)
		}

		got, err := h.store.GetRoom(ctx, room.ID)
		if err != nil {
			t.Fatalf("GetRoom failed: %v", err)
		}
		if got.Mode != store.ModeOfflineMailbox || got.MaxMembers != 5 {
			t.Fatalf("unexpected room fields: %+v", got)
		}
		if !got.VerifyAuthProof("valid-auth-proof-0123456789abcdef") {
			t.Fatalf("expected valid authProof to verify")
		}
		if got.VerifyAuthProof("wrong-auth-proof") {
			t.Fatalf("expected wrong authProof to fail")
		}
		if !got.VerifyOwnerToken("valid-owner-token-0123456789abcdef") {
			t.Fatalf("expected valid ownerToken to verify")
		}
		if got.VerifyOwnerToken("wrong-owner-token") {
			t.Fatalf("expected wrong ownerToken to fail")
		}

		// Destroy wipes room
		if err := h.store.DestroyRoom(ctx, room.ID); err != nil {
			t.Fatalf("DestroyRoom failed: %v", err)
		}
		if _, err := h.store.GetRoom(ctx, room.ID); !errors.Is(err, store.ErrRoomNotFound) {
			t.Fatalf("expected ErrRoomNotFound after destroy, got %v", err)
		}
	})
}

func TestStoreTwoPhaseUnsealAtomicBurnAndNoRepeatRead(t *testing.T) {
	runForBothStores(t, func(t *testing.T, h *storeHarness) {
		ctx := context.Background()
		room := makeTestRoom("room_unseal_123456", store.ModeOfflineMailbox, time.Hour)
		if err := h.store.CreateRoom(ctx, room); err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}

		now := time.Now()
		msg := &store.Message{
			ID:              "msg_0000000000000001",
			RoomID:          room.ID,
			SenderSessionID: "sess-alice",
			Kind:            store.KindText,
			Salt:            "salt-b64",
			IV:              "iv-b64",
			Ciphertext:      "ciphertext-secret-b64",
			TotalReads:      2,
			RemainingReads:  2,
			CreatedAt:       now,
			ExpiresAt:       now.Add(time.Hour),
		}
		if err := h.store.SaveMessage(ctx, msg); err != nil {
			t.Fatalf("SaveMessage: %v", err)
		}

		// Duplicate message ID rejected
		if err := h.store.SaveMessage(ctx, msg); !errors.Is(err, store.ErrDuplicateMessageID) {
			t.Fatalf("expected ErrDuplicateMessageID, got %v", err)
		}

		// Envelopes list exposes metadata only
		envs, err := h.store.ListEnvelopes(ctx, room.ID)
		if err != nil || len(envs) != 1 {
			t.Fatalf("ListEnvelopes: len=%d err=%v", len(envs), err)
		}
		if envs[0].RemainingReads != 2 || envs[0].TotalReads != 2 || envs[0].Kind != store.KindText {
			t.Fatalf("unexpected envelope: %+v", envs[0])
		}

		// Sender cannot unseal own message
		if _, err := h.store.UnsealMessage(ctx, room.ID, msg.ID, "sess-alice"); !errors.Is(err, store.ErrSenderCannotRead) {
			t.Fatalf("expected ErrSenderCannotRead, got %v", err)
		}

		// First peer (Bob) unseals -> remaining drops 2 -> 1, not burned yet
		res1, err := h.store.UnsealMessage(ctx, room.ID, msg.ID, "sess-bob")
		if err != nil {
			t.Fatalf("Bob unseal failed: %v", err)
		}
		if res1.Ciphertext != "ciphertext-secret-b64" || res1.RemainingReads != 1 || res1.Burned {
			t.Fatalf("unexpected res1: %+v", res1)
		}

		// Bob cannot unseal same message twice
		if _, err := h.store.UnsealMessage(ctx, room.ID, msg.ID, "sess-bob"); !errors.Is(err, store.ErrAlreadyRead) {
			t.Fatalf("expected ErrAlreadyRead for Bob's second attempt, got %v", err)
		}

		// Second peer (Charlie) unseals -> remaining drops 1 -> 0, burned == true & physically deleted!
		res2, err := h.store.UnsealMessage(ctx, room.ID, msg.ID, "sess-charlie")
		if err != nil {
			t.Fatalf("Charlie unseal failed: %v", err)
		}
		if res2.Ciphertext != "ciphertext-secret-b64" || res2.RemainingReads != 0 || !res2.Burned {
			t.Fatalf("unexpected res2: %+v", res2)
		}

		// White-box verification: physically deleted from MemoryStore / Redis!
		h.assertNoMsg(t, room.ID, msg.ID)

		// Any further reader gets ErrMessageNotFound
		if _, err := h.store.UnsealMessage(ctx, room.ID, msg.ID, "sess-dave"); !errors.Is(err, store.ErrMessageNotFound) {
			t.Fatalf("expected ErrMessageNotFound after burn, got %v", err)
		}
		envsAfter, err := h.store.ListEnvelopes(ctx, room.ID)
		if err != nil || len(envsAfter) != 0 {
			t.Fatalf("expected 0 envelopes after burn, got %d (err=%v)", len(envsAfter), err)
		}
	})
}

func TestStoreConcurrentUnsealSingleWinner(t *testing.T) {
	runForBothStores(t, func(t *testing.T, h *storeHarness) {
		ctx := context.Background()
		room := makeTestRoom("room_race_12345678", store.ModeOnlineOnly, time.Hour)
		if err := h.store.CreateRoom(ctx, room); err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		now := time.Now()
		msg := &store.Message{
			ID:              "msg_race_00000000001",
			RoomID:          room.ID,
			SenderSessionID: "sess-sender",
			Kind:            store.KindText,
			Salt:            "s",
			IV:              "i",
			Ciphertext:      "only-once-secret",
			TotalReads:      1,
			RemainingReads:  1,
			CreatedAt:       now,
			ExpiresAt:       now.Add(time.Hour),
		}
		if err := h.store.SaveMessage(ctx, msg); err != nil {
			t.Fatalf("SaveMessage: %v", err)
		}

		const workers = 16
		var winners atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				res, err := h.store.UnsealMessage(ctx, room.ID, msg.ID, fmt.Sprintf("reader-%d", idx))
				if err == nil && res != nil && res.Burned {
					winners.Add(1)
				}
			}(i)
		}
		close(start)
		wg.Wait()

		if winners.Load() != 1 {
			t.Fatalf("expected exactly 1 winner for read-once message, got %d", winners.Load())
		}
		h.assertNoMsg(t, room.ID, msg.ID)
	})
}

func TestStoreTTLExpiration(t *testing.T) {
	runForBothStores(t, func(t *testing.T, h *storeHarness) {
		ctx := context.Background()
		room := makeTestRoom("room_ttl_123456789", store.ModeOfflineMailbox, 2*time.Hour)
		if err := h.store.CreateRoom(ctx, room); err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		now := time.Now()
		msg := &store.Message{
			ID:              "msg_ttl_000000000001",
			RoomID:          room.ID,
			SenderSessionID: "sess-a",
			Kind:            store.KindImage,
			Salt:            "s",
			IV:              "i",
			Ciphertext:      "img-ct",
			TotalReads:      1,
			RemainingReads:  1,
			CreatedAt:       now,
			ExpiresAt:       now.Add(1 * time.Hour),
		}
		if err := h.store.SaveMessage(ctx, msg); err != nil {
			t.Fatalf("SaveMessage: %v", err)
		}

		// Advance 61 minutes -> message expires, room still alive
		h.advanceTime(61 * time.Minute)
		if _, err := h.store.UnsealMessage(ctx, room.ID, msg.ID, "sess-b"); !errors.Is(err, store.ErrMessageNotFound) {
			t.Fatalf("expected ErrMessageNotFound after message TTL, got %v", err)
		}
		envs, err := h.store.ListEnvelopes(ctx, room.ID)
		if err != nil || len(envs) != 0 {
			t.Fatalf("expected 0 envelopes after TTL, got %d err=%v", len(envs), err)
		}

		// Advance another 61 minutes -> room expires
		h.advanceTime(61 * time.Minute)
		if _, err := h.store.GetRoom(ctx, room.ID); !errors.Is(err, store.ErrRoomNotFound) {
			t.Fatalf("expected ErrRoomNotFound after room TTL, got %v", err)
		}
	})
}

func TestStoreDestroyRoomWipesAllMessages(t *testing.T) {
	runForBothStores(t, func(t *testing.T, h *storeHarness) {
		ctx := context.Background()
		room := makeTestRoom("room_nuke_12345678", store.ModeOfflineMailbox, time.Hour)
		_ = h.store.CreateRoom(ctx, room)
		now := time.Now()
		for i := 0; i < 3; i++ {
			_ = h.store.SaveMessage(ctx, &store.Message{
				ID:              fmt.Sprintf("msg_nuke_0000000000%d", i),
				RoomID:          room.ID,
				SenderSessionID: "sess-a",
				Kind:            store.KindText,
				Salt:            "s",
				IV:              "i",
				Ciphertext:      "secret",
				TotalReads:      2,
				RemainingReads:  2,
				CreatedAt:       now,
				ExpiresAt:       now.Add(time.Hour),
			})
		}

		_ = h.store.SaveJoinTicket(ctx, &store.JoinTicket{
			Token:     "pending_ticket_before_nuke",
			RoomID:    room.ID,
			IsOwner:   false,
			ExpiresAt: now.Add(30 * time.Second),
		})

		if err := h.store.DestroyRoom(ctx, room.ID); err != nil {
			t.Fatalf("DestroyRoom: %v", err)
		}
		for i := 0; i < 3; i++ {
			h.assertNoMsg(t, room.ID, fmt.Sprintf("msg_nuke_0000000000%d", i))
		}
		if _, err := h.store.ConsumeJoinTicket(ctx, "pending_ticket_before_nuke", room.ID); !errors.Is(err, store.ErrTicketInvalid) {
			t.Fatalf("expected pending join ticket to be wiped on DestroyRoom, got %v", err)
		}
	})
}

func TestStoreJoinTicketSingleUse(t *testing.T) {
	runForBothStores(t, func(t *testing.T, h *storeHarness) {
		ctx := context.Background()
		tkt := &store.JoinTicket{
			Token:     "ticket_abc_0123456789",
			RoomID:    "room_tkt_123456789",
			IsOwner:   true,
			ExpiresAt: time.Now().Add(30 * time.Second),
		}
		if err := h.store.SaveJoinTicket(ctx, tkt); err != nil {
			t.Fatalf("SaveJoinTicket: %v", err)
		}

		// Wrong room fails and burns the ticket
		got, err := h.store.ConsumeJoinTicket(ctx, tkt.Token, tkt.RoomID)
		if err != nil || !got.IsOwner {
			t.Fatalf("first ConsumeJoinTicket failed: got=%+v err=%v", got, err)
		}

		// Replay fails
		if _, err := h.store.ConsumeJoinTicket(ctx, tkt.Token, tkt.RoomID); !errors.Is(err, store.ErrTicketInvalid) {
			t.Fatalf("expected ErrTicketInvalid on replay, got %v", err)
		}
	})
}

func TestStoreRateLimitFiveFailuresCooldown(t *testing.T) {
	runForBothStores(t, func(t *testing.T, h *storeHarness) {
		ctx := context.Background()
		key := "blind-hmac-key-1234"
		const maxF = 5
		cooldown := 5 * time.Minute

		for i := 1; i <= 4; i++ {
			st, err := h.store.RecordAuthFailure(ctx, key, maxF, cooldown)
			if err != nil {
				t.Fatalf("failure %d error: %v", i, err)
			}
			if st.Blocked {
				t.Fatalf("should not block on attempt %d", i)
			}
			if st.RemainingAttempts != maxF-i {
				t.Fatalf("attempt %d: want remaining=%d, got %d", i, maxF-i, st.RemainingAttempts)
			}
		}

		// 5th failure triggers cooldown block
		st5, err := h.store.RecordAuthFailure(ctx, key, maxF, cooldown)
		if err != nil {
			t.Fatalf("failure 5 error: %v", err)
		}
		if !st5.Blocked || st5.RetryAfter <= 0 {
			t.Fatalf("expected block on 5th failure, got %+v", st5)
		}

		// CheckRateLimit confirms blocked
		chk, err := h.store.CheckRateLimit(ctx, key, maxF)
		if err != nil || !chk.Blocked || chk.RetryAfter <= 0 {
			t.Fatalf("expected CheckRateLimit blocked, got %+v err=%v", chk, err)
		}

		// After cooldown passes, unblocked
		h.advanceTime(cooldown + time.Second)
		chk2, err := h.store.CheckRateLimit(ctx, key, maxF)
		if err != nil || chk2.Blocked {
			t.Fatalf("expected unblocked after cooldown, got %+v err=%v", chk2, err)
		}

		// Reset clears partial failures
		_, _ = h.store.RecordAuthFailure(ctx, key, maxF, cooldown)
		if err := h.store.ResetAuthFailures(ctx, key); err != nil {
			t.Fatalf("ResetAuthFailures: %v", err)
		}
		chk3, _ := h.store.CheckRateLimit(ctx, key, maxF)
		if chk3.Attempts != 0 || chk3.RemainingAttempts != maxF {
			t.Fatalf("expected reset attempts, got %+v", chk3)
		}
	})
}
