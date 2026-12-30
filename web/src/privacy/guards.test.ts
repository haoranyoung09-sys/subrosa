import { describe, expect, it, vi } from 'vitest';
import { generateRandomAlias, sanitizeAlias } from './alias';
import {
  DOUBLE_ESC_WINDOW_MS,
  REVEAL_DURATION_MS,
  createBurnCountdown,
  createDoubleEscDetector,
  isProtectedShortcut,
  scrubAddressBarToRoot,
} from './guards';

describe('Double-Esc emergency panic wipe detector', () => {
  it('triggers when Escape is pressed twice within 500ms', () => {
    const onWipe = vi.fn();
    const detector = createDoubleEscDetector(onWipe, DOUBLE_ESC_WINDOW_MS);

    expect(detector.handleKey('Escape', 1000)).toBe(false);
    expect(onWipe).not.toHaveBeenCalled();

    expect(detector.handleKey('Escape', 1350)).toBe(true);
    expect(onWipe).toHaveBeenCalledTimes(1);

    // Third press starts a fresh window rather than re-triggering immediately
    expect(detector.handleKey('Escape', 1450)).toBe(false);
    expect(onWipe).toHaveBeenCalledTimes(1);
  });

  it('does not trigger if second Escape exceeds window or another key intervenes', () => {
    const onWipe = vi.fn();
    const detector = createDoubleEscDetector(onWipe, 500);

    detector.handleKey('Escape', 1000);
    expect(detector.handleKey('Escape', 1600)).toBe(false);
    expect(onWipe).not.toHaveBeenCalled();

    // Fresh scenario after window expires: intervening key cancels double-Esc
    detector.handleKey('Escape', 3000);
    detector.handleKey('a', 3100);
    expect(detector.handleKey('Escape', 3200)).toBe(false);
    expect(onWipe).not.toHaveBeenCalled();
  });

  it('scrubs room path and #secret fragment from browser URL via history.replaceState', () => {
    window.history.replaceState(null, '', '/r/test-room-1234#SUPER_SECRET_FRAGMENT');
    expect(window.location.hash).toBe('#SUPER_SECRET_FRAGMENT');

    scrubAddressBarToRoot();
    expect(window.location.pathname).toBe('/');
    expect(window.location.hash).toBe('');
  });
});

describe('20-second wall-clock burn countdown (immune to blur pause)', () => {
  it('ticks continuously by wall clock and expires at 20s', () => {
    const start = 1_700_000_000_000;
    const timer = createBurnCountdown(REVEAL_DURATION_MS, start);

    expect(timer.remainingMs(start)).toBe(20_000);
    expect(timer.progressRatio(start)).toBe(1);
    expect(timer.isExpired(start)).toBe(false);

    // Simulate user switching tab for 12s -> timer still advances
    expect(timer.remainingMs(start + 12_000)).toBe(8_000);
    expect(timer.progressRatio(start + 12_000)).toBeCloseTo(0.4, 5);
    expect(timer.isExpired(start + 12_000)).toBe(false);

    // Expired at 20s
    expect(timer.remainingMs(start + 20_000)).toBe(0);
    expect(timer.progressRatio(start + 20_000)).toBe(0);
    expect(timer.isExpired(start + 20_000)).toBe(true);
    expect(timer.remainingMs(start + 25_000)).toBe(0);
  });
});

describe('Anti-copy shortcuts & ephemeral anonymous alias', () => {
  it('blocks copy/cut/save/print/view-source shortcuts and allows normal keys', () => {
    expect(isProtectedShortcut({ key: 'c', ctrlKey: true, metaKey: false })).toBe(true);
    expect(isProtectedShortcut({ key: 's', ctrlKey: false, metaKey: true })).toBe(true);
    expect(isProtectedShortcut({ key: 'p', ctrlKey: true, metaKey: false })).toBe(true);
    expect(isProtectedShortcut({ key: 'u', ctrlKey: true, metaKey: false })).toBe(true);
    expect(isProtectedShortcut({ key: 'PrintScreen', ctrlKey: false, metaKey: false })).toBe(true);
    expect(isProtectedShortcut({ key: 'c', ctrlKey: false, metaKey: false })).toBe(false);
    expect(isProtectedShortcut({ key: 'Enter', ctrlKey: true, metaKey: false })).toBe(false);
  });

  it('generates and sanitizes ephemeral aliases without using persistent storage', () => {
    const a1 = generateRandomAlias();
    expect(a1.length).toBeGreaterThan(3);
    expect(sanitizeAlias('  零度星环  ')).toBe('零度星环');
    expect(sanitizeAlias('A'.repeat(40)).length).toBe(20);
    expect(sanitizeAlias('   ').length).toBeGreaterThan(0);
  });
});
