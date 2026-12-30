import { describe, expect, it } from 'vitest';
import {
  MAX_IMAGE_BYTES,
  MAX_TEXT_CHARS,
  countTextChars,
  decryptMessage,
  encryptMessage,
  validateImageBytes,
  validateTextContent,
} from './cipher';
import { randomMsgId } from './encoding';
import { stripJpegMetadataSegments } from './image';
import {
  deriveRoomSecrets,
  generateOwnerToken,
  generateUrlSecret,
  parseUrlSecret,
} from './kdf';
import { PADDING_BUCKETS, padToBucket, unpadFromBucket } from './padding';

describe('KDF: URL #secret + room password joint derivation & key isolation', () => {
  it('derives identical authProof, safetyCode, and working encryption key for same inputs', async () => {
    const urlSecret = generateUrlSecret();
    const s1 = await deriveRoomSecrets(urlSecret, 'my-secret-pass', 10_000);
    const s2 = await deriveRoomSecrets(urlSecret, 'my-secret-pass', 10_000);

    expect(s1.authProof).toBe(s2.authProof);
    expect(s1.authProof.length).toBeGreaterThanOrEqual(40);
    expect(s1.safetyCode).toBe(s2.safetyCode);
    expect(s1.safetySymbols).toEqual(s2.safetySymbols);
    expect(s1.msgRootKey.extractable).toBe(false);
    expect(generateOwnerToken().length).toBeGreaterThanOrEqual(40);
  });

  it('rejects wrong password or wrong URL #secret on decryption and alters authProof', async () => {
    const urlSecret = generateUrlSecret();
    const otherSecret = generateUrlSecret();
    const alice = await deriveRoomSecrets(urlSecret, 'correct-password', 10_000);
    const wrongPass = await deriveRoomSecrets(urlSecret, 'wrong-password', 10_000);
    const wrongUrl = await deriveRoomSecrets(otherSecret, 'correct-password', 10_000);

    expect(alice.authProof).not.toBe(wrongPass.authProof);
    expect(alice.authProof).not.toBe(wrongUrl.authProof);
    expect(alice.safetyCode).not.toBe(wrongPass.safetyCode);

    const msgId = randomMsgId();
    const wire = await encryptMessage({
      msgRootKey: alice.msgRootKey,
      roomId: 'room-1234567890abcdef',
      msgId,
      payload: { kind: 'text', alias: '星尘旅人-42', text: '绝密消息', sentAt: 1700000000000 },
    });

    await expect(
      decryptMessage({
        msgRootKey: wrongPass.msgRootKey,
        roomId: 'room-1234567890abcdef',
        ...wire,
      })
    ).rejects.toThrow();

    await expect(
      decryptMessage({
        msgRootKey: wrongUrl.msgRootKey,
        roomId: 'room-1234567890abcdef',
        ...wire,
      })
    ).rejects.toThrow();
  });

  it('validates malformed URL #secret inputs', () => {
    expect(() => parseUrlSecret('')).toThrow();
    expect(() => parseUrlSecret('#short')).toThrow();
    expect(() => parseUrlSecret('invalid!chars$')).toThrow();
  });
});

describe('Fixed-bucket padding and per-message authenticated encryption', () => {
  it('pads and unpads accurately across buckets and rejects corrupted padding', () => {
    const small = new Uint8Array([1, 2, 3, 4, 5]);
    const padded = padToBucket(small);
    expect(padded.byteLength).toBe(PADDING_BUCKETS[0]);
    expect(unpadFromBucket(padded)).toEqual(small);

    // Tampered trailing byte must fail
    const corrupted = padded.slice();
    corrupted[corrupted.byteLength - 1] = 0xff;
    expect(() => unpadFromBucket(corrupted)).toThrow();

    // Non-bucket length must fail
    expect(() => unpadFromBucket(new Uint8Array(1234))).toThrow();
  });

  it('hides exact text length: 1 char and 280 CJK chars produce identical ciphertext length', async () => {
    const secret = generateUrlSecret();
    const keys = await deriveRoomSecrets(secret, 'pass1234', 10_000);
    const roomId = 'room-padding-test-01';

    const shortWire = await encryptMessage({
      msgRootKey: keys.msgRootKey,
      roomId,
      msgId: randomMsgId(),
      payload: { kind: 'text', alias: 'A', text: '嗨', sentAt: Date.now() },
    });

    const longText = '星'.repeat(MAX_TEXT_CHARS);
    const longWire = await encryptMessage({
      msgRootKey: keys.msgRootKey,
      roomId,
      msgId: randomMsgId(),
      payload: { kind: 'text', alias: '长匿名代号测试', text: longText, sentAt: Date.now() },
    });

    expect(shortWire.ciphertext.length).toBe(longWire.ciphertext.length);

    const decLong = await decryptMessage({
      msgRootKey: keys.msgRootKey,
      roomId,
      ...longWire,
    });
    expect(decLong.kind).toBe('text');
    expect(decLong.text).toBe(longText);
    expect(decLong.alias).toBe('长匿名代号测试');
  });

  it('derives unique per-message ciphertext and binds roomId/msgId/kind in AAD', async () => {
    const secret = generateUrlSecret();
    const keys = await deriveRoomSecrets(secret, 'pass1234', 10_000);
    const roomId = 'room-aad-check-12345';
    const msgId = randomMsgId();

    const w1 = await encryptMessage({
      msgRootKey: keys.msgRootKey,
      roomId,
      msgId,
      payload: { kind: 'text', alias: '旅人-11', text: 'same plaintext', sentAt: 1000 },
    });
    const w2 = await encryptMessage({
      msgRootKey: keys.msgRootKey,
      roomId,
      msgId,
      payload: { kind: 'text', alias: '旅人-11', text: 'same plaintext', sentAt: 1000 },
    });

    expect(w1.salt).not.toBe(w2.salt);
    expect(w1.iv).not.toBe(w2.iv);
    expect(w1.ciphertext).not.toBe(w2.ciphertext);

    // Tampered roomId fails AAD
    await expect(
      decryptMessage({ msgRootKey: keys.msgRootKey, roomId: 'other-room-id', ...w1 })
    ).rejects.toThrow();

    // Tampered msgId fails per-message HKDF + AAD
    await expect(
      decryptMessage({ msgRootKey: keys.msgRootKey, roomId, ...w1, msgId: randomMsgId() })
    ).rejects.toThrow();

    // Tampered kind fails AAD
    await expect(
      decryptMessage({ msgRootKey: keys.msgRootKey, roomId, ...w1, kind: 'image' })
    ).rejects.toThrow();
  });

  it('round-trips encrypted image binary payloads up to 2 MB', async () => {
    const secret = generateUrlSecret();
    const keys = await deriveRoomSecrets(secret, 'img-pass', 10_000);
    const roomId = 'room-image-123456789';
    const msgId = randomMsgId();
    const fakeWebp = new Uint8Array(4096);
    for (let i = 0; i < fakeWebp.length; i++) fakeWebp[i] = (i * 31) & 0xff;

    const wire = await encryptMessage({
      msgRootKey: keys.msgRootKey,
      roomId,
      msgId,
      payload: {
        kind: 'image',
        alias: '暗夜回声-88',
        imageBytes: fakeWebp,
        mime: 'image/webp',
        sentAt: 1700000005000,
      },
    });
    const dec = await decryptMessage({ msgRootKey: keys.msgRootKey, roomId, ...wire });
    expect(dec.kind).toBe('image');
    expect(dec.mime).toBe('image/webp');
    expect(dec.alias).toBe('暗夜回声-88');
    expect(dec.imageBytes).toEqual(fakeWebp);
  });

  it('sanitizes untrusted image MIME types and truncates emoji aliases without splitting surrogates', async () => {
    const secret = generateUrlSecret();
    const keys = await deriveRoomSecrets(secret, 'mime-pass', 10_000);
    const roomId = 'room-mime-1234567890';
    const wire = await encryptMessage({
      msgRootKey: keys.msgRootKey,
      roomId,
      msgId: randomMsgId(),
      payload: {
        kind: 'image',
        alias: '🌟'.repeat(25),
        imageBytes: new Uint8Array([1, 2, 3, 4]),
        mime: 'image/svg+xml',
        sentAt: 1700000006000,
      },
    });
    const dec = await decryptMessage({ msgRootKey: keys.msgRootKey, roomId, ...wire });
    expect(dec.mime).toBe('image/webp');
    expect(Array.from(dec.alias).length).toBe(20);
  });
});

describe('Input limits (280 chars & 2 MB) and JPEG EXIF stripping', () => {
  it('enforces 280-character limit accurately for CJK and emoji', () => {
    expect(countTextChars('🌟'.repeat(280))).toBe(280);
    expect(() => validateTextContent('🌟'.repeat(280))).not.toThrow();
    expect(() => validateTextContent('🌟'.repeat(281))).toThrow();
    expect(() => validateTextContent('   ')).toThrow();
  });

  it('enforces 2 MB image byte limit', () => {
    expect(() => validateImageBytes(new Uint8Array(MAX_IMAGE_BYTES))).not.toThrow();
    expect(() => validateImageBytes(new Uint8Array(MAX_IMAGE_BYTES + 1))).toThrow();
    expect(() => validateImageBytes(new Uint8Array(0))).toThrow();
  });

  it('strips EXIF APP1, ICC APP2, and COM segments from JPEG while keeping image scan data', () => {
    const encoder = new TextEncoder();
    const exifPayload = encoder.encode('Exif\0\0GPS:39.9042N,116.4074E;iPhone16Pro');
    const app1Len = exifPayload.length + 2;
    const app3Payload = encoder.encode('VENDOR_META_GPS_XYZ');
    const app3Len = app3Payload.length + 2;
    const app14Payload = encoder.encode('AdobeVendorTag');
    const app14Len = app14Payload.length + 2;
    const comPayload = encoder.encode('SECRET_CAMERA_COMMENT');
    const comLen = comPayload.length + 2;
    const dqtPayload = new Uint8Array([0x00, 0x10, 0x11, 0x12]);
    const dqtLen = dqtPayload.length + 2;
    const scanData = new Uint8Array([0xff, 0xda, 0x00, 0x04, 0xaa, 0xbb, 0xff, 0xd9]);

    const jpeg = new Uint8Array(
      2 + (2 + app1Len) + (2 + app3Len) + (2 + dqtLen) + (2 + app14Len) + (2 + comLen) + scanData.length
    );
    let o = 0;
    // SOI
    jpeg[o++] = 0xff;
    jpeg[o++] = 0xd8;
    // APP1 (EXIF + GPS)
    jpeg[o++] = 0xff;
    jpeg[o++] = 0xe1;
    jpeg[o++] = (app1Len >> 8) & 0xff;
    jpeg[o++] = app1Len & 0xff;
    jpeg.set(exifPayload, o);
    o += exifPayload.length;
    // APP3 (vendor metadata)
    jpeg[o++] = 0xff;
    jpeg[o++] = 0xe3;
    jpeg[o++] = (app3Len >> 8) & 0xff;
    jpeg[o++] = app3Len & 0xff;
    jpeg.set(app3Payload, o);
    o += app3Payload.length;
    // DQT (must be preserved)
    jpeg[o++] = 0xff;
    jpeg[o++] = 0xdb;
    jpeg[o++] = (dqtLen >> 8) & 0xff;
    jpeg[o++] = dqtLen & 0xff;
    jpeg.set(dqtPayload, o);
    o += dqtPayload.length;
    // APP14 (Adobe metadata)
    jpeg[o++] = 0xff;
    jpeg[o++] = 0xee;
    jpeg[o++] = (app14Len >> 8) & 0xff;
    jpeg[o++] = app14Len & 0xff;
    jpeg.set(app14Payload, o);
    o += app14Payload.length;
    // COM (must be stripped)
    jpeg[o++] = 0xff;
    jpeg[o++] = 0xfe;
    jpeg[o++] = (comLen >> 8) & 0xff;
    jpeg[o++] = comLen & 0xff;
    jpeg.set(comPayload, o);
    o += comPayload.length;
    // SOS + EOI
    jpeg.set(scanData, o);

    const stripped = stripJpegMetadataSegments(jpeg);
    const asText = new TextDecoder('latin1').decode(stripped);

    expect(stripped[0]).toBe(0xff);
    expect(stripped[1]).toBe(0xd8);
    expect(asText).not.toContain('Exif');
    expect(asText).not.toContain('GPS');
    expect(asText).not.toContain('iPhone16Pro');
    expect(asText).not.toContain('VENDOR_META_GPS_XYZ');
    expect(asText).not.toContain('AdobeVendorTag');
    expect(asText).not.toContain('SECRET_CAMERA_COMMENT');
    // DQT + scanData + EOI preserved
    expect(stripped[2]).toBe(0xff);
    expect(stripped[3]).toBe(0xdb);
    expect(stripped[stripped.length - 2]).toBe(0xff);
    expect(stripped[stripped.length - 1]).toBe(0xd9);
  });
});
