# MoteHalo 多 AI 并行功能模块开发协作规范

## 1. 模块所有权矩阵（与 `backend/internal/cli/arch/arch_scope_check.go` 一致）

每个独立业务模块由**严格一一对应的前后端双包**构成，分配给不同 AI 并行开发时物理零重叠：

| 角色 / Scope | 独占后端路径 | 独占前端路径 | RPC / Trace 前缀 |
| --- | --- | --- | --- |
| `<ai-platform>`（15 平台之一：`codex` / `antigravity` / `workbuddy` / `trae` / `qoder` / `kiro` / `cursor` / `copilot` / `windsurf` / `zed` / `grok` / `codebuddy` / `zcode` / `minimaxcode` / `t3code`） | `backend/internal/feature/<id>/` | `web/packages/feature/<id>-ui/` | `ai.*` + `<id>.*` / `<id>.*` |
| `ai-overview` | — | `web/packages/feature/ai-overview-ui/` | `ai.*` |
| `ai-core` | `backend/internal/ai/`（详见 [backend/internal/ai/ARCHITECTURE.md](../../backend/internal/ai/ARCHITECTURE.md)） | `web/packages/ai/`（详见 [web/packages/ai/ARCHITECTURE.md](../../web/packages/ai/ARCHITECTURE.md)） | `ai.*` / `ai.*` |
| `systools` | `backend/internal/feature/systools/` | `web/packages/feature/systools-ui/` | `systools.*` / `systools.*` |
| `freebies` | `backend/internal/feature/freebies/` | `web/packages/feature/freebies-ui/` | `freebies.*` / `freebies.*` |
| `platform` | `backend/internal/{core,app,desktophost,cli}/`、`backend/internal/feature/{settings,webdav,updater}/`、`backend/cmd/` | `web/packages/{core,app,domain,desktop-app}/`、`web/packages/feature/{settings,updater}-ui/`、`web/src/` | `host.*` / `trace.*` / `diagnostics.*` / `settings.*` / `updater.*` / `webdav.*` |

## 2. 推荐并行开发流程（Git Worktree）

假设同时派出 3 个 AI 分别开发 `codex`、`t3code`、`systools`：

```powershell
# 为每个 AI 创建独立 worktree 与分支，物理隔离磁盘工作区
git worktree add ../motehalo-wt-codex    -b feat/codex-work
git worktree add ../motehalo-wt-t3code   -b feat/t3code-work
git worktree add ../motehalo-wt-systools -b feat/systools-work
```

每个 AI 在自己的 worktree 内只需遵循 4 步闭环：

1. **后端新增或修改 RPC / Event / Trace**：
   - 仅改 `backend/internal/feature/<id>/`（AI 平台通常在 `plugin.go` 的 `Contract()` / `RegisterRPC()`；`systools` / `freebies` 在 `rpc_module.go`）。
2. **定向同步前端强类型契约（不碰任何共享文件）**：
   ```powershell
   go -C backend run ./cmd/motehalo-cli arch gen-contracts --feature <id>
   ```
   仅更新 `web/packages/feature/<id>-ui/src/generated/rpcContract.ts` 与 `traceKeys.ts`（`ai-core` 对应 `web/packages/ai/sdk/src/generated/`）。
3. **前端开发页面、卡片、弹窗、命令面板项与真实 DOM 单测**：
   - 仅改 `web/packages/feature/<id>-ui/`（路由/图标/命令全在 `src/manifest.tsx`，DTO 在包内 `types.ts`，单测放在 `src/__tests__/`）。
4. **交付前执行单模块隔离验收（含物理越界拦截）**：
   ```powershell
   go -C backend run ./cmd/motehalo-cli arch test-feature <id>
   # 若需连同当前分支相对 main 的全部历史提交一起做越界审查：
   go -C backend run ./cmd/motehalo-cli arch check --scope <id> --base main
   ```

## 3. 新增全新 AI 平台或独立业务模块（Onboarding Checklist）

仅在**首次引入一个全新的顶层模块 `<new>`** 时，由 `platform` 角色完成一次性挂接，之后该模块即可完全独立交付给专属 AI 自治迭代：

1. **后端**：创建 `backend/internal/feature/<new>/`（AI 平台实现 `spi.PlatformPlugin` 及可选能力接口，非 AI 模块暴露 `Contract()` 与 `RegisterRPC()`），在 `backend/internal/app/background/feature_contracts.go`（及非 AI 模块的 `runtime_graph.go`）追加注册，并在单一清单 `config/platforms.manifest.json` 登记 `<new>`（`arch` 门禁自动读取，零硬编码白名单）。
2. **前端**：创建 `web/packages/feature/<new>-ui/`（含 `package.json`、`tsconfig.json`、`src/manifest.tsx`、`src/index.ts` 与 `src/__tests__/`），在 `web/packages/desktop-app/src/featureRegistry.ts`、`web/packages/desktop-app/package.json`、`web/tsconfig.json` 追加注册（`web/vite.config.ts` 自动扫描所有 `@motehalo/*` 包）。
3. 运行 `go -C backend run ./cmd/motehalo-cli arch gen-contracts && go -C backend run ./cmd/motehalo-cli arch check` 确认零漂移与零越界。
