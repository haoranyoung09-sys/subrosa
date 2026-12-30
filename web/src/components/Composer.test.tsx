import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as imageMod from '../crypto/image';
import { Composer } from './Composer';

(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true;

function setTextareaValue(el: HTMLTextAreaElement, value: string): void {
  const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')?.set;
  setter?.call(el, value);
  el.dispatchEvent(new Event('input', { bubbles: true }));
}

describe('Composer IME safety, send-error resilience, and unmount memory zeroization', () => {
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

  it('does NOT submit message when Enter is pressed during CJK IME composition', async () => {
    const onSendText = vi.fn(async () => {});
    await act(async () => {
      root.render(
        <Composer
          mode="online_only"
          onlineCount={2}
          disabled={false}
          onSendText={onSendText}
          onSendImage={vi.fn(async () => {})}
          onError={vi.fn()}
        />
      );
    });

    const ta = container.querySelector('textarea.composer-textarea') as HTMLTextAreaElement;
    await act(async () => {
      setTextareaValue(ta, 'nihao');
    });

    // IME composing Enter MUST be ignored
    await act(async () => {
      const imeEvt = new KeyboardEvent('keydown', {
        key: 'Enter',
        bubbles: true,
        cancelable: true,
        isComposing: true,
      });
      ta.dispatchEvent(imeEvt);
    });
    expect(onSendText).not.toHaveBeenCalled();
    expect(ta.value).toBe('nihao');

    // Non-composing Enter submits and immediately clears local plaintext
    await act(async () => {
      const sendEvt = new KeyboardEvent('keydown', {
        key: 'Enter',
        bubbles: true,
        cancelable: true,
        isComposing: false,
      });
      ta.dispatchEvent(sendEvt);
    });
    expect(onSendText).toHaveBeenCalledWith('nihao');
    expect(ta.value).toBe('');
  });

  it('reports error and preserves unsent text if sending fails', async () => {
    const onSendText = vi.fn(async () => {
      throw new Error('连接已断开，无法发送');
    });
    const onError = vi.fn();

    await act(async () => {
      root.render(
        <Composer
          mode="offline_mailbox"
          onlineCount={1}
          disabled={false}
          onSendText={onSendText}
          onSendImage={vi.fn(async () => {})}
          onError={onError}
        />
      );
    });

    const ta = container.querySelector('textarea.composer-textarea') as HTMLTextAreaElement;
    await act(async () => {
      setTextareaValue(ta, '重要密文');
    });
    const submitBtn = container.querySelector('button[type="submit"]') as HTMLButtonElement;
    await act(async () => {
      submitBtn.click();
    });

    expect(onError).toHaveBeenCalledWith('连接已断开，无法发送');
    expect(ta.value).toBe('重要密文');
  });

  it('zeroizes pending unsent image bytes immediately when Composer unmounts (e.g. panic wipe)', async () => {
    const secretPixels = new Uint8Array([10, 20, 30, 40, 50, 60, 70, 80]);
    vi.spyOn(imageMod, 'prepareImageForBurn').mockResolvedValue({
      bytes: secretPixels,
      mime: 'image/webp',
      width: 100,
      height: 100,
    });

    await act(async () => {
      root.render(
        <Composer
          mode="offline_mailbox"
          onlineCount={1}
          disabled={false}
          onSendText={vi.fn(async () => {})}
          onSendImage={vi.fn(async () => {})}
          onError={vi.fn()}
        />
      );
    });

    const fileInput = container.querySelector('input[type="file"]') as HTMLInputElement;
    const fakeFile = new File([new Uint8Array([1, 2, 3])], 'test.webp', { type: 'image/webp' });
    Object.defineProperty(fileInput, 'files', { value: [fakeFile], configurable: true });

    await act(async () => {
      fileInput.dispatchEvent(new Event('change', { bubbles: true }));
    });
    expect(container.querySelector('.attachment-chip')).not.toBeNull();
    expect(secretPixels[0]).toBe(10);

    // Unmount (simulating double-Esc panic wipe or owner room nuke)
    await act(async () => {
      root.unmount();
    });
    // Every single byte of pending image buffer MUST be zeroized!
    expect(Array.from(secretPixels).every((b) => b === 0)).toBe(true);
  });

  it('auto-grows composer-textarea height for multi-line input, caps at 116px, and resets after send', async () => {
    const onSendText = vi.fn(async () => {});
    await act(async () => {
      root.render(
        <Composer
          mode="online_only"
          onlineCount={2}
          disabled={false}
          onSendText={onSendText}
          onSendImage={vi.fn(async () => {})}
          onError={vi.fn()}
        />
      );
    });

    const ta = container.querySelector('textarea.composer-textarea') as HTMLTextAreaElement;
    let mockScrollHeight = 84;
    Object.defineProperty(ta, 'scrollHeight', {
      configurable: true,
      get: () => mockScrollHeight,
    });

    await act(async () => {
      setTextareaValue(ta, '第一行\n第二行\n第三行');
    });
    expect(ta.style.height).toBe('84px');

    mockScrollHeight = 200;
    await act(async () => {
      setTextareaValue(ta, '第一行\n第二行\n第三行\n第四行\n第五行\n第六行');
    });
    expect(ta.style.height).toBe('116px');

    await act(async () => {
      ta.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })
      );
    });
    expect(onSendText).toHaveBeenCalledTimes(1);
    expect(ta.style.height).toBe('');
  });
});
