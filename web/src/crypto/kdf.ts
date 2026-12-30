import {
  concatBytes,
  fromBase64Url,
  randomBytes,
  toBase64Url,
  toBufferSource,
  utf8Encode,
  zeroize,
} from './encoding';

export const URL_SECRET_BYTES = 32;
export const DEFAULT_PBKDF2_ITERATIONS = 210_000;

const MASTER_SALT_PREFIX = utf8Encode('subrosa:v1:master:');
const INFO_AUTH_PROOF = utf8Encode('subrosa:v1:auth-proof');
const INFO_MSG_ROOT_KEY = utf8Encode('subrosa:v1:msg-root-key');
const INFO_SAFETY_FP = utf8Encode('subrosa:v1:safety-fingerprint');

const COSMIC_SYMBOLS = [
  '✦', '✧', '◈', '◇', '❖', '✶', '✹', '❂',
  '☾', '☀', '☄', '★', '☆', '⬡', '⬢', '⟐',
] as const;

export interface DerivedRoomSecrets {
  /** Verifier proof sent to the blind relay (server further hashes it; cannot derive msgRootKey). */
  authProof: string;
  /** Non-extractable HKDF root key used to derive per-message AES-256-GCM keys; never leaves memory. */
  msgRootKey: CryptoKey;
  /** Human-verifiable safety fingerprint hex groups (e.g. 4F9A-82C1-E7B0-3D55). */
  safetyCode: string;
  /** Human-verifiable 4-symbol visual fingerprint. */
  safetySymbols: string[];
}

export function generateUrlSecret(): string {
  return toBase64Url(randomBytes(URL_SECRET_BYTES));
}

export function generateOwnerToken(): string {
  return toBase64Url(randomBytes(32));
}

export function parseUrlSecret(secret: string): Uint8Array {
  const trimmed = secret.trim().replace(/^#/, '');
  if (!trimmed) {
    throw new Error('缺少链接中的端到端密钥 (#fragment)');
  }
  const decoded = fromBase64Url(trimmed);
  if (decoded.byteLength !== URL_SECRET_BYTES) {
    zeroize(decoded);
    throw new Error('链接密钥长度无效或已损坏');
  }
  return decoded;
}

/**
 * Jointly derives independent subkeys from the URL #fragment secret + room password:
 *   master = PBKDF2-SHA256(roomPassword, "subrosa:v1:master:" || urlSecret, iterations)
 *   authProof       = HKDF(master, salt=urlSecret, info="subrosa:v1:auth-proof")
 *   msgRootKey      = HKDF(master, salt=urlSecret, info="subrosa:v1:msg-root-key") [non-extractable]
 *   safetyCode/Sym  = HKDF(master, salt=urlSecret, info="subrosa:v1:safety-fingerprint")
 */
export async function deriveRoomSecrets(
  urlSecret: string,
  roomPassword: string,
  iterations: number = DEFAULT_PBKDF2_ITERATIONS
): Promise<DerivedRoomSecrets> {
  if (!roomPassword || roomPassword.length === 0) {
    throw new Error('请输入房间密码');
  }

  const secretBytes = parseUrlSecret(urlSecret);
  const passwordBytes = utf8Encode(roomPassword);
  const masterSalt = concatBytes(MASTER_SALT_PREFIX, secretBytes);
  let masterRaw: Uint8Array | null = null;
  let authRaw: Uint8Array | null = null;
  let rootRaw: Uint8Array | null = null;
  let fpRaw: Uint8Array | null = null;

  try {
    const pbkdf2Key = await crypto.subtle.importKey(
      'raw',
      toBufferSource(passwordBytes),
      'PBKDF2',
      false,
      ['deriveBits']
    );

    const masterBits = await crypto.subtle.deriveBits(
      {
        name: 'PBKDF2',
        hash: 'SHA-256',
        salt: toBufferSource(masterSalt),
        iterations,
      },
      pbkdf2Key,
      256
    );
    masterRaw = new Uint8Array(masterBits);

    const masterHkdf = await crypto.subtle.importKey(
      'raw',
      toBufferSource(masterRaw),
      'HKDF',
      false,
      ['deriveBits']
    );

    const hkdfSalt = toBufferSource(secretBytes);

    const [authBits, rootBits, fpBits] = await Promise.all([
      crypto.subtle.deriveBits(
        { name: 'HKDF', hash: 'SHA-256', salt: hkdfSalt, info: toBufferSource(INFO_AUTH_PROOF) },
        masterHkdf,
        256
      ),
      crypto.subtle.deriveBits(
        { name: 'HKDF', hash: 'SHA-256', salt: hkdfSalt, info: toBufferSource(INFO_MSG_ROOT_KEY) },
        masterHkdf,
        256
      ),
      crypto.subtle.deriveBits(
        { name: 'HKDF', hash: 'SHA-256', salt: hkdfSalt, info: toBufferSource(INFO_SAFETY_FP) },
        masterHkdf,
        128
      ),
    ]);

    authRaw = new Uint8Array(authBits);
    rootRaw = new Uint8Array(rootBits);
    fpRaw = new Uint8Array(fpBits);

    // Import msgRootKey as non-extractable HKDF key so raw bytes never persist in JS heap.
    const msgRootKey = await crypto.subtle.importKey(
      'raw',
      toBufferSource(rootRaw),
      'HKDF',
      false,
      ['deriveKey']
    );

    const authProof = toBase64Url(authRaw);
    const { safetyCode, safetySymbols } = formatFingerprint(fpRaw);

    return {
      authProof,
      msgRootKey,
      safetyCode,
      safetySymbols,
    };
  } finally {
    zeroize(secretBytes);
    zeroize(passwordBytes);
    zeroize(masterSalt);
    zeroize(masterRaw);
    zeroize(authRaw);
    zeroize(rootRaw);
    zeroize(fpRaw);
  }
}

function formatFingerprint(fp: Uint8Array): { safetyCode: string; safetySymbols: string[] } {
  const hexGroups: string[] = [];
  for (let i = 0; i < 8; i += 2) {
    const g =
      fp[i].toString(16).padStart(2, '0').toUpperCase() +
      fp[i + 1].toString(16).padStart(2, '0').toUpperCase();
    hexGroups.push(g);
  }
  const safetySymbols: string[] = [];
  for (let i = 8; i < 12; i++) {
    safetySymbols.push(COSMIC_SYMBOLS[fp[i] % COSMIC_SYMBOLS.length]);
  }
  return {
    safetyCode: hexGroups.join('-'),
    safetySymbols,
  };
}
