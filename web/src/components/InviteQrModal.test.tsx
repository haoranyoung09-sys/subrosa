import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { InviteQrModal } from './InviteQrModal';

// React 18 act environment flag for jsdom
(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;

describe('InviteQrModal local offline QR generation', () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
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

  it('renders nothing when visible is false so QR markup never lingers in DOM', async () => {
    await act(async () => {
      root.render(
        <InviteQrModal
          visible={false}
          inviteUrl="https://chat.example.com/r/room1234567890abcdef#AbCdEf0123456789_-ZyXwVu9876543210aBcDeFgHi"
          onCopyLink={vi.fn()}
          onClose={vi.fn()}
        />
      );
    });

    expect(container.innerHTML).toBe('');
  });

  it('generates an offline SVG QR matrix with quiet zone, zero network calls, and no raw #secret text leak', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch');
    const secret = 'AbCdEf0123456789_-ZyXwVu9876543210aBcDeFgHi';
    const inviteUrl = `https://chat.example.com/r/room1234567890abcdef#${secret}`;

    await act(async () => {
      root.render(
        <InviteQrModal
          visible={true}
          inviteUrl={inviteUrl}
          onCopyLink={vi.fn()}
          onClose={vi.fn()}
        />
      );
    });

    expect(fetchSpy).not.toHaveBeenCalled();

    const svg = container.querySelector('svg[role="img"]') as SVGSVGElement | null;
    expect(svg).not.toBeNull();

    const viewBox = svg?.getAttribute('viewBox') ?? '';
    const parts = viewBox.split(' ').map(Number);
    expect(parts.length).toBe(4);
    expect(parts[0]).toBe(0);
    expect(parts[1]).toBe(0);
    // Byte-mode URL (~89 chars) at EC level M needs >= Version 5 (37x37) + 8 quiet-zone modules
    expect(parts[2]).toBeGreaterThanOrEqual(45);
    expect(parts[2]).toBe(parts[3]);

    const path = svg?.querySelector('path');
    expect(path).not.toBeNull();
    expect((path?.getAttribute('d') ?? '').length).toBeGreaterThan(200);

    // Raw #secret must never be printed as readable text inside the modal
    expect(container.textContent).not.toContain(secret);
    expect(container.textContent).toContain('不包含进房密码');
  });

  it('triggers onCopyLink and onClose callbacks cleanly', async () => {
    const onCopyLink = vi.fn();
    const onClose = vi.fn();

    await act(async () => {
      root.render(
        <InviteQrModal
          visible={true}
          inviteUrl="https://chat.example.com/r/room1234567890abcdef#AbCdEf0123456789_-ZyXwVu9876543210aBcDeFgHi"
          onCopyLink={onCopyLink}
          onClose={onClose}
        />
      );
    });

    const buttons = Array.from(container.querySelectorAll('button'));
    const copyBtn = buttons.find((b) => b.textContent?.includes('复制邀请链接'));
    const closeBtn = buttons.find((b) => b.textContent?.includes('关闭'));
    expect(copyBtn).toBeDefined();
    expect(closeBtn).toBeDefined();

    await act(async () => {
      copyBtn?.click();
    });
    expect(onCopyLink).toHaveBeenCalledTimes(1);

    await act(async () => {
      closeBtn?.click();
    });
    expect(onClose).toHaveBeenCalledTimes(1);

    // Clicking backdrop closes modal; clicking inner card does not
    const card = container.querySelector('.modal-card') as HTMLDivElement;
    const backdrop = container.querySelector('.modal-backdrop') as HTMLDivElement;
    await act(async () => {
      card.click();
    });
    expect(onClose).toHaveBeenCalledTimes(1);

    await act(async () => {
      backdrop.click();
    });
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('shows an inline fallback error instead of throwing when inviteUrl is empty', async () => {
    await act(async () => {
      root.render(
        <InviteQrModal
          visible={true}
          inviteUrl=""
          onCopyLink={vi.fn()}
          onClose={vi.fn()}
        />
      );
    });

    expect(container.querySelector('svg[role="img"]')).toBeNull();
    expect(container.textContent).toContain('无法生成邀请二维码');
  });
});
