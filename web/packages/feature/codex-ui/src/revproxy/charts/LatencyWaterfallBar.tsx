import "../../locales/zh-CN";
import React from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { formatCompactTokens, formatUsd } from "../types";

export interface LatencyWaterfallBarProps {
  readonly ttftMs?: number;
  readonly latencyMs: number;
  readonly outputTokens: number;
}

const fmtMs = (v?: number) => (!v || v <= 0 ? "—" : v >= 1000 ? `${(v / 1000).toFixed(2)}s` : `${v}ms`);

export const LatencyWaterfallBar: React.FC<LatencyWaterfallBarProps> = ({ ttftMs = 0, latencyMs, outputTokens }) => {
  useAppLocale();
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
          {t("codex:revproxy.charts.waterfallTitle")}
        </span>
        <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("codex:revproxy.charts.waterfallTotal", { total: fmtMs(latencyMs) })} {speed > 0 ? `· ${speed.toFixed(1)} tok/s` : ""}
        </span>
      </div>
      <div className="flex h-2.5 w-full overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
        {waitPct > 0 && (
          <div
            title={t("codex:revproxy.charts.ttftLabel", { val: fmtMs(wait) })}
            style={{ width: `${waitPct}%`, backgroundColor: "var(--motehalo-warning)" }}
          />
        )}
        <div
          title={t("codex:revproxy.charts.genLabel", { val: fmtMs(gen) })}
          style={{ width: `${genPct}%`, backgroundColor: "var(--motehalo-accent)" }}
        />
      </div>
      <div className="flex items-center justify-between font-mono text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span className="inline-flex items-center gap-1.5">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-warning)" }} />
          {t("codex:revproxy.charts.ttftLabel", { val: fmtMs(wait) })}
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-accent)" }} />
          {t("codex:revproxy.charts.genStageLabel", { val: fmtMs(gen) })}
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
  useAppLocale();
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
          {t("codex:revproxy.charts.tokenTitle")}
        </span>
        <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:revproxy.charts.cacheHitLabel")} <b style={{ color: "var(--motehalo-success-text)" }}>{hitRate}%</b>
          {savedUsd > 0 ? t("codex:revproxy.charts.savedSuffix", { amount: formatUsd(savedUsd) }) : ""}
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
          {t("codex:revproxy.charts.uncached", { val: formatCompactTokens(uncached) })}
        </span>
        <span className="inline-flex items-center gap-1">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-success)" }} />
          {t("codex:revproxy.charts.cachedRead", { val: formatCompactTokens(cachedTokens) })}
        </span>
        <span className="inline-flex items-center gap-1">
          <span className="h-2 w-2 rounded-full" style={{ backgroundColor: "var(--motehalo-info, #7c6cf0)" }} />
          {t("codex:revproxy.charts.output", { val: formatCompactTokens(outputTokens) })}
        </span>
      </div>
    </div>
  );
};
