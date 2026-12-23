# Security Policy & Architecture

> 本文档说明 MoteHalo 的本地零信任安全模型、可审计源码索引、设计边界（含 Windows 开源未签名说明）以及安全漏洞反馈方式。

---

## 核心安全原则

1. **零云端中转、默认直连、零遥测**：MoteHalo 全部逻辑仅在你的本机运行，不架设第三方云端中转服务器，不做透明流量劫持，不采集或回传用户行为遥测；常规算额与切号默认直连官方接口，仅在用户于 Codex 平台显式确认风险后，才按需在本机回环（`127.0.0.1`）启动受管反代池。
2. **凭据默认密文、内存最小暴露**：本机敏感凭据采用 OS 原生密钥环 + `AES-256-GCM` 双重保护；面向 AI Agent 的 `stdio MCP` 接口仅返回脱敏摘要，永不输出明文 Token 或密钥。
3. **默认克制、风险显式确认**：后台定时刷新与全池巡检默认关闭；切号写盘前自动留存加密快照；高权限系统操作（写 Hosts / 解除高权文件句柄）绝不常驻提权，仅按需单次 UAC。
4. **供应链公开可验证**：发行包全部经 GitHub Actions 从公开源码编译，提供 `SHA256SUMS.txt`、SLSA Build Provenance 与应用内 Ed25519 热更新强制验签。

---

## 纵深防御与源码审计索引

所有安全机制均落在仓内公开 Go 源码与 CI 流水线中，你可以直接按以下入口逐文件审计：

### 1. 本机静态加密金库（At-Rest Vault）
- **实现源码**：[backend/internal/core/persistence/crypto.go](../backend/internal/core/persistence/crypto.go)
- **密钥封装**：首次初始化生成随机 256-bit 主密钥，并由操作系统原生凭据库密封：
  - **Windows**：DPAPI（`CurrentUser` + 应用独立熵 `motehalo:secret-vault:v1`）
  - **macOS**：系统 Keychain
  - **Linux**：Secret Service（`libsecret`；仅在无桌面密钥环环境或显式设置 `MOTEHALO_DISABLE_OS_KEYRING=1` 时降级为 `0600` 权限文件）
- **静态加密与零解密对账**：OAuth Token、API Key 等敏感字段经 `AES-256-GCM`（`enc:v1:`）密文存入本机 SQLite WAL；高频对账使用与加密密钥域分离的 128-bit `HMAC-SHA256` 指纹，避免不必要的明文解密。

### 2. 本机通信隔离与最小权限（IPC / MCP / Least Privilege）
- **实现源码**：
  - [backend/internal/desktophost/native_bridge.go](../backend/internal/desktophost/native_bridge.go)
  - [backend/internal/app/desktopipc/server.go](../backend/internal/app/desktopipc/server.go)
  - [backend/internal/app/desktopipc/client.go](../backend/internal/app/desktopipc/client.go)
  - [backend/internal/cli/mcp/mcp_server.go](../backend/internal/cli/mcp/mcp_server.go)
  - [backend/internal/feature/systools/unlocker/unlocker_action_windows.go](../backend/internal/feature/systools/unlocker/unlocker_action_windows.go)
- **通信边界**：
  - 桌面端 UI 与 Go 核心通过 MyGo 进程内 IPC 交互，不对外暴露公网监听端口。
  - `motehalo-cli` 与本机 `stdio MCP` 连接后台守护进程时，客户端严格校验目标地址仅允许本机回环（`127.0.0.1` / `::1` / `localhost`），并校验每次启动随机生成的 256-bit `SessionToken`（常量时间比对 `subtle.ConstantTimeCompare`）。
  - MCP 工具严格执行脱敏输出策略，只向 AI Agent 暴露状态与配额摘要，严禁透出原始凭证。
- **权限收敛**：
  - Windows 安装包默认安装至当前用户目录 `%LOCALAPPDATA%\Programs\MoteHalo`（`PrivilegesRequired=lowest`），日常运行与原地热更新均不需要管理员权限。
  - 右键菜单注册在 `HKCU`、端口透视基于纯 Win32 `GetExtendedTcpTable`、内存工作集整理仅作用于普通用户态非系统进程。
  - 仅在用户显式修改系统 Hosts 或解锁高权限系统句柄时，才按需触发单次 UAC 提权（`--elevated-unlocker-op`）并在完成后立即退出。

### 3. 防风控、多开隔离与切号原子回滚（Anti-Risk & Isolation）
- **实现源码**：
  - [backend/internal/ai/hostenv/risk_guard.go](../backend/internal/ai/hostenv/risk_guard.go)
  - [backend/internal/ai/automation/safety/switch_safety.go](../backend/internal/ai/automation/safety/switch_safety.go)
  - [backend/internal/ai/fingerprint/apply.go](../backend/internal/ai/fingerprint/apply.go)
  - [backend/internal/ai/proxy/bridge.go](../backend/internal/ai/proxy/bridge.go)
  - [backend/internal/feature/codex/revproxy/manager.go](../backend/internal/feature/codex/revproxy/manager.go)
  - [backend/internal/feature/codex/revproxy/engine.go](../backend/internal/feature/codex/revproxy/engine.go)
  - [backend/internal/feature/codex/revproxy/meter/observer.go](../backend/internal/feature/codex/revproxy/meter/observer.go)
- **防风控护栏**：
  - 常规使用默认直连官方并采用本地只读日志外推或保守混合策略，**默认关闭活跃账号后台定时刷新与全池后台巡检**；开启高频远端策略前弹出明确风险警告。
  - 统一经 `singleflight` 合并重复请求并由 `RiskGuardState` 强制执行平台级/账号级 `429` 指数退避。
  - 主动清理依赖高风险非公开内部接口的平台集成，优先保障用户账号安全。
- **可选本机反代隔离（Codex Opt-In Loopback Reverse Proxy）**：
  - 默认关闭且不内置第三方闭源中转；开源子进程引擎 `CLIProxyAPI`（`router-for-me/CLIProxyAPI`）仅在用户主动触发时从官方 GitHub Releases 按需下载，执行 `SHA-256` 校验与安全路径解压，亦支持指定本地自定义二进制路径。
  - 严格限定本机回环 `127.0.0.1` 监听，禁用远端访问与控制面板（`allow-remote: false`、`disable-control-panel: true`）；本地访问密钥与管理密钥均经 `AES-256-GCM` 密文落盘并以常量时间比对校验。
  - 仅使用用户手动勾选的**白名单号池**，绝不自动收编全部账号；每次启动前强制弹出包含限流、降智、封号与本机配置改写说明的风险告知及免责确认窗；启用前自动留存加密快照，停止反代或切回任意普通单号时自动恢复官方直连配置。
- **多开与代理隔离**：
  - 粘性设备指纹仅写入受管实例的独立 `UserDataDir`，绝不篡改宿主操作系统注册表或全局配置。
  - 内置纯 Go 本地代理桥仅监听 `127.0.0.1:<ephemeral>`，透明注入上游 HTTP/HTTPS Basic 或 SOCKS5/SOCKS5H 鉴权，避免明文代理密码暴露在子进程命令行中，并支持 Fail-Closed 出口国家预检。
- **切号保险**：
  - 每次覆盖目标客户端凭据前，`SwitchSafety` 同步捕获目标文件、系统凭据与键级 SQLite 条目并以 `AES-256-GCM` 异步加密归档，切号异常时支持一键原子回滚。

### 4. 端到端加密备份与离线逃生舱（E2EE Sync & Offline Decryptor）
- **实现源码**：
  - [backend/internal/feature/webdav/archive.go](../backend/internal/feature/webdav/archive.go)
  - [backend/internal/ai/transfer/crypto.go](../backend/internal/ai/transfer/crypto.go)
  - [backend/internal/core/persistence/decryptor.go](../backend/internal/core/persistence/decryptor.go)
- **端到端加密**：WebDAV 云端同步归档与本地加密导出均先经 `gzip` 压缩，再由用户主密码通过 `PBKDF2-SHA256`（≥ 200,000 次迭代）派生 256-bit 密钥并执行 `AES-256-GCM` 认证加密；云端存储方与网络链路均无法读取明文。
- **本机私有态剥离**：本机磁盘路径、硬件网卡名、悬浮窗屏幕坐标等非便携项由架构门禁强制标记为非便携，导出/同步时自动剥离、跨机恢复时保留目标机本机值。
- **零依赖逃生舱**：支持将加密信封导出为**零 CDN 单文件 `.html` 离线解密器**，完全依赖浏览器原生 WebCrypto 在 `file://` 下脱机解密，确保任何情况下都不被软件锁定。

### 5. 供应链透明与更新防篡改（Supply Chain & Updater）
- **实现源码**：
  - [.github/workflows/release.yml](../.github/workflows/release.yml)
  - [backend/internal/desktophost/updater/mygo_updater_bridge.go](../backend/internal/desktophost/updater/mygo_updater_bridge.go)
  - [docs/architecture/updater-release-pipeline.md](./architecture/updater-release-pipeline.md)
- **公开构建与溯源**：所有正式 Release 产物均由 GitHub Actions 托管环境从公开源码交叉编译，并附带 `SHA256SUMS.txt` 与 Sigstore OIDC 签发的 **SLSA Build Provenance**。
- **热更新强验签**：应用内自动更新内置 Ed25519 公钥校验归档签名，任何未签名、签名不匹配或被篡改的归档均会被直接拒绝；在 macOS `AppTranslocation` 临时隔离卷、Linux `AppImage` 或系统只读包管理目录下自动禁用原地覆盖升级。

---

## 透明边界与威胁模型（Threat Model & Boundaries）

### Windows 未签名交付说明（SmartScreen / ADR-001）

详见架构决策记录 [ADR-001-unsigned-windows-desktop.md](./architecture/adr/ADR-001-unsigned-windows-desktop.md)：

- MoteHalo 作为开源本地工具，目前未购置商业 Windows Authenticode 代码签名证书，因此首次运行 `MoteHalo-Setup-*.exe` 时，Windows SmartScreen 可能弹出「未知发布者」提示。
- MoteHalo **绝不会**修改系统安全策略或绕过 SmartScreen；作为替代，所有正式产物均提供公开 CI 源码构建溯源（SLSA Provenance）与应用内 Ed25519 更新验签，用户安装前可独立验真。

### 防护范围与非目标边界

| 威胁场景 | MoteHalo 是否防护 | 说明 |
| :--- | :---: | :--- |
| 本机数据库文件被单独拷走（跨用户/跨机） | **防护** | 主密钥由 OS 密钥环绑定当前用户封装，SQLite 内凭据为 `AES-256-GCM` 密文 |
| WebDAV 托管服务商泄露或中间人窃听备份 | **防护** | 备份出本机前已完成 `PBKDF2-SHA256 + AES-256-GCM` 端到端加密 |
| 更新源被劫持或下载产物遭篡改 | **防护** | SLSA 构建溯源 + `SHA256SUMS.txt` + 客户端内置 Ed25519 强制验签 |
| AI Agent 通过 MCP 套取明文账号密钥 | **防护** | MCP 工具层强制脱敏，永不返回任何原始 Token / API Key |
| 常规使用下后台刷接口导致账号触发 `429` 或风控 | **防护** | 默认直连无透明劫持、默认关闭后台轮询、`singleflight` + 指数退避 |
| 用户主动开启 Codex 本机反代导致上游限流、降智或封号 | **风险共知（显式确认）** | 反代聚合属非官方直连行为；MoteHalo 通过默认关闭、仅限 `127.0.0.1`、手动白名单、强制免责确认与一键恢复直连防止误触，上游风控后果由用户自行承担 |
| 同操作系统用户态已被恶意木马/内核级 Rootkit 控制 | **不在边界内** | 任何本地桌面软件都无法抵御已获同级用户态或内核态控制权的恶意进程 |
| 用户为加密导出/WebDAV 设置极弱主密码 | **不在边界内** | 请为跨机同步与备份设置高熵独立主密码 |

---

## 自主校验命令

```powershell
# 1. 验证安装包确由本仓库公开 GitHub Actions 流水线编译（SLSA Build Provenance）
gh attestation verify MoteHalo-Setup-<version>.exe --repo xdd666t/MoteHalo

# 2. 核对发行文件 SHA-256 摘要（对比 Release 中的 SHA256SUMS.txt）
Get-FileHash MoteHalo-Setup-<version>.exe -Algorithm SHA256

# 3. 本地源码级架构边界与竞态安全自检
go -C backend run ./cmd/motehalo-cli arch check
go -C backend test -race -count=1 ./...
```

---

## 漏洞披露与响应（Reporting a Vulnerability）

如果你在 MoteHalo 中发现任何安全漏洞（如凭据泄露风险、本地 IPC 绕过、加密实现缺陷、越权提权路径或供应链问题）：

1. **请勿在公开 Issue 中直接贴出可利用细节或敏感 PoC**。
2. 请优先通过 GitHub 仓库的 **[Private Security Advisories](https://github.com/xdd666t/MoteHalo/security/advisories/new)** 私密提交报告，附带复现步骤、受影响版本与潜在影响说明。
3. 对于一般性的安全加固建议或文档改进，欢迎直接提交公开 Issue 或 Pull Request。
