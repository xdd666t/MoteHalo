import { registerI18nNamespace } from "@motehalo/core-i18n";

export const copilotZhCN = {
  manifest: {
    description: "GitHub Copilot 设备码授权、高级模型/Chat/补全配额与 VS Code 加密切号多开",
  },
  plugin: {
    localImportDesc:
      "自动解密读取本机 VS Code state.vscdb 中的 GitHub 登录会话，导入后即时拉取 Premium / Chat / Inline 配额。",
    tokenImportPlaceholder: "粘贴 GitHub OAuth Token (gho_/ghu_/ghp_) 或 Cockpit 导出的 JSON 对象/数组",
    oauthButtonLabel: "GitHub 设备码登录授权",
    isolationHint:
      "独立 --user-data-dir + VS Code Electron SafeStorage 加密回写 + 代理回环桥；切号停机自动回采最新 Token。",
    refreshTagPremium: "Premium 高级请求",
    refreshTagChat: "Chat / Inline 配额",
    refreshTagReset: "周期重置追踪",
    refreshTransportDesc:
      "直连 GitHub 官方 copilot_internal/v2/token 与 /user 接口刷新订阅计划、高级模型配额与重置日期。",
    refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
    autoGuardSwitchDesc: "自动跳过需重登账号，挑选剩余配额最高账号接管 VS Code",
    chipPremium: "高级",
    chipQuota: "配额",
  },
  common: {
    unlimited: "无限制",
    infinite: "无限",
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
    chatDisabled: "Chat 未启用",
    copyLabel: "复制 GitHub 账号",
    quotaLabel: "Copilot 配额",
    switchActiveTitle: "当前已是此账号，点击可重新切号并重启 VS Code",
    switchTitle: "切到此账号并重启 VS Code",
  },
  detail: {
    githubUsername: "GitHub 用户名",
    plan: "订阅计划",
    email: "邮箱",
    resetAt: "重置时间",
  },
  overview: {
    premiumModels: "高级模型",
    copilotQuota: "Copilot 配额",
    noQuotaHint: "尚未拉取配额，点击右上角刷新",
  },
  linkage: {
    title: "GitHub Copilot 外部工具联动",
    syncOpenCodeTitle: "切号同步写入 OpenCode (github-copilot)",
    syncOpenCodeDesc: "切换账号后原子更新 OpenCode auth.json 中的 github-copilot 凭据",
    syncOpenCodeAria: "切号同步写入 OpenCode github-copilot",
  },
} as const;

registerI18nNamespace({
  ns: "copilot",
  zhCN: copilotZhCN,
  loadEnUS: async () => (await import("./en-US")).copilotEnUS,
});
