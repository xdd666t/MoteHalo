import React, { useMemo, useState } from "react";
import { formatUsageMoney, formatUsageTokens, type HeatmapCell, type ModelStat } from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { UsageHoverTooltip, useUsageHoverTip } from "./UsageSurfaceTokens";

const ChartPalette = [
  "var(--usage-primary, var(--motehalo-accent))",
  "var(--usage-success-fill, #3b9b6f)",
  "#d98a2b",
  "#7c6ee6",
  "#2f9cb0",
  "var(--motehalo-text-tertiary)",
] as const;

export function modelChartColor(index: number): string {
  return ChartPalette[index % ChartPalette.length]!;
}

function softChartColor(color: string): string {
  return `color-mix(in oklab, ${color} 82%, var(--motehalo-surface))`;
}

function formatHeatRangeTip(startMs: number, endMs: number, shortTime: boolean): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  const s = new Date(startMs);
  const e = new Date(endMs);
  const sDate = `${pad(s.getMonth() + 1)}/${pad(s.getDate())}`;
  const sTime = `${pad(s.getHours())}:${pad(s.getMinutes())}`;
  const eDate = `${pad(e.getMonth() + 1)}/${pad(e.getDate())}`;
  const eTime = `${pad(e.getHours())}:${pad(e.getMinutes())}`;
  if (shortTime) {
    return `${sDate} ${sTime} - ${eTime}`;
  }
  return `${sDate} ${sTime} - ${eDate} ${eTime}`;
}

export const UsageSparkline: React.FC<{
  readonly values: readonly number[];
  readonly strokeColor?: string;
  readonly idSuffix: string;
}> = ({ values, strokeColor = "var(--usage-primary, var(--motehalo-accent))", idSuffix }) => {
  const width = 300;
  const height = 36;
  const padTop = 4;
  const padBottom = 2;

  const { linePath, areaPath, hasData } = useMemo(() => {
    if (values.length === 0) {
      return { linePath: "", areaPath: "", hasData: false };
    }
    const maxVal = Math.max(...values, 0);
    if (maxVal <= 0) {
      const y = height - padBottom;
      return {
        linePath: `M 0 ${y} L ${width} ${y}`,
        areaPath: "",
        hasData: false,
      };
    }
    const ptsInput = values.length > 1 ? values : [values[0]!, values[0]!];
    const stepX = width / (ptsInput.length - 1);
    const usableH = height - padTop - padBottom;
    const pts = ptsInput.map((v, idx) => {
      const x = Number((idx * stepX).toFixed(2));
      const ratio = Math.max(0, Math.min(1, v / maxVal));
      const y = Number((height - padBottom - ratio * usableH).toFixed(2));
      return { x, y };
    });
    const line = pts.map((p, i) => `${i === 0 ? "M" : "L"} ${p.x} ${p.y}`).join(" ");
    const area = `${line} L ${pts[pts.length - 1]!.x} ${height} L ${pts[0]!.x} ${height} Z`;
    return { linePath: line, areaPath: area, hasData: true };
  }, [values]);

  const gradId = `motehalo-spark-${idSuffix}`;

  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      className="mt-auto block h-[34px] w-full overflow-visible"
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={strokeColor} stopOpacity="0.11" />
          <stop offset="100%" stopColor={strokeColor} stopOpacity="0.01" />
        </linearGradient>
      </defs>
      {hasData && areaPath && <path d={areaPath} fill={`url(#${gradId})`} />}
      <path
        d={linePath}
        fill="none"
        stroke={strokeColor}
        strokeWidth={hasData ? 1.5 : 1}
        strokeOpacity={hasData ? 0.9 : 0.22}
        strokeLinecap="round"
        strokeLinejoin="round"
        vectorEffect="non-scaling-stroke"
      />
    </svg>
  );
};

export type HeatmapMetric = "tokens" | "requests" | "cost";

const HEAT_OPACITY_LEVELS = [1, 0.28, 0.48, 0.72, 0.96] as const;

export const UsageHeatmapCard: React.FC<{
  readonly cells: readonly HeatmapCell[];
  readonly currency: string;
  readonly fxRate: number;
  readonly metric?: HeatmapMetric;
  readonly onChangeMetric?: (metric: HeatmapMetric) => void;
}> = ({ cells, currency, fxRate, metric: controlledMetric, onChangeMetric }) => {
  const locale = useAppLocale();
  const [innerMetric, setInnerMetric] = useState<HeatmapMetric>("tokens");
  const metric = controlledMetric ?? innerMetric;
  const setMetric = (next: HeatmapMetric) => {
    setInnerMetric(next);
    onChangeMetric?.(next);
  };
  const { containerRef, tip, showTip, hideTip } = useUsageHoverTip();

  const hasActivity = useMemo(
    () => cells.some((c) => c.tokens > 0 || c.requests > 0 || c.costUsd > 0),
    [cells],
  );

  const { cellViews, ticks, totalCols, leadSpacers } = useMemo(() => {
    let max = 0;
    for (const c of cells) {
      const v = metric === "tokens" ? c.tokens : metric === "cost" ? c.costUsd : c.requests;
      if (v > max) max = v;
    }
    const maxVal = max > 0 ? max : 1e-9;
    const len = cells.length;
    const cols = Math.min(53, Math.max(1, Math.ceil(len / 7)));
    const spacers = Math.max(0, cols * 7 - len);
    const spanMs = len > 0 ? Math.max(0, cells[len - 1]!.endMs - cells[0]!.startMs) : 0;
    const isShort = spanMs <= 48 * 3600 * 1000;
    const pad = (n: number) => String(n).padStart(2, "0");
    const fmtTick = (ms: number) => {
      const d = new Date(ms);
      return isShort
        ? `${pad(d.getHours())}:${pad(d.getMinutes())}`
        : `${pad(d.getMonth() + 1)}/${pad(d.getDate())}`;
    };
    const fmtVal = (v: number) =>
      metric === "cost"
        ? formatUsageMoney(v, currency, fxRate)
        : metric === "tokens"
          ? formatUsageTokens(v)
          : t("aiUsage:charts.reqsUnit", { count: v });
    const views = cells.map((c) => {
      const val = metric === "tokens" ? c.tokens : metric === "cost" ? c.costUsd : c.requests;
      const level = val > 0 ? Math.max(1, Math.min(4, Math.ceil((val / maxVal) * 4))) : 0;
      const label = `${formatHeatRangeTip(c.startMs, c.endMs, isShort)}: ${fmtVal(val)}`;
      return { level, label };
    });
    const rawTickIndices =
      len === 0
        ? []
        : len === 1
          ? [0]
          : cols <= 8
            ? [0, len - 1]
            : len >= 5
              ? [0, Math.floor(len * 0.25), Math.floor(len * 0.5), Math.floor(len * 0.75), len - 1]
              : [0, len - 1];
    const usedCols = new Set<number>();
    const computedTicks: { readonly col: number; readonly label: string }[] = [];
    for (const idx of rawTickIndices) {
      const col = Math.floor((spacers + idx) / 7);
      if (usedCols.has(col)) continue;
      usedCols.add(col);
      computedTicks.push({ col, label: fmtTick(cells[idx]!.startMs) });
    }
    return {
      cellViews: views,
      ticks: computedTicks,
      totalCols: cols,
      leadSpacers: spacers,
    };
  }, [cells, metric, currency, fxRate, locale]);

  return (
    <section
      ref={containerRef}
      onMouseLeave={hideTip}
      className="relative flex flex-col gap-3 rounded-[14px] px-[18px] pt-4 pb-4"
      style={{
        backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
      }}
    >
      <UsageHoverTooltip tip={tip} />

      <div className="flex items-center justify-between gap-3">
        <h2 className="text-[14px] font-medium leading-[1.35]" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("aiUsage:charts.heatmapTitle")}
        </h2>
        <div
          className="inline-flex items-center gap-0.5 rounded-full p-[2px]"
          style={{
            backgroundColor: "var(--usage-pill-track, var(--motehalo-surface-subtle))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          {(
            [
              { id: "tokens", label: t("aiUsage:charts.metricTokens") },
              { id: "requests", label: t("aiUsage:charts.metricRequests") },
              { id: "cost", label: t("aiUsage:charts.metricCost") },
            ] as const
          ).map((item) => {
            const active = metric === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => setMetric(item.id)}
                className="h-[26px] rounded-full px-3 text-[12px] cursor-pointer transition-colors"
                style={{
                  fontWeight: active ? 500 : 400,
                  backgroundColor: active ? "var(--usage-pill-active, var(--motehalo-surface))" : "transparent",
                  color: active ? "var(--motehalo-text-primary)" : "var(--motehalo-text-secondary)",
                  boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
                }}
              >
                {item.label}
              </button>
            );
          })}
        </div>
      </div>

      {cells.length === 0 || !hasActivity ? (
        <div
          data-testid="usage-heatmap-empty"
          className="flex min-h-[104px] items-center justify-center rounded-[10px] px-4 py-6 text-center text-[12px]"
          style={{
            backgroundColor: "var(--usage-cell-empty, var(--motehalo-surface-subtle))",
            color: "var(--motehalo-text-tertiary)",
          }}
        >
          {t("aiUsage:charts.heatmapEmpty")}
        </div>
      ) : (
        <div className="flex flex-col gap-1.5 overflow-x-auto">
          <div
            data-testid="usage-heatmap"
            data-cols={totalCols}
            data-lead-spacers={leadSpacers}
            className="grid gap-[4px]"
            style={{
              width: totalCols < 53 ? `min(100%, ${totalCols * 18}px)` : "100%",
              minWidth: totalCols >= 53 ? "460px" : undefined,
              marginLeft: totalCols < 53 ? "auto" : undefined,
              gridTemplateColumns: `repeat(${totalCols}, minmax(0, 1fr))`,
              gridTemplateRows: "repeat(7, minmax(0, 1fr))",
              gridAutoFlow: "column",
              aspectRatio: `${totalCols} / 7`,
            }}
          >
            {leadSpacers > 0 &&
              Array.from({ length: leadSpacers }, (_, idx) => (
                <span key={`spacer-${idx}`} aria-hidden="true" data-heatmap-spacer="true" className="block min-h-[7px] w-full" />
              ))}
            {cellViews.map((cell, idx) => (
              <span
                key={idx}
                role="img"
                aria-label={cell.label}
                onMouseEnter={(e) => showTip(e.currentTarget, cell.label)}
                className="block min-h-[7px] w-full rounded-[3px] transition-transform duration-100 hover:scale-[1.18] hover:outline hover:outline-1 hover:outline-[var(--usage-primary,var(--motehalo-accent))]"
                style={{
                  backgroundColor:
                    cell.level > 0
                      ? "var(--usage-primary, var(--motehalo-accent))"
                      : "var(--usage-cell-empty, var(--motehalo-surface-subtle))",
                  opacity: HEAT_OPACITY_LEVELS[cell.level],
                }}
              />
            ))}
          </div>

          {ticks.length > 0 && (
            <div
              data-testid="usage-heatmap-ticks"
              className="grid items-center text-[10.5px] tabular-nums"
              style={{
                width: totalCols < 53 ? `min(100%, ${totalCols * 18}px)` : "100%",
                minWidth: totalCols >= 53 ? "460px" : undefined,
                marginLeft: totalCols < 53 ? "auto" : undefined,
                gridTemplateColumns: `repeat(${totalCols}, minmax(0, 1fr))`,
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              {ticks.map((tick, i) => {
                const isFirst = i === 0;
                const isLast = i === ticks.length - 1;
                return (
                  <span
                    key={`${tick.col}-${tick.label}`}
                    style={{
                      gridColumn: tick.col + 1,
                      gridRow: 1,
                      justifySelf: isLast ? "end" : isFirst ? "start" : "center",
                    }}
                    className="whitespace-nowrap"
                  >
                    {tick.label}
                  </span>
                );
              })}
            </div>
          )}
        </div>
      )}
    </section>
  );
};

export function formatHealthSuccessRate(success: number, errors: number): string {
  const completed = success + errors;
  if (completed <= 0) return "-";
  if (errors <= 0) return "100%";
  if (success <= 0) return "0%";
  const pct = (success / completed) * 100;
  if (pct >= 99.5) {
    const capped = Math.min(99.9, Math.round(pct * 10) / 10);
    return `${capped.toFixed(1)}%`;
  }
  return `${Math.round(pct)}%`;
}

export const ModelHealthTimelineCard: React.FC<{
  readonly models: readonly ModelStat[];
  readonly totalSuccess: number;
  readonly totalErrors: number;
}> = ({ models, totalSuccess, totalErrors }) => {
  useAppLocale();
  const activeModels = models.filter((m) => m.requests > 0).slice(0, 8);
  const completed = totalSuccess + totalErrors;
  const overallRate =
    completed > 0
      ? t("aiUsage:charts.successRateSummary", { rate: formatHealthSuccessRate(totalSuccess, totalErrors) })
      : "-";
  const { containerRef, tip, showTip, hideTip } = useUsageHoverTip();

  return (
    <section
      ref={containerRef}
      onMouseLeave={hideTip}
      className="relative flex flex-col gap-3 rounded-[14px] px-[18px] pt-4 pb-[18px]"
      style={{
        backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
      }}
    >
      <UsageHoverTooltip tip={tip} />

      <div className="flex items-center justify-between gap-2">
        <h2 className="text-[14px] font-medium leading-[1.35]" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("aiUsage:charts.modelHealthTitle")}
        </h2>
        <span className="text-[12px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {overallRate}
        </span>
      </div>

      {activeModels.length === 0 ? (
        <div className="py-4 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiUsage:charts.noModelReqs")}
        </div>
      ) : (
        <div className="flex flex-col gap-2.5">
          {activeModels.map((m) => {
            const rate = formatHealthSuccessRate(m.success, m.errors);
            return (
              <div
                key={m.id || "__unknown__"}
                className="grid items-center gap-2.5 text-[12px]"
                style={{ gridTemplateColumns: "140px minmax(0, 1fr) 46px" }}
              >
                <span
                  className="truncate"
                  style={{ color: "var(--motehalo-text-primary)" }}
                  title={m.id || t("aiUsage:charts.unknownModel")}
                >
                  {m.id || t("aiUsage:charts.unknownModel")}
                </span>
                <div className="grid gap-[3.5px]" style={{ gridTemplateColumns: "repeat(32, minmax(0, 1fr))" }}>
                  {Array.from({ length: 32 }, (_, idx) => {
                    const b = m.healthBuckets[idx];
                    const hasData = Boolean(b && (b.good > 0 || b.errors > 0 || b.recorded > 0));
                    const bg =
                      b && b.errors > 0
                        ? "var(--usage-danger-fill, var(--motehalo-danger))"
                        : b && b.good > 0
                          ? "var(--usage-success-fill, var(--motehalo-success))"
                          : b && b.recorded > 0
                            ? "var(--usage-primary-soft, var(--motehalo-accent-soft))"
                            : "var(--usage-cell-empty, var(--motehalo-surface-subtle))";
                    const summaryText = hasData && b
                      ? `${t("aiUsage:charts.bucketSummary", { good: b.good, total: b.good + b.errors })}${
                          b.errors > 0 ? t("aiUsage:charts.bucketErrors", { count: b.errors }) : ""
                        }${
                          b.recorded > 0 ? t("aiUsage:charts.bucketRecorded", { count: b.recorded }) : ""
                        }`
                      : t("aiUsage:charts.bucketNoReqs");
                    const subText =
                      b && b.retryErrorCount > 0
                        ? b.retryErrorCount === 1 ? t("aiUsage:charts.bucketRetryErrorsOne") : t("aiUsage:charts.bucketRetryErrors", { count: b.retryErrorCount })
                        : undefined;
                    return (
                      <span
                        key={idx}
                        aria-label={summaryText}
                        onMouseEnter={(e) => showTip(e.currentTarget, summaryText, subText)}
                        className="block h-[16px] rounded-[3.5px] transition-opacity duration-100 hover:opacity-100"
                        style={{
                          backgroundColor: bg,
                          opacity: b && b.good > 0 && b.errors === 0 ? 0.78 : b && b.errors > 0 ? 0.92 : 1,
                        }}
                      />
                    );
                  })}
                </div>
                <span className="text-right text-[12px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {rate}
                </span>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
};

interface DonutCardProps {
  readonly mode: "tokens" | "cost";
  readonly title: string;
  readonly total: number;
  readonly items: readonly {
    readonly id: string;
    readonly label: string;
    readonly tokens: number;
    readonly costUsd: number;
    readonly clickable: boolean;
  }[];
  readonly currency: string;
  readonly fxRate: number;
  readonly selectedModel: string;
  readonly onSelectModel: (modelId: string) => void;
}

const DistributionDonutCard: React.FC<DonutCardProps> = ({
  mode,
  title,
  total,
  items,
  currency,
  fxRate,
  selectedModel,
  onSelectModel,
}) => {
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const { containerRef, tip, showTip, hideTip } = useUsageHoverTip();
  const r = 78;
  const circ = 2 * Math.PI * r;
  let offset = 0;

  return (
    <section
      ref={containerRef}
      onMouseLeave={() => {
        setHoveredId(null);
        hideTip();
      }}
      className="relative flex flex-col gap-3 rounded-[14px] px-4 pt-4 pb-4"
      style={{
        backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
      }}
    >
      <UsageHoverTooltip tip={tip} />

      <h2 className="text-[14px] font-medium leading-[1.35]" style={{ color: "var(--motehalo-text-primary)" }}>
        {title}
      </h2>

      {items.length === 0 || total <= 0 ? (
        <div className="py-6 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiUsage:charts.noDistributionData")}
        </div>
      ) : (
        <div className="grid grid-cols-[128px_minmax(0,1fr)] items-center gap-4">
          <div className="relative h-[128px] w-[128px] shrink-0">
            <svg viewBox="0 0 200 200" className="block h-full w-full">
              <circle
                cx="100"
                cy="100"
                r={r}
                fill="none"
                stroke="color-mix(in srgb, var(--motehalo-text-tertiary) 18%, transparent)"
                strokeWidth="12"
              />
              {items.map((item, idx) => {
                const v = mode === "cost" ? item.costUsd : item.tokens;
                if (v <= 0) return null;
                const share = v / total;
                const segLen = share * circ;
                const gap = items.length > 1 ? Math.min(3, segLen * 0.25) : 0;
                const dash = Math.max(0, segLen - gap);
                const start = offset + gap / 2;
                offset += segLen;
                const rawColor = modelChartColor(idx);
                const isHovered = hoveredId === item.id;
                const isDimmed = Boolean(selectedModel && selectedModel !== item.id);
                const valText =
                  mode === "cost" ? formatUsageMoney(v, currency, fxRate) : formatUsageTokens(v);
                const tipText = `${item.label}: ${valText} (${(share * 100).toFixed(1)}%)`;
                return (
                  <circle
                    key={item.id}
                    cx="100"
                    cy="100"
                    r={r}
                    fill="none"
                    stroke={isHovered ? rawColor : softChartColor(rawColor)}
                    strokeWidth="12"
                    strokeDasharray={`${dash} ${Math.max(0, circ - dash)}`}
                    strokeDashoffset={-start}
                    transform="rotate(-90 100 100)"
                    className={
                      item.clickable
                        ? "cursor-pointer transition-[stroke,opacity] duration-150"
                        : "transition-[stroke,opacity] duration-150"
                    }
                    style={{ opacity: isDimmed ? 0.28 : 1 }}
                    onMouseEnter={(e) => {
                      setHoveredId(item.id);
                      showTip(e.currentTarget, tipText);
                    }}
                    onMouseLeave={() => {
                      setHoveredId(null);
                      hideTip();
                    }}
                    onClick={() => item.clickable && onSelectModel(item.id)}
                  />
                );
              })}
            </svg>
            <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-0.5 text-center">
              <span
                className="max-w-[72%] truncate text-[16px] font-semibold leading-tight tracking-[-0.025em] tabular-nums"
                style={{ color: "var(--motehalo-text-primary)" }}
              >
                {mode === "cost" ? formatUsageMoney(total, currency, fxRate) : formatUsageTokens(total)}
              </span>
              <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {mode === "cost" ? t("aiUsage:charts.costWithCurrency", { currency }) : t("aiUsage:charts.metricTokens")}
              </span>
            </div>
          </div>

          <div className="flex min-w-0 flex-col gap-1.5">
            {items.map((item, idx) => {
              const v = mode === "cost" ? item.costUsd : item.tokens;
              const sharePct = total > 0 ? ((v / total) * 100).toFixed(1) : "0.0";
              const active = selectedModel === item.id;
              const rawColor = modelChartColor(idx);
              return (
                <button
                  key={item.id}
                  type="button"
                  disabled={!item.clickable}
                  onMouseEnter={() => setHoveredId(item.id)}
                  onMouseLeave={() => setHoveredId(null)}
                  onClick={() => item.clickable && onSelectModel(item.id)}
                  className="grid grid-cols-[minmax(0,1fr)_max-content_42px] items-center gap-x-2.5 rounded-[7px] px-2 py-1 text-left text-[12px] transition-colors cursor-pointer disabled:cursor-default hover:bg-[var(--motehalo-surface-subtle)]"
                  style={{
                    backgroundColor: active ? "var(--usage-primary-soft, var(--motehalo-accent-soft))" : undefined,
                  }}
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <span
                      className="h-[7px] w-[7px] shrink-0 rounded-full"
                      style={{ backgroundColor: softChartColor(rawColor) }}
                    />
                    <span className="truncate" style={{ color: "var(--motehalo-text-primary)" }}>
                      {item.label}
                    </span>
                  </span>
                  <span className="text-right tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {mode === "cost" ? formatUsageMoney(v, currency, fxRate) : formatUsageTokens(v)}
                  </span>
                  <span className="text-right text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {sharePct}%
                  </span>
                </button>
              );
            })}
          </div>
        </div>
      )}
    </section>
  );
};

export const ModelDistributionPair: React.FC<{
  readonly models: readonly ModelStat[];
  readonly totalTokens: number;
  readonly totalCostUsd: number | null;
  readonly currency: string;
  readonly fxRate: number;
  readonly selectedModel: string;
  readonly onSelectModel: (modelId: string) => void;
}> = ({ models, totalTokens, totalCostUsd, currency, fxRate, selectedModel, onSelectModel }) => {
  const locale = useAppLocale();
  const top = useMemo(() => {
    const active = models.filter((m) => m.tokens > 0 || (m.costUsd ?? 0) > 0);
    const head = active.slice(0, 5).map((m) => ({
      id: m.id || "__unknown__",
      label: m.id || t("aiUsage:charts.unknownModel"),
      tokens: m.tokens,
      costUsd: m.costUsd ?? 0,
      clickable: true,
    }));
    const rest = active.slice(5);
    if (rest.length > 0) {
      head.push({
        id: "__other__",
        label: t("aiUsage:charts.otherModels"),
        tokens: rest.reduce((s, m) => s + m.tokens, 0),
        costUsd: rest.reduce((s, m) => s + (m.costUsd ?? 0), 0),
        clickable: false,
      });
    }
    return head;
  }, [models, locale]);

  return (
    <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
      <DistributionDonutCard
        mode="tokens"
        title={t("aiUsage:charts.tokenDistTitle")}
        total={totalTokens}
        items={top}
        currency={currency}
        fxRate={fxRate}
        selectedModel={selectedModel}
        onSelectModel={onSelectModel}
      />
      <DistributionDonutCard
        mode="cost"
        title={t("aiUsage:charts.costDistTitle")}
        total={totalCostUsd ?? 0}
        items={top}
        currency={currency}
        fxRate={fxRate}
        selectedModel={selectedModel}
        onSelectModel={onSelectModel}
      />
    </div>
  );
};
