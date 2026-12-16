import { useEffect, useMemo, useState } from "react";
import { useRpcQuery, useTraceString } from "@mote/app-desktop-ipc";
import { maskIdentity } from "@mote/ai-sdk";
import { MoteProgressBar } from "@mote/core-design-system";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import {
  formatCompactTokens as tokens,
  formatUptime,
  formatUsd as usd,
  type Report,
  type CodexRevProxySnapshot as Snapshot,
} from "../types";
import type { RevProxyLogQuery } from "../useCodexRevProxy";
import { RequestRow, RequestHeader } from "./RequestRow";

type Metric = "n" | "tokens" | "p50" | "cost" | "errors" | "cached" | "p95" | "totalP95";
type Open = (q: RevProxyLogQuery) => void;
const metrics: Record<Metric, string> = {
  n: "请求量",
  tokens: "Token",
  p50: "首 Token P50",
  cost: "折算价值",
  errors: "失败",
  cached: "缓存读取",
  p95: "首 Token P95",
  totalP95: "总耗时 P95",
};
const ranges: Record<string, number> = { "15m": 15, "1h": 60, "24h": 1440, "7d": 10080, "30d": 43200, "365d": 525600 };
const dateTime = (ts: number) =>
  new Date(ts).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
const ms = (v: number) => (v > 0 ? (v >= 1000 ? (v / 1000).toFixed(2) + " s" : v + " ms") : "—");
const percent = (a: number, b: number) => (b > 0 ? ((a * 100) / b).toFixed(1) + "%" : "—");
const format = (key: Metric, n: number) =>
  key === "cost" ? usd(n) : ["p50", "p95", "totalP95"].includes(key) ? ms(n) : tokens(n);

function Trend({
  report,
  metric,
  onSelect,
  from,
  to,
}: {
  report: Report;
  metric: Metric;
  onSelect: Open;
  from: number;
  to: number;
}) {
  const points = useMemo(() => {
    const step = report.step;
    if (!step) return [];
    const result: { ts: number; value: number; n: number; errors: number }[] = [];
    const d = new Date(from);
    if (step === 86400000) d.setHours(0, 0, 0, 0);
    else d.setTime(Math.floor(from / step) * step);
    while (+d < to && result.length < 400) {
      const v = report.series[+d];
      result.push({ ts: +d, value: v?.[metric] ?? 0, n: v?.n ?? 0, errors: v?.errors ?? 0 });
      if (step === 86400000) d.setDate(d.getDate() + 1);
      else d.setTime(+d + step);
    }
    return result;
  }, [report, metric, from, to]);
  const peak = Math.max(0.0001, ...points.map((p) => p.value));
  const path = points.map(
    (v, i) => `${i ? "L" : "M"}${(600 * i) / Math.max(1, points.length - 1)} ${122 - (114 * v.value) / peak}`,
  );
  const [hover, setHover] = useState<number | null>(null);
  const pt = hover === null ? undefined : points[hover];
  const canInspect = (ts: number) => ts >= Date.now() - 30 * 86400000;
  if (!points.some((p) => p.value > 0))
    return (
      <div className="grid h-40 place-items-center text-ink-muted">
        {report.total.n ? "该区间暂无此指标数据" : "此时段没有请求"}
      </div>
    );
  return (
    <div className="relative mt-3">
      <div className="rp-title">
        <small>峰值 {format(metric, peak)}</small>
        <small>{pt ? dateTime(pt.ts) + " · " + format(metric, pt.value) + " · " + pt.errors + " 失败" : metrics[metric]}</small>
      </div>
      <div className="relative h-[138px]">
        <svg className="h-full w-full" viewBox="0 0 600 128" preserveAspectRatio="none" aria-hidden>
          <defs>
            <linearGradient id="rp-fill" x1="0" y1="0" x2="0" y2="1">
              <stop stopColor="var(--mote-accent)" stopOpacity=".2" />
              <stop offset="1" stopColor="var(--mote-accent)" stopOpacity=".015" />
            </linearGradient>
          </defs>
          {[8, 46, 84, 122].map((y) => (
            <path key={y} d={`M0 ${y}H600`} stroke="var(--mote-border)" strokeDasharray="3 4" />
          ))}
          <path d={path.join(" ") + " L600 122H0Z"} fill="url(#rp-fill)" />
          <path
            d={path.join(" ")}
            fill="none"
            stroke="var(--mote-accent)"
            strokeWidth="2"
            strokeLinejoin="round"
            vectorEffect="non-scaling-stroke"
          />
        </svg>
        <div className="absolute inset-0 flex" onMouseLeave={() => setHover(null)}>
          {points.map((p, i) => (
            <button
              key={p.ts}
              className="min-w-0 flex-1 hover:bg-[var(--mote-accent-soft)]"
              onFocus={() => setHover(i)}
              onMouseEnter={() => setHover(i)}
              aria-label={dateTime(p.ts) + " " + format(metric, p.value)}
              title={canInspect(p.ts) ? "查看该时段请求" : "超出明细留存期，仅显示汇总"}
              onClick={() => {
                if (canInspect(p.ts)) onSelect({ from: p.ts, to: points[i + 1]?.ts ?? to });
              }}
            />
          ))}
        </div>
      </div>
      <div className="rp-title">
        <small>{dateTime(from)}</small>
        <small>{dateTime(to)}</small>
      </div>
    </div>
  );
}

function History({ r, s, privacy, open }: { r: Report; s: Snapshot; privacy: boolean; open: Open }) {
  const { data: year } = useRpcQuery(
    "codex.revproxyReport",
    { from: new Date().setHours(0, 0, 0, 0) - 364 * 86400000 },
    { staleTime: 60000 },
  );
  const days = Array.from({ length: 365 }, (_, i) => {
    const d = new Date();
    d.setDate(d.getDate() + i - 364);
    return d.setHours(0, 0, 0, 0);
  });
  const peak = Math.max(1, ...Object.values(year?.series ?? {}).map((v) => v.n));
  const ranks = [
    ["模型", "model", r.models],
    ["账号", "accountId", r.accounts],
    ["客户端", "clientId", r.clients],
    ["请求结果", "outcome", r.outcomes],
  ] as const;
  const label = (field: string, id: string) => {
    if (!id) return "未归属";
    if (field === "accountId")
      return maskIdentity(s.poolAccounts.find((a) => a.accountId === id)?.email ?? "已移除账号", privacy);
    if (field === "clientId") return s.config.clients.find((c) => c.id === id)?.name ?? "已移除客户端";
    return (
      (
        {
          ok: "成功",
          error: "其他错误",
          rate_limit: "限流",
          auth_error: "鉴权异常",
          canceled: "取消",
          incomplete: "流未完成",
        } as Record<string, string>
      )[id] ?? id
    );
  };
  const t = r.total;
  return (
    <>
      <section className="rp-panel">
        <div className="rp-title">
          <h3>Token 构成</h3>
          <small>
            缓存命中 {percent(t.cached, t.input)} · 折算节省 {usd(t.saved)}
          </small>
        </div>
        <div className="my-3 flex h-2 overflow-hidden rounded-full bg-[var(--mote-border)]">
          {[t.input - t.cached, t.cached, t.output].map((n, i) => (
            <div
              key={i}
              style={{ width: percent(n, t.input + t.output), background: ["var(--mote-accent)", "#19ad88", "#9177e8"][i] }}
            />
          ))}
        </div>
        未缓存输入 {tokens(t.input - t.cached)}　·　缓存读取 {tokens(t.cached)}　·　输出 {tokens(t.output)}
      </section>
      <div className="rp-grid">
        {ranks.map(([name, field, values]) => (
          <section key={name} className="rp-panel">
            <h3>{name}分布</h3>
            <div className="mt-2 max-h-56 overflow-auto">
              {Object.entries(values)
                .sort((a, b) => b[1].n - a[1].n)
                .map(([id, v]) => (
                  <button key={id} disabled={!id} onClick={() => open({ [field]: id })} className="mb-3 block w-full text-left">
                    <div className="mb-1 flex justify-between gap-2">
                      <span className="truncate">{label(field, id)}</span>
                      <b>{v.n}</b>
                    </div>
                    <MoteProgressBar percent={(100 * v.n) / Math.max(t.n, 1)} height={3} tone="accent" />
                    <small>
                      {tokens(v.tokens)} Token · {usd(v.cost)} · 失败 {v.errors}
                    </small>
                  </button>
                ))}
            </div>
          </section>
        ))}
      </div>
      <section className="rp-panel">
        <div className="rp-title">
          <h3>过去 365 天</h3>
          <small>{year?.total?.n ?? "—"} 次调用 · 深色表示请求多</small>
        </div>
        <div className="mt-3 grid grid-flow-col grid-rows-7 gap-[3px]">
          {days.map((ts) => {
            const n = year?.series?.[ts]?.n ?? 0;
            return (
              <button
                key={ts}
                title={new Date(ts).toLocaleDateString() + " · " + n + " 次"}
                disabled={!n || ts < Date.now() - 30 * 86400000}
                onClick={() => open({ from: ts, to: ts + 86400000 })}
                className="aspect-square rounded-[2px]"
                style={{
                  background: n
                    ? `color-mix(in srgb,var(--mote-accent) ${20 + 80 * Math.sqrt(n / peak)}%,var(--panel))`
                    : "var(--mote-border)",
                  opacity: 1,
                }}
              />
            );
          })}
        </div>
      </section>
    </>
  );
}

export function CodexRevProxyOverviewTab({
  snapshot: s,
  privacyMode,
  analysis,
  onGoPool,
  open,
}: {
  snapshot: Snapshot;
  privacyMode: boolean;
  analysis: boolean;
  onGoPool: (filter: string) => void;
  open: Open;
}) {
  const [range, setRange] = useTraceString(K.codexRevproxyRange);
  const [key, setKey] = useTraceString(K.codexRevproxyMetric);
  const metric: Metric = Object.hasOwn(metrics, key) ? (key as Metric) : "n";
  const [start, end] = range.split("/");
  const custom = range.includes("/");
  const now = s.updatedAtMs || Date.now();
  const to = custom ? new Date(end! + "T23:59:59.999").getTime() : now;
  const from = custom ? new Date(start! + "T00:00").getTime() : Math.ceil(now / 60000) * 60000 - (ranges[range] ?? 60) * 60000;
  const {
    data: r,
    error,
    refetch: refreshReport,
  } = useRpcQuery(
    "codex.revproxyReport",
    { from, to: custom ? to : undefined },
    { placeholderData: (prev) => prev, staleTime: 3000 },
  );
  const { data: page, refetch } = useRpcQuery("codex.revproxyLogs", { limit: 8 }, { enabled: !analysis });
  useEffect(() => {
    if (!analysis) void refetch({ cancelRefetch: false });
    if (!custom || to >= now) void refreshReport({ cancelRefetch: false });
  }, [s.updatedAtMs, analysis, refetch, refreshReport, custom, to, now]);
  const t = r?.total;
  const pq = s.poolQuota;
  const filter = (q: RevProxyLogQuery) => open({ from, to, ...q });
  const available = s.poolAccounts
    .filter((a) => a.whitelisted && a.cooldownUntil && a.cooldownUntil > now)
    .map((a) => a.cooldownUntil!)
    .sort((a, b) => a - b)[0];
  const today = new Date().toLocaleDateString("sv-SE");
  const items: [Metric, string, string, string][] = [
    ["n", "请求量", t ? tokens(t.n) : "—", t ? ((t.n * 60000) / (to - from)).toFixed(2) + " RPM" : "等待统计"],
    [
      "errors",
      "成功率",
      t ? percent(t.n - t.errors - t.canceled, t.n - t.canceled) : "—",
      t ? `${t.errors} 失败 · ${t.canceled} 取消` : "—",
    ],
    ["p50", "首 Token P50", ms(t?.p50 ?? 0), "P95 " + ms(t?.p95 ?? 0)],
    ["cost", "折算价值", t ? usd(t.cost) : "—", "缓存节省 " + (t ? usd(t.saved) : "—")],
  ];
  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-overview">
      <div className="rp-title">
        <span className="inline-flex items-baseline gap-2 font-semibold">
          {analysis ? "用量分析" : "运行概览"}
          <small>
            {tokens(t?.tokens ?? s.stats.totalTokens)} Token · {usd(t?.cost ?? s.stats.estimatedCostUsd)} 折算
          </small>
        </span>
        <div className="flex gap-2">
          {custom && (
            <>
              <input
                type="date"
                aria-label="起始日期"
                className="rp-input"
                value={start}
                max={end}
                onChange={(e) => {
                  if (e.target.value && e.target.validity.valid) setRange(e.target.value + "/" + end);
                }}
              />
              <input
                type="date"
                aria-label="结束日期"
                className="rp-input"
                value={end}
                min={start}
                max={today}
                onChange={(e) => {
                  if (e.target.value && e.target.validity.valid) setRange(start + "/" + e.target.value);
                }}
              />
            </>
          )}
          <select
            className="rp-input"
            aria-label="统计区间"
            value={custom ? "custom" : range}
            onChange={(e) => setRange(e.target.value === "custom" ? today + "/" + today : e.target.value)}
          >
            {Object.keys(ranges).map((v) => (
              <option key={v} value={v}>
                近 {v}
              </option>
            ))}
            <option value="custom">自定义</option>
          </select>
        </div>
      </div>
      {error && <div role="alert">统计读取失败，请刷新重试</div>}
      <div className="rp-metrics">
        {items.map(([id, name, value, hint]) => (
          <button
            className="rp-panel"
            key={id}
            aria-pressed={metric === id}
            onClick={() => (id === "errors" && t?.errors ? filter({ outcome: "failed" }) : setKey(id))}
          >
            <span className="text-ink-muted">{name}</span>
            <strong>{value}</strong>
            <small>{hint}</small>
          </button>
        ))}
      </div>
      <div className="rp-hero">
        <section className="rp-panel">
          <div className="rp-title">
            <h3>时段趋势</h3>
            <select className="rp-input" aria-label="趋势指标" value={metric} onChange={(e) => setKey(e.target.value)}>
              {Object.entries(metrics).map(([id, name]) => (
                <option key={id} value={id}>
                  {name}
                </option>
              ))}
            </select>
          </div>
          {r?.series ? (
            <Trend report={r} metric={metric} from={from} to={to} onSelect={filter} />
          ) : (
            <div className="h-44 animate-pulse" />
          )}
        </section>
        <section className="rp-panel flex flex-col justify-between gap-3">
          <div className="rp-title">
            <h3>号池余量</h3>
            <button onClick={() => onGoPool("selected")} className="text-accent-ink">
              {pq.healthyCount}/{pq.totalCount} 可用 ↗
            </button>
          </div>
          {(
            [
              ["5h", pq.hourlyTotalPct, pq.hourlySamples, pq.hourlyAvailable],
              ["7d", pq.weeklyTotalPct, pq.weeklySamples, pq.weeklyAvailable],
            ] as const
          ).map(([name, sum, n, v]) => (
            <button
              key={name}
              className="text-left"
              onClick={() => onGoPool("selected")}
              title="健康与冷却账号的已知百分比之和，各套餐实际容量可能不同"
            >
              <div className="rp-title mb-1">
                <b>
                  {name}　{n ? sum + "%" : "—"}
                </b>
                <small>可用 {n ? v + "%" : "—"}</small>
              </div>
              <MoteProgressBar height={5} tone="accent" percent={sum / Math.max(1, n)} />
            </button>
          ))}
          <div className="flex justify-between">
            <button onClick={() => onGoPool("healthy")}>{pq.healthyCount} 健康</button>
            <button onClick={() => onGoPool("cooldown")}>{pq.cooldownCount} 冷却</button>
            <button onClick={() => onGoPool("abnormal")}>{pq.abnormalCount} 异常</button>
            {pq.unknownCount > 0 && <button onClick={() => onGoPool("unknown")}>{pq.unknownCount} 未知</button>}
          </div>
          <small>{available ? "预计最早恢复 " + dateTime(available) : "只合计健康和冷却账号的已知余量"}</small>
        </section>
      </div>
      {analysis ? (
        r?.accounts && <History r={r} s={s} privacy={privacyMode} open={filter} />
      ) : (
        <section className="rp-panel">
          <div className="rp-title mb-2">
            <h3>
              实时请求　<small>{s.active.length} 进行中</small>
            </h3>
            <button className="text-accent-ink" onClick={() => open({})}>
              查看全部 ↗
            </button>
          </div>
          <RequestHeader />
          {[...s.active, ...(page?.items ?? [])].slice(0, 8).map((row) => (
            <RequestRow
              key={row.id}
              row={row}
              s={s}
              privacy={privacyMode}
              onClick={() => open(row.outcome === "active" ? { clientId: row.clientId } : { search: row.id })}
            />
          ))}
          {!s.active.length && !page?.items?.length && <div className="py-6 text-center text-ink-muted">等待第一个请求</div>}
        </section>
      )}
      <small>
        CLIProxyAPI（MIT）本地托管　{s.running && `已运行 ${formatUptime(s.uptimeSec)} · PID ${s.pid}`}　
        {r?.since ? `自 ${dateTime(r.since)} 起 · ${(r.bytes / 1048576).toFixed(1)} MB` : ""}　明细 30 天 · 汇总 365 天
      </small>
    </div>
  );
}
