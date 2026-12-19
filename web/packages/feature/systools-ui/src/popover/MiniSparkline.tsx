import React, { useId, useMemo } from "react";

interface SparklineSeries {
  readonly id: string;
  readonly values: readonly number[];
  readonly stroke: string;
  readonly fillOpacity?: number;
}

export interface MiniSparklineProps {
  readonly series: readonly SparklineSeries[];
  readonly height?: number;
  readonly maxFloor?: number;
  readonly fixedMax?: number;
  readonly maxLabel?: string;
}

export const MiniSparkline: React.FC<MiniSparklineProps> = ({
  series,
  height = 66,
  maxFloor = 1,
  fixedMax,
  maxLabel,
}) => {
  const uid = useId().replace(/:/g, "");
  const width = 300;
  const padTop = 6;
  const padBottom = 4;
  const plotH = height - padTop - padBottom;

  const { maxVal, paths } = useMemo(() => {
    let peak = maxFloor;
    if (fixedMax && fixedMax > 0) {
      peak = fixedMax;
    } else {
      for (const s of series) {
        for (const v of s.values) {
          if (Number.isFinite(v) && v > peak) peak = v;
        }
      }
      // 保留 12% 顶部余量避免贴边裁切
      peak = peak * 1.12;
    }

    const built = series.map((s) => {
      const vals = s.values;
      if (vals.length === 0) {
        return { id: s.id, stroke: s.stroke, fillOpacity: s.fillOpacity ?? 0.16, line: "", area: "", lastX: 0, lastY: height - padBottom };
      }
      const n = Math.max(2, vals.length);
      const pts: Array<[number, number]> = vals.map((raw, i) => {
        const clamped = Number.isFinite(raw) && raw > 0 ? Math.min(raw, peak) : 0;
        const x = vals.length === 1 ? width : (i / (n - 1)) * width;
        const y = padTop + plotH - (clamped / peak) * plotH;
        return [Number(x.toFixed(1)), Number(y.toFixed(1))];
      });
      if (pts.length === 1) {
        pts.unshift([0, pts[0][1]]);
      }

      let line = `M ${pts[0][0]} ${pts[0][1]}`;
      for (let i = 1; i < pts.length; i++) {
        const prev = pts[i - 1];
        const cur = pts[i];
        const midX = Number(((prev[0] + cur[0]) / 2).toFixed(1));
        line += ` Q ${prev[0]} ${prev[1]}, ${midX} ${Number(((prev[1] + cur[1]) / 2).toFixed(1))}`;
      }
      const last = pts[pts.length - 1];
      line += ` L ${last[0]} ${last[1]}`;
      const baseLineY = Number((height - padBottom).toFixed(1));
      const area = `${line} L ${last[0]} ${baseLineY} L ${pts[0][0]} ${baseLineY} Z`;

      return {
        id: s.id,
        stroke: s.stroke,
        fillOpacity: s.fillOpacity ?? 0.16,
        line,
        area,
        lastX: last[0],
        lastY: last[1],
      };
    });

    return { maxVal: peak, paths: built };
  }, [series, height, maxFloor, fixedMax, plotH]);

  return (
    <div className="relative w-full overflow-hidden rounded-[8px]" style={{ height }}>
      <svg
        viewBox={`0 0 ${width} ${height}`}
        preserveAspectRatio="none"
        className="block h-full w-full"
        aria-hidden="true"
      >
        <defs>
          {paths.map((p) => (
            <linearGradient key={p.id} id={`spark-${uid}-${p.id}`} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor={p.stroke} stopOpacity={p.fillOpacity} />
              <stop offset="100%" stopColor={p.stroke} stopOpacity={0.01} />
            </linearGradient>
          ))}
        </defs>

        {/* 柔和参考线 */}
        <line
          x1="0"
          y1={padTop + plotH * 0.5}
          x2={width}
          y2={padTop + plotH * 0.5}
          stroke="var(--motehalo-border)"
          strokeDasharray="3 3"
          strokeWidth="0.9"
          opacity="0.7"
        />
        <line
          x1="0"
          y1={height - padBottom}
          x2={width}
          y2={height - padBottom}
          stroke="var(--motehalo-border)"
          strokeWidth="0.8"
          opacity="0.6"
        />

        {paths.map((p) =>
          p.area ? (
            <path key={`${p.id}-area`} d={p.area} fill={`url(#spark-${uid}-${p.id})`} />
          ) : null,
        )}
        {paths.map((p) =>
          p.line ? (
            <path
              key={`${p.id}-line`}
              d={p.line}
              fill="none"
              stroke={p.stroke}
              strokeWidth="1.7"
              strokeLinecap="round"
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
            />
          ) : null,
        )}
      </svg>

      {maxLabel && maxVal > 0 && (
        <span
          className="pointer-events-none absolute top-0.5 right-1 rounded px-1 py-[0.5px] font-mono text-[9px] tabular-nums"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            color: "var(--motehalo-text-tertiary)",
            opacity: 0.88,
          }}
        >
          {maxLabel}
        </span>
      )}
    </div>
  );
};
