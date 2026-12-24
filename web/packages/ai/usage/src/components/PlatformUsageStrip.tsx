import React from "react";
import { Activity, ChevronRight, Zap } from "lucide-react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  cacheHitColor,
  formatCredits,
  formatCreditUnitRate,
  formatCycleShort,
  formatUsageMoney,
  formatUsagePresetShortLabel,
  formatUsagePresetTitle,
  formatUsageTokens,
  getAIPlatformPlugin,
  predictionSourceLabel,
  type AccountUsageSummary,
} from "@motehalo/ai-sdk";
import {
  CreditsLedgerUsageStrip,
  NoLocalLogsUsageStrip,
  TooltipCardFooter,
  TooltipMetricRow,
} from "./PlatformUsageStripVariants";

export interface PlatformUsageStripProps {
  readonly platform: string;
  readonly accountId: string;
  readonly tier?: string;
  readonly summary?: AccountUsageSummary;
  readonly currency?: string;
  readonly fxRate?: number;
  readonly testId?: string;
  readonly onOpenUsage?: () => void;
}

function genericPriorBudgetFallback(tier: string): number {
  const u = (tier || "").toUpperCase();
  if (u.includes("ULTRA")) return 200;
  if (u.includes("PRO") || u.includes("TEAM") || u.includes("PLUS")) return 60;
  return 20;
}

export const PlatformUsageStrip: React.FC<PlatformUsageStripProps> = ({
  platform,
  accountId,
  tier = "FREE",
  summary,
  currency = "USD",
  fxRate = 1,
  testId,
  onOpenUsage,
}) => {
  useAppLocale();
  const cleanPlatform = platform.trim().toLowerCase();
  const plugin = getAIPlatformPlugin(cleanPlatform);
  const platformLabel = plugin?.displayName ?? platform;
  const metricMode = summary?.metricMode || plugin?.defaultUsageMetricMode || "usd_budget";
  const periodLabel = summary?.periodLabel || plugin?.usagePeriodLabel || t("aiUsage:strip.defaultPeriod");
  const resolvedTestId = testId || `${cleanPlatform}-usage-strip-${accountId}`;

  if (metricMode === "credits_ledger") {
    return (
      <CreditsLedgerUsageStrip
        platformLabel={platformLabel}
        summary={summary}
        resolvedTestId={resolvedTestId}
        onOpenUsage={onOpenUsage}
      />
    );
  }

  if (summary?.syncStatus === "no_local_logs" && (summary?.totalTokens ?? 0) === 0) {
    return (
      <NoLocalLogsUsageStrip
        summary={summary}
        resolvedTestId={resolvedTestId}
        onOpenUsage={onOpenUsage}
      />
    );
  }

  const spentOnly = metricMode === "usd_spent_only";
  const activePreset = summary?.activePreset || "weeklyQuota";
  const isCustomRange = activePreset !== "weeklyQuota";
  const rangeShort = summary?.activeRangeLabel || formatUsagePresetShortLabel(activePreset);
  const rangeTitle = formatUsagePresetTitle(activePreset);
  const observedCostUsd = summary?.observedCostUsd ?? summary?.costUsd ?? 0;
  const syncedOtherCostUsd = !isCustomRange ? (summary?.syncedOtherCostUsd ?? 0) : 0;
  const syncedDeviceCount = !isCustomRange ? (summary?.syncedDeviceCount ?? 0) : 0;
  const gapCostUsd = !isCustomRange ? (summary?.estimatedGapCostUsd ?? 0) : 0;
  const hasSyncedOther = !isCustomRange && syncedOtherCostUsd > 0;
  const hasGap = !isCustomRange && gapCostUsd > 0;
  const hasMultiPart = hasGap || hasSyncedOther;
  const displayCostUsd = hasMultiPart
    ? (summary?.estimatedTotalCostUsd ?? observedCostUsd + syncedOtherCostUsd + gapCostUsd)
    : (summary?.costUsd ?? 0);
  const hasTokenUsage = Boolean(summary && summary.requestCount > 0);
  const hasOfficialSpend = summary?.officialCostUsd != null && summary.officialCostUsd > 0;
  const hasUsage = hasTokenUsage || hasOfficialSpend || hasMultiPart;
  const fallbackBudget = plugin?.usagePriorBudgetFallback?.(tier) ?? genericPriorBudgetFallback(tier);
  const predictedBudget = summary?.predictedWeeklyUsd ?? fallbackBudget;
  const remainingBudget = summary?.remainingWeeklyUsd ?? predictedBudget;
  const hitPct = summary?.cacheHitPercent;
  const predPrefix =
    summary?.predictionSource === "official"
      ? ""
      : summary?.predictionSource === "calibrated" ||
          summary?.predictionSource === "cross_window" ||
          summary?.predictionSource === "credit_rate"
        ? "≈"
        : "~";
  const sourceDesc =
    summary?.predictionSource === "official"
      ? t("aiUsage:strip.predOfficial")
      : summary
        ? predictionSourceLabel(summary.predictionSource, summary.predictionConfidence)
        : t("aiUsage:strip.predDefault");

  const hasActiveWindow = Boolean(!isCustomRange && summary?.windowStatus === "active" && summary.windowResetMs);
  const periodTitle = isCustomRange
    ? t("aiUsage:strip.rangeTitleStats", { range: rangeTitle })
    : hasActiveWindow
      ? t("aiUsage:strip.activePeriodStats", { period: periodLabel })
      : spentOnly
        ? t("aiUsage:strip.recent7dLocal")
        : t("aiUsage:strip.activePeriodRef", { period: periodLabel });

  const tooltipContent = (
    <div className="flex min-w-[248px] flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>{periodTitle}</span>
        {isCustomRange ? (
          <span className="shrink-0 rounded-[5px] px-1.5 py-[1px] font-mono text-[9.5px] font-medium" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-accent)", border: "1px solid var(--motehalo-border)" }}>
            {rangeShort}
          </span>
        ) : hasActiveWindow && summary?.windowResetMs ? (
          <span className="shrink-0 rounded-[5px] px-1.5 py-[1px] font-mono text-[9.5px] font-medium tabular-nums" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}>
            {t("aiUsage:strip.resetAt", { time: formatCycleShort(summary.windowResetMs) })}
          </span>
        ) : (
          <span className="shrink-0 rounded-[5px] px-1.5 py-[1px] text-[9.5px] font-medium" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)", border: "1px solid var(--motehalo-border)" }}>
            {sourceDesc}
          </span>
        )}
      </div>

      {isCustomRange && summary?.windowStartMs && summary?.windowEndMs ? (
        <div className="-mt-0.5 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {formatCycleShort(summary.windowStartMs)} — {formatCycleShort(summary.windowEndMs)}
        </div>
      ) : hasActiveWindow && summary?.windowStartMs ? (
        <div className="-mt-0.5 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {formatCycleShort(summary.windowStartMs)} — {t("aiUsage:strip.now")}
        </div>
      ) : null}

      <div className="flex flex-col gap-1">
        {hasMultiPart && summary ? (
          <>
            <TooltipMetricRow
              label={t("aiUsage:strip.combinedEst")}
              value={`${hasGap ? "≈" : ""}${formatUsageMoney(displayCostUsd, currency, fxRate)}`}
              sub={
                hasGap && hasSyncedOther
                  ? t("aiUsage:strip.subGapAndSync")
                  : hasSyncedOther
                    ? t("aiUsage:strip.subSyncOnly")
                    : t("aiUsage:strip.subGapOnly")
              }
            />
            <TooltipMetricRow
              label={t("aiUsage:strip.localMeasured")}
              value={formatUsageMoney(observedCostUsd, currency, fxRate)}
              sub={
                summary.requestCount > 0
                  ? t("aiUsage:strip.reqsAndTokens", {
                      reqs: summary.requestCount,
                      tokens: formatUsageTokens(summary.totalTokens),
                    })
                  : t("aiUsage:strip.zeroLocalReqs")
              }
            />
            {hasSyncedOther && (
              <TooltipMetricRow
                label={t("aiUsage:strip.syncedOther")}
                value={formatUsageMoney(syncedOtherCostUsd, currency, fxRate)}
                valueColor="var(--motehalo-accent)"
                sub={
                  syncedDeviceCount > 0
                    ? syncedDeviceCount === 1 ? t("aiUsage:strip.syncedDevicesOne") : t("aiUsage:strip.syncedDevices", { count: syncedDeviceCount })
                    : t("aiUsage:strip.cloudLedgerMerge")
                }
              />
            )}
            {hasGap && (
              <TooltipMetricRow
                label={t("aiUsage:strip.gapFill")}
                value={formatUsageMoney(gapCostUsd, currency, fxRate)}
                valueColor="var(--motehalo-warning)"
                sub={summary.gapRatioPct ? t("aiUsage:strip.gapRatio", { pct: summary.gapRatioPct.toFixed(0) }) : undefined}
              />
            )}
          </>
        ) : hasUsage && summary ? (
          <TooltipMetricRow
            label={isCustomRange ? t("aiUsage:strip.rangeCost", { range: rangeShort }) : t("aiUsage:strip.cycleCost")}
            value={formatUsageMoney(displayCostUsd, currency, fxRate)}
            sub={
              summary.requestCount > 0
                ? t("aiUsage:strip.reqsAndTokens", {
                    reqs: summary.requestCount,
                    tokens: formatUsageTokens(summary.totalTokens),
                  })
                : t("aiUsage:strip.officialBilling")
            }
          />
        ) : (
          <TooltipMetricRow
            label={isCustomRange ? t("aiUsage:strip.rangeCost", { range: rangeShort }) : t("aiUsage:strip.cycleCost")}
            value={t("aiUsage:strip.noCostYet")}
            valueColor="var(--motehalo-text-tertiary)"
          />
        )}

        {hasTokenUsage && summary && hitPct != null && (
          <TooltipMetricRow
            label={t("aiUsage:strip.cacheHit")}
            value={`${hitPct.toFixed(1)}%`}
            valueColor={cacheHitColor(hitPct)}
            sub={
              summary.cacheSavingsUsd > 0
                ? t("aiUsage:strip.cacheReadSaved", {
                    read: formatUsageTokens(summary.cacheReadTokens),
                    saved: formatUsageMoney(summary.cacheSavingsUsd, currency, fxRate),
                  })
                : t("aiUsage:strip.cacheReadOnly", { read: formatUsageTokens(summary.cacheReadTokens) })
            }
          />
        )}

        {!spentOnly && (
          <TooltipMetricRow
            label={
              summary?.predictionSource === "official"
                ? t("aiUsage:strip.planTotal")
                : summary?.budgetScopeLabel
                  ? t("aiUsage:strip.predScope", { scope: summary.budgetScopeLabel })
                  : t("aiUsage:strip.predPeriod", { period: periodLabel })
            }
            value={`${predPrefix}${formatUsageMoney(predictedBudget, currency, fxRate, true)}`}
            sub={t("aiUsage:strip.remaining", { amount: formatUsageMoney(remainingBudget, currency, fxRate, true) })}
          />
        )}

        {summary?.creditsTotal != null && summary.creditsTotal > 0 && (
          <TooltipMetricRow
            label={t("aiUsage:strip.creditConv")}
            value={
              summary.usdPer100Credits != null && summary.usdPer100Credits > 0
                ? t("aiUsage:strip.creditRateUnit", {
                    rate: formatCreditUnitRate(summary.usdPer100Credits, currency, fxRate),
                  })
                : t("aiUsage:strip.pendingCalibration")
            }
            valueColor={
              summary.usdPer100Credits != null && summary.usdPer100Credits > 0
                ? "var(--motehalo-accent)"
                : "var(--motehalo-text-tertiary)"
            }
            sub={t("aiUsage:strip.creditUsedTotal", {
              used: formatCredits(summary.creditsUsed ?? 0),
              total: formatCredits(summary.creditsTotal),
            })}
          />
        )}

        {!spentOnly && summary?.calibrationNote && (
          <TooltipMetricRow label={t("aiUsage:strip.calibrationBasis")} sub={summary.calibrationNote} />
        )}
      </div>

      {summary?.syncHint ? (
        <div className="text-[10px] leading-[1.4]" style={{ color: "var(--motehalo-text-tertiary)" }}>{summary.syncHint}</div>
      ) : null}

      <TooltipCardFooter hint={t("aiUsage:strip.footerHint")} />
    </div>
  );

  const needsCloudSyncBadge =
    !hasTokenUsage && (summary?.syncStatus === "cloud_unfetched" || summary?.syncStatus === "cloud_unavailable");

  return (
    <MoteHaloTooltip variant="card" content={tooltipContent} maxWidth="min(312px, calc(100vw - 16px))" testId={`${resolvedTestId}-tooltip`}>
      <button
        type="button"
        data-testid={resolvedTestId}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={(e) => { e.stopPropagation(); onOpenUsage?.(); }}
        className="group motehalo-focus-ring flex h-7 w-full items-center justify-between gap-2 rounded-[9px] border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] px-2.5 text-left transition-colors cursor-pointer hover:border-[var(--motehalo-border-strong)] hover:bg-[var(--motehalo-surface-hover)]"
      >
        <span className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap">
          <Activity size={11} className="shrink-0 transition-colors" style={{ color: hasUsage ? "var(--motehalo-accent)" : "var(--motehalo-text-tertiary)" }} />
          {isCustomRange ? (
            <>
              <span className="font-mono text-[10.5px] font-semibold leading-none tabular-nums" style={{ color: hasUsage ? "var(--motehalo-text-primary)" : "var(--motehalo-text-secondary)" }}>
                {rangeShort} {formatUsageMoney(displayCostUsd, currency, fxRate)}
              </span>
              {!spentOnly && (
                <span className="truncate font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  · {periodLabel} {predPrefix}{formatUsageMoney(predictedBudget, currency, fxRate, true)}
                </span>
              )}
            </>
          ) : !hasUsage ? (
            <span className="truncate font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {spentOnly
                ? t("aiUsage:strip.spentOnlyZero", { period: periodLabel, amount: formatUsageMoney(0, currency, fxRate) })
                : t("aiUsage:strip.cycleZero", {
                    amount: formatUsageMoney(0, currency, fxRate),
                    period: periodLabel,
                    pred: `${predPrefix}${formatUsageMoney(predictedBudget, currency, fxRate, true)}`,
                  })}
            </span>
          ) : (
            <>
              <span className="font-mono text-[11px] font-semibold leading-none tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                {formatUsageMoney(displayCostUsd, currency, fxRate)}
              </span>
              {!spentOnly ? (
                <span className="truncate font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  / {predPrefix}{formatUsageMoney(predictedBudget, currency, fxRate, true)}
                </span>
              ) : (
                <span className="truncate font-mono text-[10px] leading-none" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  · {periodLabel}
                </span>
              )}
            </>
          )}
        </span>

        <span className="flex shrink-0 items-center gap-1.5 whitespace-nowrap">
          {hasTokenUsage && hitPct != null && (
            <span className="inline-flex items-center gap-0.5 font-mono text-[10px] font-semibold leading-none tabular-nums" style={{ color: cacheHitColor(hitPct) }}>
              <Zap size={9.5} className="shrink-0" />
              {hitPct.toFixed(1)}%
            </span>
          )}
          {hasTokenUsage && summary && summary.totalTokens > 0 && (
            <span className="font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {formatUsageTokens(summary.totalTokens)}
            </span>
          )}
          {needsCloudSyncBadge && (
            <span className="font-mono text-[10px] leading-none" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiUsage:strip.syncDetails")}
            </span>
          )}
          <ChevronRight size={12} className="shrink-0 opacity-60 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:opacity-100" style={{ color: "var(--motehalo-text-secondary)" }} />
        </span>
      </button>
    </MoteHaloTooltip>
  );
};
