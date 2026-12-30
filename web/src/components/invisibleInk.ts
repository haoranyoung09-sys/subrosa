export interface Point {
  x: number;
  y: number;
}

export interface PointerState {
  x: number;
  y: number;
  active: boolean;
}

export interface InkFieldOptions {
  width: number;
  height: number;
  kind: 'text' | 'image';
  reducedMotion: boolean;
  pointerRef: { current: PointerState };
}

export interface InkBurstOptions {
  width: number;
  height: number;
  origin: Point;
  kind: 'text' | 'image';
  onDone: () => void;
}

interface InkSprites {
  deep: HTMLCanvasElement;
  mid: HTMLCanvasElement;
  soft: HTMLCanvasElement;
  mist: HTMLCanvasElement;
}

interface FieldParticle {
  x: number;
  y: number;
  ox: number;
  oy: number;
  depth: number;
  size: number;
  phase: number;
  freq: number;
  baseAlpha: number;
}

interface BurstParticle {
  x: number;
  y: number;
  vx: number;
  vy: number;
  depth: number;
  size: number;
  alpha: number;
}

let cachedSprites: InkSprites | null = null;

function makeSoftDotSprite(rgb: string, radiusPx: number, coreStop: number): HTMLCanvasElement | null {
  const c = document.createElement('canvas');
  const s = Math.ceil(radiusPx * 4);
  c.width = s;
  c.height = s;
  const g = c.getContext('2d');
  if (!g) return null;
  const half = s / 2;
  const grad = g.createRadialGradient(half, half, 0, half, half, half);
  grad.addColorStop(0, `rgba(${rgb}, 1)`);
  grad.addColorStop(coreStop, `rgba(${rgb}, 0.62)`);
  grad.addColorStop(1, `rgba(${rgb}, 0)`);
  g.fillStyle = grad;
  g.fillRect(0, 0, s, s);
  return c;
}

function getInkSprites(): InkSprites | null {
  if (cachedSprites) return cachedSprites;
  // Deeper monochrome ink palette tuned for high-contrast clarity on #F5F5F5 canvas
  const deep = makeSoftDotSprite('13,13,13', 4, 0.42);
  const mid = makeSoftDotSprite('38,38,38', 4, 0.42);
  const soft = makeSoftDotSprite('74,74,74', 4, 0.36);
  const mist = makeSoftDotSprite('115,115,115', 7, 0.22);
  if (!deep || !mid || !soft || !mist) return null;
  cachedSprites = { deep, mid, soft, mist };
  return cachedSprites;
}

/**
 * Signed-distance feather mask inside a rounded rectangle (0 outside, smoothly ramping to 1 inward).
 * Eliminates harsh rectangular box edges so floating ink grains form an organic capsule cloud.
 */
export function roundedRectMask(
  x: number,
  y: number,
  w: number,
  h: number,
  radius: number,
  feather: number
): number {
  const cx = w / 2;
  const cy = h / 2;
  const bx = w / 2 - radius - feather * 0.5;
  const by = h / 2 - radius - feather * 0.5;
  const qx = Math.abs(x - cx) - Math.max(0, bx);
  const qy = Math.abs(y - cy) - Math.max(0, by);
  const outside = Math.hypot(Math.max(qx, 0), Math.max(qy, 0));
  const inside = Math.min(Math.max(qx, qy), 0);
  const dist = outside + inside - radius;
  if (dist >= 0) return 0;
  return Math.min(1, -dist / feather);
}

function pickSprite(sprites: InkSprites, depth: number): HTMLCanvasElement {
  if (depth < 0.16) return sprites.mist;
  if (depth < 0.42) return sprites.soft;
  if (depth < 0.72) return sprites.mid;
  return sprites.deep;
}

export function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return false;
  }
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * Mounts an iOS Invisible Ink-inspired deep-ink particle cloud on the provided canvas.
 * Idle particles breathe gently in place; pointer hover softly repels nearby grains with spring return.
 */
export function mountInvisibleInkField(
  canvas: HTMLCanvasElement,
  opts: InkFieldOptions
): () => void {
  const ctx = canvas.getContext('2d');
  if (!ctx) return () => {};
  const sprites = getInkSprites();
  if (!sprites) return () => {};

  const { width: w, height: h, kind, reducedMotion, pointerRef } = opts;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  canvas.width = Math.floor(w * dpr);
  canvas.height = Math.floor(h * dpr);
  ctx.scale(dpr, dpr);

  const radius = kind === 'image' ? 14 : 18;
  const feather = kind === 'image' ? 16 : 12;
  const count = kind === 'image' ? 640 : 320;

  const particles: FieldParticle[] = [];
  for (let i = 0; i < count; i++) {
    let x = 0;
    let y = 0;
    let mask = 0;
    for (let tries = 0; tries < 6; tries++) {
      x = Math.random() * w;
      y = Math.random() * h;
      mask = roundedRectMask(x, y, w, h, radius, feather);
      if (mask > Math.random() * 0.4) break;
    }
    const depth = Math.random();
    particles.push({
      x,
      y,
      ox: x,
      oy: y,
      depth,
      size: depth < 0.16 ? 5.0 + Math.random() * 4.0 : 1.7 + depth * 2.2,
      phase: Math.random() * Math.PI * 2,
      freq: 0.02 + Math.random() * 0.032,
      baseAlpha: depth < 0.16 ? 0.11 + Math.random() * 0.09 : 0.38 + depth * 0.54,
    });
  }

  const drawFrame = (t: number, animate: boolean) => {
    ctx.clearRect(0, 0, w, h);
    const pointer = pointerRef.current;

    for (const p of particles) {
      if (animate) {
        p.phase += p.freq;
        let tx = p.ox + Math.sin(t * 2.1 + p.phase) * 0.95;
        let ty = p.oy + Math.cos(t * 1.85 + p.phase * 1.3) * 0.95;

        if (pointer.active) {
          const dx = p.x - pointer.x;
          const dy = p.y - pointer.y;
          const d = Math.hypot(dx, dy);
          if (d < 34 && d > 0.1) {
            const push = (1 - d / 34) * 10.5;
            tx += (dx / d) * push;
            ty += (dy / d) * push;
          }
        }
        p.x += (tx - p.x) * 0.16;
        p.y += (ty - p.y) * 0.16;
      }

      const mask = roundedRectMask(p.x, p.y, w, h, radius, feather);
      if (mask <= 0.01) continue;

      const wave = 0.5 + 0.5 * Math.sin(p.phase);
      const alpha = p.baseAlpha * (animate ? 0.52 + 0.48 * wave : 0.85) * mask;
      if (alpha <= 0.01) continue;

      ctx.globalAlpha = alpha;
      const sprite = pickSprite(sprites, p.depth);
      const s = p.size;
      ctx.drawImage(sprite, p.x - s / 2, p.y - s / 2, s, s);
    }
    ctx.globalAlpha = 1;
  };

  if (reducedMotion) {
    drawFrame(0, false);
    return () => {};
  }

  let rafId = 0;
  let stopped = false;
  let t = Math.random() * 100;

  const render = () => {
    if (stopped) return;
    t += 0.015;
    drawFrame(t, true);
    rafId = window.requestAnimationFrame(render);
  };

  rafId = window.requestAnimationFrame(render);
  return () => {
    stopped = true;
    window.cancelAnimationFrame(rafId);
  };
}

/**
 * Plays a short (~260ms) outward radial particle scatter overlay above a freshly revealed bubble
 * so click-to-reveal dispersion stays visible even on 2-5ms localhost decryption.
 */
export function playInvisibleInkBurst(
  canvas: HTMLCanvasElement,
  opts: InkBurstOptions
): () => void {
  const ctx = canvas.getContext('2d');
  if (!ctx) {
    opts.onDone();
    return () => {};
  }
  const sprites = getInkSprites();
  if (!sprites) {
    opts.onDone();
    return () => {};
  }

  const pad = 18;
  const cw = opts.width + pad * 2;
  const ch = opts.height + pad * 2;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  canvas.width = Math.floor(cw * dpr);
  canvas.height = Math.floor(ch * dpr);
  ctx.scale(dpr, dpr);

  const ox = opts.origin.x + pad;
  const oy = opts.origin.y + pad;
  const count = opts.kind === 'image' ? 280 : 170;

  const particles: BurstParticle[] = Array.from({ length: count }, () => {
    const px = pad + Math.random() * opts.width;
    const py = pad + Math.random() * opts.height;
    const dx = px - ox;
    const dy = py - oy;
    const dist = Math.hypot(dx, dy) || 1;
    const speed = 1.6 + Math.random() * 3.1;
    const depth = 0.25 + Math.random() * 0.75;
    return {
      x: px,
      y: py,
      vx: (dx / dist) * speed + (Math.random() - 0.5) * 1.1,
      vy: (dy / dist) * speed + (Math.random() - 0.5) * 1.1,
      depth,
      size: 1.8 + depth * 2.1,
      alpha: 0.45 + depth * 0.48,
    };
  });

  let rafId = 0;
  let stopped = false;
  let step = 0;
  const maxSteps = 16;

  const tick = () => {
    if (stopped) return;
    ctx.clearRect(0, 0, cw, ch);
    let anyAlive = false;

    for (const p of particles) {
      p.x += p.vx;
      p.y += p.vy;
      p.vx *= 0.92;
      p.vy *= 0.92;
      p.alpha -= 0.058;
      if (p.alpha > 0.01) {
        ctx.globalAlpha = p.alpha;
        const sprite = pickSprite(sprites, p.depth);
        const s = p.size * (1 + step * 0.014);
        ctx.drawImage(sprite, p.x - s / 2, p.y - s / 2, s, s);
        anyAlive = true;
      }
    }
    ctx.globalAlpha = 1;

    step += 1;
    if (step >= maxSteps || !anyAlive) {
      stopped = true;
      opts.onDone();
      return;
    }
    rafId = window.requestAnimationFrame(tick);
  };

  rafId = window.requestAnimationFrame(tick);
  return () => {
    stopped = true;
    window.cancelAnimationFrame(rafId);
  };
}
