package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"time"
)

// RoomMode determines whether messages can persist while peers are offline.
type RoomMode string

const (
	ModeOnlineOnly     RoomMode = "online_only"
	ModeOfflineMailbox RoomMode = "offline_mailbox"
)

// MessageKind describes the coarse opaque envelope type shown on the starlight mask.
type MessageKind string

const (
	KindText  MessageKind = "text"
	KindImage MessageKind = "image"
)

var (
	ErrRoomNotFound       = errors.New("room not found")
	ErrMessageNotFound    = errors.New("message not found or already burned")
	ErrDuplicateMessageID = errors.New("duplicate message id")
	ErrSenderCannotRead   = errors.New("sender cannot unseal own message")
	ErrAlreadyRead        = errors.New("session already unsealed this message")
	ErrTicketInvalid      = errors.New("join ticket invalid or expired")
)

// Room holds zero-knowledge room metadata and salted verifier digests.
type Room struct {
	ID         string
	Mode       RoomMode
	MaxMembers int
	OfflineTTL time.Duration
	AuthSalt   []byte
	AuthHash   []byte
	OwnerSalt  []byte
	OwnerHash  []byte
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

// HashVerifier computes SHA-256(salt || verifier) so raw proofs are never stored.
func HashVerifier(salt []byte, verifier string) []byte {
	h := sha256.New()
	h.Write(salt)
	h.Write([]byte{':'})
	h.Write([]byte(verifier))
	return h.Sum(nil)
}

// RandomBytes returns n cryptographically secure random bytes.
func RandomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := rand.Read(b)
	return b, err
}

// VerifyAuthProof checks a client auth proof in constant time.
func (r *Room) VerifyAuthProof(authProof string) bool {
	if len(r.AuthSalt) == 0 || len(r.AuthHash) == 0 || authProof == "" {
		return false
	}
	got := HashVerifier(r.AuthSalt, authProof)
	return subtle.ConstantTimeCompare(got, r.AuthHash) == 1
}

// VerifyOwnerToken checks an owner destroy token in constant time.
func (r *Room) VerifyOwnerToken(ownerToken string) bool {
	if len(r.OwnerSalt) == 0 || len(r.OwnerHash) == 0 || ownerToken == "" {
		return false
	}
	got := HashVerifier(r.OwnerSalt, ownerToken)
	return subtle.ConstantTimeCompare(got, r.OwnerHash) == 1
}

// Message represents an opaque E2EE payload stored transiently until read-count hits zero or TTL expires.
type Message struct {
	ID              string
	RoomID          string
	SenderSessionID string
	Kind            MessageKind
	Salt            string
	IV              string
	Ciphertext      string
	TotalReads      int
	RemainingReads  int
	CreatedAt       time.Time
	ExpiresAt       time.Time
}

// Envelope contains only sealed metadata broadcast prior to unsealing (zero ciphertext).
type Envelope struct {
	ID              string      `json:"msgId"`
	RoomID          string      `json:"-"`
	SenderSessionID string      `json:"-"`
	Kind            MessageKind `json:"kind"`
	TotalReads      int         `json:"totalReads"`
	RemainingReads  int         `json:"remainingReads"`
	CreatedAt       time.Time   `json:"-"`
	ExpiresAt       time.Time   `json:"-"`
}

// UnsealResult is returned ONCE to the reader who successfully unsealed a message.
type UnsealResult struct {
	MessageID      string
	Kind           MessageKind
	Salt           string
	IV             string
	Ciphertext     string
	TotalReads     int
	RemainingReads int
	Burned         bool
	CreatedAt      time.Time
}

// JoinTicket is a short-lived single-use credential exchanged for a WebSocket session.
type JoinTicket struct {
	Token     string
	RoomID    string
	IsOwner   bool
	ExpiresAt time.Time
}

// RateLimitStatus describes the current auth-failure rate limit state for a blinded key.
type RateLimitStatus struct {
	Blocked           bool
	Attempts          int
	RemainingAttempts int
	RetryAfter        time.Duration
}

// Store abstracts ephemeral room/message storage (MemoryStore or zero-persistence RedisStore).
type Store interface {
	CreateRoom(ctx context.Context, room *Room) error
	GetRoom(ctx context.Context, roomID string) (*Room, error)
	TouchRoom(ctx context.Context, roomID string, newExpiresAt time.Time) error
	DestroyRoom(ctx context.Context, roomID string) error

	SaveJoinTicket(ctx context.Context, ticket *JoinTicket) error
	ConsumeJoinTicket(ctx context.Context, token, roomID string) (*JoinTicket, error)

	SaveMessage(ctx context.Context, msg *Message) error
	ListEnvelopes(ctx context.Context, roomID string) ([]*Envelope, error)
	UnsealMessage(ctx context.Context, roomID, msgID, readerSessionID string) (*UnsealResult, error)

	CheckRateLimit(ctx context.Context, blindKey string, maxFailures int) (*RateLimitStatus, error)
	RecordAuthFailure(ctx context.Context, blindKey string, maxFailures int, cooldown time.Duration) (*RateLimitStatus, error)
	ResetAuthFailures(ctx context.Context, blindKey string) error

	Close() error
}
