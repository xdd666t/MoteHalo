import React, { useMemo, useState } from "react";
import { AlertTriangle, CalendarRange, ShieldCheck, TrendingDown, TrendingUp } from "lucide-react";
import { MoteBadge, MoteSelect } from "@mote/core-design-system";
import {
  formatCycleShort,
  formatUsageDateTime,
  formatUsageMoney,
  maskIdentity,
  type OfficialQuotaShiftEvent,
  type WeeklyBudgetHistoryEntry,
} from "@mote/ai-sdk";

export interface UsageWeeklyHistoryTabProps {
  readonly entries: readonly WeeklyBudgetHistoryEntry[];
  readonly officialShifts: readonly OfficialQuotaShiftEvent[];
  readonly availableAccounts: readonly string[];
  readonly accountEmail: string;
  readonly currency: string;
  readonly fxRate: number;
  readonly privacyMode: boolean;
  readonly loading?: boolean;
  readonly onChangeAccount: (email: string) => void;
}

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

export const UsageWeeklyHistoryTab: React.FC<UsageWeeklyHistoryTabProps> = ({
  entries,
  officialShifts,
  availableAccounts,
  accountEmail,
  currency,
  fxRate,
  privacyMode,
  loading = false,
  onChangeAccount,
}) => {
  // @ephemeral-state: 悬停高亮走势图节点的瞬态 UI 指针态
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null);

  const chronological = useMemo(
    () => [...entries].sort((a, b) => a.resetTimeMs - b.resetTimeMs),
    [entries],
  );

  const stats = useMemo(() => {
    if (chronological.length === 0) {
      return { latest: 0, min: 0, max: 0, avg: 0, totalCoveragePct: 0 };
    }
    let minV = Number.POSITIVE_INFINITY;
    let maxV = 0;
    let sumV = 0;
    let sumCov = 0;
    for (const e of chronological) {
      const v = e.impliedBudgetUsd > 0 ? e.impliedBudgetUsd : e.finalBudgetUsd;
      if (v > 0) {
        minV = Math.min(minV, v);
        maxV = Math.max(maxV, v);
        sumV += v;
      }
      sumCov += e.cleanDeltaFraction * 100;
    }
    const last = chronological[chronological.length - 1];
    const latest = last ? (last.finalBudgetUsd || last.impliedBudgetUsd) : 0;
    return {
      latest,
      min: Number.isFinite(minV) ? minV : 0,
      max: maxV,
      avg: chronological.length > 0 ? sumV / chronological.length : 0,
      totalCoveragePct: sumCov,
    };
  }, [chronological]);

  const cardStyle: React.CSSProperties = {
    backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
    border: "1px solid var(--usage-card-border, var(--mote-border))",
  };

  if (loading && entries.length === 0 && officialShifts.length === 0) {
    return (
      <div className="flex flex-col gap-4">
        <div
          className="h-[196px] animate-pulse rounded-[14px]"
          style={{ backgroundColor: "var(--usage-cell-empty, var(--mote-surface-subtle))" }}
        />
        <div
          className="h-[164px] animate-pulse rounded-[14px]"
          style={{ backgroundColor: "var(--usage-cell-empty, var(--mote-surface-subtle))" }}
        />
      </div>
    );
  }

  const chartPoints = chronological.slice(-24);
  const svgW = 760;
  const svgH = 190;
  const padL = 56;
  const padR = 20;
  const padT = 20;
  const padB = 30;
  const plotW = svgW - padL - padR;
  const plotH = svgH - padT - padB;
  const yMax = Math.max(10, stats.max * 1.18);
  const yMin = 0;

  const coords = chartPoints.map((e, i) => {
    const val = e.impliedBudgetUsd > 0 ? e.impliedBudgetUsd : e.finalBudgetUsd;
    const x =
      chartPoints.length === 1
        ? padL + plotW / 2
        : padL + (i / (chartPoints.length - 1)) * plotW;
    const y = padT + plotH - ((val - yMin) / Math.max(1, yMax - yMin)) * plotH;
    return { entry: e, val, x, y };
  });

  const linePath = coords
    .map((pt, i) => `${i === 0 ? "M" : "L"}${pt.x.toFixed(1)},${pt.y.toFixed(1)}`)
    .join(" ");
  const areaPath =
    coords.length > 0
      ? `${linePath} L${coords[coords.length - 1].x.toFixed(1)},${(padT + plotH).toFixed(1)} L${coords[0].x.toFixed(1)},${(padT + plotH).toFixed(1)} Z`
      : "";
  const baselineY =
    stats.avg > 0
      ? padT + plotH - ((stats.avg - yMin) / Math.max(1, yMax - yMin)) * plotH
      : null;
  const activeHover = hoveredIdx != null ? coords[hoveredIdx] ?? null : null;

  return (
    <div data-testid="usage-weekly-history-tab" className="flex flex-col gap-4">
      {/* 顶部账号筛选栏 */}
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2.5">
          <MoteSelect
            compact
            aria-label="周额走势筛选账号"
            data-testid="weekly-history-account-select"
            value={accountEmail || "all"}
            onValueChange={onChangeAccount}
            className="h-[34px] w-auto min-w-[148px] max-w-[260px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
            style={cardStyle}
          >
            <option value="all">全部账号</option>
            {availableAccounts.map((email) => (
              <option key={email} value={email}>
                {maskIdentity(email, privacyMode)}
              </option>
            ))}
          </MoteSelect>
          <span className="text-[12px]" style={{ color: "var(--mote-text-tertiary)" }}>
            按自然重置周期归档最近 52 周实测记录，支持 WebDAV / 备份轻量跨机同步
          </span>
        </div>
        <MoteBadge tone={officialShifts.length > 0 ? "warning" : "success"}>
          {officialShifts.length > 0
            ? `检测到 ${officialShifts.length} 次疑似官方额度变动`
            : "同套餐口径暂未检测到官方暗改"}
        </MoteBadge>
      </div>

      {/* 四项核心摘要指标 */}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            最新稳态周额
          </span>
          <span
            data-testid="weekly-history-latest-budget"
            className="text-[20px] font-semibold tabular-nums"
            style={{ color: "var(--mote-text-primary)" }}
          >
            {stats.latest > 0 ? `≈${formatUsageMoney(stats.latest, currency, fxRate, true)}` : "--"}
          </span>
        </div>

        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            历史实测区间
          </span>
          <span className="text-[16px] font-semibold tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
            {stats.max > 0
              ? `${formatUsageMoney(stats.min, currency, fxRate, true)} ~ ${formatUsageMoney(stats.max, currency, fxRate, true)}`
              : "--"}
          </span>
        </div>

        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            已归档周期 / 累计纯净样本
          </span>
          <span className="text-[16px] font-semibold tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
            {entries.length} 周 · {stats.totalCoveragePct.toFixed(0)}%
          </span>
        </div>

        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            疑似官方暗改留痕
          </span>
          <span
            className="inline-flex items-center gap-1.5 text-[16px] font-semibold tabular-nums"
            style={{
              color:
                officialShifts.length > 0
                  ? "var(--mote-warning)"
                  : "var(--usage-success-text, var(--mote-success))",
            }}
          >
            {officialShifts.length > 0 ? <AlertTriangle size={15} /> : <ShieldCheck size={15} />}
            <span>{officialShifts.length > 0 ? `${officialShifts.length} 次变动` : "保持稳定"}</span>
          </span>
        </div>
      </div>

      {/* 官方暗改 / 额度突变留痕卡片 */}
      {officialShifts.length > 0 && (
        <section
          data-testid="weekly-history-shifts"
          className="flex flex-col gap-2.5 rounded-[14px] p-4"
          style={{
            backgroundColor: "var(--mote-warning-soft, var(--mote-surface-subtle))",
            border: "1px solid color-mix(in srgb, var(--mote-warning) 35%, var(--mote-border))",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <AlertTriangle size={15} style={{ color: "var(--mote-warning)" }} />
              <span className="text-[14px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
                官方疑似额度变动记录（已自动排除套餐升降级与促销价切换）
              </span>
            </div>
            <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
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
                      <MoteBadge tone={isShrink ? "danger" : "success"}>
                        <span className="inline-flex items-center gap-1">
                          {isShrink ? <TrendingDown size={11} /> : <TrendingUp size={11} />}
                          {isShrink ? "疑似官方缩水" : "疑似官方扩容"}
                        </span>
                      </MoteBadge>
                      {sh.tier && <MoteBadge tone="neutral">{sh.tier}</MoteBadge>}
                      {sh.pricingMode === "promo" && <MoteBadge tone="accent">促销价</MoteBadge>}
                    </div>
                    <span
                      className="font-mono text-[13px] font-semibold tabular-nums"
                      style={{
                        color: isShrink
                          ? "var(--usage-danger-text, var(--mote-danger))"
                          : "var(--usage-success-text, var(--mote-success))",
                      }}
                    >
                      {formatShiftDelta(sh.shiftPct)}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-baseline justify-between gap-2 text-[12.5px] tabular-nums">
                    <span style={{ color: "var(--mote-text-primary)" }}>
                      基线 {formatUsageMoney(sh.baselineBeforeUsd, currency, fxRate, true)} → 实测{" "}
                      <strong>{formatUsageMoney(sh.newBudgetUsd, currency, fxRate, true)}</strong>
                    </span>
                    <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                      {formatUsageDateTime(sh.detectedAtMs, false)}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
                    <span>{sh.evidence || `纯净覆盖 ${(sh.cleanDeltaFraction * 100).toFixed(1)}% · ${sh.cleanRequests} 次请求`}</span>
                    <span style={{ color: "var(--mote-text-tertiary)" }}>
                      {maskIdentity(sh.accountKey, privacyMode)}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* 多周实测周额走势图 */}
      <section className="flex flex-col gap-3 rounded-[14px] p-4" style={cardStyle}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <CalendarRange size={14} style={{ color: "var(--usage-primary, var(--mote-accent))" }} />
            <span className="text-[14px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
              各周期实测周总额走势
            </span>
          </div>
          {activeHover ? (
            <span className="font-mono text-[12px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
              {formatShortMonthDay(activeHover.entry.cycleStartMs)}–{formatShortMonthDay(activeHover.entry.resetTimeMs)} ·{" "}
              实测 <strong>{formatUsageMoney(activeHover.val, currency, fxRate, true)}</strong> · 覆盖{" "}
              {(activeHover.entry.cleanDeltaFraction * 100).toFixed(1)}%
              {activeHover.entry.shiftKind === "shrink" ? " · 疑似缩水" : activeHover.entry.shiftKind === "expand" ? " · 疑似扩容" : ""}
            </span>
          ) : (
            <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
              虚线为历史均值参考；红/绿高亮点表示该周触发了官方疑似变动
            </span>
          )}
        </div>

        {coords.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-1.5 py-9 text-center">
            <span className="text-[13px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              暂无已归档的周额度实测周期
            </span>
            <span className="max-w-[460px] text-[11.5px] leading-5" style={{ color: "var(--mote-text-tertiary)" }}>
              当单个重置周期累计纯净实测达到中/高置信度（≥5% 纯净跌幅且 ≥6 次请求）时，系统会自动归档该周期的真实周额，并随跨周消耗持续提升精准度、监测官方是否暗改额度。
            </span>
          </div>
        ) : (
          <div className="w-full overflow-x-auto">
            <svg
              data-testid="weekly-history-trend-chart"
              viewBox={`0 0 ${svgW} ${svgH}`}
              className="h-[190px] w-full min-w-[520px]"
              role="img"
              aria-label="周额度历史走势图"
            >
              <defs>
                <linearGradient id="weeklyHistoryAreaGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="var(--usage-primary, var(--mote-accent))" stopOpacity="0.24" />
                  <stop offset="100%" stopColor="var(--usage-primary, var(--mote-accent))" stopOpacity="0.02" />
                </linearGradient>
              </defs>

              {[0, 0.5, 1].map((ratio) => {
                const y = padT + plotH * (1 - ratio);
                const labelVal = yMin + (yMax - yMin) * ratio;
                return (
                  <g key={ratio}>
                    <line
                      x1={padL}
                      y1={y}
                      x2={svgW - padR}
                      y2={y}
                      stroke="var(--usage-card-border, var(--mote-border))"
                      strokeDasharray={ratio === 0 ? undefined : "3 3"}
                    />
                    <text
                      x={padL - 8}
                      y={y + 4}
                      textAnchor="end"
                      fontSize="10.5"
                      fill="var(--mote-text-tertiary)"
                    >
                      {formatUsageMoney(labelVal, currency, fxRate, true)}
                    </text>
                  </g>
                );
              })}

              {baselineY != null && (
                <line
                  x1={padL}
                  y1={baselineY}
                  x2={svgW - padR}
                  y2={baselineY}
                  stroke="var(--mote-text-secondary)"
                  strokeOpacity="0.45"
                  strokeDasharray="5 4"
                />
              )}

              {areaPath && <path d={areaPath} fill="url(#weeklyHistoryAreaGrad)" />}
              {linePath && (
                <path
                  d={linePath}
                  fill="none"
                  stroke="var(--usage-primary, var(--mote-accent))"
                  strokeWidth="2.2"
                  strokeLinejoin="round"
                  strokeLinecap="round"
                />
              )}

              {coords.map((pt, i) => {
                const isShrink = pt.entry.shiftKind === "shrink";
                const isExpand = pt.entry.shiftKind === "expand";
                const fill = isShrink
                  ? "var(--mote-danger)"
                  : isExpand
                    ? "var(--mote-success)"
                    : "var(--usage-primary, var(--mote-accent))";
                const isHover = hoveredIdx === i;
                return (
                  <g
                    key={pt.entry.id}
                    className="cursor-pointer"
                    onMouseEnter={() => setHoveredIdx(i)}
                    onMouseLeave={() => setHoveredIdx(null)}
                  >
                    {(isShrink || isExpand || isHover) && (
                      <circle cx={pt.x} cy={pt.y} r={isHover ? 9 : 7} fill={fill} fillOpacity="0.2" />
                    )}
                    <circle
                      cx={pt.x}
                      cy={pt.y}
                      r={isHover ? 4.8 : isShrink || isExpand ? 4.5 : 3.5}
                      fill={fill}
                      stroke="var(--mote-surface)"
                      strokeWidth="1.5"
                    />
                    {(chartPoints.length <= 10 || i === 0 || i === chartPoints.length - 1 || i % Math.ceil(chartPoints.length / 7) === 0) && (
                      <text
                        x={pt.x}
                        y={svgH - 8}
                        textAnchor="middle"
                        fontSize="10"
                        fill="var(--mote-text-tertiary)"
                      >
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

      {/* 每周期实测明细表 */}
      <section className="overflow-hidden rounded-[14px]" style={cardStyle}>
        <div
          className="flex items-center justify-between px-4 py-3"
          style={{ borderBottom: "1px solid var(--usage-card-border, var(--mote-border))" }}
        >
          <h3 className="text-[14px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
            周期实测归档明细
          </h3>
          <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            每周期仅计权一次，自动区分本机、他机同步与断档弥补
          </span>
        </div>
        {entries.length === 0 ? (
          <div className="py-6 text-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
            暂无归档周期记录
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table
              data-testid="weekly-history-table"
              className="w-full border-collapse text-left text-[12.5px] tabular-nums"
            >
              <thead>
                <tr
                  className="h-9 text-[11.5px]"
                  style={{
                    color: "var(--mote-text-tertiary)",
                    borderBottom: "1px solid var(--usage-card-border, var(--mote-border))",
                  }}
                >
                  <th className="px-4 font-normal">周期窗口</th>
                  {accountEmail === "all" && <th className="px-3 font-normal">账号</th>}
                  <th className="px-3 font-normal">套餐 / 口径</th>
                  <th className="px-3 text-right font-normal">实测周总额</th>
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
                    <tr
                      key={row.id}
                      className="h-11 border-b transition-colors last:border-b-0 hover:bg-[var(--mote-surface-subtle)]"
                      style={{ borderColor: "var(--usage-card-border, var(--mote-border))" }}
                    >
                      <td className="px-4 font-mono text-[12px]" style={{ color: "var(--mote-text-primary)" }}>
                        {formatCycleShort(row.cycleStartMs)} — {formatCycleShort(row.resetTimeMs)}
                      </td>
                      {accountEmail === "all" && (
                        <td className="px-3 text-[12px]" style={{ color: "var(--mote-text-secondary)" }}>
                          {maskIdentity(row.accountKey, privacyMode)}
                        </td>
                      )}
                      <td className="px-3">
                        <div className="flex flex-wrap items-center gap-1">
                          <MoteBadge tone="neutral">{row.tier || "DEFAULT"}</MoteBadge>
                          {row.label && (
                            <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                              {row.label}
                            </span>
                          )}
                          {row.pricingMode === "promo" && <MoteBadge tone="accent">促销价</MoteBadge>}
                        </div>
                      </td>
                      <td className="px-3 text-right font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        ≈{formatUsageMoney(row.impliedBudgetUsd || row.finalBudgetUsd, currency, fxRate, true)}
                      </td>
                      <td className="px-3 text-right" style={{ color: "var(--mote-text-secondary)" }}>
                        {(row.cleanDeltaFraction * 100).toFixed(1)}% ({row.cleanRequests}次)
                      </td>
                      <td className="px-3 text-right text-[11.5px]" style={{ color: "var(--mote-text-secondary)" }}>
                        <span>{formatUsageMoney(row.observedLocalUsd, currency, fxRate)}</span>
                        {(row.syncedOtherUsd ?? 0) > 0 && (
                          <span style={{ color: "var(--mote-accent)" }}>
                            {" "}+ {formatUsageMoney(row.syncedOtherUsd, currency, fxRate)}
                          </span>
                        )}
                        {(row.estimatedGapUsd ?? 0) > 0 && (
                          <span style={{ color: "var(--mote-warning)" }}>
                            {" "}+ 补{formatUsageMoney(row.estimatedGapUsd, currency, fxRate)}
                          </span>
                        )}
                      </td>
                      <td className="px-4 text-right">
                        {isShrink || isExpand ? (
                          <MoteBadge tone={isShrink ? "danger" : "success"}>
                            {isShrink ? "缩水" : "扩容"} {formatShiftDelta(row.shiftPct)}
                          </MoteBadge>
                        ) : row.baselineBeforeUsd && row.baselineBeforeUsd > 0 ? (
                          <span style={{ color: "var(--mote-text-tertiary)" }}>
                            {formatShiftDelta(row.shiftPct)}
                          </span>
                        ) : (
                          <span style={{ color: "var(--mote-text-tertiary)" }}>首个基线</span>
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
    </div>
  );
};
