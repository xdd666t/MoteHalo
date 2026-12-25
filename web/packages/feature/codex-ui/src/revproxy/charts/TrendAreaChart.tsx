import "../../locales/zh-CN";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { Report } from "../types";

export type TrendMetric = "n" | "tokens" | "p50" | "cost" | "errors" | "cached" | "p95" | "totalP95";

interface TrendPoint {
  readonly ts: number;
  readonly value: number;
  readonly n: number;
  readonly errors: number;
}

export interface TrendAreaChartProps {
  readonly report: Report;
  readonly metric: TrendMetric;
  readonly metricLabel: string;
  readonly from: number;
  readonly to: number;
  readonly formatValue: (metric: TrendMetric, v: number) => string;
  readonly formatTime: (ts: number) => string;
  readonly onSelectRange: (range: { from: number; to: number }) => void;
}

function buildSmoothPath(coords: readonly { x: number; y: number }[]): string {
  if (coords.length === 0) return "";
  if (coords.length === 1) return `M${coords[0]!.x.toFixed(1)} ${coords[0]!.y.toFixed(1)}`;
  const parts = [`M${coords[0]!.x.toFixed(1)} ${coords[0]!.y.toFixed(1)}`];
  for (let i = 0; i < coords.length - 1; i++) {
    const p0 = coords[Math.max(0, i - 1)]!;
    const p1 = coords[i]!;
    const p2 = coords[i + 1]!;
    const p3 = coords[Math.min(coords.length - 1, i + 2)]!;
    const cp1x = p1.x + (p2.x - p0.x) / 6;
    const cp1y = p1.y + (p2.y - p0.y) / 6;
    const cp2x = p2.x - (p3.x - p1.x) / 6;
    const cp2y = p2.y - (p3.y - p1.y) / 6;
    parts.push(
      `C${cp1x.toFixed(1)} ${cp1y.toFixed(1)}, ${cp2x.toFixed(1)} ${cp2y.toFixed(1)}, ${p2.x.toFixed(1)} ${p2.y.toFixed(1)}`,
    );
  }
  return parts.join(" ");
}

function clampCoordY(y: number, top: number, bottom: number): number {
  return Math.max(top, Math.min(bottom, y));
}

export const TrendAreaChart: React.FC<TrendAreaChartProps> = ({
  report,
  metric,
  metricLabel,
  from,
  to,
  formatValue,
  formatTime,
  onSelectRange,
}) => {
  useAppLocale();
  const wrapRef = useRef<HTMLDivElement>(null);
  // @ephemeral-state: 图表当前容器宽度与悬停数据点索引
  const [width, setWidth] = useState(560);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  useEffect(() => {
    const el = wrapRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const update = () => {
      const next = Math.round(el.getBoundingClientRect().width);
      if (next >= 220) setWidth(next);
    };
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const points = useMemo<TrendPoint[]>(() => {
    const step = report.step;
    if (!step) return [];
    const result: TrendPoint[] = [];
    const d = new Date(from);
    if (step === 86400000) d.setHours(0, 0, 0, 0);
    else d.setTime(Math.floor(from / step) * step);
    while (+d < to && result.length < 240) {
      const v = report.series[+d];
      result.push({ ts: +d, value: v?.[metric] ?? 0, n: v?.n ?? 0, errors: v?.errors ?? 0 });
      if (step === 86400000) d.setDate(d.getDate() + 1);
      else d.setTime(+d + step);
    }
    return result;
  }, [report, metric, from, to]);

  const hasData = points.some((p) => p.value > 0 || p.errors > 0);
  if (!hasData) {
    return (
      <div
        ref={wrapRef}
        className="grid h-[182px] place-items-center rounded-[10px] text-xs text-ink-muted"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        {report.total.n ? t("codex:revproxy.charts.trendNoMetric") : t("codex:revproxy.charts.trendNoData")}
      </div>
    );
  }

  const height = 166;
  const padL = 46;
  const padR = 12;
  const padT = 12;
  const padB = 22;
  const plotW = Math.max(120, width - padL - padR);
  const plotH = height - padT - padB;
  const peak = Math.max(0.0001, ...points.map((p) => p.value));
  const maxErr = Math.max(1, ...points.map((p) => p.errors));
  const coords = points.map((p, i) => ({
    x: padL + (plotW * i) / Math.max(1, points.length - 1),
    y: clampCoordY(padT + plotH - (plotH * p.value) / peak, padT, padT + plotH),
  }));
  const linePath = buildSmoothPath(coords);
  const areaPath = `${linePath} L${coords[coords.length - 1]!.x.toFixed(1)} ${(padT + plotH).toFixed(1)} L${coords[0]!.x.toFixed(1)} ${(padT + plotH).toFixed(1)} Z`;
  const activePt = hoverIdx !== null ? points[hoverIdx] : undefined;
  const activeCoord = hoverIdx !== null ? coords[hoverIdx] : undefined;
  const canInspect = (ts: number) => ts >= Date.now() - 30 * 86400000;
  const yTicks = [1, 0.5, 0];
  const barW = Math.max(2, Math.min(8, plotW / Math.max(12, points.length) - 1));

  return (
    <div ref={wrapRef} className="relative select-none" onMouseLeave={() => setHoverIdx(null)}>
      <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="block w-full overflow-visible">
        <defs>
          <linearGradient id="motehalo-rp-trend-fill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--motehalo-accent)" stopOpacity="0.24" />
            <stop offset="100%" stopColor="var(--motehalo-accent)" stopOpacity="0.01" />
          </linearGradient>
        </defs>
        {yTicks.map((ratio) => {
          const y = padT + plotH * (1 - ratio);
          return (
            <g key={ratio}>
              <line x1={padL} y1={y} x2={width - padR} y2={y} stroke="var(--motehalo-border)" strokeDasharray={ratio === 0 ? undefined : "3 4"} />
              <text x={padL - 6} y={y + 3.5} textAnchor="end" fill="var(--motehalo-text-tertiary)" fontSize="10" fontFamily="var(--motehalo-font-mono, monospace)">
                {formatValue(metric, peak * ratio)}
              </text>
            </g>
          );
        })}
        <path d={areaPath} fill="url(#motehalo-rp-trend-fill)" />
        {metric !== "errors" &&
          points.map((p, i) => {
            if (p.errors <= 0) return null;
            const h = Math.max(3, (p.errors / maxErr) * (plotH * 0.28));
            const cx = coords[i]!.x;
            return (
              <rect
                key={`err-${p.ts}`}
                x={cx - barW / 2}
                y={padT + plotH - h}
                width={barW}
                height={h}
                rx={1.5}
                fill="var(--motehalo-danger)"
                fillOpacity={0.55}
              />
            );
          })}
        <path d={linePath} fill="none" stroke="var(--motehalo-accent)" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
        {activeCoord && (
          <g>
            <line x1={activeCoord.x} y1={padT} x2={activeCoord.x} y2={padT + plotH} stroke="var(--motehalo-accent)" strokeOpacity="0.45" strokeDasharray="3 3" />
            <circle cx={activeCoord.x} cy={activeCoord.y} r="5.5" fill="var(--motehalo-accent)" fillOpacity="0.18" />
            <circle cx={activeCoord.x} cy={activeCoord.y} r="3" fill="var(--motehalo-surface)" stroke="var(--motehalo-accent)" strokeWidth="2" />
          </g>
        )}
        <text x={padL} y={height - 4} fill="var(--motehalo-text-tertiary)" fontSize="10" fontFamily="var(--motehalo-font-mono, monospace)">
          {formatTime(from)}
        </text>
        <text x={width - padR} y={height - 4} textAnchor="end" fill="var(--motehalo-text-tertiary)" fontSize="10" fontFamily="var(--motehalo-font-mono, monospace)">
          {formatTime(to)}
        </text>
      </svg>

      <div
        className="absolute flex"
        style={{ left: padL, right: padR, top: padT, bottom: padB }}
      >
        {points.map((p, i) => (
          <button
            key={p.ts}
            type="button"
            className="min-w-0 flex-1 cursor-pointer bg-transparent focus:outline-none"
            aria-label={`${formatTime(p.ts)} ${formatValue(metric, p.value)}`}
            title={canInspect(p.ts) ? t("codex:revproxy.charts.drillTip") : t("codex:revproxy.charts.expiredTip")}
            onMouseEnter={() => setHoverIdx(i)}
            onFocus={() => setHoverIdx(i)}
            onClick={() => {
              if (canInspect(p.ts)) onSelectRange({ from: p.ts, to: points[i + 1]?.ts ?? to });
            }}
          />
        ))}
      </div>

      {activePt && activeCoord && (
        <div
          className="pointer-events-none absolute z-10 rounded-[9px] px-2.5 py-1.5 text-[11px] shadow-md"
          style={{
            top: 4,
            left: Math.max(padL, Math.min(width - 178, activeCoord.x - 80)),
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border)",
            boxShadow: "var(--motehalo-shadow-float)",
          }}
        >
          <div className="font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {formatTime(activePt.ts)}
          </div>
          <div className="mt-0.5 flex items-center gap-2 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            <span>{metricLabel}</span>
            <span className="font-mono font-semibold text-accent-ink">{formatValue(metric, activePt.value)}</span>
          </div>
          <div className="mt-0.5 flex items-center gap-2 font-mono text-[10px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            <span>{t("codex:revproxy.charts.reqCount", { count: activePt.n })}</span>
            {activePt.errors > 0 && <span style={{ color: "var(--motehalo-danger-text)" }}>{t("codex:revproxy.charts.errCount", { count: activePt.errors })}</span>}
          </div>
        </div>
      )}
    </div>
  );
};
