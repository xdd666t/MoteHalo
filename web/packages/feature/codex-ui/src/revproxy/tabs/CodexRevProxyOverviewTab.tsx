import "../../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { useRpcQuery, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloSelect } from "@motehalo/core-design-system";
import { getAppLocale, t, useAppLocale } from "@motehalo/core-i18n";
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
  get n() { return t("codex:revproxy.tabs.overview.mReq"); },
  get tokens() { return t("codex:revproxy.tabs.overview.mTokens"); },
  get p50() { return t("codex:revproxy.tabs.overview.mP50"); },
  get cost() { return t("codex:revproxy.tabs.overview.mCost"); },
  get errors() { return t("codex:revproxy.tabs.overview.mErrors"); },
  get cached() { return t("codex:revproxy.tabs.overview.mCached"); },
  get p95() { return t("codex:revproxy.tabs.overview.mP95"); },
  get totalP95() { return t("codex:revproxy.tabs.overview.mTotalP95"); },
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
  new Date(ts).toLocaleString(getAppLocale(), { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });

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
  useAppLocale();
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

  const tot = report?.total;
  const todayStr = new Date().toLocaleDateString("sv-SE");
  const filter = (q: RevProxyLogQuery) => open({ from, to, ...q });

  const kpis: readonly [TrendMetric, string, string, string][] = [
    ["n", t("codex:revproxy.tabs.overview.mReq"), tot ? tokens(tot.n) : "—", tot ? `${((tot.n * 60000) / Math.max(60000, to - from)).toFixed(2)} RPM` : t("codex:revproxy.tabs.overview.kpiWaitStats")],
    [
      "errors",
      t("codex:revproxy.tabs.overview.kpiSuccess"),
      tot ? formatPercent(tot.n - tot.errors - tot.canceled, tot.n - tot.canceled) : "—",
      tot ? t("codex:revproxy.tabs.overview.kpiFailCancel", { errors: tot.errors, canceled: tot.canceled }) : "—",
    ],
    ["p50", t("codex:revproxy.tabs.overview.mP50"), formatMs(tot?.p50 ?? 0), `P95 ${formatMs(tot?.p95 ?? 0)}`],
    ["cost", t("codex:revproxy.tabs.overview.mCost"), tot ? usd(tot.cost) : "—", t("codex:revproxy.tabs.overview.kpiCacheSaved", { saved: tot ? usd(tot.saved) : "—" })],
  ];

  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-overview">
      <div className="rp-title">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-[14px]">{t("codex:revproxy.tabs.overview.title")}</h3>
          <small>
            {t("codex:revproxy.tabs.overview.subtitle", { tokens: tokens(tot?.tokens ?? s.stats.totalTokens), cost: usd(tot?.cost ?? s.stats.estimatedCostUsd) })}
          </small>
          {s.watchdog.reloadCount > 0 && <MoteHaloBadge tone="neutral">{t("codex:revproxy.tabs.overview.reloadBadge", { count: s.watchdog.reloadCount })}</MoteHaloBadge>}
        </div>
        <div className="flex items-center gap-2">
          {custom && (
            <>
              <input
                type="date"
                aria-label={t("codex:revproxy.tabs.overview.startDateAria")}
                className="rp-input"
                value={start}
                max={end}
                onChange={(e) => {
                  if (e.target.value && e.target.validity.valid) setRange(`${e.target.value}/${end}`);
                }}
              />
              <input
                type="date"
                aria-label={t("codex:revproxy.tabs.overview.endDateAria")}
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
          <MoteHaloSelect
            compact
            aria-label={t("codex:revproxy.tabs.overview.rangeAria")}
            value={custom ? "custom" : range}
            onValueChange={(val) => setRange(val === "custom" ? `${todayStr}/${todayStr}` : val)}
            style={{ backgroundColor: "var(--motehalo-surface)" }}
            className="h-[30px] w-auto min-w-[104px] rounded-[8px] pl-2.5 pr-2 text-xs"
          >
            {Object.keys(RANGES).map((v) => (
              <option key={v} value={v}>
                {t("codex:revproxy.tabs.overview.rangeOption", { v })}
              </option>
            ))}
            <option value="custom">{t("codex:revproxy.tabs.overview.customRange")}</option>
          </MoteHaloSelect>
        </div>
      </div>

      {error && (
        <div role="alert" className="rounded-[9px] px-3 py-2 text-xs" style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger-text)" }}>
          {t("codex:revproxy.tabs.overview.loadError")}
        </div>
      )}

      <div className="rp-metrics">
        {kpis.map(([id, label, value, hint]) => (
          <button
            key={id}
            type="button"
            className="rp-panel"
            aria-pressed={metric === id}
            onClick={() => (id === "errors" && tot?.errors ? filter({ outcome: "failed" }) : setMetric(id))}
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
            <h3>{t("codex:revproxy.tabs.overview.trendTitle")}</h3>
            <MoteHaloSelect
              compact
              aria-label={t("codex:revproxy.tabs.overview.trendMetricAria")}
              value={metric}
              onValueChange={setMetric}
              style={{ backgroundColor: "var(--motehalo-surface)" }}
              className="h-[30px] w-auto min-w-[116px] rounded-[8px] pl-2.5 pr-2 text-xs"
            >
              {Object.entries(METRICS).map(([id, label]) => (
                <option key={id} value={id}>
                  {label}
                </option>
              ))}
            </MoteHaloSelect>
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
            <h3>{t("codex:revproxy.tabs.overview.liveTitle")}</h3>
            <MoteHaloBadge tone={s.active.length > 0 ? "accent" : "neutral"} dot={s.active.length > 0}>
              {t("codex:revproxy.tabs.overview.activeBadge", { count: s.active.length })}
            </MoteHaloBadge>
          </div>
          <button type="button" className="text-[11.5px] font-medium text-accent-ink hover:underline" onClick={() => open({})}>
            {t("codex:revproxy.tabs.overview.allLogs")}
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
          <div className="py-7 text-center text-xs text-ink-muted">{t("codex:revproxy.tabs.overview.emptyLive")}</div>
        )}
      </section>

      <small>
        {t("codex:revproxy.tabs.overview.footerPrefix")}
        {s.running ? t("codex:revproxy.tabs.overview.footerRunning", { uptime: formatUptime(s.uptimeSec) }) : ""}
        {s.running && (s.pid ?? 0) > 0 ? t("codex:revproxy.tabs.overview.footerPid", { pid: s.pid }) : ""}
        {report?.since ? t("codex:revproxy.tabs.overview.footerSince", { since: formatDateTime(report.since), mb: (report.bytes / 1048576).toFixed(1) }) : ""}
        {t("codex:revproxy.tabs.overview.footerRetention")}
      </small>
    </div>
  );
};
