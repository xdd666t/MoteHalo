import { useEffect } from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { t } from "@motehalo/core-i18n";
import {
  filterAccountProjections,
  hasActiveAccountFilter,
  resolveEffectiveProjection,
  type AccountTabFilterState,
} from "./filters";
import { maskIdentity } from "./formatters";
import type {
  AccountProjection,
  GlobalAISettings,
  OverviewPlatformCard,
  PlatformDescriptor,
  PlatformQuotaStrategyEntry,
  QuotaRefreshStrategySettings,
} from "./types";

export const DefaultGlobalAISettings: GlobalAISettings = {
  privacyMode: false,
  customClientPaths: {},
  displayCurrency: "USD",
  pricingMode: "standard",
  scheduledPollingResetV1: true,
  platformDefaultModeMigratedV1: true,
  localFirstZeroAutoMigratedV1: true,
  refreshStrategy: {
    mode: "hybrid",
    activeRefreshMinutes: 0,
    autoRefreshMinutes: 0,
    foregroundRefreshEnabled: true,
    quietHoursEnabled: false,
    quietHoursStart: "00:00",
    quietHoursEnd: "07:00",
    resetDueAutoVerify: true,
    localPollSeconds: 20,
    budgetSourceMode: "auto",
    floorClampPct: 1,
    crossResetVirtualAnchor: true,
    remoteGapAntiPollution: true,
    lowQuotaPreGuardVerify: true,
    localCalcDebugLog: false,
    tokenKeepaliveEnabled: true,
    platformAutoRefresh: {},
    platformLiveProjection: {},
  },
  autoBackup: {
    enabled: false,
    intervalHours: 24,
    retentionDays: 15,
    maxCount: 20,
    format: "vault",
  },
  wakeupRiskAccepted: false,
};

export function resolvePlatformRefreshStrategy(
  settings: GlobalAISettings | undefined,
  descriptor: Pick<PlatformDescriptor, "id" | "defaultAutoRefreshDisabled" | "defaultPollingOffInHybrid" | "defaultStrategyMode">,
): PlatformQuotaStrategyEntry {
  const saved = settings?.platformStrategies?.[descriptor.id];
  if (saved) {
    return {
      ...saved,
      strategy: { ...DefaultGlobalAISettings.refreshStrategy, ...saved.strategy },
      pricingMode: saved.pricingMode ?? "standard",
    };
  }

  const legacy = !settings?.platformStrategiesMigratedV1;
  const legacyStrat = legacy ? settings?.refreshStrategy : undefined;
  let base: QuotaRefreshStrategySettings = legacyStrat ?? DefaultGlobalAISettings.refreshStrategy;
  if (
    descriptor.defaultStrategyMode === "local_first" &&
    (!legacyStrat || !legacyStrat.mode || legacyStrat.mode === "hybrid")
  ) {
    base = {
      ...base,
      mode: "local_first",
      foregroundRefreshEnabled: false,
      activeRefreshMinutes: 0,
      autoRefreshMinutes: 0,
      resetDueAutoVerify: false,
      localPollSeconds: 10,
      platformAutoRefresh: { [descriptor.id]: false },
      platformLiveProjection: { [descriptor.id]: true },
    };
  }
  const defaultPreset = base.mode === "hybrid" || base.mode === "local_first";
  const strategy = defaultPreset && descriptor.defaultPollingOffInHybrid
    ? { ...base, foregroundRefreshEnabled: false, activeRefreshMinutes: 0, autoRefreshMinutes: 0, resetDueAutoVerify: false }
    : base;
  return {
    strategy: defaultPreset && (descriptor.defaultAutoRefreshDisabled || strategy.mode === "local_first")
      ? { ...strategy, platformAutoRefresh: { [descriptor.id]: false } }
      : strategy,
    customProfile: legacy ? settings?.quotaRefreshCustomProfile : undefined,
    pricingMode: resolvePlatformPricingMode(settings, descriptor.id),
  };
}

export function resolvePlatformPricingMode(settings: GlobalAISettings | undefined, platform: string): "standard" | "promo" {
  return settings?.platformStrategies?.[platform]?.pricingMode
    ?? (settings?.platformStrategiesMigratedV1 ? "standard" : settings?.pricingMode ?? "standard");
}

export function resolvePlatformDisplayCurrency(
  settings: GlobalAISettings | undefined,
  descriptor: Pick<PlatformDescriptor, "id" | "defaultCurrency"> | string,
): string {
  const id = (typeof descriptor === "string" ? descriptor : descriptor.id).trim().toLowerCase();
  const saved = settings?.platformStrategies?.[id]?.displayCurrency?.trim().toUpperCase();
  if (saved) return saved;
  if (typeof descriptor !== "string") {
    const fallback = descriptor.defaultCurrency?.trim().toUpperCase();
    if (fallback) return fallback;
  }
  return "USD";
}

export function isPlatformAutoRefreshEnabled(
  strategy: QuotaRefreshStrategySettings,
  descriptor: Pick<PlatformDescriptor, "id" | "defaultAutoRefreshDisabled">,
): boolean {
  return strategy.mode !== "manual_only" &&
    (strategy.platformAutoRefresh?.[descriptor.id] ?? (strategy.mode === "remote_first" || !descriptor.defaultAutoRefreshDisabled));
}

export function isTokenKeepaliveEnabled(strategy: QuotaRefreshStrategySettings): boolean {
  return strategy.tokenKeepaliveEnabled ?? true;
}

export interface UnifiedRecommendedAccount {
  readonly id: string;
  readonly label: string;
  readonly tier: string;
  readonly reason: string;
}

export interface QuickSwitcherAccountRow {
  readonly id: string;
  readonly label: string;
  readonly plan?: string;
  readonly quotaSummary: string;
  readonly pct: number | null;
  readonly active: boolean;
}

export interface PlatformQuickViewOptions {
  readonly tabFilter?: AccountTabFilterState;
  readonly currentFirst?: boolean;
  readonly privacyMode: boolean;
  readonly nowMs?: number;
}

export interface PlatformQuickViewModel {
  readonly platform: string;
  readonly totalCount: number;
  readonly scopedCount: number;
  readonly filterScoped: boolean;
  readonly visibleKeys: readonly string[];
  readonly recommended: UnifiedRecommendedAccount | null;
  readonly emptyRecommendationHint: string;
  readonly accountRows: readonly QuickSwitcherAccountRow[];
}

function genericTierRank(tierKey: string, planLabel: string): number {
  const raw = `${tierKey} ${planLabel}`.toLowerCase().trim();
  if (raw.includes("ultra") || raw.includes("max") || raw.includes("enterprise") || raw.includes("flagship")) return 5;
  if (raw.includes("team") || raw.includes("business") || raw.includes("pro_plus") || raw.includes("pro+")) return 4;
  if (raw.includes("pro") || raw.includes("plus")) return 3;
  if (raw.includes("api")) return 2;
  if (raw.includes("free")) return 1;
  return 0;
}

function compareRecommendationCandidates(a: AccountProjection, b: AccountProjection): number {
  if (a.score !== b.score) return b.score - a.score;
  const secA = a.secondaryScore ?? 0;
  const secB = b.secondaryScore ?? 0;
  if (secA !== secB) return secB - secA;
  const tierDiff = genericTierRank(b.tierKey, b.planLabel) - genericTierRank(a.tierKey, a.planLabel);
  if (tierDiff !== 0) return tierDiff;
  return (a.priority ?? 0) - (b.priority ?? 0);
}

function resolveEmptyHint(filterScoped: boolean, totalCount: number): string {
  if (filterScoped) return t("aiSdk:quickView.emptyFilterScoped");
  if (totalCount <= 1) return t("aiSdk:quickView.emptyFewAccounts");
  return t("aiSdk:quickView.emptyAlreadyBest");
}

export function resolvePlatformQuickView(
  card: OverviewPlatformCard,
  opts: PlatformQuickViewOptions,
): PlatformQuickViewModel {
  const { tabFilter, currentFirst = true, privacyMode } = opts;
  const nowMs = opts.nowMs ?? Date.now();
  const filterScoped = Boolean(tabFilter && hasActiveAccountFilter(tabFilter));
  const scoped = tabFilter
    ? filterAccountProjections(card.accounts, tabFilter, {
        activeAccountId: card.activeAccountId,
        currentFirst,
        nowMs,
      })
    : card.accounts.map((a) => resolveEffectiveProjection(a, nowMs));

  const activeId = card.activeAccountId ?? "";
  const activeRaw = card.accounts.find((a) => a.id === activeId) ?? card.summary.activeAccount;
  const activeProj = activeRaw ? resolveEffectiveProjection(activeRaw, nowMs) : undefined;
  const activeScore = activeProj?.score ?? -1;

  // 在筛选范围内挑选最优推荐备号（与后端 tray.pickRecommendedProjection 严格同口径）
  const isEligibleCandidate = (a: AccountProjection) =>
    a.id !== activeId && a.canSwitch && Boolean(a.eligibleForAuto) && a.health !== "abnormal";
  const candidates = scoped.filter(isEligibleCandidate);
  const sortedCandidates = [...candidates].sort(compareRecommendationCandidates);
  const best = sortedCandidates[0];
  let recommended: UnifiedRecommendedAccount | null = null;
  if (best && (best.score > activeScore || !activeProj || activeProj.health === "abnormal")) {
    recommended = {
      id: best.id,
      label: maskIdentity(best.title, privacyMode),
      tier: best.planLabel,
      reason: best.recommendReason || best.primaryMetric || t("aiSdk:quickView.defaultReason"),
    };
  } else if (!filterScoped && card.summary.recommended) {
    const rec = resolveEffectiveProjection(card.summary.recommended, nowMs);
    if (isEligibleCandidate(rec) && (rec.score > activeScore || !activeProj || activeProj.health === "abnormal")) {
      recommended = {
        id: rec.id,
        label: maskIdentity(rec.title, privacyMode),
        tier: rec.planLabel,
        reason: rec.recommendReason || rec.primaryMetric || t("aiSdk:quickView.defaultReason"),
      };
    }
  }

  const accountRows: QuickSwitcherAccountRow[] = scoped.map((a) => ({
    id: a.id,
    label: maskIdentity(a.title, privacyMode),
    plan: a.planLabel || undefined,
    quotaSummary: a.primaryMetric || a.secondaryMetric || t("aiSdk:quickView.pendingRefresh"),
    pct: typeof a.remainingPct === "number" ? a.remainingPct : null,
    active: a.id === activeId,
  }));

  return {
    platform: card.descriptor.id,
    totalCount: card.accounts.length,
    scopedCount: scoped.length,
    filterScoped,
    visibleKeys: scoped.map((a) => `${card.descriptor.id}:${a.id}`),
    recommended,
    emptyRecommendationHint: resolveEmptyHint(filterScoped, card.accounts.length),
    accountRows,
  };
}

/**
 * 窗口重新获得焦点或回到前台时，从后端同步 OperationTrace 持久化键（保障主窗口与任务栏浮窗实时一致）。
 */
export function useTraceSyncOnWindowActivate(
  env: AppEnvironment,
  onSynced?: () => void,
): void {
  useEffect(() => {
    const sync = () => {
      void env.traceManager
        .hydrateFromBackend()
        .then(() => onSynced?.())
        .catch(() => {});
    };
    const onVis = () => {
      if (document.visibilityState === "visible") sync();
    };
    window.addEventListener("focus", sync);
    document.addEventListener("visibilitychange", onVis);
    return () => {
      window.removeEventListener("focus", sync);
      document.removeEventListener("visibilitychange", onVis);
    };
  }, [env.traceManager, onSynced]);
}
