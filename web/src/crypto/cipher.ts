import {
  fromBase64,
  randomBytes,
  toBase64,
  toBufferSource,
  utf8Decode,
  utf8Encode,
  zeroize,
} from './encoding';
import { padToBucket, unpadFromBucket } from './padding';

export const MAX_TEXT_CHARS = 280;
export const MAX_IMAGE_BYTES = 2 * 1024 * 1024; // 2 MiB

export type MessageKind = 'text' | 'image';

export interface DecryptedMessage {
  kind: MessageKind;
  alias: string;
  text?: string;
  imageBytes?: Uint8Array;
  mime?: string;
  sentAt: number;
}

export interface EncryptedWireMessage {
  msgId: string;
  kind: MessageKind;
  salt: string;
  iv: string;
  ciphertext: string;
}

interface InnerHeader {
  v: 1;
  kind: MessageKind;
  alias: string;
  text?: string;
  mime?: string;
  sentAt: number;
}

/** Counts Unicode code points (accurate for CJK and standard emojis). */
export function countTextChars(text: string): number {
  return Array.from(text).length;
}

export function validateTextContent(text: string): void {
  if (!text || text.trim().length === 0) {
    throw new Error('消息内容不能为空');
  }
  const len = countTextChars(text);
  if (len > MAX_TEXT_CHARS) {
    throw new Error(`单条文字不能超过 ${MAX_TEXT_CHARS} 字（当前 ${len} 字）`);
  }
}

export function validateImageBytes(bytes: Uint8Array): void {
  if (!bytes || bytes.byteLength === 0) {
    throw new Error('图片内容为空');
  }
  if (bytes.byteLength > MAX_IMAGE_BYTES) {
    throw new Error('图片压缩后仍超过 2 MB 上限');
  }
}

async function derivePerMessageKey(
  msgRootKey: CryptoKey,
  salt: Uint8Array,
  roomId: string,
  msgId: string
): Promise<CryptoKey> {
  const info = utf8Encode(`subrosa:v1:msg:${roomId}:${msgId}`);
  return crypto.subtle.deriveKey(
    {
      name: 'HKDF',
      hash: 'SHA-256',
      salt: toBufferSource(salt),
      info: toBufferSource(info),
    },
    msgRootKey,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt']
  );
}

function buildAAD(roomId: string, msgId: string, kind: MessageKind): Uint8Array<ArrayBuffer> {
  return toBufferSource(utf8Encode(`subrosa:v1:aad:${roomId}:${msgId}:${kind}`));
}

const ALLOWED_IMAGE_MIMES = new Set(['image/webp', 'image/jpeg', 'image/png']);

function sanitizeImageMime(mime: unknown): string {
  return typeof mime === 'string' && ALLOWED_IMAGE_MIMES.has(mime) ? mime : 'image/webp';
}

function sanitizeInnerAlias(alias: unknown): string {
  if (typeof alias !== 'string') return '匿名星尘';
  const trimmed = alias.trim();
  if (!trimmed) return '匿名星尘';
  return Array.from(trimmed).slice(0, 20).join('');
}

function frameInnerPayload(payload: DecryptedMessage): Uint8Array {
  const safeAlias = sanitizeInnerAlias(payload.alias);
  const header: InnerHeader = {
    v: 1,
    kind: payload.kind,
    alias: safeAlias,
    sentAt: payload.sentAt,
  };
  let binary: Uint8Array = new Uint8Array(0);
  if (payload.kind === 'text') {
    validateTextContent(payload.text ?? '');
    header.text = payload.text;
  } else {
    if (!payload.imageBytes) {
      throw new Error('缺少图片二进制内容');
    }
    validateImageBytes(payload.imageBytes);
    header.mime = sanitizeImageMime(payload.mime);
    binary = payload.imageBytes;
  }

  const headerBytes = utf8Encode(JSON.stringify(header));
  const out = new Uint8Array(4 + headerBytes.byteLength + binary.byteLength);
  const view = new DataView(out.buffer);
  view.setUint32(0, headerBytes.byteLength, false);
  out.set(headerBytes, 4);
  if (binary.byteLength > 0) {
    out.set(binary, 4 + headerBytes.byteLength);
  }
  zeroize(headerBytes);
  return out;
}

function unframeInnerPayload(framed: Uint8Array, expectedKind: MessageKind): DecryptedMessage {
  if (framed.byteLength < 4) {
    throw new Error('解密载荷格式损坏');
  }
  const view = new DataView(framed.buffer, framed.byteOffset, framed.byteLength);
  const headerLen = view.getUint32(0, false);
  if (headerLen === 0 || 4 + headerLen > framed.byteLength) {
    throw new Error('解密载荷头部越界');
  }
  const headerBytes = framed.subarray(4, 4 + headerLen);
  const parsed = JSON.parse(utf8Decode(headerBytes)) as InnerHeader;
  if (parsed.v !== 1 || parsed.kind !== expectedKind) {
    throw new Error('解密载荷版本或类型不匹配');
  }
  if (parsed.kind === 'text') {
    if (typeof parsed.text !== 'string') {
      throw new Error('解密文本载荷格式无效');
    }
    return {
      kind: 'text',
      alias: sanitizeInnerAlias(parsed.alias),
      text: parsed.text,
      sentAt: typeof parsed.sentAt === 'number' && Number.isFinite(parsed.sentAt) ? parsed.sentAt : Date.now(),
    };
  }
  const imageBytes = framed.slice(4 + headerLen);
  validateImageBytes(imageBytes);
  return {
    kind: 'image',
    alias: sanitizeInnerAlias(parsed.alias),
    imageBytes,
    mime: sanitizeImageMime(parsed.mime),
    sentAt: typeof parsed.sentAt === 'number' && Number.isFinite(parsed.sentAt) ? parsed.sentAt : Date.now(),
  };
}

export async function encryptMessage(params: {
  msgRootKey: CryptoKey;
  roomId: string;
  msgId: string;
  payload: DecryptedMessage;
}): Promise<EncryptedWireMessage> {
  const { msgRootKey, roomId, msgId, payload } = params;
  const framed = frameInnerPayload(payload);
  const padded = padToBucket(framed);
  const salt = randomBytes(16);
  const iv = randomBytes(12);

  try {
    const msgKey = await derivePerMessageKey(msgRootKey, salt, roomId, msgId);
    const aad = buildAAD(roomId, msgId, payload.kind);
    const encrypted = await crypto.subtle.encrypt(
      {
        name: 'AES-GCM',
        iv: toBufferSource(iv),
        additionalData: aad,
      },
      msgKey,
      toBufferSource(padded)
    );

    return {
      msgId,
      kind: payload.kind,
      salt: toBase64(salt),
      iv: toBase64(iv),
      ciphertext: toBase64(new Uint8Array(encrypted)),
    };
  } finally {
    zeroize(framed);
    zeroize(padded);
  }
}

export async function decryptMessage(params: {
  msgRootKey: CryptoKey;
  roomId: string;
  msgId: string;
  kind: MessageKind;
  salt: string;
  iv: string;
  ciphertext: string;
}): Promise<DecryptedMessage> {
  const { msgRootKey, roomId, msgId, kind, salt, iv, ciphertext } = params;
  const saltBytes = fromBase64(salt);
  const ivBytes = fromBase64(iv);
  const ctBytes = fromBase64(ciphertext);
  let paddedPlain: Uint8Array | null = null;
  let framed: Uint8Array | null = null;

  try {
    if (saltBytes.byteLength !== 16 || ivBytes.byteLength !== 12) {
      throw new Error('加密参数长度无效');
    }
    const msgKey = await derivePerMessageKey(msgRootKey, saltBytes, roomId, msgId);
    const aad = buildAAD(roomId, msgId, kind);

    const decryptedBuf = await crypto.subtle.decrypt(
      {
        name: 'AES-GCM',
        iv: toBufferSource(ivBytes),
        additionalData: aad,
      },
      msgKey,
      toBufferSource(ctBytes)
    );
    paddedPlain = new Uint8Array(decryptedBuf);
    framed = unpadFromBucket(paddedPlain);
    return unframeInnerPayload(framed, kind);
  } finally {
    zeroize(paddedPlain);
    zeroize(framed);
  }
}
