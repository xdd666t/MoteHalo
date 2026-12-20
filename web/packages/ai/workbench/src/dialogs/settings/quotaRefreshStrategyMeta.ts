import { t } from "@motehalo/core-i18n";
import {
  DefaultGlobalAISettings,
  resolvePlatformRefreshStrategy,
  type GlobalAISettings,
  type PlatformDescriptor,
  type QuotaRefreshStrategySettings,
} from "@motehalo/ai-sdk";

export type QuotaRefreshMode = QuotaRefreshStrategySettings["mode"];
export type QuotaRefreshStrategyTab = "schedule" | "local";

export const QuotaRefreshModeBadges: Readonly<Record<QuotaRefreshMode, string>> = {
  get hybrid() { return t("aiWorkbench:refreshStrategy.badgeHybrid"); },
  get local_first() { return t("aiWorkbench:refreshStrategy.badgeLocalFirst"); },
  get remote_first() { return t("aiWorkbench:refreshStrategy.badgeRemoteFirst"); },
  get manual_only() { return t("aiWorkbench:refreshStrategy.badgeManualOnly"); },
  get custom() { return t("aiWorkbench:refreshStrategy.badgeCustom"); },
};

export const ModeMeta: readonly {
  readonly id: QuotaRefreshMode;
  readonly label: string;
  readonly shortLabel: string;
  readonly hint: string;
}[] = [
  {
    id: "hybrid",
    get label() { return t("aiWorkbench:refreshStrategy.modeHybridLabel"); },
    get shortLabel() { return t("aiWorkbench:refreshStrategy.badgeHybrid"); },
    get hint() { return t("aiWorkbench:refreshStrategy.modeHybridHint"); },
  },
  {
    id: "local_first",
    get label() { return t("aiWorkbench:refreshStrategy.modeLocalFirstLabel"); },
    get shortLabel() { return t("aiWorkbench:refreshStrategy.badgeLocalFirst"); },
    get hint() { return t("aiWorkbench:refreshStrategy.modeLocalFirstHint"); },
  },
  {
    id: "remote_first",
    get label() { return t("aiWorkbench:refreshStrategy.modeRemoteFirstLabel"); },
    get shortLabel() { return t("aiWorkbench:refreshStrategy.badgeRemoteFirst"); },
    get hint() { return t("aiWorkbench:refreshStrategy.modeRemoteFirstHint"); },
  },
  {
    id: "manual_only",
    get label() { return t("aiWorkbench:refreshStrategy.modeManualOnlyLabel"); },
    get shortLabel() { return t("aiWorkbench:refreshStrategy.badgeManualOnly"); },
    get hint() { return t("aiWorkbench:refreshStrategy.modeManualOnlyHint"); },
  },
  {
    id: "custom",
    get label() { return t("aiWorkbench:refreshStrategy.modeCustomLabel"); },
    get shortLabel() { return t("aiWorkbench:refreshStrategy.badgeCustom"); },
    get hint() { return t("aiWorkbench:refreshStrategy.modeCustomHint"); },
  },
];

export function normalizeStrategyTab(raw: string | undefined): QuotaRefreshStrategyTab {
  return raw === "local" ? raw : "schedule";
}

export function buildPresetStrategy(
  mode: Exclude<QuotaRefreshMode, "custom">,
  desc: PlatformDescriptor,
): QuotaRefreshStrategySettings {
  const defaults = DefaultGlobalAISettings.refreshStrategy;
  const base =
    mode === "hybrid" && desc.defaultPollingOffInHybrid
      ? { ...defaults, foregroundRefreshEnabled: false, activeRefreshMinutes: 0, autoRefreshMinutes: 0, resetDueAutoVerify: false }
      : defaults;
  switch (mode) {
    case "hybrid":
      return {
        ...base,
        mode: "hybrid",
        platformAutoRefresh: { [desc.id]: !desc.defaultAutoRefreshDisabled },
        platformLiveProjection: { [desc.id]: true },
      };
    case "local_first":
      return {
        ...defaults,
        mode: "local_first",
        foregroundRefreshEnabled: false,
        activeRefreshMinutes: 0,
        autoRefreshMinutes: 0,
        resetDueAutoVerify: false,
        localPollSeconds: 10,
        platformAutoRefresh: { [desc.id]: false },
        platformLiveProjection: { [desc.id]: true },
      };
    case "remote_first":
      return {
        ...defaults,
        mode: "remote_first",
        activeRefreshMinutes: 15,
        autoRefreshMinutes: 30,
        platformAutoRefresh: { [desc.id]: true },
        platformLiveProjection: { [desc.id]: true },
      };
    case "manual_only":
      return {
        ...defaults,
        mode: "manual_only",
        foregroundRefreshEnabled: false,
        resetDueAutoVerify: false,
        lowQuotaPreGuardVerify: false,
        platformAutoRefresh: { [desc.id]: false },
        platformLiveProjection: { [desc.id]: false },
      };
  }
}

export function resolveOverviewRefreshBadge(settings: GlobalAISettings, catalog: readonly PlatformDescriptor[]): string {
  const modes = new Set(catalog.map((desc) => resolvePlatformRefreshStrategy(settings, desc).strategy.mode));
  if (modes.size > 1) return t("aiWorkbench:refreshStrategy.badgeMulti");
  return QuotaRefreshModeBadges[modes.values().next().value ?? "hybrid"];
}

export type PendingPollingRiskConfirm =
  | { readonly kind: "active_refresh"; readonly minutes: number }
  | { readonly kind: "auto_refresh"; readonly minutes: number }
  | { readonly kind: "remote_first_preset" };

export function describePollingRisk(pending: PendingPollingRiskConfirm | null): {
  readonly title: string;
  readonly description: string;
  readonly confirmLabel: string;
} {
  if (!pending) {
    return { title: "", description: "", confirmLabel: t("aiWorkbench:refreshStrategy.riskConfirmEnable") };
  }
  if (pending.kind === "active_refresh") {
    return {
      title: t("aiWorkbench:refreshStrategy.riskActiveTitle"),
      description: t("aiWorkbench:refreshStrategy.riskActiveDesc", { minutes: pending.minutes }),
      confirmLabel: t("aiWorkbench:refreshStrategy.riskConfirmEnable"),
    };
  }
  if (pending.kind === "auto_refresh") {
    return {
      title: t("aiWorkbench:refreshStrategy.riskAutoTitle"),
      description: t("aiWorkbench:refreshStrategy.riskAutoDesc", { minutes: pending.minutes }),
      confirmLabel: t("aiWorkbench:refreshStrategy.riskConfirmEnable"),
    };
  }
  return {
    title: t("aiWorkbench:refreshStrategy.riskRemoteFirstTitle"),
    description: t("aiWorkbench:refreshStrategy.riskRemoteFirstDesc"),
    confirmLabel: t("aiWorkbench:refreshStrategy.riskConfirmSwitch"),
  };
}
