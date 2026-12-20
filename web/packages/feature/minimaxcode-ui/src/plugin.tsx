import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
import { MinimaxCodeAccountCard } from "./MinimaxCodeAccountCard";
import { MinimaxCodeDetailBody } from "./MinimaxCodeDetailBody";
import { MinimaxCodeIcon } from "./MinimaxCodeIcon";
import {
  ActiveMinimaxCodeSummary,
  FloatingMinimaxCodeBody,
  MinimaxCodeCheckinToolbarExtra,
  MinimaxCodePartitionPickerExtra,
  MinimaxCodeRegionFilterExtra,
} from "./MinimaxCodeOverviewAndFloating";
import {
  formatMinimaxRegionLabel,
  type MinimaxCodePayload,
  type MinimaxCodeQuota,
  type MinimaxCodeSettings,
} from "./types";

export const minimaxcodeAIPlugin: AIPlatformClientPlugin<
  MinimaxCodePayload,
  MinimaxCodeQuota,
  MinimaxCodeSettings
> = {
  id: "minimaxcode",
  displayName: "MiniMax Code",
  shortName: "MiniMax",
  route: "minimaxcode",
  brandColorLight: "#E11D48",
  brandColorDark: "#FB7185",
  brandSoftBg: "rgba(225, 29, 72, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "MAX", label: "Max" },
    { value: "PRO", label: "Pro" },
    { value: "PLUS", label: "Plus" },
    { value: "FREE", label: "Free" },
  ],
  get shortHint() {
    return t("minimaxcode:plugin.shortHint");
  },
  get localImportDesc() {
    return t("minimaxcode:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("minimaxcode:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("minimaxcode:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("minimaxcode:plugin.isolationHint");
  },
  get refreshProfileTags() {
    return [
      t("minimaxcode:plugin.refreshTagPkce"),
      t("minimaxcode:plugin.refreshTagCredits"),
      t("minimaxcode:plugin.refreshTagCheckin"),
    ];
  },
  get refreshTransportDesc() {
    return t("minimaxcode:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("minimaxcode:plugin.refreshSkipRuleDesc");
  },
  checkinTabLabel: "MiniMax Code",
  get autoGuardSwitchDesc() {
    return t("minimaxcode:plugin.autoGuardSwitchDesc");
  },
  get clientPathEntries() {
    return [{ key: "minimaxcode", label: t("minimaxcode:plugin.clientPathLabel") }];
  },
  order: 110,
  defaultPinned: false,
  renderIcon: (props) => <MinimaxCodeIcon {...props} />,
  renderAccountCard: (ctx) => <MinimaxCodeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { region: acc.partitionKey || "cn" };
    const q = acc.quota;
    const regLabel = formatMinimaxRegionLabel(p.region || acc.partitionKey);
    const rawIdentity = p.nickname || p.email || acc.displayName || acc.identity || acc.id;
    const chips = q?.hasUsage ? [{ label: regLabel, pct: q.remainingPercent }] : [];
    return {
      platform: "minimaxcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.hasUsage ? `${regLabel} · ${t("minimaxcode:common.remainingPct", { pct: q.remainingPercent })}` : `${regLabel} · ${t("minimaxcode:common.pendingRefresh")}`,
      warning: acc.requiresReauth ? acc.reauthReason || t("minimaxcode:common.reauthNeeded") : acc.quotaError,
      canRefresh: true,
      canCheckin: true,
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { region: acc.partitionKey || "cn" };
    const q = acc.quota;
    const regLabel = formatMinimaxRegionLabel(p.region || acc.partitionKey);
    const rawIdentity = p.nickname || p.email || acc.displayName || acc.identity || acc.id;
    const summary = q?.hasUsage ? `${regLabel} · ${t("minimaxcode:common.remainingPct", { pct: q.remainingPercent })}` : `${regLabel} · ${t("minimaxcode:common.pendingRefresh")}`;
    return {
      platform: "minimaxcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? q.remainingPercent : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("minimaxcode:common.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: true,
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <MinimaxCodeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveMinimaxCodeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingMinimaxCodeBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <MinimaxCodeRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <MinimaxCodeCheckinToolbarExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <MinimaxCodePartitionPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <MinimaxCodePartitionPickerExtra ctx={ctx} />,
};
