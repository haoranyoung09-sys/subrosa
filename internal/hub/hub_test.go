package hub_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"subrosa/internal/hub"
	"subrosa/internal/store"
)

type hookStore struct {
	store.Store
	beforeSaveMessage func(ctx context.Context, msg *store.Message)
	beforeDestroyRoom func(ctx context.Context, roomID string)
}

func (s *hookStore) SaveMessage(ctx context.Context, msg *store.Message) error {
	if s.beforeSaveMessage != nil {
		s.beforeSaveMessage(ctx, msg)
	}
	return s.Store.SaveMessage(ctx, msg)
}

func (s *hookStore) DestroyRoom(ctx context.Context, roomID string) error {
	if s.beforeDestroyRoom != nil {
		s.beforeDestroyRoom(ctx, roomID)
	}
	return s.Store.DestroyRoom(ctx, roomID)
}

func newRoom(t *testing.T, st store.Store, id string, mode store.RoomMode, maxMembers int) *store.Room {
	t.Helper()
	now := time.Now()
	r := &store.Room{
		ID:         id,
		Mode:       mode,
		MaxMembers: maxMembers,
		OfflineTTL: time.Hour,
		AuthSalt:   []byte("0123456789abcdef"),
		AuthHash:   store.HashVerifier([]byte("0123456789abcdef"), "proof-0123456789abcdef0123456789abcdef"),
		OwnerSalt:  []byte("fedcba9876543210"),
		OwnerHash:  store.HashVerifier([]byte("fedcba9876543210"), "owner-0123456789abcdef0123456789abcdef"),
		CreatedAt:  now,
		ExpiresAt:  now.Add(time.Hour),
	}
	if err := st.CreateRoom(context.Background(), r); err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	return r
}

func TestHubSendMessageConcurrentJoinDoesNotDropEnvelope(t *testing.T) {
	ms := store.NewMemoryStore()
	defer ms.Close()

	enteredSave := make(chan struct{})
	resumeSave := make(chan struct{})
	hs := &hookStore{
		Store: ms,
		beforeSaveMessage: func(_ context.Context, _ *store.Message) {
			close(enteredSave)
			<-resumeSave
		},
	}

	h := hub.New(hs)
	room := newRoom(t, ms, "room_concurrent_send_01", store.ModeOfflineMailbox, 5)
	alice := hub.NewClient("sess-alice", room.ID, true, nil)
	if _, err := h.Join(context.Background(), room, alice); err != nil {
		t.Fatalf("Alice Join: %v", err)
	}

	sendErrCh := make(chan error, 1)
	go func() {
		sendErrCh <- h.SendMessage(context.Background(), alice, hub.ClientFrame{
			Type:       "send_message",
			MsgID:      "msg_concurrent_join_01",
			Kind:       store.KindText,
			Salt:       "salt1234",
			IV:         "iv123456",
			Ciphertext: "encrypted-payload",
		})
	}()

	// Pause Alice right before SaveMessage commits, then let Bob join & run ListEnvelopes.
	<-enteredSave
	bob := hub.NewClient("sess-bob", room.ID, false, nil)
	stateBob, err := h.Join(context.Background(), room, bob)
	if err != nil {
		t.Fatalf("Bob Join: %v", err)
	}
	if len(stateBob.Envelopes) != 0 {
		t.Fatalf("expected Bob ListEnvelopes before SaveMessage to be empty, got %d", len(stateBob.Envelopes))
	}

	// Resume Alice's SaveMessage; Bob MUST receive the broadcast envelope frame.
	close(resumeSave)
	if err := <-sendErrCh; err != nil {
		t.Fatalf("Alice SendMessage: %v", err)
	}

	select {
	case raw := <-bob.SendChan():
		var f hub.ServerFrame
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("unmarshal bob frame: %v", err)
		}
		if f.Type != "envelope" || f.Envelope == nil || f.Envelope.MsgID != "msg_concurrent_join_01" {
			t.Fatalf("expected envelope for concurrent joiner Bob, got %+v", f)
		}
		if f.Envelope.IsSelf {
			t.Fatalf("expected Bob envelope isSelf=false")
		}
	case <-time.After(time.Second):
		t.Fatalf("concurrent joiner Bob NEVER received envelope frame!")
	}
}

func TestHubOnlineOnlyLeaveJoinRacePreventsZombieRoom(t *testing.T) {
	ms := store.NewMemoryStore()
	defer ms.Close()

	enteredDestroy := make(chan struct{})
	resumeDestroy := make(chan struct{})
	hs := &hookStore{
		Store: ms,
		beforeDestroyRoom: func(_ context.Context, _ string) {
			close(enteredDestroy)
			<-resumeDestroy
		},
	}

	h := hub.New(hs)
	room := newRoom(t, ms, "room_leave_join_race_01", store.ModeOnlineOnly, 3)
	alice := hub.NewClient("sess-alice", room.ID, true, nil)
	if _, err := h.Join(context.Background(), room, alice); err != nil {
		t.Fatalf("Alice Join: %v", err)
	}

	leaveDone := make(chan struct{})
	go func() {
		defer close(leaveDone)
		h.Leave(context.Background(), alice)
	}()

	// While Alice is mid-DestroyRoom after leaving as last online_only member,
	// Bob tries to Join. Bob MUST be rejected with ErrRoomNotFound rather than
	// joining a room that is actively being destroyed.
	<-enteredDestroy
	bob := hub.NewClient("sess-bob", room.ID, false, nil)
	_, err := h.Join(context.Background(), room, bob)
	if !errors.Is(err, store.ErrRoomNotFound) {
		t.Fatalf("expected ErrRoomNotFound during concurrent online_only purge, got %v", err)
	}
	if h.OnlineCount(room.ID) != 0 {
		t.Fatalf("expected OnlineCount=0 while destroying, got %d", h.OnlineCount(room.ID))
	}

	close(resumeDestroy)
	<-leaveDone

	if _, err := ms.GetRoom(context.Background(), room.ID); !errors.Is(err, store.ErrRoomNotFound) {
		t.Fatalf("expected room purged from store, got %v", err)
	}
}

func TestHubUnsealWaitsForFullOutboundQueue(t *testing.T) {
	ms := store.NewMemoryStore()
	defer ms.Close()

	h := hub.New(ms)
	room := newRoom(t, ms, "room_full_queue_test_01", store.ModeOnlineOnly, 3)
	alice := hub.NewClient("sess-alice", room.ID, true, nil)
	bob := hub.NewClient("sess-bob", room.ID, false, nil)
	if _, err := h.Join(context.Background(), room, alice); err != nil {
		t.Fatalf("Alice Join: %v", err)
	}
	if _, err := h.Join(context.Background(), room, bob); err != nil {
		t.Fatalf("Bob Join: %v", err)
	}

	if err := h.SendMessage(context.Background(), alice, hub.ClientFrame{
		Type:       "send_message",
		MsgID:      "msg_queue_full_000001",
		Kind:       store.KindText,
		Salt:       "salt1234",
		IV:         "iv123456",
		Ciphertext: "MUST_NOT_BE_DROPPED",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	// Fill Bob's outbound sendCh completely (capacity 64).
	for bob.Enqueue([]byte(`{"type":"pong"}`)) {
	}

	// Drain Bob's queue asynchronously after 25ms, simulating writePump catching up.
	receivedUnseal := make(chan hub.ServerFrame, 1)
	go func() {
		time.Sleep(25 * time.Millisecond)
		for i := 0; i < 66; i++ {
			select {
			case raw := <-bob.SendChan():
				var f hub.ServerFrame
				if json.Unmarshal(raw, &f) == nil && f.Type == "unseal_result" {
					receivedUnseal <- f
					return
				}
			case <-time.After(time.Second):
				return
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := h.UnsealMessage(ctx, bob, "msg_queue_full_000001"); err != nil {
		t.Fatalf("UnsealMessage: %v", err)
	}

	select {
	case f := <-receivedUnseal:
		if f.Ciphertext != "MUST_NOT_BE_DROPPED" || !f.Burned {
			t.Fatalf("unexpected unseal_result: %+v", f)
		}
	case <-time.After(time.Second):
		t.Fatalf("unseal_result was dropped when sendCh was full!")
	}
}

func TestHubSendMessageRejectsOversizedSaltAndIV(t *testing.T) {
	ms := store.NewMemoryStore()
	defer ms.Close()

	h := hub.New(ms)
	room := newRoom(t, ms, "room_oversized_meta_01", store.ModeOfflineMailbox, 2)
	alice := hub.NewClient("sess-alice", room.ID, true, nil)
	if _, err := h.Join(context.Background(), room, alice); err != nil {
		t.Fatalf("Join: %v", err)
	}

	err := h.SendMessage(context.Background(), alice, hub.ClientFrame{
		Type:       "send_message",
		MsgID:      "msg_oversized_0000001",
		Kind:       store.KindText,
		Salt:       strings.Repeat("A", 129),
		IV:         "valid-iv",
		Ciphertext: "ct",
	})
	if !errors.Is(err, hub.ErrInvalidFrame) {
		t.Fatalf("expected ErrInvalidFrame for oversized salt, got %v", err)
	}

	err = h.SendMessage(context.Background(), alice, hub.ClientFrame{
		Type:       "send_message",
		MsgID:      "msg_oversized_0000002",
		Kind:       store.KindText,
		Salt:       "valid-salt",
		IV:         strings.Repeat("B", 129),
		Ciphertext: "ct",
	})
	if !errors.Is(err, hub.ErrInvalidFrame) {
		t.Fatalf("expected ErrInvalidFrame for oversized iv, got %v", err)
	}
}

func TestHubConcurrentJoinCapacityAndConcurrentUnsealSingleWinner(t *testing.T) {
	ms := store.NewMemoryStore()
	defer ms.Close()

	h := hub.New(ms)
	room := newRoom(t, ms, "room_cap_race_0000001", store.ModeOfflineMailbox, 2)

	// 12 clients race to join a room with MaxMembers=2 -> exactly 2 must win.
	var joined atomic.Int32
	var full atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			c := hub.NewClient(fmt.Sprintf("sess-cap-%d", idx), room.ID, false, nil)
			_, err := h.Join(context.Background(), room, c)
			if err == nil {
				joined.Add(1)
			} else if errors.Is(err, hub.ErrRoomFull) {
				full.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if joined.Load() != 2 || full.Load() != 10 {
		t.Fatalf("expected 2 joined & 10 ErrRoomFull, got joined=%d full=%d", joined.Load(), full.Load())
	}

	// Now create a 10-member room with a 1-read offline message and race 8 readers on Hub.UnsealMessage.
	room2 := newRoom(t, ms, "room_unseal_race_0001", store.ModeOfflineMailbox, 10)
	sender := hub.NewClient("sess-sender", room2.ID, true, nil)
	if _, err := h.Join(context.Background(), room2, sender); err != nil {
		t.Fatalf("sender join: %v", err)
	}
	if err := h.SendMessage(context.Background(), sender, hub.ClientFrame{
		Type:       "send_message",
		MsgID:      "msg_hub_race_00000001",
		Kind:       store.KindText,
		Salt:       "salt",
		IV:         "iv",
		Ciphertext: "ONE_WINNER_ONLY",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	readers := make([]*hub.Client, 8)
	for i := range readers {
		readers[i] = hub.NewClient(fmt.Sprintf("sess-reader-%d", i), room2.ID, false, nil)
		if _, err := h.Join(context.Background(), room2, readers[i]); err != nil {
			t.Fatalf("reader %d join: %v", i, err)
		}
	}

	var winners atomic.Int32
	start2 := make(chan struct{})
	for _, r := range readers {
		wg.Add(1)
		go func(c *hub.Client) {
			defer wg.Done()
			<-start2
			if err := h.UnsealMessage(context.Background(), c, "msg_hub_race_00000001"); err == nil {
				winners.Add(1)
			}
		}(r)
	}
	close(start2)
	wg.Wait()

	if winners.Load() != 1 {
		t.Fatalf("expected exactly 1 Hub.UnsealMessage winner, got %d", winners.Load())
	}
}
