# Frontend AI Shared Layer (`web/packages/ai`)

## 核心设计原则：可组合积木 + 显式插件注册 + 零平台泄露

本目录提供与具体 AI 平台解耦的 3 个轻量共享包，严格执行单向 DAG 并受 `motehalo-cli arch check` 零平台泄露静态门禁物理约束：

```text
@motehalo/ai-sdk  (类型镜像 + OpenAPI 契约类型 + AIPlatformClientPlugin 注册表 + 分片作用域化 AIStore + 筛选/格式化/Hooks)
  └─► @motehalo/ai-usage  (PlatformUsageStrip + PlatformUsageView + 独立用量窗口 + 插件扩展 Tab 槽位)
        └─► @motehalo/ai-workbench  (Header/Filter/Batch/Grid/Panels/Dialogs + StandardPlatformWorkbench + defineStandardPlatformFeature + AIRuntimeProvider)
```

## 平台前端自治规范

- 每个侧边栏 Tab 独占 1 个自治功能包：`web/packages/feature/ai-overview-ui` 与 15 大自治 AI 平台包 `web/packages/feature/<id>-ui`。
- 平台包通过 `AIPlatformClientPlugin<TPayload, TQuota, TSettings>` 声明图标、专属卡片、首位扩展卡（`renderLeadingGridCard`）、更多菜单扩展（`renderMoreMenuExtra`）、任务栏浮窗首位入口（`renderPopoverLeadingEntry`）、详情扩展、导入向导、自动守护与用量扩展 Tab（如平台专属积分账本等视图）。
- 轻型标准平台包直接通过 `defineStandardPlatformFeature(...)` 声明式生成路由、Page 与侧边栏 Manifest，消除重复页面样板；复杂平台包可经 `renderCustomPage` 注入专属宿主或自由拼装 `@motehalo/ai-workbench` 中的细粒度积木。
- 新增 AI 平台时只需新建 `web/packages/feature/<id>-ui/`（附带真实 RTL `render()` + DOM 断言单测），在单一清单 `config/platforms.manifest.json` 登记 `<id>`，并在 `web/packages/desktop-app/src/featureRegistry.ts`、`web/tsconfig.json`、`web/packages/desktop-app/package.json` 追加 1 行注册（`vite.config.ts` 已自动扫描所有 `@motehalo/*` 工作区别名），`@motehalo/ai-*` 与 `ai-overview-ui` 0 行改动。
