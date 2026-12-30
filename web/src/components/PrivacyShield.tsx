import React from 'react';

interface PrivacyShieldProps {
  visible: boolean;
}

/**
 * Opaque full-viewport shield engaged instantly on window blur or tab switch
 * whenever an unsealed message or invite QR is open. The 20s burn timer keeps ticking underneath.
 */
export const PrivacyShield: React.FC<PrivacyShieldProps> = ({ visible }) => {
  if (!visible) return null;
  return (
    <div className="privacy-shield" role="alert" aria-live="assertive">
      <h2 className="privacy-shield-title">隐私防窥已启动</h2>
      <p className="privacy-shield-sub">
        检测到窗口失焦或切换标签页，回到本窗口恢复查看（20 秒倒计时持续进行中）。
      </p>
    </div>
  );
};
