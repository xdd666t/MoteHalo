import { registerI18nNamespace } from "@motehalo/core-i18n";

export const zedZhCN = {
  manifest: {
    description: "Zed 原生 RSA 回环 OAuth 登录、Token Spend / Edit Predictions 监控与系统凭据无缝切号",
  },
  plugin: {
    shortHint: "RSA OAuth / 系统凭据",
    localImportDesc:
      "直接读取系统凭据库（Windows 凭据管理器 / macOS Keychain / Linux 密钥环）中 Zed 凭据（zed:url=https://zed.dev），导入并同步当前 Token Spend 与 Edit Predictions。",
    tokenImportPlaceholder: "粘贴 user_id:access_token（每行一条）或 Cockpit Zed 导出 JSON",
    oauthButtonLabel: "Zed 原生 OAuth 授权登录",
    isolationHint:
      "Zed 客户端固定读取操作系统凭据库（zed:url=https://zed.dev），MoteHalo 切号前会自动留存凭据快照并支持一键回滚。",
    refreshTagApi: "cloud.zed.dev 原生接口",
    refreshTagQuota: "Token Spend / Edit Predictions",
    refreshTagCreds: "系统凭据管理器切号",
    refreshTransportDesc: "经 Zed 官方 /client/users/me 接口查询套餐、Token Spend 与代码补全配额。",
    refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
    autoGuardSwitchDesc: "自动跳过需重登账号，挑选剩余额度比例最高账号接管",
  },
  common: {
    unlimited: "无限制",
    remainingPct: "剩余 {{pct}}%",
    pendingRefresh: "待刷新",
    reauthNeeded: "需重登",
    reauthBtn: "重新授权",
    active: "当前",
    completion: "补全",
    normal: "正常",
    resetIn: "{{wait}}后重置",
    refreshingQuota: "正在刷新配额",
    pendingRefreshQuota: "待刷新配额",
  },
  card: {
    overdueInvoices: "存在逾期账单",
    copyLabel: "复制 Zed 账号",
    editPredictionsUnlimited: "已用 {{used}} / 无限",
    quotaLabel: "Zed 配额",
    periodEndsIn: "{{wait}}后周期结束",
    switchActiveTitle: "当前已是此账号，点击可重写系统凭据并重启 Zed",
    switchTitle: "切到此账号并重启 Zed",
  },
  detail: {
    username: "GitHub / 用户名",
    plan: "订阅计划",
    overdue: "逾期",
    tokenSpendValue: "已用 {{used}} / 上限 {{limit}}（剩余 {{remaining}}）",
    editPredictionsUnlimited: "已用 {{used}} / 无限制",
    editPredictionsLimited: "已用 {{used}} / {{limit}}（剩余 {{pct}}%）",
    userId: "Zed User ID：{{id}}",
    billingEnd: "账单周期结束：{{time}}",
  },
  overview: {
    noQuotaHint: "尚未拉取配额，点击右上角刷新",
  },
} as const;

registerI18nNamespace({
  ns: "zed",
  zhCN: zedZhCN,
  loadEnUS: async () => (await import("./en-US")).zedEnUS,
});
