package hub

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"time"

	"subrosa/internal/store"
)

var (
	ErrRoomFull     = errors.New("room is full")
	ErrNeedPeer     = errors.New("at least 2 members must be online in online_only mode")
	ErrInvalidFrame = errors.New("invalid message payload")
	validMsgIDRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

// Client represents one authenticated ephemeral member connection in a room.
type Client struct {
	SessionID string
	RoomID    string
	IsOwner   bool
	sendCh    chan []byte
	closeOnce sync.Once
	closedCh  chan struct{}
	onClose   func()
}

// NewClient constructs a bounded outbound queue for a connected session.
func NewClient(sessionID, roomID string, isOwner bool, onClose func()) *Client {
	return &Client{
		SessionID: sessionID,
		RoomID:    roomID,
		IsOwner:   isOwner,
		sendCh:    make(chan []byte, 64),
		closedCh:  make(chan struct{}),
		onClose:   onClose,
	}
}

// SendChan exposes the serialized outbound frame queue.
func (c *Client) SendChan() <-chan []byte { return c.sendCh }

// Closed returns a channel closed when the client is terminated.
func (c *Client) Closed() <-chan struct{} { return c.closedCh }

// IsClosed reports whether Close has already been called on this client.
func (c *Client) IsClosed() bool {
	select {
	case <-c.closedCh:
		return true
	default:
		return false
	}
}

// Enqueue attempts a non-blocking send of a pre-marshaled JSON frame.
func (c *Client) Enqueue(payload []byte) bool {
	select {
	case <-c.closedCh:
		return false
	default:
	}
	select {
	case c.sendCh <- payload:
		return true
	default:
		return false
	}
}

// EnqueueWait sends a critical frame (such as one-time unseal_result), waiting briefly
// for buffer space up to ctx cancellation so bursts cannot silently drop burned payloads.
func (c *Client) EnqueueWait(ctx context.Context, payload []byte) bool {
	select {
	case <-c.closedCh:
		return false
	default:
	}
	select {
	case c.sendCh <- payload:
		return true
	case <-c.closedCh:
		return false
	case <-ctx.Done():
		return false
	}
}

// Close terminates the client once.
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		close(c.closedCh)
		if c.onClose != nil {
			c.onClose()
		}
	})
}

type activeRoom struct {
	mode       store.RoomMode
	maxMembers int
	destroying bool
	clients    map[string]*Client // sessionID -> Client
}

// Hub coordinates live room membership, atomic capacity checks, two-phase read-once messaging,
// and immediate room destruction propagation.
type Hub struct {
	mu    sync.RWMutex
	store store.Store
	rooms map[string]*activeRoom
	now   func() time.Time
}

// New creates a Hub backed by the given Store.
func New(st store.Store) *Hub {
	return &Hub{
		store: st,
		rooms: make(map[string]*activeRoom),
		now:   time.Now,
	}
}

// OnlineCount returns the live number of connected sessions in roomID.
func (h *Hub) OnlineCount(roomID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ar, ok := h.rooms[roomID]
	if !ok || ar.destroying {
		return 0
	}
	return len(ar.clients)
}

// Join atomically registers a client into a room enforcing maxMembers capacity,
// returns the initial room state frame, and broadcasts presence to peers.
func (h *Hub) Join(ctx context.Context, room *store.Room, client *Client) (*ServerFrame, error) {
	h.mu.Lock()
	ar, ok := h.rooms[room.ID]
	if ok && ar.destroying {
		h.mu.Unlock()
		return nil, store.ErrRoomNotFound
	}
	if !ok {
		ar = &activeRoom{
			mode:       room.Mode,
			maxMembers: room.MaxMembers,
			clients:    make(map[string]*Client),
		}
		h.rooms[room.ID] = ar
	}
	if len(ar.clients) >= room.MaxMembers {
		h.mu.Unlock()
		return nil, ErrRoomFull
	}
	ar.clients[client.SessionID] = client
	onlineCount := len(ar.clients)
	peers := snapshotClients(ar.clients, client.SessionID)
	h.mu.Unlock()

	// Extend room TTL while active so online chats don't vanish mid-conversation.
	if room.Mode == store.ModeOnlineOnly {
		_ = h.store.TouchRoom(ctx, room.ID, h.now().Add(24*time.Hour))
	}

	envelopes, err := h.store.ListEnvelopes(ctx, room.ID)
	if err != nil {
		// Roll back membership if room disappeared concurrently.
		h.Leave(ctx, client)
		return nil, err
	}

	dtos := make([]EnvelopeDTO, 0, len(envelopes))
	for _, env := range envelopes {
		dtos = append(dtos, EnvelopeDTO{
			MsgID:          env.ID,
			Kind:           env.Kind,
			IsSelf:         env.SenderSessionID == client.SessionID,
			TotalReads:     env.TotalReads,
			RemainingReads: env.RemainingReads,
			CreatedAt:      env.CreatedAt.UnixMilli(),
			ExpiresAt:      env.ExpiresAt.UnixMilli(),
		})
	}

	// Notify other members of updated online count.
	broadcastJSON(peers, ServerFrame{
		Type:        "presence",
		OnlineCount: onlineCount,
		MaxMembers:  room.MaxMembers,
	})

	return &ServerFrame{
		Type:          "room_state",
		RoomID:        room.ID,
		Mode:          room.Mode,
		MaxMembers:    room.MaxMembers,
		OnlineCount:   onlineCount,
		OfflineTTLSec: int64(room.OfflineTTL.Seconds()),
		IsOwner:       client.IsOwner,
		Envelopes:     dtos,
	}, nil
}

// Leave removes a client from its room. In online_only mode, when the last member leaves,
// the room and all unsealed messages are purged immediately from storage.
func (h *Hub) Leave(ctx context.Context, client *Client) {
	h.mu.Lock()
	ar, ok := h.rooms[client.RoomID]
	if !ok {
		h.mu.Unlock()
		return
	}
	if _, exists := ar.clients[client.SessionID]; !exists {
		h.mu.Unlock()
		return
	}
	delete(ar.clients, client.SessionID)
	remaining := len(ar.clients)
	mode := ar.mode
	maxMembers := ar.maxMembers
	var peers []*Client
	purgeOnlineOnly := remaining == 0 && mode == store.ModeOnlineOnly
	if purgeOnlineOnly {
		// Hold a destroying barrier in h.rooms until store.DestroyRoom completes so a
		// concurrent Join cannot enter and then have the room wiped out from under it.
		ar.destroying = true
	} else if remaining == 0 {
		delete(h.rooms, client.RoomID)
	} else {
		peers = snapshotClients(ar.clients, "")
	}
	h.mu.Unlock()

	if purgeOnlineOnly {
		_ = h.store.DestroyRoom(ctx, client.RoomID)
		h.mu.Lock()
		if h.rooms[client.RoomID] == ar {
			delete(h.rooms, client.RoomID)
		}
		h.mu.Unlock()
		return
	}
	if remaining > 0 {
		broadcastJSON(peers, ServerFrame{
			Type:        "presence",
			OnlineCount: remaining,
			MaxMembers:  maxMembers,
		})
	}
}

// SendMessage stores an E2EE ciphertext with read-once count = (k - 1) for k >= 2
// (or fallback 1 when k == 1 in offline_mailbox mode; rejected when k < 2 in online_only mode),
// then broadcasts metadata-only envelopes (never ciphertext!) to all connected room members.
func (h *Hub) SendMessage(ctx context.Context, client *Client, frame ClientFrame) error {
	if !validMsgIDRe.MatchString(frame.MsgID) {
		return ErrInvalidFrame
	}
	if frame.Kind != store.KindText && frame.Kind != store.KindImage {
		return ErrInvalidFrame
	}
	if frame.Salt == "" || frame.IV == "" || frame.Ciphertext == "" {
		return ErrInvalidFrame
	}
	if len(frame.Salt) > 128 || len(frame.IV) > 128 {
		return ErrInvalidFrame
	}

	room, err := h.store.GetRoom(ctx, client.RoomID)
	if err != nil {
		return err
	}

	h.mu.RLock()
	ar, ok := h.rooms[client.RoomID]
	if !ok || ar.destroying {
		h.mu.RUnlock()
		return store.ErrRoomNotFound
	}
	if _, member := ar.clients[client.SessionID]; !member {
		h.mu.RUnlock()
		return store.ErrRoomNotFound
	}
	k := len(ar.clients)
	h.mu.RUnlock()

	var requiredReads int
	switch room.Mode {
	case store.ModeOnlineOnly:
		if k < 2 {
			return ErrNeedPeer
		}
		requiredReads = k - 1
	case store.ModeOfflineMailbox:
		if k >= 2 {
			requiredReads = k - 1
		} else {
			// Approved fallback: when alone (k == 1) in offline_mailbox mode, allow 1 read for next peer.
			requiredReads = 1
		}
	default:
		return ErrInvalidFrame
	}

	now := h.now()
	ttl := 24 * time.Hour
	if room.Mode == store.ModeOfflineMailbox && room.OfflineTTL > 0 {
		ttl = room.OfflineTTL
	}
	expiresAt := now.Add(ttl)

	msg := &store.Message{
		ID:              frame.MsgID,
		RoomID:          client.RoomID,
		SenderSessionID: client.SessionID,
		Kind:            frame.Kind,
		Salt:            frame.Salt,
		IV:              frame.IV,
		Ciphertext:      frame.Ciphertext,
		TotalReads:      requiredReads,
		RemainingReads:  requiredReads,
		CreatedAt:       now,
		ExpiresAt:       expiresAt,
	}

	if err := h.store.SaveMessage(ctx, msg); err != nil {
		return err
	}

	// Ensure room TTL covers at least the newest message TTL.
	_ = h.store.TouchRoom(ctx, room.ID, expiresAt)

	// Re-snapshot live clients AFTER SaveMessage so peers who joined concurrently
	// (and ran ListEnvelopes before SaveMessage) are guaranteed to receive the envelope.
	h.mu.RLock()
	curRoom := h.rooms[client.RoomID]
	var allClients []*Client
	if curRoom != nil && !curRoom.destroying {
		allClients = snapshotClients(curRoom.clients, "")
	}
	h.mu.RUnlock()

	// Broadcast sealed metadata ONLY (zero ciphertext). Mark isSelf per recipient.
	for _, recipient := range allClients {
		envFrame := ServerFrame{
			Type: "envelope",
			Envelope: &EnvelopeDTO{
				MsgID:          msg.ID,
				Kind:           msg.Kind,
				IsSelf:         recipient.SessionID == client.SessionID,
				TotalReads:     msg.TotalReads,
				RemainingReads: msg.RemainingReads,
				CreatedAt:      msg.CreatedAt.UnixMilli(),
				ExpiresAt:      msg.ExpiresAt.UnixMilli(),
			},
		}
		sendJSON(recipient, envFrame)
	}
	return nil
}

// UnsealMessage atomically delivers the ciphertext ONCE to the requesting non-sender client,
// decrements remaining reads, physically deletes on 0, and notifies the room of the new state.
func (h *Hub) UnsealMessage(ctx context.Context, client *Client, msgID string) error {
	if !validMsgIDRe.MatchString(msgID) {
		return ErrInvalidFrame
	}

	h.mu.RLock()
	ar, ok := h.rooms[client.RoomID]
	isMember := ok && ar != nil && !ar.destroying && ar.clients[client.SessionID] != nil
	h.mu.RUnlock()
	if !isMember {
		return store.ErrRoomNotFound
	}

	res, err := h.store.UnsealMessage(ctx, client.RoomID, msgID, client.SessionID)
	if err != nil {
		return err
	}

	// Deliver ciphertext ONLY to the single requesting reader (wait for queue space up to ctx).
	sendJSONWait(ctx, client, ServerFrame{
		Type:           "unseal_result",
		MsgID:          res.MessageID,
		Kind:           res.Kind,
		Salt:           res.Salt,
		IV:             res.IV,
		Ciphertext:     res.Ciphertext,
		TotalReads:     res.TotalReads,
		RemainingReads: res.RemainingReads,
		Burned:         res.Burned,
		CreatedAt:      res.CreatedAt.UnixMilli(),
	})

	h.mu.RLock()
	ar = h.rooms[client.RoomID]
	var allClients []*Client
	if ar != nil && !ar.destroying {
		allClients = snapshotClients(ar.clients, "")
	}
	h.mu.RUnlock()

	eventType := "envelope_updated"
	if res.Burned {
		eventType = "envelope_burned"
	}
	broadcastJSON(allClients, ServerFrame{
		Type:           eventType,
		MsgID:          res.MessageID,
		TotalReads:     res.TotalReads,
		RemainingReads: res.RemainingReads,
		Burned:         res.Burned,
	})
	return nil
}

// DestroyRoom physically clears all server-side state for roomID, notifies all live clients,
// and closes their connections.
func (h *Hub) DestroyRoom(ctx context.Context, roomID, reason string) error {
	if err := h.store.DestroyRoom(ctx, roomID); err != nil {
		return err
	}

	h.mu.Lock()
	ar, ok := h.rooms[roomID]
	var clients []*Client
	if ok {
		clients = snapshotClients(ar.clients, "")
		delete(h.rooms, roomID)
	}
	h.mu.Unlock()

	frame := ServerFrame{
		Type:   "room_destroyed",
		RoomID: roomID,
		Reason: reason,
	}
	raw, _ := json.Marshal(frame)
	for _, c := range clients {
		c.Enqueue(raw)
		c.Close()
	}
	return nil
}

func snapshotClients(m map[string]*Client, excludeSessionID string) []*Client {
	out := make([]*Client, 0, len(m))
	for id, c := range m {
		if excludeSessionID != "" && id == excludeSessionID {
			continue
		}
		out = append(out, c)
	}
	return out
}

func sendJSON(c *Client, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.Enqueue(b)
}

func sendJSONWait(ctx context.Context, c *Client, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.EnqueueWait(ctx, b)
}

func broadcastJSON(clients []*Client, v any) {
	if len(clients) == 0 {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	for _, c := range clients {
		c.Enqueue(b)
	}
}
