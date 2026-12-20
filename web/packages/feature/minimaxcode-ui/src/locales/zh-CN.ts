import { registerI18nNamespace } from "@motehalo/core-i18n";

export const minimaxcodeZhCN = {
  manifest: {
    description: "MiniMax Code 国内 (CN) / 国际 (EN) PKCE 设备码登录、套餐积分监控、每日签到与隔离多开",
  },
  region: {
    cn: "国内区 (CN)",
    en: "国际区 (EN)",
  },
  plugin: {
    shortHint: "CN / EN 双区 + 签到",
    localImportDesc: "扫描本机 ~/.minimax/auth/**/auth.json 凭据并自动拉取用户信息、套餐积分与每日签到状态。",
    tokenImportPlaceholder: "粘贴 MiniMax Code Access Token（按行分隔）或 Cockpit 导出 JSON",
    oauthButtonLabel: "MiniMax Code PKCE 设备码登录",
    isolationHint:
      "每个多开实例使用独立 MINIMAX_DATA_DIR 与 --data-dir 目录，自动重算 auth.json 记录键并同步写入 auth-state.json。",
    refreshTagPkce: "PKCE S256 令牌续期",
    refreshTagCredits: "CN / EN 套餐积分",
    refreshTagCheckin: "每日签到联动",
    refreshTransportDesc: "令牌到期前自动经 /oauth2/token 续期，按所属区域拉取工作区套餐、积分包明细与签到状态。",
    refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
    autoGuardSwitchDesc: "按同区域（CN / EN）挑选套餐积分剩余比例最高的账号接管",
    clientPathLabel: "MiniMax Code 客户端",
  },
  common: {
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
    copyLabel: "复制 MiniMax Code 账号",
    creditsBalance: "套餐积分余额",
    checkedInToday: "今日已签",
    checkedInStreak: "今日已签 · 连签 {{days}} 天",
    notCheckedIn: "今日未签",
    switchTitle: "切到此 {{region}} 账号并重启 MiniMax Code",
  },
  detail: {
    region: "区域分区",
    plan: "套餐计划",
    identity: "账号标识",
    dailyCheckin: "每日签到",
    checkedInStreak: "已签到 · 连签 {{days}} 天",
    notCheckedIn: "未签到",
    bucketTitle: "积分包明细",
    bucketStats: "剩余 {{remaining}} / 总额 {{total}}",
    bucketExpires: "到期：{{time}}",
  },
  overview: {
    planCredits: "套餐积分",
    noQuotaHint: "尚未拉取配额，点击右上角刷新",
    checkinAllBtn: "一键签到",
    checkinAllDone: "MiniMax Code 签到完成：成功 {{ok}} · 已签 {{already}} · 失败 {{fail}}",
    checkinAllFailed: "批量签到失败",
    pickerLabel: "目标区域（国内 CN / 国际 EN）",
  },
} as const;

registerI18nNamespace({
  ns: "minimaxcode",
  zhCN: minimaxcodeZhCN,
  loadEnUS: async () => (await import("./en-US")).minimaxcodeEnUS,
});
