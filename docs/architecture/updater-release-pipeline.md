# MoteHalo Windows 一键打包、发布与免 Token 自更新说明

## 1. 核心架构设计

MoteHalo 为公开 GitHub 仓库（`xdd666t/MoteHalo`），桌面端自动更新完全基于 `github.com/egoist/mygo` 原生更新引擎（`mygo.Updater`）结合 MoteHalo 自绘 React 更新弹窗实现：

- **客户端零 GitHub Token**：`MoteHalo.exe` 直接经公开 HTTPS 访问 `https://github.com/xdd666t/MoteHalo/releases/latest/download/update-windows-amd64.json`，自动走 Windows 系统代理（`mygo/netproxy`）；若用户在「设置 → 托盘与源」配置了下载镜像前缀，则优先尝试镜像并在失败时自动回退至 GitHub 官方源。
- **Ed25519 防篡改验签**：构建时通过 `-ldflags` 将 `mygo.config.ts` 中的 `updates.publicKey` 与公开清单地址注入 `MoteHalo.exe`；即使经过第三方镜像下载，任何字节篡改均会被 `mygo.Updater` 直接拦截。
- **支持 `forceUpdate` 强制更新**：清单 `update-windows-amd64.json` 同步携带 `forceUpdate` 字段（源自 `version.properties` 或 `--force-update` 参数），客户端自绘弹窗据此控制是否锁定关闭/跳过按钮。

## 2. 首次初始化签名密钥（只需一次）

```powershell
go -C backend run ./cmd/motehalo-cli release keygen
```

- 公钥自动回写至仓根 `mygo.config.ts`（随代码提交）。
- 私钥保存在 `config/update-keys/mygo-update.key`（已被 `.gitignore` 忽略，**严禁提交到公开仓库**，请立即离线备份至密码管理器；也可通过环境变量 `MYGO_UPDATER_PRIVATE_KEY` 提供）。

## 3. GitHub Actions 公开透明构建与发布（推荐默认通道）

仓库已内置两条公开流水线，让用户在安装会接触 OAuth Token 的桌面端前能够独立验证二进制来源：

- **持续集成（`.github/workflows/ci.yml`）**：每次向 `main` 推送或提交 PR 自动在 `ubuntu-24.04` 并行执行 `arch check`、`changelog check`、前端 `typecheck` / `test` / `vite build`，再分发共享 `web/dist` 至 Windows / macOS / Linux 三端执行 Go `-race`、原生打包与 `--smoke-verify`（封版提交自动跳过以避免与 `release.yml` 双跑）。
- **原子化三端透明发版（`.github/workflows/release.yml`）**：采用 **Linux 交叉编译中枢 + 极薄原生打包端 + Draft 原子转正**三浪架构：
  - **Wave 1（T=0 全并行）**：`prepare`（校验版本/标签并创建或复用 Draft Release）、`build-web`（并行 `typecheck` / `test` / `vite build`）、`cross-compile-hub`（单台高速 Ubuntu 并发交叉编译全部 5 目标×2 零 CGO 二进制及 `.syso`/`.icns`）、`gate-go-linux`（架构/日志门禁 + 全量 Go `-race`）、`gate-go-windows`（100% 覆盖全部 `//go:build windows` 包的原生 DPAPI/Win32 `-race`）；
  - **Wave 2（极薄原生打包端，零 Go SDK / 零 Node）**：Windows（DPAPI `--smoke-verify` + 并行 ISCC/便携 ZIP/签名更新包）、macOS（`arm64`+`amd64` 组装/`codesign`/`hdiutil` DMG/原生 `--smoke-verify`/签名更新包）、Linux（单机双架构并行 `.deb`/`.rpm`/`.AppImage`/签名更新包），三端各自签发 SLSA Provenance 并并发上传至 Draft Release，同时输出轻量 SHA-256 JSON 元数据；
  - **Wave 3（零 220MB 下载原子转正）**：全部门禁与三端打包齐备后，汇总轻量元数据校验 14 份制品齐全，生成最终合并版 `SHA256SUMS.txt` 与真实哈希 `motehalo.rb`，对最终 `SHA256SUMS.txt` 签发 SLSA Provenance，最后上传清单与 5 份 `update-*.json` 并原子切换 Draft 为正式 Release（零 404 窗口、零残缺发布）。

### 首次在仓库启用 CI 发版（只需一次）

1. 在 GitHub 仓库进入 **Settings → Secrets and variables → Actions → New repository secret**。
2. 新建名为 `MYGO_UPDATER_PRIVATE_KEY` 的 Secret，值填本机 `config/update-keys/mygo-update.key` 中的单行 Base64 Ed25519 私钥（可选配 `APPLE_SIGN_IDENTITY` / `APPLE_NOTARY_PROFILE` 以启用 macOS Apple 公证）。
3. 日常三端发版流程（任选其一）：
   - **一键封版并云端原子发布三端包（推荐，约 3 秒触发）**：先通过 `motehalo-cli changelog add` 累积条目并提交代码，再执行 `docs/installer/a_publish_cloud_release.bat --bump --watch`（兼容 `-Bump`；也可直接运行 `go -C backend run ./cmd/motehalo-cli release ship --bump --watch`），本地自动完成预检、封版提交并以 `git push --atomic` 原子推送分支与标签触发云端三端发版。
   - **云端 Dry-Run 演练**：执行 `docs/installer/a_publish_cloud_release.bat --dry-run --watch`（不发布线上 Release，完整验证三端打包、签名与 14 份制品校验汇总）。
   - **标准 Git Tag 触发**：
     ```powershell
     # 1. 日常开发向待发版本累积面向用户的更新说明（不提前递增版本号）
     go -C backend run ./cmd/motehalo-cli changelog add "新增：某项用户可见能力" "修复：某项交互异常"

     # 2. 封版推进版本号（自动同步 version.properties / mygo.config.ts / web/package.json）
     go -C backend run ./cmd/motehalo-cli changelog bump

     # 3. 提交并原子推送分支与对应 v<version> 标签即可自动触发三端原子发布
     git commit -am "chore(release): bump version to v<version>"
     git tag v<version>
     git push --atomic origin main refs/tags/v<version>
     ```
4. 用户侧验签命令：
   ```powershell
   gh attestation verify MoteHalo-Setup-<version>.exe --repo xdd666t/MoteHalo
   ```

## 4. 本地构建与应急发布通道

### 一键打本地测试安装包
双击 `docs/installer/a_build_desktop.bat`，或命令行执行：
```powershell
go -C backend run ./cmd/motehalo-cli windows build-installer
```
输出：
- `dist/installer/MoteHalo-Setup-<version>.exe`
- `docs/installer/MoteHalo_setup_<version>.exe`（已被 `.gitignore` 忽略，方便直接双击安装测试，不会污染公开 Git 仓库）

### 云端全平台原子发布（推荐）
双击 `docs/installer/a_publish_cloud_release.bat`（默认不递增版本；需封版递增时传入 `-Bump`），或命令行执行：
```powershell
# 封版递增版本并原子推送分支与标签，触发 GitHub Actions 三端构建发布
go -C backend run ./cmd/motehalo-cli release ship --bump

# 命令行应急回退（仅在无法使用 GitHub Actions 时）
go -C backend run ./cmd/motehalo-cli release publish-release --dry-run
go -C backend run ./cmd/motehalo-cli release publish-release --bump-version
```

发布上传顺序严格为：`MoteHalo-Setup-<version>.exe` → `MoteHalo-<version>-windows-amd64.tar.gz` → `SHA256SUMS.txt` → `update-windows-amd64.json`（清单最后上传，避免运行中的客户端拉取到尚未传完的归档）。

> 发布者本机上传 GitHub Release 所需的写权限凭据按以下顺序自动解析：`--token` → `GITHUB_TOKEN` / `GH_TOKEN` / `MOTEHALO_GITHUB_TOKEN` → `local.properties`（已 gitignore）→ `gh auth token` → `git credential fill`。该凭据仅在开发机发布时使用，绝不进入客户端产物。
