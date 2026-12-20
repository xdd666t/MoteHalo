import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
import { T3CodeAccountCard } from "./T3CodeAccountCard";
import { T3CodeDetailBody } from "./T3CodeDetailBody";
import { T3CodeIcon } from "./T3CodeIcon";
import {
  ActiveT3CodeSummary,
  FloatingT3CodeBody,
  T3CodeToolbarExtra,
} from "./T3CodeOverviewAndFloating";
import type { T3CodePayload, T3CodeQuota, T3CodeSettings } from "./types";

export const t3codeAIPlugin: AIPlatformClientPlugin<T3CodePayload, T3CodeQuota, T3CodeSettings> = {
  id: "t3code",
  displayName: "T3 Code",
  shortName: "T3 Code",
  route: "t3code",
  brandColorLight: "#7C3AED",
  brandColorDark: "#A78BFA",
  brandSoftBg: "rgba(124, 58, 237, 0.12)",
  get shortHint() {
    return t("t3code:plugin.shortHint");
  },
  get localImportDesc() {
    return t("t3code:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("t3code:plugin.tokenImportPlaceholder");
  },
  get isolationHint() {
    return t("t3code:plugin.isolationHint");
  },
  get refreshProfileTags() {
    return [
      t("t3code:plugin.refreshTagJwt"),
      t("t3code:plugin.refreshTagProvider"),
      t("t3code:plugin.refreshTagUsage"),
    ];
  },
  get refreshTransportDesc() {
    return t("t3code:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("t3code:plugin.refreshSkipRuleDesc");
  },
  get clientPathEntries() {
    return [{ key: "t3code", label: t("t3code:plugin.clientPathLabel") }];
  },
  order: 115,
  defaultPinned: false,
  renderIcon: (props) => <T3CodeIcon {...props} />,
  renderAccountCard: (ctx) => <T3CodeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.name || p.email || acc.displayName || acc.identity || acc.id;
    return {
      platform: "t3code",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "CLERK").toUpperCase(),
      isActive: ctx.isActive,
      chips: [],
      creditsText: q?.totalProviders ? `Provider ${q.boundProviders ?? 0}/${q.totalProviders}` : t("t3code:plugin.clerkSession"),
      warning: acc.requiresReauth ? acc.reauthReason || t("t3code:plugin.reimportNeeded") : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.name || p.email || acc.displayName || acc.identity || acc.id;
    return {
      platform: "t3code",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "CLERK").toUpperCase(),
      quotaSummary: q?.totalProviders ? `Provider ${q.boundProviders ?? 0}/${q.totalProviders}` : t("t3code:plugin.clerkSession"),
      statusWarn: acc.requiresReauth ? acc.reauthReason || t("t3code:plugin.reimportNeeded") : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <T3CodeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveT3CodeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingT3CodeBody ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <T3CodeToolbarExtra ctx={ctx} />,
};
