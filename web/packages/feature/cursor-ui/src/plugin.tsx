import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { formatCentsUSD, maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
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
  get usageMenuLabel() {
    return t("cursor:plugin.usageMenuLabel");
  },
  get usagePeriodLabel() {
    return t("cursor:plugin.usagePeriodLabel");
  },
  get usagePeriodPresetLabel() {
    return t("cursor:plugin.usagePeriodPresetLabel");
  },
  get usageQuotaSectionTitle() {
    return t("cursor:plugin.usageQuotaSectionTitle");
  },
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
  get localImportDesc() {
    return t("cursor:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("cursor:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("cursor:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("cursor:plugin.isolationHint");
  },
  supportsExtensionsIsolation: true,
  get refreshProfileTags() {
    return [
      t("cursor:plugin.refreshTagBilling"),
      t("cursor:plugin.refreshTagUsage"),
      t("cursor:plugin.refreshTagWallet"),
    ];
  },
  get refreshTransportDesc() {
    return t("cursor:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("cursor:plugin.refreshSkipRuleDesc");
  },
  get autoGuardSwitchDesc() {
    return t("cursor:plugin.autoGuardSwitchDesc");
  },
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
            label: q.allowancePeriod === "weekly" ? t("cursor:plugin.chipWeekly") : t("cursor:plugin.chipMonthly"),
            pct: q.isUnlimited ? 100 : q.remainingPercent,
          },
        ]
      : [];
    const walletStr =
      q?.credits?.balanceCents !== undefined
        ? t("cursor:plugin.walletPrefix", { amount: formatCentsUSD(q.credits.balanceCents) })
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
      creditsText: q?.isUnlimited ? walletStr || t("cursor:common.unlimited") : walletStr || t("cursor:common.pendingRefresh"),
      warning: isBanned
        ? p.statusReason || t("cursor:common.accountRestricted")
        : acc.requiresReauth
          ? acc.reauthReason || t("cursor:common.reauthNeeded")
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
        ? ` · ${t("cursor:plugin.walletPrefix", { amount: formatCentsUSD(q.credits.balanceCents) })}`
        : "";
    const summary = q?.isUnlimited
      ? `${t("cursor:common.unlimited")}${walletStr}`
      : q?.hasUsage
        ? `${t("cursor:common.remainingPct", { pct: q.remainingPercent })}${walletStr}`
        : `${t("cursor:common.pendingRefresh")}${walletStr}`;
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
        ? p.statusReason || t("cursor:common.accountRestricted")
        : acc.requiresReauth
          ? acc.reauthReason || t("cursor:common.reauthNeeded")
          : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <CursorDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCursorSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCursorBody ctx={ctx} />,
};
