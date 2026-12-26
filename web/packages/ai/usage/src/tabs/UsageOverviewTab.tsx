import React from "react";
import { Layers, ReceiptText, Repeat, X } from "lucide-react";
import { MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  cacheHitColor,
  formatCredits,
  formatCreditUnitRate,
  formatCycleShort,
  formatUsageDateTime,
  formatUsageMoney,
  formatUsageTokens,
  maskIdentity,
  type UsageDashboardResult,
} from "@motehalo/ai-sdk";
import {
  ModelDistributionPair,
  ModelHealthTimelineCard,
  UsageHeatmapCard,
  UsageSparkline,
  type HeatmapMetric,
} from "../components/UsageCharts";
import { formatCompactCount } from "../components/UsageSurfaceTokens";
import { UsageErrorNotice } from "../components/UsageErrorNotice";
import { UsageModelDetailTable } from "../sections/UsageModelDetailTable";

export type UsageDatePreset = "weeklyQuota" | "today" | "24h" | "yesterday" | "week" | "30d" | "all";

export interface UsageOverviewTabProps {
  readonly dashboard: UsageDashboardResult | null;
  readonly loading: boolean;
  readonly error?: string;
  readonly preset: UsageDatePreset;
  readonly accountEmail: string;
  readonly modelFilter: string;
  readonly heatmapMetric?: HeatmapMetric;
  readonly privacyMode: boolean;
  readonly platformLabel?: string;
  readonly periodPresetLabel?: string;
  readonly hasErrorEvents?: boolean;
  readonly hasLatencyMetrics?: boolean;
  readonly recoveryScanning?: boolean;
  readonly onChangePreset: (preset: UsageDatePreset) => void;
  readonly onChangeAccount: (email: string) => void;
  readonly onChangeHeatmapMetric?: (metric: HeatmapMetric) => void;
  readonly onToggleModelFilter: (modelId: string) => void;
  readonly onTriggerRecoveryScan?: () => void;
  readonly onCancelRecoveryScan?: () => void;
  readonly onRetry?: () => void;
  readonly onDrillDown: (opts: { tab: "requests" | "errors"; modelGroup?: string }) => void;
}

const PresetOptions: readonly { readonly id: UsageDatePreset; readonly labelKey: string }[] = [
  { id: "weeklyQuota", labelKey: "aiUsage:overview.presetWeekly" },
  { id: "today", labelKey: "aiUsage:overview.presetToday" },
  { id: "24h", labelKey: "aiUsage:overview.preset24h" },
  { id: "yesterday", labelKey: "aiUsage:overview.presetYesterday" },
  { id: "week", labelKey: "aiUsage:overview.presetWeek" },
  { id: "30d", labelKey: "aiUsage:overview.preset30d" },
  { id: "all", labelKey: "aiUsage:overview.presetAll" },
];

const OverviewCostCreditsLine: React.FC<{
  readonly dashboard: UsageDashboardResult;
  readonly preset: UsageDatePreset;
  readonly currency: string;
  readonly fxRate: number;
}> = ({ dashboard, preset, currency, fxRate }) => {
  if (dashboard.creditsTotal == null || dashboard.creditsTotal <= 0) return null;
  const used = dashboard.creditsUsed ?? 0;
  const total = dashboard.creditsTotal;
  const isCycle = preset === "weeklyQuota";
  const hasRangeCr = !isCycle && dashboard.rangeCreditsUsed != null;
  const hasRate = dashboard.usdPer100Credits != null && dashboard.usdPer100Credits > 0;
  return (
    <div
      data-testid="usage-kpi-credits-line"
      className="flex flex-wrap items-center justify-between gap-x-2 gap-y-0.5 pt-1 text-[11.5px] leading-[1.35] tabular-nums"
      style={{ borderTop: "1px dashed var(--usage-card-border, var(--motehalo-border))" }}
    >
      <span style={{ color: "var(--motehalo-text-secondary)" }}>
        {hasRangeCr
          ? t("aiUsage:overview.rangeCreditsUsed", { val: formatCredits(dashboard.rangeCreditsUsed) })
          : t("aiUsage:overview.cycleCreditsUsed", { used: formatCredits(used), total: formatCredits(total) })}
      </span>
      <span
        className="font-mono text-[11px] font-medium"
        style={{
          color: hasRate ? "var(--usage-primary, var(--motehalo-accent))" : "var(--motehalo-text-tertiary)",
        }}
      >
        {hasRate
          ? t("aiUsage:strip.creditRateUnit", { rate: formatCreditUnitRate(dashboard.usdPer100Credits, currency, fxRate) })
          : t("aiUsage:overview.creditRateShortPending")}
      </span>
    </div>
  );
};

const UsageOverviewFilterBar: React.FC<{
  readonly dashboard: UsageDashboardResult;
  readonly preset: UsageDatePreset;
  readonly accountEmail: string;
  readonly modelFilter: string;
  readonly privacyMode: boolean;
  readonly periodPresetLabel: string;
  readonly rangeHint: string;
  readonly recoveryScanning: boolean;
  readonly onChangePreset: (preset: UsageDatePreset) => void;
  readonly onChangeAccount: (email: string) => void;
  readonly onToggleModelFilter: (modelId: string) => void;
  readonly onTriggerRecoveryScan?: () => void;
  readonly onCancelRecoveryScan?: () => void;
}> = ({
  dashboard,
  preset,
  accountEmail,
  modelFilter,
  privacyMode,
  periodPresetLabel,
  rangeHint,
  recoveryScanning,
  onChangePreset,
  onChangeAccount,
  onToggleModelFilter,
  onTriggerRecoveryScan,
  onCancelRecoveryScan,
}) => {
  const accounts = dashboard.availableAccounts ?? [];
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5" data-testid="usage-overview-filter-bar">
      <MoteHaloSelect
        compact
        aria-label={t("aiUsage:overview.timeRangeAria")}
        data-testid="usage-preset-select"
        value={preset}
        onValueChange={(v) => onChangePreset(v as UsageDatePreset)}
        className="h-[34px] w-auto min-w-0 shrink-0 whitespace-nowrap rounded-full pl-3 pr-2.5 text-[12.5px] font-normal"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
          border: "1px solid var(--usage-card-border, var(--motehalo-border))",
        }}
      >
        {PresetOptions.map((opt) => (
          <option key={opt.id} value={opt.id}>
            {opt.id === "weeklyQuota" ? periodPresetLabel : t(opt.labelKey)}
          </option>
        ))}
      </MoteHaloSelect>

      <MoteHaloSelect
        compact
        aria-label={t("aiUsage:overview.accountFilterAria")}
        data-testid="usage-account-select"
        value={accountEmail || dashboard.selectedAccount || "all"}
        onValueChange={onChangeAccount}
        className="h-[34px] w-auto min-w-0 max-w-[220px] shrink-0 whitespace-nowrap rounded-full pl-3 pr-2.5 text-[12.5px] font-normal"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
          border: "1px solid var(--usage-card-border, var(--motehalo-border))",
        }}
      >
        <option value="all">{t("aiUsage:overview.allAccounts")}</option>
        {accounts.map((email) => (
          <option key={email} value={email}>
            {maskIdentity(email, privacyMode)}
          </option>
        ))}
        {dashboard.hasUnattributed && <option value="__unattributed__">{t("aiUsage:overview.unattributed")}</option>}
      </MoteHaloSelect>

      <div className="flex min-w-0 flex-1 items-center gap-2" data-testid="usage-overview-meta-group">
        <span
          title={rangeHint}
          className="min-w-0 truncate text-[11.5px] tabular-nums"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          {rangeHint}
        </span>

        {(dashboard.unattributedCount ?? 0) > 0 && onTriggerRecoveryScan && (
          <button
            type="button"
            data-testid="usage-overview-recovery-btn"
            disabled={recoveryScanning && !onCancelRecoveryScan}
            onClick={recoveryScanning ? onCancelRecoveryScan : onTriggerRecoveryScan}
            className="motehalo-focus-ring inline-flex h-6 shrink-0 items-center gap-1 whitespace-nowrap rounded-full px-2.5 text-[11px] font-medium cursor-pointer transition-colors disabled:opacity-50"
            style={{
              backgroundColor: "var(--motehalo-warning-soft)",
              color: "var(--motehalo-warning-text)",
              border: "1px solid color-mix(in srgb, var(--motehalo-warning) 30%, var(--motehalo-border))",
            }}
          >
            {recoveryScanning
              ? t("aiUsage:overview.cancelRecovery")
              : t("aiUsage:overview.unattributedRebuild", { count: dashboard.unattributedCount })}
          </button>
        )}
      </div>

      {modelFilter && (
        <span
          className="inline-flex h-6 items-center gap-1.5 rounded-full px-2.5 text-[11.5px] font-medium"
          style={{
            backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
            color: "var(--motehalo-text-primary)",
            border: "1px solid color-mix(in srgb, var(--usage-primary, var(--motehalo-accent)) 30%, var(--motehalo-border))",
          }}
        >
          <span>{t("aiUsage:overview.modelFilterChip", { model: modelFilter })}</span>
          <button
            type="button"
            onClick={() => onToggleModelFilter(modelFilter)}
            className="inline-flex h-4 w-4 items-center justify-center rounded-full cursor-pointer hover:bg-black/10"
            aria-label={t("aiUsage:overview.clearModelFilterAria")}
          >
            <X size={10} />
          </button>
        </span>
      )}
    </div>
  );
};

export const UsageOverviewTab: React.FC<UsageOverviewTabProps> = ({
  dashboard,
  loading,
  error,
  preset,
  accountEmail,
  modelFilter,
  heatmapMetric,
  privacyMode,
  platformLabel = "",
  periodPresetLabel = t("aiUsage:view.periodPresetCurrent"),
  hasErrorEvents = true,
  hasLatencyMetrics = true,
  recoveryScanning = false,
  onChangePreset,
  onChangeAccount,
  onChangeHeatmapMetric,
  onToggleModelFilter,
  onTriggerRecoveryScan,
  onCancelRecoveryScan,
  onRetry,
  onDrillDown,
}) => {
  useAppLocale();
  if (loading && !dashboard) {
    return (
      <div className="flex flex-col gap-4">
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <div
              key={i}
              className="h-[156px] animate-pulse rounded-[14px]"
              style={{ backgroundColor: "var(--usage-cell-empty, var(--motehalo-surface-subtle))" }}
            />
          ))}
        </div>
        <div
          className="h-[176px] animate-pulse rounded-[14px]"
          style={{ backgroundColor: "var(--usage-cell-empty, var(--motehalo-surface-subtle))" }}
        />
      </div>
    );
  }

  if (!dashboard || !Array.isArray(dashboard.models)) {
    if (error) {
      return <UsageErrorNotice message={error} testId="usage-overview-error" onRetry={onRetry} />;
    }
    return (
      <div className="py-12 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiUsage:overview.emptyRecords", { platform: platformLabel ? ` ${platformLabel} ` : "" })}
      </div>
    );
  }

  const currency = dashboard.currency || "USD";
  const fxRate = dashboard.fxRate || 1;
  const totalIn = dashboard.inputTokens + dashboard.cacheReadTokens;

  const rangeHint = (() => {
    if (preset === "weeklyQuota") {
      if (dashboard.rangeStatus === "active" && dashboard.rangeResetMs) {
        return t("aiUsage:overview.rangeActiveHint", {
          start: formatUsageDateTime(dashboard.rangeStartMs, false).replace(/-/g, "/"),
          reset: formatCycleShort(dashboard.rangeResetMs),
        });
      }
      if (dashboard.rangeStatus === "unstarted") return t("aiUsage:overview.rangeUnstarted");
      if (dashboard.rangeStatus === "expired") return t("aiUsage:overview.rangeExpired");
      return t("aiUsage:overview.rangeFallback7d");
    }
    if (preset === "all") return t("aiUsage:overview.rangeAll");
    return `${formatUsageDateTime(dashboard.rangeStartMs, false).replace(/-/g, "/")} - ${formatUsageDateTime(dashboard.rangeEndMs, false).replace(/-/g, "/")}`;
  })();

  const activeModels = dashboard.models.filter((m) => m.requests > 0);
  const metricCardStyle: React.CSSProperties = {
    background: "var(--usage-metric-bg, var(--motehalo-surface))",
    border: "1px solid var(--usage-card-border, var(--motehalo-border))",
  };
  const metricIconStyle: React.CSSProperties = {
    backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
    color: "var(--usage-primary, var(--motehalo-accent))",
  };

  return (
    <div className="flex flex-col gap-4">
      <UsageOverviewFilterBar
        dashboard={dashboard}
        preset={preset}
        accountEmail={accountEmail}
        modelFilter={modelFilter}
        privacyMode={privacyMode}
        periodPresetLabel={periodPresetLabel}
        rangeHint={rangeHint}
        recoveryScanning={recoveryScanning}
        onChangePreset={onChangePreset}
        onChangeAccount={onChangeAccount}
        onToggleModelFilter={onToggleModelFilter}
        onTriggerRecoveryScan={onTriggerRecoveryScan}
        onCancelRecoveryScan={onCancelRecoveryScan}
      />

      {error && (
        <UsageErrorNotice stale message={error} testId="usage-overview-stale-error" onRetry={onRetry} />
      )}

      {/* 三大核心 KPI 卡片 */}
      <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
        <div
          data-testid="usage-kpi-requests"
          className="flex flex-col gap-2 rounded-[14px] px-4 py-[15px]"
          style={metricCardStyle}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiUsage:overview.kpiRequests")}
            </span>
            <span className="inline-flex h-7 w-7 items-center justify-center rounded-[8px]" style={metricIconStyle}>
              <Repeat size={14} />
            </span>
          </div>
          <div
            className="text-[26px] font-semibold leading-[1.2] tracking-[-0.025em] tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
            title={dashboard.totalRequests === 1 ? t("aiUsage:overview.kpiRequestsTitleOne") : t("aiUsage:overview.kpiRequestsTitle", { count: dashboard.totalRequests.toLocaleString("en-US") })}
          >
            {formatCompactCount(dashboard.totalRequests)}
          </div>
          <div className="flex flex-col gap-0.5 text-[12px] leading-[1.45] tabular-nums">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
              <span
                className="inline-flex items-center gap-1.5"
                style={{ color: "var(--usage-success-text, var(--motehalo-success))" }}
              >
                <span
                  className="h-1.5 w-1.5 rounded-full"
                  style={{ backgroundColor: "var(--usage-success-fill, var(--motehalo-success))" }}
                />
                {t("aiUsage:overview.kpiSuccess", { count: dashboard.successCount })}
              </span>
              {dashboard.errorCount > 0 ? (
                hasErrorEvents ? (
                  <button
                    type="button"
                    onClick={() => onDrillDown({ tab: "errors" })}
                    className="inline-flex items-center gap-1.5 underline-offset-2 hover:underline cursor-pointer"
                    style={{ color: "var(--usage-danger-text, var(--motehalo-danger))" }}
                  >
                    <span
                      className="h-1.5 w-1.5 rounded-full"
                      style={{ backgroundColor: "var(--usage-danger-fill, var(--motehalo-danger))" }}
                    />
                    {t("aiUsage:overview.kpiErrors", { count: dashboard.errorCount })}
                  </button>
                ) : (
                  <span
                    className="inline-flex items-center gap-1.5"
                    style={{ color: "var(--usage-danger-text, var(--motehalo-danger))" }}
                  >
                    <span
                      className="h-1.5 w-1.5 rounded-full"
                      style={{ backgroundColor: "var(--usage-danger-fill, var(--motehalo-danger))" }}
                    />
                    {t("aiUsage:overview.kpiErrors", { count: dashboard.errorCount })}
                  </span>
                )
              ) : (
                <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:overview.kpiErrors", { count: 0 })}</span>
              )}
            </div>
            {dashboard.retryErrorCount > 0 && (
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:overview.kpiRetryErrors", { count: dashboard.retryErrorCount })}</span>
            )}
          </div>
          <UsageSparkline values={dashboard.series.map((p) => p.requests)} idSuffix="req" />
        </div>

        <div
          data-testid="usage-kpi-tokens"
          className="flex flex-col gap-2 rounded-[14px] px-4 py-[15px]"
          style={metricCardStyle}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiUsage:overview.kpiTokens")}
            </span>
            <span className="inline-flex h-7 w-7 items-center justify-center rounded-[8px]" style={metricIconStyle}>
              <Layers size={14} />
            </span>
          </div>
          <div
            className="text-[26px] font-semibold leading-[1.2] tracking-[-0.025em] tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
            title={`${dashboard.totalTokens.toLocaleString("en-US")} Token`}
          >
            {formatUsageTokens(dashboard.totalTokens)}
          </div>
          <div
            className="flex flex-col gap-0.5 text-[12px] leading-[1.45] tabular-nums"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <span>
              {t("aiUsage:overview.kpiTokensIO", {
                in: formatUsageTokens(totalIn),
                out: formatUsageTokens(dashboard.outputTokens),
              })}
            </span>
            {dashboard.cacheHitPercent != null && (
              <span>
                {t("aiUsage:overview.kpiCacheHit")}{" "}
                <strong
                  className="font-medium tabular-nums"
                  style={{
                    color:
                      dashboard.cacheHitPercent >= 80
                        ? "var(--usage-success-text, var(--motehalo-success))"
                        : cacheHitColor(dashboard.cacheHitPercent),
                  }}
                >
                  {dashboard.cacheHitPercent.toFixed(1)}%
                </strong>{" "}
                <span style={{ color: "var(--motehalo-text-tertiary)" }}>
                  ({formatUsageTokens(dashboard.cacheReadTokens)})
                </span>
              </span>
            )}
          </div>
          <UsageSparkline values={dashboard.series.map((p) => p.tokens)} idSuffix="tok" />
        </div>

        <div
          data-testid="usage-kpi-cost"
          className="flex flex-col gap-2 rounded-[14px] px-4 py-[15px]"
          style={metricCardStyle}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiUsage:overview.kpiCost")}
            </span>
            <span className="inline-flex h-7 w-7 items-center justify-center rounded-[8px]" style={metricIconStyle}>
              <ReceiptText size={14} />
            </span>
          </div>
          <div
            className="text-[26px] font-semibold leading-[1.2] tracking-[-0.025em] tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {preset === "weeklyQuota" && ((dashboard.estimatedGapCostUsd ?? 0) > 0 || (dashboard.syncedOtherCostUsd ?? 0) > 0)
              ? `${(dashboard.estimatedGapCostUsd ?? 0) > 0 ? "≈" : ""}${formatUsageMoney(
                  dashboard.estimatedTotalCostUsd ??
                    (dashboard.observedCostUsd ?? dashboard.costUsd ?? 0) +
                      (dashboard.syncedOtherCostUsd ?? 0) +
                      (dashboard.estimatedGapCostUsd ?? 0),
                  currency,
                  fxRate,
                )}`
              : formatUsageMoney(dashboard.costUsd ?? 0, currency, fxRate)}
          </div>
          <div
            className="flex flex-col gap-0.5 text-[12px] leading-[1.45] tabular-nums"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {preset === "weeklyQuota" && ((dashboard.estimatedGapCostUsd ?? 0) > 0 || (dashboard.syncedOtherCostUsd ?? 0) > 0) ? (
              <span data-testid="usage-kpi-cost-gap-breakdown">
                {t("aiUsage:overview.kpiObserved", {
                  val: formatUsageMoney(dashboard.observedCostUsd ?? dashboard.costUsd ?? 0, currency, fxRate),
                })}
                {(dashboard.syncedOtherCostUsd ?? 0) > 0
                  ? t("aiUsage:overview.kpiSyncedOther", {
                      val: formatUsageMoney(dashboard.syncedOtherCostUsd, currency, fxRate),
                    })
                  : ""}
                {(dashboard.estimatedGapCostUsd ?? 0) > 0
                  ? t("aiUsage:overview.kpiGapFill", {
                      val: formatUsageMoney(dashboard.estimatedGapCostUsd, currency, fxRate),
                    })
                  : ""}
              </span>
            ) : (
              <span>
                {t("aiUsage:overview.kpiAvgCost", {
                  val: dashboard.avgCostUsd != null ? formatUsageMoney(dashboard.avgCostUsd, currency, fxRate) : "-",
                })}
              </span>
            )}
            {dashboard.cacheSavingsUsd > 0 && (
              <span style={{ color: "var(--usage-success-text, var(--motehalo-success))" }}>
                {t("aiUsage:overview.kpiCacheSaved", {
                  val: formatUsageMoney(dashboard.cacheSavingsUsd, currency, fxRate),
                })}
              </span>
            )}
          </div>
          <OverviewCostCreditsLine dashboard={dashboard} preset={preset} currency={currency} fxRate={fxRate} />
          <UsageSparkline values={dashboard.series.map((p) => p.costUsd)} idSuffix="cost" />
        </div>
      </div>

      {/* 371 格用量热力图 */}
      <UsageHeatmapCard
        cells={dashboard.heatmap}
        currency={currency}
        fxRate={fxRate}
        metric={heatmapMetric}
        onChangeMetric={onChangeHeatmapMetric}
      />

      {/* 32 格模型健康时间线 */}
      <ModelHealthTimelineCard
        models={dashboard.models}
        totalSuccess={dashboard.successCount}
        totalErrors={dashboard.errorCount}
      />

      {/* 模型分布双环图 */}
      <ModelDistributionPair
        models={dashboard.models}
        totalTokens={dashboard.totalTokens}
        totalCostUsd={dashboard.costUsd ?? null}
        currency={currency}
        fxRate={fxRate}
        selectedModel={modelFilter}
        onSelectModel={onToggleModelFilter}
      />

      {/* 模型明细统计表 */}
      <UsageModelDetailTable
        models={activeModels}
        currency={currency}
        fxRate={fxRate}
        hasLatencyMetrics={hasLatencyMetrics}
        onDrillDown={onDrillDown}
      />
    </div>
  );
};
