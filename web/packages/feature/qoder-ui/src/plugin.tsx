import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { QoderAccountCard } from "./QoderAccountCard";
import { QoderDetailBody } from "./QoderDetailBody";
import { QoderIcon } from "./QoderIcon";
import {
  ActiveQoderSummary,
  FloatingQoderBody,
  QoderChannelPickerExtra,
  QoderCheckinToolbarExtra,
  QoderRegionFilterExtra,
} from "./QoderOverviewAndFloating";
import { formatQoderChannelLabel, isQoderCNChannel } from "./qoderHelpers";
import type { QoderPayload, QoderQuota, QoderSettings } from "./types";

export const qoderAIPlugin: AIPlatformClientPlugin<QoderPayload, QoderQuota, QoderSettings> = {
  id: "qoder",
  displayName: "Qoder",
  shortName: "Qoder",
  route: "qoder",
  brandColorLight: "#EA580C",
  brandColorDark: "#FB923C",
  brandSoftBg: "rgba(234, 88, 12, 0.12)",
  get usageMenuLabel() {
    return t("qoder:plugin.usageMenuLabel");
  },
  usagePriorBudgetFallback: (tier) => {
    const up = tier.trim().toUpperCase();
    if (up.includes("ULTRA")) return 150;
    if (up.includes("PRO") || up.includes("ENTERPRISE") || up.includes("TEAM")) return 60;
    return 15;
  },
  get tierFilterOptions() {
    return [
      { value: "ULTRA", label: "ULTRA" },
      { value: "PRO", label: "PRO" },
      { value: "ENTERPRISE", label: t("qoder:tier.enterprise") },
      { value: "TRIAL", label: t("qoder:tier.trial") },
      { value: "FREE", label: "FREE" },
    ];
  },
  get shortHint() {
    return t("qoder:plugin.shortHint");
  },
  get localImportDesc() {
    return t("qoder:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("qoder:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("qoder:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("qoder:plugin.isolationHint");
  },
  get instanceVariantOptions() {
    return [
      { value: "", label: t("qoder:channel.followAccount") },
      { value: "qoder_cn", label: t("qoder:channel.cnInstanceOption") },
      { value: "qoder", label: t("qoder:channel.globalInstanceOption") },
    ];
  },
  supportsExtensionsIsolation: true,
  supportsLocalStateBootstrap: true,
  get refreshProfileTags() {
    return [t("qoder:plugin.tagIsolation"), t("qoder:plugin.tagBuckets"), t("qoder:plugin.tagCheckin")];
  },
  get refreshTransportDesc() {
    return t("qoder:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("qoder:plugin.refreshSkipRuleDesc");
  },
  checkinTabLabel: "Qoder CN",
  get autoGuardSwitchDesc() {
    return t("qoder:plugin.autoGuardSwitchDesc");
  },
  get clientPathEntries() {
    return [
      { key: "qoder_cn", label: t("qoder:plugin.clientCnDesktop") },
      { key: "qoder_cn_ide", label: "Qoder CN IDE" },
      { key: "qoder_cn_cli", label: "Qoder CN CLI (qoderclicn)" },
      { key: "qoder", label: t("qoder:plugin.clientGlobal") },
      { key: "qoder_cli", label: "Qoder CLI (qodercli)" },
    ];
  },
  order: 50,
  defaultPinned: false,
  renderIcon: (props) => <QoderIcon {...props} />,
  renderAccountCard: (ctx) => <QoderAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { channel: "qoder_cn" };
    const q = acc.quota;
    const channel = p.channel || acc.partitionKey || "qoder_cn";
    const chLabel = formatQoderChannelLabel(channel);
    const chips = q?.hasUsage ? [{ label: chLabel, pct: q.remainingPercent }] : [];
    const rawIdentity = acc.identity || p.userId || p.displayName || acc.id;
    return {
      platform: "qoder",
      id: acc.id,
      title: maskIdentity(p.displayName || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      planLabel: (q?.planTag || p.planType || chLabel).toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: t("qoder:plugin.pendingRefresh", { chLabel }),
      warning: acc.requiresReauth ? acc.reauthReason || t("qoder:plugin.reauthNeeded") : acc.quotaError,
      canRefresh: true,
      canCheckin: isQoderCNChannel(channel),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { channel: "qoder_cn" };
    const q = acc.quota;
    const channel = p.channel || acc.partitionKey || "qoder_cn";
    const chLabel = formatQoderChannelLabel(channel);
    const summary = q?.hasUsage
      ? t("qoder:plugin.remainingPct", { chLabel, pct: q.remainingPercent })
      : t("qoder:plugin.pendingRefresh", { chLabel });
    const rawIdentity = acc.identity || p.userId || p.displayName || acc.id;
    return {
      platform: "qoder",
      id: acc.id,
      title: maskIdentity(p.displayName || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (q?.planTag || p.planType || chLabel).toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? q.remainingPercent : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("qoder:plugin.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isQoderCNChannel(channel),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <QoderDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveQoderSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingQoderBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <QoderRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <QoderCheckinToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <QoderChannelPickerExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <QoderChannelPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <QoderChannelPickerExtra ctx={ctx} />,
};
