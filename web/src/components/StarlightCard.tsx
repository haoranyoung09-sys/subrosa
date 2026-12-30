import React, { useCallback, useEffect, useRef, useState } from 'react';
import type { MessageKind } from '../crypto/cipher';
import { REVEAL_DURATION_MS, createBurnCountdown } from '../privacy/guards';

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

interface Particle {
  x: number;
  y: number;
  vx: number;
  vy: number;
  r: number;
  phase: number;
  speed: number;
  hue: string;
}

const StarlightCanvas: React.FC = () => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    let rafId = 0;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const width = canvas.clientWidth || 320;
    const height = canvas.clientHeight || 96;
    canvas.width = Math.floor(width * dpr);
    canvas.height = Math.floor(height * dpr);
    ctx.scale(dpr, dpr);

    const palette = ['255,255,255', '196,181,253', '165,180,252', '253,230,138'];
    const particles: Particle[] = Array.from({ length: 68 }, () => ({
      x: Math.random() * width,
      y: Math.random() * height,
      vx: (Math.random() - 0.5) * 0.35,
      vy: (Math.random() - 0.5) * 0.25,
      r: 0.7 + Math.random() * 1.45,
      phase: Math.random() * Math.PI * 2,
      speed: 0.025 + Math.random() * 0.055,
      hue: palette[Math.floor(Math.random() * palette.length)],
    }));

    const render = () => {
      ctx.clearRect(0, 0, width, height);
      for (const p of particles) {
        p.x += p.vx;
        p.y += p.vy;
        p.phase += p.speed;
        if (p.x < 0) p.x = width;
        if (p.x > width) p.x = 0;
        if (p.y < 0) p.y = height;
        if (p.y > height) p.y = 0;

        const alpha = 0.16 + 0.78 * (0.5 + 0.5 * Math.sin(p.phase));
        ctx.beginPath();
        ctx.arc(p.x, p.y, p.r, 0, Math.PI * 2);
        ctx.fillStyle = `rgba(${p.hue}, ${alpha.toFixed(3)})`;
        ctx.fill();
      }
      rafId = window.requestAnimationFrame(render);
    };
    rafId = window.requestAnimationFrame(render);
    return () => window.cancelAnimationFrame(rafId);
  }, []);

  return <canvas ref={canvasRef} className="starlight-canvas" aria-hidden="true" />;
};

export const StarlightCard: React.FC<StarlightCardProps> = ({
  item,
  onRequestUnseal,
  onBurnRevealed,
  onCopyBlocked,
}) => {
  const [remainingMs, setRemainingMs] = useState(REVEAL_DURATION_MS);
  const [burningAnim, setBurningAnim] = useState(false);
  const burnedRef = useRef(false);
  const burnTimeoutRef = useRef<number | null>(null);

  const clearBurnTimeout = useCallback(() => {
    if (burnTimeoutRef.current !== null) {
      window.clearTimeout(burnTimeoutRef.current);
      burnTimeoutRef.current = null;
    }
  }, []);

  useEffect(() => clearBurnTimeout, [clearBurnTimeout]);

  const triggerBurn = useCallback(
    (immediate = false) => {
      if (burnedRef.current) return;
      burnedRef.current = true;
      clearBurnTimeout();
      if (immediate) {
        onBurnRevealed(item.msgId);
        return;
      }
      setBurningAnim(true);
      burnTimeoutRef.current = window.setTimeout(() => {
        burnTimeoutRef.current = null;
        onBurnRevealed(item.msgId);
      }, 300);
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
        // Burn synchronously (no 300ms fade flash) if expired while hidden or after background suspension.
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

  const kindLabel = item.kind === 'image' ? '阅后即焚图片' : '加密文字';

  // Sender's own message: local plaintext was already wiped immediately after send
  if (item.isSelf) {
    const isBurned = item.status === 'burned' || item.remainingReads <= 0;
    return (
      <div className="msg-row self">
        <div className={`tombstone-card ${isBurned ? 'burned' : ''}`}>
          <span>{isBurned ? '🔥' : '✦'}</span>
          <span>
            {isBurned
              ? `你发出的${kindLabel}已阅读并从服务端物理焚毁`
              : `你发出了${kindLabel}（本地明文已清除 · 待拆封 ${item.remainingReads}/${item.totalReads} 次）`}
          </span>
        </div>
      </div>
    );
  }

  // Burned tombstone
  if (item.status === 'burned') {
    return (
      <div className="msg-row peer">
        <div className="tombstone-card burned">
          <span>🔥</span>
          <span>{kindLabel}已焚毁 · 服务端密文与本地内存均已清空</span>
        </div>
      </div>
    );
  }

  // Revealed state (active 20s countdown + anti-copy protection)
  if (item.status === 'revealed') {
    const secondsText = (remainingMs / 1000).toFixed(1);
    const pct = Math.max(0, Math.min(100, (remainingMs / REVEAL_DURATION_MS) * 100));
    const urgent = remainingMs <= 5_000;

    return (
      <div className="msg-row peer">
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
          <div className="revealed-header">
            <span className="revealed-alias">✦ {item.revealedAlias || '匿名星尘'}</span>
            <span className={`revealed-timer ${urgent ? 'urgent' : ''}`}>
              🔥 {secondsText}s 后自毁
            </span>
          </div>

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
            <div className="burn-bar-fill" style={{ width: `${pct}%` }} />
          </div>

          <div className="revealed-footer">
            <span className="revealed-hint">仅本次可见 · 已禁选中/复制/右键</span>
            <button
              type="button"
              className="btn btn-danger btn-sm"
              onClick={() => triggerBurn(false)}
              disabled={burningAnim}
            >
              立即焚毁
            </button>
          </div>
        </div>
      </div>
    );
  }

  // Sealed / Unsealing Threads-style Starlight Mask
  const isUnsealing = item.status === 'unsealing';
  return (
    <div className="msg-row peer">
      <button
        type="button"
        className={`starlight-sealed ${isUnsealing ? 'scattering' : ''}`}
        disabled={isUnsealing}
        onClick={() => onRequestUnseal(item.msgId)}
        aria-label={`点击拆封${kindLabel}`}
      >
        <StarlightCanvas />
        <div className="starlight-overlay">
          <div className="starlight-top">
            <span className="starlight-badge">
              {item.kind === 'image' ? '🖼️' : '✦'} {kindLabel} · 仅 1 次阅读
            </span>
            <span className="starlight-reads">
              剩余 {item.remainingReads}/{item.totalReads} 次
            </span>
          </div>
          <span className="starlight-cta">
            {isUnsealing ? '正在解密并从服务端销毁密文…' : '轻触散开星点 · 限时 20 秒可见'}
          </span>
        </div>
      </button>
    </div>
  );
};
