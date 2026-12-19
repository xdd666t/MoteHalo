import React, { useState } from "react";
import { AlertTriangle, CalendarRange, TrendingDown, TrendingUp } from "lucide-react";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import {
  formatCredits,
  formatCreditUnitRate,
  formatCycleShort,
  formatUsageDateTime,
  formatUsageMoney,
  maskIdentity,
  type OfficialQuotaShiftEvent,
  type WeeklyBudgetHistoryEntry,
} from "@motehalo/ai-sdk";

function formatShortMonthDay(ms: number): string {
  if (!ms || !Number.isFinite(ms)) return "--";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getMonth() + 1)}/${pad(d.getDate())}`;
}

function formatShiftDelta(pct: number | undefined): string {
  if (pct == null || !Number.isFinite(pct) || Math.abs(pct) < 0.1) return "持平";
  return `${pct > 0 ? "+" : ""}${pct.toFixed(1)}%`;
}

export const WeeklyHistoryShiftsSection: React.FC<{
  readonly officialShifts: readonly OfficialQuotaShiftEvent[];
  readonly currency: string;
  readonly fxRate: number;
  readonly privacyMode: boolean;
  readonly cardStyle: React.CSSProperties;
}> = ({ officialShifts, currency, fxRate, privacyMode, cardStyle }) => (
  <section
    data-testid="weekly-history-shifts"
    className="flex flex-col gap-2.5 rounded-[14px] p-4"
    style={{
      backgroundColor: "var(--motehalo-warning-soft, var(--motehalo-surface-subtle))",
      border: "1px solid color-mix(in srgb, var(--motehalo-warning) 35%, var(--motehalo-border))",
    }}
  >
    <div className="flex items-center justify-between gap-2">
      <div className="flex items-center gap-2">
        <AlertTriangle size={15} style={{ color: "var(--motehalo-warning)" }} />
        <span className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
          官方疑似额度变动记录（已自动排除套餐升降级与促销价切换）
        </span>
      </div>
      <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        触发条件：同套餐同定价下纯净实测显著偏离历史稳态基线
      </span>
    </div>
    <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
      {officialShifts.map((sh) => {
        const isShrink = sh.kind === "shrink";
        return (
          <div
            key={sh.id}
            data-testid={`official-shift-item-${sh.kind}`}
            className="flex flex-col gap-1.5 rounded-[10px] px-3.5 py-2.5"
            style={cardStyle}
          >
            <div className="flex items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <MoteHaloBadge tone={isShrink ? "danger" : "success"}>
                  <span className="inline-flex items-center gap-1">
                    {isShrink ? <TrendingDown size={11} /> : <TrendingUp size={11} />}
                    {isShrink ? "疑似官方缩水" : "疑似官方扩容"}
                  </span>
                </MoteHaloBadge>
                {sh.tier && <MoteHaloBadge tone="neutral">{sh.tier}</MoteHaloBadge>}
                {sh.pricingMode === "promo" && <MoteHaloBadge tone="accent">促销价</MoteHaloBadge>}
              </div>
              <span
                className="font-mono text-[13px] font-semibold tabular-nums"
                style={{ color: isShrink ? "var(--usage-danger-text, var(--motehalo-danger))" : "var(--usage-success-text, var(--motehalo-success))" }}
              >
                {formatShiftDelta(sh.shiftPct)}
              </span>
            </div>
            <div className="flex flex-wrap items-baseline justify-between gap-2 text-[12.5px] tabular-nums">
              <span style={{ color: "var(--motehalo-text-primary)" }}>
                基线{" "}
                {sh.unitKind === "per_100_credits"
                  ? formatCreditUnitRate(sh.baselineBeforeUsd, currency, fxRate)
                  : formatUsageMoney(sh.baselineBeforeUsd, currency, fxRate, true)}{" "}
                → 实测{" "}
                <strong>
                  {sh.unitKind === "per_100_credits"
                    ? `${formatCreditUnitRate(sh.newBudgetUsd, currency, fxRate)} / 100 积分`
                    : formatUsageMoney(sh.newBudgetUsd, currency, fxRate, true)}
                </strong>
              </span>
              <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {formatUsageDateTime(sh.detectedAtMs, false)}
              </span>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              <span>{sh.evidence || `纯净覆盖 ${(sh.cleanDeltaFraction * 100).toFixed(1)}% · ${sh.cleanRequests} 次请求`}</span>
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{maskIdentity(sh.accountKey, privacyMode)}</span>
            </div>
          </div>
        );
      })}
    </div>
  </section>
);

export const WeeklyHistoryTrendChart: React.FC<{
  readonly chronological: readonly WeeklyBudgetHistoryEntry[];
  readonly hasCreditUnit?: boolean;
  readonly maxBudget: number;
  readonly avgBudget: number;
  readonly currency: string;
  readonly fxRate: number;
  readonly cardStyle: React.CSSProperties;
}> = ({ chronological, hasCreditUnit = false, maxBudget, avgBudget, currency, fxRate, cardStyle }) => {
  // @ephemeral-state: 悬停高亮走势图节点的瞬态 UI 指针态
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null);
  const chartPoints = chronological.slice(-24);
  const svgW = 760;
  const svgH = 190;
  const padL = 56;
  const padR = 20;
  const padT = 20;
  const padB = 30;
  const plotW = svgW - padL - padR;
  const plotH = svgH - padT - padB;
  const yMax = Math.max(hasCreditUnit ? 0.5 : 10, maxBudget * 1.18);

  const fmtVal = (v: number) =>
    hasCreditUnit ? formatCreditUnitRate(v, currency, fxRate) : formatUsageMoney(v, currency, fxRate, true);

  const coords = chartPoints.map((e, i) => {
    const val = hasCreditUnit
      ? (e.usdPer100Credits ?? 0)
      : e.impliedBudgetUsd > 0
        ? e.impliedBudgetUsd
        : e.finalBudgetUsd;
    const x = chartPoints.length === 1 ? padL + plotW / 2 : padL + (i / (chartPoints.length - 1)) * plotW;
    const y = padT + plotH - (val / Math.max(0.01, yMax)) * plotH;
    return { entry: e, val, x, y };
  });

  const linePath = coords.map((pt, i) => `${i === 0 ? "M" : "L"}${pt.x.toFixed(1)},${pt.y.toFixed(1)}`).join(" ");
  const areaPath =
    coords.length > 0
      ? `${linePath} L${coords[coords.length - 1].x.toFixed(1)},${(padT + plotH).toFixed(1)} L${coords[0].x.toFixed(1)},${(padT + plotH).toFixed(1)} Z`
      : "";
  const baselineY = avgBudget > 0 ? padT + plotH - (avgBudget / Math.max(0.01, yMax)) * plotH : null;
  const activeHover = hoveredIdx != null ? coords[hoveredIdx] ?? null : null;

  return (
    <section className="flex flex-col gap-3 rounded-[14px] p-4" style={cardStyle}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <CalendarRange size={14} style={{ color: "var(--usage-primary, var(--motehalo-accent))" }} />
          <span className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {hasCreditUnit ? "各周期每 100 积分等效价值走势" : "各周期实测周总额走势"}
          </span>
        </div>
        {activeHover ? (
          <span className="font-mono text-[12px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
            {formatShortMonthDay(activeHover.entry.cycleStartMs)}–{formatShortMonthDay(activeHover.entry.resetTimeMs)} ·{" "}
            {hasCreditUnit ? "100 积分 ≈ " : "实测 "}
            <strong>{fmtVal(activeHover.val)}</strong> ·{" "}
            {hasCreditUnit && (activeHover.entry.cleanDeltaCredits ?? 0) > 0
              ? `实耗 ${formatCredits(activeHover.entry.cleanDeltaCredits)} 积分`
              : `覆盖 ${(activeHover.entry.cleanDeltaFraction * 100).toFixed(1)}%`}
            {activeHover.entry.shiftKind === "shrink" ? " · 疑似缩水" : activeHover.entry.shiftKind === "expand" ? " · 疑似扩容" : ""}
          </span>
        ) : (
          <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            虚线为历史均值参考；红/绿高亮点表示该周期触发了官方疑似变动
          </span>
        )}
      </div>

      {coords.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-1.5 py-9 text-center">
          <span className="text-[13px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>暂无已归档的周额度实测周期</span>
          <span className="max-w-[460px] text-[11.5px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            当单个重置周期累计纯净实测达到中/高置信度（≥5% 纯净跌幅且 ≥6 次请求）时，系统会自动归档该周期的真实周额，并随跨周消耗持续提升精准度、监测官方是否暗改额度。
          </span>
        </div>
      ) : (
        <div className="w-full overflow-x-auto">
          <svg data-testid="weekly-history-trend-chart" viewBox={`0 0 ${svgW} ${svgH}`} className="h-[190px] w-full min-w-[520px]" role="img" aria-label="周额度历史走势图">
            <defs>
              <linearGradient id="weeklyHistoryAreaGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="var(--usage-primary, var(--motehalo-accent))" stopOpacity="0.24" />
                <stop offset="100%" stopColor="var(--usage-primary, var(--motehalo-accent))" stopOpacity="0.02" />
              </linearGradient>
            </defs>
            {[0, 0.5, 1].map((ratio) => {
              const y = padT + plotH * (1 - ratio);
              return (
                <g key={ratio}>
                  <line x1={padL} y1={y} x2={svgW - padR} y2={y} stroke="var(--usage-card-border, var(--motehalo-border))" strokeDasharray={ratio === 0 ? undefined : "3 3"} />
                  <text x={padL - 8} y={y + 4} textAnchor="end" fontSize="10.5" fill="var(--motehalo-text-tertiary)">
                    {ratio === 0 ? fmtVal(0) : fmtVal(yMax * ratio)}
                  </text>
                </g>
              );
            })}
            {baselineY != null && (
              <line x1={padL} y1={baselineY} x2={svgW - padR} y2={baselineY} stroke="var(--motehalo-text-secondary)" strokeOpacity="0.45" strokeDasharray="5 4" />
            )}
            {areaPath && <path d={areaPath} fill="url(#weeklyHistoryAreaGrad)" />}
            {linePath && <path d={linePath} fill="none" stroke="var(--usage-primary, var(--motehalo-accent))" strokeWidth="2.2" strokeLinejoin="round" strokeLinecap="round" />}
            {coords.map((pt, i) => {
              const isShrink = pt.entry.shiftKind === "shrink";
              const isExpand = pt.entry.shiftKind === "expand";
              const fill = isShrink ? "var(--motehalo-danger)" : isExpand ? "var(--motehalo-success)" : "var(--usage-primary, var(--motehalo-accent))";
              const isHover = hoveredIdx === i;
              return (
                <g key={pt.entry.id} className="cursor-pointer" onMouseEnter={() => setHoveredIdx(i)} onMouseLeave={() => setHoveredIdx(null)}>
                  {(isShrink || isExpand || isHover) && <circle cx={pt.x} cy={pt.y} r={isHover ? 9 : 7} fill={fill} fillOpacity="0.2" />}
                  <circle cx={pt.x} cy={pt.y} r={isHover ? 4.8 : isShrink || isExpand ? 4.5 : 3.5} fill={fill} stroke="var(--motehalo-surface)" strokeWidth="1.5" />
                  {(chartPoints.length <= 10 || i === 0 || i === chartPoints.length - 1 || i % Math.ceil(chartPoints.length / 7) === 0) && (
                    <text x={pt.x} y={svgH - 8} textAnchor="middle" fontSize="10" fill="var(--motehalo-text-tertiary)">
                      {formatShortMonthDay(pt.entry.resetTimeMs)}
                    </text>
                  )}
                </g>
              );
            })}
          </svg>
        </div>
      )}
    </section>
  );
};

export const WeeklyHistoryArchiveTable: React.FC<{
  readonly entries: readonly WeeklyBudgetHistoryEntry[];
  readonly hasCreditUnit?: boolean;
  readonly accountEmail: string;
  readonly currency: string;
  readonly fxRate: number;
  readonly privacyMode: boolean;
  readonly cardStyle: React.CSSProperties;
}> = ({ entries, hasCreditUnit = false, accountEmail, currency, fxRate, privacyMode, cardStyle }) => (
  <section className="overflow-hidden rounded-[14px]" style={cardStyle}>
    <div className="flex items-center justify-between px-4 py-3" style={{ borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))" }}>
      <h3 className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>周期实测归档明细</h3>
      <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>每周期仅计权一次，自动区分本机、他机同步与断档弥补</span>
    </div>
    {entries.length === 0 ? (
      <div className="py-6 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>暂无归档周期记录</div>
    ) : (
      <div className="overflow-x-auto">
        <table data-testid="weekly-history-table" className="w-full border-collapse text-left text-[12.5px] tabular-nums">
          <thead>
            <tr className="h-9 text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)", borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))" }}>
              <th className="px-4 font-normal">周期窗口</th>
              {accountEmail === "all" && <th className="px-3 font-normal">账号</th>}
              <th className="px-3 font-normal">套餐 / 口径</th>
              {hasCreditUnit && <th className="px-3 text-right font-normal">100 积分折算价</th>}
              {hasCreditUnit && <th className="px-3 text-right font-normal">实耗积分</th>}
              <th className="px-3 text-right font-normal">{hasCreditUnit ? "周期总折算" : "实测周总额"}</th>
              <th className="px-3 text-right font-normal">纯净样本覆盖</th>
              <th className="px-3 text-right font-normal">本机 / 他机 / 断档</th>
              <th className="px-4 text-right font-normal">对比基线</th>
            </tr>
          </thead>
          <tbody>
            {entries.map((row) => {
              const isShrink = row.shiftKind === "shrink";
              const isExpand = row.shiftKind === "expand";
              return (
                <tr key={row.id} className="h-11 border-b transition-colors last:border-b-0 hover:bg-[var(--motehalo-surface-subtle)]" style={{ borderColor: "var(--usage-card-border, var(--motehalo-border))" }}>
                  <td className="px-4 font-mono text-[12px]" style={{ color: "var(--motehalo-text-primary)" }}>
                    {formatCycleShort(row.cycleStartMs)} — {formatCycleShort(row.resetTimeMs)}
                  </td>
                  {accountEmail === "all" && (
                    <td className="px-3 text-[12px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {maskIdentity(row.accountKey, privacyMode)}
                    </td>
                  )}
                  <td className="px-3">
                    <div className="flex flex-wrap items-center gap-1">
                      <MoteHaloBadge tone="neutral">{row.tier || "DEFAULT"}</MoteHaloBadge>
                      {row.label && <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{row.label}</span>}
                      {row.pricingMode === "promo" && <MoteHaloBadge tone="accent">促销价</MoteHaloBadge>}
                    </div>
                  </td>
                  {hasCreditUnit && (
                    <td className="px-3 text-right font-semibold" style={{ color: "var(--usage-primary, var(--motehalo-accent))" }}>
                      {(row.usdPer100Credits ?? 0) > 0
                        ? `≈${formatCreditUnitRate(row.usdPer100Credits, currency, fxRate)}`
                        : "--"}
                    </td>
                  )}
                  {hasCreditUnit && (
                    <td className="px-3 text-right" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {(row.cleanDeltaCredits ?? 0) > 0
                        ? `${formatCredits(row.cleanDeltaCredits)}`
                        : (row.creditsUsed ?? 0) > 0
                          ? `${formatCredits(row.creditsUsed)}`
                          : "--"}
                    </td>
                  )}
                  <td className="px-3 text-right font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                    ≈{formatUsageMoney(row.impliedBudgetUsd || row.finalBudgetUsd, currency, fxRate, true)}
                  </td>
                  <td className="px-3 text-right" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {(row.cleanDeltaFraction * 100).toFixed(1)}% ({row.cleanRequests}次)
                  </td>
                  <td className="px-3 text-right text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                    <span>{formatUsageMoney(row.observedLocalUsd, currency, fxRate)}</span>
                    {(row.syncedOtherUsd ?? 0) > 0 && <span style={{ color: "var(--motehalo-accent)" }}> + {formatUsageMoney(row.syncedOtherUsd, currency, fxRate)}</span>}
                    {(row.estimatedGapUsd ?? 0) > 0 && <span style={{ color: "var(--motehalo-warning)" }}> + 补{formatUsageMoney(row.estimatedGapUsd, currency, fxRate)}</span>}
                  </td>
                  <td className="px-4 text-right">
                    {isShrink || isExpand ? (
                      <MoteHaloBadge tone={isShrink ? "danger" : "success"}>
                        {isShrink ? "缩水" : "扩容"} {formatShiftDelta(row.shiftPct)}
                      </MoteHaloBadge>
                    ) : row.baselineBeforeUsd && row.baselineBeforeUsd > 0 ? (
                      <span style={{ color: "var(--motehalo-text-tertiary)" }}>{formatShiftDelta(row.shiftPct)}</span>
                    ) : (
                      <span style={{ color: "var(--motehalo-text-tertiary)" }}>首个基线</span>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    )}
  </section>
);
