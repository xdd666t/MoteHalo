import "../../locales/zh-CN";
import React, { useMemo, useState } from "react";
import { getAppLocale, t, useAppLocale } from "@motehalo/core-i18n";
import { formatCompactTokens, formatUsd, type Report } from "../types";

export interface ActivityHeatmapProps {
  readonly yearReport?: Report;
  readonly onSelectDay: (range: { from: number; to: number }) => void;
}

const WEEK_LABEL_KEYS = ["", "codex:revproxy.charts.weekMon", "", "codex:revproxy.charts.weekWed", "", "codex:revproxy.charts.weekFri", ""];

export const ActivityHeatmap: React.FC<ActivityHeatmapProps> = ({ yearReport, onSelectDay }) => {
  const locale = useAppLocale();
  // @ephemeral-state: 当前悬停的日期格索引
  const [hoveredTs, setHoveredTs] = useState<number | null>(null);

  const { weeks, monthLabels, peak } = useMemo(() => {
    const today = new Date();
    today.setHours(0, 0, 0, 0);
    const start = new Date(today);
    start.setDate(start.getDate() - 364);
    // 对齐至周日，确保 7 行周历矩阵整齐。
    start.setDate(start.getDate() - start.getDay());

    const cols: number[][] = [];
    const months: { col: number; label: string }[] = [];
    let lastMonth = -1;
    const cursor = new Date(start);
    let maxN = 1;

    while (cursor <= today) {
      const colIdx = cols.length;
      const col: number[] = [];
      for (let d = 0; d < 7; d++) {
        const ts = cursor.getTime();
        if (ts <= today.getTime()) {
          col.push(ts);
          const n = yearReport?.series?.[ts]?.n ?? 0;
          if (n > maxN) maxN = n;
          if (d === 0 && cursor.getMonth() !== lastMonth) {
            lastMonth = cursor.getMonth();
            months.push({ col: colIdx, label: t("codex:revproxy.charts.monthLabel", { m: lastMonth + 1 }) });
          }
        } else {
          col.push(0);
        }
        cursor.setDate(cursor.getDate() + 1);
      }
      cols.push(col);
    }
    // 过滤间隔小于 3 列的相邻月份标签，防止宽标签（如 12月 与 1月）横向碰撞重叠
    const spacedMonths: { col: number; label: string }[] = [];
    for (const m of months) {
      const prev = spacedMonths[spacedMonths.length - 1];
      if (!prev) {
        spacedMonths.push(m);
        continue;
      }
      if (m.col - prev.col < 3) {
        if (prev.col === 0) spacedMonths[spacedMonths.length - 1] = m;
        continue;
      }
      spacedMonths.push(m);
    }
    return { weeks: cols, monthLabels: spacedMonths, peak: maxN };
  }, [yearReport, locale]);

  const levelBg = (n: number): string => {
    if (n <= 0) return "color-mix(in srgb, var(--motehalo-border) 68%, var(--motehalo-surface-subtle))";
    const ratio = Math.sqrt(n / peak);
    const pct = ratio < 0.25 ? 28 : ratio < 0.5 ? 50 : ratio < 0.75 ? 74 : 96;
    return `color-mix(in srgb, var(--motehalo-accent) ${pct}%, var(--motehalo-surface))`;
  };

  const hovered = hoveredTs ? yearReport?.series?.[hoveredTs] : undefined;
  const detailCutoff = Date.now() - 30 * 86400000;

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span>
          {hoveredTs
            ? t("codex:revproxy.charts.heatmapHover", {
                date: new Date(hoveredTs).toLocaleDateString(getAppLocale()),
                n: hovered?.n ?? 0,
                tokens: formatCompactTokens(hovered?.tokens ?? 0),
                cost: formatUsd(hovered?.cost ?? 0),
              })
            : t("codex:revproxy.charts.heatmapSummary", { n: yearReport?.total?.n ?? 0 })}
        </span>
        <div className="flex items-center gap-1 text-[10px]">
          <span>{t("codex:revproxy.charts.less")}</span>
          {[0, 0.2, 0.45, 0.72, 1].map((lv) => (
            <span
              key={lv}
              className="h-2.5 w-2.5 rounded-[2px]"
              style={{ background: levelBg(lv * peak) }}
            />
          ))}
          <span>{t("codex:revproxy.charts.more")}</span>
        </div>
      </div>

      <div className="overflow-x-auto pb-1">
        <div className="inline-flex flex-col gap-1">
          <div className="flex gap-1.5">
            <div className="w-[14px] shrink-0" aria-hidden="true" />
            <div
              className="relative h-3.5 text-[10px]"
              style={{ width: `${Math.max(0, weeks.length * 14 - 3)}px`, color: "var(--motehalo-text-tertiary)" }}
            >
              {monthLabels.map((m) => (
                <span
                  key={`${m.col}-${m.label}`}
                  className="absolute top-0 whitespace-nowrap leading-[14px]"
                  style={{ left: `${m.col * 14}px` }}
                >
                  {m.label}
                </span>
              ))}
            </div>
          </div>
          <div className="flex gap-1.5">
            <div className="flex flex-col justify-between py-0.5 text-[9.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {WEEK_LABEL_KEYS.map((w, idx) => (
                <span key={idx} className="h-[11px] leading-[11px]">
                  {w ? t(w) : ""}
                </span>
              ))}
            </div>
            <div className="flex gap-[3px]" onMouseLeave={() => setHoveredTs(null)}>
              {weeks.map((col, colIdx) => (
                <div key={colIdx} className="flex flex-col gap-[3px]">
                  {col.map((ts, rowIdx) => {
                    if (!ts) return <span key={rowIdx} className="h-[11px] w-[11px]" />;
                    const n = yearReport?.series?.[ts]?.n ?? 0;
                    const clickable = n > 0 && ts >= detailCutoff;
                    return (
                      <button
                        key={ts}
                        type="button"
                        disabled={!clickable}
                        onMouseEnter={() => setHoveredTs(ts)}
                        onFocus={() => setHoveredTs(ts)}
                        onClick={() => clickable && onSelectDay({ from: ts, to: ts + 86400000 })}
                        aria-label={t("codex:revproxy.charts.heatmapAria", { date: new Date(ts).toLocaleDateString(getAppLocale()), n })}
                        className="h-[11px] w-[11px] rounded-[2.5px] transition-transform hover:scale-125 disabled:cursor-default disabled:hover:scale-100"
                        style={{ background: levelBg(n), opacity: 1 }}
                      />
                    );
                  })}
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};
