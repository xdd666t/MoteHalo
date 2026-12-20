import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { formatCredits, maskIdentity } from "@motehalo/ai-sdk";
import { WorkBuddyAccountCard } from "./WorkBuddyAccountCard";
import { WorkBuddyDetailBody } from "./WorkBuddyDetailBody";
import { WorkBuddyIcon } from "./WorkBuddyIcon";
import {
  ActiveWorkBuddySummary,
  FloatingWorkBuddyBody,
  WorkBuddyAutoGuardSection,
  WorkBuddyLinkageSection,
  WorkBuddyPartitionPickerExtra,
  WorkBuddyRegionFilterExtra,
  WorkBuddyToolbarExtra,
} from "./WorkBuddyOverviewAndFloating";
import {
  isWorkBuddyCN,
  type WorkBuddyPayload,
  type WorkBuddyQuota,
  type WorkBuddySettings,
} from "./types";

export const workbuddyAIPlugin: AIPlatformClientPlugin<
  WorkBuddyPayload,
  WorkBuddyQuota,
  WorkBuddySettings
> = {
  id: "workbuddy",
  displayName: "WorkBuddy",
  shortName: "WB",
  route: "workbuddy",
  brandColorLight: "#D97706",
  brandColorDark: "#FBBF24",
  brandSoftBg: "rgba(217, 119, 6, 0.12)",
  get usageMenuLabel() {
    return t("workbuddy:plugin.usageMenuLabel");
  },
  usagePriorBudgetFallback: (tier) => {
    const up = tier.trim().toUpperCase();
    // @i18n-ignore: matches backend localized tier names
    if (up.includes("ULTRA") || up.includes("旗舰") || up.includes("ENTERPRISE") || up.includes("企业")) {
      return 120;
    }
    // @i18n-ignore: matches backend localized tier names
    if (up.includes("PRO") || up.includes("专业")) {
      return 45;
    }
    return 15;
  },
  get tierFilterOptions() {
    return [
      { value: "ULTRA", label: t("workbuddy:tier.ultra") },
      { value: "PRO", label: t("workbuddy:tier.pro") },
      { value: "ENTERPRISE", label: t("workbuddy:tier.enterprise") },
      { value: "TRIAL", label: t("workbuddy:tier.trial") },
      { value: "FREE", label: t("workbuddy:tier.free") },
    ];
  },
  get shortHint() {
    return t("workbuddy:plugin.shortHint");
  },
  get localImportDesc() {
    return t("workbuddy:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("workbuddy:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("workbuddy:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("workbuddy:plugin.isolationHint");
  },
  get instanceVariantOptions() {
    return [
      { value: "", label: t("workbuddy:partition.followAccount") },
      { value: "cn", label: t("workbuddy:partition.cnOption") },
      { value: "workbuddy_ai", label: t("workbuddy:partition.globalOption") },
    ];
  },
  get refreshProfileTags() {
    return [
      t("workbuddy:plugin.tagPackages"),
      t("workbuddy:plugin.tagExpiry"),
      t("workbuddy:plugin.tagCheckin"),
    ];
  },
  get refreshTransportDesc() {
    return t("workbuddy:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("workbuddy:plugin.refreshSkipRuleDesc");
  },
  checkinTabLabel: "WorkBuddy",
  get clientPathEntries() {
    return [
      { key: "workbuddy", label: t("workbuddy:plugin.clientCn") },
      { key: "workbuddy_ai", label: t("workbuddy:plugin.clientGlobal") },
    ];
  },
  order: 30,
  defaultPinned: true,
  renderIcon: (props) => <WorkBuddyIcon {...props} />,
  renderAccountCard: (ctx) => <WorkBuddyAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const creditsText = q?.unlimited
      ? t("workbuddy:plugin.unlimited")
      : q?.hasTotalLeft
        ? `${t("workbuddy:plugin.creditsValue", { value: formatCredits(q.totalLeft) })}${(q.expiring24h ?? 0) > 0 ? t("workbuddy:plugin.expiringSuffix", { value: formatCredits(q.expiring24h) }) : ""}`
        : t("workbuddy:plugin.pendingRefresh");
    const rawIdentity = acc.identity || p.uid || p.nickname || acc.id;
    const isCN = isWorkBuddyCN(p.partition || acc.partitionKey, p.domain);
    return {
      platform: "workbuddy",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.uid, ctx.privacyMode),
      rawIdentity,
      planLabel: q?.planLabel || t("workbuddy:plugin.pendingRefresh"),
      isActive: ctx.isActive,
      chips: [],
      creditsText,
      warning: acc.requiresReauth ? acc.reauthReason || t("workbuddy:plugin.reauthNeeded") : acc.quotaError,
      canRefresh: true,
      canCheckin: isCN,
      checkedInToday: isCN ? p.checkin?.checkedInToday : undefined,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isCN = isWorkBuddyCN(p.partition || acc.partitionKey, p.domain);
    const baseText = q?.unlimited
      ? t("workbuddy:plugin.unlimited")
      : q?.hasTotalLeft
        ? t("workbuddy:plugin.remainingCredits", { value: formatCredits(q.totalLeft) })
        : t("workbuddy:plugin.pendingRefresh");
    const expText =
      q && (q.expiring24h ?? 0) > 0
        ? t("workbuddy:plugin.expiring24hSuffix", { value: formatCredits(q.expiring24h) })
        : "";
    const rawIdentity = acc.identity || p.uid || p.nickname || acc.id;
    return {
      platform: "workbuddy",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.uid, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: q?.planLabel || t("workbuddy:plugin.pendingRefresh"),
      quotaSummary: baseText + expText,
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("workbuddy:plugin.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isCN,
      checkedInToday: isCN ? p.checkin?.checkedInToday : undefined,
    };
  },
  renderDetailBody: (ctx) => <WorkBuddyDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveWorkBuddySummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingWorkBuddyBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <WorkBuddyRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <WorkBuddyToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <WorkBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <WorkBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <WorkBuddyPartitionPickerExtra ctx={ctx} />,
  renderAutoGuardSection: (ctx) => <WorkBuddyAutoGuardSection ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <WorkBuddyLinkageSection ctx={ctx} />,
};
