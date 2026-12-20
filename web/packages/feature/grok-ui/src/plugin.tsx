import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
import { GrokAccountCard } from "./GrokAccountCard";
import { GrokDetailBody } from "./GrokDetailBody";
import { GrokIcon } from "./GrokIcon";
import { GrokLinkageSection } from "./GrokLinkageSection";
import { ActiveGrokSummary, FloatingGrokBody, GrokApiKeyExtra } from "./GrokOverviewAndFloating";
import type { GrokPayload, GrokQuota, GrokSettings } from "./types";

export const grokAIPlugin: AIPlatformClientPlugin<GrokPayload, GrokQuota, GrokSettings> = {
  id: "grok",
  displayName: "Grok CLI",
  shortName: "Grok",
  route: "grok",
  brandColorLight: "#18181B",
  brandColorDark: "#F4F4F5",
  brandSoftBg: "rgba(113, 113, 122, 0.14)",
  tierFilterOptions: [
    { value: "HEAVY", label: "Heavy" },
    { value: "SUPERGROK", label: "SuperGrok" },
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "TEAM", label: "Team" },
    { value: "PRO", label: "Pro" },
    { value: "FREE", label: "Free" },
    { value: "API_KEY", label: "API Key" },
  ],
  shortHint: "xAI OIDC / API Key",
  get localImportDesc() {
    return t("grok:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("grok:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("grok:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("grok:plugin.isolationHint");
  },
  get refreshProfileTags() {
    return [
      t("grok:plugin.refreshTagOidc"),
      t("grok:plugin.refreshTagQuota"),
      t("grok:plugin.refreshTagMulti"),
    ];
  },
  get refreshTransportDesc() {
    return t("grok:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("grok:plugin.refreshSkipRuleDesc");
  },
  get autoGuardSwitchDesc() {
    return t("grok:plugin.autoGuardSwitchDesc");
  },
  clientPathEntries: [{ key: "grok", label: "Grok CLI" }],
  order: 95,
  defaultPinned: false,
  renderIcon: (props) => <GrokIcon {...props} />,
  renderAccountCard: (ctx) => <GrokAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const rawIdentity = acc.displayName || p.email || acc.identity || acc.id;
    const chips = !isApiKey && q?.hasUsage ? [{ label: t("grok:plugin.chipQuota"), pct: q.remainingPercent }] : [];
    return {
      platform: "grok",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: isApiKey ? "API KEY" : (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: isApiKey ? "API Key" : q?.hasUsage ? t("grok:common.remainingPct", { pct: q.remainingPercent }) : t("grok:common.pendingRefresh"),
      warning: !isApiKey ? (acc.requiresReauth ? acc.reauthReason || t("grok:common.reauthNeeded") : acc.quotaError) : undefined,
      canRefresh: !isApiKey,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const rawIdentity = acc.displayName || p.email || acc.identity || acc.id;
    const summary = isApiKey ? "API Key" : q?.hasUsage ? t("grok:common.remainingPct", { pct: q.remainingPercent }) : t("grok:common.pendingRefresh");
    return {
      platform: "grok",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: isApiKey ? "API KEY" : (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: !isApiKey && q?.hasUsage ? q.remainingPercent : undefined,
      statusWarn: !isApiKey ? (acc.requiresReauth ? acc.reauthReason || t("grok:common.reauthNeeded") : acc.quotaError) : undefined,
      isActive: ctx.isActive,
      canRefresh: !isApiKey,
    };
  },
  renderDetailBody: (ctx) => <GrokDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveGrokSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingGrokBody ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <GrokApiKeyExtra ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <GrokLinkageSection ctx={ctx} />,
};
