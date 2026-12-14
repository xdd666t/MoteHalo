# Mote — 本地高权限全能硬核工具箱协作规范

## 架构分层（单向 DAG，由 `mote-cli arch check` 自动阻断）
- Go 后端：`core/*` ← `ai/*` ← `feature/*` ← `app/{desktopipc, background}` ← `desktophost`
  - `core/` 严禁反向依赖 `ai/`、`feature/`、`app/`、`desktophost/`、`mygo`，且 `core/persistence` 严禁硬编码业务模块轨迹键；
  - `ai/` 为零平台硬编码的 AI 平台微内核（详见 [backend/internal/ai/ARCHITECTURE.md](./backend/internal/ai/ARCHITECTURE.md)），内部严格执行单向 DAG：`spi ← hostenv ← store ← {oauth, proxy, fingerprint, usage, platformkit} ← {instances, transfer, tray, automation} ← runtime`；微内核统一经 `spi.ResolveCapabilities(plug)` 读取聚合能力（严禁在 `ai/spi` 外散落 `.(spi.*Capable)` 运行时断言），严禁导入 `feature/*`、`app/*`、`desktophost/`、`mygo` 或 `os/exec`；
  - `feature/<id>/` 为完全自治的 1:1 垂直业务模块（含 15 大 AI 平台 `codex` / `antigravity` / `workbuddy` / `trae` / `qoder` / `kiro` / `cursor` / `copilot` / `windsurf` / `zed` / `grok` / `codebuddy` / `zcode` / `minimaxcode` / `t3code` 与 `systools` / `freebies` / `settings` / `webdav` / `updater`）：严禁引入 `github.com/egoist/mygo`、`desktophost`、`internal/app/*` 或受限的 `internal/ai/{store,runtime,instances,transfer,tray,automation}`（仅允许依赖 `internal/ai/{spi,hostenv,oauth,proxy,fingerprint,usage,platformkit}`），严禁横向互引，严禁绕过 `core/process` 直接调用 `os/exec`，单文件硬上限 `<= 600` 行；
  - **零平台泄露与单一清单真相源**：`config/platforms.manifest.json` 为 15 大 AI 平台与功能模块的单一清单真相源，`mote-cli arch check` 自动双向核验清单与注册点一致性，并扫描 `backend/internal/ai/**`、`backend/internal/feature/webdav/**`、`backend/internal/desktophost/**` 及 `web/packages/ai/**`、`web/packages/feature/ai-overview-ui/**`、`web/packages/domain/**` 杜绝硬编码具体 AI 平台名；新增 AI 平台只需新增 1 个后端包 + 1 个前端包 + 在 `config/platforms.manifest.json` 与前后端组合根登记（同步 `web/tsconfig.json` 与 `desktop-app/package.json`），共享核心与总览页 0 行改动；
  - `cli/` 拆分为 `cliutil ← {arch, usercmd, mcp, release}` 单向分层包；`core/contract` 提供泛型 `Handle[Req, Resp]` 与 `SchemaOf`，由 `arch gen-contracts` 自动生成 `contracts/schemas/<id>.openapi.json`（OpenAPI 3.1.0）及前端类型（`pnpm --dir web gen:openapi`）；
  - `app/desktopipc/` 严禁导入 `ai/*`、`feature/*` 或 `desktophost`；`app/background/` 严禁导入 `desktophost` 或 `mygo`；
  - `desktophost/`（含子包 `desktophost/taskbar`）为唯一 `mygo` 桌面壳入口，负责窗口卸载/唤醒、托盘、任务栏浮窗与系统原生桥接，严禁直接导入 `feature/*` 或 `ai/*`（托盘贡献、用量窗口与自动更新统一经 `core/contract` 倒置接口交互）。
- Web 前端：`core/*` ← `app/desktop-ipc` ← `domain` ← `ai/{sdk, usage, workbench}` ← (`app/shell`, `feature/*-ui`) ← `desktop-app`
  - `core/*` 严禁向上依赖 `app/*`、`domain`、`ai/*`、`feature/*-ui`、`desktop-app`；
  - `domain/` 严禁含 `.tsx`，严禁引入 `react` / `react-dom` / `fe-smart-dialog` / `sonner` / `@radix-ui/*` / `@tanstack/react-query`（允许无头 `zustand/vanilla`），严禁向上依赖，且严禁堆放单模块或具体 AI 平台私有 DTO；
  - 浮层与提示原语统一由 `@mote/core-design-system` 封装暴露（基于 Radix Primitives + `sonner` + `cva` + `tailwind-merge`），严禁全仓引入 `fe-smart-dialog`，严禁在 `@mote/core-design-system` 之外直接导入 `@radix-ui/*` 或 `sonner`；
  - `ai/{sdk, usage, workbench}` 为零平台硬编码的前端共享 AI 积木层（详见 [web/packages/ai/ARCHITECTURE.md](./web/packages/ai/ARCHITECTURE.md)），内部严格执行单向 DAG：`@mote/ai-sdk ← @mote/ai-usage ← @mote/ai-workbench`，严禁反向依赖 `feature/*-ui`、`app/shell`、`desktop-app`；非 AI 体系模块严禁导入 `@mote/ai-*`（`desktop-app` 组合根仅允许导入 `@mote/ai-sdk` 执行 `registerAIPlatformPlugins`）；
  - `app/shell` 严禁直接依赖 `feature/*-ui` 或 `desktop-app`，所有导航、图标、命令面板与拖拽投放路由均通过 `@mote/core-navigation` 的声明式 `FeatureManifest` 聚合；
  - `feature/*-ui`（含 `ai-overview-ui`、15 大自治 AI 平台包 `codex-ui` / `antigravity-ui` / `workbuddy-ui` / `trae-ui` / `qoder-ui` / `kiro-ui` / `cursor-ui` / `copilot-ui` / `windsurf-ui` / `zed-ui` / `grok-ui` / `codebuddy-ui` / `zcode-ui` / `minimaxcode-ui` / `t3code-ui` 与 `systools-ui` / `freebies-ui` / `settings-ui` / `updater-ui`）仅经各自 `index.ts` 暴露，严禁跨 `feature/*-ui` 直接导入，严禁反向依赖 `@mote/app-shell` / `@mote/desktop-app`，严禁深层穿透 `@mote/<pkg>/...` 或相对路径 `../` 越狱跨包，严禁私调其他业务模块的 RPC/事件；
  - Web 非测试单文件执行 **800 行硬上限 + `.arch-line-baseline.json` 存量只减不增（`delta <= 0`）真棘轮**；同时 `.arch-quality-baseline.json` 执行七维单调质量棘轮（Go 超长函数 `<=100` / Go 控制流最大嵌套 `<=4` 层 / Web 巨型组件 `<=400` / Web 超长函数与 Hook `<=150` / Web 控制流最大嵌套 `<=4` 层 / Web `as unknown as` 类型逃逸 / 单目录包体量 `<=12 文件且 <=3000 行`，Web 侧经 `web/scripts/check-ts-quality.mjs` 真实 TS Compiler AST 扫描且失败即阻断，同时严格零容忍 `as any`、`@ts-ignore/@ts-nocheck/@ts-expect-error`、`node:*` 渲染层导入与文件级运行时循环依赖 Tarjan SCC，报错自带 `[rule]` 与 `↳ 整改指引:` AI 修复环并支持 `--json`），支持 `mote-cli arch tighten-ratchet` 收紧、`mote-cli arch check-ratchet-monotonic --base <ref>` 反放水校验与只读热点体检 `mote-cli arch audit [--days 90] [--top 10] [--json]`；`mote-cli arch check` 强制校验幽灵依赖（`package.json` 声明）、Tailwind `content` 覆盖及全仓反敷衍测试门禁（Go `core/*, ai/*, feature/*, app/*, desktophost` 必须有真实断言单测，Web `core/*, domain, app/*, ai/*, feature/*-ui` 必须有断言单测且 `feature/*-ui` 含 `>= 2` 个真实 RTL `render()` + DOM 断言用例）；生态暗熵工具链（Go `backend/.golangci.yml` + Web `pnpm --dir web lint:knip` 硬阻断、`pnpm --dir web lint:duplication` 重复率体检）与本地 `.githooks/pre-push`（运行 `git config core.hooksPath .githooks` 启用）及 GitHub CI 完全同口径；
  - 标准 AI 平台前端模块优先通过 `@mote/ai-workbench` 的 `defineStandardPlatformFeature(...)` 声明式工厂生成路由、页面与 Manifest；状态与数据获取遵循混合分层：Go 后端推送快照与客户端交互态统一由 `@mote/core-foundation` 的分片 Zustand Vanilla Store（`createStore` + `useScopedStore` + `createScopedStoreContext`）闭环管理（禁止全局可变单例与 props 透传 `vm`/`viewModel`）；按需拉取/变更/事件失效经 `@mote/app-desktop-ipc` 的 `useRpcQuery` / `useRpcMutation` / `useRpcInvalidator` / `useBackendEventInvalidation`（TanStack Query v5）管理。

## 用户操作痕迹持久化、复现与跨机备份还原铁律（由 `mote-cli arch check` 自动阻断）
1. **凡用户操作痕迹必持久化（零纯内存交互态）**：所有用户可切换/配置的 Tab、子页、平台选中态、视图模式、筛选条件、搜索词、排序方式、展开/折叠态与偏好开关，**必须**通过 `OperationTrace`（Go 权威声明 + `arch gen-contracts` + `useTraceState`/`useTraceString`/`useTraceBool`）或领域 SQLite 表持久化落盘，**严禁**仅存 React `useState`、Go 内存字段或直接调用 `localStorage`/`sessionStorage`（仅 `core/persistence/src/index.ts` 与 `ai/usage/src/usagePrefs.ts` 写穿缓存豁免）；纯瞬态状态或安全敏感输入（密码、危险操作二次确认勾选）严禁持久化，命中巡检命名时必须显式标注 `// @ephemeral-state: <原因>`。
2. **本机私有项与跨机便携态严格分离**：凡涉及本机磁盘路径（`_dir`/`_path`/`_paths`/`_workdir`）、本机硬件网卡名（`AdapterName`）、本机屏幕坐标（`FloatX`/`FloatY`）的状态，**仅本机 SQLite 持久化与重启复现，严禁跨机同步**——`OperationTrace` 路径类键必须列入 `CoreNonPortableTraceKeys` 或模块 `NonPortableKeys`（由 `arch check` 强制校验），领域同步桥（AI / SysTools / Freebies）导出时必须剥离、导入时必须保留目标机本机值。
3. **三闭环交付标准（持久化 + 复现 + 备份还原）**：
   - 后端原生宿主态（如任务栏 AI 胶囊选中平台）变更必须双写 `OperationTrace`，在冷启动时自动回放，并在 `trace.writeBatch` / WebDAV 还原 / 本地备份还原后经 `applyTraceSideEffects` 即时联动生效；
   - WebDAV 还原必须同时保证 `merge`（增量合入）与 `replace`（覆盖重置便携键 + 广播 `replace: true` 清理前端幽灵动态键 + 保留本机私有键）两条路径完整闭环；
   - 废弃 `OperationTrace` 键随代码同步物理删除，不留历史兼容死壳（由 `arch check` 零僵尸键门禁强制拦截）。

## 多 AI 并行开发铁律（详见 [multi-ai-parallel-workflow.md](./docs/architecture/multi-ai-parallel-workflow.md)）
1. **一 AI 一模块 + 独立 Git Worktree**：每个并行 AI 认领唯一模块 ID（15 大 AI 平台 `codex` / `antigravity` / `workbuddy` / `trae` / `qoder` / `kiro` / `cursor` / `copilot` / `windsurf` / `zed` / `grok` / `codebuddy` / `zcode` / `minimaxcode` / `t3code` 以及 `ai-overview` / `ai-core` / `systools` / `freebies`），在独立分支/worktree 开发，仅编辑所属前后端包目录。
2. **定向生成契约（零共享冲突）**：新增/修改本模块 RPC、事件或 OperationTrace 键后，执行 `go -C backend run ./cmd/mote-cli arch gen-contracts --feature <id>`，仅更新本模块 `src/generated/` 文件，绝不触碰共享文件。
3. **强制作用域越界门禁**：交付前必须运行 `go -C backend run ./cmd/mote-cli arch test-feature <id>`（自动执行本模块 Go 竞态单测 + 前端单包单测 + `arch check --scope <id>` 越界阻断）。
4. **底座/壳层变更走独立 Platform 通道**：业务 AI 若发现确实需要修改 `core/*`、`app/*`、`desktophost/*` 或根配置，必须暂停当前任务并单独走 `--scope platform` 变更合入，严禁在业务分支夹带底座改动。

## 版本与 CHANGELOG 交付闭环
1. **`version.properties` 为已发版本唯一真相源**：严禁手工修改 `version.properties` / `mygo.config.ts` / `web/package.json` 版本号，严禁手算下一版本或手工新建 `CHANGELOG.md` 版本章节。
2. **日常改动必记闭环（待发版本累积，不提前跳号）**：每次完成实质性功能新增、缺陷修复、重构或配置变更交付前（常规单分支开发），**必须**按序执行：
   - `go -C backend run ./cmd/mote-cli changelog next-version`：查看下一个待发版本号（自动跳过含数字 `4` 的版本）；
   - `go -C backend run ./cmd/mote-cli changelog add "<条目1>" "<条目2>" ...`：向「下一个待发版本」章节追加一条或多条更新说明（支持重复调用累积或一次传多条，**不递增 `version.properties`**，超 10 节自动归档旧版本至 `docs/changelog/`）；
   - `go -C backend run ./cmd/mote-cli changelog check`：校验 `CHANGELOG.md` 顶部版本（允许为当前版本或下一个待发版本）、标题唯一、严格降序、章节非空、副版本文件同步及 10 节上限。
3. **面向用户的写法规范**：`CHANGELOG.md` 会直接展示在应用内更新弹窗与 GitHub Release 中——必须使用中文并按变化点拆分为简洁短句（推荐 `新增：...` / `优化：...` / `修复：...`，每条 1 句话、聚焦用户可感知的能力与体验变化）；**严禁**把多处功能挤成一整段长文，**严禁**写入源码文件路径、内部类名或长篇根因分析（技术细节留给 commit message 或设计文档）。
4. **正式发版封版**：双击 `docs/installer/a_publish_cloud_release.bat`（或执行 `go -C backend run ./cmd/mote-cli release ship --bump`）触发云端三端发版时，自动将待发章节内累积的全部条目随目标版本一并封版、推送标签并由 GitHub Actions 完成全平台构建发布；若通过 GitHub Actions 手动发版（`workflow_dispatch`），提交前先执行 `go -C backend run ./cmd/mote-cli changelog bump` 完成封版推进。
5. **多 AI 并行例外**：处于独立模块 worktree（`--scope <id>`）开发时，因根共享文件受越界门禁拦截，分支内不触碰 `CHANGELOG.md`，统一在合入 `main` 时补录。
6. **完成条件**：仅当目标行为、回归测试、适用门禁与 `CHANGELOG` 校验全部真实通过后，才可宣布任务完成。

## 验证命令
```powershell
# 单模块快速隔离闭环（推荐多 AI 并行日常使用）
go -C backend run ./cmd/mote-cli arch gen-contracts --feature <id>
go -C backend run ./cmd/mote-cli arch test-feature <id>

# 全仓集成与发版验证
git config core.hooksPath .githooks   # 首次克隆启用本地防劣化 pre-push 门禁
go -C backend run ./cmd/mote-cli arch gen-contracts
go -C backend run ./cmd/mote-cli arch check
go -C backend run ./cmd/mote-cli arch check-ratchet-monotonic --base origin/main
go -C backend run ./cmd/mote-cli arch audit --days 90 --top 10
(cd backend && golangci-lint run ./...)
go -C backend run ./cmd/mote-cli changelog check
go -C backend test -race -count=1 ./...
pnpm --dir web typecheck
pnpm --dir web lint:knip
pnpm --dir web lint:duplication
pnpm --dir web test
pnpm --dir web build
go -C backend run ./cmd/mote-cli windows build-exe
```
