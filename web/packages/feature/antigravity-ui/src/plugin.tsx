import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { formatLiveQuotaTooltip, maskIdentity } from "@motehalo/ai-sdk";
import { AntigravityAccountCard } from "./AntigravityAccountCard";
import { AntigravityDetailBody } from "./AntigravityDetailBody";
import { AntigravityIcon } from "./AntigravityIcon";
import { AntigravityInlineAlertActions } from "./cli/AntigravityInlineAlertActions";
import {
  ActiveAntigravitySummary,
  AntigravityFloatingHost,
  AntigravityLinkageSection,
  FloatingAntigravityBody,
} from "./AntigravityOverviewAndFloating";
import { AntigravitySmartRefreshCard } from "./AntigravitySmartRefreshCard";
import {
  antigravityPriorBudgetFallback,
  formatAntigravityTier,
  getEffectiveAntigravityQuota,
  isAntigravityDisabled,
} from "./antigravityHelpers";
import {
  AntigravitySmartRefreshPresets,
  DefaultAntigravitySmartRefreshSettings,
  type AntigravityPayload,
  type AntigravityQuota,
  type AntigravitySettings,
} from "./types";

export const antigravityAIPlugin: AIPlatformClientPlugin<
  AntigravityPayload,
  AntigravityQuota,
  AntigravitySettings
> = {
  id: "antigravity",
  displayName: "Antigravity",
  shortName: "AG",
  route: "antigravity",
  brandColorLight: "#2563EB",
  brandColorDark: "#60A5FA",
  brandSoftBg: "rgba(37, 99, 235, 0.12)",
  get usageMenuLabel() {
    return t("antigravity:plugin.usageMenuLabel");
  },
  get usagePeriodLabel() {
    return t("antigravity:plugin.usagePeriodLabel");
  },
  get usagePeriodPresetLabel() {
    return t("antigravity:plugin.usagePeriodPresetLabel");
  },
  get usageQuotaSectionTitle() {
    return t("antigravity:plugin.usageQuotaSectionTitle");
  },
  get usageSmartRefreshNote() {
    return t("antigravity:plugin.usageSmartRefreshNote");
  },
  hideUsageSourceBadge: true,
  usagePriorBudgetFallback: antigravityPriorBudgetFallback,
  tierFilterOptions: [
    { value: "ULTRA", label: "ULTRA 20X" },
    { value: "ULTRA_LITE", label: "ULTRA 5X" },
    { value: "PRO", label: "PRO" },
    { value: "FREE", label: "FREE" },
  ],
  shortHint: "Google",
  get localImportDesc() {
    return t("antigravity:plugin.localImportDesc");
  },
  get tokenImportPlaceholder() {
    return t("antigravity:plugin.tokenImportPlaceholder");
  },
  get oauthButtonLabel() {
    return t("antigravity:plugin.oauthButtonLabel");
  },
  supportsManualOAuthCallback: true,
  get oauthNote() {
    return t("antigravity:plugin.oauthNote");
  },
  get isolationHint() {
    return t("antigravity:plugin.isolationHint");
  },
  instanceVariantOptions: [
    { value: "desktop", label: "Antigravity Desktop" },
    { value: "ide", label: "Antigravity IDE" },
  ],
  supportsCliInstance: true,
  cliInstanceLabel: "Antigravity CLI (agy)",
  supportsExtensionsIsolation: true,
  get launchRestartDesc() {
    return t("antigravity:plugin.launchRestartDesc");
  },
  launchCliCommand: "agy",
  get refreshProfileTags() {
    return [
      t("antigravity:plugin.tagReadonly"),
      t("antigravity:plugin.tagNoBgPoll"),
      t("antigravity:plugin.tagLocalEst"),
    ];
  },
  get refreshTransportDesc() {
    return t("antigravity:plugin.refreshTransportDesc");
  },
  get refreshSkipRuleDesc() {
    return t("antigravity:plugin.refreshSkipRuleDesc");
  },
  clientPathEntries: [
    { key: "antigravity", label: "Antigravity Desktop" },
    { key: "antigravity_ide", label: "Antigravity IDE" },
    { key: "antigravity_cli", label: "Antigravity CLI (agy)" },
  ],
  order: 20,
  defaultPinned: true,
  renderIcon: (props) => <AntigravityIcon {...props} />,
  renderAccountCard: (ctx) => <AntigravityAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const disabled = isAntigravityDisabled(acc);
    const eff = getEffectiveAntigravityQuota(q?.buckets, ctx.nowMs, { isForbidden: q?.isForbidden });
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const warning = disabled
      ? p.disabledReason || t("antigravity:plugin.disabled")
      : acc.requiresReauth || q?.isForbidden
        ? acc.quotaError || t("antigravity:plugin.verifyNeeded")
        : acc.quotaError || (p.pendingOAuth ? t("antigravity:plugin.pendingOAuth") : undefined);
    return {
      platform: "antigravity",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: formatAntigravityTier(q?.subscriptionTier),
      isActive: ctx.isActive,
      chips: eff.buckets.slice(0, 3).map(({ bucket, effective }) => ({
        label: bucket.label.replace(/\s*·\s*/g, " "),
        pct: effective.percentage,
        hint: effective.resetLabel,
        tooltip: formatLiveQuotaTooltip(effective.live),
      })),
      warning,
      alertAction: warning ? (
        <AntigravityInlineAlertActions account={acc} ctx={ctx} testIdPrefix="compact-ag" />
      ) : undefined,
      canRefresh: !p.pendingOAuth,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const disabled = isAntigravityDisabled(acc);
    const eff = getEffectiveAntigravityQuota(q?.buckets, ctx.nowMs, { isForbidden: q?.isForbidden });
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const summary =
      eff.buckets.length > 0
        ? eff.buckets
            .slice(0, 2)
            .map(({ bucket, effective }) => `${bucket.label} ${effective.percentage}%`)
            .join(" · ")
        : p.pendingOAuth
          ? t("antigravity:plugin.pendingOAuth")
          : q?.isForbidden
            ? t("antigravity:plugin.accountVerifyNeeded")
            : t("antigravity:plugin.pendingRefresh");
    const agTips = eff.buckets
      .map(({ bucket, effective }) => {
        const tip = formatLiveQuotaTooltip(effective.live);
        return tip ? `${bucket.label}: ${tip}` : "";
      })
      .filter(Boolean)
      .join("\n");
    const statusWarn = disabled
      ? p.disabledReason || t("antigravity:plugin.disabled")
      : acc.requiresReauth || q?.isForbidden
        ? acc.quotaError || t("antigravity:plugin.verifyNeeded")
        : acc.quotaError || (p.pendingOAuth ? t("antigravity:plugin.pendingOAuth") : undefined);
    return {
      platform: "antigravity",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: formatAntigravityTier(q?.subscriptionTier),
      quotaSummary: summary,
      quotaTooltip: agTips || undefined,
      quotaPercent: eff.minPercentage >= 0 ? eff.minPercentage : undefined,
      resetHint: eff.buckets[0]?.effective.resetLabel,
      statusWarn,
      alertAction: statusWarn ? (
        <AntigravityInlineAlertActions account={acc} ctx={ctx} testIdPrefix="table-ag" />
      ) : undefined,
      isActive: ctx.isActive,
      canRefresh: !p.pendingOAuth,
    };
  },
  renderDetailBody: (ctx) => <AntigravityDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveAntigravitySummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingAntigravityBody ctx={ctx} />,
  renderFloatingExtra: (ctx) => <AntigravityFloatingHost ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <AntigravityLinkageSection ctx={ctx} />,
  renderRefreshStrategyExtra: ({ settings, disabled, onChange }) => (
    <div className="flex flex-col gap-3">
      <div
        data-testid="antigravity-cli-only-notice"
        className="rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("antigravity:plugin.cliOnlyTitle")}
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("antigravity:plugin.cliOnlyDesc")}
        </div>
      </div>
      <AntigravitySmartRefreshCard
        value={settings.smartRefresh ?? DefaultAntigravitySmartRefreshSettings}
        disabled={disabled}
        onChange={(smartRefresh, debounce) => onChange({ smartRefresh }, debounce)}
      />
    </div>
  ),
  resolveRefreshPresetPatch: (mode, current) => {
    const baseSmart = current.smartRefresh ?? DefaultAntigravitySmartRefreshSettings;
    if (mode === "local_first") {
      return {
        smartRefresh: {
          ...DefaultAntigravitySmartRefreshSettings,
          ...AntigravitySmartRefreshPresets.conservative,
          enabled: false,
          profile: "conservative",
        },
      };
    }
    if (mode === "hybrid") {
      return {
        smartRefresh: {
          ...DefaultAntigravitySmartRefreshSettings,
          ...AntigravitySmartRefreshPresets.conservative,
          enabled: true,
          profile: "conservative",
        },
      };
    }
    if (mode === "remote_first") {
      return {
        smartRefresh: {
          ...DefaultAntigravitySmartRefreshSettings,
          ...AntigravitySmartRefreshPresets.sensitive,
          enabled: true,
          profile: "sensitive",
        },
      };
    }
    return {
      smartRefresh: { ...baseSmart, enabled: false },
    };
  },
};
