<div align="center">

<p><strong>简体中文</strong> · <a href="./docs/i18n/README_EN.md">English</a> · <a href="https://xdd666t.github.io/MoteHalo/">项目主页</a> · <a href="./docs/SECURITY.md">安全架构与审计</a> · <a href="https://github.com/xdd666t/MoteHalo/discussions">社区讨论</a></p>

<img src="./docs/assets/readme/01-hero-cockpit.png" alt="MoteHalo — 把主流 AI 编程平台额度原生融合进系统状态栏" width="100%" />

<br /><br />

# MoteHalo

**把主流 AI 编程平台额度原生融合进系统状态栏：抬眼看额、即时切换满血号、默认直连本地实时算账、纯 Go 零 CGO 轻量常驻。**

<p>
  <a href="https://github.com/xdd666t/MoteHalo/releases"><img src="https://img.shields.io/github/v/release/xdd666t/MoteHalo?style=flat-square&color=2563EB&label=Release" alt="Latest Release" /></a>
  <a href="https://github.com/xdd666t/MoteHalo/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/xdd666t/MoteHalo/ci.yml?style=flat-square&label=CI" alt="CI" /></a>
  <img src="https://img.shields.io/badge/OS-Windows%20%7C%20macOS%20%7C%20Linux-0EA5E9?style=flat-square" alt="Windows macOS Linux" />
  <img src="https://img.shields.io/badge/Core-Go%20Zero--CGO-10B981?style=flat-square" alt="Go Zero-CGO" />
  <a href="#安全架构与可审计防线"><img src="https://img.shields.io/badge/Vault-OS%20Keyring%20%2B%20AES--256--GCM-8B5CF6?style=flat-square" alt="OS Keyring + AES-256-GCM" /></a>
  <a href="./docs/SECURITY.md"><img src="https://img.shields.io/badge/Supply%20Chain-SLSA%20%2B%20Ed25519-0F766E?style=flat-square" alt="SLSA Provenance + Ed25519" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/xdd666t/MoteHalo?style=flat-square&color=475569&label=License" alt="MIT License" /></a>
</p>

<p>
  <a href="#状态栏原生融合">状态栏秒切</a> ·
  <a href="#本地只读算额与防风控策略">本地算额引擎</a> ·
  <a href="#主流-ai-平台与工具链联动">AI 平台生态</a> ·
  <a href="#羊毛雷达与零管理员系统底座">羊毛雷达 &amp; 系统底座</a> ·
  <a href="#安全架构与可审计防线"><strong>安全架构</strong></a> ·
  <a href="#安装与验证">安装与验签</a>
</p>

</div>

---

## 核心一览

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>状态栏原生融合</strong><br />
      把实时网速、CPU/内存与 AI <code>5h / 7d</code> 额度嵌入系统状态栏，不切出编辑器即可完成状态监控与满血备号切换。
    </td>
    <td width="50%" valign="top">
      <strong>本地只读算额与防风控</strong><br />
      常规场景默认直连官方、不劫持流量，只读本机对话与日志即可外推真实消费；后台轮询默认关闭，亦为 Codex 提供按需启用的本机回环多号反代池（强制风控确认）。
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>全生态自治纳管与隔离多开</strong><br />
      零平台硬编码 SPI 微内核统一纳管主流 AI 编程工具，支持跨平台自动识别导入、独立目录多开、粘性指纹、工具链同步与本机零凭据 MCP。
    </td>
    <td width="50%" valign="top">
      <strong>纵深本地安全与可审计构建</strong><br />
      OS 原生密钥环密封主密钥 + <code>AES-256-GCM</code> 落盘、切号前加密快照原子回滚、E2EE 备份与离线 HTML 解密器、SLSA 溯源 + Ed25519 更新验签。
    </td>
  </tr>
</table>

---

## 状态栏原生融合

写代码不用切出编辑器，实时网速、CPU/内存与当前 AI 活跃窗口额度直接融合在系统状态栏中。

<img src="./docs/assets/readme/02-taskbar-fusion.png" alt="Windows 任务栏原生融合、macOS 菜单栏与 Linux 托盘浮窗" width="100%" />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>跨平台原生常驻</strong><br />
      Windows 10/11 无闪烁 Win32 原生任务栏胶囊（抗系统更新失效）、macOS 菜单栏实时仪表、Linux 托盘摘要与悬浮切号卡。
    </td>
    <td width="50%" valign="top">
      <strong>原生即时浮窗</strong><br />
      点网速开<strong>网络雷达</strong>（实时波形 / 代理与 TUN 透视 / 端口速杀），点 CPU 开<strong>性能进程</strong>，点 AI 额度<strong>零白屏弹出快捷切号</strong>并智能推荐满血备号。
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>滚轮快切与现场复现</strong><br />
      状态栏滚轮直切已接入的 AI 平台并自动持久化复现，重启或跨机还原后保持一致视图状态。
    </td>
    <td width="50%" valign="top">
      <strong>克制驻留与隐私保护</strong><br />
      支持一键邮箱隐私打码、全屏应用自动避让；关闭主窗口后自动卸载前台渲染层，仅留纯 Go 守护与状态栏静默运行。
    </td>
  </tr>
</table>

---

## 本地只读算额与防风控策略

常规场景默认直连官方接口、不做透明流量劫持、不靠高频轮询硬撞 `429`——通过只读本机对话与日志记录实现实时外推，并由低频远端权威快照硬矫正；若确有多号聚合需求，可在 Codex 平台显式确认风险后按需开启本机回环反代。

<img src="./docs/assets/readme/03-local-quota-engine.png" alt="本地只读实时算额、缓存省钱透视与跨端断层校准引擎" width="100%" />

- **平台级独立刷新与默认零轮询**：每个 AI 平台独立配置「本地 / 混合 / 远端优先」计算策略、计价口径与调度参数；**活跃账号定时刷新与全池后台巡检默认关闭**，用户主动开启高频远端策略前弹出明确风险确认。
- **本地实时外推 + 远端硬矫正**：静默扫描本机日志推演 `5h / 7d` 余量，跨过重置点自动续算并设安全封底；远端刷新到达即无条件硬矫正，阻断估算漂移。
- **跨端断层隔离（RemoteGap）**：自动拆解「本机实测 vs 他机断层」消费，以双窗跌幅比（`Δ5h / Δ7d`）交叉校验，防止并发他机消费污染本地 EWMA 预算记忆。
- **独立原生用量分析窗**：呈现全年活动热力图、分模型健康时间线、TTFT/TPS 性能分布、Prompt 缓存命中率与缓存实省金额，并针对短时缓存骤降发出异常告警。

---

## 主流 AI 平台与工具链联动

基于零平台硬编码 SPI 微内核构建，持续以插件化方式扩展主流 AI 编程工具；账号纳管、切号联动、多开隔离与自动化调度全链路统一。

<img src="./docs/assets/readme/04-platforms-ecosystem.png" alt="主流 AI 编程平台生态与隔离多开工作区" width="100%" />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>零配置智能导入与高效管理</strong><br />
      粘贴任意平台的 Token、账号 JSON 或 MoteHalo 加密授权文本即可<strong>跨平台自动识别</strong>，加密文本就地展开主密码解密一步入库；导入后仅刷新新增账号，并配常驻搜索、多选批处理、分组标签、回收站与切号历史回滚。
    </td>
    <td width="50%" valign="top">
      <strong>多开深度隔离与粘性指纹</strong><br />
      每个实例拥有独立 <code>UserDataDir</code>，粘性设备指纹仅写入实例隔离目录（绝不篡改宿主注册表）；内置纯 Go 回环转发代理桥，透明支持 HTTP/HTTPS/SOCKS5H 鉴权与 Fail-Closed 出口国家门禁。
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>工具链同步与智能守护</strong><br />
      切号自动同步至 <strong>OpenCode V2 / OpenClaw / Hermes / VS Code / JetBrains / CLI</strong>；AutoGuard 严守远端权威快照低额自动接棒，支持定时唤醒与休眠补执行。
    </td>
    <td width="50%" valign="top">
      <strong>用户态 CLI 与本机零凭据 MCP</strong><br />
      内置 <code>motehalo-cli</code> 与零依赖 <code>stdio MCP</code> 服务，AI Agent 可直接查询脱敏配额与触发安全切号，<strong>全程永不向 Agent 暴露任何 Token 或密钥</strong>。
    </td>
  </tr>
</table>

<details>
<summary><strong>展开查看主流 AI 平台支持明细（持续插件化扩展）</strong></summary>

<br />

| 平台 | 接入方式 | 额度监控维度 | 专项能力 |
| :--- | :--- | :--- | :--- |
| **Antigravity** | OAuth / 本机捕获 / `agy` CLI | Gemini & Claude `5h / Weekly`、`5X / 20X ULTRA` | 默认纯本地策略、多账号共享用量索引、`agy` CLI 一键安装、IDE & Desktop 双目标 |
| **Codex** | ChatGPT OAuth / API Key | `5h / 7d` 窗口、订阅有效期与可重置次数 | 本地实时外推、可选本机反代多号池（按需托管开源 `CLIProxyAPI`，手动白名单聚合、聚合 `5h/7d` 余量与实时请求日志，启动前强制风控确认）、GPT-6 系列计价、批量降智检测（测智）、重置发放/到期追踪、一键唤醒、同步 OpenCode / OpenClaw / Hermes |
| **Cursor** | OAuth / 本机捕获 | 订阅周期、Auto / API 配额与钱包 | 云端账单回退本地归档、独立 Profile 隔离多开 |
| **GitHub Copilot** | Device Flow / 本机捕获 | Premium Interactions / Chat / Completions | VS Code SecretStorage 加密写入、同步 OpenCode / OpenClaw / Hermes |
| **Windsurf** | Devin Auth / 令牌 / 本机捕获 | Plan / Prompt / Flex Credits | 兼容 Devin Auth 新协议与旧版令牌、加密切号与多开 |
| **Kiro** | AWS Social / IdC | Prompt Credits 余额与刷新周期 | 专属 Kiro Credits 账本与消耗流水追踪 |
| **Zed** | RSA-2048 OAuth / 系统凭据库 | Spend / 请求限额与套餐状态 | 原生读写 OS 凭据库、无损切号 |
| **Grok CLI** | xAI OIDC / API Key / 本机捕获 | 账单周期剩余与产品维度配额 | 支持第三方 OpenAI 兼容端点、`GROK_HOME` 多开、同步 OpenCode / OpenClaw |
| **WorkBuddy** | 本机捕获 / 凭据同步 | 国内版 & 国际版个人/企业积分 | 双区严格隔离、字段级加密回写、保留会话上下文、CN 每日协议签到 |
| **Trae** | OAuth / 本机捕获 | 套餐窗口与剩余配额 | 区分国内 / 国际 / SOLO / SOLO CN 变体、会话保留、CN 每日签到 |
| **Qoder** | OAuth / 本机捕获 | 国内 / 国际双渠道配额 | 严格渠道隔离、IDE 与终端 CLI 联动、CN 活动签到、多开初始化 |
| **CodeBuddy** | OAuth / 微信扫码 / 本机捕获 | 国内/国际分类资源包与临期提醒 | 切号联动 CLI / VS Code / JetBrains、终端跟随钩子、CN 每日签到 |
| **ZCode** | 内置无痕 OAuth / API Key | BigModel（国内）& Z.ai（国际）余额与 MCP | 兼容 `enc:v1/v2` AES-256-GCM 凭据加密、环境变量多开 |
| **MiniMax Code** | PKCE 设备码 / 本机捕获 | 国内（CN）& 国际（EN）套餐与积分包 | `auth.json` + `auth-state.json` 代次同步切号、每日自动签到 |
| **T3 Code** | Clerk 会话导入 / 本机捕获 | 本地只读用量快照 | Codex / Antigravity Provider 一键绑定、独立隔离多开 |

</details>

<details>
<summary><strong>展开查看 <code>motehalo-cli</code> 与本机 <code>stdio MCP</code> 快速参考</strong></summary>

<br />

```powershell
# 诊断本机守护进程连通性与运行环境
motehalo-cli doctor

# 查询已注册平台、脱敏账号列表、实时配额与执行安全切号
motehalo-cli account platforms
motehalo-cli account list --platform codex
motehalo-cli account quota --platform codex --account <id>
motehalo-cli account switch --platform codex --account <id>

# 启动零依赖本机 stdio MCP 服务（也可在设置页一键复制客户端 JSON 配置）
motehalo-cli mcp
```

MCP 暴露 `check_connection`、`list_platforms`、`list_accounts`、`get_quota`、`switch_account` 等工具：所有读接口仅返回脱敏摘要（零凭据），写切号强制经过本机守护进程快照备份与细粒度并发锁保护。

</details>

---

## 羊毛雷达与零管理员系统底座

把高频实用能力做成轻量化原生工作台，默认收纳于工具箱按需固定，不打扰主线体验。

<img src="./docs/assets/readme/05-freebies-and-systools.png" alt="羊毛雷达原生协议签到与零管理员系统工具工作台" width="100%" />

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>羊毛雷达（Freebies Radar）</strong><br />
      原生协议自动签到、全网 AI 免费额度情报聚合、一键「领并存 Key」入本地加密保险箱，支持智能密钥探测与单条目代理策略配置。
    </td>
    <td width="50%" valign="top">
      <strong>系统底座（SysTools）</strong><br />
      零管理员 HKCU 右键文件解除占用与强删（仅高权句柄按需单次 UAC）、纯 Win32 TCP/UDP 端口透视、多方案 Hosts 切换（自动备份 + 按需 UAC）、HKCU/HKLM <code>PATH</code> 死链诊断与环境保险箱、普通用户态内存工作集温和整理。
    </td>
  </tr>
</table>

---

## 安全架构与可审计防线

管理多平台 AI 账号与本地凭据，安全不能只靠口号。MoteHalo 的全部核心安全机制均落在纯 Go 源码与公开 CI 流水线中，每一环均可逐文件核验。

<img src="./docs/assets/readme/06-engineered-restraint.png" alt="MoteHalo 工程克制与纵深安全架构：轻量驻留、默认直连防风控、可选本机反代隔离、OS 密钥环加密与 SLSA 透明构建" width="100%" />

```mermaid
flowchart LR
  subgraph LocalHost["本机零信任边界 · 零遥测 · 零云端中转"]
    KR["OS 原生密钥环 (DPAPI / Keychain / Secret Service)"] -->|密封 256-bit 主密钥| Vault["AES-256-GCM 密文金库 · SQLite WAL · HMAC 指纹"]
    Vault --> IPC["进程内 MyGo IPC & 127.0.0.1 + 256-bit Token"]
    IPC -->|严格脱敏 · 零凭据| MCP["motehalo-cli / stdio MCP"]
    Vault -->|切号 / 反代前加密快照| Snap["原子回滚保险 · 文件 / 凭据 / 键级 SQLite"]
    Vault -.->|Codex 可选 · 仅 127.0.0.1 · 风险确认| RevProxy["按需 CLIProxyAPI 白名单反代池 (默认关闭)"]
  end

  Vault -->|默认直连 · singleflight · 429 退避| Official["各平台官方接口 (默认关闭后台轮询)"]
  RevProxy -.->|手动白名单转发| Official
  Vault -->|gzip + PBKDF2-SHA256 + AES-256-GCM| Sync["WebDAV / 本地加密备份 + 零 CDN HTML 解密器"]
  CI["GitHub Actions 公开源码编译"] -->|SLSA OIDC + Ed25519 验签| App["本机安装与原地热更新"]
```

| 防线维度 | 实现机制与克制原则 | 可审计源码入口 |
| :--- | :--- | :--- |
| **本地静态加密金库** | 随机 256-bit 主密钥由 Windows DPAPI（CurrentUser + 独立熵）/ macOS Keychain / Linux Secret Service 密封；敏感凭据 `AES-256-GCM` 密文落盘 SQLite WAL，高频对账采用域分离 128-bit `HMAC-SHA256` 指纹零解密比对。 | [crypto.go](./backend/internal/core/persistence/crypto.go) |
| **默认直连防风控与可选本机反代** | 常规算额与切号默认直连官方、零透明流量劫持、零遥测，全链路 `singleflight` 防重与 `429` 指数退避，后台轮询默认关闭；Codex 可选本机反代池（按需下载校验开源 `CLIProxyAPI`）默认关闭且严格绑定 `127.0.0.1`、仅用手动白名单并强制风险免责确认；切号与开关反代前均留存加密快照，支持一键原子回滚与恢复官方直连。 | [risk_guard.go](./backend/internal/ai/hostenv/risk_guard.go) · [switch_safety.go](./backend/internal/ai/automation/safety/switch_safety.go) · [revproxy/manager.go](./backend/internal/feature/codex/revproxy/manager.go) |
| **最小权限与本机通信隔离** | 桌面端采用进程内原生 IPC；CLI / MCP 通信严格限定 `127.0.0.1` 回环并校验每次启动生成的 256-bit 随机 `SessionToken`；MCP 永不透出明文凭据；安装包以普通用户态运行，仅高权文件解锁或改 Hosts 时按需单次 UAC。 | [server.go](./backend/internal/app/desktopipc/server.go) · [mcp_server.go](./backend/internal/cli/mcp/mcp_server.go) · [unlocker_action_windows.go](./backend/internal/feature/systools/unlocker/unlocker_action_windows.go) |
| **多开隔离与本地代理桥** | 设备指纹仅写入实例独立 `UserDataDir`，绝不篡改宿主注册表；本地代理桥绑定 `127.0.0.1:<ephemeral>`，以零明文凭据注入方式透明转发至上游 HTTP / SOCKS5H 代理，并支持 Fail-Closed 出口国家门禁。 | [apply.go](./backend/internal/ai/fingerprint/apply.go) · [bridge.go](./backend/internal/ai/proxy/bridge.go) |
| **端到端加密备份与离线逃生舱** | WebDAV 云端同步与本地导出均在出本机前执行 `gzip` + `PBKDF2-SHA256` + `AES-256-GCM` 加密，并自动剥离本机路径、网卡名与屏幕坐标；内置**零 CDN 单文件 `.html` 离线解密器**（纯浏览器 WebCrypto），摆脱软件绑定。 | [archive.go](./backend/internal/feature/webdav/archive.go) · [transfer/crypto.go](./backend/internal/ai/transfer/crypto.go) · [decryptor.go](./backend/internal/core/persistence/decryptor.go) |
| **透明供应链与更新防篡改** | 跨平台发行包全部由 GitHub Actions 公开源码编译，附带 `SHA256SUMS.txt` 与 **SLSA Build Provenance** 溯源证明；应用内热更新内置 **Ed25519 公钥强制验签**，拒绝任何未签名或被篡改的归档。 | [release.yml](./.github/workflows/release.yml) · [mygo_updater_bridge.go](./backend/internal/desktophost/updater/mygo_updater_bridge.go) |

> [!NOTE]
> 完整的威胁模型、设计边界（含 Windows 开源未签名产物的 SmartScreen 提示说明与 [ADR-001](./docs/architecture/adr/ADR-001-unsigned-windows-desktop.md)）、安全审计自检步骤与漏洞披露渠道，请查阅独立安全文档 **[SECURITY.md](./docs/SECURITY.md)**。

---

## 安装与验证

前往 [GitHub Releases](https://github.com/xdd666t/MoteHalo/releases) 获取各平台原生安装包：

| 平台 | 发行格式 | 备注 |
| :--- | :--- | :--- |
| **Windows 10 / 11** | `MoteHalo-Setup-*.exe` / `portable.zip` / Scoop | 默认用户态安装至 `%LOCALAPPDATA%\Programs\MoteHalo`，免 UAC 支持原地热更 |
| **macOS (Apple Silicon / Intel)** | `MoteHalo-*-darwin-*.dmg` / Homebrew Tap | 原生菜单栏常驻与 macOS Keychain 集成 |
| **Linux (amd64 / arm64)** | `.AppImage` / `.deb` / `.rpm` / `.tar.gz` | 支持 Secret Service 密钥环与系统托盘浮窗 |

```powershell
# Windows 一键安装（Scoop）
scoop bucket add motehalo https://github.com/xdd666t/scoop-bucket
scoop install motehalo

# macOS 一键安装（Homebrew Tap）
brew install --cask xdd666t/tap/motehalo

# 安装前一键验明 GitHub Actions 公开源码构建来源（SLSA Build Provenance）
gh attestation verify MoteHalo-Setup-<version>.exe --repo xdd666t/MoteHalo
```

<details>
<summary><strong>展开查看本地源码构建与全仓架构门禁命令</strong></summary>

<br />

**技术栈**：Pure Go Zero-CGO + MyGo 原生桌面壳 + React 19 / TypeScript / Tailwind CSS / Zustand Vanilla / TanStack Query v5。

```powershell
go -C backend run ./cmd/motehalo-cli arch gen-contracts   # 同步 Go → TS 强类型 RPC / OperationTrace 契约
go -C backend run ./cmd/motehalo-cli arch check           # 单向 DAG、零平台硬编码 AST、零豁免质量硬门禁与测试门禁
go -C backend test -race -count=1 ./...               # Go 竞态单测
pnpm --dir web install && pnpm --dir web typecheck && pnpm --dir web test && pnpm --dir web build
go -C backend run ./cmd/motehalo-cli windows build-exe    # 零 CGO 打包桌面端（亦支持 macos / linux 子命令）
```

</details>

---

<div align="center">
  <a href="https://xdd666t.github.io/MoteHalo/">项目主页</a> ·
  <a href="./docs/SECURITY.md">安全文档</a> ·
  <a href="./docs/CONTRIBUTING.md">参与贡献</a> ·
  <a href="./docs/changelog/CHANGELOG.md">更新日志</a> ·
  <a href="./AGENTS.md">架构与协作规范</a> ·
  <a href="./LICENSE">MIT License</a> © 2026 xdd666t
</div>
