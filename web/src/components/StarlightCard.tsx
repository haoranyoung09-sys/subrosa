import React, { useCallback, useEffect, useRef, useState } from 'react';
import type { MessageKind } from '../crypto/cipher';
import { REVEAL_DURATION_MS, createBurnCountdown } from '../privacy/guards';
import {
  type Point,
  type PointerState,
  mountInvisibleInkField,
  playInvisibleInkBurst,
  prefersReducedMotion,
} from './invisibleInk';

export type MessageItemStatus = 'sealed' | 'unsealing' | 'revealed' | 'burned';

export interface TimelineMessage {
  msgId: string;
  kind: MessageKind;
  isSelf: boolean;
  totalReads: number;
  remainingReads: number;
  createdAt: number;
  status: MessageItemStatus;
  // Ephemeral decrypted payload (present ONLY while status === 'revealed', wiped immediately on burn)
  revealedAlias?: string;
  revealedText?: string;
  revealedImageUrl?: string;
  revealedStartedAt?: number;
}

interface StarlightCardProps {
  item: TimelineMessage;
  onRequestUnseal: (msgId: string) => void;
  onBurnRevealed: (msgId: string) => void;
  onCopyBlocked: () => void;
}

const SPOILER_WIDTH = 216;
const SPOILER_TEXT_HEIGHT = 46;
const SPOILER_IMAGE_HEIGHT = 120;

interface InvisibleInkCanvasProps {
  kind: MessageKind;
  pointerRef: React.MutableRefObject<PointerState>;
}

const InvisibleInkCanvas: React.FC<InvisibleInkCanvasProps> = ({ kind, pointerRef }) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const height = kind === 'image' ? SPOILER_IMAGE_HEIGHT : SPOILER_TEXT_HEIGHT;
    return mountInvisibleInkField(canvas, {
      width: SPOILER_WIDTH,
      height,
      kind,
      reducedMotion: prefersReducedMotion(),
      pointerRef,
    });
  }, [kind, pointerRef]);

  return <canvas ref={canvasRef} className="starlight-canvas" aria-hidden="true" />;
};

interface BurstOverlayCanvasProps {
  kind: MessageKind;
  origin: Point;
  onDone: () => void;
}

const BurstOverlayCanvas: React.FC<BurstOverlayCanvasProps> = ({ kind, origin, onDone }) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) {
      onDone();
      return;
    }
    const height = kind === 'image' ? SPOILER_IMAGE_HEIGHT : SPOILER_TEXT_HEIGHT;
    return playInvisibleInkBurst(canvas, {
      width: SPOILER_WIDTH,
      height,
      origin,
      kind,
      onDone,
    });
  }, [kind, origin, onDone]);

  return <canvas ref={canvasRef} className="burst-overlay-canvas" aria-hidden="true" />;
};

function avatarCharFromAlias(alias?: string): string {
  if (!alias) return '·';
  const trimmed = alias.trim();
  if (!trimmed) return '·';
  return Array.from(trimmed)[0] || '·';
}

export const StarlightCard: React.FC<StarlightCardProps> = ({
  item,
  onRequestUnseal,
  onBurnRevealed,
  onCopyBlocked,
}) => {
  const [remainingMs, setRemainingMs] = useState(REVEAL_DURATION_MS);
  const [burningAnim, setBurningAnim] = useState(false);
  const [burstOrigin, setBurstOrigin] = useState<Point | null>(null);
  const burnedRef = useRef(false);
  const burnTimeoutRef = useRef<number | null>(null);
  const pointerRef = useRef<PointerState>({ x: -999, y: -999, active: false });
  const pendingClickOriginRef = useRef<Point | null>(null);
  const prevStatusRef = useRef<MessageItemStatus>(item.status);

  const clearBurnTimeout = useCallback(() => {
    if (burnTimeoutRef.current !== null) {
      window.clearTimeout(burnTimeoutRef.current);
      burnTimeoutRef.current = null;
    }
  }, []);

  useEffect(() => clearBurnTimeout, [clearBurnTimeout]);

  // Trigger a brief (~260ms) iOS Invisible Ink scatter overlay whenever transitioning into revealed
  useEffect(() => {
    const prev = prevStatusRef.current;
    prevStatusRef.current = item.status;
    if (
      item.status === 'revealed' &&
      (prev === 'sealed' || prev === 'unsealing') &&
      !prefersReducedMotion()
    ) {
      const defaultHeight = item.kind === 'image' ? SPOILER_IMAGE_HEIGHT : SPOILER_TEXT_HEIGHT;
      const origin = pendingClickOriginRef.current ?? {
        x: SPOILER_WIDTH / 2,
        y: defaultHeight / 2,
      };
      pendingClickOriginRef.current = null;
      setBurstOrigin(origin);
    } else if (item.status !== 'revealed') {
      setBurstOrigin(null);
    }
  }, [item.status, item.kind]);

  const handleBurstDone = useCallback(() => {
    setBurstOrigin(null);
  }, []);

  const triggerBurn = useCallback(
    (immediate = false) => {
      if (burnedRef.current) return;
      burnedRef.current = true;
      setBurstOrigin(null);
      clearBurnTimeout();
      if (immediate) {
        onBurnRevealed(item.msgId);
        return;
      }
      setBurningAnim(true);
      burnTimeoutRef.current = window.setTimeout(() => {
        burnTimeoutRef.current = null;
        onBurnRevealed(item.msgId);
      }, 280);
    },
    [clearBurnTimeout, item.msgId, onBurnRevealed]
  );

  // Wall-clock 20s countdown (continues even when tab is hidden/blurred)
  useEffect(() => {
    if (item.status !== 'revealed' || !item.revealedStartedAt) {
      burnedRef.current = false;
      clearBurnTimeout();
      setBurningAnim(false);
      return;
    }
    const timer = createBurnCountdown(REVEAL_DURATION_MS, item.revealedStartedAt);
    const tick = () => {
      const now = Date.now();
      const rem = timer.remainingMs(now);
      setRemainingMs(rem);
      if (rem <= 0) {
        // Burn synchronously (no fade flash) if expired while hidden or after background suspension.
        const expiredWhileAway = document.hidden || now - timer.expiresAtMs > 400;
        triggerBurn(expiredWhileAway);
      }
    };
    tick();
    const interval = window.setInterval(tick, 80);
    window.addEventListener('focus', tick);
    document.addEventListener('visibilitychange', tick);
    return () => {
      window.clearInterval(interval);
      window.removeEventListener('focus', tick);
      document.removeEventListener('visibilitychange', tick);
    };
  }, [clearBurnTimeout, item.status, item.revealedStartedAt, triggerBurn]);

  const kindNoun = item.kind === 'image' ? '图片' : '文字';
  const kindLabel = item.kind === 'image' ? '加密图片' : '加密文字';

  // Sender's own message: local plaintext was already wiped immediately after send
  if (item.isSelf) {
    const isBurned = item.status === 'burned' || item.remainingReads <= 0;
    if (isBurned) {
      return <div className="sys-notice">对方已阅并焚毁</div>;
    }
    return (
      <div className="msg-row self">
        <div className="msg-avatar" aria-hidden="true">
          我
        </div>
        <div className="msg-col">
          <div className="self-bubble">
            已发送{kindNoun} · 待拆封 {item.remainingReads}/{item.totalReads}
          </div>
        </div>
      </div>
    );
  }

  // Burned tombstone: quiet centered WeChat-style system notice
  if (item.status === 'burned') {
    return <div className="sys-notice">消息已焚毁</div>;
  }

  // Revealed state (active 20s countdown + anti-copy protection + brief burst scatter overlay)
  if (item.status === 'revealed') {
    const secondsText = (remainingMs / 1000).toFixed(1);
    const pct = Math.max(0, Math.min(100, (remainingMs / REVEAL_DURATION_MS) * 100));
    const urgent = remainingMs <= 5_000;
    const displayAlias = item.revealedAlias || '匿名成员';

    return (
      <div className="msg-row peer">
        <div className="msg-avatar" aria-hidden="true">
          {avatarCharFromAlias(displayAlias)}
        </div>
        <div className="msg-col">
          <div className="msg-sender">{displayAlias}</div>
          <div className="revealed-wrap">
            {burstOrigin && (
              <BurstOverlayCanvas
                kind={item.kind}
                origin={burstOrigin}
                onDone={handleBurstDone}
              />
            )}
            <div
              className={`revealed-card ${burningAnim ? 'burning' : ''}`}
              onContextMenu={(e) => {
                e.preventDefault();
                onCopyBlocked();
              }}
              onCopy={(e) => {
                e.preventDefault();
                onCopyBlocked();
              }}
              onCut={(e) => {
                e.preventDefault();
                onCopyBlocked();
              }}
              onDragStart={(e) => e.preventDefault()}
            >
              {item.kind === 'text' ? (
                <p className="revealed-text">{item.revealedText}</p>
              ) : (
                <div className="revealed-image-wrap">
                  {item.revealedImageUrl && (
                    <img
                      src={item.revealedImageUrl}
                      alt="阅后即焚加密图片"
                      className="revealed-image"
                      draggable={false}
                    />
                  )}
                </div>
              )}

              <div className="burn-bar-track">
                <div
                  className={`burn-bar-fill ${urgent ? 'urgent' : ''}`}
                  style={{ width: `${pct}%` }}
                />
              </div>

              <div className="revealed-footer">
                <span className={`revealed-timer ${urgent ? 'urgent' : ''}`}>
                  {secondsText}s 后清除
                </span>
                <button
                  type="button"
                  className="burn-text-btn"
                  onClick={() => triggerBurn(false)}
                  disabled={burningAnim}
                >
                  立即焚毁
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    );
  }

  // Sealed / Unsealing: strictly borderless, text-free iOS Invisible Ink deep-ink particle cloud
  const isUnsealing = item.status === 'unsealing';
  const defaultHeight = item.kind === 'image' ? SPOILER_IMAGE_HEIGHT : SPOILER_TEXT_HEIGHT;

  const handleUnsealClick = (e: React.MouseEvent<HTMLButtonElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    if (rect.width > 0 && rect.height > 0 && (e.clientX !== 0 || e.clientY !== 0)) {
      pendingClickOriginRef.current = {
        x: Math.max(0, Math.min(SPOILER_WIDTH, e.clientX - rect.left)),
        y: Math.max(0, Math.min(defaultHeight, e.clientY - rect.top)),
      };
    } else {
      pendingClickOriginRef.current = { x: SPOILER_WIDTH / 2, y: defaultHeight / 2 };
    }
    onRequestUnseal(item.msgId);
  };

  return (
    <div className="msg-row peer">
      <div className="msg-avatar" aria-hidden="true">
        ·
      </div>
      <div className="msg-col">
        <button
          type="button"
          className={`starlight-sealed ${item.kind === 'image' ? 'kind-image' : 'kind-text'}`}
          disabled={isUnsealing}
          onClick={handleUnsealClick}
          onMouseMove={(e) => {
            const rect = e.currentTarget.getBoundingClientRect();
            pointerRef.current = {
              x: e.clientX - rect.left,
              y: e.clientY - rect.top,
              active: true,
            };
          }}
          onMouseLeave={() => {
            pointerRef.current.active = false;
          }}
          title="点击拆封（限时 20 秒可见）"
          aria-label={`点击拆封${kindLabel}`}
        >
          <InvisibleInkCanvas kind={item.kind} pointerRef={pointerRef} />
        </button>
      </div>
    </div>
  );
};
