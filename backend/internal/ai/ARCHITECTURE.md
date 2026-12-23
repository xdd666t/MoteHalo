# Backend AI Microkernel (`backend/internal/ai`)

## 核心设计原则：微内核 SPI + 严格开闭原则（OCP）

本目录是**零平台硬编码**的 AI 账号管理微内核，受 `motehalo-cli arch check` 的 Go AST 零平台泄露门禁物理约束：严禁出现任何具体 AI 平台名称或平台特判分支。

## 子包单向 DAG

```text
spi
 └─► hostenv
      └─► store  (21 张规范化 ai_* SQLite 表，凭据 AES-256-GCM 封装，零旧表兼容包袱)
           ├─► oauth
           ├─► proxy
           ├─► fingerprint
           ├─► usage
           ├─► platformkit (跨平台共享辅助：通用加密包导出/归一化/切号辅助)
           ├─► instances   (依赖 proxy, fingerprint)
           ├─► transfer    (motehalo.ai.bundle.v2 加密导入导出、本地备份与 WebDAV 同步)
           ├─► tray        (托盘菜单与任务栏浮窗贡献)
           ├─► automation  (定时刷新、自动切号、错峰签到、唤醒调度；依赖 usage)
           └─► runtime     (组合所有通用服务，注册 ai.* 公共 RPC + 各插件专属 RPC)
```

## 可选能力 SPI（`internal/ai/spi`）与聚合能力门面

每个独立 AI 平台包位于 `backend/internal/feature/<id>/`（当前已内置 15 个自治 AI 平台包），必须实现核心 `spi.PlatformPlugin`（经 `spi.RuntimeServices` 注入 `Store` / `Host` / `OAuth` / `Proxy` / `SwitchSafety` / `Events` / 零耦合跨平台只读 `Peers` 目录），并按需实现以下可选能力接口（或通过 `spi.CapabilitiesProvider` 一次性返回 `spi.PlatformCapabilities`）。

> **门禁约定**：`backend/internal/ai/*` 微内核各子包统一经 `spi.ResolveCapabilities(plug)` 读取能力分面，严禁在 `ai/spi` 之外散落 `plug.(spi.*Capable)` 运行时类型断言（由 `motehalo-cli arch check` 自动阻断）。

- **认证与签到**：
  - `spi.OAuthCapable`：浏览器 OAuth / Device Flow 登录与回调处理
  - `spi.TokenKeepaliveCapable`：接入后台静默 OAuth 令牌保活（TokenKeeper）
  - `spi.CheckinCapable`：每日签到、批量签到与定时自动签到
- **多开实例与进程探测**：
  - `spi.InstanceCapable`：独立 Profile 目录初始化、启动预检、启动参数构造与写回校验
  - `spi.InstanceProcessCapable`：声明客户端进程镜像名，供微内核执行多开实例存活探测
- **用量、计费与实时外推**：
  - `spi.UsageCapable`：本地/云端用量事件扫描、价目表、汇总统计、积分账本与智能刷新遥测
  - `spi.UsageCycleCapable`：提供活跃账号当前的真实配额重置周期
  - `spi.UsageModelGroupCapable`：将模型 ID 归类为模型池分组，供明细筛选
  - `spi.UsageRecoveryCapable`：冷启动本地用量探针、历史归属重建与预算校准重建
  - `spi.UsageCalibrationCapable`：跨机加密备份/同步纯数值预算校准记忆
  - `spi.PricingRefreshCapable` / `spi.PricingModelResolver`：在线刷新模型价目表与专属模型计费键映射
  - `spi.LiveQuotaCapable` / `spi.LiveQuotaVerifyCapable`：本地实时配额外推、智能刷新判定、重置到期核验与低额预检
  - `spi.LocalActivityWatchCapable` / `spi.LivePreGuardSignalCapable`：OS 内核目录活动监听与精细化预检信号
- **自动化、刷新过滤与任务栏**：
  - `spi.AutoGuardCapable` / `spi.AutoGuardInspectCapable`：低额告警、自动接棒策略评估与只读候选评估视图
  - `spi.CandidatePrewarmCapable` / `spi.TaskResumeCapable`：黄区备用号预热与切号后中断任务续跑
  - `spi.WakeupCapable`：定时保活唤醒请求
  - `spi.RefreshFilterCapable` / `spi.RefreshPacingCapable`：控制账号自动刷新参与策略、并发上限与随机抖动间隔
  - `spi.TaskbarQuotaCapable`：定制任务栏悬浮配额胶囊的主/次指标与告警状态
- **配置、跨机迁移与专属 RPC**：
  - `spi.SettingsCapable` / `spi.SettingsSyncSanitizer`：平台配置默认值、归一化与跨机同步剥离本机路径
  - `spi.TransferCapable`：通用加密包（`motehalo.ai.bundle.v2`）导入认领与脱敏导出
  - `spi.CockpitImportCapable` / `spi.CockpitExportCapable`：兼容第三方 Cockpit 导入别名/分组键与导出条目
  - `spi.CustomRPCCapable`：声明 `<platform>.*` 专属 RPC / OperationTrace 契约与注册处理函数
  - `spi.PluginLifecycleCapable`：挂接微内核后台启动与优雅关停钩子，管理平台自有受管后台能力生命周期

## 如何新增 AI 平台（0 改动共享核心）

1. 新建 `backend/internal/feature/<id>/` 实现 `spi.PlatformPlugin` 及所需可选能力接口（附带真实断言的 `*_test.go` 单测；通用导入导出样板可复用 `internal/ai/platformkit`）。
2. 在单一清单 `config/platforms.manifest.json` 登记 `<id>`，并在唯一后端组合根 `backend/internal/app/background/feature_contracts.go` 的 `defaultAIPlugins()` 中追加 1 行实例化。
3. 运行 `go -C backend run ./cmd/motehalo-cli arch gen-contracts --feature <id>` 与 `go -C backend run ./cmd/motehalo-cli arch test-feature <id>`。
