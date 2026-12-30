import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { decryptMessage, encryptMessage } from '../crypto/cipher';
import { randomMsgId, zeroize } from '../crypto/encoding';
import type { PreparedImage } from '../crypto/image';
import { generateRandomAlias, sanitizeAlias } from '../privacy/alias';
import {
  REVEAL_DURATION_MS,
  createDoubleEscDetector,
  isProtectedShortcut,
  scrubAddressBarToRoot,
} from '../privacy/guards';
import { RoomSocket, destroyRoom } from '../protocol/client';
import type { ServerFrame } from '../protocol/types';
import { Composer } from './Composer';
import type { ActiveSessionInit } from './HomeView';
import { InviteQrModal } from './InviteQrModal';
import { PrivacyShield } from './PrivacyShield';
import { StarlightCard, type TimelineMessage } from './StarlightCard';

interface RoomViewProps {
  session: ActiveSessionInit;
  onPanicExit: (reason: string) => void;
}

export const RoomView: React.FC<RoomViewProps> = ({ session, onPanicExit }) => {
  const [onlineCount, setOnlineCount] = useState<number>(1);
  const [maxMembers, setMaxMembers] = useState<number>(session.maxMembers);
  const [connected, setConnected] = useState<boolean>(false);
  const [fatalError, setFatalError] = useState<string | null>(null);
  const [destroyedNotice, setDestroyedNotice] = useState<string | null>(null);
  const [messages, setMessages] = useState<TimelineMessage[]>([]);
  const [alias, setAlias] = useState<string>(() => generateRandomAlias());
  const [editingAlias, setEditingAlias] = useState<boolean>(false);
  const [aliasDraft, setAliasDraft] = useState<string>('');
  const [showMoreMenu, setShowMoreMenu] = useState<boolean>(false);
  const [showFingerprint, setShowFingerprint] = useState<boolean>(false);
  const [showInviteQr, setShowInviteQr] = useState<boolean>(false);
  const [confirmDestroy, setConfirmDestroy] = useState<boolean>(false);
  const [destroying, setDestroying] = useState<boolean>(false);
  const [isWindowBlurred, setIsWindowBlurred] = useState<boolean>(false);
  const [toast, setToast] = useState<string | null>(null);

  const socketRef = useRef<RoomSocket | null>(null);
  const messagesRef = useRef<TimelineMessage[]>(messages);
  messagesRef.current = messages;
  const destroyedRef = useRef<boolean>(false);
  destroyedRef.current = Boolean(destroyedNotice);
  const toastTimerRef = useRef<number | null>(null);
  const timelineEndRef = useRef<HTMLDivElement | null>(null);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const moreBtnRef = useRef<HTMLButtonElement | null>(null);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
        toastTimerRef.current = null;
      }
    };
  }, []);

  const showToast = useCallback((text: string) => {
    setToast(text);
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
    }
    toastTimerRef.current = window.setTimeout(() => {
      setToast(null);
      toastTimerRef.current = null;
    }, 2800);
  }, []);

  const wipeAllRevealedMemory = useCallback(() => {
    for (const m of messagesRef.current) {
      if (m.revealedImageUrl) {
        URL.revokeObjectURL(m.revealedImageUrl);
      }
    }
  }, []);

  const executePanicWipe = useCallback(
    (reason: string) => {
      socketRef.current?.close();
      socketRef.current = null;
      wipeAllRevealedMemory();
      setShowMoreMenu(false);
      setEditingAlias(false);
      setShowInviteQr(false);
      setShowFingerprint(false);
      setConfirmDestroy(false);
      setMessages([]);
      scrubAddressBarToRoot();
      onPanicExit(reason);
    },
    [onPanicExit, wipeAllRevealedMemory]
  );

  const hasRevealedMessage = useMemo(
    () => messages.some((m) => m.status === 'revealed'),
    [messages]
  );
  const hasRevealedRef = useRef<boolean>(hasRevealedMessage);
  hasRevealedRef.current = hasRevealedMessage;

  const sweepExpiredRevealed = useCallback(() => {
    const now = Date.now();
    const hasExpired = messagesRef.current.some(
      (m) =>
        m.status === 'revealed' &&
        typeof m.revealedStartedAt === 'number' &&
        now >= m.revealedStartedAt + REVEAL_DURATION_MS
    );
    if (!hasExpired) return;
    setMessages((prev) =>
      prev.map((m) => {
        if (
          m.status !== 'revealed' ||
          typeof m.revealedStartedAt !== 'number' ||
          now < m.revealedStartedAt + REVEAL_DURATION_MS
        ) {
          return m;
        }
        if (m.revealedImageUrl) {
          URL.revokeObjectURL(m.revealedImageUrl);
        }
        return {
          ...m,
          status: 'burned',
          revealedAlias: undefined,
          revealedText: undefined,
          revealedImageUrl: undefined,
          revealedStartedAt: undefined,
        };
      })
    );
  }, []);

  // Close header "更多" popover on outside click
  useEffect(() => {
    if (!showMoreMenu) return;
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (popoverRef.current?.contains(target)) return;
      if (moreBtnRef.current?.contains(target)) return;
      setShowMoreMenu(false);
      setEditingAlias(false);
    };
    document.addEventListener('mousedown', onPointerDown);
    return () => document.removeEventListener('mousedown', onPointerDown);
  }, [showMoreMenu]);

  // Connect WebSocket once with single-use ticket (deferred 0ms so StrictMode mount/unmount never burns ticket)
  useEffect(() => {
    let disposed = false;
    const sock = new RoomSocket();
    socketRef.current = sock;

    const handleFrame = async (frame: ServerFrame) => {
      if (disposed) return;
      switch (frame.type) {
        case 'room_state': {
          setConnected(true);
          setFatalError(null);
          if (typeof frame.onlineCount === 'number') setOnlineCount(frame.onlineCount);
          if (typeof frame.maxMembers === 'number') setMaxMembers(frame.maxMembers);
          if (Array.isArray(frame.envelopes)) {
            setMessages(
              frame.envelopes.map((env) => ({
                msgId: env.msgId,
                kind: env.kind,
                isSelf: env.isSelf,
                totalReads: env.totalReads,
                remainingReads: env.remainingReads,
                createdAt: env.createdAt,
                status: env.remainingReads > 0 ? 'sealed' : 'burned',
              }))
            );
          }
          break;
        }
        case 'presence': {
          if (typeof frame.onlineCount === 'number') setOnlineCount(frame.onlineCount);
          if (typeof frame.maxMembers === 'number') setMaxMembers(frame.maxMembers);
          break;
        }
        case 'envelope': {
          const env = frame.envelope;
          if (!env) break;
          setMessages((prev) => {
            if (prev.some((m) => m.msgId === env.msgId)) return prev;
            return [
              ...prev,
              {
                msgId: env.msgId,
                kind: env.kind,
                isSelf: env.isSelf,
                totalReads: env.totalReads,
                remainingReads: env.remainingReads,
                createdAt: env.createdAt,
                status: 'sealed',
              },
            ];
          });
          break;
        }
        case 'unseal_result': {
          if (!frame.msgId || !frame.kind || !frame.salt || !frame.iv || !frame.ciphertext) {
            break;
          }
          try {
            const dec = await decryptMessage({
              msgRootKey: session.secrets.msgRootKey,
              roomId: session.roomId,
              msgId: frame.msgId,
              kind: frame.kind,
              salt: frame.salt,
              iv: frame.iv,
              ciphertext: frame.ciphertext,
            });
            if (
              disposed ||
              destroyedRef.current ||
              !messagesRef.current.some((m) => m.msgId === frame.msgId)
            ) {
              zeroize(dec.imageBytes);
              return;
            }
            let imgUrl: string | undefined;
            if (dec.kind === 'image' && dec.imageBytes) {
              const copy = new Uint8Array(dec.imageBytes.byteLength);
              copy.set(dec.imageBytes);
              const blob = new Blob([copy], { type: dec.mime || 'image/webp' });
              zeroize(copy);
              // Zeroize raw decrypted image buffer immediately after Blob copy so it never sits in JS heap.
              zeroize(dec.imageBytes);
              imgUrl = URL.createObjectURL(blob);
            }
            const startedAt = Date.now();
            setMessages((prev) =>
              prev.map((m) =>
                m.msgId === frame.msgId
                  ? {
                      ...m,
                      remainingReads: frame.remainingReads ?? 0,
                      status: 'revealed',
                      revealedAlias: dec.alias,
                      revealedText: dec.text,
                      revealedImageUrl: imgUrl,
                      revealedStartedAt: startedAt,
                    }
                  : m
              )
            );
          } catch {
            if (disposed) return;
            showToast('密文解密校验失败：密钥不匹配或数据已受损');
            setMessages((prev) =>
              prev.map((m) => (m.msgId === frame.msgId ? { ...m, status: 'burned' } : m))
            );
          }
          break;
        }
        case 'envelope_updated': {
          if (!frame.msgId) break;
          setMessages((prev) =>
            prev.map((m) =>
              m.msgId === frame.msgId
                ? { ...m, remainingReads: frame.remainingReads ?? m.remainingReads }
                : m
            )
          );
          break;
        }
        case 'envelope_burned': {
          if (!frame.msgId) break;
          setMessages((prev) =>
            prev.map((m) => {
              if (m.msgId !== frame.msgId) return m;
              // Do NOT cut short this reader's active 20s reveal OR in-flight async decryption!
              // If this reader lost the race, the server's error(msgId) frame will transition unsealing -> burned.
              if (m.status === 'revealed' || m.status === 'unsealing') {
                return { ...m, remainingReads: 0 };
              }
              return { ...m, remainingReads: 0, status: 'burned' };
            })
          );
          break;
        }
        case 'room_destroyed': {
          destroyedRef.current = true;
          setConnected(false);
          setShowMoreMenu(false);
          setEditingAlias(false);
          setShowInviteQr(false);
          setShowFingerprint(false);
          setConfirmDestroy(false);
          wipeAllRevealedMemory();
          setMessages([]);
          scrubAddressBarToRoot();
          setDestroyedNotice('房间已被房主销毁，所有连接与未读密文已清空。');
          break;
        }
        case 'error': {
          const errText = frame.message || frame.code || '操作失败';
          showToast(errText);
          if (
            frame.code === 'room_full' ||
            frame.code === 'room_not_found' ||
            frame.code === 'invalid_ticket' ||
            frame.code === 'auth_required' ||
            frame.code === 'join_failed'
          ) {
            setConnected(false);
            setFatalError(errText);
          }
          const matchesTarget = (m: TimelineMessage) =>
            frame.msgId ? m.msgId === frame.msgId && m.status === 'unsealing' : m.status === 'unsealing';
          if (frame.code === 'burned_or_not_found' || frame.code === 'already_read') {
            setMessages((prev) =>
              prev.map((m) => (matchesTarget(m) ? { ...m, status: 'burned' } : m))
            );
          } else if (
            frame.code === 'sender_cannot_read' ||
            frame.code === 'unseal_failed' ||
            frame.code === 'invalid_message'
          ) {
            setMessages((prev) =>
              prev.map((m) => (matchesTarget(m) ? { ...m, status: 'sealed' } : m))
            );
          }
          break;
        }
      }
    };

    const connectTimer = window.setTimeout(() => {
      if (disposed) return;
      sock.connect(session.roomId, session.ticket, {
        onFrame: (f) => {
          void handleFrame(f);
        },
        onClose: () => {
          if (disposed) return;
          setConnected(false);
          if (!destroyedRef.current) {
            setFatalError((prev) => prev ?? '连接已断开（房间可能已过期或网络中断），请返回重新进入。');
          }
        },
        onError: () => {
          if (disposed) return;
          setConnected(false);
        },
      });
    }, 0);

    return () => {
      disposed = true;
      window.clearTimeout(connectTimer);
      sock.close();
      wipeAllRevealedMemory();
    };
  }, [session.roomId, session.ticket, session.secrets.msgRootKey, showToast, wipeAllRevealedMemory]);

  // Auto-scroll timeline on new envelope
  useEffect(() => {
    timelineEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages.length]);

  // Privacy Guard 1: Double-Esc Emergency Panic Wipe (stable listener so burning a card never drops Esc #1)
  useEffect(() => {
    const detector = createDoubleEscDetector(() => {
      executePanicWipe('已清屏退出，本地密钥与地址栏锚点均已清除。');
    });
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (e.repeat) return;
        const triggered = detector.handleKey('Escape', Date.now());
        if (!triggered) {
          setShowMoreMenu(false);
          setShowFingerprint(false);
          setShowInviteQr(false);
          setConfirmDestroy(false);
          setEditingAlias(false);
          showToast('再按一次 Esc 立即清屏退出');
        }
        return;
      }
      detector.handleKey(e.key, Date.now());
      if (hasRevealedRef.current && isProtectedShortcut(e)) {
        e.preventDefault();
        showToast('阅读期间已禁用复制、保存与打印快捷键');
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [executePanicWipe, showToast]);

  // Privacy Guard 2: Blur / Tab Switch Auto-Shield (sweeps expired cards BEFORE lifting shield!)
  useEffect(() => {
    const onHide = () => setIsWindowBlurred(true);
    const onShow = () => {
      if (!document.hidden) {
        sweepExpiredRevealed();
        setIsWindowBlurred(false);
      }
    };
    const onVisibility = () => {
      if (document.hidden) {
        setIsWindowBlurred(true);
      } else {
        sweepExpiredRevealed();
        setIsWindowBlurred(false);
      }
    };

    window.addEventListener('blur', onHide);
    window.addEventListener('focus', onShow);
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      window.removeEventListener('blur', onHide);
      window.removeEventListener('focus', onShow);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [sweepExpiredRevealed]);

  // Privacy Guard 3: Global copy/contextmenu block while any unsealed content is visible
  useEffect(() => {
    if (!hasRevealedMessage) return;
    const blockEvent = (e: Event) => {
      if (e.defaultPrevented) return;
      e.preventDefault();
      showToast('阅读期间已禁用复制与右键菜单');
    };
    document.addEventListener('copy', blockEvent);
    document.addEventListener('cut', blockEvent);
    document.addEventListener('contextmenu', blockEvent);
    return () => {
      document.removeEventListener('copy', blockEvent);
      document.removeEventListener('cut', blockEvent);
      document.removeEventListener('contextmenu', blockEvent);
    };
  }, [hasRevealedMessage, showToast]);

  const handleSendText = async (text: string) => {
    const sock = socketRef.current;
    if (!sock) {
      throw new Error('连接已断开，无法发送');
    }
    const msgId = randomMsgId();
    const wire = await encryptMessage({
      msgRootKey: session.secrets.msgRootKey,
      roomId: session.roomId,
      msgId,
      payload: {
        kind: 'text',
        alias,
        text,
        sentAt: Date.now(),
      },
    });
    sock.sendMessage(wire);
  };

  const handleSendImage = async (img: PreparedImage) => {
    const sock = socketRef.current;
    if (!sock) {
      throw new Error('连接已断开，无法发送');
    }
    const msgId = randomMsgId();
    const wire = await encryptMessage({
      msgRootKey: session.secrets.msgRootKey,
      roomId: session.roomId,
      msgId,
      payload: {
        kind: 'image',
        alias,
        imageBytes: img.bytes,
        mime: img.mime,
        sentAt: Date.now(),
      },
    });
    sock.sendMessage(wire);
  };

  const handleRequestUnseal = useCallback(
    (msgId: string) => {
      setMessages((prev) =>
        prev.map((m) => (m.msgId === msgId && m.status === 'sealed' ? { ...m, status: 'unsealing' } : m))
      );
      try {
        socketRef.current?.requestUnseal(msgId);
      } catch {
        showToast('连接已断开，无法拆封');
        setMessages((prev) =>
          prev.map((m) => (m.msgId === msgId && m.status === 'unsealing' ? { ...m, status: 'sealed' } : m))
        );
      }
    },
    [showToast]
  );

  const handleBurnRevealed = useCallback((msgId: string) => {
    setMessages((prev) =>
      prev.map((m) => {
        if (m.msgId !== msgId) return m;
        if (m.revealedImageUrl) {
          URL.revokeObjectURL(m.revealedImageUrl);
        }
        return {
          ...m,
          status: 'burned',
          revealedAlias: undefined,
          revealedText: undefined,
          revealedImageUrl: undefined,
          revealedStartedAt: undefined,
        };
      })
    );
  }, []);

  const inviteUrl = useMemo(
    () => `${window.location.origin}/r/${session.roomId}#${session.urlSecret}`,
    [session.roomId, session.urlSecret]
  );

  const handleCopyInviteLink = async () => {
    try {
      await navigator.clipboard.writeText(inviteUrl);
      showToast('邀请链接已复制，请通过独立渠道告知进房密码');
    } catch {
      showToast('浏览器限制剪贴板访问，请直接复制地址栏链接');
    }
  };

  const handleOwnerDestroy = async () => {
    if (!session.ownerToken || destroying) return;
    setDestroying(true);
    try {
      await destroyRoom(session.roomId, session.ownerToken);
      setConfirmDestroy(false);
    } catch {
      showToast('销毁房间请求失败');
    } finally {
      setDestroying(false);
    }
  };

  const modeLabel =
    session.mode === 'online_only'
      ? '仅在线'
      : `离线 ${Math.round(session.offlineTtlSec / 3600)}h`;

  const safetyPreview = session.secrets.safetyCode.slice(0, 4);

  return (
    <div className="room-shell">
      <PrivacyShield visible={(hasRevealedMessage || showInviteQr) && isWindowBlurred} />

      <header className="room-header">
        <div className="room-header-left">
          <button
            type="button"
            className="header-action-btn"
            onClick={() => executePanicWipe('已清屏退出，本地密钥与历史锚点已清除。')}
            title="清屏退出（或短按两次 Esc）"
          >
            &lt; 退出
          </button>
        </div>

        <div className="room-header-center">
          <span
            className={`conn-dot ${connected ? '' : 'offline'}`}
            aria-label={connected ? '已连接' : '连接中断'}
          />
          <span className="room-title">Subrosa</span>
          <span className="room-count">
            {onlineCount}/{maxMembers}
          </span>
          <span className="room-mode-tag">{modeLabel}</span>
        </div>

        <div className="room-header-right">
          <button
            ref={moreBtnRef}
            type="button"
            className="header-action-btn primary"
            aria-expanded={showMoreMenu}
            aria-haspopup="menu"
            onClick={() => {
              setShowMoreMenu((open) => {
                if (open) setEditingAlias(false);
                return !open;
              });
            }}
          >
            更多
          </button>
        </div>

        {showMoreMenu && (
          <div ref={popoverRef} className="room-popover" role="menu">
            <button
              type="button"
              className="room-popover-item"
              role="menuitem"
              disabled={Boolean(destroyedNotice)}
              onClick={() => {
                setShowMoreMenu(false);
                void handleCopyInviteLink();
              }}
            >
              <span>复制邀请链接</span>
            </button>

            <button
              type="button"
              className="room-popover-item"
              role="menuitem"
              disabled={Boolean(destroyedNotice)}
              onClick={() => {
                setShowMoreMenu(false);
                setShowInviteQr(true);
              }}
            >
              <span>面对面二维码</span>
            </button>

            <button
              type="button"
              className="room-popover-item"
              role="menuitem"
              onClick={() => {
                setShowMoreMenu(false);
                setShowFingerprint(true);
              }}
            >
              <span>安全指纹</span>
              <span className="room-popover-sub">{safetyPreview}</span>
            </button>

            <button
              type="button"
              className="room-popover-item"
              role="menuitem"
              onClick={() => {
                if (editingAlias) {
                  setEditingAlias(false);
                } else {
                  setAliasDraft(alias);
                  setEditingAlias(true);
                }
              }}
            >
              <span>匿名代号</span>
              <span className="room-popover-sub">{alias}</span>
            </button>

            {editingAlias && (
              <div className="alias-editor">
                <input
                  className="alias-input"
                  value={aliasDraft}
                  maxLength={20}
                  autoFocus
                  aria-label="修改匿名代号"
                  onChange={(e) => setAliasDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
                    if (e.key === 'Enter') {
                      setAlias(sanitizeAlias(aliasDraft));
                      setEditingAlias(false);
                    }
                  }}
                />
                <div className="alias-editor-actions">
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => {
                      const next = generateRandomAlias();
                      setAlias(next);
                      setAliasDraft(next);
                    }}
                  >
                    随机
                  </button>
                  <button
                    type="button"
                    className="btn btn-primary"
                    onClick={() => {
                      setAlias(sanitizeAlias(aliasDraft));
                      setEditingAlias(false);
                    }}
                  >
                    保存
                  </button>
                </div>
              </div>
            )}

            <div className="room-popover-divider" />

            <button
              type="button"
              className="room-popover-item"
              role="menuitem"
              onClick={() => executePanicWipe('已清屏退出，本地密钥与历史锚点已清除。')}
            >
              <span>清屏退出</span>
              <span className="room-popover-sub">Esc×2</span>
            </button>

            {session.isOwner && session.ownerToken && !destroyedNotice && (
              <button
                type="button"
                className="room-popover-item danger"
                role="menuitem"
                onClick={() => {
                  setShowMoreMenu(false);
                  setConfirmDestroy(true);
                }}
              >
                <span>销毁房间</span>
              </button>
            )}
          </div>
        )}
      </header>

      <section className="timeline">
        {fatalError && !destroyedNotice && (
          <div
            className="notice-banner notice-error"
            style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}
          >
            <span>{fatalError}</span>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              onClick={() => executePanicWipe('已断开连接并清理本地会话内存。')}
            >
              返回首页
            </button>
          </div>
        )}

        {destroyedNotice ? (
          <div className="empty-timeline">
            <div className="notice-banner notice-error">{destroyedNotice}</div>
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => executePanicWipe('已离开已销毁的房间。')}
            >
              返回首页
            </button>
          </div>
        ) : messages.length === 0 ? (
          <div className="empty-timeline">
            <p>
              端到端加密通道已就绪。点击未读粒子云即可拆封，内容限时可见 20 秒后自动焚毁。
            </p>
            <div className="empty-actions">
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => void handleCopyInviteLink()}
              >
                复制邀请链接
              </button>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => setShowInviteQr(true)}
              >
                面对面二维码
              </button>
            </div>
          </div>
        ) : (
          messages.map((item) => (
            <StarlightCard
              key={item.msgId}
              item={item}
              onRequestUnseal={handleRequestUnseal}
              onBurnRevealed={handleBurnRevealed}
              onCopyBlocked={() => showToast('阅读期间已禁用复制与右键菜单')}
            />
          ))
        )}
        <div ref={timelineEndRef} />
      </section>

      {!destroyedNotice && (
        <Composer
          mode={session.mode}
          onlineCount={onlineCount}
          disabled={!connected}
          onSendText={handleSendText}
          onSendImage={handleSendImage}
          onError={showToast}
        />
      )}

      {/* Local Offline Invite QR Modal */}
      <InviteQrModal
        visible={showInviteQr && !destroyedNotice}
        inviteUrl={inviteUrl}
        onCopyLink={() => void handleCopyInviteLink()}
        onClose={() => setShowInviteQr(false)}
      />

      {/* Safety Fingerprint Modal */}
      {showFingerprint && (
        <div className="modal-backdrop" onClick={() => setShowFingerprint(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 className="modal-title">安全指纹</h3>
            <p className="modal-desc">
              该指纹由链接 <code>#密钥</code> 与房间密码在本地联合派生。若你与对方看到完全相同的符号与编码，说明双方使用同一把端到端主密钥。
            </p>
            <div className="fingerprint-symbols">
              {session.secrets.safetySymbols.map((sym, idx) => (
                <span key={idx}>{sym}</span>
              ))}
            </div>
            <div className="fingerprint-code">{session.secrets.safetyCode}</div>
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => setShowFingerprint(false)}
            >
              关闭
            </button>
          </div>
        </div>
      )}

      {/* Owner One-Click Destroy Confirmation Modal */}
      {confirmDestroy && (
        <div className="modal-backdrop" onClick={() => setConfirmDestroy(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 className="modal-title danger">确认销毁房间</h3>
            <p className="modal-desc">
              此操作不可逆：服务端将立即清空该房间、所有未拆封密文与全部在线连接，并通知房内所有成员。
            </p>
            <div className="modal-actions">
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => setConfirmDestroy(false)}
                disabled={destroying}
              >
                取消
              </button>
              <button
                type="button"
                className="btn btn-danger"
                onClick={() => void handleOwnerDestroy()}
                disabled={destroying}
              >
                {destroying ? '正在销毁…' : '立即销毁'}
              </button>
            </div>
          </div>
        </div>
      )}

      {toast && <div className="toast-bar">{toast}</div>}
    </div>
  );
};
