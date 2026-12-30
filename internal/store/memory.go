package store

import (
	"context"
	"sort"
	"sync"
	"time"
)

type memMessage struct {
	msg     Message
	readers map[string]struct{}
}

type memRateLimit struct {
	failures    int
	failExpires time.Time
	lockedUntil time.Time
}

// MemoryStore is a pure in-memory ephemeral TTL store with zero disk persistence.
type MemoryStore struct {
	mu       sync.RWMutex
	rooms    map[string]*Room
	messages map[string]map[string]*memMessage // roomID -> msgID -> memMessage
	tickets  map[string]*JoinTicket
	limits   map[string]*memRateLimit
	now      func() time.Time
	stopCh   chan struct{}
	closed   bool
}

// NewMemoryStore creates an in-memory store with a background TTL sweeper.
func NewMemoryStore() *MemoryStore {
	return NewMemoryStoreWithClock(time.Now, 15*time.Second)
}

// NewMemoryStoreWithClock creates a MemoryStore using a custom clock and sweep interval (helpful in tests).
func NewMemoryStoreWithClock(now func() time.Time, sweepInterval time.Duration) *MemoryStore {
	if now == nil {
		now = time.Now
	}
	s := &MemoryStore{
		rooms:    make(map[string]*Room),
		messages: make(map[string]map[string]*memMessage),
		tickets:  make(map[string]*JoinTicket),
		limits:   make(map[string]*memRateLimit),
		now:      now,
		stopCh:   make(chan struct{}),
	}
	if sweepInterval > 0 {
		go s.sweepLoop(sweepInterval)
	}
	return s
}

func (s *MemoryStore) sweepLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.SweepExpired()
		case <-s.stopCh:
			return
		}
	}
}

// SweepExpired purges expired rooms, messages, tickets, and rate-limit records from memory.
func (s *MemoryStore) SweepExpired() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()

	for roomID, r := range s.rooms {
		if !r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt) {
			s.purgeRoomLocked(roomID)
		}
	}

	for roomID, roomMsgs := range s.messages {
		for msgID, mm := range roomMsgs {
			if !mm.msg.ExpiresAt.IsZero() && !now.Before(mm.msg.ExpiresAt) {
				wipeMemMessage(mm)
				delete(roomMsgs, msgID)
			}
		}
		if len(roomMsgs) == 0 {
			if _, ok := s.rooms[roomID]; !ok {
				delete(s.messages, roomID)
			}
		}
	}

	for tok, tkt := range s.tickets {
		if !now.Before(tkt.ExpiresAt) {
			delete(s.tickets, tok)
		}
	}

	for k, rl := range s.limits {
		lockExpired := rl.lockedUntil.IsZero() || !now.Before(rl.lockedUntil)
		failExpired := rl.failExpires.IsZero() || !now.Before(rl.failExpires)
		if lockExpired && failExpired {
			delete(s.limits, k)
		}
	}
}

func wipeMemMessage(mm *memMessage) {
	if mm == nil {
		return
	}
	mm.msg.Ciphertext = ""
	mm.msg.Salt = ""
	mm.msg.IV = ""
	mm.msg.SenderSessionID = ""
	clear(mm.readers)
}

func (s *MemoryStore) purgeRoomLocked(roomID string) {
	if roomMsgs, ok := s.messages[roomID]; ok {
		for _, mm := range roomMsgs {
			wipeMemMessage(mm)
		}
		delete(s.messages, roomID)
	}
	for tok, tkt := range s.tickets {
		if tkt.RoomID == roomID {
			delete(s.tickets, tok)
		}
	}
	if r, ok := s.rooms[roomID]; ok {
		clear(r.AuthHash)
		clear(r.AuthSalt)
		clear(r.OwnerHash)
		clear(r.OwnerSalt)
		delete(s.rooms, roomID)
	}
}

func cloneRoom(r *Room) *Room {
	if r == nil {
		return nil
	}
	cp := *r
	cp.AuthSalt = append([]byte(nil), r.AuthSalt...)
	cp.AuthHash = append([]byte(nil), r.AuthHash...)
	cp.OwnerSalt = append([]byte(nil), r.OwnerSalt...)
	cp.OwnerHash = append([]byte(nil), r.OwnerHash...)
	return &cp
}

func (s *MemoryStore) CreateRoom(_ context.Context, room *Room) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rooms[room.ID] = cloneRoom(room)
	if _, ok := s.messages[room.ID]; !ok {
		s.messages[room.ID] = make(map[string]*memMessage)
	}
	return nil
}

func (s *MemoryStore) GetRoom(_ context.Context, roomID string) (*Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rooms[roomID]
	if !ok {
		return nil, ErrRoomNotFound
	}
	if !r.ExpiresAt.IsZero() && !s.now().Before(r.ExpiresAt) {
		s.purgeRoomLocked(roomID)
		return nil, ErrRoomNotFound
	}
	return cloneRoom(r), nil
}

func (s *MemoryStore) TouchRoom(_ context.Context, roomID string, newExpiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rooms[roomID]
	if !ok {
		return ErrRoomNotFound
	}
	if !r.ExpiresAt.IsZero() && !s.now().Before(r.ExpiresAt) {
		s.purgeRoomLocked(roomID)
		return ErrRoomNotFound
	}
	if newExpiresAt.After(r.ExpiresAt) {
		r.ExpiresAt = newExpiresAt
	}
	return nil
}

func (s *MemoryStore) DestroyRoom(_ context.Context, roomID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeRoomLocked(roomID)
	return nil
}

func (s *MemoryStore) SaveJoinTicket(_ context.Context, ticket *JoinTicket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *ticket
	s.tickets[ticket.Token] = &cp
	return nil
}

func (s *MemoryStore) ConsumeJoinTicket(_ context.Context, token, roomID string) (*JoinTicket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tkt, ok := s.tickets[token]
	if !ok {
		return nil, ErrTicketInvalid
	}
	delete(s.tickets, token)
	if tkt.RoomID != roomID || !s.now().Before(tkt.ExpiresAt) {
		return nil, ErrTicketInvalid
	}
	cp := *tkt
	return &cp, nil
}

func (s *MemoryStore) SaveMessage(_ context.Context, msg *Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	r, ok := s.rooms[msg.RoomID]
	if !ok {
		return ErrRoomNotFound
	}
	if !r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt) {
		s.purgeRoomLocked(msg.RoomID)
		return ErrRoomNotFound
	}
	roomMsgs, ok := s.messages[msg.RoomID]
	if !ok {
		roomMsgs = make(map[string]*memMessage)
		s.messages[msg.RoomID] = roomMsgs
	}
	if existing, exists := roomMsgs[msg.ID]; exists {
		if existing.msg.ExpiresAt.IsZero() || now.Before(existing.msg.ExpiresAt) {
			return ErrDuplicateMessageID
		}
		wipeMemMessage(existing)
		delete(roomMsgs, msg.ID)
	}
	cp := *msg
	roomMsgs[msg.ID] = &memMessage{
		msg:     cp,
		readers: make(map[string]struct{}),
	}
	return nil
}

func (s *MemoryStore) ListEnvelopes(_ context.Context, roomID string) ([]*Envelope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	r, ok := s.rooms[roomID]
	if !ok {
		return nil, ErrRoomNotFound
	}
	if !r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt) {
		s.purgeRoomLocked(roomID)
		return nil, ErrRoomNotFound
	}
	roomMsgs := s.messages[roomID]
	envelopes := make([]*Envelope, 0, len(roomMsgs))
	for msgID, mm := range roomMsgs {
		if !mm.msg.ExpiresAt.IsZero() && !now.Before(mm.msg.ExpiresAt) {
			wipeMemMessage(mm)
			delete(roomMsgs, msgID)
			continue
		}
		if mm.msg.RemainingReads <= 0 {
			wipeMemMessage(mm)
			delete(roomMsgs, msgID)
			continue
		}
		envelopes = append(envelopes, &Envelope{
			ID:              mm.msg.ID,
			RoomID:          mm.msg.RoomID,
			SenderSessionID: mm.msg.SenderSessionID,
			Kind:            mm.msg.Kind,
			TotalReads:      mm.msg.TotalReads,
			RemainingReads:  mm.msg.RemainingReads,
			CreatedAt:       mm.msg.CreatedAt,
			ExpiresAt:       mm.msg.ExpiresAt,
		})
	}
	sort.Slice(envelopes, func(i, j int) bool {
		if !envelopes[i].CreatedAt.Equal(envelopes[j].CreatedAt) {
			return envelopes[i].CreatedAt.Before(envelopes[j].CreatedAt)
		}
		return envelopes[i].ID < envelopes[j].ID
	})
	return envelopes, nil
}

func (s *MemoryStore) UnsealMessage(_ context.Context, roomID, msgID, readerSessionID string) (*UnsealResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	r, ok := s.rooms[roomID]
	if !ok {
		return nil, ErrRoomNotFound
	}
	if !r.ExpiresAt.IsZero() && !now.Before(r.ExpiresAt) {
		s.purgeRoomLocked(roomID)
		return nil, ErrRoomNotFound
	}
	roomMsgs, ok := s.messages[roomID]
	if !ok {
		return nil, ErrMessageNotFound
	}
	mm, ok := roomMsgs[msgID]
	if !ok {
		return nil, ErrMessageNotFound
	}
	if !mm.msg.ExpiresAt.IsZero() && !now.Before(mm.msg.ExpiresAt) {
		wipeMemMessage(mm)
		delete(roomMsgs, msgID)
		return nil, ErrMessageNotFound
	}
	if mm.msg.SenderSessionID != "" && mm.msg.SenderSessionID == readerSessionID {
		return nil, ErrSenderCannotRead
	}
	if _, already := mm.readers[readerSessionID]; already {
		return nil, ErrAlreadyRead
	}
	if mm.msg.RemainingReads <= 0 {
		wipeMemMessage(mm)
		delete(roomMsgs, msgID)
		return nil, ErrMessageNotFound
	}

	mm.msg.RemainingReads--
	burned := mm.msg.RemainingReads <= 0

	res := &UnsealResult{
		MessageID:      mm.msg.ID,
		Kind:           mm.msg.Kind,
		Salt:           mm.msg.Salt,
		IV:             mm.msg.IV,
		Ciphertext:     mm.msg.Ciphertext,
		TotalReads:     mm.msg.TotalReads,
		RemainingReads: mm.msg.RemainingReads,
		Burned:         burned,
		CreatedAt:      mm.msg.CreatedAt,
	}

	if burned {
		wipeMemMessage(mm)
		delete(roomMsgs, msgID)
	} else {
		mm.readers[readerSessionID] = struct{}{}
	}

	return res, nil
}

func (s *MemoryStore) CheckRateLimit(_ context.Context, blindKey string, maxFailures int) (*RateLimitStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	rl, ok := s.limits[blindKey]
	if !ok {
		return &RateLimitStatus{
			Blocked:           false,
			Attempts:          0,
			RemainingAttempts: maxFailures,
		}, nil
	}
	if !rl.lockedUntil.IsZero() && now.Before(rl.lockedUntil) {
		return &RateLimitStatus{
			Blocked:           true,
			Attempts:          maxFailures,
			RemainingAttempts: 0,
			RetryAfter:        rl.lockedUntil.Sub(now),
		}, nil
	}
	if !rl.failExpires.IsZero() && !now.Before(rl.failExpires) {
		delete(s.limits, blindKey)
		return &RateLimitStatus{
			Blocked:           false,
			Attempts:          0,
			RemainingAttempts: maxFailures,
		}, nil
	}
	rem := maxFailures - rl.failures
	if rem < 0 {
		rem = 0
	}
	return &RateLimitStatus{
		Blocked:           false,
		Attempts:          rl.failures,
		RemainingAttempts: rem,
	}, nil
}

func (s *MemoryStore) RecordAuthFailure(_ context.Context, blindKey string, maxFailures int, cooldown time.Duration) (*RateLimitStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	rl, ok := s.limits[blindKey]
	if !ok {
		rl = &memRateLimit{}
		s.limits[blindKey] = rl
	}
	if !rl.lockedUntil.IsZero() && now.Before(rl.lockedUntil) {
		return &RateLimitStatus{
			Blocked:           true,
			Attempts:          maxFailures,
			RemainingAttempts: 0,
			RetryAfter:        rl.lockedUntil.Sub(now),
		}, nil
	}
	if !rl.failExpires.IsZero() && !now.Before(rl.failExpires) {
		rl.failures = 0
		rl.lockedUntil = time.Time{}
	}
	rl.failures++
	rl.failExpires = now.Add(cooldown)
	if rl.failures >= maxFailures {
		rl.lockedUntil = now.Add(cooldown)
		rl.failures = 0
		return &RateLimitStatus{
			Blocked:           true,
			Attempts:          maxFailures,
			RemainingAttempts: 0,
			RetryAfter:        cooldown,
		}, nil
	}
	return &RateLimitStatus{
		Blocked:           false,
		Attempts:          rl.failures,
		RemainingAttempts: maxFailures - rl.failures,
	}, nil
}

func (s *MemoryStore) ResetAuthFailures(_ context.Context, blindKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.limits, blindKey)
	return nil
}

// MessageExistsForTest reports whether any message payload still exists in memory (for white-box tests).
func (s *MemoryStore) MessageExistsForTest(roomID, msgID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	roomMsgs, ok := s.messages[roomID]
	if !ok {
		return false
	}
	_, exists := roomMsgs[msgID]
	return exists
}

func (s *MemoryStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.stopCh)
	}
	for roomID := range s.rooms {
		s.purgeRoomLocked(roomID)
	}
	clear(s.limits)
	return nil
}
