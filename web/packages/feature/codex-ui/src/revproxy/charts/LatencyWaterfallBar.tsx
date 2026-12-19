import React from "react";
import { formatCompactTokens, formatUsd } from "../types";

export interface LatencyWaterfallBarProps {
  readonly ttftMs?: number;
  readonly latencyMs: number;
  readonly outputTokens: number;
}

const fmtMs = (v?: number) => (!v || v <= 0 ? "—" : v >= 1000 ? `${(v / 1000).toFixed(2)}s` : `${v}ms`);

export const LatencyWaterfallBar: React.FC<LatencyWaterfallBarProps> = ({ ttftMs = 0, latencyMs, outputTokens }) => {
  const total = Math.max(1, latencyMs);
  const wait = Math.min(total, Math.max(0, ttftMs));
  const gen = Math.max(0, total - wait);
  const waitPct = ttftMs > 0 ? Math.max(4, Math.min(96, (wait / total) * 100)) : 0;
  const genPct = ttftMs > 0 ? Math.max(0, 100 - waitPct) : 100;
  const speed = gen > 0 && outputTokens > 0 ? (outputTokens * 1000) / gen : 0;

  return (
    <div
      className="flex flex-col gap-2 rounded-[10px] p-3"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center justify-between text-[11px]">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          时序瀑布
        </span>
        <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
          总计 {fmtMs(latencyMs)} {speed > 0 ? `· ${speed.toFixed(1)} tok/s` : ""}
        </span>
      </div>
      <div className="flex h-2.5 w-full overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
        {waitPct > 0 && (
          <div
            title={`首字等待 ${fmtMs(wait)}`}
            style={{ width: `${waitPct}%`, backgroundColor: "var(--motehalo-warning)" }}
          />
        )}
        <div
          title={`流式生成 ${fmtMs(gen)}`}
          style={{ width: `${genPct}%`, backgroundColor: "var(--motehalo-accent)" }}
        />
      </div>
      <div className="flex items-center justify-between font-mono text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span className="inline-flex items-center gap-1.5">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-warning)" }} />
          首字等待 {fmtMs(wait)}
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-accent)" }} />
          生成阶段 {fmtMs(gen)}
        </span>
      </div>
    </div>
  );
};

export interface TokenBreakdownBarProps {
  readonly inputTokens: number;
  readonly cachedTokens: number;
  readonly outputTokens: number;
  readonly savedUsd?: number;
}

export const TokenBreakdownBar: React.FC<TokenBreakdownBarProps> = ({
  inputTokens,
  cachedTokens,
  outputTokens,
  savedUsd = 0,
}) => {
  const uncached = Math.max(0, inputTokens - cachedTokens);
  const total = Math.max(1, uncached + cachedTokens + outputTokens);
  const hitRate = inputTokens > 0 ? ((cachedTokens * 100) / inputTokens).toFixed(1) : "0.0";

  return (
    <div
      className="flex flex-col gap-2 rounded-[10px] p-3"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center justify-between text-[11px]">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          Token 构成
        </span>
        <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          缓存命中 <b style={{ color: "var(--motehalo-success)" }}>{hitRate}%</b>
          {savedUsd > 0 ? ` · 省 ${formatUsd(savedUsd)}` : ""}
        </span>
      </div>
      <div className="flex h-2 w-full overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
        <div style={{ width: `${(uncached * 100) / total}%`, backgroundColor: "var(--motehalo-accent)" }} />
        <div style={{ width: `${(cachedTokens * 100) / total}%`, backgroundColor: "var(--motehalo-success)" }} />
        <div style={{ width: `${(outputTokens * 100) / total}%`, backgroundColor: "var(--motehalo-info, #7c6cf0)" }} />
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span className="inline-flex items-center gap-1">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-accent)" }} />
          未缓存 {formatCompactTokens(uncached)}
        </span>
        <span className="inline-flex items-center gap-1">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-success)" }} />
          缓存读 {formatCompactTokens(cachedTokens)}
        </span>
        <span className="inline-flex items-center gap-1">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-info, #7c6cf0)" }} />
          输出 {formatCompactTokens(outputTokens)}
        </span>
      </div>
    </div>
  );
};
