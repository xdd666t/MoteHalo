import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { ZedAccountCard } from "./ZedAccountCard";
import { ZedDetailBody } from "./ZedDetailBody";
import { ZedIcon } from "./ZedIcon";
import { ActiveZedSummary, FloatingZedBody } from "./ZedOverviewAndFloating";
import type { ZedPayload, ZedQuota, ZedSettings } from "./types";

export const zedAIPlugin: AIPlatformClientPlugin<ZedPayload, ZedQuota, ZedSettings> = {
  id: "zed",
  displayName: "Zed",
  shortName: "Zed",
  route: "zed",
  brandColorLight: "#084CCF",
  brandColorDark: "#5B9AFF",
  brandSoftBg: "rgba(8, 76, 207, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "TEAM", label: "Team" },
    { value: "PRO", label: "Pro" },
    { value: "TRIAL", label: "Trial" },
    { value: "FREE", label: "Free" },
  ],
  shortHint: "RSA OAuth / 系统凭据",
  localImportDesc:
    "直接读取系统凭据库（Windows 凭据管理器 / macOS Keychain / Linux 密钥环）中 Zed 凭据（zed:url=https://zed.dev），导入并同步当前 Token Spend 与 Edit Predictions。",
  tokenImportPlaceholder: "粘贴 user_id:access_token（每行一条）或 Cockpit Zed 导出 JSON",
  oauthButtonLabel: "Zed 原生 OAuth 授权登录",
  isolationHint:
    "Zed 客户端固定读取操作系统凭据库（zed:url=https://zed.dev），MoteHalo 切号前会自动留存凭据快照并支持一键回滚。",
  refreshProfileTags: ["cloud.zed.dev 原生接口", "Token Spend / Edit Predictions", "系统凭据管理器切号"],
  refreshTransportDesc: "经 Zed 官方 /client/users/me 接口查询套餐、Token Spend 与代码补全配额。",
  refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
  autoGuardSwitchDesc: "自动跳过需重登账号，挑选剩余额度比例最高账号接管",
  clientPathEntries: [{ key: "zed", label: "Zed" }],
  order: 90,
  defaultPinned: false,
  renderIcon: (props) => <ZedIcon {...props} />,
  renderAccountCard: (ctx) => <ZedAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.githubLogin || acc.identity || acc.id;
    const chips = q?.hasUsage
      ? [{ label: q.hasTokenSpend ? "Spend" : "补全", pct: q.isUnlimited ? 100 : q.remainingPercent }]
      : [];
    return {
      platform: "zed",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planRaw || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited ? "无限制" : q?.hasUsage ? `剩余 ${q.remainingPercent}%` : "待刷新",
      warning: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.githubLogin || acc.identity || acc.id;
    const summary = q?.isUnlimited ? "无限制" : q?.hasUsage ? `剩余 ${q.remainingPercent}%` : "待刷新";
    return {
      platform: "zed",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planRaw || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <ZedDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveZedSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingZedBody ctx={ctx} />,
};
