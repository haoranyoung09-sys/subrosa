export const REVEAL_DURATION_MS = 20_000; // 20 seconds timed visibility
export const DOUBLE_ESC_WINDOW_MS = 500; // 2x Esc within 500ms triggers emergency panic wipe

export interface DoubleEscDetector {
  handleKey(key: string, nowMs?: number): boolean;
  reset(): void;
}

/**
 * Pure controller detecting double-Escape key presses within windowMs.
 * Triggers immediate emergency screen wipe & memory scrub.
 */
export function createDoubleEscDetector(
  onTrigger: () => void,
  windowMs: number = DOUBLE_ESC_WINDOW_MS
): DoubleEscDetector {
  let lastEscAt = -Infinity;

  return {
    handleKey(key: string, nowMs: number = Date.now()): boolean {
      if (key !== 'Escape') {
        lastEscAt = -Infinity;
        return false;
      }
      if (nowMs - lastEscAt <= windowMs) {
        lastEscAt = -Infinity;
        onTrigger();
        return true;
      }
      lastEscAt = nowMs;
      return false;
    },
    reset() {
      lastEscAt = -Infinity;
    },
  };
}

export interface BurnCountdown {
  readonly expiresAtMs: number;
  readonly durationMs: number;
  remainingMs(nowMs?: number): number;
  progressRatio(nowMs?: number): number;
  isExpired(nowMs?: number): boolean;
}

/**
 * Wall-clock anchored burn timer. Continues ticking even when the page is
 * blurred/hidden behind the PrivacyShield so backgrounding cannot extend reading time.
 */
export function createBurnCountdown(
  durationMs: number = REVEAL_DURATION_MS,
  startedAtMs: number = Date.now()
): BurnCountdown {
  const expiresAtMs = startedAtMs + durationMs;
  return {
    expiresAtMs,
    durationMs,
    remainingMs(nowMs: number = Date.now()): number {
      return Math.max(0, expiresAtMs - nowMs);
    },
    progressRatio(nowMs: number = Date.now()): number {
      if (durationMs <= 0) return 0;
      return Math.max(0, Math.min(1, (expiresAtMs - nowMs) / durationMs));
    },
    isExpired(nowMs: number = Date.now()): boolean {
      return nowMs >= expiresAtMs;
    },
  };
}

/** Erases room ID and URL #secret fragment from the browser address bar & history entry. */
export function scrubAddressBarToRoot(): void {
  try {
    if (typeof window !== 'undefined' && window.history?.replaceState) {
      window.history.replaceState(null, '', '/');
    }
  } catch {
    // Ignore restricted history environments
  }
}

/** Detects copy/save/print/source shortcuts blocked while unsealed content is visible. */
export function isProtectedShortcut(e: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey'>): boolean {
  const mod = e.ctrlKey || e.metaKey;
  const k = e.key.toLowerCase();
  if (k === 'printscreen') return true;
  if (!mod) return false;
  return k === 'c' || k === 'x' || k === 's' || k === 'p' || k === 'u';
}
