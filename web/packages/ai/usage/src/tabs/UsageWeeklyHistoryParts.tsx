import React, { useState } from "react";
import { AlertTriangle, CalendarRange, TrendingDown, TrendingUp } from "lucide-react";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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

function computeNiceYMax(rawMax: number, tickCount = 2): number {
  if (!Number.isFinite(rawMax) || rawMax <= 0) return 10;
  const roughStep = rawMax / tickCount;
  const mag = 10 ** Math.floor(Math.log10(roughStep));
  const norm = roughStep / mag;
  const niceNorm = norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 2.5 ? 2.5 : norm <= 5 ? 5 : 10;
  return Number((niceNorm * mag * tickCount).toFixed(6));
}

function formatShiftDelta(pct: number | undefined): string {
  if (pct == null || !Number.isFinite(pct) || Math.abs(pct) < 0.1) return t("aiUsage:weeklyHistory.flat");
  return `${pct > 0 ? "+" : ""}${pct.toFixed(1)}%`;
}

export const WeeklyHistoryShiftsSection: React.FC<{
  readonly officialShifts: readonly OfficialQuotaShiftEvent[];
  readonly currency: string;
  readonly fxRate: number;
  readonly privacyMode: boolean;
  readonly cardStyle: React.CSSProperties;
}> = ({ officialShifts, currency, fxRate, privacyMode, cardStyle }) => {
  useAppLocale();
  return (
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
          {t("aiUsage:weeklyHistory.shiftsTitle")}
        </span>
      </div>
      <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiUsage:weeklyHistory.shiftsSubtitle")}
      </span>
    </div>
    <div className={officialShifts.length === 1 ? "grid grid-cols-1 gap-2.5" : "grid grid-cols-1 gap-2.5 md:grid-cols-2"}>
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
                    {isShrink ? t("aiUsage:weeklyHistory.suspectedShrink") : t("aiUsage:weeklyHistory.suspectedExpand")}
                  </span>
                </MoteHaloBadge>
                {sh.tier && <MoteHaloBadge tone="neutral">{sh.tier}</MoteHaloBadge>}
                {sh.pricingMode === "promo" && <MoteHaloBadge tone="accent">{t("aiUsage:weeklyHistory.promoMode")}</MoteHaloBadge>}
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
                {t("aiUsage:weeklyHistory.baselineLabel")}{" "}
                {sh.unitKind === "per_100_credits"
                  ? formatCreditUnitRate(sh.baselineBeforeUsd, currency, fxRate)
                  : formatUsageMoney(sh.baselineBeforeUsd, currency, fxRate, true)}{" "}
                → {t("aiUsage:weeklyHistory.measuredLabel")}{" "}
                <strong>
                  {sh.unitKind === "per_100_credits"
                    ? t("aiUsage:weeklyHistory.per100Credits", {
                        rate: formatCreditUnitRate(sh.newBudgetUsd, currency, fxRate),
                      })
                    : formatUsageMoney(sh.newBudgetUsd, currency, fxRate, true)}
                </strong>
              </span>
              <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {formatUsageDateTime(sh.detectedAtMs, false)}
              </span>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              <span>
                {sh.evidence ||
                  t("aiUsage:weeklyHistory.evidenceFallback", {
                    cov: (sh.cleanDeltaFraction * 100).toFixed(1),
                    reqs: sh.cleanRequests,
                  })}
              </span>
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{maskIdentity(sh.accountKey, privacyMode)}</span>
            </div>
          </div>
        );
      })}
    </div>
  </section>
  );
};

export const WeeklyHistoryTrendChart: React.FC<{
  readonly chronological: readonly WeeklyBudgetHistoryEntry[];
  readonly hasCreditUnit?: boolean;
  readonly maxBudget: number;
  readonly avgBudget: number;
  readonly currency: string;
  readonly fxRate: number;
  readonly cardStyle: React.CSSProperties;
}> = ({ chronological, hasCreditUnit = false, maxBudget, avgBudget, currency, fxRate, cardStyle }) => {
  useAppLocale();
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
  const yMax = computeNiceYMax(Math.max(hasCreditUnit ? 0.5 : 10, maxBudget * 1.12), 2);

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
            {hasCreditUnit ? t("aiUsage:weeklyHistory.trendTitleCredits") : t("aiUsage:weeklyHistory.trendTitleBudget")}
          </span>
        </div>
        {activeHover ? (
          <span className="font-mono text-[12px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
            {formatShortMonthDay(activeHover.entry.cycleStartMs)}–{formatShortMonthDay(activeHover.entry.resetTimeMs)} ·{" "}
            {hasCreditUnit ? t("aiUsage:weeklyHistory.hoverCreditsPrefix") : t("aiUsage:weeklyHistory.hoverBudgetPrefix")}
            <strong>{fmtVal(activeHover.val)}</strong> ·{" "}
            {hasCreditUnit && (activeHover.entry.cleanDeltaCredits ?? 0) > 0
              ? t("aiUsage:weeklyHistory.hoverCreditsUsed", { val: formatCredits(activeHover.entry.cleanDeltaCredits) })
              : t("aiUsage:weeklyHistory.hoverCoverage", { pct: (activeHover.entry.cleanDeltaFraction * 100).toFixed(1) })}
            {activeHover.entry.shiftKind === "shrink"
              ? t("aiUsage:weeklyHistory.hoverShrink")
              : activeHover.entry.shiftKind === "expand"
                ? t("aiUsage:weeklyHistory.hoverExpand")
                : ""}
          </span>
        ) : (
          <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiUsage:weeklyHistory.trendHint")}
          </span>
        )}
      </div>

      {coords.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-1.5 py-9 text-center">
          <span className="text-[13px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("aiUsage:weeklyHistory.emptyTitle")}
          </span>
          <span className="max-w-[460px] text-[11.5px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiUsage:weeklyHistory.emptyDesc")}
          </span>
        </div>
      ) : (
        <div className="w-full overflow-x-auto">
          <svg data-testid="weekly-history-trend-chart" viewBox={`0 0 ${svgW} ${svgH}`} className="h-[190px] w-full min-w-[520px]" role="img" aria-label={t("aiUsage:weeklyHistory.chartAria")}>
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
}> = ({ entries, hasCreditUnit = false, accountEmail, currency, fxRate, privacyMode, cardStyle }) => {
  useAppLocale();
  return (
  <section className="overflow-hidden rounded-[14px]" style={cardStyle}>
    <div className="flex items-center justify-between px-4 py-3" style={{ borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))" }}>
      <h3 className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
        {t("aiUsage:weeklyHistory.archiveTitle")}
      </h3>
      <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiUsage:weeklyHistory.archiveSubtitle")}
      </span>
    </div>
    {entries.length === 0 ? (
      <div className="py-6 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiUsage:weeklyHistory.archiveEmpty")}
      </div>
    ) : (
      <div className="overflow-x-auto">
        <table data-testid="weekly-history-table" className="w-full border-collapse text-left text-[12.5px] tabular-nums">
          <thead>
            <tr className="h-9 text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)", borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))" }}>
              <th className="px-4 font-normal">{t("aiUsage:weeklyHistory.colCycle")}</th>
              {accountEmail === "all" && <th className="px-3 font-normal">{t("aiUsage:weeklyHistory.colAccount")}</th>}
              <th className="px-3 font-normal">{t("aiUsage:weeklyHistory.colPlanSource")}</th>
              {hasCreditUnit && <th className="px-3 text-right font-normal">{t("aiUsage:weeklyHistory.colCreditUnit")}</th>}
              {hasCreditUnit && <th className="px-3 text-right font-normal">{t("aiUsage:weeklyHistory.colCreditsUsed")}</th>}
              <th className="px-3 text-right font-normal">
                {hasCreditUnit ? t("aiUsage:weeklyHistory.colCycleTotalCredits") : t("aiUsage:weeklyHistory.colCycleTotalBudget")}
              </th>
              <th className="px-3 text-right font-normal">{t("aiUsage:weeklyHistory.colCleanCoverage")}</th>
              <th className="px-3 text-right font-normal">{t("aiUsage:weeklyHistory.colBreakdown")}</th>
              <th className="px-4 text-right font-normal">{t("aiUsage:weeklyHistory.colVsBaseline")}</th>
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
                      {row.pricingMode === "promo" && <MoteHaloBadge tone="accent">{t("aiUsage:weeklyHistory.promoMode")}</MoteHaloBadge>}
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
                    {t("aiUsage:weeklyHistory.coverageVal", {
                      pct: (row.cleanDeltaFraction * 100).toFixed(1),
                      reqs: row.cleanRequests,
                    })}
                  </td>
                  <td className="px-3 text-right text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                    <span>{formatUsageMoney(row.observedLocalUsd, currency, fxRate)}</span>
                    {(row.syncedOtherUsd ?? 0) > 0 && <span style={{ color: "var(--motehalo-accent-text)" }}> + {formatUsageMoney(row.syncedOtherUsd, currency, fxRate)}</span>}
                    {(row.estimatedGapUsd ?? 0) > 0 && (
                      <span style={{ color: "var(--motehalo-warning)" }}>
                        {t("aiUsage:weeklyHistory.gapPrefix", { val: formatUsageMoney(row.estimatedGapUsd, currency, fxRate) })}
                      </span>
                    )}
                  </td>
                  <td className="px-4 text-right">
                    {isShrink || isExpand ? (
                      <MoteHaloBadge tone={isShrink ? "danger" : "success"}>
                        {isShrink ? t("aiUsage:weeklyHistory.shrinkShort") : t("aiUsage:weeklyHistory.expandShort")} {formatShiftDelta(row.shiftPct)}
                      </MoteHaloBadge>
                    ) : row.baselineBeforeUsd && row.baselineBeforeUsd > 0 ? (
                      <span style={{ color: "var(--motehalo-text-tertiary)" }}>{formatShiftDelta(row.shiftPct)}</span>
                    ) : (
                      <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:weeklyHistory.firstBaseline")}</span>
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
};
