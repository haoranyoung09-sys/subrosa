const ADJECTIVES = [
  '微光', '静默', '星尘', '雾影', '暗夜', '流萤',
  '霜降', '极光', '深空', '孤舟', '琥珀', '银灰',
  '月蚀', '浮岚', '苍穹', '零度', '余烬', '青岚',
] as const;

const NOUNS = [
  '旅人', '信使', '观测者', '行者', '脉冲', '回声',
  '棱镜', '飞鸟', '潮汐', '砂砾', '星环', '灯塔',
  '频谱', '残影', '轨迹', '微风', '彗尾', '坐标',
] as const;

/** Generates an ephemeral random anonymous codename kept only in browser memory. */
export function generateRandomAlias(): string {
  const buf = new Uint8Array(3);
  crypto.getRandomValues(buf);
  const adj = ADJECTIVES[buf[0] % ADJECTIVES.length];
  const noun = NOUNS[buf[1] % NOUNS.length];
  const num = (buf[2] % 90) + 10;
  return `${adj}${noun}-${num}`;
}

export function sanitizeAlias(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return generateRandomAlias();
  return Array.from(trimmed).slice(0, 20).join('');
}
