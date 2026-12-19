# Contributing to MoteHalo

感谢你关注并愿意参与 **MoteHalo** 的共建！在提交 Issue 或 Pull Request 前，请先花 1 分钟浏览以下约定。

## 开发环境要求

- **Go**：与 [`backend/go.mod`](../backend/go.mod) 中声明的工具链版本一致（零 CGO 编译发行包，本地跑 `-race` 竞态测试需具备 C 编译器如 MinGW / Clang / GCC）
- **Node.js**：22+
- **pnpm**：12.x（详见 [`web/package.json`](../web/package.json) `packageManager`）

## 架构边界与开发规范

仓库采用严格的**单向 DAG 分层 + 零平台硬编码 SPI 微内核**架构，完整规则请参阅 [`AGENTS.md`](../AGENTS.md)。

- 新增或调整后端 RPC、SSE 事件或 `OperationTrace` 键后，必须执行契约同步：
  ```bash
  go -C backend run ./cmd/motehalo-cli arch gen-contracts
  pnpm --dir web gen:openapi
  ```
- 面向最终用户的实质性改动请使用内置脚本记录更新说明（不要手改版本号）：
  ```bash
  go -C backend run ./cmd/motehalo-cli changelog add "修复：..."
  go -C backend run ./cmd/motehalo-cli changelog check
  ```

## 提交前必跑门禁

```bash
# 1. 全仓架构边界、循环依赖、质量硬门禁与契约校验
go -C backend run ./cmd/motehalo-cli arch check

# 2. Go 静态检查与竞态单测
(cd backend && golangci-lint run ./...)
go -C backend test -race -count=1 ./...

# 3. Web 类型检查、死代码扫描、单测与生产构建
pnpm --dir web install --frozen-lockfile
pnpm --dir web typecheck
pnpm --dir web lint:knip
pnpm --dir web test
pnpm --dir web build
```

## 安全漏洞披露

如发现凭据存储、本地 IPC、更新验签或权限隔离相关安全问题，请遵循 [`SECURITY.md`](./SECURITY.md) 中的私密反馈流程，勿直接公开提交 Issue。
