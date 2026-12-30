import type { MessageKind } from '../crypto/cipher';

export type RoomMode = 'online_only' | 'offline_mailbox';

export type OfflineTTLSec = 3600 | 21600 | 86400;

export interface CreateRoomResponse {
  roomId: string;
  mode: RoomMode;
  maxMembers: number;
  offlineTtlSec: number;
  expiresAt: number;
}

export interface RoomMetaResponse {
  roomId: string;
  mode: RoomMode;
  maxMembers: number;
  onlineCount: number;
  isFull: boolean;
  offlineTtlSec: number;
  expiresAt: number;
}

export interface JoinRoomResponse {
  ticket: string;
  roomId: string;
  mode: RoomMode;
  maxMembers: number;
  onlineCount: number;
  offlineTtlSec: number;
  isOwner: boolean;
}

export interface EnvelopeDTO {
  msgId: string;
  kind: MessageKind;
  isSelf: boolean;
  totalReads: number;
  remainingReads: number;
  createdAt: number;
  expiresAt: number;
}

export interface ServerFrame {
  type:
    | 'room_state'
    | 'presence'
    | 'envelope'
    | 'unseal_result'
    | 'envelope_updated'
    | 'envelope_burned'
    | 'room_destroyed'
    | 'pong'
    | 'error';
  roomId?: string;
  mode?: RoomMode;
  maxMembers?: number;
  onlineCount?: number;
  offlineTtlSec?: number;
  isOwner?: boolean;
  envelopes?: EnvelopeDTO[];
  envelope?: EnvelopeDTO;
  msgId?: string;
  kind?: MessageKind;
  salt?: string;
  iv?: string;
  ciphertext?: string;
  totalReads?: number;
  remainingReads?: number;
  burned?: boolean;
  createdAt?: number;
  reason?: string;
  code?: string;
  message?: string;
}

export interface ApiErrorBody {
  error: string;
  attemptsRemaining?: number;
  retryAfterSec?: number;
  onlineCount?: number;
  maxMembers?: number;
}
