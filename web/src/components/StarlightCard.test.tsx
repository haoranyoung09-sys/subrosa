import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PrivacyShield } from './PrivacyShield';
import { StarlightCard, type TimelineMessage } from './StarlightCard';

// React 18 act environment flag for jsdom
(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;

function createMockCanvas2dContext(): CanvasRenderingContext2D {
  const grad = { addColorStop: vi.fn() } as unknown as CanvasGradient;
  return {
    scale: vi.fn(),
    clearRect: vi.fn(),
    fillRect: vi.fn(),
    drawImage: vi.fn(),
    createRadialGradient: vi.fn(() => grad),
    globalAlpha: 1,
    fillStyle: '#000000',
  } as unknown as CanvasRenderingContext2D;
}

describe('StarlightCard invisible-ink spoiler & PrivacyShield behavior', () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
    });
    container.remove();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('renders borderless text-free sealed particle canvas with accessible label and triggers onRequestUnseal on click', async () => {
    const onUnseal = vi.fn();
    const item: TimelineMessage = {
      msgId: 'msg-1234567890abcdef',
      kind: 'text',
      isSelf: false,
      totalReads: 2,
      remainingReads: 2,
      createdAt: Date.now(),
      status: 'sealed',
    };

    await act(async () => {
      root.render(
        <StarlightCard
          item={item}
          onRequestUnseal={onUnseal}
          onBurnRevealed={vi.fn()}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    const btn = container.querySelector('button.starlight-sealed.kind-text') as HTMLButtonElement | null;
    expect(btn).not.toBeNull();
    // Strictly zero visible text inside the sealed particle card
    expect(btn?.textContent?.trim()).toBe('');
    expect(btn?.getAttribute('aria-label')).toContain('加密文字');
    expect(btn?.querySelector('canvas.starlight-canvas')).not.toBeNull();

    await act(async () => {
      btn?.click();
    });
    expect(onUnseal).toHaveBeenCalledWith('msg-1234567890abcdef');
  });

  it('reveals immediately after click with burst overlay and cancels animation cleanly on unmount mid-burst', async () => {
    const mockCtx = createMockCanvas2dContext();
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(mockCtx);
    let nextRafId = 1;
    vi.spyOn(window, 'requestAnimationFrame').mockImplementation(() => nextRafId++);
    const cancelSpy = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});

    const now = Date.now();
    const base: TimelineMessage = {
      msgId: 'msg-burst-00001',
      kind: 'image',
      isSelf: false,
      totalReads: 1,
      remainingReads: 1,
      createdAt: now,
      status: 'sealed',
    };

    await act(async () => {
      root.render(
        <StarlightCard
          item={base}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={vi.fn()}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    const sealedBtn = container.querySelector('button.starlight-sealed.kind-image') as HTMLButtonElement | null;
    expect(sealedBtn).not.toBeNull();
    await act(async () => {
      sealedBtn?.click();
    });

    // Simulate ~2-5ms localhost decryption transitioning directly into revealed
    await act(async () => {
      root.render(
        <StarlightCard
          item={{
            ...base,
            status: 'revealed',
            remainingReads: 0,
            revealedAlias: '雾凇-12',
            revealedImageUrl: 'blob:mock-image',
            revealedStartedAt: now,
          }}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={vi.fn()}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    expect(container.querySelector('.revealed-card')).not.toBeNull();
    expect(container.querySelector('canvas.burst-overlay-canvas')).not.toBeNull();
    expect(container.querySelector('.msg-avatar')?.textContent).toBe('雾');

    // Unmounting mid-burst (e.g. panic wipe or room destroyed) must cancel active RAF cleanly
    await act(async () => {
      root.unmount();
    });
    expect(cancelSpy).toHaveBeenCalled();

    // Recreate root so afterEach unmount stays clean
    root = createRoot(container);
  });

  it('cancels active burst overlay animation immediately when clicking 立即焚毁 mid-burst', async () => {
    const mockCtx = createMockCanvas2dContext();
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(mockCtx);
    let nextRafId = 10;
    vi.spyOn(window, 'requestAnimationFrame').mockImplementation(() => nextRafId++);
    const cancelSpy = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});

    const now = Date.now();
    const base: TimelineMessage = {
      msgId: 'msg-burn-mid-burst',
      kind: 'text',
      isSelf: false,
      totalReads: 1,
      remainingReads: 1,
      createdAt: now,
      status: 'sealed',
    };

    await act(async () => {
      root.render(
        <StarlightCard
          item={base}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={vi.fn()}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    await act(async () => {
      (container.querySelector('button.starlight-sealed') as HTMLButtonElement)?.click();
    });

    await act(async () => {
      root.render(
        <StarlightCard
          item={{
            ...base,
            status: 'revealed',
            remainingReads: 0,
            revealedAlias: '雾凇-88',
            revealedText: '点击立即焚毁测试',
            revealedStartedAt: now,
          }}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={vi.fn()}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    expect(container.querySelector('canvas.burst-overlay-canvas')).not.toBeNull();
    cancelSpy.mockClear();

    const burnBtn = container.querySelector('button.burn-text-btn') as HTMLButtonElement | null;
    expect(burnBtn).not.toBeNull();
    await act(async () => {
      burnBtn?.click();
    });

    expect(container.querySelector('canvas.burst-overlay-canvas')).toBeNull();
    expect(cancelSpy).toHaveBeenCalled();
  });

  it('respects prefers-reduced-motion by drawing static particles without scheduling RAF', async () => {
    const mockCtx = createMockCanvas2dContext();
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(mockCtx);
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation(() => 1);
    const origMatchMedia = window.matchMedia;
    window.matchMedia = vi.fn().mockReturnValue({
      matches: true,
      media: '(prefers-reduced-motion: reduce)',
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    });

    try {
      const item: TimelineMessage = {
        msgId: 'msg-reduced-00001',
        kind: 'text',
        isSelf: false,
        totalReads: 1,
        remainingReads: 1,
        createdAt: Date.now(),
        status: 'sealed',
      };
      await act(async () => {
        root.render(
          <StarlightCard
            item={item}
            onRequestUnseal={vi.fn()}
            onBurnRevealed={vi.fn()}
            onCopyBlocked={vi.fn()}
          />
        );
      });
      expect(rafSpy).not.toHaveBeenCalled();
      expect(mockCtx.drawImage).toHaveBeenCalled();
    } finally {
      window.matchMedia = origMatchMedia;
    }
  });

  it('renders WeChat self bubble when unburned and calm centered notice when burned', async () => {
    const base: TimelineMessage = {
      msgId: 'msg-self-00001',
      kind: 'text',
      isSelf: true,
      totalReads: 1,
      remainingReads: 1,
      createdAt: Date.now(),
      status: 'sealed',
    };

    await act(async () => {
      root.render(
        <StarlightCard
          item={base}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={vi.fn()}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    expect(container.querySelector('.self-bubble')?.textContent).toContain('待拆封 1/1');
    expect(container.querySelector('.msg-avatar')?.textContent).toBe('我');
    expect(container.textContent).not.toContain('✦');

    await act(async () => {
      root.render(
        <StarlightCard
          item={{ ...base, status: 'burned', remainingReads: 0 }}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={vi.fn()}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    expect(container.querySelector('.self-bubble')).toBeNull();
    expect(container.querySelector('.sys-notice')?.textContent).toContain('已阅并焚毁');
    expect(container.textContent).not.toContain('🔥');
  });

  it('blocks copy/contextmenu while revealed, burns early on burn-text-btn click, and auto-burns after 20s', async () => {
    vi.useFakeTimers();
    const now = 1_700_000_000_000;
    vi.setSystemTime(now);

    const onBurn = vi.fn();
    const onCopyBlocked = vi.fn();
    const item: TimelineMessage = {
      msgId: 'msg-revealed-0000001',
      kind: 'text',
      isSelf: false,
      totalReads: 1,
      remainingReads: 0,
      createdAt: now,
      status: 'revealed',
      revealedAlias: '星尘旅人-42',
      revealedText: '仅此一次可见的秘密',
      revealedStartedAt: now,
    };

    await act(async () => {
      root.render(
        <StarlightCard
          item={item}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={onBurn}
          onCopyBlocked={onCopyBlocked}
        />
      );
    });

    expect(container.textContent).toContain('星尘旅人-42');
    expect(container.textContent).toContain('仅此一次可见的秘密');

    // Contextmenu & copy blocked
    const card = container.querySelector('.revealed-card') as HTMLDivElement;
    const ctxEvt = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    await act(async () => {
      card.dispatchEvent(ctxEvt);
    });
    expect(ctxEvt.defaultPrevented).toBe(true);
    expect(onCopyBlocked).toHaveBeenCalledTimes(1);

    // Advance 20s + 350ms burn animation -> auto burns!
    await act(async () => {
      vi.advanceTimersByTime(20_500);
    });
    expect(onBurn).toHaveBeenCalledWith('msg-revealed-0000001');
  });

  it('burns immediately when clicking the minimalist early burn button', async () => {
    vi.useFakeTimers();
    const now = 1_700_000_000_000;
    vi.setSystemTime(now);

    const onBurn = vi.fn();
    const item: TimelineMessage = {
      msgId: 'msg-early-burn-00001',
      kind: 'text',
      isSelf: false,
      totalReads: 1,
      remainingReads: 0,
      createdAt: now,
      status: 'revealed',
      revealedAlias: '暗夜脉冲-19',
      revealedText: '手动提前焚毁测试',
      revealedStartedAt: now,
    };

    await act(async () => {
      root.render(
        <StarlightCard
          item={item}
          onRequestUnseal={vi.fn()}
          onBurnRevealed={onBurn}
          onCopyBlocked={vi.fn()}
        />
      );
    });

    const burnBtn = container.querySelector('button.burn-text-btn') as HTMLButtonElement | null;
    expect(burnBtn).not.toBeNull();
    expect(burnBtn?.textContent).toContain('立即焚毁');
    await act(async () => {
      burnBtn?.click();
      vi.advanceTimersByTime(350);
    });
    expect(onBurn).toHaveBeenCalledWith('msg-early-burn-00001');
  });

  it('renders PrivacyShield overlay only when active', async () => {
    await act(async () => {
      root.render(<PrivacyShield visible={false} />);
    });
    expect(container.querySelector('.privacy-shield')).toBeNull();

    await act(async () => {
      root.render(<PrivacyShield visible={true} />);
    });
    expect(container.querySelector('.privacy-shield')).not.toBeNull();
    expect(container.textContent).toContain('隐私防窥已启动');
  });
});
