import React from "react";
import { Activity, ChevronRight, Zap } from "lucide-react";
import { MoteTooltip } from "@mote/core-design-system";
import {
  cacheHitColor,
  formatCycleShort,
  formatUsageMoney,
  formatUsagePresetShortLabel,
  formatUsagePresetTitle,
  formatUsageTokens,
  getAIPlatformPlugin,
  predictionSourceLabel,
  type AccountUsageSummary,
} from "@mote/ai-sdk";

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

function formatCrShort(v: number | null | undefined): string {
  if (v == null || !Number.isFinite(v)) return "0";
  if (Math.abs(v) >= 1000) return `${(v / 1000).toFixed(1)}K`;
  if (Math.abs(v - Math.round(v)) < 0.05) return String(Math.round(v));
  return v.toFixed(1);
}

function TooltipMetricRow({
  label,
  value,
  sub,
  valueColor,
}: {
  readonly label: string;
  readonly value?: React.ReactNode;
  readonly sub?: React.ReactNode;
  readonly valueColor?: string;
}) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <span className="shrink-0 text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
        {label}
      </span>
      <span className="flex min-w-0 items-baseline justify-end gap-1.5 text-right font-mono tabular-nums">
        {value != null && (
          <span
            className="shrink-0 whitespace-nowrap text-[11px] font-semibold"
            style={{ color: valueColor ?? "var(--mote-text-primary)" }}
          >
            {value}
          </span>
        )}
        {sub ? (
          <span className="truncate text-[10px]" style={{ color: "var(--mote-text-secondary)" }}>
            {sub}
          </span>
        ) : null}
      </span>
    </div>
  );
}

function TooltipCardFooter({ hint }: { readonly hint: string }) {
  return (
    <div
      className="mt-0.5 pt-1.5 text-[10px]"
      style={{ borderTop: "1px solid var(--mote-border)", color: "var(--mote-text-tertiary)" }}
    >
      {hint}
    </div>
  );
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

  // 诚实积分快照模式：Credits 快照燃尽趋势条
  if (metricMode === "credits_ledger") {
    const hasCr = summary?.creditsTotal != null && summary.creditsTotal > 0;
    const usedCr = summary?.creditsUsed ?? 0;
    const totalCr = summary?.creditsTotal ?? 0;
    const burn = summary?.dailyBurnCredits;
    const daysLeft = summary?.estDaysLeft;

    const tooltipContent = (
      <div className="flex min-w-[236px] flex-col gap-1.5">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[11px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            {platformLabel} 积分消耗快照
          </span>
          <span
            className="rounded-[5px] px-1.5 py-[1px] font-mono text-[9.5px] font-medium"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-secondary)",
              border: "1px solid var(--mote-border)",
            }}
          >
            Credits
          </span>
        </div>
        <div className="flex flex-col gap-1">
          <TooltipMetricRow
            label="当前周期已耗"
            value={hasCr ? `${formatCrShort(usedCr)} / ${formatCrShort(totalCr)} Cr` : "待刷新采集"}
            valueColor={hasCr ? "var(--mote-text-primary)" : "var(--mote-text-tertiary)"}
          />
          {burn != null && burn > 0 && (
            <TooltipMetricRow
              label="估算日均消耗"
              value={`${burn.toFixed(1)} Cr/天`}
              sub={daysLeft != null && daysLeft > 0 ? `约可用 ${Math.round(daysLeft)} 天` : undefined}
            />
          )}
        </div>
        <div className="text-[10px] leading-[1.4]" style={{ color: "var(--mote-text-tertiary)" }}>
          官方接口未暴露单次 Token 与缓存明细
        </div>
        <TooltipCardFooter hint="查看 Credits 燃尽趋势与扣减流水" />
      </div>
    );

    return (
      <MoteTooltip
        variant="card"
        content={tooltipContent}
        maxWidth="min(296px, calc(100vw - 16px))"
        testId={`${resolvedTestId}-tooltip`}
      >
        <button
          type="button"
          data-testid={resolvedTestId}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => {
            e.stopPropagation();
            onOpenUsage?.();
          }}
          className="group mote-focus-ring flex h-7 w-full items-center justify-between gap-2 rounded-[9px] border border-[var(--mote-border)] bg-[var(--mote-surface-subtle)] px-2.5 text-left transition-colors cursor-pointer hover:border-[var(--mote-border-strong)] hover:bg-[var(--mote-surface-hover)]"
        >
          <span className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap">
            <Activity
              size={11}
              className="shrink-0 transition-colors"
              style={{ color: hasCr && usedCr > 0 ? "var(--mote-accent)" : "var(--mote-text-tertiary)" }}
            />
            {hasCr ? (
              <>
                <span
                  className="font-mono text-[11px] font-semibold leading-none tabular-nums"
                  style={{ color: "var(--mote-text-primary)" }}
                >
                  {formatCrShort(usedCr)} Cr
                </span>
                <span
                  className="truncate font-mono text-[10px] leading-none tabular-nums"
                  style={{ color: "var(--mote-text-tertiary)" }}
                >
                  / {formatCrShort(totalCr)}
                </span>
              </>
            ) : (
              <span
                className="truncate font-mono text-[10px] leading-none tabular-nums"
                style={{ color: "var(--mote-text-tertiary)" }}
              >
                积分快照 · 待刷新记录
              </span>
            )}
          </span>

          <span className="flex shrink-0 items-center gap-1.5 whitespace-nowrap">
            {burn != null && burn > 0 && (
              <span
                className="font-mono text-[10px] font-medium leading-none tabular-nums"
                style={{ color: "var(--mote-text-secondary)" }}
              >
                日均 {burn.toFixed(1)}
              </span>
            )}
            {daysLeft != null && daysLeft > 0 && (
              <span
                className="font-mono text-[10px] leading-none tabular-nums"
                style={{ color: "var(--mote-text-tertiary)" }}
              >
                ~{Math.round(daysLeft)}天
              </span>
            )}
            <ChevronRight
              size={12}
              className="shrink-0 opacity-60 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:opacity-100"
              style={{ color: "var(--mote-text-secondary)" }}
            />
          </span>
        </button>
      </MoteTooltip>
    );
  }

  // 本地无 JSONL 日志时的诚实降级条
  const isNoLocalLogs = summary?.syncStatus === "no_local_logs" && (summary?.totalTokens ?? 0) === 0;
  if (isNoLocalLogs) {
    const usedCr = summary?.creditsUsed;
    const totCr = summary?.creditsTotal;
    const tooltipContent = (
      <div className="flex min-w-[236px] flex-col gap-1.5">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[11px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            本地用量状态
          </span>
          <span
            className="rounded-[5px] px-1.5 py-[1px] text-[9.5px] font-medium"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-tertiary)",
              border: "1px solid var(--mote-border)",
            }}
          >
            暂无日志
          </span>
        </div>
        {usedCr != null && totCr != null && totCr > 0 && (
          <TooltipMetricRow
            label="积分包累计已耗"
            value={`${formatCrShort(usedCr)} / ${formatCrShort(totCr)} 积分`}
          />
        )}
        <div className="text-[10.5px] leading-[1.45]" style={{ color: "var(--mote-text-secondary)" }}>
          {summary?.syncHint || "未在本机检测到含 usage 的本地 JSONL 会话日志"}
        </div>
        <TooltipCardFooter hint="打开用量统计与 429 日志诊断" />
      </div>
    );
    return (
      <MoteTooltip
        variant="card"
        content={tooltipContent}
        maxWidth="min(296px, calc(100vw - 16px))"
        testId={`${resolvedTestId}-tooltip`}
      >
        <button
          type="button"
          data-testid={resolvedTestId}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => {
            e.stopPropagation();
            onOpenUsage?.();
          }}
          className="group mote-focus-ring flex h-7 w-full items-center justify-between gap-2 rounded-[9px] border border-[var(--mote-border)] bg-[var(--mote-surface-subtle)] px-2.5 text-left transition-colors cursor-pointer hover:border-[var(--mote-border-strong)] hover:bg-[var(--mote-surface-hover)]"
        >
          <span className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap">
            <Activity size={11} className="shrink-0" style={{ color: "var(--mote-text-tertiary)" }} />
            <span
              className="truncate font-mono text-[10px] leading-none tabular-nums"
              style={{ color: "var(--mote-text-tertiary)" }}
            >
              {usedCr != null && totCr != null && totCr > 0
                ? `已耗 ${formatCrShort(usedCr)} / ${formatCrShort(totCr)} 积分`
                : "暂无本地 Token 日志"}
            </span>
          </span>
          <span className="flex shrink-0 items-center gap-1 whitespace-nowrap">
            <span className="font-mono text-[10px] leading-none" style={{ color: "var(--mote-text-tertiary)" }}>
              查看诊断
            </span>
            <ChevronRight
              size={12}
              className="shrink-0 opacity-60 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:opacity-100"
              style={{ color: "var(--mote-text-secondary)" }}
            />
          </span>
        </button>
      </MoteTooltip>
    );
  }

  // 标准费用 + 周期预测（支持按账号独立统计口径与跨端/历史断层估算）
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
      : summary?.predictionSource === "calibrated" || summary?.predictionSource === "cross_window"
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
        <span className="text-[11px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
          {periodTitle}
        </span>
        {isCustomRange ? (
          <span
            className="shrink-0 rounded-[5px] px-1.5 py-[1px] font-mono text-[9.5px] font-medium"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-accent)",
              border: "1px solid var(--mote-border)",
            }}
          >
            {rangeShort}
          </span>
        ) : hasActiveWindow && summary?.windowResetMs ? (
          <span
            className="shrink-0 rounded-[5px] px-1.5 py-[1px] font-mono text-[9.5px] font-medium tabular-nums"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-secondary)",
              border: "1px solid var(--mote-border)",
            }}
          >
            {formatCycleShort(summary.windowResetMs)} 重置
          </span>
        ) : (
          <span
            className="shrink-0 rounded-[5px] px-1.5 py-[1px] text-[9.5px] font-medium"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              color: "var(--mote-text-tertiary)",
              border: "1px solid var(--mote-border)",
            }}
          >
            {sourceDesc}
          </span>
        )}
      </div>

      {isCustomRange && summary?.windowStartMs && summary?.windowEndMs ? (
        <div
          className="-mt-0.5 font-mono text-[10px] tabular-nums"
          style={{ color: "var(--mote-text-tertiary)" }}
        >
          {formatCycleShort(summary.windowStartMs)} — {formatCycleShort(summary.windowEndMs)}
        </div>
      ) : hasActiveWindow && summary?.windowStartMs ? (
        <div
          className="-mt-0.5 font-mono text-[10px] tabular-nums"
          style={{ color: "var(--mote-text-tertiary)" }}
        >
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
              sub={
                summary.requestCount > 0
                  ? `${summary.requestCount} 次 · ${formatUsageTokens(summary.totalTokens)}`
                  : "0 次本地记录"
              }
            />
            {hasSyncedOther && (
              <TooltipMetricRow
                label="他机同步"
                value={formatUsageMoney(syncedOtherCostUsd, currency, fxRate)}
                valueColor="var(--mote-accent)"
                sub={syncedDeviceCount > 0 ? `${syncedDeviceCount} 台已同步设备` : "云端账本拼合"}
              />
            )}
            {hasGap && (
              <TooltipMetricRow
                label="断档弥补"
                value={formatUsageMoney(gapCostUsd, currency, fxRate)}
                valueColor="var(--mote-warning)"
                sub={summary.gapRatioPct ? `占 ${summary.gapRatioPct.toFixed(0)}%` : undefined}
              />
            )}
          </>
        ) : hasUsage && summary ? (
          <TooltipMetricRow
            label={isCustomRange ? `${rangeShort}费用` : "本轮费用"}
            value={formatUsageMoney(displayCostUsd, currency, fxRate)}
            sub={
              summary.requestCount > 0
                ? `${summary.requestCount} 次 · ${formatUsageTokens(summary.totalTokens)}`
                : "官方账单"
            }
          />
        ) : (
          <TooltipMetricRow
            label={isCustomRange ? `${rangeShort}费用` : "本轮费用"}
            value="暂无消耗"
            valueColor="var(--mote-text-tertiary)"
          />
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

        {!spentOnly && summary?.calibrationNote && (
          <TooltipMetricRow label="校准依据" sub={summary.calibrationNote} />
        )}
      </div>

      {summary?.syncHint ? (
        <div className="text-[10px] leading-[1.4]" style={{ color: "var(--mote-text-tertiary)" }}>
          {summary.syncHint}
        </div>
      ) : null}

      <TooltipCardFooter hint="概览、请求明细、缓存分析与价格校准" />
    </div>
  );

  const needsCloudSyncBadge =
    !hasTokenUsage && (summary?.syncStatus === "cloud_unfetched" || summary?.syncStatus === "cloud_unavailable");

  return (
    <MoteTooltip
      variant="card"
      content={tooltipContent}
      maxWidth="min(312px, calc(100vw - 16px))"
      testId={`${resolvedTestId}-tooltip`}
    >
      <button
        type="button"
        data-testid={resolvedTestId}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={(e) => {
          e.stopPropagation();
          onOpenUsage?.();
        }}
        className="group mote-focus-ring flex h-7 w-full items-center justify-between gap-2 rounded-[9px] border border-[var(--mote-border)] bg-[var(--mote-surface-subtle)] px-2.5 text-left transition-colors cursor-pointer hover:border-[var(--mote-border-strong)] hover:bg-[var(--mote-surface-hover)]"
      >
        <span className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap">
          <Activity
            size={11}
            className="shrink-0 transition-colors"
            style={{ color: hasUsage ? "var(--mote-accent)" : "var(--mote-text-tertiary)" }}
          />
          {isCustomRange ? (
            <>
              <span
                className="font-mono text-[10.5px] font-semibold leading-none tabular-nums"
                style={{ color: hasUsage ? "var(--mote-text-primary)" : "var(--mote-text-secondary)" }}
              >
                {rangeShort} {formatUsageMoney(displayCostUsd, currency, fxRate)}
              </span>
              {!spentOnly && (
                <span
                  className="truncate font-mono text-[10px] leading-none tabular-nums"
                  style={{ color: "var(--mote-text-tertiary)" }}
                >
                  · {periodLabel} {predPrefix}
                  {formatUsageMoney(predictedBudget, currency, fxRate, true)}
                </span>
              )}
            </>
          ) : !hasUsage ? (
            <span
              className="truncate font-mono text-[10px] leading-none tabular-nums"
              style={{ color: "var(--mote-text-tertiary)" }}
            >
              {spentOnly
                ? `${periodLabel} ${formatUsageMoney(0, currency, fxRate)}`
                : `本轮 ${formatUsageMoney(0, currency, fxRate)} · ${periodLabel} ${predPrefix}${formatUsageMoney(predictedBudget, currency, fxRate, true)}`}
            </span>
          ) : (
            <>
              <span
                className="font-mono text-[11px] font-semibold leading-none tabular-nums"
                style={{ color: "var(--mote-text-primary)" }}
              >
                {formatUsageMoney(displayCostUsd, currency, fxRate)}
              </span>
              {!spentOnly ? (
                <span
                  className="truncate font-mono text-[10px] leading-none tabular-nums"
                  style={{ color: "var(--mote-text-tertiary)" }}
                >
                  / {predPrefix}
                  {formatUsageMoney(predictedBudget, currency, fxRate, true)}
                </span>
              ) : (
                <span
                  className="truncate font-mono text-[10px] leading-none"
                  style={{ color: "var(--mote-text-tertiary)" }}
                >
                  · {periodLabel}
                </span>
              )}
            </>
          )}
        </span>

        <span className="flex shrink-0 items-center gap-1.5 whitespace-nowrap">
          {hasTokenUsage && hitPct != null && (
            <span
              className="inline-flex items-center gap-0.5 font-mono text-[10px] font-semibold leading-none tabular-nums"
              style={{ color: cacheHitColor(hitPct) }}
            >
              <Zap size={9.5} className="shrink-0" />
              {hitPct.toFixed(1)}%
            </span>
          )}
          {hasTokenUsage && summary && summary.totalTokens > 0 && (
            <span
              className="font-mono text-[10px] leading-none tabular-nums"
              style={{ color: "var(--mote-text-tertiary)" }}
            >
              {formatUsageTokens(summary.totalTokens)}
            </span>
          )}
          {needsCloudSyncBadge && (
            <span
              className="font-mono text-[10px] leading-none"
              style={{ color: "var(--mote-text-tertiary)" }}
            >
              同步明细
            </span>
          )}
          <ChevronRight
            size={12}
            className="shrink-0 opacity-60 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:opacity-100"
            style={{ color: "var(--mote-text-secondary)" }}
          />
        </span>
      </button>
    </MoteTooltip>
  );
};
