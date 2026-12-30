package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/gorilla/websocket"

	"subrosa/internal/hub"
	"subrosa/internal/store"
)

var validRoomIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

type createRoomRequest struct {
	Mode          store.RoomMode `json:"mode"`
	MaxMembers    int            `json:"maxMembers"`
	OfflineTTLSec int64          `json:"offlineTtlSec"`
	AuthProof     string         `json:"authProof"`
	OwnerToken    string         `json:"ownerToken"`
}

type createRoomResponse struct {
	RoomID        string         `json:"roomId"`
	Mode          store.RoomMode `json:"mode"`
	MaxMembers    int            `json:"maxMembers"`
	OfflineTTLSec int64          `json:"offlineTtlSec"`
	ExpiresAt     int64          `json:"expiresAt"`
}

type roomMetaResponse struct {
	RoomID        string         `json:"roomId"`
	Mode          store.RoomMode `json:"mode"`
	MaxMembers    int            `json:"maxMembers"`
	OnlineCount   int            `json:"onlineCount"`
	IsFull        bool           `json:"isFull"`
	OfflineTTLSec int64          `json:"offlineTtlSec"`
	ExpiresAt     int64          `json:"expiresAt"`
}

type joinRoomRequest struct {
	AuthProof  string `json:"authProof"`
	OwnerToken string `json:"ownerToken,omitempty"`
}

type joinRoomResponse struct {
	Ticket        string         `json:"ticket"`
	RoomID        string         `json:"roomId"`
	Mode          store.RoomMode `json:"mode"`
	MaxMembers    int            `json:"maxMembers"`
	OnlineCount   int            `json:"onlineCount"`
	OfflineTTLSec int64          `json:"offlineTtlSec"`
	IsOwner       bool           `json:"isOwner"`
}

type destroyRoomRequest struct {
	OwnerToken string `json:"ownerToken"`
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"store":  s.cfg.StoreBackend,
	})
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request) {
	var req createRoomRequest
	if err := readJSON(r, 16*1024, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}

	if req.Mode != store.ModeOnlineOnly && req.Mode != store.ModeOfflineMailbox {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_mode"})
		return
	}
	if req.MaxMembers == 0 {
		req.MaxMembers = 2
	}
	if req.MaxMembers < 2 || req.MaxMembers > s.cfg.MaxMembersLimit {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_max_members"})
		return
	}
	if len(req.AuthProof) < 32 || len(req.AuthProof) > 256 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_auth_proof"})
		return
	}
	if len(req.OwnerToken) < 32 || len(req.OwnerToken) > 256 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_owner_token"})
		return
	}

	var offlineTTL time.Duration
	now := time.Now()
	var expiresAt time.Time

	if req.Mode == store.ModeOfflineMailbox {
		switch req.OfflineTTLSec {
		case 0:
			offlineTTL = 24 * time.Hour
		case 3600, 21600, 86400:
			offlineTTL = time.Duration(req.OfflineTTLSec) * time.Second
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_offline_ttl"})
			return
		}
		expiresAt = now.Add(offlineTTL)
	} else {
		expiresAt = now.Add(s.cfg.OnlineGraceTTL)
	}

	roomID, err := generateRandomToken(16)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_error"})
		return
	}
	authSalt, err := store.RandomBytes(16)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_error"})
		return
	}
	ownerSalt, err := store.RandomBytes(16)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_error"})
		return
	}

	room := &store.Room{
		ID:         roomID,
		Mode:       req.Mode,
		MaxMembers: req.MaxMembers,
		OfflineTTL: offlineTTL,
		AuthSalt:   authSalt,
		AuthHash:   store.HashVerifier(authSalt, req.AuthProof),
		OwnerSalt:  ownerSalt,
		OwnerHash:  store.HashVerifier(ownerSalt, req.OwnerToken),
		CreatedAt:  now,
		ExpiresAt:  expiresAt,
	}

	if err := s.store.CreateRoom(r.Context(), room); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}

	writeJSON(w, http.StatusCreated, createRoomResponse{
		RoomID:        room.ID,
		Mode:          room.Mode,
		MaxMembers:    room.MaxMembers,
		OfflineTTLSec: int64(room.OfflineTTL.Seconds()),
		ExpiresAt:     room.ExpiresAt.UnixMilli(),
	})
}

func (s *Server) handleRoomMeta(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomId")
	if !validRoomIDRe.MatchString(roomID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
		return
	}

	room, err := s.store.GetRoom(r.Context(), roomID)
	if errors.Is(err, store.ErrRoomNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}

	online := s.hub.OnlineCount(roomID)
	writeJSON(w, http.StatusOK, roomMetaResponse{
		RoomID:        room.ID,
		Mode:          room.Mode,
		MaxMembers:    room.MaxMembers,
		OnlineCount:   online,
		IsFull:        online >= room.MaxMembers,
		OfflineTTLSec: int64(room.OfflineTTL.Seconds()),
		ExpiresAt:     room.ExpiresAt.UnixMilli(),
	})
}

func (s *Server) handleJoinRoom(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomId")
	if !validRoomIDRe.MatchString(roomID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
		return
	}

	var req joinRoomRequest
	if err := readJSON(r, 16*1024, &req); err != nil || req.AuthProof == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}

	blindKey := s.blind.KeyForRequest(r, "join", roomID)
	rlStatus, err := s.store.CheckRateLimit(r.Context(), blindKey, s.cfg.MaxAuthFailures)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}
	if rlStatus.Blocked {
		sec := retryAfterSeconds(rlStatus.RetryAfter)
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":             "rate_limited",
			"retryAfterSec":     sec,
			"attemptsRemaining": 0,
		})
		return
	}

	room, err := s.store.GetRoom(r.Context(), roomID)
	if errors.Is(err, store.ErrRoomNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}

	if !room.VerifyAuthProof(req.AuthProof) {
		failStatus, err := s.store.RecordAuthFailure(r.Context(), blindKey, s.cfg.MaxAuthFailures, s.cfg.AuthCooldown)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
			return
		}
		if failStatus.Blocked {
			sec := retryAfterSeconds(failStatus.RetryAfter)
			w.Header().Set("Retry-After", strconv.Itoa(sec))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":             "rate_limited",
				"retryAfterSec":     sec,
				"attemptsRemaining": 0,
			})
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":             "invalid_password",
			"attemptsRemaining": failStatus.RemainingAttempts,
		})
		return
	}

	// Password proof succeeded — reset blind rate-limit failure counter.
	_ = s.store.ResetAuthFailures(r.Context(), blindKey)

	online := s.hub.OnlineCount(roomID)
	if online >= room.MaxMembers {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":       "room_full",
			"onlineCount": online,
			"maxMembers":  room.MaxMembers,
		})
		return
	}

	ticketToken, err := generateRandomToken(24)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal_error"})
		return
	}

	isOwner := req.OwnerToken != "" && room.VerifyOwnerToken(req.OwnerToken)
	ticket := &store.JoinTicket{
		Token:     ticketToken,
		RoomID:    room.ID,
		IsOwner:   isOwner,
		ExpiresAt: time.Now().Add(s.cfg.JoinTicketTTL),
	}
	if err := s.store.SaveJoinTicket(r.Context(), ticket); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}

	writeJSON(w, http.StatusOK, joinRoomResponse{
		Ticket:        ticketToken,
		RoomID:        room.ID,
		Mode:          room.Mode,
		MaxMembers:    room.MaxMembers,
		OnlineCount:   online,
		OfflineTTLSec: int64(room.OfflineTTL.Seconds()),
		IsOwner:       isOwner,
	})
}

func (s *Server) handleDestroyRoom(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomId")
	if !validRoomIDRe.MatchString(roomID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
		return
	}

	var req destroyRoomRequest
	if err := readJSON(r, 8*1024, &req); err != nil || req.OwnerToken == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}

	blindKey := s.blind.KeyForRequest(r, "destroy", roomID)
	rlStatus, err := s.store.CheckRateLimit(r.Context(), blindKey, s.cfg.MaxAuthFailures)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}
	if rlStatus.Blocked {
		sec := retryAfterSeconds(rlStatus.RetryAfter)
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":         "rate_limited",
			"retryAfterSec": sec,
		})
		return
	}

	room, err := s.store.GetRoom(r.Context(), roomID)
	if errors.Is(err, store.ErrRoomNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}

	if !room.VerifyOwnerToken(req.OwnerToken) {
		failStatus, err := s.store.RecordAuthFailure(r.Context(), blindKey, s.cfg.MaxAuthFailures, s.cfg.AuthCooldown)
		if err == nil && failStatus.Blocked {
			sec := retryAfterSeconds(failStatus.RetryAfter)
			w.Header().Set("Retry-After", strconv.Itoa(sec))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":         "rate_limited",
				"retryAfterSec": sec,
			})
			return
		}
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}

	_ = s.store.ResetAuthFailures(r.Context(), blindKey)
	if err := s.hub.DestroyRoom(r.Context(), roomID, "owner_destroyed"); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "store_error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"destroyed": true})
}

const (
	wsAuthTimeout  = 5 * time.Second
	wsWriteWait    = 10 * time.Second
	wsPongWait     = 45 * time.Second
	wsPingInterval = 20 * time.Second
)

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomId")
	if !validRoomIDRe.MatchString(roomID) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "room_not_found"})
		return
	}

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	conn.SetReadLimit(s.cfg.MaxMessageBytes)

	// First WebSocket frame MUST authenticate using the single-use ticket.
	_ = conn.SetReadDeadline(time.Now().Add(wsAuthTimeout))
	var authFrame hub.ClientFrame
	if err := conn.ReadJSON(&authFrame); err != nil || authFrame.Type != "auth" || authFrame.Ticket == "" {
		writeWSErrorAndClose(conn, "auth_required", "WebSocket 首帧鉴权失败")
		return
	}

	ctx := r.Context()
	ticket, err := s.store.ConsumeJoinTicket(ctx, authFrame.Ticket, roomID)
	if err != nil {
		writeWSErrorAndClose(conn, "invalid_ticket", "入房凭证无效或已过期")
		return
	}

	room, err := s.store.GetRoom(ctx, roomID)
	if err != nil {
		writeWSErrorAndClose(conn, "room_not_found", "房间不存在或已销毁")
		return
	}

	sessionID, err := generateRandomToken(16)
	if err != nil {
		writeWSErrorAndClose(conn, "internal_error", "会话初始化失败")
		return
	}

	client := hub.NewClient(sessionID, roomID, ticket.IsOwner, func() {
		// Unblock ReadJSON without cutting off writePump before it flushes pending frames.
		_ = conn.SetReadDeadline(time.Now())
	})

	stateFrame, err := s.hub.Join(ctx, room, client)
	if errors.Is(err, hub.ErrRoomFull) {
		writeWSErrorAndClose(conn, "room_full", "房间人数已达上限")
		return
	}
	if err != nil {
		writeWSErrorAndClose(conn, "join_failed", "进入房间失败")
		return
	}
	defer func() {
		leaveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.hub.Leave(leaveCtx, client)
		client.Close()
	}()

	// Send initial room state (including unburned metadata-only envelopes).
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
	if err := conn.WriteJSON(stateFrame); err != nil {
		return
	}

	// Start write pump (serializes all writes & pings to conn).
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		// If writePump exits due to a broken peer write, immediately close client so
		// the read loop unblocks and Hub.Leave updates onlineCount without waiting 45s.
		defer client.Close()
		ticker := time.NewTicker(wsPingInterval)
		defer ticker.Stop()

		flushPending := func() {
			for {
				select {
				case msg := <-client.SendChan():
					_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
					_ = conn.WriteMessage(websocket.TextMessage, msg)
				default:
					return
				}
			}
		}

		for {
			select {
			case msg := <-client.SendChan():
				_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
				if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
					return
				}
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			case <-client.Closed():
				flushPending()
				_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
				_ = conn.WriteMessage(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
				// Re-assert immediate read deadline in case the read loop raced with onClose.
				_ = conn.SetReadDeadline(time.Now())
				return
			}
		}
	}()

	// Read loop
	if !client.IsClosed() {
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		conn.SetPongHandler(func(string) error {
			if client.IsClosed() {
				return nil
			}
			return conn.SetReadDeadline(time.Now().Add(wsPongWait))
		})
	}

	for !client.IsClosed() {
		var frame hub.ClientFrame
		if err := conn.ReadJSON(&frame); err != nil {
			break
		}
		if client.IsClosed() {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))

		opCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		switch frame.Type {
		case "ping":
			raw, _ := json.Marshal(hub.ServerFrame{Type: "pong"})
			client.Enqueue(raw)

		case "send_message":
			err := s.hub.SendMessage(opCtx, client, frame)
			if err != nil {
				enqueueError(client, mapSendError(err))
			}

		case "unseal":
			err := s.hub.UnsealMessage(opCtx, client, frame.MsgID)
			if err != nil {
				enqueueError(client, mapUnsealError(frame.MsgID, err))
			}

		case "destroy_room":
			if !client.IsOwner || frame.OwnerToken == "" {
				enqueueError(client, hub.ServerFrame{Type: "error", Code: "forbidden", Message: "无权销毁房间"})
				cancel()
				continue
			}
			blindKey := s.blind.KeyForRequest(r, "destroy", roomID)
			rlStatus, rlErr := s.store.CheckRateLimit(opCtx, blindKey, s.cfg.MaxAuthFailures)
			if rlErr == nil && rlStatus.Blocked {
				enqueueError(client, hub.ServerFrame{Type: "error", Code: "rate_limited", Message: "操作过于频繁，请稍后再试"})
				cancel()
				continue
			}
			curRoom, gErr := s.store.GetRoom(opCtx, roomID)
			if errors.Is(gErr, store.ErrRoomNotFound) {
				enqueueError(client, hub.ServerFrame{Type: "error", Code: "room_not_found", Message: "房间已不存在或已销毁"})
				cancel()
				continue
			}
			if gErr != nil {
				enqueueError(client, hub.ServerFrame{Type: "error", Code: "store_error", Message: "房间状态查询失败"})
				cancel()
				continue
			}
			if !curRoom.VerifyOwnerToken(frame.OwnerToken) {
				failStatus, fErr := s.store.RecordAuthFailure(opCtx, blindKey, s.cfg.MaxAuthFailures, s.cfg.AuthCooldown)
				if fErr == nil && failStatus.Blocked {
					enqueueError(client, hub.ServerFrame{Type: "error", Code: "rate_limited", Message: "操作过于频繁，请稍后再试"})
				} else {
					enqueueError(client, hub.ServerFrame{Type: "error", Code: "forbidden", Message: "房主凭证无效"})
				}
				cancel()
				continue
			}
			_ = s.store.ResetAuthFailures(opCtx, blindKey)
			_ = s.hub.DestroyRoom(opCtx, roomID, "owner_destroyed")

		default:
			enqueueError(client, hub.ServerFrame{Type: "error", Code: "unknown_event", Message: "不支持的消息类型"})
		}
		cancel()
	}

	client.Close()
	<-writeDone
}

func writeWSErrorAndClose(conn *websocket.Conn, code, msg string) {
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
	_ = conn.WriteJSON(hub.ServerFrame{
		Type:    "error",
		Code:    code,
		Message: msg,
	})
	_ = conn.WriteMessage(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.ClosePolicyViolation, code))
}

func enqueueError(client *hub.Client, frame hub.ServerFrame) {
	raw, err := json.Marshal(frame)
	if err != nil {
		return
	}
	client.Enqueue(raw)
}

func mapSendError(err error) hub.ServerFrame {
	switch {
	case errors.Is(err, hub.ErrNeedPeer):
		return hub.ServerFrame{
			Type:    "error",
			Code:    "need_peer_online",
			Message: "仅在线模式下需至少 2 人同时在线才可发送，请等待对方进入房间",
		}
	case errors.Is(err, store.ErrDuplicateMessageID):
		return hub.ServerFrame{
			Type:    "error",
			Code:    "duplicate_message",
			Message: "重复的消息标识，已拒绝发送",
		}
	case errors.Is(err, store.ErrRoomNotFound):
		return hub.ServerFrame{
			Type:    "error",
			Code:    "room_not_found",
			Message: "房间已不存在或已销毁",
		}
	default:
		return hub.ServerFrame{
			Type:    "error",
			Code:    "invalid_message",
			Message: "消息格式无效或超出大小限制",
		}
	}
}

func mapUnsealError(msgID string, err error) hub.ServerFrame {
	switch {
	case errors.Is(err, store.ErrSenderCannotRead):
		return hub.ServerFrame{
			Type:    "error",
			MsgID:   msgID,
			Code:    "sender_cannot_read",
			Message: "发送方不可拆封自己发出的消息",
		}
	case errors.Is(err, store.ErrAlreadyRead):
		return hub.ServerFrame{
			Type:    "error",
			MsgID:   msgID,
			Code:    "already_read",
			Message: "你已经阅读过该消息，无法重复拆封",
		}
	case errors.Is(err, store.ErrMessageNotFound):
		return hub.ServerFrame{
			Type:    "error",
			MsgID:   msgID,
			Code:    "burned_or_not_found",
			Message: "该消息已焚毁或不存在",
		}
	case errors.Is(err, store.ErrRoomNotFound):
		return hub.ServerFrame{
			Type:    "error",
			MsgID:   msgID,
			Code:    "room_not_found",
			Message: "房间已不存在或已销毁",
		}
	default:
		return hub.ServerFrame{
			Type:    "error",
			MsgID:   msgID,
			Code:    "unseal_failed",
			Message: "拆封失败",
		}
	}
}
