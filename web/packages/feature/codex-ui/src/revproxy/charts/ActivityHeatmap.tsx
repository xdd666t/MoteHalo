import React, { useMemo, useState } from "react";
import { formatCompactTokens, formatUsd, type Report } from "../types";

export interface ActivityHeatmapProps {
  readonly yearReport?: Report;
  readonly onSelectDay: (range: { from: number; to: number }) => void;
}

const WEEK_LABELS = ["", "一", "", "三", "", "五", ""];

export const ActivityHeatmap: React.FC<ActivityHeatmapProps> = ({ yearReport, onSelectDay }) => {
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
            months.push({ col: colIdx, label: `${lastMonth + 1}月` });
          }
        } else {
          col.push(0);
        }
        cursor.setDate(cursor.getDate() + 1);
      }
      cols.push(col);
    }
    return { weeks: cols, monthLabels: months, peak: maxN };
  }, [yearReport]);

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
            ? `${new Date(hoveredTs).toLocaleDateString("zh-CN")} · ${hovered?.n ?? 0} 次请求 · ${formatCompactTokens(hovered?.tokens ?? 0)} Token · ${formatUsd(hovered?.cost ?? 0)}`
            : `近 365 天累计 ${yearReport?.total?.n ?? 0} 次调用 · 点击近 30 天有数据的日期可下钻`}
        </span>
        <div className="flex items-center gap-1 text-[10px]">
          <span>少</span>
          {[0, 0.2, 0.45, 0.72, 1].map((lv) => (
            <span
              key={lv}
              className="h-2.5 w-2.5 rounded-[2px]"
              style={{ background: levelBg(lv * peak) }}
            />
          ))}
          <span>多</span>
        </div>
      </div>

      <div className="overflow-x-auto pb-1">
        <div className="inline-flex flex-col gap-1">
          <div className="flex items-center gap-[3px] pl-5 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {weeks.map((_, colIdx) => {
              const found = monthLabels.find((m) => m.col === colIdx);
              return (
                <span key={colIdx} className="w-[11px] shrink-0 whitespace-nowrap">
                  {found?.label ?? ""}
                </span>
              );
            })}
          </div>
          <div className="flex gap-1.5">
            <div className="flex flex-col justify-between py-0.5 text-[9.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {WEEK_LABELS.map((w, idx) => (
                <span key={idx} className="h-[11px] leading-[11px]">
                  {w}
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
                        aria-label={`${new Date(ts).toLocaleDateString("zh-CN")} ${n} 次`}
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
