import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PrivacyShield } from './PrivacyShield';
import { StarlightCard, type TimelineMessage } from './StarlightCard';

// React 18 act environment flag for jsdom
(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;

describe('StarlightCard & PrivacyShield UI behavior', () => {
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

  it('renders sealed Threads-style starlight mask and triggers onRequestUnseal on click', async () => {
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

    expect(container.textContent).toContain('加密文字 · 仅 1 次阅读');
    expect(container.textContent).toContain('剩余 2/2 次');

    const btn = container.querySelector('button.starlight-sealed') as HTMLButtonElement;
    expect(btn).not.toBeNull();
    await act(async () => {
      btn.click();
    });
    expect(onUnseal).toHaveBeenCalledWith('msg-1234567890abcdef');
  });

  it('blocks copy/contextmenu while revealed, burns early on button click, and auto-burns after 20s', async () => {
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

  it('burns immediately when clicking the early burn button', async () => {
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

    const burnBtn = container.querySelector('button.btn-danger') as HTMLButtonElement;
    expect(burnBtn).not.toBeNull();
    await act(async () => {
      burnBtn.click();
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
