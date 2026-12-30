import React, { useState } from 'react';
import {
  type DerivedRoomSecrets,
  deriveRoomSecrets,
  generateOwnerToken,
  generateUrlSecret,
} from '../crypto/kdf';
import { ApiRequestError, createRoom, joinRoom } from '../protocol/client';
import type { OfflineTTLSec, RoomMode } from '../protocol/types';

export interface ActiveSessionInit {
  roomId: string;
  urlSecret: string;
  secrets: DerivedRoomSecrets;
  ticket: string;
  mode: RoomMode;
  maxMembers: number;
  offlineTtlSec: number;
  isOwner: boolean;
  ownerToken?: string;
}

interface HomeViewProps {
  bannerNotice: string | null;
  onEnterRoom: (session: ActiveSessionInit) => void;
  onOpenInviteLink: (roomId: string, urlSecret: string) => void;
}

function generateFriendlyPassphrase(): string {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  const buf = new Uint8Array(12);
  crypto.getRandomValues(buf);
  let out = '';
  for (let i = 0; i < buf.length; i++) {
    if (i > 0 && i % 4 === 0) out += '-';
    out += chars[buf[i] % chars.length];
  }
  return out;
}

export const HomeView: React.FC<HomeViewProps> = ({
  bannerNotice,
  onEnterRoom,
  onOpenInviteLink,
}) => {
  const [mode, setMode] = useState<RoomMode>('online_only');
  const [offlineTtlSec, setOfflineTtlSec] = useState<OfflineTTLSec>(86400);
  const [maxMembers, setMaxMembers] = useState<number>(2);
  const [password, setPassword] = useState<string>('');
  const [showPassword, setShowPassword] = useState<boolean>(false);
  const [pasteLink, setPasteLink] = useState<string>('');
  const [busy, setBusy] = useState<boolean>(false);
  const [error, setError] = useState<string | null>(null);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    if (!password) {
      setError('请先设置进房密码，对方需同时持有链接与密码才可进入');
      return;
    }

    setBusy(true);
    try {
      const urlSecret = generateUrlSecret();
      const ownerToken = generateOwnerToken();
      const secrets = await deriveRoomSecrets(urlSecret, password);

      const created = await createRoom({
        mode,
        maxMembers,
        offlineTtlSec: mode === 'offline_mailbox' ? offlineTtlSec : 86400,
        authProof: secrets.authProof,
        ownerToken,
      });

      const joined = await joinRoom({
        roomId: created.roomId,
        authProof: secrets.authProof,
        ownerToken,
      });

      // Clear password field immediately from component state
      setPassword('');

      window.history.replaceState(null, '', `/r/${created.roomId}#${urlSecret}`);
      onEnterRoom({
        roomId: created.roomId,
        urlSecret,
        secrets,
        ticket: joined.ticket,
        mode: created.mode,
        maxMembers: created.maxMembers,
        offlineTtlSec: created.offlineTtlSec,
        isOwner: true,
        ownerToken,
      });
    } catch (err) {
      if (err instanceof ApiRequestError) {
        setError(`创建房间失败（${err.body.error || err.status}）`);
      } else {
        setError(err instanceof Error ? err.message : '创建房间失败');
      }
    } finally {
      setBusy(false);
    }
  };

  const handleOpenPastedLink = (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    const trimmed = pasteLink.trim();
    if (!trimmed) return;
    try {
      const u = new URL(trimmed, window.location.origin);
      const match = u.pathname.match(/^\/r\/([A-Za-z0-9_-]{16,64})$/);
      const secret = u.hash.replace(/^#/, '');
      if (!match || !secret) {
        setError('邀请链接格式无效，需包含房间路径与 #密钥 片段');
        return;
      }
      window.history.replaceState(null, '', `/r/${match[1]}#${secret}`);
      onOpenInviteLink(match[1], secret);
    } catch {
      setError('无法解析该邀请链接');
    }
  };

  return (
    <div className="page-shell">
      <main className="card-panel">
        <h1 className="brand-title">Subrosa</h1>
        <p className="brand-sub">端到端加密，阅后即焚，关闭页面即清除。</p>

        {bannerNotice && <div className="notice-banner notice-info">{bannerNotice}</div>}
        {error && <div className="notice-banner notice-error">{error}</div>}

        <form onSubmit={handleCreate}>
          <div className="field-group">
            <div className="field-label">
              <span>房间模式</span>
            </div>
            <div className="seg-control" role="group" aria-label="房间模式">
              <button
                type="button"
                className={`seg-btn ${mode === 'online_only' ? 'active' : ''}`}
                onClick={() => setMode('online_only')}
              >
                仅在线瞬发
              </button>
              <button
                type="button"
                className={`seg-btn ${mode === 'offline_mailbox' ? 'active' : ''}`}
                onClick={() => setMode('offline_mailbox')}
              >
                离线盲信箱
              </button>
            </div>
            <p className="mode-desc-note">
              {mode === 'online_only'
                ? '至少 2 人同时在线方可发送，最后一人离开即清空。'
                : '对方离线也可加密留言，阅完即焚或到期销毁。'}
            </p>
          </div>

          {mode === 'offline_mailbox' && (
            <div className="field-group">
              <div className="field-label">
                <span>未读密文留存</span>
              </div>
              <div className="seg-control cols-3" role="group" aria-label="未读密文留存时长">
                {[
                  { sec: 3600 as OfflineTTLSec, label: '1 小时' },
                  { sec: 21600 as OfflineTTLSec, label: '6 小时' },
                  { sec: 86400 as OfflineTTLSec, label: '24 小时' },
                ].map((opt) => (
                  <button
                    key={opt.sec}
                    type="button"
                    className={`seg-btn ${offlineTtlSec === opt.sec ? 'active' : ''}`}
                    onClick={() => setOfflineTtlSec(opt.sec)}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>
          )}

          <div className="field-group">
            <div className="field-label">
              <span>人数上限</span>
              <span className="field-hint">按在场人数 k-1 次可拆封</span>
            </div>
            <div className="capacity-row">
              <input
                type="range"
                min={2}
                max={20}
                value={maxMembers}
                onChange={(e) => setMaxMembers(Number(e.target.value))}
              />
              <span className="capacity-badge">
                {maxMembers} 人{maxMembers === 2 ? ' (1v1)' : ''}
              </span>
            </div>
          </div>

          <div className="field-group">
            <div className="field-label">
              <span>进房密码</span>
              <span className="field-hint">通过独立渠道告知对方</span>
            </div>
            <div className="input-row">
              <input
                type={showPassword ? 'text' : 'password'}
                className="text-input"
                placeholder="输入房间密码"
                value={password}
                autoComplete="new-password"
                onChange={(e) => setPassword(e.target.value)}
              />
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => setShowPassword((v) => !v)}
              >
                {showPassword ? '隐藏' : '显示'}
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => {
                  setPassword(generateFriendlyPassphrase());
                  setShowPassword(true);
                }}
                title="生成随机高强度口令"
              >
                随机
              </button>
            </div>
          </div>

          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? '正在创建房间…' : '创建加密房间'}
          </button>
        </form>

        <div className="divider-row">或粘贴邀请链接</div>

        <form onSubmit={handleOpenPastedLink} className="input-row">
          <input
            type="text"
            className="text-input"
            placeholder="粘贴含 #密钥 的完整链接"
            value={pasteLink}
            onChange={(e) => setPasteLink(e.target.value)}
          />
          <button type="submit" className="btn btn-secondary">
            进入
          </button>
        </form>

        <p className="home-footnote">零账号 · 零本地存储 · 双击 Esc 清屏</p>
      </main>
    </div>
  );
};
