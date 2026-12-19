import React, { useEffect, useState } from "react";
import { useRpcQuery, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import { PoolHealthStrip } from "../charts/PoolHealthStrip";
import { TrendAreaChart, type TrendMetric } from "../charts/TrendAreaChart";
import {
  formatCompactTokens as tokens,
  formatUptime,
  formatUsd as usd,
  type CodexRevProxySnapshot as Snapshot,
} from "../types";
import type { RevProxyLogQuery } from "../useCodexRevProxy";
import { RequestHeader, RequestRow } from "./RequestRow";

type Open = (q: RevProxyLogQuery) => void;

const METRICS: Record<TrendMetric, string> = {
  n: "请求量",
  tokens: "Token 消耗",
  p50: "首字延迟 P50",
  cost: "折算价值",
  errors: "失败请求",
  cached: "缓存读取",
  p95: "首字延迟 P95",
  totalP95: "总耗时 P95",
};

const RANGES: Record<string, number> = {
  "15m": 15,
  "1h": 60,
  "24h": 1440,
  "7d": 10080,
  "30d": 43200,
  "365d": 525600,
};

const formatDateTime = (ts: number) =>
  new Date(ts).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });

const formatMs = (v: number) => (v > 0 ? (v >= 1000 ? `${(v / 1000).toFixed(2)}s` : `${v}ms`) : "—");
const formatPercent = (a: number, b: number) => (b > 0 ? `${((a * 100) / b).toFixed(1)}%` : "—");
const formatMetricValue = (key: TrendMetric, n: number) =>
  key === "cost" ? usd(n) : key === "p50" || key === "p95" || key === "totalP95" ? formatMs(n) : tokens(n);

export interface CodexRevProxyOverviewTabProps {
  readonly snapshot: Snapshot;
  readonly privacyMode: boolean;
  readonly onGoPool: (filter: string) => void;
  readonly open: Open;
}

export const CodexRevProxyOverviewTab: React.FC<CodexRevProxyOverviewTabProps> = ({
  snapshot: s,
  privacyMode,
  onGoPool,
  open,
}) => {
  const [range, setRange] = useTraceString(K.codexRevproxyRange);
  const [rawMetric, setMetric] = useTraceString(K.codexRevproxyMetric);
  const metric: TrendMetric = Object.hasOwn(METRICS, rawMetric) ? (rawMetric as TrendMetric) : "n";
  // @ephemeral-state: 活跃请求实时跳动计时时钟（仅在有进行中请求时驱动）
  const [tickNow, setTickNow] = useState(() => Date.now());

  useEffect(() => {
    if (s.active.length === 0) return;
    const timer = setInterval(() => setTickNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [s.active.length]);

  const [start, end] = range.split("/");
  const custom = range.includes("/");
  const now = s.updatedAtMs || Date.now();
  const to = custom ? new Date(`${end!}T23:59:59.999`).getTime() : now;
  const from = custom
    ? new Date(`${start!}T00:00`).getTime()
    : Math.ceil(now / 60000) * 60000 - (RANGES[range] ?? 60) * 60000;

  const { data: report, error, refetch: refreshReport } = useRpcQuery(
    "codex.revproxyReport",
    { from, to: custom ? to : undefined },
    { placeholderData: (prev) => prev, staleTime: 3000 },
  );
  const { data: page, refetch: refreshRecent } = useRpcQuery("codex.revproxyLogs", { limit: 8 });

  useEffect(() => {
    void refreshRecent({ cancelRefetch: false });
    if (!custom || to >= now) void refreshReport({ cancelRefetch: false });
  }, [s.updatedAtMs, refreshRecent, refreshReport, custom, to, now]);

  const t = report?.total;
  const todayStr = new Date().toLocaleDateString("sv-SE");
  const filter = (q: RevProxyLogQuery) => open({ from, to, ...q });

  const kpis: readonly [TrendMetric, string, string, string][] = [
    ["n", "请求量", t ? tokens(t.n) : "—", t ? `${((t.n * 60000) / Math.max(60000, to - from)).toFixed(2)} RPM` : "等待统计"],
    [
      "errors",
      "成功率",
      t ? formatPercent(t.n - t.errors - t.canceled, t.n - t.canceled) : "—",
      t ? `${t.errors} 失败 · ${t.canceled} 取消` : "—",
    ],
    ["p50", "首字延迟 P50", formatMs(t?.p50 ?? 0), `P95 ${formatMs(t?.p95 ?? 0)}`],
    ["cost", "折算价值", t ? usd(t.cost) : "—", `缓存省 ${t ? usd(t.saved) : "—"}`],
  ];

  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-overview">
      <div className="rp-title">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-[14px]">运行概览</h3>
          <small>
            {tokens(t?.tokens ?? s.stats.totalTokens)} Token · {usd(t?.cost ?? s.stats.estimatedCostUsd)} 折算
          </small>
          {s.watchdog.reloadCount > 0 && <MoteHaloBadge tone="neutral">蓝绿热切 {s.watchdog.reloadCount}</MoteHaloBadge>}
        </div>
        <div className="flex items-center gap-2">
          {custom && (
            <>
              <input
                type="date"
                aria-label="起始日期"
                className="rp-input"
                value={start}
                max={end}
                onChange={(e) => {
                  if (e.target.value && e.target.validity.valid) setRange(`${e.target.value}/${end}`);
                }}
              />
              <input
                type="date"
                aria-label="结束日期"
                className="rp-input"
                value={end}
                min={start}
                max={todayStr}
                onChange={(e) => {
                  if (e.target.value && e.target.validity.valid) setRange(`${start}/${e.target.value}`);
                }}
              />
            </>
          )}
          <select
            className="rp-select"
            aria-label="统计区间"
            value={custom ? "custom" : range}
            onChange={(e) => setRange(e.target.value === "custom" ? `${todayStr}/${todayStr}` : e.target.value)}
          >
            {Object.keys(RANGES).map((v) => (
              <option key={v} value={v}>
                近 {v}
              </option>
            ))}
            <option value="custom">自定义日期</option>
          </select>
        </div>
      </div>

      {error && (
        <div role="alert" className="rounded-[9px] px-3 py-2 text-xs" style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger)" }}>
          统计读取失败，请稍后刷新重试
        </div>
      )}

      <div className="rp-metrics">
        {kpis.map(([id, label, value, hint]) => (
          <button
            key={id}
            type="button"
            className="rp-panel"
            aria-pressed={metric === id}
            onClick={() => (id === "errors" && t?.errors ? filter({ outcome: "failed" }) : setMetric(id))}
          >
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {label}
            </span>
            <strong>{value}</strong>
            <small>{hint}</small>
          </button>
        ))}
      </div>

      <div className="rp-hero">
        <section className="rp-panel flex flex-col gap-2">
          <div className="rp-title">
            <h3>时段趋势</h3>
            <select className="rp-select" aria-label="趋势指标" value={metric} onChange={(e) => setMetric(e.target.value)}>
              {Object.entries(METRICS).map(([id, label]) => (
                <option key={id} value={id}>
                  {label}
                </option>
              ))}
            </select>
          </div>
          {report?.series ? (
            <TrendAreaChart
              report={report}
              metric={metric}
              metricLabel={METRICS[metric]}
              from={from}
              to={to}
              formatValue={formatMetricValue}
              formatTime={formatDateTime}
              onSelectRange={(r) => filter(r)}
            />
          ) : (
            <div className="h-[182px] animate-pulse rounded-[10px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
          )}
        </section>

        <PoolHealthStrip snapshot={s} onGoPool={onGoPool} />
      </div>

      <section className="rp-panel">
        <div className="rp-title mb-2">
          <div className="flex items-center gap-2">
            <h3>实时请求</h3>
            <MoteHaloBadge tone={s.active.length > 0 ? "accent" : "neutral"} dot={s.active.length > 0}>
              {s.active.length} 进行中
            </MoteHaloBadge>
          </div>
          <button type="button" className="text-[11.5px] font-medium text-accent-ink hover:underline" onClick={() => open({})}>
            全部请求 ↗
          </button>
        </div>
        <RequestHeader />
        {[...s.active, ...(page?.items ?? [])].slice(0, 8).map((row) => (
          <RequestRow
            key={row.id}
            row={row}
            s={s}
            privacy={privacyMode}
            nowMs={tickNow}
            onClick={() => open(row.outcome === "active" ? { clientId: row.clientId } : { search: row.id })}
          />
        ))}
        {!s.active.length && !page?.items?.length && (
          <div className="py-7 text-center text-xs text-ink-muted">等待第一个反代请求进入</div>
        )}
      </section>

      <small>
        CLIProxyAPI（MIT）本地托管
        {s.running ? ` · 已运行 ${formatUptime(s.uptimeSec)} · PID ${s.pid}` : ""}
        {report?.since ? ` · 自 ${formatDateTime(report.since)} 起 · ${(report.bytes / 1048576).toFixed(1)} MB` : ""}
        {" · 明细留存 30 天 · 汇总留存 365 天"}
      </small>
    </div>
  );
};
