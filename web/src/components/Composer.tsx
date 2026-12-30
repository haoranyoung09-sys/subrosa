import React, { useEffect, useRef, useState } from 'react';
import { MAX_TEXT_CHARS, countTextChars } from '../crypto/cipher';
import { zeroize } from '../crypto/encoding';
import { type PreparedImage, prepareImageForBurn } from '../crypto/image';
import type { RoomMode } from '../protocol/types';

interface ComposerProps {
  mode: RoomMode;
  onlineCount: number;
  disabled: boolean;
  onSendText: (text: string) => Promise<void>;
  onSendImage: (img: PreparedImage) => Promise<void>;
  onError: (msg: string) => void;
}

export const Composer: React.FC<ComposerProps> = ({
  mode,
  onlineCount,
  disabled,
  onSendText,
  onSendImage,
  onError,
}) => {
  const [text, setText] = useState('');
  const [pendingImg, setPendingImg] = useState<PreparedImage | null>(null);
  const [preparingImg, setPreparingImg] = useState(false);
  const [sending, setSending] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const pendingImgRef = useRef<PreparedImage | null>(null);
  const mountedRef = useRef(true);
  const prepareSeqRef = useRef(0);

  pendingImgRef.current = pendingImg;

  // Auto-grow multi-line textarea up to CSS max-height (116px) and reset cleanly when cleared.
  useEffect(() => {
    const el = textareaRef.current;
    if (!el) return;
    if (!text) {
      el.style.height = '';
      return;
    }
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 116)}px`;
  }, [text]);

  // Ensure unsent image plaintext buffer is immediately zeroized on unmount (panic wipe / room destroy).
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      prepareSeqRef.current += 1;
      if (pendingImgRef.current) {
        zeroize(pendingImgRef.current.bytes);
        pendingImgRef.current = null;
      }
    };
  }, []);

  const charCount = countTextChars(text);
  const overLimit = charCount > MAX_TEXT_CHARS;
  const blockedAlone = mode === 'online_only' && onlineCount < 2;
  const offlineSolo = mode === 'offline_mailbox' && onlineCount === 1;
  const showCharCounter = !pendingImg && charCount >= 220;
  const canSend =
    !disabled &&
    !sending &&
    !preparingImg &&
    !blockedAlone &&
    (pendingImg !== null || (text.trim().length > 0 && !overLimit));

  const clearPendingImg = () => {
    prepareSeqRef.current += 1;
    if (pendingImgRef.current) {
      zeroize(pendingImgRef.current.bytes);
      pendingImgRef.current = null;
    }
    setPendingImg(null);
    if (fileInputRef.current) {
      fileInputRef.current.value = '';
    }
  };

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const seq = ++prepareSeqRef.current;
    setPreparingImg(true);
    try {
      const prepared = await prepareImageForBurn(file);
      if (!mountedRef.current || prepareSeqRef.current !== seq) {
        zeroize(prepared.bytes);
        return;
      }
      if (pendingImgRef.current) {
        zeroize(pendingImgRef.current.bytes);
      }
      pendingImgRef.current = prepared;
      setPendingImg(prepared);
    } catch (err) {
      if (!mountedRef.current || prepareSeqRef.current !== seq) return;
      onError(err instanceof Error ? err.message : '图片处理失败');
      if (fileInputRef.current) fileInputRef.current.value = '';
    } finally {
      if (mountedRef.current && prepareSeqRef.current === seq) {
        setPreparingImg(false);
      }
    }
  };

  const handleSubmit = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    if (!canSend) return;
    setSending(true);
    try {
      if (pendingImgRef.current) {
        const img = pendingImgRef.current;
        pendingImgRef.current = null;
        setPendingImg(null);
        if (fileInputRef.current) fileInputRef.current.value = '';
        try {
          await onSendImage(img);
        } finally {
          zeroize(img.bytes);
        }
      } else {
        const toSend = text;
        await onSendText(toSend);
        if (mountedRef.current) {
          setText('');
        }
      }
    } catch (err) {
      onError(err instanceof Error ? err.message : '发送失败');
    } finally {
      if (mountedRef.current) {
        setSending(false);
      }
    }
  };

  let statusText: string | null = null;
  if (blockedAlone) {
    statusText = '仅在线模式：等待对方加入后可发送';
  } else if (offlineSolo) {
    statusText = '对方暂未在线，发送后保留 1 次阅后即焚留言';
  }

  return (
    <form className="composer-wrap" onSubmit={handleSubmit}>
      {(statusText || showCharCounter) && (
        <div className={`composer-status ${blockedAlone ? 'blocked' : ''}`}>
          {statusText && <span>{statusText}</span>}
          {showCharCounter && (
            <span
              className={`char-counter ${
                overLimit ? 'over' : charCount >= 240 ? 'warn' : ''
              }`}
            >
              {charCount} / {MAX_TEXT_CHARS}
            </span>
          )}
        </div>
      )}

      {pendingImg && (
        <div className="attachment-chip">
          <span>
            已压缩并去 EXIF · {(pendingImg.bytes.byteLength / 1024).toFixed(0)} KB ·{' '}
            {pendingImg.width}×{pendingImg.height}
          </span>
          <button
            type="button"
            className="text-link-btn"
            onClick={clearPendingImg}
          >
            取消
          </button>
        </div>
      )}

      <div className="composer-box">
        <input
          ref={fileInputRef}
          type="file"
          accept="image/*"
          style={{ display: 'none' }}
          onChange={handleFileChange}
        />
        <button
          type="button"
          className="btn btn-secondary"
          disabled={disabled || sending || preparingImg || blockedAlone}
          onClick={() => fileInputRef.current?.click()}
          title="发送阅后即焚图片（自动压缩并清除 EXIF）"
        >
          {preparingImg ? '处理中…' : '图片'}
        </button>

        <textarea
          ref={textareaRef}
          className="composer-textarea"
          rows={1}
          placeholder={
            pendingImg
              ? '已选好图片，点击右侧发送'
              : blockedAlone
                ? '等待对方加入…'
                : '输入消息…'
          }
          value={text}
          disabled={disabled || sending || blockedAlone || pendingImg !== null}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return;
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              void handleSubmit();
            }
          }}
        />

        <button type="submit" className="btn btn-primary" style={{ width: 'auto' }} disabled={!canSend}>
          {sending ? '发送中…' : '发送'}
        </button>
      </div>
    </form>
  );
};
