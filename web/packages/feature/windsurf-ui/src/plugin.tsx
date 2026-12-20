import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
import { WindsurfAccountCard } from "./WindsurfAccountCard";
import { WindsurfDetailBody } from "./WindsurfDetailBody";
import { WindsurfIcon } from "./WindsurfIcon";
import {
  ActiveWindsurfSummary,
  FloatingWindsurfBody,
  WindsurfPasswordLoginExtra,
} from "./WindsurfOverviewAndFloating";
import type { WindsurfPayload, WindsurfQuota, WindsurfSettings } from "./types";

export const windsurfAIPlugin: AIPlatformClientPlugin<WindsurfPayload, WindsurfQuota, WindsurfSettings> = {
  id: "windsurf",
  displayName: "Windsurf",
  shortName: "Windsurf",
  route: "windsurf",
  brandColorLight: "#0D9488",
  brandColorDark: "#2DD4BF",
  brandSoftBg: "rgba(13, 148, 136, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "TEAM", label: "Team" },
    { value: "ULTIMATE", label: "Ultimate" },
    { value: "PRO", label: "Pro" },
    { value: "TRIAL", label: "Trial" },
    { value: "FREE", label: "Free" },
  ],
  shortHint: "Devin / Firebase",
  get localImportDesc() {
    return t("windsurf:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("windsurf:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("windsurf:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("windsurf:plugin.isolationHint");
  },
  supportsExtensionsIsolation: true,
  get refreshProfileTags() {
    return [
      t("windsurf:plugin.refreshTagDevin"),
      t("windsurf:plugin.refreshTagCredits"),
      t("windsurf:plugin.refreshTagFirebase"),
    ];
  },
  get refreshTransportDesc() {
    return t("windsurf:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("windsurf:plugin.refreshSkipRuleDesc");
  },
  get autoGuardSwitchDesc() {
    return t("windsurf:plugin.autoGuardSwitchDesc");
  },
  clientPathEntries: [{ key: "windsurf", label: "Windsurf" }],
  order: 85,
  defaultPinned: false,
  renderIcon: (props) => <WindsurfIcon {...props} />,
  renderAccountCard: (ctx) => <WindsurfAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = acc.identity || p.email || p.name || acc.id;
    const chips = q?.hasUsage ? [{ label: "Prompt", pct: q.isUnlimited ? 100 : q.remainingPercent }] : [];
    return {
      platform: "windsurf",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited ? t("windsurf:common.unlimited") : q?.hasUsage ? t("windsurf:common.remainingPct", { pct: q.remainingPercent }) : t("windsurf:common.pendingRefresh"),
      warning: acc.requiresReauth ? acc.reauthReason || t("windsurf:common.reauthNeeded") : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = acc.identity || p.email || p.name || acc.id;
    const summary = q?.isUnlimited ? t("windsurf:common.unlimited") : q?.hasUsage ? t("windsurf:common.remainingPct", { pct: q.remainingPercent }) : t("windsurf:common.pendingRefresh");
    return {
      platform: "windsurf",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("windsurf:common.reauthNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <WindsurfDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveWindsurfSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingWindsurfBody ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <WindsurfPasswordLoginExtra ctx={ctx} />,
};
