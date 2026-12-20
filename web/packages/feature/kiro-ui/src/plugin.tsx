import "./locales/zh-CN";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { formatCredits, maskIdentity } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";
import { KiroAccountCard } from "./KiroAccountCard";
import { KiroCreditsLedgerTab } from "./KiroCreditsLedgerTab";
import { KiroDetailBody } from "./KiroDetailBody";
import { KiroIcon } from "./KiroIcon";
import { ActiveKiroSummary, FloatingKiroBody, KiroOAuthConfigExtra } from "./KiroOverviewAndFloating";
import type { KiroPayload, KiroQuota, KiroSettings } from "./types";

export const kiroAIPlugin: AIPlatformClientPlugin<KiroPayload, KiroQuota, KiroSettings> = {
  id: "kiro",
  displayName: "Kiro",
  shortName: "Kiro",
  route: "kiro",
  brandColorLight: "#7C3AED",
  brandColorDark: "#A78BFA",
  brandSoftBg: "rgba(124, 58, 237, 0.12)",
  get usageMenuLabel() {
    return t("kiro:plugin.usageMenuLabel");
  },
  defaultUsageMetricMode: "credits_ledger",
  tierFilterOptions: [
    { value: "PRO", label: "PRO / PRO+" },
    { value: "ENTERPRISE", label: "Enterprise / Power" },
    { value: "TRIAL", label: "Free Trial" },
    { value: "FREE", label: "FREE" },
  ],
  shortHint: "Social / IdC",
  get localImportDesc() {
    return t("kiro:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("kiro:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("kiro:plugin.oauthButtonLabel");
  },
  get isolationHint() {
    return t("kiro:plugin.isolationHint");
  },
  supportsExtensionsIsolation: true,
  get refreshProfileTags() {
    return [
      t("kiro:plugin.refreshTagLedger"),
      t("kiro:plugin.refreshTagBonus"),
      t("kiro:plugin.refreshTagSuspended"),
    ];
  },
  get refreshTransportDesc() {
    return t("kiro:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("kiro:plugin.refreshSkipRuleDesc");
  },
  get autoGuardSwitchDesc() {
    return t("kiro:plugin.autoGuardSwitchDesc");
  },
  clientPathEntries: [{ key: "kiro", label: "Kiro" }],
  order: 60,
  defaultPinned: false,
  renderIcon: (props) => <KiroIcon {...props} />,
  renderAccountCard: (ctx) => <KiroAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isBanned = acc.status === "banned" || acc.status === "disabled";
    const chips = q?.hasCredits
      ? [
          {
            label: "Credits",
            pct: q.remainingPercent,
            hint: `${formatCredits(q.creditsRemaining)}/${formatCredits(q.creditsTotal)}`,
          },
        ]
      : [];
    const rawIdentity = acc.identity || p.userId || acc.id;
    return {
      platform: "kiro",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (q?.planName || q?.planTier || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: isBanned ? t("kiro:common.suspended") : t("kiro:common.pendingRefresh"),
      warning: isBanned
        ? p.statusReason || t("kiro:common.accountSuspended")
        : acc.requiresReauth
          ? acc.reauthReason || t("kiro:common.reauthNeeded")
          : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isBanned = acc.status === "banned" || acc.status === "disabled";
    const summary = isBanned
      ? t("kiro:common.accountSuspended")
      : q?.hasCredits
        ? `${formatCredits(q.creditsRemaining)} / ${formatCredits(q.creditsTotal)} Credits (${q.remainingPercent}%)`
        : t("kiro:common.pendingRefresh");
    const rawIdentity = acc.identity || p.userId || acc.id;
    return {
      platform: "kiro",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (q?.planName || q?.planTier || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasCredits ? q.remainingPercent : undefined,
      statusWarn: isBanned
        ? p.statusReason || t("kiro:common.accountSuspended")
        : acc.requiresReauth
          ? acc.reauthReason || t("kiro:common.reauthNeeded")
          : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <KiroDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveKiroSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingKiroBody ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <KiroOAuthConfigExtra ctx={ctx} />,
  renderUsageExtraTabs: (ctx) => [
    {
      id: "credits",
      label: t("kiro:plugin.creditsTabLabel"),
      replacesStandardViews: true,
      render: () => (
        <KiroCreditsLedgerTab
          dashboard={ctx.dashboard}
          loading={ctx.loading}
          preset={ctx.preset}
          accountKey={ctx.accountKey}
          privacyMode={ctx.privacyMode}
          onChangePreset={ctx.onChangePreset}
          onChangeAccount={ctx.onChangeAccount}
        />
      ),
    },
  ],
};
