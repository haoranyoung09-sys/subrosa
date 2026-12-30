/**
 * Fixed-bucket length padding obscures exact text length and image byte size
 * before AES-256-GCM encryption.
 *
 * Every text message (<= 280 chars) fits inside the 2048-byte bucket, so all text
 * messages produce identical ciphertext sizes on the wire.
 */
export const PADDING_BUCKETS = [
  2048,    // 2 KiB  (all text messages)
  65536,   // 64 KiB
  262144,  // 256 KiB
  524288,  // 512 KiB
  1048576, // 1 MiB
  2105344, // 2 MiB + 8 KiB (max 2 MiB compressed image + header)
] as const;

const BUCKET_SET = new Set<number>(PADDING_BUCKETS);
const LENGTH_PREFIX_BYTES = 4;

export function padToBucket(payload: Uint8Array): Uint8Array {
  const required = LENGTH_PREFIX_BYTES + payload.byteLength;
  const bucket = PADDING_BUCKETS.find((size) => size >= required);
  if (!bucket) {
    throw new Error('消息体积超出最大加密分桶限制');
  }
  const out = new Uint8Array(bucket); // zero-initialized; encrypted under AES-GCM
  const view = new DataView(out.buffer, out.byteOffset, out.byteLength);
  view.setUint32(0, payload.byteLength, false);
  out.set(payload, LENGTH_PREFIX_BYTES);
  return out;
}

export function unpadFromBucket(padded: Uint8Array): Uint8Array {
  if (padded.byteLength < LENGTH_PREFIX_BYTES || !BUCKET_SET.has(padded.byteLength)) {
    throw new Error('无效的填充密文长度');
  }
  const view = new DataView(padded.buffer, padded.byteOffset, padded.byteLength);
  const payloadLen = view.getUint32(0, false);
  const maxPayload = padded.byteLength - LENGTH_PREFIX_BYTES;
  if (payloadLen > maxPayload) {
    throw new Error('填充长度前缀损坏');
  }
  for (let i = LENGTH_PREFIX_BYTES + payloadLen; i < padded.byteLength; i++) {
    if (padded[i] !== 0) {
      throw new Error('填充尾部校验失败');
    }
  }
  return padded.slice(LENGTH_PREFIX_BYTES, LENGTH_PREFIX_BYTES + payloadLen);
}
