import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
import { ZCodeAccountCard } from "./ZCodeAccountCard";
import { ZCodeDetailBody } from "./ZCodeDetailBody";
import { ZCodeIcon } from "./ZCodeIcon";
import {
  ActiveZCodeSummary,
  FloatingZCodeBody,
  ZCodeAuthExtras,
  ZCodePartitionPickerExtra,
  ZCodeProviderFilterExtra,
} from "./ZCodeOverviewAndFloating";
import {
  formatZCodeProviderLabel,
  type ZCodePayload,
  type ZCodeQuota,
  type ZCodeSettings,
} from "./types";

export const zcodeAIPlugin: AIPlatformClientPlugin<ZCodePayload, ZCodeQuota, ZCodeSettings> = {
  id: "zcode",
  displayName: "ZCode",
  shortName: "ZCode",
  route: "zcode",
  brandColorLight: "#4F46E5",
  brandColorDark: "#818CF8",
  brandSoftBg: "rgba(79, 70, 229, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "TEAM", label: "Team" },
    { value: "MAX", label: "Max" },
    { value: "PRO", label: "Pro" },
    { value: "START", label: "Start" },
    { value: "FREE", label: "Free" },
    { value: "API_KEY", label: "API Key" },
  ],
  shortHint: "BigModel / Z.ai",
  get localImportDesc() {
    return t("zcode:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("zcode:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("zcode:plugin.oauthButtonLabel");
  },
  get oauthNote() {
    return t("zcode:plugin.oauthNote");
  },
  get isolationHint() {
    return t("zcode:plugin.isolationHint");
  },
  get refreshProfileTags() {
    return [
      t("zcode:plugin.refreshTagRegions"),
      t("zcode:plugin.refreshTagQuota"),
      t("zcode:plugin.refreshTagCrypto"),
    ];
  },
  get refreshTransportDesc() {
    return t("zcode:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("zcode:plugin.refreshSkipRuleDesc");
  },
  get autoGuardSwitchDesc() {
    return t("zcode:plugin.autoGuardSwitchDesc");
  },
  get clientPathEntries() {
    return [{ key: "zcode", label: t("zcode:plugin.clientPathLabel") }];
  },
  order: 105,
  defaultPinned: false,
  renderIcon: (props) => <ZCodeIcon {...props} />,
  renderAccountCard: (ctx) => <ZCodeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { provider: acc.partitionKey || "bigmodel" };
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const provLabel = formatZCodeProviderLabel(p.provider || acc.partitionKey);
    const rawIdentity = p.displayName || p.email || acc.displayName || acc.identity || acc.id;
    const chips = !isApiKey && q?.hasUsage ? [{ label: provLabel, pct: q.remainingPercent }] : [];
    return {
      platform: "zcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: isApiKey ? "API KEY" : (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: isApiKey
        ? `${provLabel} · API Key`
        : q?.hasUsage
          ? `${provLabel} · ${t("zcode:common.remainingPct", { pct: q.remainingPercent })}`
          : `${provLabel} · ${t("zcode:common.pendingRefresh")}`,
      warning: !isApiKey ? (acc.requiresReauth ? acc.reauthReason || t("zcode:common.reauthNeeded") : acc.quotaError) : undefined,
      canRefresh: !isApiKey,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { provider: acc.partitionKey || "bigmodel" };
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const provLabel = formatZCodeProviderLabel(p.provider || acc.partitionKey);
    const rawIdentity = p.displayName || p.email || acc.displayName || acc.identity || acc.id;
    const summary = isApiKey
      ? `${provLabel} · API Key`
      : q?.hasUsage
        ? `${provLabel} · ${t("zcode:common.remainingPct", { pct: q.remainingPercent })}`
        : `${provLabel} · ${t("zcode:common.pendingRefresh")}`;
    return {
      platform: "zcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: isApiKey ? "API KEY" : (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: !isApiKey && q?.hasUsage ? q.remainingPercent : undefined,
      statusWarn: !isApiKey ? (acc.requiresReauth ? acc.reauthReason || t("zcode:common.reauthNeeded") : acc.quotaError) : undefined,
      isActive: ctx.isActive,
      canRefresh: !isApiKey,
    };
  },
  renderDetailBody: (ctx) => <ZCodeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveZCodeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingZCodeBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <ZCodeProviderFilterExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <ZCodeAuthExtras ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <ZCodePartitionPickerExtra ctx={ctx} />,
};
