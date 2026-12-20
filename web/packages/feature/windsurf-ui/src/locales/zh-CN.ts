import { registerI18nNamespace } from "@motehalo/core-i18n";

export const windsurfZhCN = {
  manifest: {
    description: "Windsurf Devin Auth & Firebase 双体系账号切换、Prompt/Add-on 积分监控与多开隔离",
  },
  plugin: {
    localImportDesc:
      "自动扫描本机 Devin 与 Windsurf 目录的 state.vscdb（windsurfAuthStatus），导入后即时拉取 Prompt / Add-on Credits。",
    tokenImportPlaceholder: "粘贴 auth1_ / devin-session-token$ / sk-ws- 令牌或 Cockpit 导出 JSON",
    oauthButtonLabel: "Windsurf / Devin 授权登录",
    isolationHint:
      "独立 --user-data-dir + state.vscdb 事务切号 + 粘性设备指纹 + 代理回环桥；切号时自动刷新 Devin ide_token。",
    refreshTagDevin: "Devin Auth 全链刷新",
    refreshTagCredits: "Prompt / Add-on 积分",
    refreshTagFirebase: "兼容旧版 Firebase",
    refreshTransportDesc:
      "Devin 账号经 auth1_ 自动续期 ide_token 并调用 GetUserStatus；旧版 Firebase 账号调用 GetPlanStatus。",
    refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
    autoGuardSwitchDesc: "自动跳过需重登账号，挑选剩余 Prompt 积分比例最高账号接管",
  },
  common: {
    unlimited: "无限制",
    remainingPct: "剩余 {{pct}}%",
    pendingRefresh: "待刷新",
    reauthNeeded: "需重登",
    reauthBtn: "重新授权",
    active: "当前",
    resetIn: "{{wait}}后重置",
    normal: "正常",
    refreshingQuota: "正在刷新配额",
    pendingRefreshQuota: "待刷新配额",
  },
  card: {
    copyLabel: "复制账号标识",
    switchActiveTitle: "当前已是此账号，点击可再次切号并重启 Windsurf",
    switchTitle: "切到此账号并重启 Windsurf",
  },
  detail: {
    identity: "账号标识",
    plan: "订阅计划",
    authSystem: "认证体系",
    resetAt: "周期重置",
  },
  overview: {
    noQuotaHint: "尚未拉取配额，点击右上角刷新",
  },
  passwordLogin: {
    missingFields: "请填写 Windsurf / Devin 邮箱和密码",
    success: "Devin Auth 邮密登录成功，已同步账号配额",
    failed: "Devin 登录失败",
    title: "Devin Auth 邮箱密码直连登录（不落盘明文密码）",
    emailPlaceholder: "Windsurf 账号邮箱",
    passwordPlaceholder: "密码（仅单次提交换取 auth1_ 令牌）",
    submitting: "登录中...",
    submit: "邮密登录并导入",
  },
} as const;

registerI18nNamespace({
  ns: "windsurf",
  zhCN: windsurfZhCN,
  loadEnUS: async () => (await import("./en-US")).windsurfEnUS,
});
