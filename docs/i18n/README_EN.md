<div align="center">

<p><a href="../../README.md">简体中文</a> · <strong>English</strong> · <a href="https://xdd666t.github.io/MoteHalo/">Website</a> · <a href="../SECURITY.md">Security &amp; Audit</a> · <a href="https://github.com/xdd666t/MoteHalo/discussions">Discussions</a></p>

<img src="../assets/readme/01-hero-cockpit.png" alt="MoteHalo — Pin Major AI Coding Platform Quotas to Your OS Status Bar" width="100%" />

<br /><br />

# MoteHalo

**Pin major AI coding platform quotas directly into your OS status bar: glance at live limits, switch full accounts instantly, track local usage from read-only logs, powered by a pure Go zero-CGO core.**

<p>
  <a href="https://github.com/xdd666t/MoteHalo/releases"><img src="https://img.shields.io/github/v/release/xdd666t/MoteHalo?style=flat-square&color=2563EB&label=Release" alt="Latest Release" /></a>
  <a href="https://github.com/xdd666t/MoteHalo/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/xdd666t/MoteHalo/ci.yml?style=flat-square&label=CI" alt="CI" /></a>
  <img src="https://img.shields.io/badge/OS-Windows%20%7C%20macOS%20%7C%20Linux-0EA5E9?style=flat-square" alt="Windows macOS Linux" />
  <img src="https://img.shields.io/badge/Core-Go%20Zero--CGO-10B981?style=flat-square" alt="Go Zero-CGO" />
  <a href="#security-architecture--verifiable-guards"><img src="https://img.shields.io/badge/Vault-OS%20Keyring%20%2B%20AES--256--GCM-8B5CF6?style=flat-square" alt="OS Keyring + AES-256-GCM" /></a>
  <a href="../SECURITY.md"><img src="https://img.shields.io/badge/Supply%20Chain-SLSA%20%2B%20Ed25519-0F766E?style=flat-square" alt="SLSA Provenance + Ed25519" /></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/github/license/xdd666t/MoteHalo?style=flat-square&color=475569&label=License" alt="MIT License" /></a>
</p>

<p>
  <a href="#native-status-bar-fusion">Status Bar Switcher</a> ·
  <a href="#read-only-local-quota-engine--anti-risk-policy">Local Quota Engine</a> ·
  <a href="#ai-platforms--toolchain-sync">AI Platforms</a> ·
  <a href="#freebies-radar--zero-admin-systools">Freebies &amp; SysTools</a> ·
  <a href="#security-architecture--verifiable-guards"><strong>Security</strong></a> ·
  <a href="#install--verify">Install &amp; Verify</a>
</p>

</div>

---

## At a Glance

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Native Status Bar Fusion</strong><br />
      Embed live network throughput, CPU/RAM, and AI <code>5h / 7d</code> quotas directly into your OS bar—monitor and hand off to full accounts without leaving your editor.
    </td>
    <td width="50%" valign="top">
      <strong>Read-Only Local Quota &amp; Anti-Risk</strong><br />
      Normal tracking stays direct to official endpoints with zero silent traffic hijacking—projecting real usage from read-only local logs while keeping background polling off by default. Also offers an opt-in local loopback reverse-proxy pool for Codex with mandatory risk confirmation.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>Autonomous AI Ecosystem &amp; Isolation</strong><br />
      A zero-hardcoded SPI microkernel governing major AI coding tools with auto-detect Token import, isolated multi-instance profiles, sticky fingerprints, toolchain sync, and redacted local MCP.
    </td>
    <td width="50%" valign="top">
      <strong>Defense-in-Depth Local Security</strong><br />
      OS Keyring-sealed master key + <code>AES-256-GCM</code> vault, pre-switch atomic rollback snapshots, E2EE sync with an offline HTML decryptor, and SLSA + Ed25519 verified builds.
    </td>
  </tr>
</table>

---

## Native Status Bar Fusion

Stay inside your editor. Live throughput, CPU/RAM, and your active AI quota windows sit natively on your OS status bar.

<img src="../assets/readme/02-taskbar-fusion.png" alt="Native Windows Taskbar, macOS Menu Bar, and Linux Tray Integration" width="100%" />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Cross-OS Native Presence</strong><br />
      Flicker-free Win32 taskbar capsules on Windows 10/11 (resilient to OS updates), live macOS Menu Bar meters, and Linux tray summary with a floating quick switcher.
    </td>
    <td width="50%" valign="top">
      <strong>Instant Native Popovers</strong><br />
      Click throughput for <strong>Network Radar</strong> (live sparkline, proxy/TUN detection, port killer), CPU/RAM for <strong>Performance &amp; Processes</strong>, or AI quota for a <strong>zero-flash quick switcher</strong> recommending full backup accounts.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>Scroll-to-Switch &amp; State Replay</strong><br />
      Scroll across connected AI platforms directly on the status bar with persistent state restoration across restarts and cross-device restores.
    </td>
    <td width="50%" valign="top">
      <strong>Restrained Footprint &amp; Privacy</strong><br />
      One-click email privacy masking and automatic fullscreen hide; closing the main window unloads the UI renderer, leaving only the pure Go daemon and native bar running.
    </td>
  </tr>
</table>

---

## Read-Only Local Quota Engine & Anti-Risk Policy

Normal quota tracking connects directly to official APIs with zero transparent traffic hijacking and no aggressive polling that triggers `429` limits—projecting real-time usage from read-only local session logs and hard-reconciling against low-frequency authoritative snapshots. For multi-account pooling on Codex, an optional loopback reverse proxy can be enabled manually after explicit risk confirmation.

<img src="../assets/readme/03-local-quota-engine.png" alt="Read-Only Local Telemetry, Cache Savings, and Remote-Gap Calibration" width="100%" />

- **Per-Platform Isolated Policies & Default-Off Polling**: Configure `Local / Hybrid / Remote-First` strategies, pricing rules, and pacing independently per platform; **periodic active-account refresh and full-pool background scans stay off by default**, with explicit risk confirmation before enabling high-frequency remote checks.
- **Local Extrapolation + Hard Reconcile**: Silently scans local session logs to project live `5h / 7d` depletion, auto-continues past reset boundaries with a safety floor, and unconditionally hard-reconciles when authoritative remote snapshots arrive.
- **Cross-Device Remote-Gap Isolation**: Separates local consumption from cross-machine gaps (`RemoteGap`) and cross-validates `Δ5h / Δ7d` depletion ratios so concurrent multi-device usage never poisons local EWMA budget calibration.
- **Standalone Native Analytics Window**: Visualizes an annual activity heatmap, per-model health timeline, TTFT/TPS percentiles, Prompt cache hit rate & exact dollar savings, plus sudden cache-drop anomaly alerts.

---

## AI Platforms & Toolchain Sync

Built on a zero-hardcoded SPI microkernel that continuously scales to major AI coding platforms via autonomous plugins—unifying account management, toolchain sync, multi-instance isolation, and automation.

<img src="../assets/readme/04-platforms-ecosystem.png" alt="Autonomous AI Coding Platforms Ecosystem and Multi-Instance Workspace" width="100%" />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Zero-Config Auto-Detect Import &amp; Workbench</strong><br />
      Paste any platform Token, account JSON, or MoteHalo encrypted payload for <strong>cross-platform auto-detection</strong>—encrypted blobs expand inline decryption to import in one step and refresh only newly imported accounts. Paired with live search, multi-select batch actions, tags, recycle bin, and rollback history.
    </td>
    <td width="50%" valign="top">
      <strong>Deep Multi-Instance Isolation &amp; Proxy Bridge</strong><br />
      Per-instance <code>UserDataDir</code> and sticky device fingerprints written strictly inside isolated profile folders (zero host registry tampering); includes a pure-Go loopback proxy bridge supporting HTTP/HTTPS/SOCKS5H auth and Fail-Closed exit country checks.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>Automatic Ecosystem Sync &amp; AutoGuard</strong><br />
      Account switches sync seamlessly to <strong>OpenCode V2, OpenClaw, Hermes, VS Code, JetBrains, and CLIs</strong>; AutoGuard hands off strictly on verified remote snapshots, backed by scheduled wakeups with post-sleep catch-up.
    </td>
    <td width="50%" valign="top">
      <strong>User CLI &amp; Zero-Credential Local MCP</strong><br />
      Ships with <code>motehalo-cli</code> and a zero-dependency local <code>stdio MCP</code> server so AI agents can inspect redacted quotas and trigger safe switches <strong>without ever seeing raw tokens or secrets</strong>.
    </td>
  </tr>
</table>

<details>
<summary><strong>Expand supported AI platforms matrix (continuously extensible via SPI)</strong></summary>

<br />

| Platform | Auth & Capture | Quota Dimensions | Deep Capabilities |
| :--- | :--- | :--- | :--- |
| **Antigravity** | OAuth / Local Capture / `agy` CLI | Gemini & Claude `5h / Weekly`, `5X / 20X ULTRA` | Local-first default policy, shared multi-account usage index, one-click `agy` CLI install, IDE & Desktop targets |
| **Codex** | ChatGPT OAuth / API Key | `5h / 7d` windows, subscription expiry & reset credits | Local live extrapolation, optional local reverse-proxy pool (on-demand open-source `CLIProxyAPI`, manual whitelist pooling, aggregated `5h/7d` quota & live request logs with mandatory risk prompt), GPT-6 series pricing, batch intelligence/degrade checks, reset credit & expiry tracking, one-click wakeup, OpenCode / OpenClaw / Hermes sync |
| **Cursor** | OAuth / Local Capture | Billing cycle, Auto / API quota & wallet | Cloud billing fallback to local archive, isolated multi-instance profiles |
| **GitHub Copilot** | Device Flow / Local Capture | Premium Interactions / Chat / Completions | Encrypted VS Code SecretStorage writes, OpenCode / OpenClaw / Hermes sync |
| **Windsurf** | Devin Auth / Token / Capture | Plan / Prompt / Flex Credits | Supports current Devin Auth protocol & legacy tokens, encrypted switching & multi-instance |
| **Kiro** | AWS Social / IdC | Prompt Credits balance & refresh cycle | Dedicated Kiro Credits ledger & consumption log |
| **Zed** | RSA-2048 OAuth / OS Keyring | Spend / request caps & plan status | Native OS credential store read/write, lossless switching |
| **Grok CLI** | xAI OIDC / API Key / Capture | Billing cycle & product-level quotas | OpenAI-compatible custom endpoints, `GROK_HOME` multi-instance, OpenCode / OpenClaw sync |
| **WorkBuddy** | Local Capture / Credential Sync | CN & Global personal/enterprise credits | Strict CN/Global isolation, field-level encryption, context retention, CN protocol check-in |
| **Trae** | OAuth / Local Capture | Plan windows & remaining quotas | Distinguishes CN / Global / SOLO / SOLO CN variants, session transfer, CN check-in |
| **Qoder** | OAuth / Local Capture | CN / Global dual-channel quotas | Strict channel isolation, IDE + CLI linkage, CN event check-in, multi-instance bootstrap |
| **CodeBuddy** | OAuth / WeChat QR / Capture | CN/Global categorized packs & expiry alerts | Syncs CLI / VS Code / JetBrains, terminal follow hook, CN check-in |
| **ZCode** | Built-in Private OAuth / API Key | BigModel (CN) & Z.ai (Global) balance & MCP | `enc:v1/v2` AES-256-GCM credential encryption, env-isolated multi-instance |
| **MiniMax Code** | PKCE Device Flow / Capture | CN / EN workspace plans & credit packs | Generational `auth.json` + `auth-state.json` sync switching, daily auto check-in |
| **T3 Code** | Clerk Session / Local Capture | Read-only local usage snapshots | One-click Codex / Antigravity provider binding, isolated multi-instance |

</details>

<details>
<summary><strong>Expand <code>motehalo-cli</code> &amp; local <code>stdio MCP</code> quick reference</strong></summary>

<br />

```powershell
# Diagnose local daemon connectivity and runtime environment
motehalo-cli doctor

# Query registered platforms, redacted accounts, live quotas, and safe switch
motehalo-cli account platforms
motehalo-cli account list --platform codex
motehalo-cli account quota --platform codex --account <id>
motehalo-cli account switch --platform codex --account <id>

# Launch the zero-dependency local stdio MCP server (or copy client JSON in Settings)
motehalo-cli mcp
```

MCP exposes `check_connection`, `list_platforms`, `list_accounts`, `get_quota`, and `switch_account`: all read tools return strictly redacted summaries (zero secrets), and account switches route through the local daemon with pre-switch encrypted snapshots and concurrency locks.

</details>

---

## Freebies Radar & Zero-Admin SysTools

High-frequency utilities distilled into a lightweight native workbench—tucked away in the toolbox until you choose to pin them.

<img src="../assets/readme/05-freebies-and-systools.png" alt="Freebies Radar Protocol Check-in and Zero-Admin SysTools" width="100%" />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Freebies Radar</strong><br />
      Native protocol daily check-ins, curated free AI credit intelligence, and one-click saving into an encrypted local API Key vault with smart key verification and per-item proxy policies.
    </td>
    <td width="50%" valign="top">
      <strong>SysTools</strong><br />
      Zero-admin HKCU right-click file unlocker &amp; forced delete (on-demand single-op UAC only for elevated handles), pure Win32 TCP/UDP port radar, multi-profile Hosts switcher (auto-backup + on-demand UAC), HKCU/HKLM <code>PATH</code> dead-link diagnostics &amp; Env Vault, and gentle user-space working-set memory trim.
    </td>
  </tr>
</table>

---

## Security Architecture & Verifiable Guards

Handling multi-platform AI accounts and local credentials demands verifiable engineering, not vague promises. Every defense in MoteHalo lives in auditable Go source code and public CI pipelines.

<img src="../assets/readme/06-engineered-restraint.png" alt="Engineered Restraint & Defense-in-Depth Security: Zero-Bloat Daemon, Default-Direct Anti-Risk, Opt-In Loopback Proxy Isolation, OS Keyring Vault, and SLSA CI" width="100%" />

```mermaid
flowchart LR
  subgraph LocalHost["Local Zero-Trust Boundary · Zero Telemetry · No Cloud Relay"]
    KR["OS Keyring (DPAPI / Keychain / Secret Service)"] -->|Seals 256-bit Master Key| Vault["AES-256-GCM Vault · SQLite WAL · HMAC Fingerprints"]
    Vault --> IPC["In-Process MyGo IPC & 127.0.0.1 + 256-bit Token"]
    IPC -->|Redacted · Zero Secrets| MCP["motehalo-cli / stdio MCP"]
    Vault -->|Pre-Switch / Pre-Proxy Encrypted Snapshot| Snap["Atomic Rollback · Files / Creds / Key-Level SQLite"]
    Vault -.->|Codex Opt-In · 127.0.0.1 Only · Risk Prompt| RevProxy["On-Demand CLIProxyAPI Whitelist Pool (Off by Default)"]
  end

  Vault -->|Default Direct · singleflight · 429 Backoff| Official["Official Platform APIs (Background Polling Off by Default)"]
  RevProxy -.->|Manual Whitelist Routing| Official
  Vault -->|gzip + PBKDF2-SHA256 + AES-256-GCM| Sync["WebDAV / Encrypted Backups + Zero-CDN HTML Decryptor"]
  CI["Public GitHub Actions Source Builds"] -->|SLSA OIDC + Ed25519 Verify| App["Local Install & In-Place Hot Updates"]
```

| Defense Dimension | Mechanism & Restraint Principle | Auditable Source Entry |
| :--- | :--- | :--- |
| **At-Rest Encrypted Vault** | Random 256-bit master key sealed by Windows DPAPI (CurrentUser + dedicated entropy), macOS Keychain, or Linux Secret Service; credentials stored as `AES-256-GCM` ciphertext in SQLite WAL with domain-separated 128-bit `HMAC-SHA256` fingerprints for zero-decrypt reconciliation. | [crypto.go](../../backend/internal/core/persistence/crypto.go) |
| **Default-Direct Anti-Risk & Opt-In Loopback Proxy** | Normal tracking stays direct to official endpoints with zero transparent traffic hijacking, zero telemetry, `singleflight` deduplication, `429` exponential backoff, and background polling off by default. Codex's optional loopback reverse-proxy pool (on-demand SHA-256 verified open-source `CLIProxyAPI`) stays off by default, binds strictly to `127.0.0.1`, routes only a manual whitelist after mandatory risk confirmation, and captures pre-change encrypted snapshots for instant rollback to direct mode. | [risk_guard.go](../../backend/internal/ai/hostenv/risk_guard.go) · [switch_safety.go](../../backend/internal/ai/automation/safety/switch_safety.go) · [revproxy/manager.go](../../backend/internal/feature/codex/revproxy/manager.go) |
| **Least Privilege & Loopback Isolation** | Desktop UI uses in-process native IPC; CLI/MCP binds strictly to `127.0.0.1` and validates a per-launch 256-bit random `SessionToken`; MCP never returns raw tokens; installs in user space with on-demand single-op UAC only for elevated handles or Hosts writes. | [server.go](../../backend/internal/app/desktopipc/server.go) · [mcp_server.go](../../backend/internal/cli/mcp/mcp_server.go) · [unlocker_action_windows.go](../../backend/internal/feature/systools/unlocker/unlocker_action_windows.go) |
| **Isolated Instances & Local Proxy Bridge** | Sticky device fingerprints are written strictly inside isolated instance `UserDataDir` folders (never touching host registries); the pure-Go local proxy bridge binds `127.0.0.1:<ephemeral>` for zero-plaintext-credential upstream HTTP/SOCKS5H forwarding and Fail-Closed exit country checks. | [apply.go](../../backend/internal/ai/fingerprint/apply.go) · [bridge.go](../../backend/internal/ai/proxy/bridge.go) |
| **E2EE Sync & Offline Escape Hatch** | WebDAV sync and local exports compress and encrypt via `gzip` + `PBKDF2-SHA256` + `AES-256-GCM` before leaving your machine while stripping machine-local paths, NIC names, and screen coordinates; ships a **zero-CDN single-file `.html` offline decryptor** powered by browser WebCrypto. | [archive.go](../../backend/internal/feature/webdav/archive.go) · [transfer/crypto.go](../../backend/internal/ai/transfer/crypto.go) · [decryptor.go](../../backend/internal/core/persistence/decryptor.go) |
| **Transparent Supply Chain & Signed Updates** | Cross-platform binaries are compiled from public source on GitHub Actions with `SHA256SUMS.txt` and **SLSA Build Provenance**; in-app hot updates enforce embedded **Ed25519 public-key verification** and reject any unsigned or tampered archive. | [release.yml](../../.github/workflows/release.yml) · [mygo_updater_bridge.go](../../backend/internal/desktophost/updater/mygo_updater_bridge.go) |

> [!NOTE]
> For the complete threat model, design boundaries (including Windows unsigned open-source build notes / [ADR-001](../architecture/adr/ADR-001-unsigned-windows-desktop.md)), self-audit checklist, and vulnerability reporting, see **[SECURITY.md](../SECURITY.md)**.

---

## Install & Verify

Download native binaries from [GitHub Releases](https://github.com/xdd666t/MoteHalo/releases):

| OS | Package Formats | Notes |
| :--- | :--- | :--- |
| **Windows 10 / 11** | `MoteHalo-Setup-*.exe` / `portable.zip` / Scoop | User-space install (`%LOCALAPPDATA%\Programs\MoteHalo`), UAC-free in-place updates |
| **macOS (Apple Silicon / Intel)** | `MoteHalo-*-darwin-*.dmg` / Homebrew Tap | Native Menu Bar presence & macOS Keychain integration |
| **Linux (amd64 / arm64)** | `.AppImage` / `.deb` / `.rpm` / `.tar.gz` | Secret Service keyring support & system tray switcher |

```powershell
# Windows (Scoop)
scoop bucket add motehalo https://github.com/xdd666t/scoop-bucket
scoop install motehalo

# macOS (Homebrew Tap)
brew install --cask xdd666t/tap/motehalo

# Verify build provenance directly against public GitHub Actions source
gh attestation verify MoteHalo-Setup-<version>.exe --repo xdd666t/MoteHalo
```

<details>
<summary><strong>Expand build-from-source &amp; architecture gate commands</strong></summary>

<br />

**Stack**: Pure Go Zero-CGO + MyGo native host + React 19 / TypeScript / Tailwind CSS / Zustand Vanilla / TanStack Query v5.

```powershell
go -C backend run ./cmd/motehalo-cli arch gen-contracts   # Sync Go → TS strongly-typed RPC & OperationTrace contracts
go -C backend run ./cmd/motehalo-cli arch check           # Enforce DAG layers, zero-platform-leak AST & line ratchet
go -C backend test -race -count=1 ./...               # Go race-detector test suite
pnpm --dir web install && pnpm --dir web typecheck && pnpm --dir web test && pnpm --dir web build
go -C backend run ./cmd/motehalo-cli windows build-exe    # Zero-CGO desktop package (also supports macos / linux)
```

</details>

---

<div align="center">
  <a href="https://xdd666t.github.io/MoteHalo/">Website</a> ·
  <a href="../SECURITY.md">Security</a> ·
  <a href="../CONTRIBUTING.md">Contributing</a> ·
  <a href="../changelog/CHANGELOG.md">Changelog</a> ·
  <a href="../../AGENTS.md">Architecture</a> ·
  <a href="../../LICENSE">MIT License</a> © 2026 xdd666t
</div>
