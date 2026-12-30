<div align="center">

# Subrosa

**End-to-End Encrypted · One-Time-Read · Zero-Log Blind Relay Ephemeral Chat**

*Sub rosa* (Latin for "under the rose") denotes strict secrecy. Built with a **single Go binary + React / TypeScript + native Web Crypto API** — zero accounts, zero client-side persistent storage, mutual IP hiding, running out of the box in-memory or with persistence-disabled Redis in production.

[![License: MITNC-1.0](https://img.shields.io/badge/License-MITNC--1.0-F43F5E?style=flat-square)](LICENSE)

[简体中文](README.md) · **English**

[Core Features](#core-features) · [Architecture & Protocol](#architecture--cryptographic-protocol) · [Usage Guide](#usage-guide) · [Quick Start](#quick-start) · [Zero-Log Deployment](#zero-log-production-deployment) · [Project Structure](#project-structure)

</div>

![accent](docs/accent-line.svg)

> [!IMPORTANT]
> **Privacy & Core Design**: All encryption and decryption execute strictly in browser memory via the native Web Crypto API. The server operates as a **zero-log blind relay** that never sees plaintext, images, display aliases, the URL `#secret`, or room passwords — while preventing direct peer connections so **both participants' real IP addresses stay hidden**. Messages use **two-phase atomic burn-after-reading** (sealed envelope metadata first; ciphertext is delivered once upon click-to-unseal and physically deleted when remaining reads reach zero), and the frontend writes zero data to `localStorage`, `sessionStorage`, `IndexedDB`, or cookies.

---

## Core Features

| Module | Capabilities |
| --- | --- |
| **Mutual IP Privacy** | All traffic routes through the zero-log WebSocket blind relay; participants never connect peer-to-peer, preventing IP leaks across home or mobile networks. |
| **Two-Factor Zero-Knowledge Entry** | Combines a 256-bit URL `#secret` (fragment — never sent over HTTP) with a separate room password through **PBKDF2-SHA256 (210,000 iterations) + HKDF-SHA256** to derive an isolated `authProof` (server stores only its one-way hash), a non-extractable `msgRootKey`, and a 4-symbol visual safety fingerprint. |
| **Per-Message Keys & Fixed-Bucket Padding** | Every message generates a fresh 16-byte salt and 12-byte IV to derive a unique **AES-256-GCM** key with `roomId / msgId / kind` bound in AAD. All text messages (≤ 280 Unicode characters) pad uniformly into a **2 KiB** bucket (images into 64 KiB – 2 MiB+8 KiB buckets) to conceal exact length and payload size. |
| **Two-Phase Atomic Burn (`k - 1` Quota)** | Sending broadcasts sealed envelope metadata only and immediately wipes the sender's local plaintext/image. Clicking to unseal atomically verifies "non-sender + unread by this session + remaining > 0", delivers ciphertext exactly once, and physically `DEL`etes it in memory or via atomic Redis Lua scripts when remaining reads reach zero. Supports capacity cap `N` (default 2, range 2–20); in `offline_mailbox` mode with `k = 1`, quota falls back to **1** read. |
| **Minimalist Monochrome UI & Invisible-Ink Veil** | Clean WeChat-inspired black-and-white single-column interface free of visual clutter. Unread messages appear as borderless, text-free floating dark-ink particle clouds (interactive hover ripple + radial scatter on tap). Unsealing starts a **20-second wall-clock countdown** (with a manual "Burn Now" action), then removes DOM nodes, revokes image `ObjectURL`s, and zeroizes memory buffers. |
| **Client-Side Image Re-Encoding & EXIF Strip** | Accepts images up to **2 MB**, redraws and compresses via an off-screen Canvas, strips non-JFIF JPEG metadata segments (EXIF, GPS, vendor APP tags, COM comments), and clears intermediate buffers immediately. |
| **Dual Room Modes & Owner Nuke** | **Online-Only Mode**: requires ≥ 2 online members to send and wipes all room data the moment the last member leaves. **Offline Mailbox Mode**: queues encrypted messages with selectable TTL (`1h` / `6h` / `24h`), burning on final read or expiry. Room creators hold a memory-only `ownerToken` to destroy the entire room server-side in one click. |
| **Balanced Privacy Guards & Rate Limiting** | Covers revealed content with an opaque shield immediately on window blur or tab switch (countdown keeps running; expired items sweep before refocus for 0 ms anti-flash). Disables text selection, copy, drag, context menu, and `Ctrl/Cmd+C/S/P`; **double-`Esc`** (filtering OS key repeat) triggers immediate disconnect, memory wipe, and `#secret` history scrub; protects CJK IME composition Enter; blind HMAC-SHA256 IP rate limiting triggers a 5-minute cooldown after **5** wrong passwords without ever storing plaintext IPs. |

---

## Architecture & Cryptographic Protocol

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

### Key Derivation & Isolation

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
> The server stores only `SHA-256(authProof)` for join authentication and `SHA-256(ownerToken)` for room destruction. Even a full server memory dump cannot recover `msgRootKey` or decrypt any queued ciphertext.

---

## Usage Guide

> [!NOTE]
> The current web interface copy is written in Simplified Chinese. Key UI action labels are noted below alongside their English meanings.

### 1. Create a Room & Share Two-Factor Access

1. Open Subrosa and choose a room mode:
   - **Online-Only** (`仅在线瞬发`): requires at least 2 active participants to send; wipes all room state when the last member disconnects.
   - **Offline Mailbox** (`离线盲信箱`): allows sending encrypted messages while the recipient is offline, with configurable TTL (`1h` / `6h` / `24h`).
2. Set the room capacity limit `N` (default `2` for 1v1, up to `20`), enter or randomly generate a **room password**, and create the room.
3. Open the top-right **More** (`更多`) menu to show the **QR Code** (`面对面二维码` — rendered 100% locally offline and covered by the window-blur privacy shield) or **Copy Invite Link** (`复制邀请链接`) containing `#secret`, then share the room password verbally or over a **separate channel** (the QR code never embeds the password).

> [!TIP]
> Once connected, open **More → Fingerprint** (`更多 → 安全指纹`) to compare the 4 hex groups and 4 geometric symbols — matching fingerprints verify both sides derived the identical E2EE root key.

### 2. Send, Unseal & Burn in 20 Seconds

- **Send Text or Image**: Supports up to **280 characters** of text or **2 MB** images (locally compressed and EXIF-stripped). Local plaintext/preview clears immediately after sending.
- **Unseal Once**: Recipients tap the borderless floating ink-particle cloud to trigger an atomic server-side unseal and decrypt in memory, starting a **20-second countdown** (or tap **Burn Now** / `立即焚毁` early). Once burned, DOM nodes, image URLs, and buffers are wiped and cannot be reopened.
- **Anti-Shoulder-Surfing & Emergency Exit**:
  - Switching tabs or unfocusing the window immediately drops an opaque privacy shield over revealed messages while the 20s timer keeps ticking.
  - Press **`Esc` twice** (or click `< 退出`) at any time to disconnect, wipe in-memory keys and messages, scrub `#secret` from browser history, and return to the clean home screen.
  - The room creator can open **More → Destroy Room** (`更多 → 销毁房间`) to immediately purge all server-side ciphertexts and notify active peers.

---

## Quick Start

### Prerequisites

- **Go** >= 1.25 (`go.mod` uses Go 1.25's `ignore web` directive to keep Go tooling isolated from frontend dependencies)
- **Node.js** >= 20 (with `npm`)

### Option 1: Single-Binary Build (In-Memory Default, Recommended)

On Windows PowerShell:

```powershell
# Clone the repository
git clone https://github.com/haoranyoung09-sys/subrosa.git
cd subrosa

# Install frontend dependencies once
npm install --prefix web

# Build frontend, sync into internal/webembed/dist, and compile subrosa.exe + subrosa-desktop.exe
.\scripts\build.ps1

# (Optional) Create a one-click zero-console Windows Desktop shortcut (pass -StartMenu to also pin in Start Menu)
.\scripts\install-shortcut.ps1

# Or run the single binary manually in a terminal (in-memory store on :8080, zero external dependencies)
.\subrosa.exe
```

> [!TIP]
> **Windows Native Standalone Desktop App**: After running `.\scripts\install-shortcut.ps1`, double-clicking the **Subrosa** desktop icon silently starts `subrosa.exe` on `127.0.0.1:8080` (zero console window) and opens a **true standalone native Windows window** (pure-Go Win32 window + built-in WebView2 runtime, with Subrosa's own monochrome taskbar/window icon and clean light titlebar — completely independent of external browsers, backed by an ephemeral isolated data directory). Double-clicking again opens additional windows sharing the same relay; closing the final window automatically terminates the managed server and wipes temporary data.

On Linux / macOS:

```bash
cd web && npm ci && npm run build && cd ..
go build -trimpath -ldflags="-s -w" -o subrosa ./cmd/subrosa
./subrosa
```

Open `http://127.0.0.1:8080` across two tabs or private windows to experience end-to-end one-time-read chat immediately.

### Option 2: Frontend + Backend Dev Mode

```bash
# Terminal 1: Start Go blind relay backend (:8080)
go run ./cmd/subrosa

# Terminal 2: Start Vite dev server (proxies /api and /ws to :8080)
cd web
npm install
npm run dev
```

### Environment Variables

| Variable | Default | Description |
| --- | --- | --- |
| `SUBROSA_ADDR` | `:8080` | HTTP / WebSocket listen address |
| `SUBROSA_STORE` | `memory` | Storage backend: `memory` (in-process) or `redis` (in-memory Redis) |
| `SUBROSA_REDIS_ADDR` | empty | Redis address (setting this automatically selects `redis`, e.g. `127.0.0.1:6379`) |
| `SUBROSA_REDIS_PASSWORD` | empty | Redis authentication password |
| `SUBROSA_REDIS_DB` | `0` | Redis database index |
| `SUBROSA_TRUST_PROXY` | `false` | Set `true` when deployed behind Caddy / Nginx reverse proxy |
| `SUBROSA_AUTH_COOLDOWN_SEC` | `300` | Cooldown duration (seconds) after 5 consecutive failed password attempts |
| `SUBROSA_RATELIMIT_KEY` | Random 32 B | Optional hex-encoded HMAC key (≥ 16 bytes) for blind IP rate-limit hashing |
| `SUBROSA_ALLOWED_ORIGINS` | Same-origin | Optional comma-separated WebSocket `Origin` allowlist |

### Running Tests & Static Checks

```bash
# Go backend formatting, vet, and full test suite (covers MemoryStore + miniredis RedisStore)
gofmt -l ./cmd ./internal
go vet ./...
go test -race -count=1 -v ./...

# Frontend typecheck, ESLint, and Vitest suite (including zero-storage static audit)
cd web
npm run typecheck
npm run lint
npm test
```

---

## Zero-Log Production Deployment

The `deploy/` directory ships a hardened zero-log container stack (`Dockerfile`, `docker-compose.yml`, persistence-disabled `redis.conf`, and log-discarding `Caddyfile`):

### 1. Disable Host Swap (Important)

Prevent the Linux kernel from swapping Go process memory or Redis ciphertexts onto disk:

```bash
sudo swapoff -a
# Also comment out any swap entries in /etc/fstab so swap stays off across reboots
```

### 2. Launch the Zero-Log Stack

```bash
export SUBROSA_DOMAIN="chat.yourdomain.com"
# Optional: protect internal Redis with a password
# export SUBROSA_REDIS_PASSWORD="your-strong-internal-secret"

docker compose -f deploy/docker-compose.yml up -d --build
```

- **Subrosa container**: `distroless/static-debian12:nonroot`, read-only root filesystem, `cap_drop: [ALL]`, `no-new-privileges:true`, and `logging.driver: "none"`.
- **Redis 7 container**: loads [`deploy/redis.conf`](deploy/redis.conf) with RDB (`save ""`), AOF (`appendonly no`), and slowlog disabled, running read-only over `tmpfs`.
- **Caddy 2 container**: manages automatic HTTPS certificates while [`deploy/Caddyfile`](deploy/Caddyfile) explicitly sets `log { output discard }` and strips the `Server` header.

---

## Honest Threat Model & Security Boundaries

> [!WARNING]
> **Understand the realistic security limits**:
> - **Blind Relay Boundary**: The relay server cannot read plaintext messages, images, aliases, URL `#secret`, or room passwords. On public networks, however, traffic analysis can still observe connection timing and packet cadence (fixed-bucket padding mitigates message length leakage).
> - **Endpoint & Physical Capture Limits**: Blur shields, copy/drag blocking, print hiding, 20s timers, and buffer zeroization raise the bar against casual shoulder-surfing and accidental leaks, but no web E2EE app can physically prevent a recipient from photographing the screen with another camera or inspecting decrypted content inside a compromised browser. Share room passwords only with trusted peers.

---

## Project Structure

```text
subrosa/
├── README.md                       # Simplified Chinese documentation
├── README.en.md                    # English documentation (this file)
├── LICENSE                         # MIT + NO CLAUDE License (MITNC-1.0)
├── go.mod / go.sum                 # Go module manifest (go 1.25 + ignore web)
├── cmd/
│   ├── subrosa/main.go             # Single-binary server entrypoint (graceful shutdown, silent logs, store wiring)
│   └── subrosa-desktop/main.go     # Silent native Windows WebView2 standalone app (isolated data & auto-cleanup)
├── internal/
│   ├── config/                     # SUBROSA_* env loading, validation, and unit tests
│   ├── launcher/                   # Desktop endpoint resolution, pure-Go Win32+WebView2 host, ICO loader, multi-window lifecycle
│   ├── ratelimit/                  # Ephemeral HMAC-SHA256 blind IP fingerprinting
│   ├── store/                      # Store interface, MemoryStore, and RedisStore (Lua atomic scripts)
│   ├── hub/                        # WebSocket room hub, k-1 quotas, two-phase atomic unseal, race tests
│   ├── server/                     # REST/WS handlers, brute-force cooldown, explicit-MIME embed static server
│   └── webembed/                   # go:embed mount point for built frontend assets
├── web/                            # React 18 + TypeScript + Vite frontend
│   ├── public/favicon.svg          # Minimalist monochrome SVG icon
│   ├── scripts/sync-embed.mjs      # Syncs web/dist into internal/webembed/dist
│   └── src/
│       ├── crypto/                 # PBKDF2+HKDF KDF, AES-256-GCM, fixed-bucket padding, EXIF-free image pipeline
│       ├── privacy/                # Anonymous aliases, blur/copy/double-Esc guards, zero-storage static audit
│       ├── protocol/               # Room REST & WebSocket protocol client
│       ├── components/             # HomeView, JoinGate, RoomView, InviteQrModal, Composer, StarlightCard, invisibleInk, PrivacyShield
│       └── styles/global.css       # Minimalist monochrome WeChat stylesheet & print-hiding rules
├── assets/subrosa.ico              # Multi-resolution monochrome Windows desktop icon
├── deploy/                         # Zero-log production stack (Dockerfile, docker-compose, redis.conf, Caddyfile)
├── scripts/
│   ├── build.ps1                   # Windows PowerShell single-binary & desktop launcher build script
│   └── install-shortcut.ps1        # Windows Desktop (& optional Start Menu) shortcut installer
└── docs/accent-line.svg            # README gradient accent divider
```

---

## License

> [!CAUTION]
> **MIT + NO CLAUDE License (`MITNC-1.0` / `LicenseRef-MITNC-1.0`)**: This project is licensed under **MITNC-1.0**. Everyone **except** Anthropic, PBC, its Affiliates, and its products/pipelines/crawlers (including Claude, Claude Code, ClaudeBot, and internal research models) may freely use, copy, modify, and distribute this Work under MIT terms, subject to the Section 2 flow-down notice and text-and-data-mining reservation of rights. See [`LICENSE`](LICENSE) for the complete legal text.
