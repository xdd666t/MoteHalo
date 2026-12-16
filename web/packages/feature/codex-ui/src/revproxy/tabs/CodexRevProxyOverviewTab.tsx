import React from "react";
import { Activity, Coins, Cpu, Gauge, Layers, ShieldCheck } from "lucide-react";
import { MoteBadge, MoteProgressBar } from "@mote/core-design-system";
import { maskIdentity, quotaTone } from "@mote/ai-sdk";
import {
  formatCompactTokens,
  formatUptime,
  formatUsd,
  type CodexRevProxyModelStat,
  type CodexRevProxyPoolAccount,
  type CodexRevProxySnapshot,
} from "../types";

export interface CodexRevProxyOverviewTabProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode: boolean;
  readonly onGoPool: () => void;
}

const KpiTile: React.FC<{
  readonly icon: React.ReactNode;
  readonly label: string;
  readonly value: string;
  readonly sub: string;
  readonly accentColor?: string;
}> = ({ icon, label, value, sub, accentColor }) => (
  <div
    className="flex flex-col justify-between gap-2 rounded-[12px] p-3"
    style={{
      backgroundColor: "var(--mote-surface-subtle)",
      border: "1px solid var(--mote-border)",
    }}
  >
    <div className="flex items-center justify-between gap-1.5">
      <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
        {label}
      </span>
      <span style={{ color: accentColor ?? "var(--mote-accent)" }}>{icon}</span>
    </div>
    <div
      className="font-mono text-[20px] font-bold leading-none tabular-nums"
      style={{ color: "var(--mote-text-primary)" }}
    >
      {value}
    </div>
    <div className="truncate text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
      {sub}
    </div>
  </div>
);

const AccountRankList: React.FC<{
  readonly accounts: readonly CodexRevProxyPoolAccount[];
  readonly privacyMode: boolean;
  readonly onGoPool: () => void;
}> = ({ accounts, privacyMode, onGoPool }) => {
  const whitelisted = accounts.filter((a) => a.whitelisted);
  const maxReq = Math.max(1, ...whitelisted.map((a) => a.requests));

  if (whitelisted.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-8 text-center text-xs">
        <span style={{ color: "var(--mote-text-tertiary)" }}>白名单号池尚未勾选账号</span>
        <button
          type="button"
          onClick={onGoPool}
          className="cursor-pointer font-medium hover:underline"
          style={{ color: "var(--mote-accent)" }}
        >
          前往勾选白名单账号 →
        </button>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-2">
      {whitelisted.slice(0, 8).map((acc) => {
        const sharePct = acc.requests > 0 ? Math.max(6, Math.round((acc.requests / maxReq) * 100)) : 0;
        const healthTone =
          acc.health === "healthy" ? "success" : acc.health === "cooldown" ? "warning" : "danger";
        const healthLabel =
          acc.health === "healthy" ? "就绪" : acc.health === "cooldown" ? "冷却" : "异常";
        return (
          <div
            key={acc.accountId}
            className="flex flex-col gap-1.5 rounded-[10px] px-2.5 py-2"
            style={{
              backgroundColor: "var(--mote-surface)",
              border: "1px solid var(--mote-border)",
            }}
          >
            <div className="flex items-center justify-between gap-2">
              <div className="flex min-w-0 items-center gap-1.5">
                <span className="truncate text-xs font-medium" style={{ color: "var(--mote-text-primary)" }}>
                  {maskIdentity(acc.email, privacyMode)}
                </span>
                <MoteBadge tone={healthTone}>{healthLabel}</MoteBadge>
              </div>
              <span className="shrink-0 font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                {acc.requests} 次 · {formatCompactTokens(acc.totalTokens)}
              </span>
            </div>
            <div className="flex items-center gap-2 text-[10.5px] font-mono tabular-nums">
              <span style={{ color: "var(--mote-text-tertiary)" }}>
                5h {acc.hasHourly ? `${acc.hourlyPct}%` : "--"}
              </span>
              <span style={{ color: "var(--mote-text-tertiary)" }}>
                7d {acc.hasWeekly ? `${acc.weeklyPct}%` : "--"}
              </span>
              <div className="flex-1">
                <MoteProgressBar percent={sharePct} tone="accent" height={3} />
              </div>
              <span style={{ color: "var(--mote-text-secondary)" }}>{formatUsd(acc.estimatedCostUsd)}</span>
            </div>
          </div>
        );
      })}
    </div>
  );
};

const ModelRankList: React.FC<{ readonly models: readonly CodexRevProxyModelStat[] }> = ({ models }) => {
  const maxTok = Math.max(1, ...models.map((m) => m.totalTokens));
  if (models.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center py-8 text-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
        暂无模型调用记录，切入反代发起对话后将实时统计
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-2">
      {models.slice(0, 8).map((m) => {
        const share = Math.max(6, Math.round((m.totalTokens / maxTok) * 100));
        return (
          <div
            key={m.model}
            className="flex flex-col gap-1.5 rounded-[10px] px-2.5 py-2"
            style={{
              backgroundColor: "var(--mote-surface)",
              border: "1px solid var(--mote-border)",
            }}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="truncate font-mono text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                {m.model}
              </span>
              <span className="shrink-0 font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                {m.requests} 次 · {formatUsd(m.estimatedCostUsd)}
              </span>
            </div>
            <div className="flex items-center gap-2 text-[10.5px] font-mono tabular-nums">
              <span style={{ color: "var(--mote-text-tertiary)" }}>{formatCompactTokens(m.totalTokens)} tok</span>
              <span style={{ color: "var(--mote-text-tertiary)" }}>{m.avgLatencyMs}ms</span>
              <div className="flex-1">
                <MoteProgressBar percent={share} tone="success" height={3} />
              </div>
              {m.errors > 0 && <MoteBadge tone="danger">{m.errors} 错</MoteBadge>}
            </div>
          </div>
        );
      })}
    </div>
  );
};

export const CodexRevProxyOverviewTab: React.FC<CodexRevProxyOverviewTabProps> = ({
  snapshot,
  privacyMode,
  onGoPool,
}) => {
  const { stats, poolQuota } = snapshot;
  const poolAccounts = Array.isArray(snapshot.poolAccounts) ? snapshot.poolAccounts : [];
  const modelStats = Array.isArray(snapshot.modelStats) ? snapshot.modelStats : [];
  const hPct = poolQuota.hasHourly ? poolQuota.hourlyAvgPct : 0;
  const wPct = poolQuota.hasWeekly ? poolQuota.weeklyAvgPct : 0;

  return (
    <div className="flex flex-col gap-3.5" data-testid="codex-revproxy-tab-overview">
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
        <KpiTile
          icon={<Activity size={14} />}
          label="累计请求 / 成功率"
          value={`${stats.totalRequests}`}
          sub={`成功率 ${stats.totalRequests > stats.canceledRequests ? stats.successRatePct.toFixed(1) + "%" : "—"} · 今日 ${stats.todayRequests} 次`}
          accentColor="#10A37F"
        />
        <KpiTile
          icon={<Cpu size={14} />}
          label="总 Token / 缓存命中"
          value={formatCompactTokens(stats.totalTokens)}
          sub={`命中率 ${stats.cacheHitRatePct.toFixed(1)}% · 今日 ${formatCompactTokens(stats.todayTokens)}`}
          accentColor="var(--mote-accent)"
        />
        <KpiTile
          icon={<Coins size={14} />}
          label="折算等价价值"
          value={formatUsd(stats.estimatedCostUsd)}
          sub={`今日 ${formatUsd(stats.todayCostUsd)} · 输入 ${formatCompactTokens(stats.inputTokens)} / 输出 ${formatCompactTokens(stats.outputTokens)}`}
          accentColor="#D97706"
        />
        <KpiTile
          icon={<Gauge size={14} />}
          label="平均耗时 / 号池健康"
          value={stats.avgLatencyMs > 0 ? `${stats.avgLatencyMs}ms` : "--"}
          sub={`健康 ${poolQuota.healthyCount} · 冷却 ${poolQuota.cooldownCount} · 异常 ${poolQuota.abnormalCount}`}
          accentColor="#6366F1"
        />
      </div>

      <div
        className="grid grid-cols-1 gap-3 rounded-[12px] p-3 sm:grid-cols-2"
        style={{
          backgroundColor: "var(--mote-surface-subtle)",
          border: "1px solid var(--mote-border)",
        }}
      >
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              白名单聚合 5h 窗口余量
            </span>
            <span className="font-mono font-bold tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
              {poolQuota.hasHourly ? `${hPct}%` : "--"}
            </span>
          </div>
          <MoteProgressBar percent={hPct} tone={quotaTone(hPct)} height={5} />
          <div className="text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            按白名单内 {poolQuota.healthyCount} 个健康 OAuth 账号实时聚合
          </div>
        </div>

        <div className="flex flex-col gap-1.5">
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              白名单聚合 7d 周窗口余量
            </span>
            <span className="font-mono font-bold tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
              {poolQuota.hasWeekly ? `${wPct}%` : "--"}
            </span>
          </div>
          <MoteProgressBar percent={wPct} tone={quotaTone(wPct)} height={5} />
          <div className="flex items-center gap-1.5 text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            <ShieldCheck size={11} style={{ color: "#10A37F" }} />
            <span>路由策略：{snapshot.config.routingStrategy === "round-robin" ? "轮询均衡" : "优先打满保缓存"}</span>
          </div>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <div
          className="flex flex-col gap-2 rounded-[12px] p-3"
          style={{
            backgroundColor: "var(--mote-surface-subtle)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <div className="flex items-center justify-between">
            <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
              <Layers size={13} style={{ color: "#10A37F" }} />
              入池账号负载排行
            </span>
            <span className="font-mono text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
              {poolQuota.healthyCount}/{poolQuota.totalCount} 可用
            </span>
          </div>
          <AccountRankList
            accounts={poolAccounts}
            privacyMode={privacyMode}
            onGoPool={onGoPool}
          />
        </div>

        <div
          className="flex flex-col gap-2 rounded-[12px] p-3"
          style={{
            backgroundColor: "var(--mote-surface-subtle)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <div className="flex items-center justify-between">
            <span className="inline-flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
              <Cpu size={13} style={{ color: "var(--mote-accent)" }} />
              分模型调用分布
            </span>
            <span className="font-mono text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
              {modelStats.length} 个模型
            </span>
          </div>
          <ModelRankList models={modelStats} />
        </div>
      </div>

      <div
        className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[11px]"
        style={{ color: "var(--mote-text-tertiary)" }}
      >
        <span>CLIProxyAPI（MIT）本地托管 · 白名单聚合与实时监控</span>
        {snapshot.running && (
          <span className="font-mono tabular-nums">
            已运行 {formatUptime(snapshot.uptimeSec)}
            {snapshot.pid ? ` · PID ${snapshot.pid}` : ""}
          </span>
        )}
      </div>
    </div>
  );
};
