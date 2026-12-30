import QRCode from 'qrcode';
import React, { useMemo } from 'react';

interface InviteQrModalProps {
  visible: boolean;
  inviteUrl: string;
  onCopyLink: () => void;
  onClose: () => void;
}

const QUIET_ZONE = 4;

interface QrSvgData {
  viewBoxSize: number;
  pathD: string;
}

function buildQrSvgData(value: string): QrSvgData | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  try {
    const qr = QRCode.create(trimmed, { errorCorrectionLevel: 'M' });
    const size = qr.modules.size;
    const segments: string[] = [];
    for (let row = 0; row < size; row++) {
      for (let col = 0; col < size; col++) {
        if (qr.modules.get(row, col)) {
          segments.push(`M${col + QUIET_ZONE} ${row + QUIET_ZONE}h1v1h-1z`);
        }
      }
    }
    return {
      viewBoxSize: size + QUIET_ZONE * 2,
      pathD: segments.join(''),
    };
  } catch {
    return null;
  }
}

export const InviteQrModal: React.FC<InviteQrModalProps> = ({
  visible,
  inviteUrl,
  onCopyLink,
  onClose,
}) => {
  const qrData = useMemo(
    () => (visible ? buildQrSvgData(inviteUrl) : null),
    [visible, inviteUrl]
  );

  if (!visible) return null;

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-card" onClick={(e) => e.stopPropagation()}>
        <h3 style={{ margin: '0 0 8px', fontSize: 17 }}>📱 面对面邀请二维码</h3>
        <p style={{ margin: 0, fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.55 }}>
          二维码在浏览器本地离线生成，仅包含邀请链接与 <code>#密钥</code>，<strong>不包含进房密码</strong>。请让对方手机扫码打开后，通过口头或独立渠道告知密码。
        </p>

        <div className="qr-stage">
          {qrData ? (
            <div
              className="qr-frame"
              draggable={false}
              onContextMenu={(e) => e.preventDefault()}
            >
              <svg
                className="qr-svg"
                role="img"
                aria-label="房间邀请二维码（仅含邀请链接与端到端密钥片段）"
                viewBox={`0 0 ${qrData.viewBoxSize} ${qrData.viewBoxSize}`}
                shapeRendering="crispEdges"
              >
                <rect
                  width={qrData.viewBoxSize}
                  height={qrData.viewBoxSize}
                  fill="#ffffff"
                />
                <path d={qrData.pathD} fill="#07080d" />
              </svg>
            </div>
          ) : (
            <div className="notice-banner notice-error" style={{ width: '100%', margin: 0 }}>
              无法生成邀请二维码，请改用「复制邀请链接」分享。
            </div>
          )}
          <div className="qr-hint">
            窗口失焦自动防窥遮蔽 · 关闭弹窗或按 Esc×2 立即清除
          </div>
        </div>

        <div style={{ display: 'flex', gap: 10 }}>
          <button
            type="button"
            className="btn btn-secondary"
            style={{ flex: 1 }}
            onClick={onCopyLink}
          >
            🔗 复制邀请链接
          </button>
          <button
            type="button"
            className="btn btn-primary"
            style={{ flex: 1 }}
            onClick={onClose}
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
};
