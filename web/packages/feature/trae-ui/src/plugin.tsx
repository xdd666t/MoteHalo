import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { TraeAccountCard } from "./TraeAccountCard";
import { TraeDetailBody } from "./TraeDetailBody";
import { TraeIcon } from "./TraeIcon";
import {
  ActiveTraeSummary,
  FloatingTraeBody,
  TraeCheckinToolbarExtra,
  TraeLinkageSection,
  TraeRegionFilterExtra,
  TraeVariantPickerExtra,
} from "./TraeOverviewAndFloating";
import { formatTraeVariantLabel, isTraeCNVariant } from "./traeHelpers";
import type { TraePayload, TraeQuota, TraeSettings } from "./types";

export const traeAIPlugin: AIPlatformClientPlugin<TraePayload, TraeQuota, TraeSettings> = {
  id: "trae",
  displayName: "Trae",
  shortName: "Trae",
  route: "trae",
  brandColorLight: "#0EA5E9",
  brandColorDark: "#38BDF8",
  brandSoftBg: "rgba(14, 165, 233, 0.12)",
  get usageMenuLabel() {
    return t("trae:plugin.usageMenuLabel");
  },
  usagePriorBudgetFallback: (tier) => {
    const up = tier.trim().toUpperCase();
    if (up.includes("ULTRA")) return 120;
    if (up.includes("PRO") || up.includes("ENTERPRISE") || up.includes("TEAM")) return 40;
    return 10;
  },
  get tierFilterOptions() {
    return [
      { value: "ULTRA", label: "ULTRA" },
      { value: "PRO", label: "PRO" },
      { value: "ENTERPRISE", label: t("trae:tier.enterprise") },
      { value: "FREE", label: "FREE" },
    ];
  },
  get shortHint() {
    return t("trae:plugin.shortHint");
  },
  get localImportDesc() {
    return t("trae:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("trae:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("trae:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("trae:plugin.isolationHint");
  },
  get instanceVariantOptions() {
    return [
      { value: "", label: t("trae:variant.followAccount") },
      { value: "trae_cn", label: t("trae:variant.traeCnOption") },
      { value: "trae", label: t("trae:variant.traeGlobalOption") },
      { value: "trae_solo_cn", label: t("trae:variant.traeSoloCnOption") },
      { value: "trae_solo", label: t("trae:variant.traeSoloGlobalOption") },
    ];
  },
  supportsExtensionsIsolation: true,
  get refreshProfileTags() {
    return [t("trae:plugin.tagQuota"), t("trae:plugin.tagCheckin"), t("trae:plugin.tagFilter")];
  },
  get refreshTransportDesc() {
    return t("trae:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("trae:plugin.refreshSkipRuleDesc");
  },
  checkinTabLabel: "Trae CN",
  get autoGuardSwitchDesc() {
    return t("trae:plugin.autoGuardSwitchDesc");
  },
  get clientPathEntries() {
    return [
      { key: "trae_cn", label: t("trae:variant.traeCnOption") },
      { key: "trae", label: t("trae:variant.traeGlobalOption") },
      { key: "trae_solo_cn", label: "TRAE SOLO CN" },
      { key: "trae_solo", label: t("trae:variant.clientSoloGlobal") },
    ];
  },
  order: 40,
  defaultPinned: false,
  renderIcon: (props) => <TraeIcon {...props} />,
  renderAccountCard: (ctx) => <TraeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { variant: "trae_cn" };
    const q = acc.quota;
    const variant = p.variant || acc.partitionKey || "trae_cn";
    const vLabel = formatTraeVariantLabel(variant);
    const chips = q?.hasUsage
      ? [{ label: vLabel, pct: q.creditsUnlimited ? 100 : q.remainingPercent }]
      : [];
    const rawIdentity = acc.identity || p.userId || p.nickname || acc.id;
    return {
      platform: "trae",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      planLabel: (q?.planLabel || p.planType || vLabel).toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.creditsUnlimited
        ? t("trae:plugin.unlimitedWithVariant", { vLabel })
        : t("trae:plugin.pendingRefresh", { vLabel }),
      warning: acc.requiresReauth ? acc.reauthReason || t("trae:plugin.reauthNeeded") : acc.quotaError,
      canRefresh: true,
      canCheckin: isTraeCNVariant(variant),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { variant: "trae_cn" };
    const q = acc.quota;
    const variant = p.variant || acc.partitionKey || "trae_cn";
    const vLabel = formatTraeVariantLabel(variant);
    const summary = q?.creditsUnlimited
      ? t("trae:plugin.unlimitedWithVariant", { vLabel })
      : q?.hasUsage
        ? t("trae:plugin.remainingPct", { vLabel, pct: q.remainingPercent })
        : t("trae:plugin.pendingRefresh", { vLabel });
    const rawIdentity = acc.identity || p.userId || p.nickname || acc.id;
    return {
      platform: "trae",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (q?.planLabel || p.planType || vLabel).toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.creditsUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("trae:plugin.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isTraeCNVariant(variant),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <TraeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveTraeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingTraeBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <TraeRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <TraeCheckinToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <TraeVariantPickerExtra ctx={ctx} allowAll />,
  renderImportAuthExtras: (ctx) => <TraeVariantPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <TraeVariantPickerExtra ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <TraeLinkageSection ctx={ctx} />,
};
