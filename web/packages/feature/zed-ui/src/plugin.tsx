import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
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
  get shortHint() {
    return t("zed:plugin.shortHint");
  },
  get localImportDesc() {
    return t("zed:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("zed:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("zed:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("zed:plugin.isolationHint");
  },
  get refreshProfileTags() {
    return [
      t("zed:plugin.refreshTagApi"),
      t("zed:plugin.refreshTagQuota"),
      t("zed:plugin.refreshTagCreds"),
    ];
  },
  get refreshTransportDesc() {
    return t("zed:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("zed:plugin.refreshSkipRuleDesc");
  },
  get autoGuardSwitchDesc() {
    return t("zed:plugin.autoGuardSwitchDesc");
  },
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
      ? [{ label: q.hasTokenSpend ? "Spend" : t("zed:common.completion"), pct: q.isUnlimited ? 100 : q.remainingPercent }]
      : [];
    return {
      platform: "zed",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planRaw || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited ? t("zed:common.unlimited") : q?.hasUsage ? t("zed:common.remainingPct", { pct: q.remainingPercent }) : t("zed:common.pendingRefresh"),
      warning: acc.requiresReauth ? acc.reauthReason || t("zed:common.reauthNeeded") : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.githubLogin || acc.identity || acc.id;
    const summary = q?.isUnlimited ? t("zed:common.unlimited") : q?.hasUsage ? t("zed:common.remainingPct", { pct: q.remainingPercent }) : t("zed:common.pendingRefresh");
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
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("zed:common.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <ZedDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveZedSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingZedBody ctx={ctx} />,
};
