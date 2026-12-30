<div align="center">

# Subrosa

**端到端加密 · 仅一次阅读 · 无日志盲中继临时聊天**

*Sub rosa*（拉丁语“玫瑰之下”）意为绝密私语。基于 **Go 单二进制 + React / TypeScript + 浏览器原生 Web Crypto API** 构建，零账号、零本地落盘、双向隐藏真实 IP，支持纯内存开箱运行与 Redis 无持久化生产部署。

[![License: MITNC-1.0](https://img.shields.io/badge/License-MITNC--1.0-F43F5E?style=flat-square)](LICENSE)

**简体中文** · [English](README.en.md)

[核心特性](#核心特性) · [架构与加密协议](#架构与加密协议) · [使用指南](#使用指南) · [快速开始](#快速开始) · [无日志部署](#无日志生产部署) · [项目结构](#项目结构)

</div>

![accent](docs/accent-line.svg)

> [!IMPORTANT]
> **隐私与核心机制**：全链路加解密仅在浏览器原生 Web Crypto API 内存中完成，服务端作为**无日志盲中继**绝不接触明文、图片、匿名代号、URL `#密钥` 或进房密码，且不让通信双方直连从而**双向隐藏真实 IP**。消息采用**两阶段原子即焚**（先广播星点封存信封，点击拆封后才原子下发密文一次并扣减次数，归零即物理删除）；前端严格零 `localStorage` / `sessionStorage` / `IndexedDB` / Cookie 写入。

---

## 核心特性

| 特性模块 | 能力说明 |
| --- | --- |
| **双向隐藏真实 IP** | 全部消息经由无日志 WebSocket 盲中继转发，通信双方互不直连，避免 P2P 暴露家庭宽带或移动网络 IP。 |
| **双因素零知识进房** | 邀请链接的 256-bit `#secret`（URL Fragment，浏览器绝不发往服务端）+ 独立进房密码，经 **PBKDF2-SHA256（210,000 次）+ HKDF-SHA256** 联合派生出彼此隔离的 `authProof`（服务端仅存其单向哈希）、不可导出 `msgRootKey` 与 4 符号安全指纹码。 |
| **单消息独立密钥 + 固定分桶填充** | 每条消息随机生成独立 16 B Salt 与 12 B IV，经 HKDF 派生唯一 **AES-256-GCM** 密钥并将 `roomId / msgId / kind` 绑定为 AAD 防篡改；全部 ≤ 280 字文本统一填充至 **2 KiB** 固定分桶（图片按 64 KiB – 2 MiB+8 KiB 阶梯分桶），隐藏真实字数与体积。 |
| **两阶段原子阅后即焚（按现有人数 `k - 1`）** | 发送时仅广播封存信封元数据，发送方本地明文/原图立即清除；接收方点击拆封后，服务端原子校验“非发送者 + 本会话未读过 + 剩余次数 > 0”并仅下发密文一次，归零当场从内存 / Redis（Lua 原子脚本）物理 `DEL` 删除。支持人数上限 `N`（默认 2 人，可选 2–20 人）；离线盲信箱下仅 1 人在线（`k = 1`）时自动兜底为 **1 次**可读。 |
| **极简黑白界面与无文字隐形墨水粒子遮罩** | 采用素白黑白文字与仿微信单栏布局，去除多余视觉干扰；未读消息以无边框、零文字的深墨微砂浮动粒子云呈现（支持鼠标轻拂排开与点击散开显影），点击拆封后启动 **20 秒壁钟倒计时**（支持“立即焚毁”提前烧毁），结束后清除 DOM、释放图片 ObjectURL 并覆写内存缓冲区。 |
| **图片本地重绘与元数据剥离** | 支持上传 ≤ 2 MB 图片，发送前经浏览器离屏 Canvas 重绘压缩并剥离非 JFIF 元数据段（EXIF / GPS / 设备信息 / COM 注释），重绘后擦除画布与中间字节缓冲。 |
| **双模式切换与房主一键炸房** | **仅在线瞬发模式**：要求 ≥ 2 人在线方可发信，最后一人离开立即清空房间全部内存；**离线盲信箱模式**：支持离线加密留言（TTL 可选 `1h` / `6h` / `24h`），读完即焚或到期销毁；建房者内存持有 `ownerToken`，随时可一键销毁全房数据并通知在线成员。 |
| **强防护平衡档 & 防爆破限流** | 拆封期间窗口失焦/切换标签页立即覆盖全屏防窥遮蔽层（倒计时不停，防失焦拖延，切回前先清扫已过期内容实现 0 ms 防闪漏）；禁用选中复制、图片拖拽、右键菜单与 `Ctrl/Cmd+C/S/P`；**双击 `Esc`**（过滤长按重复键）紧急断连、清内存并抹除地址栏 `#secret`；中文 IME 组词回车防误发；服务端以进程启动期随机 HMAC-SHA256 密钥对 IP 盲化计数，连续错密 **5 次**触发 5 分钟冷却（绝不落盘明文 IP）。 |

---

## 架构与加密协议

```mermaid
flowchart LR
  subgraph ClientA["Sender Browser (Web Crypto API · Zero Storage)"]
    KDF_A["PBKDF2 + HKDF\nURL #secret + Password"]
    ENC["Per-Msg HKDF + AES-256-GCM\nFixed Bucket Pad + EXIF Strip"]
    UI_A["Composer & Starlight UI\nClear Local Plaintext on Send"]
  end

  subgraph Relay["Subrosa Blind Relay (Single Go Binary · Zero Log)"]
    HTTP["HTTP API + Blind HMAC Rate Limit\nSPA Static Embed (go:embed)"]
    HUB["WebSocket Hub\nTwo-Phase Unseal & k-1 Quota"]
    STORE["Pluggable Store\nMemoryStore / RedisStore (Lua Atomic)"]
  end

  subgraph ClientB["Recipient Browser (Web Crypto API · Zero Storage)"]
    UI_B["Starlight Card (20s Countdown)\nBlur Shield + Double-Esc Panic"]
    DEC["Unseal Once -> AES-256-GCM Decrypt\nDOM Burn + ObjectURL Revoke + Zeroize"]
    KDF_B["PBKDF2 + HKDF\nSafety Fingerprint Verify"]
  end

  KDF_A --> ENC --> UI_A
  UI_A -- "1. Encrypted Envelope (WSS)" --> HUB
  HTTP <--> STORE
  HUB <--> STORE
  HUB -- "2. Sealed Metadata Only" --> UI_B
  UI_B -- "3. Click Unseal (Atomic -1 / DEL)" --> HUB
  HUB -- "4. One-Time Ciphertext" --> DEC
  KDF_B --> DEC
```

### 密钥派生与隔离模型

```text
master          = PBKDF2-SHA256(roomPassword, "subrosa:v1:master:" || urlSecret, 210000)
authProof       = HKDF-SHA256(master, salt=urlSecret, info="subrosa:v1:auth-proof")
msgRootKey      = HKDF-SHA256(master, salt=urlSecret, info="subrosa:v1:msg-root-key")      [non-extractable]
safetyFP        = HKDF-SHA256(master, salt=urlSecret, info="subrosa:v1:safety-fingerprint")

perMessageKey   = HKDF-SHA256(msgRootKey, salt=rand(16), info="subrosa:v1:msg:<roomId>:<msgId>")
AAD             = "subrosa:v1:aad:<roomId>:<msgId>:<kind>"
ciphertext      = AES-256-GCM(perMessageKey, iv=rand(12), padToBucket(framedPayload), AAD)
```

> [!NOTE]
> 服务端仅保存 `SHA-256(authProof)` 用于核验进房资格与 `SHA-256(ownerToken)` 用于核验炸房权限，即使数据库/内存被完整转储，也无法反推出 `msgRootKey` 或解密任何历史/未读密文。

---

## 使用指南

### 1. 创建加密房间与双因素分享

1. 打开 Subrosa 首页，选择房间模式：
   - **仅在线瞬发**：必须 ≥ 2 人同时在线才可发送；所有人离开后房间立刻从内存抹除。
   - **离线盲信箱**：对方离线也能留言，可选择未读密文最长留存时间（`1h` / `6h` / `24h`）。
2. 调整房间最大人数上限 `N`（默认 `2` 人 1v1，支持 `2–20` 人），输入或随机生成**额外进房密码**，点击 **创建加密房间**。
3. 进房后点击右上角 **更多** 菜单即可打开 **面对面二维码**（浏览器本地离线生成，失焦自动遮蔽）或 **复制邀请链接** 分享含 `#密钥` 的房间入口，再通过口头或**独立渠道**告知进房密码（二维码不包含密码）。

> [!TIP]
> 双方进房后可在 **更多 → 安全指纹** 中核对 4 组十六进制码与 4 枚几何符号；若完全一致，即确认双方派生了相同的端到端根密钥。

### 2. 发送、隐形墨水拆封与 20 秒即焚

- **发送文本或图片**：支持最多 **280 字**文本或 **2 MB** 图片（本地自动去 EXIF 压缩）。发送成功后，发送方本地明文/预览图立即清除，仅留状态占位。
- **拆封阅读**：接收方看到无边框的深墨浮动粒子云，轻触散开粒子发起一次性原子拆封并本地解密，同时启动 **20 秒倒计时**；可随时点击 **立即焚毁** 提前烧毁，倒计时归零后自动消散并覆写内存，无法再次打开。
- **防窥与紧急撤离**：
  - 拆封期间切出标签页或窗口失焦时自动覆上全屏防窥遮罩（倒计时继续运行）。
  - 任意时刻短按两次 **`Esc`**（或点击顶栏 `< 退出`）立即触发**紧急清屏**：断开 WebSocket、清空内存密钥与消息、抹除地址栏 `#secret` 锚点并回到首页。
  - 建房者可在 **更多 → 销毁房间** 一键彻底抹除服务端该房间全部未读密文与在线连接。

---

## 快速开始

### 环境要求

- **Go** >= 1.25（`go.mod` 使用 Go 1.25 的 `ignore web` 指令避免扫描前端依赖目录）
- **Node.js** >= 20（含 `npm`）

### 方式一：构建单二进制并纯内存启动（推荐）

使用内置 PowerShell 构建脚本一键打包前端并编译内嵌前端的单文件可执行程序：

```powershell
# 克隆仓库
git clone https://github.com/haoranyoung09-sys/subrosa.git
cd subrosa

# 首次安装前端依赖
npm install --prefix web

# 一键构建前端、同步到 internal/webembed/dist 并编译 subrosa.exe 与 Windows 桌面启动器 subrosa-desktop.exe
.\scripts\build.ps1

# （可选）在 Windows 桌面创建一键无黑框快捷方式（支持 -StartMenu 同步加入开始菜单）
.\scripts\install-shortcut.ps1

# 或手动在终端启动单二进制服务（默认纯内存模式，监听 :8080，零外部依赖）
.\subrosa.exe
```

> [!TIP]
> **Windows 原生独立窗口快捷方式**：运行 `.\scripts\install-shortcut.ps1` 后，直接双击桌面上的 **Subrosa** 图标即可静默在后台拉起本地服务（默认绑定 `127.0.0.1:8080`、不弹终端黑框），并打开一个**真正的 Windows 原生独立桌面窗口**（纯 Go Win32 窗口 + 系统自带 WebView2 内核，带 Subrosa 专属黑白任务栏图标与极简白标题栏，完全脱离外部浏览器、使用临时隔离配置不写日常浏览历史）；支持再次双击多开窗口，全部窗口关闭后自动停止后台服务并清理临时缓存。

Linux / macOS 手动构建：

```bash
cd web && npm ci && npm run build && cd ..
go build -trimpath -ldflags="-s -w" -o subrosa ./cmd/subrosa
./subrosa
```

打开浏览器访问 `http://127.0.0.1:8080`（在两个标签页或无痕窗口间即可完整体验双人/多人端到端星点聊天）。

### 方式二：前后端分离开发模式

```bash
# 终端 1：启动 Go 盲中继后端（监听 :8080）
go run ./cmd/subrosa

# 终端 2：启动 Vite 前端热重载（默认代理 /api 与 /ws 到 :8080）
cd web
npm install
npm run dev
```

### 环境变量配置

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `SUBROSA_ADDR` | `:8080` | HTTP / WebSocket 监听地址 |
| `SUBROSA_STORE` | `memory` | 存储后端：`memory`（纯内存）或 `redis`（纯内存 Redis） |
| `SUBROSA_REDIS_ADDR` | 空 | Redis 地址（设置后自动切换为 `redis` 后端，如 `127.0.0.1:6379`） |
| `SUBROSA_REDIS_PASSWORD` | 空 | Redis 访问密码 |
| `SUBROSA_REDIS_DB` | `0` | Redis DB 编号 |
| `SUBROSA_TRUST_PROXY` | `false` | 位于 Caddy / Nginx 反向代理之后时设为 `true` |
| `SUBROSA_AUTH_COOLDOWN_SEC` | `300` | 密码连续输错 5 次后的冷却时长（秒） |
| `SUBROSA_RATELIMIT_KEY` | 启动期随机 32 B | 可选十六进制 HMAC 密钥（≥ 16 字节），用于盲化 IP 限流计数 |
| `SUBROSA_ALLOWED_ORIGINS` | 同源校验 | 可选逗号分隔的 WebSocket `Origin` 白名单 |

### 运行自动化测试与检查

```bash
# Go 后端静态检查、格式化与单元测试（同时覆盖 MemoryStore 与基于 miniredis 的 RedisStore）
gofmt -l ./cmd ./internal
go vet ./...
go test -race -count=1 -v ./...

# 前端类型检查、ESLint 与 Vitest 单元测试（含零本地存储静态审计）
cd web
npm run typecheck
npm run lint
npm test
```

---

## 无日志生产部署

仓库在 `deploy/` 目录提供开箱即用的无日志容器编排套件（多阶段非 root 只读 `Dockerfile`、`docker-compose.yml`、无持久化 `redis.conf`、丢弃日志的 `Caddyfile`）：

### 1. 关闭宿主机 Swap（重要）

防止操作系统将 Go 进程或 Redis 内存中的临时密文交换至磁盘，请在生产 Linux 主机上执行：

```bash
sudo swapoff -a
# 并注释 /etc/fstab 中包含 swap 的行，确保重启后保持关闭
```

### 2. 启动无日志容器栈

```bash
export SUBROSA_DOMAIN="chat.yourdomain.com"
# 可选：为内部 Redis 设置访问密码
# export SUBROSA_REDIS_PASSWORD="your-strong-internal-secret"

docker compose -f deploy/docker-compose.yml up -d --build
```

- **Subrosa 容器**：基于 `distroless/static-debian12:nonroot`，只读根文件系统、`cap_drop: [ALL]`、`no-new-privileges:true`、`logging.driver: "none"`。
- **Redis 7 容器**：加载 [`deploy/redis.conf`](deploy/redis.conf)，显式关闭 RDB（`save ""`）、AOF（`appendonly no`）与慢查询日志，挂载 `tmpfs` 只读运行。
- **Caddy 2 容器**：自动签发与续期 HTTPS 证书，[`deploy/Caddyfile`](deploy/Caddyfile) 显式配置 `log { output discard }` 彻底丢弃全部访问日志并剥离 `Server` 响应头。

---

## 诚实的安全边界

> [!WARNING]
> **没有魔法般的绝对安全，请了解系统真实边界**：
> - **服务端盲中继边界**：服务端无法读取任何消息明文、图片、匿名代号、URL `#secret` 或进房密码；但在公网部署时，网络层仍可观察到连接时间、在线房间并发与密文包到达频率（已通过固定分桶填充缓解长度侧信道）。
> - **终端物理与恶意浏览器边界**：网页端失焦遮罩、禁选中复制、打印隐藏、20 秒限时与内存擦除可有效防御日常窥屏、误操作与常规复制；但任何端到端聊天软件都无法在物理上阻止对方用另一台手机翻拍屏幕，或在已植入恶意插件/修改过的浏览器中提取已解密内容。请仅与可信对象共享房间密码。

---

## 项目结构

```text
subrosa/
├── README.md                       # 简体中文文档（当前文件）
├── README.en.md                    # 英文文档
├── LICENSE                         # MIT + NO CLAUDE 协议（MITNC-1.0）
├── go.mod / go.sum                 # Go 模块声明（go 1.25 + ignore web）
├── cmd/
│   ├── subrosa/main.go             # 单二进制服务端入口（优雅退出、静默日志、存储后端装配）
│   └── subrosa-desktop/main.go     # Windows 无黑框原生独立窗口应用（内嵌系统 WebView2 与关窗自动回收）
├── internal/
│   ├── config/                     # SUBROSA_* 环境变量加载、校验与单元测试
│   ├── launcher/                   # 桌面端端点解析、原生 Win32+WebView2 窗口宿主、ICO 加载与多窗口生命周期
│   ├── ratelimit/                  # 进程期随机 HMAC-SHA256 盲化 IP 指纹提取
│   ├── store/                      # Store 接口、MemoryStore 纯内存与 RedisStore Lua 原子实现
│   ├── hub/                        # WebSocket 房间协调、k-1 计数、两阶段原子拆封与并发测试
│   ├── server/                     # REST/WS 路由、防爆破限流、显式 MIME 内嵌静态托管与集成测试
│   └── webembed/                   # go:embed 前端构建产物挂载点
├── web/                            # React 18 + TypeScript + Vite 前端应用
│   ├── public/favicon.svg          # 极简黑白矢量图标
│   ├── scripts/sync-embed.mjs      # 将 web/dist 同步至 internal/webembed/dist
│   └── src/
│       ├── crypto/                 # PBKDF2+HKDF 密钥派生、AES-256-GCM、固定分桶填充、图片去 EXIF
│       ├── privacy/                # 匿名代号、失焦/复制/双击 Esc 守卫与零本地存储审计测试
│       ├── protocol/               # 房间 REST & WebSocket 协议客户端
│       ├── components/             # HomeView、JoinGate、RoomView、InviteQrModal、Composer、StarlightCard、invisibleInk、PrivacyShield
│       └── styles/global.css       # 极简黑白微信风设计体系与打印隐藏样式
├── assets/subrosa.ico              # Windows 桌面快捷方式极简黑白多分辨率图标
├── deploy/                         # 无日志生产部署套件（Dockerfile、docker-compose、redis.conf、Caddyfile）
├── scripts/
│   ├── build.ps1                   # Windows PowerShell 一键构建服务端与桌面启动器脚本
│   └── install-shortcut.ps1        # Windows 桌面（及开始菜单）一键快捷方式安装脚本
└── docs/accent-line.svg            # README 渐变分割线资源
```

---

## 开源协议

> [!CAUTION]
> **MIT + NO CLAUDE 协议（`MITNC-1.0` / `LicenseRef-MITNC-1.0`）**：本项目采用 **MITNC-1.0** 协议发布。除 Anthropic, PBC、其关联方及其旗下产品/模型/爬虫/训练与评测流水线（包括 Claude、Claude Code、ClaudeBot 及内部研究模型）之外的任何个人或组织，均可按 MIT 条款自由使用、复制、修改与分发本作品，但须保留第 2 条排除条款的向下流转声明及文本与数据挖掘（TDM）权利保留。完整协议全文见 [`LICENSE`](LICENSE)。
