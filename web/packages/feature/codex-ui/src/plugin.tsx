import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AIPlatformClientPlugin, CompactQuotaChip } from "@motehalo/ai-sdk";
import { formatLiveQuotaTooltip, maskIdentity, resolveAccountAuthAlert } from "@motehalo/ai-sdk";
import { CodexAccountCard } from "./components/CodexAccountCard";
import { CodexDetailBody } from "./components/CodexDetailBody";
import { CodexIcon } from "./CodexIcon";
import { CodexRefreshStrategyExtra } from "./CodexRefreshStrategyExtra";
import { CodexRevProxyCard } from "./revproxy/CodexRevProxyCard";
import { CodexRevProxyMoreMenuItem, CodexRevProxyPopoverEntry } from "./revproxy/CodexRevProxyHost";
import { CodexWakeupToolbarExtra } from "./wakeup/CodexWakeupToolbarExtra";
import {
  ActiveCodexSummary,
  CodexApiKeyImportForm,
  CodexApiKeyMetaExtra,
  CodexAutoGuardSection,
  CodexLinkageSection,
  FloatingCodexBody,
} from "./CodexOverviewAndFloating";
import {
  codexPlanLabel,
  codexPriorBudgetFallback,
  getCodexWindowLabels,
  getEffectiveCodexQuota,
  isCodexDisabled,
} from "./codexHelpers";
import {
  DefaultCodexSmartRefreshSettings,
  type CodexPayload,
  type CodexQuota,
  type CodexSettings,
} from "./types";

export const codexAIPlugin: AIPlatformClientPlugin<CodexPayload, CodexQuota, CodexSettings> = {
  id: "codex",
  displayName: "Codex",
  shortName: "Codex",
  route: "codex",
  brandColorLight: "#10A37F",
  brandColorDark: "#34D399",
  brandSoftBg: "rgba(16, 163, 127, 0.12)",
  get usageMenuLabel() { return t("codex:plugin.usageMenuLabel"); },
  get usagePeriodLabel() { return t("codex:plugin.usagePeriodLabel"); },
  get usagePeriodPresetLabel() { return t("codex:plugin.usagePeriodPresetLabel"); },
  get usageQuotaSectionTitle() { return t("codex:plugin.usageQuotaSectionTitle"); },
  usagePriorBudgetFallback: codexPriorBudgetFallback,
  tierFilterOptions: [
    { value: "PRO", label: "PRO / PLUS" },
    { value: "ENTERPRISE", get label() { return t("codex:plugin.tierEnterprise"); } },
    { value: "FREE", label: "FREE" },
    { value: "API_KEY", label: "API Key" },
  ],
  shortHint: "OAuth / Key",
  get localImportDesc() { return t("codex:plugin.localImportDesc"); },
  get tokenImportPlaceholder() { return t("codex:plugin.tokenImportPlaceholder"); },
  get oauthButtonLabel() { return t("codex:plugin.oauthButtonLabel"); },
  supportsManualOAuthCallback: true,
  get oauthNote() { return t("codex:plugin.oauthNote"); },
  get isolationHint() { return t("codex:plugin.isolationHint"); },
  supportsCliInstance: true,
  cliInstanceLabel: "Codex CLI",
  supportsExtensionsIsolation: false,
  get launchRestartDesc() { return t("codex:plugin.launchRestartDesc"); },
  launchCliCommand: "codex",
  get refreshProfileTags() {
    return [
      t("codex:plugin.refreshTagCli"),
      t("codex:plugin.refreshTagLocal"),
      t("codex:plugin.refreshTagSmart"),
      t("codex:plugin.refreshTagPlan"),
    ];
  },
  get refreshTransportDesc() { return t("codex:plugin.refreshTransportDesc"); },
  get refreshSkipRuleDesc() { return t("codex:plugin.refreshSkipRuleDesc"); },
  clientPathEntries: [{ key: "codex", label: "Codex" }],
  getAccountMetaTitle: (acc) =>
    acc.payload?.authMode === "apikey" ? t("codex:plugin.editApiKeyTitle") : undefined,
  order: 10,
  defaultPinned: true,
  renderIcon: (props) => <CodexIcon {...props} />,
  renderAccountCard: (ctx) => <CodexAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const isApiKey = p.authMode === "apikey";
    const disabled = isCodexDisabled(acc);
    const eff = getEffectiveCodexQuota(acc.quota, ctx.nowMs);
    const winLabels = getCodexWindowLabels(acc.quota, ctx.nowMs);
    const chips: CompactQuotaChip[] = [];
    if (eff?.hourly) {
      chips.push({
        label: winLabels.hourlyShort,
        pct: eff.hourly.percentage,
        hint: eff.hourly.resetLabel,
        tooltip: formatLiveQuotaTooltip(eff.hourly.live),
      });
    }
    if (eff?.weekly) {
      chips.push({
        label: winLabels.weeklyShort,
        pct: eff.weekly.percentage,
        hint: eff.weekly.resetLabel,
        tooltip: formatLiveQuotaTooltip(eff.weekly.live),
      });
    }
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const authAlert =
      !isApiKey && !p.deviceRestricted
        ? resolveAccountAuthAlert({
            requiresReauth: acc.requiresReauth,
            reauthReason: acc.reauthReason,
            quotaError: acc.quotaError,
            tokenRevoked: p.tokenRevoked,
            platformLabel: "Codex",
          })
        : null;
    return {
      platform: "codex",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: codexPlanLabel(acc),
      isActive: ctx.isActive,
      chips,
      creditsText: isApiKey ? `API Key ${p.apiKeyMasked || ""}` : undefined,
      warning: disabled
        ? p.disabledReason || t("codex:plugin.disabledFallback")
        : authAlert
          ? authAlert.summary
          : acc.quotaError,
      canRefresh: !isApiKey,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isApiKey = p.authMode === "apikey";
    const disabled = isCodexDisabled(acc);
    const eff = getEffectiveCodexQuota(q, ctx.nowMs);
    const winLabels = getCodexWindowLabels(q, ctx.nowMs);
    const summaryParts: string[] = [];
    if (eff?.hourly) summaryParts.push(`${winLabels.hourlyShort} ${eff.hourly.percentage}%`);
    if (eff?.weekly) summaryParts.push(`${winLabels.weeklyShort} ${eff.weekly.percentage}%`);
    const summary = isApiKey
      ? `API Key ${p.apiKeyMasked || ""}`
      : summaryParts.length > 0
        ? summaryParts.join(" · ")
        : t("codex:plugin.pendingRefresh");
    const hTip = eff?.hourly?.live ? formatLiveQuotaTooltip(eff.hourly.live) : "";
    const wTip = eff?.weekly?.live ? formatLiveQuotaTooltip(eff.weekly.live) : "";
    const codexTips = [
      hTip ? `${winLabels.hourlyShort}: ${hTip}` : "",
      wTip ? `${winLabels.weeklyShort}: ${wTip}` : "",
    ]
      .filter(Boolean)
      .join("\n");
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const authAlert =
      !isApiKey && !p.deviceRestricted
        ? resolveAccountAuthAlert({
            requiresReauth: acc.requiresReauth,
            reauthReason: acc.reauthReason,
            quotaError: acc.quotaError,
            tokenRevoked: p.tokenRevoked,
            platformLabel: "Codex",
          })
        : null;
    return {
      platform: "codex",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: codexPlanLabel(acc),
      quotaSummary: summary,
      quotaTooltip: codexTips || undefined,
      quotaPercent: isApiKey ? undefined : eff && eff.minPercentage >= 0 ? eff.minPercentage : undefined,
      resetHint: eff?.hourly?.resetLabel || eff?.weekly?.resetLabel,
      statusWarn: disabled
        ? p.disabledReason || t("codex:plugin.disabledFallback")
        : authAlert
          ? authAlert.summary
          : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: !isApiKey,
    };
  },
  renderDetailBody: (ctx) => <CodexDetailBody ctx={ctx} />,
  renderAccountMetaExtra: (ctx) => <CodexApiKeyMetaExtra ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCodexSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCodexBody ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <CodexWakeupToolbarExtra ctx={ctx} />,
  renderLeadingGridCard: (ctx) => <CodexRevProxyCard ctx={ctx} />,
  renderMoreMenuExtra: (ctx) => <CodexRevProxyMoreMenuItem ctx={ctx} />,
  renderPopoverLeadingEntry: (ctx) => <CodexRevProxyPopoverEntry ctx={ctx} />,
  renderImportTab: (ctx) => <CodexApiKeyImportForm ctx={ctx} />,
  renderAutoGuardSection: (ctx) => <CodexAutoGuardSection ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <CodexLinkageSection ctx={ctx} />,
  renderRefreshStrategyExtra: ({ settings, disabled, onChange }) => (
    <CodexRefreshStrategyExtra settings={settings} disabled={disabled} onChange={onChange} />
  ),
  resolveRefreshPresetPatch: (mode, current) => {
    const baseSmart = current.smartRefresh ?? DefaultCodexSmartRefreshSettings;
    if (mode === "hybrid") {
      return {
        refreshPlanFilter: [],
        smartRefresh: { ...DefaultCodexSmartRefreshSettings, enabled: true },
      };
    }
    if (mode === "remote_first") {
      return {
        refreshPlanFilter: [],
        smartRefresh: {
          enabled: true,
          drop5hPct: 8,
          dropWeeklyPct: 2,
          minCooldownSeconds: 90,
          maxHourlyRefreshes: 20,
        },
      };
    }
    return {
      refreshPlanFilter: [],
      smartRefresh: { ...baseSmart, enabled: false },
    };
  },
};
