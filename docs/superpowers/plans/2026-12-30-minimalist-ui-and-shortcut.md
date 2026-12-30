# Minimalist Monochrome UI & Windows Desktop Shortcut Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Redesign Subrosa's web UI into a mature minimalist black-and-white WeChat-inspired interface with a borderless text-free iOS Invisible Ink deep-ink particle spoiler, and ship a zero-console Windows GUI desktop launcher with a monochrome icon and Desktop shortcut installer.

**Architecture:** The frontend (`web/`) keeps all cryptographic, protocol, and privacy-guard modules unchanged while replacing `global.css`, views, modals, and `StarlightCard` (backed by a dedicated `invisibleInk.ts` Canvas particle engine). The Windows desktop shortcut uses a pure-Go GUI-subsystem binary (`cmd/subrosa-desktop` + testable `internal/launcher` package) that silently starts/reuses `subrosa.exe` on `127.0.0.1:8080`, opens an isolated ephemeral Chromium `--app=` window, and reference-counts open windows to cleanly stop the managed server and wipe temp profiles on close.

**Tech Stack:** React 18, TypeScript 5.7, Vite 6, Vitest 3, HTML5 Canvas 2D, Go 1.25 (stdlib only for launcher), Windows PowerShell 5.1 (`WScript.Shell`).

**Spec:** `docs/superpowers/specs/2026-12-30-minimalist-ui-and-shortcut-design.md`

## Global Constraints

- Zero client-side persistent storage (`localStorage`, `sessionStorage`, `indexedDB`, `document.cookie`); `web/src/privacy/no-storage.test.ts` must pass.
- Strict CSP in `internal/server/server.go` (`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:;`); zero external fonts, CDN scripts, or remote assets.
- Zero changes to `web/src/crypto/*`, `internal/hub/*`, `internal/store/*`, or `internal/server/*` security/protocol boundaries.
- Pure neutral monochrome palette (`#F5F5F5` canvas, `#FFFFFF` surfaces, `#FAFAFA` composer, `#E5E5E5`/`#DCDCDC` hairlines, `#111111` ink, `#1C1C1C` self bubble), with muted crimson (`#B91C1C` / `#FEF2F2`) restricted exclusively to errors, final-5s burn urgency, and destructive room-destroy confirmation; zero neon, zero glow, zero emojis in UI copy (only KDF safety fingerprint geometric symbols remain inside the fingerprint modal).
- Target desktop platform is Windows 10/11 (mobile/HTTPS/PWA explicitly out of scope); Go >= 1.25, Node >= 20, zero new third-party Go or npm dependencies.
- High-cohesion atomic Conventional Commits; every task ends with passing verification checks (`npm run typecheck`, `npm run lint`, `npm test` for frontend; `gofmt -l ./cmd ./internal`, `go vet ./...`, `go test -race -count=1 ./...` for Go).

## Review Focus

- **Fast local unseal (~2–5 ms) + immediate burn/unmount mid-burst**: Clicking a sealed particle bubble reveals the white bubble immediately on decryption while playing a ~260 ms `pointer-events: none` scatter-burst overlay canvas on top; burning or unmounting mid-burst must cancel `requestAnimationFrame` cleanly without throwing or leaking timers. (Pinned in Task 4 `StarlightCard.test.tsx`)
- **Headless/jsdom & `prefers-reduced-motion` degradation**: When `canvas.getContext('2d') === null` or `matchMedia('(prefers-reduced-motion: reduce)').matches` is true, the borderless text-free sealed button must still render with `aria-label`, zero visible text, zero console/runtime errors, and trigger `onRequestUnseal` on click. (Pinned in Task 4 `StarlightCard.test.tsx`)
- **Multi-window launcher reference counting & stale PID lock recovery**: Closing Window 1 while Window 2 is alive must keep `subrosa.exe` running; closing the final live window must prune any dead crashed-PID locks and stop the launcher-managed `subrosa.exe`; if `subrosa.exe` was started manually outside the launcher (no `server.pid`), closing all launcher windows must never terminate it. (Pinned in Task 5 `internal/launcher/lifecycle_test.go`)
- **Arbitrary `SUBROSA_ADDR` formatting & loopback default**: Unset `SUBROSA_ADDR` defaults child server to `127.0.0.1:8080` (avoiding Windows Firewall UAC popup); explicit `:9090`, `0.0.0.0:9090`, `[::]:9090`, and `127.0.0.1:9090` all resolve to a valid loopback health/app URL while preserving the user's explicit `SUBROSA_ADDR` when spawning. (Pinned in Task 5 `internal/launcher/lifecycle_test.go`)
- **Room header `更多` popover dismissal vs. `Esc×2` panic wipe**: Pressing `Esc` once while the `更多` menu is open closes the menu without triggering panic wipe; pressing `Esc` a second time within the double-Esc window still executes panic wipe; clicking outside closes the menu cleanly. (Pinned in Task 3 `RoomView.test.tsx`)

---

## File Structure

- `docs/superpowers/specs/2026-12-30-minimalist-ui-and-shortcut-design.md` — Approved design spec (commit in Task 1).
- `web/public/favicon.svg` — Minimalist monochrome SVG favicon matching desktop icon (Task 2).
- `web/index.html` — Clean title (`Subrosa`) + `/favicon.svg` + light theme-color (Task 2).
- `web/src/styles/global.css` — Complete Scheme A monochrome WeChat × Google stylesheet (Task 2).
- `web/src/components/HomeView.tsx`, `JoinGate.tsx`, `RoomView.tsx`, `Composer.tsx`, `InviteQrModal.tsx`, `PrivacyShield.tsx` — Minimalist WeChat layout, single-row room header with `更多` popover, zero emojis (Task 3).
- `web/src/components/RoomView.test.tsx` — Tests for single-row header, `更多` popover, inline alias editing, `Esc` vs `Esc×2`, and zero-emoji hygiene (Task 3).
- `web/src/components/invisibleInk.ts` — Pure Canvas 2D iOS Invisible Ink deep-ink particle engine (SDF rounded-capsule feathering, pre-rendered soft radial sprites, idle micro-drift, hover repel with spring return, radial scatter-burst overlay) (Task 4).
- `web/src/components/StarlightCard.tsx` & `web/src/components/StarlightCard.test.tsx` — Borderless text-free sealed particle cloud, WeChat avatars/bubbles, immediate reveal with ~260 ms burst overlay, and updated TDD test suite (Task 4).
- `internal/launcher/config.go`, `lifecycle.go`, `lifecycle_test.go`, `process_windows.go`, `process_other.go` — Cross-platform testable launcher configuration, browser discovery, ephemeral profile & PID-lock lifecycle, and Windows native hidden-process / `MessageBoxW` helpers (Task 5).
- `cmd/subrosa-desktop/main.go` — Zero-console Windows GUI entrypoint wiring `internal/launcher` (Task 5).
- `.gitignore` — Ignore compiled `/subrosa-desktop` and `/subrosa-desktop.exe` binaries (Task 5).
- `assets/subrosa.ico` — Multi-resolution (16/32/48/256 px) monochrome `.ico` desktop icon (Task 6).
- `scripts/build.ps1` — Build frontend + `subrosa.exe` + Windows GUI `subrosa-desktop.exe` (Task 6).
- `scripts/install-shortcut.ps1` — Build if needed and create Windows Desktop `Subrosa.lnk` (plus optional `-StartMenu`) (Task 6).
- `README.md` & `README.en.md` — Document minimalist UI & Windows one-click desktop shortcut (Task 6).

---

### Task 1: Commit Approved Design Specification & Implementation Plan

**Files:**
- Commit: `docs/superpowers/specs/2026-12-30-minimalist-ui-and-shortcut-design.md`
- Commit: `docs/superpowers/plans/2026-12-30-minimalist-ui-and-shortcut.md`

**Interfaces:**
- Consumes: none.
- Produces: versioned design spec and implementation plan in git history before product commits begin.

- [ ] **Step 1: Verify clean git status for the docs files**

Run: `git status -sb`
Expected: `docs/superpowers/specs/2026-12-30-minimalist-ui-and-shortcut-design.md` and `docs/superpowers/plans/2026-12-30-minimalist-ui-and-shortcut.md` listed as untracked.

- [ ] **Step 2: Commit the design specification and plan**

```powershell
git add docs/superpowers/specs/2026-12-30-minimalist-ui-and-shortcut-design.md docs/superpowers/plans/2026-12-30-minimalist-ui-and-shortcut.md
git commit -m "docs(spec): add minimalist UI and Windows desktop shortcut design and plan"
```

---

### Task 2: Minimalist Monochrome WeChat Design System & Favicon

**Files:**
- Create: `web/public/favicon.svg`
- Modify: `web/index.html`
- Modify: `web/src/styles/global.css`

**Interfaces:**
- Consumes: `internal/server/static.go` (already serves `.svg` as `image/svg+xml`).
- Produces: CSS custom properties and layout classes consumed by Tasks 3 and 4:
  - Tokens: `--bg-canvas: #f5f5f5`, `--bg-surface: #ffffff`, `--bg-composer: #fafafa`, `--bg-subtle: #efefef`, `--border-hairline: #e5e5e5`, `--border-control: #dcdcdc`, `--ink-primary: #111111`, `--ink-secondary: #555555`, `--ink-muted: #8e8e8e`, `--bubble-self-bg: #1c1c1c`, `--bubble-self-fg: #f5f5f5`, `--danger: #b91c1c`, `--danger-soft: #fef2f2`.
  - Layout classes: `.page-shell`, `.card-panel`, `.seg-control`, `.seg-btn`, `.room-shell`, `.room-header`, `.room-header-left`, `.room-header-center`, `.room-header-right`, `.room-popover`, `.room-popover-item`, `.room-popover-divider`, `.timeline`, `.sys-notice`, `.msg-row` (`.self`/`.peer`), `.msg-avatar`, `.msg-col`, `.msg-sender`, `.self-bubble`, `.starlight-sealed` (`.kind-text`/`.kind-image`), `.starlight-canvas`, `.revealed-wrap`, `.revealed-card`, `.burst-overlay-canvas`, `.burn-bar-track`, `.burn-bar-fill`, `.revealed-footer`, `.burn-text-btn`, `.composer-wrap`, `.composer-status`, `.composer-box`, `.composer-textarea`, `.attachment-chip`, `.modal-backdrop`, `.modal-card`, `.privacy-shield`, `.toast-bar`.

- [ ] **Step 1: Create monochrome SVG favicon at `web/public/favicon.svg`**

Create a 64×64 crisp monochrome SVG (`#111111` rounded square `rx="14"` with minimal white `#FFFFFF` geometric `S` / seal mark centered cleanly so it stays sharp at 16×16 and 32×32).

- [ ] **Step 2: Update `web/index.html`**

Set `<title>Subrosa</title>`, add `<meta name="theme-color" content="#f5f5f5" />` and `<link rel="icon" type="image/svg+xml" href="/favicon.svg" />`; keep `referrer="no-referrer"` and `robots="noindex, nofollow"`.

- [ ] **Step 3: Rewrite `web/src/styles/global.css` with Scheme A monochrome WeChat × Google styling**

Implement the full monochrome token system and component styles per Spec §4.1:
- Remove all radial neon gradients, glassmorphism `backdrop-filter`, purple/rose/amber colors, and glowing box-shadows.
- Keep `@media print { body * { display: none !important; } }`.
- `.card-panel`: `max-width: 420px`, `#ffffff`, `1px solid #e5e5e5`, `border-radius: 10px`, `padding: 28px 26px 24px`.
- `.room-shell`: `max-width: 760px`, `height: 100%`, `#f5f5f5` body, side hairlines `1px solid #e5e5e5`.
- `.room-header`: single row `height: 48px`, `#ffffff`, 3-column grid (`88px 1fr 88px`), relative positioned for `.room-popover`.
- `.starlight-sealed`: `border: none; background: transparent; padding: 0; position: relative; overflow: visible;` with `.kind-text { width: 216px; height: 46px; }` and `.kind-image { width: 216px; height: 120px; }`.
- `.revealed-wrap`: `position: relative;` containing `.revealed-card` (`#ffffff`, borderless, `box-shadow: 0 1px 2px rgba(0,0,0,0.04)`, `border-radius: 6px`, `user-select: none`) and `.burst-overlay-canvas` (`position: absolute; inset: -18px; pointer-events: none; z-index: 3;`).
- `.burn-bar-track` (`height: 2px; background: #ececec;`) & `.burn-bar-fill` (`background: #111111;`, `.urgent { background: #b91c1c; }`).
- `.privacy-shield`: opaque `#f5f5f5` full-viewport shield with `#111111` title and `#666666` subtitle.
- `.modal-backdrop`: `rgba(0, 0, 0, 0.32)` (no blur), `.modal-card`: `#ffffff`, `1px solid #e5e5e5`, `border-radius: 10px`.

- [ ] **Step 4: Run frontend checks to verify build & existing tests remain green**

Run: `npm --prefix web run typecheck; npm --prefix web run lint; npm --prefix web test`
Expected: All checks and existing Vitest suites PASS.

- [ ] **Step 5: Commit design system & favicon**

```powershell
git add web/public/favicon.svg web/index.html web/src/styles/global.css
git commit -m "style(web): replace neon theme with minimalist monochrome WeChat design system"
```

---

### Task 3: Minimalist WeChat Layout & Zero-Emoji Copy for Views, Composer, Modals & PrivacyShield

**Files:**
- Create: `web/src/components/RoomView.test.tsx`
- Modify: `web/src/components/HomeView.tsx`
- Modify: `web/src/components/JoinGate.tsx`
- Modify: `web/src/components/RoomView.tsx`
- Modify: `web/src/components/Composer.tsx`
- Modify: `web/src/components/InviteQrModal.tsx`
- Modify: `web/src/components/PrivacyShield.tsx`

**Interfaces:**
- Consumes: CSS classes from Task 2; existing `StarlightCard` props (`item`, `onRequestUnseal`, `onBurnRevealed`, `onCopyBlocked`).
- Produces: clean minimalist components preserving existing component prop interfaces (`HomeViewProps`, `JoinGateProps`, `RoomViewProps`, `ComposerProps`, `InviteQrModalProps`, `PrivacyShieldProps`) and test contracts (`Composer.test.tsx`, `InviteQrModal.test.tsx`, `PrivacyShield` test in `StarlightCard.test.tsx`).

- [ ] **Step 1: Write failing tests in `web/src/components/RoomView.test.tsx`**

Create unit tests mocking `../protocol/client` (`RoomSocket`, `destroyRoom`) and verifying:
1. `renders single-row WeChat header with exit, online count, and collapsed 更多 menu without emojis`:
   - `container.querySelector('.room-header')` contains `退出`, `Subrosa`, `更多`.
   - `.room-popover` is initially absent (`null`).
   - Entire rendered text contains none of `[✦⚡🌌🔑📱🔗🧹💣🎲🖼️🔥🛡️]`.
2. `opens 更多 menu, supports inline alias editing, closes on outside click, and single Esc closes menu without triggering panic wipe while quick Esc×2 still triggers panic wipe`:
   - Clicking `更多` renders `.room-popover` with `复制邀请链接`, `面对面二维码`, `安全指纹`, `匿名代号`, `清屏退出`, and (when `isOwner: true`) `销毁房间`.
   - Clicking `匿名代号` reveals `.alias-input`, updates alias on save.
   - Clicking outside closes `.room-popover`.
   - Re-opening `.room-popover` and dispatching one `Escape` keydown closes `.room-popover` and does NOT call `onPanicExit`; dispatching a second `Escape` within 400 ms calls `onPanicExit`.

- [ ] **Step 2: Run new test to verify it fails against current neon `RoomView.tsx`**

Run: `npm --prefix web test -- src/components/RoomView.test.tsx`
Expected: FAIL (no `.room-popover`, emojis present in header).

- [ ] **Step 3: Redesign `web/src/components/HomeView.tsx` and `web/src/components/JoinGate.tsx`**

- `HomeView.tsx`:
  - Plain heading `Subrosa` (remove `.brand-orb`), concise subtitle `端到端加密，阅后即焚，关闭页面即清除。`.
  - Two-segment `.seg-control` for `仅在线瞬发` / `离线盲信箱`; compact 3-segment TTL control (`1 小时` / `6 小时` / `24 小时`) only in `offline_mailbox` mode.
  - Keep range slider (`2–20`), password input row with `显示`/`隐藏` + `随机`, solid black submit button `创建加密房间`.
  - Divider `或粘贴邀请链接` + paste input + `进入` button.
  - Replace `.privacy-pills` with single muted `.home-footnote` (`零账号 · 零本地存储 · 双击 Esc 清屏`).
- `JoinGate.tsx`:
  - Plain heading `进入加密房间` (remove `.brand-orb`), concise subtitle, clean status/error/cooldown banners, password input, submit button `进入房间`, `刷新状态` / `返回首页` text actions; zero emojis.

- [ ] **Step 4: Redesign `web/src/components/RoomView.tsx`**

- Single-row `.room-header` (`48px`):
  - Left: `<button type="button" className="header-action-btn">` `< 退出` (triggers `executePanicWipe`).
  - Center: status dot (`.conn-dot` / `.conn-dot.offline`), `Subrosa`, muted count `${onlineCount}/${maxMembers}`, concise mode label (`仅在线` or `离线 ${Math.round(session.offlineTtlSec / 3600)}h`).
  - Right: `<button type="button" className="header-action-btn">` `更多` toggling `showMoreMenu`.
- `.room-popover` dropdown (anchored to header right; outside `mousedown` closes it; single `Esc` closes `showMoreMenu` along with modals):
  - `复制邀请链接`
  - `面对面二维码`
  - `安全指纹` (shows `session.secrets.safetyCode.slice(0, 4)` preview)
  - `匿名代号` (shows current `alias`; clicking toggles inline `.alias-editor` with `.alias-input`, `保存`, and `随机` button—preserving IME composition check)
  - Divider `.room-popover-divider`
  - `清屏退出` (`Esc×2` subtle hint)
  - `销毁房间` (owner only, `.danger` class, opens `confirmDestroy` modal)
- Timeline empty state: concise muted system text + two white outline buttons `复制邀请链接` and `面对面二维码` (zero emojis).
- Destroyed room state: clean centered notice + `返回首页` button (zero fire emoji).
- Fingerprint modal & Destroy confirmation modal: plain Chinese headings (remove `🔑`, `💣`), keep KDF `safetySymbols` in `#111111` + `safetyCode`.

- [ ] **Step 5: Redesign `web/src/components/Composer.tsx`, `InviteQrModal.tsx`, and `PrivacyShield.tsx`**

- `Composer.tsx`:
  - Show `.composer-status` only when `blockedAlone`, `(onlineCount === 1 && mode === 'offline_mailbox')`, or `(!pendingImg && charCount >= 220)` so the idle WeChat input bar stays clean and single-row.
  - Plain text `图片` button (`处理中…` while preparing), `.composer-textarea` (`输入消息…` / `等待对方加入…` / `已选好图片，点击发送`), solid `#111111` submit button `发送` (`发送中…`).
  - Monochrome `.attachment-chip` (`已压缩并去 EXIF · N KB · W×H` + `取消`), zero emojis.
  - Keep IME guard, error text preservation, and unmount `zeroize` untouched.
- `InviteQrModal.tsx`:
  - Remove `📱` and `🔗` emojis; set QR `<path>` fill to `#111111`; preserve exact text `'不包含进房密码'`, `'复制邀请链接'`, `'关闭'`, `'无法生成邀请二维码'`, `.modal-backdrop`, `.modal-card`.
- `PrivacyShield.tsx`:
  - Remove `🛡️` icon; keep `className="privacy-shield"`, `role="alert"`, `aria-live="assertive"`, heading `隐私防窥已启动`, subtitle `检测到窗口失焦或切换标签页，回到本窗口恢复查看（20 秒倒计时持续进行中）。`.

- [ ] **Step 6: Run all frontend verification checks**

Run: `npm --prefix web run typecheck; npm --prefix web run lint; npm --prefix web test`
Expected: PASS across `RoomView.test.tsx`, `Composer.test.tsx`, `InviteQrModal.test.tsx`, `StarlightCard.test.tsx`, `no-storage.test.ts`, and all crypto/privacy tests.

- [ ] **Step 7: Commit minimalist views & modals**

```powershell
git add web/src/components/HomeView.tsx web/src/components/JoinGate.tsx web/src/components/RoomView.tsx web/src/components/RoomView.test.tsx web/src/components/Composer.tsx web/src/components/InviteQrModal.tsx web/src/components/PrivacyShield.tsx
git commit -m "feat(web): redesign HomeView, JoinGate, RoomView, Composer, and modals in minimalist WeChat layout"
```

---

### Task 4: Borderless Text-Free iOS Invisible Ink Deep-Ink Particle Spoiler

**Files:**
- Create: `web/src/components/invisibleInk.ts`
- Modify: `web/src/components/StarlightCard.tsx`
- Modify: `web/src/components/StarlightCard.test.tsx`

**Interfaces:**
- Consumes: CSS classes `.starlight-sealed`, `.kind-text`, `.kind-image`, `.starlight-canvas`, `.revealed-wrap`, `.revealed-card`, `.burst-overlay-canvas`, `.msg-row`, `.msg-avatar`, `.msg-col`, `.msg-sender`, `.self-bubble`, `.sys-notice`, `.burn-text-btn`.
- Produces:
  - `web/src/components/invisibleInk.ts`:
    - `export interface Point { x: number; y: number; }`
    - `export function roundedRectMask(x: number, y: number, w: number, h: number, radius: number, feather: number): number`
    - `export function mountInvisibleInkField(canvas: HTMLCanvasElement, opts: { width: number; height: number; kind: 'text' | 'image'; reducedMotion: boolean; pointerRef: { current: { x: number; y: number; active: boolean } } }): () => void`
    - `export function playInvisibleInkBurst(canvas: HTMLCanvasElement, opts: { width: number; height: number; origin: Point; kind: 'text' | 'image'; onDone: () => void }): () => void`
  - `web/src/components/StarlightCard.tsx`: preserves exported `MessageItemStatus`, `TimelineMessage`, and `StarlightCard` component signature.

- [ ] **Step 1: Update `web/src/components/StarlightCard.test.tsx` with failing TDD tests for borderless text-free spoiler & burst lifecycle**

Write/update tests in `StarlightCard.test.tsx`:
1. `renders borderless text-free sealed particle canvas with accessible label and triggers onRequestUnseal on click`:
   - `btn = container.querySelector('button.starlight-sealed')` exists, has class `kind-text` (or `kind-image` for image kind).
   - `btn.textContent?.trim()` equals `''` (strictly zero visible text on the sealed card!).
   - `btn.getAttribute('aria-label')` contains `加密文字`, `btn.querySelector('canvas.starlight-canvas')` exists.
   - Clicking `btn` calls `onRequestUnseal('msg-1234567890abcdef')`.
2. `renders revealed WeChat bubble immediately with burst overlay and cancels animation cleanly if unmounted or burned mid-burst`:
   - Start item as `sealed`, click `button.starlight-sealed`, re-render item as `revealed` (simulating 2–5 ms localhost decryption): `.revealed-card` and plaintext render immediately; verify early burn (`button.burn-text-btn`) and unmount mid-burst do not throw and cancel `requestAnimationFrame` cleanly.
   - Also test `prefers-reduced-motion: reduce` (mock `window.matchMedia`) renders cleanly without starting an animation loop.
3. `renders self sent bubble when unburned and calm centered notice when burned`:
   - `isSelf: true, status: 'sealed', remainingReads: 1` renders `.self-bubble` with `待拆封` and zero emojis.
   - `isSelf: true, status: 'burned', remainingReads: 0` renders `.sys-notice` with `已阅并焚毁` and zero emojis.
4. Keep & adapt existing tests for anti-copy/contextmenu blocking, 20s wall-clock auto-burn, early burn button (`button.burn-text-btn`), and `PrivacyShield`.

- [ ] **Step 2: Run `StarlightCard.test.tsx` to verify new assertions fail before implementation**

Run: `npm --prefix web test -- src/components/StarlightCard.test.tsx`
Expected: FAIL (`btn.textContent` currently contains `'加密文字 · 仅 1 次阅读'`, no `.burn-text-btn`).

- [ ] **Step 3: Implement `web/src/components/invisibleInk.ts`**

Implement the refined deep-ink iOS Invisible Ink Canvas engine per Spec §4.1:
- `roundedRectMask(x, y, w, h, radius, feather)`: smooth SDF feathering inside rounded capsule (returns `0` outside, ramps smoothly `0..1` over `feather` px inward).
- Lazy cached offscreen soft radial sprites (`makeSoftDotSprite`) using the user-requested **deeper monochrome ink palette**:
  - Foreground deep ink: `rgb(13, 13, 13)`
  - Mid ink: `rgb(38, 38, 38)`
  - Soft charcoal: `rgb(74, 74, 74)`
  - Atmospheric mist: `rgb(115, 115, 115)`
- `mountInvisibleInkField`:
  - Returns no-op cleanup if `canvas.getContext('2d')` is `null`.
  - Particle density: `320` (`kind === 'text'`, `216×46`, `radius=18, feather=12`) or `640` (`kind === 'image'`, `216×120`, `radius=14, feather=16`), rejection-sampled inside the rounded capsule, higher base alpha `0.38–0.92` for crisp ink presence on `#F5F5F5`.
  - When `reducedMotion` is `true`, draws one crisp static frame and does not schedule `requestAnimationFrame`.
  - Otherwise animates gentle in-place harmonic breathing micro-drift around anchor `(ox, oy)` + smooth pointer repel (`radius = 34px`, spring lerp `0.16` back to anchor on leave).
  - Returns cleanup canceling `requestAnimationFrame`.
- `playInvisibleInkBurst`:
  - Renders ~260 ms (`16` frames) outward radial scatter-and-fade from `origin` with air drag (`0.93`) on the overlay canvas (`width + 36` × `height + 36` to allow particles to scatter slightly past bubble edges), calls `onDone()` on completion, and returns cleanup canceling `requestAnimationFrame`.

- [ ] **Step 4: Update `web/src/components/StarlightCard.tsx`**

- Self sent messages: when unburned (`remainingReads > 0 && status !== 'burned'`), render right-aligned WeChat row (`.msg-row.self` + `.msg-avatar` `我` + `.self-bubble` `已发送${item.kind === 'image' ? '图片' : '文字'} · 待拆封 ${item.remainingReads}/${item.totalReads}`); once burned, render calm centered `.sys-notice` (`对方已阅并焚毁`).
- Peer burned messages: render calm centered `.sys-notice` (`消息已焚毁`).
- Peer sealed/unsealing messages: render left-aligned WeChat row (`.msg-row.peer` + `.msg-avatar` `·` + borderless text-free `<button type="button" className="starlight-sealed kind-...">` containing ONLY `<InvisibleInkCanvas />`, recording click relative `{x, y}` in a ref before invoking `onRequestUnseal(item.msgId)`).
- Peer revealed messages:
  - Render left-aligned WeChat row with `.msg-avatar` (`Array.from(item.revealedAlias || '匿')[0]`), `.msg-sender` (`item.revealedAlias`), and `.revealed-wrap` containing `.revealed-card` (plaintext or image + `2px` `.burn-bar-track`/`.burn-bar-fill` + compact footer `${secondsText}s 后清除` + `<button type="button" className="burn-text-btn">立即焚毁</button>`).
  - When transitioning from sealed/unsealing into `revealed` (and not `reducedMotion`), mount `<BurstOverlayCanvas origin={lastClickOriginRef.current} kind={item.kind} onDone={...} />` above `.revealed-card` for ~260 ms, cleaning up immediately on burn or unmount.
  - Preserve every anti-copy, anti-contextmenu, anti-drag, wall-clock 20s burn, and zero-flash hidden-expiry guard.

- [ ] **Step 5: Run full frontend checks & zero-storage audit**

Run: `npm --prefix web run typecheck; npm --prefix web run lint; npm --prefix web test`
Expected: ALL tests PASS (including `StarlightCard.test.tsx`, `RoomView.test.tsx`, `Composer.test.tsx`, `InviteQrModal.test.tsx`, `no-storage.test.ts`).

- [ ] **Step 6: Commit Invisible Ink spoiler card**

```powershell
git add web/src/components/invisibleInk.ts web/src/components/StarlightCard.tsx web/src/components/StarlightCard.test.tsx
git commit -m "feat(web): implement borderless text-free invisible-ink particle spoiler card"
```

---

### Task 5: Silent Windows GUI Launcher & Reference-Counted Lifecycle

**Files:**
- Create: `internal/launcher/config.go`
- Create: `internal/launcher/lifecycle.go`
- Create: `internal/launcher/lifecycle_test.go`
- Create: `internal/launcher/process_windows.go`
- Create: `internal/launcher/process_other.go`
- Create: `cmd/subrosa-desktop/main.go`
- Modify: `.gitignore`

**Interfaces:**
- Consumes: existing `GET /api/health` endpoint from `internal/server/handlers.go` (returns `200 OK`) and `SUBROSA_ADDR` env var from `internal/config/config.go`.
- Produces:
  - `internal/launcher`:
    - `type Endpoint struct { ChildEnvAddr string; HealthURL string; AppURL string }`
    - `func ResolveEndpoint(envAddr string) (Endpoint, error)`
    - `func DefaultBrowserCandidates() []string`
    - `func FindChromiumBrowser(candidates []string, statFn func(string) (os.FileInfo, error)) (string, bool)`
    - `type SessionManager struct { ... }`
    - `func NewSessionManager(baseDir string, isAlive func(int) bool) *SessionManager`
    - `func (m *SessionManager) AcquireWindowLock(pid int) (string, error)`
    - `func (m *SessionManager) ReleaseWindowLock(lockPath string) error`
    - `func (m *SessionManager) RecordManagedServer(pid int) error`
    - `func (m *SessionManager) ClaimManagedServerShutdown() (int, bool, error)`
    - `func (m *SessionManager) CreateTempProfile() (string, error)`
    - `func CheckHealth(ctx context.Context, client *http.Client, healthURL string) bool`
    - `func WaitForHealth(ctx context.Context, client *http.Client, healthURL string, interval time.Duration) error`
    - Platform helpers: `StartHiddenServer(exePath string, extraEnv []string) (int, error)`, `IsPIDAlive(pid int) bool`, `TerminatePID(pid int) error`, `ShowErrorDialog(title, message string)`.
  - `cmd/subrosa-desktop/main.go`: builds as `subrosa-desktop.exe` (`-ldflags="-H=windowsgui -s -w"`).

- [ ] **Step 1: Write failing unit tests in `internal/launcher/lifecycle_test.go`**

Test all critical lifecycle invariants and Review Focus cases:
1. `TestResolveEndpoint`:
   - `""` -> `ChildEnvAddr: "127.0.0.1:8080"`, `HealthURL: "http://127.0.0.1:8080/api/health"`, `AppURL: "http://127.0.0.1:8080"`.
   - `":9090"` -> `ChildEnvAddr: ":9090"`, `HealthURL: "http://127.0.0.1:9090/api/health"`, `AppURL: "http://127.0.0.1:9090"`.
   - `"0.0.0.0:9091"` -> `HealthURL: "http://127.0.0.1:9091/api/health"`.
   - `"[::]:9092"` -> `HealthURL: "http://127.0.0.1:9092/api/health"`.
   - `"127.0.0.1:8181"` -> `HealthURL: "http://127.0.0.1:8181/api/health"`.
   - Invalid address (`"badaddr"`) -> returns error.
2. `TestFindChromiumBrowserPriority`:
   - Picks Edge before Chrome before Brave; returns `("", false)` when none exist.
3. `TestSessionManagerMultiWindowAndStaleLockRecovery`:
   - Window 1 (pid 101) acquires lock & records managed server (pid 900); Window 2 (pid 102) acquires lock.
   - Window 1 releases lock while 102 is alive -> `ClaimManagedServerShutdown()` returns `(0, false, nil)` (server kept alive!).
   - A crashed Window 3 (pid 103, `isAlive(103) == false`) lock file also exists.
   - Window 2 releases lock -> `ClaimManagedServerShutdown()` prunes stale lock 103, removes `server.pid`, and returns `(900, true, nil)`.
   - Calling `ClaimManagedServerShutdown()` again returns `(0, false, nil)`.
4. `TestSessionManagerDoesNotKillExternalServer`:
   - Window 1 acquires & releases lock without calling `RecordManagedServer` -> `ClaimManagedServerShutdown()` returns `(0, false, nil)`.
5. `TestWaitForHealthRetriesUntilReady`:
   - `httptest.NewServer` returns `503` twice then `200` -> `WaitForHealth` succeeds; always-503 hits context deadline and returns error.

- [ ] **Step 2: Run Go tests to verify failure before implementation**

Run: `go test -v ./internal/launcher`
Expected: FAIL (package does not exist / symbols undefined).

- [ ] **Step 3: Implement `internal/launcher/config.go` and `internal/launcher/lifecycle.go`**

- `ResolveEndpoint`: uses `net.SplitHostPort`, normalizes empty / `0.0.0.0` / `::` host to `127.0.0.1`, sets `ChildEnvAddr = "127.0.0.1:8080"` when `envAddr == ""` else preserves trimmed `envAddr`.
- `DefaultBrowserCandidates`: checks `ProgramFiles(x86)`, `ProgramFiles`, and `LOCALAPPDATA` paths for `msedge.exe`, then `chrome.exe`, then `brave.exe`.
- `SessionManager`: stores locks under `<baseDir>/locks/win-<pid>.lock`, managed server PID at `<baseDir>/server.pid`, ephemeral profiles via `os.MkdirTemp(baseDir, "profile-")`. `ClaimManagedServerShutdown` scans `<baseDir>/locks`, deletes stale locks where `!isAlive(pid)`, and ONLY when 0 live locks remain reads & removes `server.pid` (returning `(pid, true, nil)` if `isAlive(pid)`).
- `CheckHealth` & `WaitForHealth`: short-timeout HTTP GET against `/api/health` checking `resp.StatusCode == http.StatusOK`.

- [ ] **Step 4: Implement `internal/launcher/process_windows.go` and `internal/launcher/process_other.go`**

- `process_windows.go` (`//go:build windows`):
  - `StartHiddenServer`: `exec.Command(exePath)` with `SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}` (`CREATE_NO_WINDOW`), `Dir = filepath.Dir(exePath)`, `Env = append(os.Environ(), extraEnv...)`, `cmd.Start()`, returns `cmd.Process.Pid`.
  - `IsPIDAlive`: Win32 `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, ...)` + `GetExitCodeProcess` checking `exitCode == 259` (`STILL_ACTIVE`).
  - `TerminatePID`: `os.FindProcess(pid)` -> `p.Kill()` (clean immediate stop for hidden memory-only `subrosa.exe`).
  - `ShowErrorDialog`: `user32.dll` `MessageBoxW` with UTF-16 strings and `MB_OK | MB_ICONERROR`.
- `process_other.go` (`//go:build !windows`): clean stub implementations so `go test ./...` and `go vet ./...` remain cross-platform valid.

- [ ] **Step 5: Implement `cmd/subrosa-desktop/main.go` and update `.gitignore`**

- `cmd/subrosa-desktop/main.go`:
  1. Resolve endpoint via `launcher.ResolveEndpoint(os.Getenv("SUBROSA_ADDR"))`.
  2. Locate Chromium browser via `launcher.FindChromiumBrowser(launcher.DefaultBrowserCandidates(), os.Stat)`; if not found, call `launcher.ShowErrorDialog("Subrosa", "未检测到 Microsoft Edge、Google Chrome 或 Brave，无法启动隔离纯净窗口。你仍可直接运行 subrosa.exe 并在浏览器访问。")` and exit `1` **without starting `subrosa.exe`**.
  3. Initialize `SessionManager` under `filepath.Join(os.TempDir(), "subrosa-desktop")` and acquire window lock for `os.Getpid()` (defer release + conditional managed server shutdown).
  4. Probe `launcher.CheckHealth`; if not healthy, locate sibling `subrosa.exe` next to `os.Executable()`, call `launcher.StartHiddenServer(serverExe, []string{"SUBROSA_ADDR=" + ep.ChildEnvAddr})`, record managed PID, and call `launcher.WaitForHealth` (5 s timeout; on failure terminate spawned PID, show error dialog, exit `1`).
  5. Create ephemeral temp profile dir (`defer os.RemoveAll(profileDir)`).
  6. Run Chromium browser with args: `--app=<AppURL>`, `--user-data-dir=<profileDir>`, `--window-size=860,720`, `--no-first-run`, `--no-default-browser-check`, `--disable-features=msEdgeSidebarV2`; wait until exit (`cmd.Run()`).
  7. Cleanup: remove `profileDir`, release window lock, call `ClaimManagedServerShutdown()` -> if `stop`, `TerminatePID(serverPID)`.
- Add `/subrosa-desktop` and `/subrosa-desktop.exe` to `.gitignore`.

- [ ] **Step 6: Verify Go formatting, vet, tests, and Windows GUI build**

Run:
```powershell
gofmt -l ./cmd ./internal
go vet ./...
go test -race -count=1 -v ./internal/launcher ./...
go build -trimpath -ldflags="-H=windowsgui -s -w" -o subrosa-desktop.exe ./cmd/subrosa-desktop
```
Expected: `gofmt` prints nothing, `go vet` exits 0, all Go tests PASS with `-race`, and `subrosa-desktop.exe` builds cleanly.

- [ ] **Step 7: Commit Windows desktop launcher**

```powershell
git add .gitignore internal/launcher cmd/subrosa-desktop
git commit -m "feat(desktop): add silent Windows GUI launcher with ephemeral window lifecycle"
```

---

### Task 6: Monochrome `.ico` Icon, Build Script, Desktop Shortcut Installer & README

**Files:**
- Create: `assets/subrosa.ico`
- Modify: `scripts/build.ps1`
- Create: `scripts/install-shortcut.ps1`
- Modify: `README.md`
- Modify: `README.en.md`

**Interfaces:**
- Consumes: `subrosa.exe`, `subrosa-desktop.exe` (Task 5), `web/public/favicon.svg` (Task 2).
- Produces: reproducible single-command build (`scripts/build.ps1`) and Windows Desktop shortcut installer (`scripts/install-shortcut.ps1` creating `%USERPROFILE%\Desktop\Subrosa.lnk`).

- [ ] **Step 1: Generate crisp multi-resolution monochrome `assets/subrosa.ico`**

Generate a valid Windows ICO file containing crisp PNG frames at `16×16`, `32×32`, `48×48`, and `256×256` matching `web/public/favicon.svg` (solid `#111111` rounded square with pure `#FFFFFF` minimalist geometric `S` / seal mark, anti-aliased cleanly, zero gradients or colors), and verify its ICO header bytes (`00 00 01 00 04 00`) and embedded PNG signatures.

- [ ] **Step 2: Update `scripts/build.ps1` to also build `subrosa-desktop.exe` on Windows**

After building `subrosa.exe`, when running on Windows (`$IsWindows -or $env:OS -eq 'Windows_NT'`), compile `./cmd/subrosa-desktop` with `-trimpath -ldflags="-H=windowsgui -s -w" -o subrosa-desktop.exe` and print both output binary paths.

- [ ] **Step 3: Create `scripts/install-shortcut.ps1`**

Parameters: `[switch]$Rebuild`, `[switch]$StartMenu`.
- Checks for `subrosa.exe` and `subrosa-desktop.exe` in repo root; calls `.\scripts\build.ps1` automatically if either is missing or `-Rebuild` is specified.
- Validates `assets\subrosa.ico` exists.
- Creates `[Environment]::GetFolderPath('Desktop')\Subrosa.lnk` using `New-Object -ComObject WScript.Shell`:
  - `TargetPath = <repo>\subrosa-desktop.exe`
  - `WorkingDirectory = <repo>`
  - `IconLocation = <repo>\assets\subrosa.ico,0`
  - `Description = "Subrosa — 端到端加密 · 阅后即焚"`
- If `-StartMenu` is passed, also installs `Subrosa.lnk` in `%APPDATA%\Microsoft\Windows\Start Menu\Programs\`.
- Prints created shortcut path clearly.

- [ ] **Step 4: Update `README.md` and `README.en.md`**

- Update UI description from neon starlight wording to minimalist monochrome WeChat-style UI with borderless invisible-ink particle veil.
- Add concise "Windows 桌面一键快捷方式" / "Windows Desktop Shortcut" section documenting `.\scripts\install-shortcut.ps1` and its zero-console isolated window & auto-cleanup behavior.

- [ ] **Step 5: Run full build, install Desktop shortcut, and verify end-to-end**

Run:
```powershell
.\scripts\build.ps1
.\scripts\install-shortcut.ps1
```
Verify:
- `subrosa.exe` and `subrosa-desktop.exe` exist in repo root.
- `Subrosa.lnk` exists on the user's Windows Desktop and points to `subrosa-desktop.exe` with `assets\subrosa.ico`.
- Re-run full verification suites:
  - `gofmt -l ./cmd ./internal`
  - `go vet ./...`
  - `go test -race -count=1 ./...`
  - `npm --prefix web run typecheck; npm --prefix web run lint; npm --prefix web test`

- [ ] **Step 6: Commit icon, scripts, and docs**

```powershell
git add assets/subrosa.ico scripts/build.ps1 scripts/install-shortcut.ps1 README.md README.en.md
git commit -m "build(scripts): add monochrome app icon and desktop shortcut installer"
```
