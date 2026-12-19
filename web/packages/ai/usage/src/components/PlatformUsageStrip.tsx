import React from "react";
import { Activity, ChevronRight, Zap } from "lucide-react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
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
  const cleanPlatform = platform.trim().toLowerCase();
  const plugin = getAIPlatformPlugin(cleanPlatform);
  const platformLabel = plugin?.displayName ?? platform;
  const metricMode = summary?.metricMode || plugin?.defaultUsageMetricMode || "usd_budget";
  const periodLabel = summary?.periodLabel || plugin?.usagePeriodLabel || "周期";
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
      ? "官方账单额度"
      : summary
        ? predictionSourceLabel(summary.predictionSource, summary.predictionConfidence)
        : "套餐先验参考";

  const hasActiveWindow = Boolean(!isCustomRange && summary?.windowStatus === "active" && summary.windowResetMs);
  const periodTitle = isCustomRange
    ? `${rangeTitle}用量统计`
    : hasActiveWindow
      ? `本轮${periodLabel}统计`
      : spentOnly
        ? "近 7 天本地消耗"
        : `本轮${periodLabel}参考`;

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
            {formatCycleShort(summary.windowResetMs)} 重置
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
          {formatCycleShort(summary.windowStartMs)} — 现在
        </div>
      ) : null}

      <div className="flex flex-col gap-1">
        {hasMultiPart && summary ? (
          <>
            <TooltipMetricRow
              label="本轮综合估算"
              value={`${hasGap ? "≈" : ""}${formatUsageMoney(displayCostUsd, currency, fxRate)}`}
              sub={hasGap && hasSyncedOther ? "含他机同步与断档" : hasSyncedOther ? "含他机同步" : "含跨端断档弥补"}
            />
            <TooltipMetricRow
              label="本机实测"
              value={formatUsageMoney(observedCostUsd, currency, fxRate)}
              sub={summary.requestCount > 0 ? `${summary.requestCount} 次 · ${formatUsageTokens(summary.totalTokens)}` : "0 次本地记录"}
            />
            {hasSyncedOther && (
              <TooltipMetricRow
                label="他机同步"
                value={formatUsageMoney(syncedOtherCostUsd, currency, fxRate)}
                valueColor="var(--motehalo-accent)"
                sub={syncedDeviceCount > 0 ? `${syncedDeviceCount} 台已同步设备` : "云端账本拼合"}
              />
            )}
            {hasGap && (
              <TooltipMetricRow
                label="断档弥补"
                value={formatUsageMoney(gapCostUsd, currency, fxRate)}
                valueColor="var(--motehalo-warning)"
                sub={summary.gapRatioPct ? `占 ${summary.gapRatioPct.toFixed(0)}%` : undefined}
              />
            )}
          </>
        ) : hasUsage && summary ? (
          <TooltipMetricRow
            label={isCustomRange ? `${rangeShort}费用` : "本轮费用"}
            value={formatUsageMoney(displayCostUsd, currency, fxRate)}
            sub={summary.requestCount > 0 ? `${summary.requestCount} 次 · ${formatUsageTokens(summary.totalTokens)}` : "官方账单"}
          />
        ) : (
          <TooltipMetricRow label={isCustomRange ? `${rangeShort}费用` : "本轮费用"} value="暂无消耗" valueColor="var(--motehalo-text-tertiary)" />
        )}

        {hasTokenUsage && summary && hitPct != null && (
          <TooltipMetricRow
            label="缓存命中"
            value={`${hitPct.toFixed(1)}%`}
            valueColor={cacheHitColor(hitPct)}
            sub={
              summary.cacheSavingsUsd > 0
                ? `读 ${formatUsageTokens(summary.cacheReadTokens)} · 省 ${formatUsageMoney(summary.cacheSavingsUsd, currency, fxRate)}`
                : `读 ${formatUsageTokens(summary.cacheReadTokens)}`
            }
          />
        )}

        {!spentOnly && (
          <TooltipMetricRow
            label={
              summary?.predictionSource === "official"
                ? "套餐总额"
                : summary?.budgetScopeLabel
                  ? `预测 ${summary.budgetScopeLabel}`
                  : `预测${periodLabel}`
            }
            value={`${predPrefix}${formatUsageMoney(predictedBudget, currency, fxRate, true)}`}
            sub={`余 ${formatUsageMoney(remainingBudget, currency, fxRate, true)}`}
          />
        )}

        {summary?.creditsTotal != null && summary.creditsTotal > 0 && (
          <TooltipMetricRow
            label="积分折算"
            value={
              summary.usdPer100Credits != null && summary.usdPer100Credits > 0
                ? `100 积分 ≈ ${formatCreditUnitRate(summary.usdPer100Credits, currency, fxRate)}`
                : "待实测校准"
            }
            valueColor={
              summary.usdPer100Credits != null && summary.usdPer100Credits > 0
                ? "var(--motehalo-accent)"
                : "var(--motehalo-text-tertiary)"
            }
            sub={`已耗 ${formatCredits(summary.creditsUsed ?? 0)} / ${formatCredits(summary.creditsTotal)}`}
          />
        )}

        {!spentOnly && summary?.calibrationNote && <TooltipMetricRow label="校准依据" sub={summary.calibrationNote} />}
      </div>

      {summary?.syncHint ? (
        <div className="text-[10px] leading-[1.4]" style={{ color: "var(--motehalo-text-tertiary)" }}>{summary.syncHint}</div>
      ) : null}

      <TooltipCardFooter hint="概览、请求明细、缓存分析与价格校准" />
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
                ? `${periodLabel} ${formatUsageMoney(0, currency, fxRate)}`
                : `本轮 ${formatUsageMoney(0, currency, fxRate)} · ${periodLabel} ${predPrefix}${formatUsageMoney(predictedBudget, currency, fxRate, true)}`}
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
            <span className="font-mono text-[10px] leading-none" style={{ color: "var(--motehalo-text-tertiary)" }}>同步明细</span>
          )}
          <ChevronRight size={12} className="shrink-0 opacity-60 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:opacity-100" style={{ color: "var(--motehalo-text-secondary)" }} />
        </span>
      </button>
    </MoteHaloTooltip>
  );
};
