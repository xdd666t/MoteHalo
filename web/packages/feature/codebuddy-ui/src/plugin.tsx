import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { CodeBuddyAccountCard } from "./CodeBuddyAccountCard";
import { CodeBuddyDetailBody } from "./CodeBuddyDetailBody";
import { CodeBuddyIcon } from "./CodeBuddyIcon";
import { CodeBuddyLinkageSection } from "./CodeBuddyLinkageSection";
import {
  ActiveCodeBuddySummary,
  CodeBuddyCheckinToolbarExtra,
  CodeBuddyPartitionPickerExtra,
  CodeBuddyRegionFilterExtra,
  FloatingCodeBuddyBody,
} from "./CodeBuddyOverviewAndFloating";
import {
  formatCodeBuddyPartitionLabel,
  isCodeBuddyCN,
  type CodeBuddyPayload,
  type CodeBuddyQuota,
  type CodeBuddySettings,
} from "./types";

export const codebuddyAIPlugin: AIPlatformClientPlugin<CodeBuddyPayload, CodeBuddyQuota, CodeBuddySettings> = {
  id: "codebuddy",
  displayName: "CodeBuddy",
  shortName: "CodeBuddy",
  route: "codebuddy",
  brandColorLight: "#0052D9",
  brandColorDark: "#4F8CFF",
  brandSoftBg: "rgba(0, 82, 217, 0.12)",
  get tierFilterOptions() {
    return [
      { value: "ENTERPRISE", label: t("codebuddy:tier.enterprise") },
      { value: "TEAM", label: "Team" },
      { value: "PRO", label: "Pro" },
      { value: "TRIAL", label: t("codebuddy:tier.trial") },
      { value: "FREE", label: "Free" },
    ];
  },
  get shortHint() {
    return t("codebuddy:plugin.shortHint");
  },
  get localImportDesc() {
    return t("codebuddy:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("codebuddy:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("codebuddy:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("codebuddy:plugin.isolationHint");
  },
  get instanceVariantOptions() {
    return [
      { value: "", label: t("codebuddy:partition.followAccount") },
      { value: "codebuddy_cn", label: t("codebuddy:partition.cnOption") },
      { value: "codebuddy", label: t("codebuddy:partition.globalOption") },
    ];
  },
  supportsExtensionsIsolation: true,
  supportsLocalStateBootstrap: true,
  supportsCliInstance: true,
  cliInstanceLabel: "CodeBuddy CLI",
  launchCliCommand: "codebuddy",
  get refreshProfileTags() {
    return [
      t("codebuddy:plugin.tagIsolation"),
      t("codebuddy:plugin.tagPackages"),
      t("codebuddy:plugin.tagCheckin"),
    ];
  },
  get refreshTransportDesc() {
    return t("codebuddy:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("codebuddy:plugin.refreshSkipRuleDesc");
  },
  checkinTabLabel: "CodeBuddy CN",
  get autoGuardSwitchDesc() {
    return t("codebuddy:plugin.autoGuardSwitchDesc");
  },
  get clientPathEntries() {
    return [
      { key: "codebuddy_cn", label: "CodeBuddy CN" },
      { key: "codebuddy", label: t("codebuddy:plugin.clientGlobal") },
      { key: "codebuddy_cli", label: "CodeBuddy Code CLI (cbc)" },
    ];
  },
  order: 100,
  defaultPinned: false,
  renderIcon: (props) => <CodeBuddyIcon {...props} />,
  renderAccountCard: (ctx) => <CodeBuddyAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { partition: acc.partitionKey || "codebuddy_cn" };
    const q = acc.quota;
    const part = p.partition || acc.partitionKey || "codebuddy_cn";
    const partLabel = formatCodeBuddyPartitionLabel(part);
    const rawIdentity = p.nickname || p.email || acc.identity || acc.id;
    const chips = q?.hasUsage ? [{ label: partLabel, pct: q.isUnlimited ? 100 : q.remainingPercent }] : [];
    return {
      platform: "codebuddy",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited
        ? t("codebuddy:plugin.unlimited")
        : q?.hasUsage
          ? t("codebuddy:plugin.remainingPct", { partLabel, pct: q.remainingPercent })
          : t("codebuddy:plugin.pendingRefresh", { partLabel }),
      warning: acc.requiresReauth ? acc.reauthReason || t("codebuddy:plugin.reauthNeeded") : acc.quotaError,
      canRefresh: true,
      canCheckin: isCodeBuddyCN(part),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { partition: acc.partitionKey || "codebuddy_cn" };
    const q = acc.quota;
    const part = p.partition || acc.partitionKey || "codebuddy_cn";
    const partLabel = formatCodeBuddyPartitionLabel(part);
    const rawIdentity = p.nickname || p.email || acc.identity || acc.id;
    const summary = q?.isUnlimited
      ? t("codebuddy:plugin.unlimitedWithPart", { partLabel })
      : q?.hasUsage
        ? t("codebuddy:plugin.remainingPct", { partLabel, pct: q.remainingPercent })
        : t("codebuddy:plugin.pendingRefresh", { partLabel });
    return {
      platform: "codebuddy",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("codebuddy:plugin.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isCodeBuddyCN(part),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <CodeBuddyDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCodeBuddySummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCodeBuddyBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <CodeBuddyRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <CodeBuddyCheckinToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <CodeBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <CodeBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <CodeBuddyPartitionPickerExtra ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <CodeBuddyLinkageSection ctx={ctx} />,
};
