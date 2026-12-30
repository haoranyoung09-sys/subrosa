import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ActiveSessionInit } from './HomeView';
import { RoomView } from './RoomView';

vi.mock('../protocol/client', () => {
  class MockRoomSocket {
    connect = vi.fn();
    sendMessage = vi.fn();
    requestUnseal = vi.fn();
    close = vi.fn();
  }
  return {
    RoomSocket: MockRoomSocket,
    destroyRoom: vi.fn(async () => {}),
  };
});

(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;

function makeSession(overrides: Partial<ActiveSessionInit> = {}): ActiveSessionInit {
  return {
    roomId: 'room1234567890abcdef',
    urlSecret: 'AbCdEf0123456789_-ZyXwVu9876543210aBcDeFgHi',
    secrets: {
      authProof: 'proof-stub',
      msgRootKey: {} as CryptoKey,
      safetyCode: '4F9A-82C1-E7B0-3D55',
      safetySymbols: ['✦', '◈', '☾', '⬡'],
    },
    ticket: 'ticket-stub',
    mode: 'online_only',
    maxMembers: 2,
    offlineTtlSec: 86400,
    isOwner: true,
    ownerToken: 'owner-token-stub',
    ...overrides,
  };
}

function setInputValue(el: HTMLInputElement, value: string): void {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
  setter?.call(el, value);
  el.dispatchEvent(new Event('input', { bubbles: true }));
}

describe('RoomView minimalist WeChat layout & popover behavior', () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    Element.prototype.scrollIntoView = vi.fn();
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
    });
    container.remove();
    vi.restoreAllMocks();
  });

  it('renders single-row WeChat header with exit, online count, and collapsed 更多 menu without emojis', async () => {
    await act(async () => {
      root.render(<RoomView session={makeSession()} onPanicExit={vi.fn()} />);
    });

    const header = container.querySelector('.room-header');
    expect(header).not.toBeNull();
    expect(header?.textContent).toContain('退出');
    expect(header?.textContent).toContain('Subrosa');
    expect(header?.textContent).toContain('更多');
    expect(container.querySelector('.room-popover')).toBeNull();

    // No neon/AI emoji clutter anywhere in the rendered room UI
    const forbiddenDecorations = ['✦', '⚡', '🌌', '🔑', '📱', '🔗', '🧹', '💣', '🎲', '🖼️', '🔥', '🛡️'];
    for (const sym of forbiddenDecorations) {
      expect(container.textContent).not.toContain(sym);
    }
  });

  it('opens 更多 popover, supports inline alias edit, closes on outside click, and handles Esc vs Esc×2 cleanly', async () => {
    const onPanicExit = vi.fn();
    await act(async () => {
      root.render(<RoomView session={makeSession()} onPanicExit={onPanicExit} />);
    });

    const moreBtn = Array.from(container.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === '更多'
    ) as HTMLButtonElement | undefined;
    expect(moreBtn).toBeDefined();

    // Open popover
    await act(async () => {
      moreBtn?.click();
    });

    const popover = container.querySelector('.room-popover');
    expect(popover).not.toBeNull();
    expect(popover?.textContent).toContain('复制邀请链接');
    expect(popover?.textContent).toContain('面对面二维码');
    expect(popover?.textContent).toContain('安全指纹');
    expect(popover?.textContent).toContain('匿名代号');
    expect(popover?.textContent).toContain('清屏退出');
    expect(popover?.textContent).toContain('销毁房间');

    // Inline alias edit inside popover
    const aliasBtn = Array.from(popover!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('匿名代号')
    );
    expect(aliasBtn).toBeDefined();
    await act(async () => {
      aliasBtn?.click();
    });

    const aliasInput = container.querySelector('input.alias-input') as HTMLInputElement | null;
    expect(aliasInput).not.toBeNull();
    await act(async () => {
      setInputValue(aliasInput!, '静默行者');
    });

    const saveBtn = Array.from(container.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === '保存'
    );
    expect(saveBtn).toBeDefined();
    await act(async () => {
      saveBtn?.click();
    });
    expect(container.querySelector('.room-popover')?.textContent).toContain('静默行者');

    // Clicking outside closes popover
    await act(async () => {
      document.body.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    });
    expect(container.querySelector('.room-popover')).toBeNull();

    // Re-open popover -> first Esc closes popover without panic wipe; rapid second Esc triggers panic wipe
    await act(async () => {
      moreBtn?.click();
    });
    expect(container.querySelector('.room-popover')).not.toBeNull();

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(container.querySelector('.room-popover')).toBeNull();
    expect(onPanicExit).not.toHaveBeenCalled();

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(onPanicExit).toHaveBeenCalledTimes(1);
  });

  it('closes inline alias editor cleanly when toggling 更多 closed under React.StrictMode', async () => {
    const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    await act(async () => {
      root.render(
        <React.StrictMode>
          <RoomView session={makeSession()} onPanicExit={vi.fn()} />
        </React.StrictMode>
      );
    });

    const getMoreBtn = () =>
      Array.from(container.querySelectorAll('button')).find(
        (b) => b.textContent?.trim() === '更多'
      ) as HTMLButtonElement;

    await act(async () => {
      getMoreBtn().click();
    });
    const aliasBtn = Array.from(container.querySelectorAll('.room-popover button')).find((b) =>
      b.textContent?.includes('匿名代号')
    ) as HTMLButtonElement;
    await act(async () => {
      aliasBtn.click();
    });
    expect(container.querySelector('input.alias-input')).not.toBeNull();

    // Toggle 更多 closed and reopen -> inline editor must be closed with zero React impure-updater warnings
    await act(async () => {
      getMoreBtn().click();
    });
    expect(container.querySelector('.room-popover')).toBeNull();
    await act(async () => {
      getMoreBtn().click();
    });
    expect(container.querySelector('input.alias-input')).toBeNull();
    expect(consoleErrorSpy).not.toHaveBeenCalled();
  });
});
