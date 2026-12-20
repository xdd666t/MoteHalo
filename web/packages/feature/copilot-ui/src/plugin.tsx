import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
import { CopilotAccountCard } from "./CopilotAccountCard";
import { CopilotDetailBody } from "./CopilotDetailBody";
import { CopilotIcon } from "./CopilotIcon";
import { CopilotLinkageSection } from "./CopilotLinkageSection";
import { ActiveCopilotSummary, FloatingCopilotBody } from "./CopilotOverviewAndFloating";
import type { CopilotPayload, CopilotQuota, CopilotSettings } from "./types";

export const copilotAIPlugin: AIPlatformClientPlugin<CopilotPayload, CopilotQuota, CopilotSettings> = {
  id: "copilot",
  displayName: "GitHub Copilot",
  shortName: "Copilot",
  route: "copilot",
  brandColorLight: "#0969DA",
  brandColorDark: "#58A6FF",
  brandSoftBg: "rgba(9, 105, 218, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "BUSINESS", label: "Business" },
    { value: "PRO+", label: "Pro+" },
    { value: "PRO", label: "Pro" },
    { value: "FREE", label: "Free" },
  ],
  shortHint: "VS Code",
  get localImportDesc() {
    return t("copilot:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("copilot:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("copilot:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("copilot:plugin.isolationHint");
  },
  supportsExtensionsIsolation: true,
  get refreshProfileTags() {
    return [
      t("copilot:plugin.refreshTagPremium"),
      t("copilot:plugin.refreshTagChat"),
      t("copilot:plugin.refreshTagReset"),
    ];
  },
  get refreshTransportDesc() {
    return t("copilot:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("copilot:plugin.refreshSkipRuleDesc");
  },
  get autoGuardSwitchDesc() {
    return t("copilot:plugin.autoGuardSwitchDesc");
  },
  clientPathEntries: [{ key: "copilot", label: "VS Code" }],
  order: 80,
  defaultPinned: false,
  renderIcon: (props) => <CopilotIcon {...props} />,
  renderAccountCard: (ctx) => <CopilotAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.githubLogin || acc.identity || acc.id;
    const chips = q?.hasUsage
      ? [
          {
            label: q.premium?.hasData ? t("copilot:plugin.chipPremium") : t("copilot:plugin.chipQuota"),
            pct: q.isUnlimited ? 100 : q.premium?.hasData ? q.premium.percentage : q.remainingPercent,
          },
        ]
      : [];
    return {
      platform: "copilot",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited ? t("copilot:common.unlimited") : q?.hasUsage ? t("copilot:common.remainingPct", { pct: q.remainingPercent }) : t("copilot:common.pendingRefresh"),
      warning: acc.requiresReauth ? acc.reauthReason || t("copilot:common.reauthNeeded") : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.githubLogin || acc.identity || acc.id;
    const summary = q?.isUnlimited
      ? t("copilot:common.unlimited")
      : q?.hasUsage
        ? t("copilot:common.remainingPct", { pct: q.remainingPercent })
        : t("copilot:common.pendingRefresh");
    return {
      platform: "copilot",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("copilot:common.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <CopilotDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCopilotSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCopilotBody ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <CopilotLinkageSection ctx={ctx} />,
};
