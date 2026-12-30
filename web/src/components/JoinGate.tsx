import React, { useCallback, useEffect, useState } from 'react';
import { deriveRoomSecrets, parseUrlSecret } from '../crypto/kdf';
import { createDoubleEscDetector, scrubAddressBarToRoot } from '../privacy/guards';
import { ApiRequestError, fetchRoomMeta, joinRoom } from '../protocol/client';
import type { RoomMetaResponse } from '../protocol/types';
import type { ActiveSessionInit } from './HomeView';

interface JoinGateProps {
  roomId: string;
  urlSecret: string;
  onEnterRoom: (session: ActiveSessionInit) => void;
  onGoHome: () => void;
}

export const JoinGate: React.FC<JoinGateProps> = ({
  roomId,
  urlSecret,
  onEnterRoom,
  onGoHome,
}) => {
  const [meta, setMeta] = useState<RoomMetaResponse | null>(null);
  const [loadingMeta, setLoadingMeta] = useState(true);
  const [secretError, setSecretError] = useState<string | null>(null);
  const [roomMissing, setRoomMissing] = useState(false);
  const [password, setPassword] = useState('');
  const [joining, setJoining] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [cooldownSec, setCooldownSec] = useState<number>(0);

  const loadMeta = useCallback(async () => {
    setLoadingMeta(true);
    setRoomMissing(false);
    setError(null);
    try {
      const m = await fetchRoomMeta(roomId);
      setMeta(m);
    } catch (err) {
      if (err instanceof ApiRequestError && err.status === 404) {
        setRoomMissing(true);
      } else {
        setError('无法连接盲中继服务器，请稍后重试');
      }
    } finally {
      setLoadingMeta(false);
    }
  }, [roomId]);

  useEffect(() => {
    try {
      parseUrlSecret(urlSecret);
      setSecretError(null);
    } catch (err) {
      setSecretError(err instanceof Error ? err.message : '链接缺少端到端密钥片段 (#secret)');
    }
    void loadMeta();
  }, [urlSecret, loadMeta]);

  // Cooldown countdown ticker (only starts/clears interval when transitioning cooling <-> idle)
  const isCoolingDown = cooldownSec > 0;
  useEffect(() => {
    if (!isCoolingDown) return;
    const t = window.setInterval(() => {
      setCooldownSec((s) => {
        if (s <= 1) {
          setError(null);
          return 0;
        }
        return s - 1;
      });
    }, 1000);
    return () => window.clearInterval(t);
  }, [isCoolingDown]);

  // Double-Esc emergency scrub on JoinGate (clears typed password and #secret from URL)
  useEffect(() => {
    const detector = createDoubleEscDetector(() => {
      setPassword('');
      scrubAddressBarToRoot();
      onGoHome();
    });
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && e.repeat) return;
      detector.handleKey(e.key, Date.now());
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [onGoHome]);

  const handleJoin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (secretError || !password || cooldownSec > 0) return;
    setJoining(true);
    setError(null);
    try {
      const secrets = await deriveRoomSecrets(urlSecret, password);
      const joined = await joinRoom({
        roomId,
        authProof: secrets.authProof,
      });
      setPassword('');
      onEnterRoom({
        roomId: joined.roomId,
        urlSecret,
        secrets,
        ticket: joined.ticket,
        mode: joined.mode,
        maxMembers: joined.maxMembers,
        offlineTtlSec: joined.offlineTtlSec,
        isOwner: joined.isOwner,
      });
    } catch (err) {
      if (err instanceof ApiRequestError) {
        const code = err.body.error;
        if (err.status === 429 || code === 'rate_limited') {
          const sec = err.body.retryAfterSec ?? 300;
          setCooldownSec(sec);
          setError(`密码连续输错 5 次，已触发限流冷却，请等待 ${formatCooldown(sec)} 后重试`);
        } else if (err.status === 401 || code === 'invalid_password') {
          const rem = err.body.attemptsRemaining;
          setError(
            typeof rem === 'number'
              ? `密码或链接密钥不正确（还剩 ${rem} 次尝试机会）`
              : '密码或链接密钥不正确'
          );
        } else if (err.status === 409 || code === 'room_full') {
          setError('房间人数已满，无法加入');
          void loadMeta();
        } else if (err.status === 404 || code === 'room_not_found') {
          setRoomMissing(true);
        } else {
          setError(`验证失败（${code || err.status}）`);
        }
      } else {
        setError(err instanceof Error ? err.message : '加入房间失败');
      }
    } finally {
      setJoining(false);
    }
  };

  return (
    <div className="page-shell">
      <main className="card-panel">
        <div className="brand-header">
          <div className="brand-orb">✦</div>
          <h1 className="brand-title">进入加密房间</h1>
        </div>
        <p className="brand-sub">
          链接中的 <code>#密钥</code> 仅在你的浏览器本地参与密钥派生，绝不会发送给服务端。
        </p>

        {secretError && (
          <div className="notice-banner notice-error">
            <strong>无法解密房间：</strong>
            {secretError}。请向房主重新索要包含 <code>#</code> 密钥片段的完整邀请链接。
          </div>
        )}

        {loadingMeta ? (
          <div className="notice-banner notice-info">正在检查房间状态…</div>
        ) : roomMissing ? (
          <>
            <div className="notice-banner notice-error">
              该房间不存在、已过期，或已被房主一键彻底销毁。
            </div>
            <button type="button" className="btn btn-primary" onClick={onGoHome}>
              返回首页创建新房间
            </button>
          </>
        ) : (
          <>
            {meta && (
              <div className="notice-banner notice-info">
                模式：
                <strong>
                  {meta.mode === 'online_only'
                    ? '仅在线瞬发'
                    : `离线盲信箱（最长留存 ${Math.round(meta.offlineTtlSec / 3600)}h）`}
                </strong>
                {' · '}
                当前人数：
                <strong>
                  {meta.onlineCount} / {meta.maxMembers}
                </strong>
              </div>
            )}

            {meta?.isFull && (
              <div className="notice-banner notice-warn">
                当前房间已达到人数上限（{meta.onlineCount}/{meta.maxMembers}）。请稍后刷新重试。
              </div>
            )}

            {error && <div className="notice-banner notice-error">{error}</div>}

            {cooldownSec > 0 && (
              <div className="notice-banner notice-warn">
                冷却倒计时：<strong>{formatCooldown(cooldownSec)}</strong>
              </div>
            )}

            <form onSubmit={handleJoin}>
              <div className="field-group">
                <div className="field-label">
                  <span>输入房间密码</span>
                  <span>与 #密钥 联合派生主密钥</span>
                </div>
                <input
                  type="password"
                  className="text-input"
                  placeholder="请输入房主告知的进房密码"
                  value={password}
                  autoComplete="off"
                  disabled={Boolean(secretError) || joining || cooldownSec > 0 || Boolean(meta?.isFull)}
                  onChange={(e) => setPassword(e.target.value)}
                />
              </div>

              <button
                type="submit"
                className="btn btn-primary"
                disabled={
                  Boolean(secretError) ||
                  !password ||
                  joining ||
                  cooldownSec > 0 ||
                  Boolean(meta?.isFull)
                }
              >
                {joining ? '正在校验并建立端到端通道…' : '✦ 解锁并进入房间'}
              </button>
            </form>

            <div style={{ marginTop: 12, display: 'flex', gap: 8 }}>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => void loadMeta()}>
                刷新状态
              </button>
              <button type="button" className="btn btn-secondary btn-sm" onClick={onGoHome}>
                返回首页
              </button>
            </div>
          </>
        )}
      </main>
    </div>
  );
};

function formatCooldown(sec: number): string {
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}
