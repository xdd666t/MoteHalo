import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { formatCentsUSD, maskIdentity } from "@motehalo/ai-sdk";
import { CursorAccountCard } from "./CursorAccountCard";
import { CursorDetailBody } from "./CursorDetailBody";
import { CursorIcon } from "./CursorIcon";
import { ActiveCursorSummary, FloatingCursorBody } from "./CursorOverviewAndFloating";
import type { CursorPayload, CursorQuota, CursorSettings } from "./types";

export const cursorAIPlugin: AIPlatformClientPlugin<CursorPayload, CursorQuota, CursorSettings> = {
  id: "cursor",
  displayName: "Cursor",
  shortName: "Cursor",
  route: "cursor",
  brandColorLight: "#4F46E5",
  brandColorDark: "#818CF8",
  brandSoftBg: "rgba(79, 70, 229, 0.12)",
  usageMenuLabel: "Cursor 用量与费用分析",
  usagePeriodLabel: "月额",
  usagePeriodPresetLabel: "本轮月额周期用量",
  usageQuotaSectionTitle: "月额校准与套餐预算参考",
  usagePriorBudgetFallback: (tier) => {
    const up = tier.trim().toUpperCase();
    if (up.includes("ULTRA")) return 200;
    if (up.includes("PRO") || up.includes("TEAM") || up.includes("ENTERPRISE") || up.includes("BUSINESS")) {
      return 60;
    }
    if (up.includes("TRIAL")) return 20;
    return 10;
  },
  tierFilterOptions: [
    { value: "ULTRA", label: "ULTRA" },
    { value: "PRO", label: "PRO / PRO+" },
    { value: "ENTERPRISE", label: "Team / Enterprise" },
    { value: "TRIAL", label: "Free Trial" },
    { value: "FREE", label: "FREE" },
  ],
  shortHint: "DeepControl",
  localImportDesc:
    "自动读取 Cursor state.vscdb 认证键值（7 键规范），导入后自动同步订阅窗口、Auto/API 用量与统一计费钱包余额。",
  tokenImportPlaceholder:
    "粘贴 WorkosCursorSessionToken Cookie、JWT accessToken 或 JSON 对象/数组（拒绝 session_rt_）",
  oauthButtonLabel: "Cursor DeepControl 登录授权",
  isolationHint:
    "独立 --user-data-dir + 7 键事务切号 + 粘性设备指纹 + 加密代理回环桥；切号停机自动回采最新令牌。",
  supportsExtensionsIsolation: true,
  refreshProfileTags: ["Unified / Legacy 账单", "Auto / API 用量", "钱包余额追踪"],
  refreshTransportDesc:
    "按三路云端账单回退策略查询订阅周期窗口、Auto / API 占比、On-Demand 与统一计费钱包余额。",
  refreshSkipRuleDesc: "自动跳过封禁/受限及需重新授权的账号。",
  autoGuardSwitchDesc: "自动跳过封禁/需重登账号，挑选剩余配额最高账号接管",
  clientPathEntries: [{ key: "cursor", label: "Cursor" }],
  order: 70,
  defaultPinned: false,
  renderIcon: (props) => <CursorIcon {...props} />,
  renderAccountCard: (ctx) => <CursorAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isBanned = acc.status === "banned" || acc.status === "disabled";
    const chips = q?.hasUsage
      ? [
          {
            label: q.allowancePeriod === "weekly" ? "周额度" : "月额度",
            pct: q.isUnlimited ? 100 : q.remainingPercent,
          },
        ]
      : [];
    const walletStr =
      q?.credits?.balanceCents !== undefined
        ? `钱包 ${formatCentsUSD(q.credits.balanceCents)}`
        : undefined;
    const rawIdentity = acc.identity || p.name || p.authId || acc.id;
    return {
      platform: "cursor",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (q?.planLabel || q?.planBadge || p.membershipType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited ? walletStr || "无限制" : walletStr || "待刷新",
      warning: isBanned
        ? p.statusReason || "账号受限"
        : acc.requiresReauth
          ? acc.reauthReason || "需重登"
          : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isBanned = acc.status === "banned" || acc.status === "disabled";
    const walletStr =
      q?.credits?.balanceCents !== undefined
        ? ` · 钱包 ${formatCentsUSD(q.credits.balanceCents)}`
        : "";
    const summary = q?.isUnlimited
      ? `无限制${walletStr}`
      : q?.hasUsage
        ? `剩余 ${q.remainingPercent}%${walletStr}`
        : `待刷新${walletStr}`;
    const rawIdentity = acc.identity || p.name || p.authId || acc.id;
    return {
      platform: "cursor",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (q?.planLabel || q?.planBadge || p.membershipType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: isBanned
        ? p.statusReason || "账号受限"
        : acc.requiresReauth
          ? acc.reauthReason || "需重登"
          : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <CursorDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCursorSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCursorBody ctx={ctx} />,
};
