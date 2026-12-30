import type { EncryptedWireMessage } from '../crypto/cipher';
import type {
  ApiErrorBody,
  CreateRoomResponse,
  JoinRoomResponse,
  OfflineTTLSec,
  RoomMetaResponse,
  RoomMode,
  ServerFrame,
} from './types';

export class ApiRequestError extends Error {
  status: number;
  body: ApiErrorBody;

  constructor(status: number, body: ApiErrorBody) {
    super(body.error || `HTTP ${status}`);
    this.status = status;
    this.body = body;
  }
}

async function parseResponse<T>(res: Response): Promise<T> {
  const data = (await res.json().catch(() => ({}))) as T & ApiErrorBody;
  if (!res.ok) {
    throw new ApiRequestError(res.status, data as ApiErrorBody);
  }
  return data;
}

export async function createRoom(params: {
  mode: RoomMode;
  maxMembers: number;
  offlineTtlSec: OfflineTTLSec;
  authProof: string;
  ownerToken: string;
}): Promise<CreateRoomResponse> {
  const res = await fetch('/api/rooms', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'omit',
    cache: 'no-store',
    referrerPolicy: 'no-referrer',
    body: JSON.stringify(params),
  });
  return parseResponse<CreateRoomResponse>(res);
}

export async function fetchRoomMeta(roomId: string): Promise<RoomMetaResponse> {
  const res = await fetch(`/api/rooms/${encodeURIComponent(roomId)}/meta`, {
    method: 'GET',
    credentials: 'omit',
    cache: 'no-store',
    referrerPolicy: 'no-referrer',
  });
  return parseResponse<RoomMetaResponse>(res);
}

export async function joinRoom(params: {
  roomId: string;
  authProof: string;
  ownerToken?: string;
}): Promise<JoinRoomResponse> {
  const res = await fetch(`/api/rooms/${encodeURIComponent(params.roomId)}/join`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'omit',
    cache: 'no-store',
    referrerPolicy: 'no-referrer',
    body: JSON.stringify({
      authProof: params.authProof,
      ownerToken: params.ownerToken || undefined,
    }),
  });
  return parseResponse<JoinRoomResponse>(res);
}

export async function destroyRoom(roomId: string, ownerToken: string): Promise<void> {
  const res = await fetch(`/api/rooms/${encodeURIComponent(roomId)}/destroy`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'omit',
    cache: 'no-store',
    referrerPolicy: 'no-referrer',
    body: JSON.stringify({ ownerToken }),
  });
  await parseResponse<{ destroyed: boolean }>(res);
}

export interface RoomSocketCallbacks {
  onFrame: (frame: ServerFrame) => void;
  onClose: (event: CloseEvent) => void;
  onError: () => void;
}

export class RoomSocket {
  private ws: WebSocket | null = null;
  private pingTimer: number | null = null;

  connect(roomId: string, ticket: string, cb: RoomSocketCallbacks): void {
    this.close();
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const url = `${proto}//${window.location.host}/ws/${encodeURIComponent(roomId)}`;
    const ws = new WebSocket(url);
    this.ws = ws;

    ws.onopen = () => {
      // Authenticate via first frame (never in URL query string).
      ws.send(JSON.stringify({ type: 'auth', ticket }));
      this.pingTimer = window.setInterval(() => {
        if (ws.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify({ type: 'ping' }));
        }
      }, 20_000);
    };

    ws.onmessage = (evt) => {
      try {
        const frame = JSON.parse(String(evt.data)) as ServerFrame;
        cb.onFrame(frame);
      } catch {
        // Ignore malformed frame
      }
    };

    ws.onerror = () => {
      cb.onError();
    };

    ws.onclose = (evt) => {
      this.clearPing();
      cb.onClose(evt);
    };
  }

  sendMessage(wire: EncryptedWireMessage): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      throw new Error('连接已断开，无法发送');
    }
    this.ws.send(
      JSON.stringify({
        type: 'send_message',
        msgId: wire.msgId,
        kind: wire.kind,
        salt: wire.salt,
        iv: wire.iv,
        ciphertext: wire.ciphertext,
      })
    );
  }

  requestUnseal(msgId: string): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      throw new Error('连接已断开，无法拆封');
    }
    this.ws.send(JSON.stringify({ type: 'unseal', msgId }));
  }

  close(): void {
    this.clearPing();
    if (this.ws) {
      try {
        this.ws.onopen = null;
        this.ws.onmessage = null;
        this.ws.onerror = null;
        this.ws.onclose = null;
        this.ws.close(1000, 'client_closed');
      } catch {
        // Ignore close errors
      }
      this.ws = null;
    }
  }

  private clearPing(): void {
    if (this.pingTimer !== null) {
      window.clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }
}
