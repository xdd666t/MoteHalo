## 变更说明 / Summary

<!-- 用 1～3 句话说明本次改动解决的问题或新增的能力 -->

## 关联 Issue / Related Issues

Closes #

## 提交前自检 / Pre-Merge Checklist

- [ ] 已运行架构与质量门禁：`go -C backend run ./cmd/motehalo-cli arch check`
- [ ] 已通过后端静态检查与竞态单测：`golangci-lint run ./...` 与 `go -C backend test -race -count=1 ./...`
- [ ] 已通过前端类型、死代码与单测：`pnpm --dir web typecheck && pnpm --dir web lint:knip && pnpm --dir web test`
- [ ] 涉及 RPC / SSE / OperationTrace 契约时已执行 `go -C backend run ./cmd/motehalo-cli arch gen-contracts`
- [ ] 实质性用户可见改动已通过 `go -C backend run ./cmd/motehalo-cli changelog add "..."` 补录并经 `changelog check` 校验
- [ ] 已确认不包含任何真实账号 Token、密钥或私密截图
