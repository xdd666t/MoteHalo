import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { WindsurfAccountCard } from "./WindsurfAccountCard";
import { WindsurfDetailBody } from "./WindsurfDetailBody";
import { WindsurfIcon } from "./WindsurfIcon";
import {
  ActiveWindsurfSummary,
  FloatingWindsurfBody,
  WindsurfPasswordLoginExtra,
} from "./WindsurfOverviewAndFloating";
import type { WindsurfPayload, WindsurfQuota, WindsurfSettings } from "./types";

export const windsurfAIPlugin: AIPlatformClientPlugin<WindsurfPayload, WindsurfQuota, WindsurfSettings> = {
  id: "windsurf",
  displayName: "Windsurf",
  shortName: "Windsurf",
  route: "windsurf",
  brandColorLight: "#0D9488",
  brandColorDark: "#2DD4BF",
  brandSoftBg: "rgba(13, 148, 136, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "TEAM", label: "Team" },
    { value: "ULTIMATE", label: "Ultimate" },
    { value: "PRO", label: "Pro" },
    { value: "TRIAL", label: "Trial" },
    { value: "FREE", label: "Free" },
  ],
  shortHint: "Devin / Firebase",
  localImportDesc:
    "自动扫描本机 Devin 与 Windsurf 目录的 state.vscdb（windsurfAuthStatus），导入后即时拉取 Prompt / Add-on Credits。",
  tokenImportPlaceholder: "粘贴 auth1_ / devin-session-token$ / sk-ws- 令牌或 Cockpit 导出 JSON",
  oauthButtonLabel: "Windsurf / Devin 授权登录",
  isolationHint:
    "独立 --user-data-dir + state.vscdb 事务切号 + 粘性设备指纹 + 代理回环桥；切号时自动刷新 Devin ide_token。",
  supportsExtensionsIsolation: true,
  refreshProfileTags: ["Devin Auth 全链刷新", "Prompt / Add-on 积分", "兼容旧版 Firebase"],
  refreshTransportDesc:
    "Devin 账号经 auth1_ 自动续期 ide_token 并调用 GetUserStatus；旧版 Firebase 账号调用 GetPlanStatus。",
  refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
  autoGuardSwitchDesc: "自动跳过需重登账号，挑选剩余 Prompt 积分比例最高账号接管",
  clientPathEntries: [{ key: "windsurf", label: "Windsurf" }],
  order: 85,
  defaultPinned: false,
  renderIcon: (props) => <WindsurfIcon {...props} />,
  renderAccountCard: (ctx) => <WindsurfAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = acc.identity || p.email || p.name || acc.id;
    const chips = q?.hasUsage ? [{ label: "Prompt", pct: q.isUnlimited ? 100 : q.remainingPercent }] : [];
    return {
      platform: "windsurf",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase(),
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
    const rawIdentity = acc.identity || p.email || p.name || acc.id;
    const summary = q?.isUnlimited ? "无限制" : q?.hasUsage ? `剩余 ${q.remainingPercent}%` : "待刷新";
    return {
      platform: "windsurf",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <WindsurfDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveWindsurfSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingWindsurfBody ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <WindsurfPasswordLoginExtra ctx={ctx} />,
};
