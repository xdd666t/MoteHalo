import React from "react";
import { Layers, ReceiptText, Repeat, X } from "lucide-react";
import { MoteHaloSelect } from "@motehalo/core-design-system";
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
import { UsageModelDetailTable } from "../sections/UsageModelDetailTable";

export type UsageDatePreset = "weeklyQuota" | "today" | "24h" | "yesterday" | "week" | "30d" | "all";

export interface UsageOverviewTabProps {
  readonly dashboard: UsageDashboardResult | null;
  readonly loading: boolean;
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
  readonly onDrillDown: (opts: { tab: "requests" | "errors"; modelGroup?: string }) => void;
}

const PresetOptions: readonly { readonly id: UsageDatePreset; readonly label: string }[] = [
  { id: "weeklyQuota", label: "本轮周限额内用量" },
  { id: "today", label: "今日" },
  { id: "24h", label: "近 24 小时" },
  { id: "yesterday", label: "昨日" },
  { id: "week", label: "本周" },
  { id: "30d", label: "近 30 天" },
  { id: "all", label: "全部记录" },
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
          ? `本期实扣 ${formatCredits(dashboard.rangeCreditsUsed)} 积分`
          : `已耗 ${formatCredits(used)} / ${formatCredits(total)} 积分`}
      </span>
      <span
        className="font-mono text-[11px] font-medium"
        style={{
          color: hasRate ? "var(--usage-primary, var(--motehalo-accent))" : "var(--motehalo-text-tertiary)",
        }}
      >
        {hasRate ? `100 积分 ≈ ${formatCreditUnitRate(dashboard.usdPer100Credits, currency, fxRate)}` : "100 积分待校准"}
      </span>
    </div>
  );
};

export const UsageOverviewTab: React.FC<UsageOverviewTabProps> = ({
  dashboard,
  loading,
  preset,
  accountEmail,
  modelFilter,
  heatmapMetric,
  privacyMode,
  platformLabel = "",
  periodPresetLabel = "当前配额周期用量",
  hasErrorEvents = true,
  hasLatencyMetrics = true,
  recoveryScanning = false,
  onChangePreset,
  onChangeAccount,
  onChangeHeatmapMetric,
  onToggleModelFilter,
  onTriggerRecoveryScan,
  onCancelRecoveryScan,
  onDrillDown,
}) => {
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
    return (
      <div className="py-12 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
        尚未加载到{platformLabel ? ` ${platformLabel} ` : ""}用量记录
      </div>
    );
  }

  const currency = dashboard.currency || "USD";
  const fxRate = dashboard.fxRate || 1;
  const totalIn = dashboard.inputTokens + dashboard.cacheReadTokens;
  const accounts = dashboard.availableAccounts ?? [];

  const rangeHint = (() => {
    if (preset === "weeklyQuota") {
      if (dashboard.rangeStatus === "active" && dashboard.rangeResetMs) {
        return `${formatUsageDateTime(dashboard.rangeStartMs, false).replace(/-/g, "/")} - 现在 (${formatCycleShort(dashboard.rangeResetMs)} 重置)`;
      }
      if (dashboard.rangeStatus === "unstarted") return "本轮周限额尚未开始消耗（剩余 100%）";
      if (dashboard.rangeStatus === "expired") return "本轮周限额已到重置时间，等待最新刷新";
      return "最近 7 天（未读取到周限额重置时间）";
    }
    if (preset === "all") return "全部历史记录";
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
      {/* 顶部时间与账号筛选栏 */}
      <div className="flex flex-wrap items-center gap-2.5">
        <MoteHaloSelect
          compact
          aria-label="时间范围"
          data-testid="usage-preset-select"
          value={preset}
          onValueChange={(v) => onChangePreset(v as UsageDatePreset)}
          className="h-[34px] w-auto min-w-[168px] whitespace-nowrap rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          {PresetOptions.map((opt) => (
            <option key={opt.id} value={opt.id}>
              {opt.id === "weeklyQuota" ? periodPresetLabel : opt.label}
            </option>
          ))}
        </MoteHaloSelect>

        <MoteHaloSelect
          compact
          aria-label="筛选账号"
          data-testid="usage-account-select"
          value={accountEmail || dashboard.selectedAccount || "all"}
          onValueChange={onChangeAccount}
          className="h-[34px] w-auto min-w-[136px] max-w-[240px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <option value="all">全部账号</option>
          {accounts.map((email) => (
            <option key={email} value={email}>
              {maskIdentity(email, privacyMode)}
            </option>
          ))}
          {dashboard.hasUnattributed && <option value="__unattributed__">历史未归属</option>}
        </MoteHaloSelect>

        <span className="text-[12px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {rangeHint}
        </span>

        {(dashboard.unattributedCount ?? 0) > 0 && onTriggerRecoveryScan && (
          <button
            type="button"
            data-testid="usage-overview-recovery-btn"
            disabled={recoveryScanning && !onCancelRecoveryScan}
            onClick={recoveryScanning ? onCancelRecoveryScan : onTriggerRecoveryScan}
            className="motehalo-focus-ring inline-flex h-6 items-center gap-1 rounded-full px-2.5 text-[11.5px] font-medium cursor-pointer transition-colors disabled:opacity-50"
            style={{
              backgroundColor: "var(--motehalo-warning-soft)",
              color: "var(--motehalo-warning)",
              border: "1px solid color-mix(in srgb, var(--motehalo-warning) 30%, var(--motehalo-border))",
            }}
          >
            {recoveryScanning
              ? "终止重建归属"
              : `${dashboard.unattributedCount} 条历史未归属 · 重建归属`}
          </button>
        )}

        {modelFilter && (
          <span
            className="inline-flex h-6 items-center gap-1.5 rounded-full px-2.5 text-[11.5px] font-medium"
            style={{
              backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
              color: "var(--motehalo-text-primary)",
              border: "1px solid color-mix(in srgb, var(--usage-primary, var(--motehalo-accent)) 30%, var(--motehalo-border))",
            }}
          >
            <span>模型：{modelFilter}</span>
            <button
              type="button"
              onClick={() => onToggleModelFilter(modelFilter)}
              className="inline-flex h-4 w-4 items-center justify-center rounded-full cursor-pointer hover:bg-black/10"
              aria-label="清除模型筛选"
            >
              <X size={10} />
            </button>
          </span>
        )}
      </div>

      {/* 三大核心 KPI 卡片 */}
      <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
        <div
          data-testid="usage-kpi-requests"
          className="flex flex-col gap-2 rounded-[14px] px-4 py-[15px]"
          style={metricCardStyle}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              请求次数
            </span>
            <span className="inline-flex h-7 w-7 items-center justify-center rounded-[8px]" style={metricIconStyle}>
              <Repeat size={14} />
            </span>
          </div>
          <div
            className="text-[26px] font-semibold leading-[1.2] tracking-[-0.025em] tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
            title={`${dashboard.totalRequests.toLocaleString("en-US")} 次请求`}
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
                {dashboard.successCount} 成功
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
                    {dashboard.errorCount} 错误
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
                    {dashboard.errorCount} 错误
                  </span>
                )
              ) : (
                <span style={{ color: "var(--motehalo-text-tertiary)" }}>0 错误</span>
              )}
            </div>
            {dashboard.retryErrorCount > 0 && (
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{dashboard.retryErrorCount} 重试错误</span>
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
              累计 Token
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
              {formatUsageTokens(totalIn)} 输入 / {formatUsageTokens(dashboard.outputTokens)} 输出
            </span>
            {dashboard.cacheHitPercent != null && (
              <span>
                缓存命中{" "}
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
              参考费用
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
                本机实测 {formatUsageMoney(dashboard.observedCostUsd ?? dashboard.costUsd ?? 0, currency, fxRate)}
                {(dashboard.syncedOtherCostUsd ?? 0) > 0
                  ? ` · 他机同步 ${formatUsageMoney(dashboard.syncedOtherCostUsd, currency, fxRate)}`
                  : ""}
                {(dashboard.estimatedGapCostUsd ?? 0) > 0
                  ? ` · 断档弥补 ${formatUsageMoney(dashboard.estimatedGapCostUsd, currency, fxRate)}`
                  : ""}
              </span>
            ) : (
              <span>
                单次均价 {dashboard.avgCostUsd != null ? formatUsageMoney(dashboard.avgCostUsd, currency, fxRate) : "-"}
              </span>
            )}
            {dashboard.cacheSavingsUsd > 0 && (
              <span style={{ color: "var(--usage-success-text, var(--motehalo-success))" }}>
                缓存约省 {formatUsageMoney(dashboard.cacheSavingsUsd, currency, fxRate)}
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
