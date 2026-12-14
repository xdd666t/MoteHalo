---
name: mote-change-delivery
description: 统一 Mote 仓库改动的调查、实现、验证和交付闭环，覆盖当前分支、脏工作树保护、架构边界门禁、测试与 CHANGELOG 自动记录。用于创建、修改、删除、重构或修复仓库内任何代码、脚本、构建配置、资源或活动文档。
---

# Mote 变更交付闭环

## 开工

1. 读取仓根 `AGENTS.md` 与 `README.md`，明确单向 DAG 分层边界与多 AI 并行作用域规则。
2. 保持当前分支，未经明确要求不创建或切换分支、worktree。
3. 执行 `git status --short --branch` 检查脏工作树；将用户既有未提交改动视为资产，禁止覆盖、回退或顺手格式化无关文件。
4. 先确认现有实现、测试、真实消费者与契约，再确定最小闭环改动范围。

## 实现

1. 修复缺陷先补可复现的回归测试；结构调整先锁定外部行为与依赖边界。
2. 只修改完成目标所需文件；单仓可控重构一次性迁净调用点并删除废弃转发壳与死代码。
3. 改动任一模块的 RPC、SSE 事件或 OperationTrace 键后，按范围执行 `go -C backend run ./cmd/mote-cli arch gen-contracts [--feature <id>]` 同步前端强类型契约。
4. 新增任何用户可切换的 Tab、筛选、排序、视图、展开态或宿主偏好时，必须走 `OperationTrace`（或领域 SQLite 表）闭环覆盖「持久化 + 重启复现 + WebDAV/本地备份还原」，严禁裸 `useState` 或野 `localStorage`/`sessionStorage`；本机路径/网卡/坐标项必须标为非便携并在同步桥中剥离；废弃键同步物理删除。

## 验证

在最后一次编辑后按风险实跑验证：

1. 单模块隔离改动：`go -C backend run ./cmd/mote-cli arch test-feature <id>`
2. 全仓 / Platform 改动：
   - 涉及拆解超长函数、巨型组件或超限目录时，先执行 `go -C backend run ./cmd/mote-cli arch tighten-ratchet` 将减下来的存量债焊死进基线（严禁手动调大基线阈值或新增豁免）
   - `go -C backend run ./cmd/mote-cli arch check`
   - `go -C backend run ./cmd/mote-cli arch check-ratchet-monotonic --base origin/main`
   - `golangci-lint run ./...`（在 `backend/` 目录下）
   - `go -C backend test -race -count=1 ./...`
   - `pnpm --dir web typecheck`
   - `pnpm --dir web lint:knip`
   - `pnpm --dir web test`
   - 涉及 UI / 打包时：`pnpm --dir web build` 及必要端到端自检
3. 确认工作树无残留临时构建产物或无关改动。

## CHANGELOG 与完成条件

1. 常规单分支完成实质性功能、修复、重构或配置改动后，**必须**执行：
   - `go -C backend run ./cmd/mote-cli changelog next-version`（查看目标待发版本，禁止手算）
   - `go -C backend run ./cmd/mote-cli changelog add "<条目1>" "<条目2>" ...`（向待发版本章节追加一条或多条更新说明，**不递增 `version.properties`**，超 10 节自动归档至 `docs/changelog/`）
   - `go -C backend run ./cmd/mote-cli changelog check`（校验一致性与结构）
2. 发版封版：本地双击 `docs/installer/a_publish_cloud_release.bat`（或执行 `go -C backend run ./cmd/mote-cli release ship --bump`）触发云端三端发版，或执行 `go -C backend run ./cmd/mote-cli changelog bump` 时，统一推进 `version.properties` / `mygo.config.ts` / `web/package.json` 并完整保留待发章节内累积的全部条目。
3. 多 AI 并行 `--scope <id>` 隔离 worktree 分支受作用域越界门禁保护，不触碰根 `CHANGELOG.md`，在合入 `main` 时统一补录。
4. 更新日志面向最终用户展示，必须用中文按功能点拆分为简洁短句（推荐 `新增：...` / `优化：...` / `修复：...`，每条 1 句话），禁止把多项改动揉成一段长文，禁止写入源码路径或内部实现细节。
5. 仅当目标行为、测试、门禁与 `CHANGELOG` 校验全部真实通过后才宣布完成；如遇环境阻断，据实列明已验证项与未验证项。
