package store

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	keyPrefixRoom        = "sb:room:"
	keyPrefixRoomMsgs    = "sb:rmsg:"
	keyPrefixRoomTickets = "sb:rtkt:"
	keyPrefixMsg         = "sb:msg:"
	keyPrefixReaders     = "sb:mrd:"
	keyPrefixTicket      = "sb:tkt:"
	keyPrefixRLFail      = "sb:rl:fail:"
	keyPrefixRLLock      = "sb:rl:lock:"
)

// RedisStore implements Store on top of an ephemeral (non-persistent) Redis instance
// using atomic Lua scripts for read-once burn, single-use tickets, and rate limiting.
type RedisStore struct {
	client *redis.Client
	own    bool
}

// NewRedisStore dials a Redis server and verifies connectivity with Ping.
func NewRedisStore(ctx context.Context, addr, password string, db int) (*RedisStore, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,
	})
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redis ping failed: %w", err)
	}
	return &RedisStore{client: client, own: true}, nil
}

// NewRedisStoreWithClient wraps an existing go-redis client (useful with miniredis in tests).
func NewRedisStoreWithClient(client *redis.Client) *RedisStore {
	return &RedisStore{client: client, own: false}
}

func roomKey(roomID string) string          { return keyPrefixRoom + roomID }
func roomMsgsKey(roomID string) string      { return keyPrefixRoomMsgs + roomID }
func roomTicketsKey(roomID string) string   { return keyPrefixRoomTickets + roomID }
func msgKey(roomID, msgID string) string    { return keyPrefixMsg + roomID + ":" + msgID }
func readerKey(roomID, msgID string) string { return keyPrefixReaders + roomID + ":" + msgID }
func ticketKey(token string) string         { return keyPrefixTicket + token }
func rlFailKey(blindKey string) string      { return keyPrefixRLFail + blindKey }
func rlLockKey(blindKey string) string      { return keyPrefixRLLock + blindKey }

func ttlMillis(expiresAt time.Time) int64 {
	d := time.Until(expiresAt).Milliseconds()
	if d < 1 {
		return 1
	}
	return d
}

var (
	scriptTouchRoom = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then
	return 0
end
local targetTTL = tonumber(ARGV[1])
local curTTL = redis.call('PTTL', KEYS[1])
if curTTL < targetTTL then
	redis.call('PEXPIRE', KEYS[1], targetTTL)
	redis.call('HSET', KEYS[1], 'eat', ARGV[2])
	if redis.call('EXISTS', KEYS[2]) == 1 then
		redis.call('PEXPIRE', KEYS[2], targetTTL)
	end
end
return 1
`)

	scriptDestroyRoom = redis.NewScript(`
local msgIDs = redis.call('SMEMBERS', KEYS[2])
for _, id in ipairs(msgIDs) do
	redis.call('DEL', ARGV[1] .. id, ARGV[2] .. id)
end
local tkts = redis.call('SMEMBERS', KEYS[3])
for _, tok in ipairs(tkts) do
	redis.call('DEL', ARGV[3] .. tok)
end
redis.call('DEL', KEYS[3], KEYS[2], KEYS[1])
return 1
`)

	scriptConsumeTicket = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then
	return {'ERR'}
end
local vals = redis.call('HMGET', KEYS[1], 'room_id', 'is_owner', 'eat')
redis.call('DEL', KEYS[1])
if vals[1] ~= false and vals[1] ~= '' then
	redis.call('SREM', ARGV[2] .. vals[1], ARGV[1])
end
return {'OK', vals[1] or '', vals[2] or '0', vals[3] or '0'}
`)

	scriptSaveMessage = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then
	return 'ERR_NO_ROOM'
end
if redis.call('EXISTS', KEYS[2]) == 1 then
	return 'ERR_DUP'
end
redis.call('HSET', KEYS[2],
	'sender', ARGV[1],
	'kind', ARGV[2],
	'salt', ARGV[3],
	'iv', ARGV[4],
	'ct', ARGV[5],
	'total', ARGV[6],
	'rem', ARGV[7],
	'cat', ARGV[8],
	'eat', ARGV[9]
)
local ttlMs = tonumber(ARGV[10])
redis.call('PEXPIRE', KEYS[2], ttlMs)
redis.call('SADD', KEYS[3], ARGV[11])
local rttl = redis.call('PTTL', KEYS[1])
if rttl > 0 then
	local idxTTL = math.max(rttl, ttlMs)
	redis.call('PEXPIRE', KEYS[3], idxTTL)
else
	redis.call('PEXPIRE', KEYS[3], ttlMs)
end
return 'OK'
`)

	scriptUnsealMessage = redis.NewScript(`
if redis.call('EXISTS', KEYS[4]) == 0 then
	return {'ERR_NO_ROOM'}
end
if redis.call('EXISTS', KEYS[1]) == 0 then
	redis.call('SREM', KEYS[3], ARGV[2])
	return {'ERR_NOT_FOUND'}
end
local sender = redis.call('HGET', KEYS[1], 'sender')
if sender ~= false and sender ~= '' and sender == ARGV[1] then
	return {'ERR_SENDER'}
end
if redis.call('SISMEMBER', KEYS[2], ARGV[1]) == 1 then
	return {'ERR_ALREADY_READ'}
end
local rem = tonumber(redis.call('HGET', KEYS[1], 'rem') or '0')
if rem <= 0 then
	redis.call('DEL', KEYS[1], KEYS[2])
	redis.call('SREM', KEYS[3], ARGV[2])
	return {'ERR_NOT_FOUND'}
end
local vals = redis.call('HMGET', KEYS[1], 'kind', 'salt', 'iv', 'ct', 'total', 'cat')
local newRem = rem - 1
local burned = '0'
if newRem <= 0 then
	redis.call('DEL', KEYS[1], KEYS[2])
	redis.call('SREM', KEYS[3], ARGV[2])
	burned = '1'
else
	redis.call('HSET', KEYS[1], 'rem', tostring(newRem))
	redis.call('SADD', KEYS[2], ARGV[1])
	local pttl = redis.call('PTTL', KEYS[1])
	if pttl > 0 then
		redis.call('PEXPIRE', KEYS[2], pttl)
	end
end
return {'OK', vals[1] or '', vals[2] or '', vals[3] or '', vals[4] or '', vals[5] or '0', tostring(newRem), burned, vals[6] or '0'}
`)

	scriptRecordAuthFailure = redis.NewScript(`
local lockTTL = redis.call('PTTL', KEYS[1])
if lockTTL > 0 then
	return {1, tonumber(ARGV[1]), lockTTL}
end
local fails = redis.call('INCR', KEYS[2])
local cooldownMs = tonumber(ARGV[2])
redis.call('PEXPIRE', KEYS[2], cooldownMs)
local maxF = tonumber(ARGV[1])
if fails >= maxF then
	redis.call('SET', KEYS[1], '1', 'PX', cooldownMs)
	redis.call('DEL', KEYS[2])
	return {1, maxF, cooldownMs}
end
return {0, fails, 0}
`)
)

func (s *RedisStore) CreateRoom(ctx context.Context, room *Room) error {
	rk := roomKey(room.ID)
	ttlMs := ttlMillis(room.ExpiresAt)
	pipe := s.client.TxPipeline()
	pipe.HSet(ctx, rk,
		"mode", string(room.Mode),
		"max_members", room.MaxMembers,
		"offline_ttl_ms", room.OfflineTTL.Milliseconds(),
		"auth_salt", hex.EncodeToString(room.AuthSalt),
		"auth_hash", hex.EncodeToString(room.AuthHash),
		"owner_salt", hex.EncodeToString(room.OwnerSalt),
		"owner_hash", hex.EncodeToString(room.OwnerHash),
		"cat", room.CreatedAt.UnixMilli(),
		"eat", room.ExpiresAt.UnixMilli(),
	)
	pipe.PExpire(ctx, rk, time.Duration(ttlMs)*time.Millisecond)
	_, err := pipe.Exec(ctx)
	return err
}

func (s *RedisStore) GetRoom(ctx context.Context, roomID string) (*Room, error) {
	vals, err := s.client.HGetAll(ctx, roomKey(roomID)).Result()
	if err != nil {
		return nil, err
	}
	if len(vals) == 0 {
		return nil, ErrRoomNotFound
	}
	maxMembers, _ := strconv.Atoi(vals["max_members"])
	offlineTTLMs, _ := strconv.ParseInt(vals["offline_ttl_ms"], 10, 64)
	catMs, _ := strconv.ParseInt(vals["cat"], 10, 64)
	eatMs, _ := strconv.ParseInt(vals["eat"], 10, 64)
	authSalt, _ := hex.DecodeString(vals["auth_salt"])
	authHash, _ := hex.DecodeString(vals["auth_hash"])
	ownerSalt, _ := hex.DecodeString(vals["owner_salt"])
	ownerHash, _ := hex.DecodeString(vals["owner_hash"])

	return &Room{
		ID:         roomID,
		Mode:       RoomMode(vals["mode"]),
		MaxMembers: maxMembers,
		OfflineTTL: time.Duration(offlineTTLMs) * time.Millisecond,
		AuthSalt:   authSalt,
		AuthHash:   authHash,
		OwnerSalt:  ownerSalt,
		OwnerHash:  ownerHash,
		CreatedAt:  time.UnixMilli(catMs),
		ExpiresAt:  time.UnixMilli(eatMs),
	}, nil
}

func (s *RedisStore) TouchRoom(ctx context.Context, roomID string, newExpiresAt time.Time) error {
	ttlMs := ttlMillis(newExpiresAt)
	res, err := scriptTouchRoom.Run(ctx, s.client,
		[]string{roomKey(roomID), roomMsgsKey(roomID)},
		ttlMs, strconv.FormatInt(newExpiresAt.UnixMilli(), 10),
	).Int()
	if err != nil {
		return err
	}
	if res == 0 {
		return ErrRoomNotFound
	}
	return nil
}

func (s *RedisStore) DestroyRoom(ctx context.Context, roomID string) error {
	msgPrefix := keyPrefixMsg + roomID + ":"
	mrdPrefix := keyPrefixReaders + roomID + ":"
	return scriptDestroyRoom.Run(ctx, s.client,
		[]string{roomKey(roomID), roomMsgsKey(roomID), roomTicketsKey(roomID)},
		msgPrefix, mrdPrefix, keyPrefixTicket,
	).Err()
}

func (s *RedisStore) SaveJoinTicket(ctx context.Context, ticket *JoinTicket) error {
	tk := ticketKey(ticket.Token)
	rtk := roomTicketsKey(ticket.RoomID)
	isOwner := "0"
	if ticket.IsOwner {
		isOwner = "1"
	}
	ttlMs := ttlMillis(ticket.ExpiresAt)
	ttlDur := time.Duration(ttlMs) * time.Millisecond
	pipe := s.client.TxPipeline()
	pipe.HSet(ctx, tk,
		"room_id", ticket.RoomID,
		"is_owner", isOwner,
		"eat", ticket.ExpiresAt.UnixMilli(),
	)
	pipe.PExpire(ctx, tk, ttlDur)
	pipe.SAdd(ctx, rtk, ticket.Token)
	pipe.PExpire(ctx, rtk, ttlDur)
	_, err := pipe.Exec(ctx)
	return err
}

func (s *RedisStore) ConsumeJoinTicket(ctx context.Context, token, roomID string) (*JoinTicket, error) {
	raw, err := scriptConsumeTicket.Run(ctx, s.client, []string{ticketKey(token)}, token, keyPrefixRoomTickets).StringSlice()
	if err != nil {
		return nil, err
	}
	if len(raw) < 4 || raw[0] != "OK" {
		return nil, ErrTicketInvalid
	}
	if raw[1] != roomID {
		return nil, ErrTicketInvalid
	}
	eatMs, _ := strconv.ParseInt(raw[3], 10, 64)
	return &JoinTicket{
		Token:     token,
		RoomID:    raw[1],
		IsOwner:   raw[2] == "1",
		ExpiresAt: time.UnixMilli(eatMs),
	}, nil
}

func (s *RedisStore) SaveMessage(ctx context.Context, msg *Message) error {
	ttlMs := ttlMillis(msg.ExpiresAt)
	status, err := scriptSaveMessage.Run(ctx, s.client,
		[]string{roomKey(msg.RoomID), msgKey(msg.RoomID, msg.ID), roomMsgsKey(msg.RoomID)},
		msg.SenderSessionID,
		string(msg.Kind),
		msg.Salt,
		msg.IV,
		msg.Ciphertext,
		msg.TotalReads,
		msg.RemainingReads,
		msg.CreatedAt.UnixMilli(),
		msg.ExpiresAt.UnixMilli(),
		ttlMs,
		msg.ID,
	).Text()
	if err != nil {
		return err
	}
	switch status {
	case "OK":
		return nil
	case "ERR_NO_ROOM":
		return ErrRoomNotFound
	case "ERR_DUP":
		return ErrDuplicateMessageID
	default:
		return fmt.Errorf("unexpected SaveMessage result: %s", status)
	}
}

func (s *RedisStore) ListEnvelopes(ctx context.Context, roomID string) ([]*Envelope, error) {
	exists, err := s.client.Exists(ctx, roomKey(roomID)).Result()
	if err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, ErrRoomNotFound
	}
	msgIDs, err := s.client.SMembers(ctx, roomMsgsKey(roomID)).Result()
	if err != nil {
		return nil, err
	}
	if len(msgIDs) == 0 {
		return []*Envelope{}, nil
	}

	pipe := s.client.Pipeline()
	cmds := make([]*redis.SliceCmd, len(msgIDs))
	for i, id := range msgIDs {
		cmds[i] = pipe.HMGet(ctx, msgKey(roomID, id), "sender", "kind", "total", "rem", "cat", "eat")
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}

	envelopes := make([]*Envelope, 0, len(msgIDs))
	var staleIDs []any
	for i, id := range msgIDs {
		vals, err := cmds[i].Result()
		if err != nil || len(vals) < 6 || vals[1] == nil {
			staleIDs = append(staleIDs, id)
			continue
		}
		sender, _ := vals[0].(string)
		kindStr, _ := vals[1].(string)
		totalStr, _ := vals[2].(string)
		remStr, _ := vals[3].(string)
		catStr, _ := vals[4].(string)
		eatStr, _ := vals[5].(string)

		total, _ := strconv.Atoi(totalStr)
		rem, _ := strconv.Atoi(remStr)
		if rem <= 0 {
			staleIDs = append(staleIDs, id)
			continue
		}
		catMs, _ := strconv.ParseInt(catStr, 10, 64)
		eatMs, _ := strconv.ParseInt(eatStr, 10, 64)

		envelopes = append(envelopes, &Envelope{
			ID:              id,
			RoomID:          roomID,
			SenderSessionID: sender,
			Kind:            MessageKind(kindStr),
			TotalReads:      total,
			RemainingReads:  rem,
			CreatedAt:       time.UnixMilli(catMs),
			ExpiresAt:       time.UnixMilli(eatMs),
		})
	}
	if len(staleIDs) > 0 {
		_ = s.client.SRem(ctx, roomMsgsKey(roomID), staleIDs...).Err()
	}

	sort.Slice(envelopes, func(i, j int) bool {
		if !envelopes[i].CreatedAt.Equal(envelopes[j].CreatedAt) {
			return envelopes[i].CreatedAt.Before(envelopes[j].CreatedAt)
		}
		return envelopes[i].ID < envelopes[j].ID
	})
	return envelopes, nil
}

func (s *RedisStore) UnsealMessage(ctx context.Context, roomID, msgID, readerSessionID string) (*UnsealResult, error) {
	raw, err := scriptUnsealMessage.Run(ctx, s.client,
		[]string{
			msgKey(roomID, msgID),
			readerKey(roomID, msgID),
			roomMsgsKey(roomID),
			roomKey(roomID),
		},
		readerSessionID,
		msgID,
	).StringSlice()
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, ErrMessageNotFound
	}
	switch raw[0] {
	case "ERR_NO_ROOM":
		return nil, ErrRoomNotFound
	case "ERR_NOT_FOUND":
		return nil, ErrMessageNotFound
	case "ERR_SENDER":
		return nil, ErrSenderCannotRead
	case "ERR_ALREADY_READ":
		return nil, ErrAlreadyRead
	case "OK":
		if len(raw) < 9 {
			return nil, fmt.Errorf("malformed UnsealMessage response")
		}
		total, _ := strconv.Atoi(raw[5])
		rem, _ := strconv.Atoi(raw[6])
		catMs, _ := strconv.ParseInt(raw[8], 10, 64)
		return &UnsealResult{
			MessageID:      msgID,
			Kind:           MessageKind(raw[1]),
			Salt:           raw[2],
			IV:             raw[3],
			Ciphertext:     raw[4],
			TotalReads:     total,
			RemainingReads: rem,
			Burned:         raw[7] == "1",
			CreatedAt:      time.UnixMilli(catMs),
		}, nil
	default:
		return nil, fmt.Errorf("unexpected UnsealMessage status: %s", raw[0])
	}
}

func (s *RedisStore) CheckRateLimit(ctx context.Context, blindKey string, maxFailures int) (*RateLimitStatus, error) {
	pttl, err := s.client.PTTL(ctx, rlLockKey(blindKey)).Result()
	if err != nil {
		return nil, err
	}
	if pttl > 0 {
		return &RateLimitStatus{
			Blocked:           true,
			Attempts:          maxFailures,
			RemainingAttempts: 0,
			RetryAfter:        pttl,
		}, nil
	}
	fails, err := s.client.Get(ctx, rlFailKey(blindKey)).Int()
	if errors.Is(err, redis.Nil) {
		return &RateLimitStatus{
			Blocked:           false,
			Attempts:          0,
			RemainingAttempts: maxFailures,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	rem := maxFailures - fails
	if rem < 0 {
		rem = 0
	}
	return &RateLimitStatus{
		Blocked:           false,
		Attempts:          fails,
		RemainingAttempts: rem,
	}, nil
}

func (s *RedisStore) RecordAuthFailure(ctx context.Context, blindKey string, maxFailures int, cooldown time.Duration) (*RateLimitStatus, error) {
	cooldownMs := cooldown.Milliseconds()
	if cooldownMs < 1 {
		cooldownMs = 1
	}
	vals, err := scriptRecordAuthFailure.Run(ctx, s.client,
		[]string{rlLockKey(blindKey), rlFailKey(blindKey)},
		maxFailures, cooldownMs,
	).Int64Slice()
	if err != nil {
		return nil, err
	}
	if len(vals) < 3 {
		return nil, fmt.Errorf("malformed rate limit result")
	}
	blocked := vals[0] == 1
	attempts := int(vals[1])
	retryMs := vals[2]
	rem := maxFailures - attempts
	if blocked || rem < 0 {
		rem = 0
	}
	return &RateLimitStatus{
		Blocked:           blocked,
		Attempts:          attempts,
		RemainingAttempts: rem,
		RetryAfter:        time.Duration(retryMs) * time.Millisecond,
	}, nil
}

func (s *RedisStore) ResetAuthFailures(ctx context.Context, blindKey string) error {
	return s.client.Del(ctx, rlFailKey(blindKey), rlLockKey(blindKey)).Err()
}

func (s *RedisStore) Close() error {
	if s.own && s.client != nil {
		return s.client.Close()
	}
	return nil
}
