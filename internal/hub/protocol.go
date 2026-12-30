package hub

import "subrosa/internal/store"

// Client -> Server WebSocket frames
type ClientFrame struct {
	Type string `json:"type"`

	// auth frame
	Ticket string `json:"ticket,omitempty"`

	// send_message frame (opaque E2EE payload)
	MsgID      string            `json:"msgId,omitempty"`
	Kind       store.MessageKind `json:"kind,omitempty"`
	Salt       string            `json:"salt,omitempty"`
	IV         string            `json:"iv,omitempty"`
	Ciphertext string            `json:"ciphertext,omitempty"`

	// unseal frame
	// reuses MsgID

	// destroy_room frame
	OwnerToken string `json:"ownerToken,omitempty"`
}

// EnvelopeDTO is the metadata-only view sent to clients before unsealing (no ciphertext).
type EnvelopeDTO struct {
	MsgID          string            `json:"msgId"`
	Kind           store.MessageKind `json:"kind"`
	IsSelf         bool              `json:"isSelf"`
	TotalReads     int               `json:"totalReads"`
	RemainingReads int               `json:"remainingReads"`
	CreatedAt      int64             `json:"createdAt"`
	ExpiresAt      int64             `json:"expiresAt"`
}

// Server -> Client WebSocket frames
type ServerFrame struct {
	Type string `json:"type"`

	// room_state
	RoomID        string         `json:"roomId,omitempty"`
	Mode          store.RoomMode `json:"mode,omitempty"`
	MaxMembers    int            `json:"maxMembers,omitempty"`
	OnlineCount   int            `json:"onlineCount,omitempty"`
	OfflineTTLSec int64          `json:"offlineTtlSec,omitempty"`
	IsOwner       bool           `json:"isOwner,omitempty"`
	Envelopes     []EnvelopeDTO  `json:"envelopes,omitempty"`

	// presence
	// reuses OnlineCount, MaxMembers

	// envelope
	Envelope *EnvelopeDTO `json:"envelope,omitempty"`

	// unseal_result (sent ONLY once to the single unsealing client)
	MsgID          string            `json:"msgId,omitempty"`
	Kind           store.MessageKind `json:"kind,omitempty"`
	Salt           string            `json:"salt,omitempty"`
	IV             string            `json:"iv,omitempty"`
	Ciphertext     string            `json:"ciphertext,omitempty"`
	TotalReads     int               `json:"totalReads,omitempty"`
	RemainingReads int               `json:"remainingReads,omitempty"`
	Burned         bool              `json:"burned,omitempty"`
	CreatedAt      int64             `json:"createdAt,omitempty"`

	// envelope_updated / envelope_burned
	// reuses MsgID, RemainingReads, TotalReads, Burned

	// room_destroyed
	Reason string `json:"reason,omitempty"`

	// error
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}
