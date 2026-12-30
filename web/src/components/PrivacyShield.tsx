import React from 'react';

interface PrivacyShieldProps {
  visible: boolean;
}

/**
 * Opaque full-viewport shield engaged instantly on window blur or tab switch
 * whenever an unsealed message is open. The 20s burn timer keeps ticking underneath.
 */
export const PrivacyShield: React.FC<PrivacyShieldProps> = ({ visible }) => {
  if (!visible) return null;
  return (
    <div className="privacy-shield" role="alert" aria-live="assertive">
      <div className="privacy-shield-icon">🛡️</div>
      <h2 className="privacy-shield-title">隐私防窥已启动 · 内容已自动遮蔽</h2>
      <p className="privacy-shield-sub">
        检测到切换标签页或窗口失焦。回到本窗口恢复查看（20 秒焚毁倒计时持续进行中）。
      </p>
    </div>
  );
};
