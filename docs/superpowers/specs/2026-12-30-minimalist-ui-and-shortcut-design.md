# Subrosa 极简黑白微信风界面改版与 Windows 桌面快捷方式设计

日期：2026-12-30  
状态：待审阅确认

---

## 1. 背景与目标（Intent & Why）

Subrosa 是一个零账号、零本地存储、端到端加密且阅后即焚的盲中继临时聊天工具。当前版本存在两处明显影响日常使用的痛点：

1. **视觉风格过重、带有明显“AI 生成味”**：深空黑底配紫红霓虹渐变、发光阴影、Emoji 按钮与底部特性标签墙，视觉喧宾夺主，缺少成熟日常沟通工具的克制与沉静感。
2. **本机启动流程繁琐**：每次使用都需要打开终端启动 `subrosa.exe`，再手动切到浏览器输入地址，用完还要切回终端关闭进程。

本次改版希望让 Subrosa 呈现 **Google 成熟工具的克制感 + 微信白天版的熟悉布局 + Threads / iOS 隐形墨水式的无文字粒子封存体验**，并配齐 Windows 一键桌面快捷方式，让打开与关闭像原生桌面小软件一样顺手且无痕。

---

## 2. 目标、非目标与反目标

### Goals（必达目标）
- 将前端全部页面（首页、进房门禁页、聊天室、弹窗、防窥遮蔽层）重做为**方案 A：素白微信风极简黑白文字界面**。
- 将未读消息封存卡改造成**样式 1 + 形态 3**：完全无边框、无底色、零文字覆盖的 **iOS 隐形墨水深墨微砂粒子云**，支持鼠标划过轻排开与点击散开拆封动画。
- 提供 Windows **无黑框一键启动器与桌面快捷方式**：双击桌面 `Subrosa` 图标静默拉起本地服务并打开无地址栏的纯净隔离窗口；支持多开窗口复用同一服务；全部窗口关闭后自动停掉由启动器拉起的后台服务并清空临时窗口缓存。
- 提供一键安装脚本，生成极简黑白图标并在当前用户的 Windows 桌面创建 `Subrosa.lnk` 快捷方式。
- 全程保持**高内聚、原子化 Commit**（遵循仓库现有 Conventional Commits 风格）。

### Non-Goals（明确不做）
- **不做手机端适配、HTTPS 内网穿透或 PWA**（用户已明确延后）。
- **不改加密协议与服务端安全边界**：不修改 `web/src/crypto/*`、`internal/hub`、`internal/store`、`internal/server` 的核心协议与盲中继逻辑，不放宽 CSP 或零本地存储约束。
- **不做深浅色主题切换开关**：固定采用用户确认的方案 A 素白黑白风格。

### Anti-Goals（绝不能出现的情况）
- 页面上残留任何霓虹色、渐变发光、毛玻璃炫光、Emoji 图标或营销式标签墙。
- 封存粒子气泡上出现任何可见文字、角标、阅读次数浮标或生硬的外边框线。
- 双击桌面快捷方式时闪出黑框终端、污染用户日常浏览器的历史/缓存、或关窗后残留后台 `subrosa.exe` 进程。
- 破坏任何既有隐私与安全机制：零 `localStorage`/`sessionStorage`/`indexedDB`/`document.cookie`、失焦防窥遮蔽、双击 `Esc` 紧急清屏、阅读期禁复制右键、卸载时内存图片零化、离线二维码不泄露明文 `#secret`。

---

## 3. 工程约束

- 现有单二进制内嵌架构保持不变：`scripts/build.ps1` 构建 `web/` 并同步至 `internal/webembed/dist`，再编译单文件 Go 可执行程序。
- 后端 `internal/server/server.go` 强制 CSP（`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:;`），因此前端必须使用系统字体栈、纯本地 JS Canvas 粒子绘制，零外部字体或 CDN 请求。
- 零本地存储静态审计测试（`web/src/privacy/no-storage.test.ts`）必须持续通过。
- 目标桌面环境为 Windows 10/11（本机已安装 Microsoft Edge 与 Google Chrome，Go >= 1.25，Node >= 20）。
- 所有既有及更新后的后端与前端测试、类型检查与 Lint 必须通过（`go vet ./...`、`go test -race ./...`、`npm run typecheck`、`npm run lint`、`npm test`）。

---

## 4. 设计方案详情

### 4.1 界面视觉体系（方案 A：素白微信风 × Google 克制感）

#### 色彩与排版（中性黑白灰体系）
- **画布背景**：`#F5F5F5`（微信经典浅灰聊天底与页面底）。
- **主表面（顶栏、卡片、对方气泡、弹窗、输入框）**：`#FFFFFF`。
- **底栏输入区表面**：`#FAFAFA`，顶部 `1px solid #E5E5E5` 细分割线。
- **细线边框**：`#E5E5E5`（默认分割） / `#DCDCDC`（输入控件边框） / `#111111`（聚焦态）。
- **文字层级**：主墨色 `#111111`、次级文字 `#555555`、弱提示/系统通知 `#8E8E8E`。
- **自己发出气泡**：`#1C1C1C` 炭黑底配 `#F5F5F5` 白字（微信右侧气泡的黑白对应）。
- **对方拆封气泡**：`#FFFFFF` 无硬边框，仅极轻微阴影 `0 1px 2px rgba(0, 0, 0, 0.04)`，`6px` 利落圆角。
- **警示与不可逆销毁态** *(我的设计决定)*：错误提示与“销毁房间”确认按钮使用低饱和暗红 `#B91C1C`（配极淡底 `#FEF2F2`），倒计时最后 5 秒进度条与秒数同步转暗红；绝不使用亮霓虹粉/荧光色。
- **零 Emoji 规范**：全面移除所有界面文案、按钮、弹窗标题及 `web/index.html` 标题中的 Emoji 与星象装饰符号（`✦ ⚡ 🌌 🔑 📱 🔗 🧹 💣 🎲 🖼️ 🔥 🛡️`），改用简洁纯中文词（如 `< 退出`、`更多`、`图片`、`发送`、`立即焚毁`）。*(安全指纹弹窗中的 4 枚由 KDF 派生的几何指纹符号保留，作为协议级核验标识，并以纯黑 `#111111` 渲染。)*

#### 首页（`HomeView`）与进房门禁（`JoinGate`）
- 居中单列白色卡片（`max-width: 420px`，`border: 1px solid #E5E5E5`，`border-radius: 10px`），放置于 `#F5F5F5` 背景上。
- 顶部仅保留干净字标 `Subrosa` 与一句话副标题（`端到端加密，阅后即焚，关闭页面即清除。`），去掉渐变圆球。
- 房间模式改为微信/Google 风格两段式切换条（`仅在线瞬发` / `离线盲信箱`），仅在选择离线模式时展示 `1 小时 / 6 小时 / 24 小时` 三段留存时长选择。
- 保留人数上限滑块（`2–20` 人，单色黑 `accent-color: #111111`）与进房密码输入行（内联纯文字按钮 `显示`/`隐藏` 与 `随机`）。
- 主按钮为纯黑实心 `#111111`（`创建加密房间`）；下方以极细分割线 `或粘贴邀请链接` 承接粘贴进房输入框与 `进入` 按钮。
- 移除底部 6 枚营销标签胶囊，收拢为一行淡灰小字脚注：`零账号 · 零本地存储 · 双击 Esc 清屏`。
- `JoinGate` 复用同套素白卡片风格，清晰展示模式与当前人数、限流冷却倒计时、密码框与 `进入房间` 按钮。

#### 聊天室布局（`RoomView`：仿微信单栏桌面布局）
- 居中单栏容器（桌面最大宽度 `760px`，满高 `100%`，左右以 `1px solid #E5E5E5` 细线收边），内部纵向三段：固定单行顶栏 + 可滚动消息流 + 固定单行输入底栏。
- **单行顶栏（高度 `48px`，纯白底）**：
  - 左侧：`< 退出` 纯文字按钮（执行清屏断连并回到首页）。
  - 中间：极小单色连接状态点（已连 `#111111` 实心圆 / 断开 `#999999` 空心圆）+ `Subrosa` + 淡灰在线人数（如 `2/2`）与简短模式标（如 `仅在线` 或 `离线 24h`）。
  - 右侧：`更多` 按钮，点击展开素白悬浮菜单（点击外部或按 `Esc` 收起），集中收纳：
    1. `复制邀请链接`
    2. `面对面二维码`（打开 `InviteQrModal`）
    3. `安全指纹`（右侧附前 4 位简码预览，点击打开指纹核验弹窗）
    4. `匿名代号`（显示当前代号，点击在菜单内联切换编辑框 + `保存` + `随机`）
    5. 分割线
    6. `清屏退出`（附 `Esc×2` 提示）
    7. `销毁房间`（仅房主可见，暗红文字，点击打开二次确认弹窗）
- **消息时间线（`#F5F5F5` 画布）**：
  - 空状态、连接状态与已焚毁墓碑统一以居中淡灰系统提示呈现（`12px`, `#999999`），替代笨重虚线大卡片；空状态附两个克制的白底细线快捷按钮（`复制邀请链接`、`面对面二维码`）。
  - **自己发出的消息（靠右）**：右侧 `32×32` 圆角 `5px` 炭黑单字头像（`我`）+ `#1C1C1C` 紧凑气泡（`已发送文字 · 待拆封 1/1` 或 `已发送图片 · 待拆封 1/1`）；当 `remainingReads <= 0` 或已焚毁时，收拢为极简居中系统提示 `已发送的文字已被阅读并焚毁`（或精简为 `对方已阅并焚毁`）。
  - **对方消息（靠左）**：左侧 `32×32` 圆角 `5px` 浅灰单字头像（拆封后取 `Array.from(revealedAlias)[0]`；未拆封时因代号位于密文内，显示克制的居中圆点 `·`）。
- **底栏输入区（`Composer`）**：
  - 单行微信式输入栏：`图片` 白底细线按钮 + 自适应多行白色输入框（`composer-textarea`）+ 纯黑 `发送` 按钮。
  - 状态提示仅在需要告知用户时以极简一行淡字显示于输入条上方（如仅在线模式只有 1 人等待对方加入、离线信箱当前 1 人留言提示、字数接近 280 上限或已选待发图片芯片），避免平时占用多余垂直空间。
  - 保留中文 IME 组词回车防误发、发错保留输入文本、以及卸载时立即 `zeroize` 待发图片字节缓冲区等全部行为。

#### 无文字 Threads / iOS 隐形墨水粒子封存卡（`StarlightCard`）
- **零文字、零角标、零边框、零底色**：封存按钮 `border: none; background: transparent; padding: 0;`，视觉上仅为一片悬浮在 `#F5F5F5` 画布上的深墨灰微砂粒子云；保留 `aria-label` 与 `title` 提示以保证可访问性与悬停可发现性。
- **两种规格**：文本消息 `216px × 46px`（紧凑气泡比例）；图片消息 `216px × 120px`（接近图片画幅比例）。
- **粒子视觉与物理参数（形态 3 + 更深墨色）**：
  - 预渲染离屏柔边径向粒子贴图（消除硬边像素噪点），**色阶比初版原型加深一档**：前景主颗粒 `rgb(13, 13, 13)`、中景颗粒 `rgb(38, 38, 38)`、柔雾颗粒 `rgb(74, 74, 74)`，单粒子基础透明度提升至 `0.38–0.92`，确保在 `#F5F5F5` 浅灰底上有清晰沉稳的墨砂质感。
  - 密度：文本约 `320` 粒、图片约 `640` 粒，经圆角胶囊有向距离场（SDF）拒绝采样与边缘羽化衰减，呈现自然柔和的圆角云团轮廓，杜绝矩形硬边。
  - 静息态：粒子围绕锚点做极细微柔和的呼吸颤动与明暗起伏。
  - 悬停态：鼠标经过时，指针周围约 `34px` 半径内的微砂如浮尘般轻柔排开，移开后以阻尼弹簧平滑回拢。
  - 拆封态（点击触发）：记录点击坐标，发出 `onRequestUnseal(msgId)`；当密文在本地（~2–5 ms）完成解密并切换为 `revealed` 时，纯白气泡**立即**呈现（20 秒倒计时、防窥遮蔽与 `Esc×2` 应急清屏零延迟生效），同时在气泡上层叠加一层 `pointer-events: none` 的短暂 Canvas 散开动效层（约 `260 ms`），将颗粒从点击点向外带空气阻力柔和散开并淡出后自动卸载，实现真正的 iOS 隐形墨水原地显影体验 *(我的设计决定)*。
  - 降级与无障碍：遵循 `prefers-reduced-motion: reduce`（静态柔化墨砂云，点击直接过渡）；在无 2D Canvas 上下文环境（如 Vitest jsdom）下安全降级不报错。
- **已拆封气泡（20 秒限时焚毁）**：
  - 纯白 `#FFFFFF` 无硬边框气泡（微阴影 `0 1px 2px rgba(0,0,0,0.04)`），气泡上方以 `11.5px` 淡灰显示对方匿名代号。
  - 正文纯黑 `#111111` 清晰排版（图片置于浅灰 `#F7F7F7` 容器内，禁拖拽右键）。
  - 内容下方为 `2px` 极细黑色倒计时进度条（最后 5 秒转暗红 `#B91C1C`），底部一行左为 `14.2s 后清除`、右为纯文字按钮 `立即焚毁`。
  - 保持全部既有防复制/右键拦截、壁钟 20 秒倒计时、切回窗口零闪漏清扫与烧毁淡出逻辑。

#### 弹窗与隐私防窥遮蔽（`InviteQrModal`、`PrivacyShield`）
- 所有弹窗统一为纯白极简卡片（`#FFFFFF`、`1px solid #E5E5E5`、`border-radius: 10px`），遮罩层 `rgba(0, 0, 0, 0.32)` 不做重度模糊。
- `InviteQrModal` 保持本地离线 SVG 矩阵生成、无 `#secret` 明文泄漏、含 `不包含进房密码` 提示与 `复制邀请链接`/`关闭` 按钮，去除 Emoji 并改用 `#111111` 码点。
- `PrivacyShield` 改为全屏不透明素白/浅灰遮蔽层（`#F5F5F5`），居中两行克制深墨文字（`隐私防窥已启动` / `回到本窗口恢复查看，倒计时仍在继续`），无 Emoji 盾牌，保持原 `role="alert"` 与测试语义。

---

### 4.2 Windows 无黑框一键启动器与桌面快捷方式

#### 组件结构 *(实现技术路径为我的设计决定)*
为了在 Windows 10/11 上做到**零黑框终端闪烁、不依赖已弃用的 `.vbs` 脚本、不受 PowerShell 执行策略限制、且无第三方 Go 依赖**，采用纯 Go 原生 Windows GUI 子系统启动器 + 极简黑白 `.ico` 图标 + PowerShell 安装脚本的组合：

1. **`cmd/subrosa-desktop`（Windows GUI 启动器 `subrosa-desktop.exe`）**
   - 使用 `-ldflags="-H=windowsgui -s -w"` 编译为 Windows GUI 子系统程序，双击启动时系统绝不创建控制台窗口。
   - **本机服务复用与静默拉起**：
     - 监听地址优先读取环境变量 `SUBROSA_ADDR`；若未设置，启动器拉起 `subrosa.exe` 时显式传入 `SUBROSA_ADDR=127.0.0.1:8080` *(我的设计决定：避免首次运行触发 Windows 防火墙弹窗及无意义的局域网明文暴露，且局域网明文 HTTP 本身也无法通过浏览器 Web Crypto 安全上下文校验；若本机走隧道/反代同样转发至 `127.0.0.1:8080`)*。
     - 先探测 `GET http://127.0.0.1:<port>/api/health`（短超时 ~300ms）：
       - 若已健康，则直接复用现有本地服务（兼容用户手动在终端启动的 `:8080` 服务）。
       - 若未运行，则在同目录下定位 `subrosa.exe`，以 `CREATE_NO_WINDOW` 标志静默拉起子进程，并记录启动器托管的 `server.pid`（位于 `%TEMP%\subrosa-desktop\`），轮询 `/api/health` 直至就绪（最长 5 秒，失败时弹出原生 Windows 提示框说明原因）。
   - **原生独立桌面窗口与多开安全** *(用户确认升级为真正独立原生窗口)*：
     - 不再调用外部 Edge / Chrome 浏览器进程，改由 `subrosa-desktop.exe` 通过纯 Go 原生 Win32 窗口（`CreateWindowExW`）直接内嵌 Windows 自带的 **Microsoft Edge WebView2 运行时**（`EmbeddedBrowserWebView.dll`，零新增 Go 第三方依赖、零 CGO）。
     - 窗口拥有独立的 Windows 任务栏身份（`SetCurrentProcessExplicitAppUserModelID("Subrosa.Desktop")`）、内嵌单色黑白图标（`assets/subrosa.ico`）、Per-Monitor HiDPI 适配与纯白极简标题栏（Windows 11 `DwmSetWindowAttribute`）；关闭 WebView2 状态栏、默认浏览器右键菜单、DevTools 与快捷键缩放，且通过 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--no-proxy-server` 绕过代理直连本地中继。
     - 为每个窗口分配独立临时数据目录 `%TEMP%\subrosa-desktop\port-<port>\profile-<random>`，并在 `%TEMP%\subrosa-desktop\port-<port>\locks\` 登记 PID 锁；若系统缺失 WebView2 运行时，则在拉起 `subrosa.exe` 之前弹窗提示并干净退出。
   - **关窗自动清理与多窗口引用计数**：
     - 原生 Win32 消息循环直接由 `subrosa-desktop.exe` 掌控，窗口关闭（`WM_DESTROY`）时先同步释放 WebView2 控制器与文件句柄，彻底避免外部浏览器进程交接导致的提前杀服问题。
     - 退出后通过跨进程命名互斥锁（`Local\SubrosaDesktop-<port>`）串行化删除临时数据目录、释放自身 PID 锁并校验托管 `server.pid`（含进程创建时间防 PID 复用误杀）；若为最后一个关闭的窗口，则干净终止托管的 `subrosa.exe` 并清扫残留 `profile-*` 目录（用户手动在终端启动的服务不会被误杀）。

2. **极简黑白应用图标与构建/安装脚本**
   - **`assets/subrosa.ico`**（以及对应可复现的生成逻辑或静态资源）：纯黑白极简几何图标（黑底白字或白底黑框极简 `S` / 极简几何圆点玫瑰线稿，与素白界面气质一致），同时配置为 `web/index.html` 的单色 SVG favicon，让独立窗口标题栏与桌面快捷方式图标视觉统一。
   - **更新 `scripts/build.ps1`**：在构建前端并编译 `subrosa.exe` 后，在 Windows 下同步编译 `subrosa-desktop.exe`（`-H=windowsgui`）。
   - **新增 `scripts/install-shortcut.ps1`**：
     - 若尚未构建 `subrosa.exe` / `subrosa-desktop.exe`，自动调用 `scripts/build.ps1`。
     - 通过 Windows `WScript.Shell` COM 对象在当前用户桌面（`[Environment]::GetFolderPath('Desktop')`）创建 `Subrosa.lnk` 快捷方式，目标指向仓库内 `subrosa-desktop.exe`，工作目录设为仓库根目录，图标指向 `assets/subrosa.ico`。
     - 可选参数 `-StartMenu` 支持顺便加入开始菜单；安装完成后由实现流程直接运行一次，确保桌面上立刻出现可用的 `Subrosa` 图标。

---

## 5. 原子化 Commit 拆分规划（高内聚）

实现阶段严格按单一职责拆分为清晰、独立可验证的原子提交：
1. `docs(spec): add minimalist UI and Windows desktop shortcut design`（设计文档）
2. `style(web): replace neon theme with minimalist monochrome WeChat design system`（全局设计令牌、排版、纯黑白极简样式、单色 SVG favicon 与 `index.html` 标题清理）
3. `feat(web): redesign HomeView, JoinGate, RoomView, Composer, and modals in minimalist WeChat layout`（首页/进房素白卡片、聊天室单行顶栏 +「更多」菜单、微信式左右气泡与精简底栏、去 Emoji 文案与对应组件测试更新）
4. `feat(web): implement borderless text-free invisible-ink particle spoiler card`（无边框、零文字、深墨微砂 iOS 隐形墨水 Canvas 粒子引擎与 `StarlightCard` 测试更新）
5. `feat(desktop): add silent Windows GUI launcher with ephemeral window lifecycle`（`cmd/subrosa-desktop` 无黑框启动器、多窗口引用计数回收逻辑与单元测试）
6. `build(scripts): add monochrome app icon and desktop shortcut installer`（极简黑白 `.ico` 图标、更新 `scripts/build.ps1`、新增 `scripts/install-shortcut.ps1` 并补充 README 说明）

---

## 6. 留给实现者决定的细节（Left to the Builder）

- 具体的粒子密度微调系数、SDF 胶囊圆角与阻尼弹簧常数（须保证 60fps 流畅、深墨对比度清晰、无明显矩形硬边）。
- 桌面单色 `.ico` 图标的具体矢量几何细节（须严格保持纯黑白、简洁无渐变、16×16 与 48×48 下均清晰可辨）。
- Windows `subrosa-desktop.exe` 子进程关闭方式（优先优雅关闭或精准终止托管 PID，确保不残留进程）与 `internal/launcher` 跨平台可测包拆分方式。
- `RoomView` 中「更多」菜单内联修改匿名代号的展开交互细节（保持零额外弹窗堆叠或单层简洁编辑）。
