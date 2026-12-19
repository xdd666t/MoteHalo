# ADR-001: Windows 桌面产物按未签名交付与 Ed25519 自更新验签

- 状态：Accepted
- 决策范围：Windows 桌面端可执行文件（`MoteHalo.exe`）、Inno Setup 安装包（`MoteHalo-Setup-<version>.exe`）、MyGo 应用内自更新归档（`MoteHalo-<version>-windows-amd64.tar.gz`）

## 背景

MoteHalo 作为开源本地桌面工具箱，需要保持零外部证书依赖的可复现本地打包与发布流程。项目当前未购买商业代码签名证书、PFX 或时间戳服务，强行耦合 Authenticode 签名会破坏本地一键构建体验。

## 决策

1. **Windows 桌面产物保持未签名交付**：`MoteHalo.exe` 与 `MoteHalo-Setup-<version>.exe` 不依赖 `signtool.exe`、PFX 或证书库。
2. **应用内自动更新由 Ed25519 强签名校验保护**：所有热更新归档均在发布时由开发机本地私钥对归档 SHA-256 摘要执行 Ed25519 签名；客户端内置公钥由 `mygo.Updater` 强制验证，任何未签名或篡改文件均会被直接拒绝且不覆盖安装目录。
3. **安装包按当前用户目录安装**：默认安装路径为 `%LOCALAPPDATA%\Programs\MoteHalo`（`PrivilegesRequired=lowest`），确保普通用户无需 UAC 提权即可完成 MyGo 原地热替换升级。
4. **公开透明 CI 构建与 SLSA Build Provenance**：所有正式 Release 产物默认经 `.github/workflows/release.yml` 在 GitHub 托管 `windows-latest` Runner 编译，并由 `actions/attest-build-provenance`（Sigstore OIDC）签发构建来源证明与 `SHA256SUMS.txt`；用户可通过 `gh attestation verify` 独立验证安装包与 `MoteHalo.exe` 确由公开源码在公开流水线中产出，弥补未购置商业 Authenticode 证书时的来源信任缺口。

## 说明边界

如果 Windows“智能应用控制”或 SmartScreen 对未签名首次安装弹出提示，由用户在系统确认后放行；MoteHalo 不修改任何系统安全策略。
