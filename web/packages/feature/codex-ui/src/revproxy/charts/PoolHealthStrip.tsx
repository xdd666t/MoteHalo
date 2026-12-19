import React from "react";
import { MoteHaloProgressBar } from "@motehalo/core-design-system";
import { quotaTone } from "@motehalo/ai-sdk";
import type { CodexRevProxySnapshot } from "../types";

export interface PoolHealthStripProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly onGoPool: (filter: string) => void;
}

const fmtEta = (ts: number) =>
  new Date(ts).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });

export const PoolHealthStrip: React.FC<PoolHealthStripProps> = ({ snapshot, onGoPool }) => {
  const pq = snapshot.poolQuota;
  const total = Math.max(1, pq.totalCount);
  const now = snapshot.updatedAtMs || Date.now();
  const nextRecover = snapshot.poolAccounts
    .filter((a) => a.whitelisted && a.cooldownUntil && a.cooldownUntil > now)
    .map((a) => a.cooldownUntil!)
    .sort((a, b) => a - b)[0];

  const inPoolAccounts = snapshot.poolAccounts.filter((a) => a.whitelisted).slice(0, 12);

  return (
    <section className="rp-panel flex flex-col justify-between gap-3">
      <div className="rp-title">
        <div className="flex items-center gap-2">
          <h3>号池容量与健康</h3>
          {snapshot.config.poolPolicy.mode === "auto" && (
            <span className="rounded-full px-1.5 py-0.5 text-[10px] font-medium" style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}>
              自动号池
            </span>
          )}
        </div>
        <button type="button" onClick={() => onGoPool("selected")} className="text-[11px] font-medium text-accent-ink hover:underline">
          {pq.healthyCount}/{pq.totalCount} 可用 ↗
        </button>
      </div>

      <div className="flex h-2 w-full overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
        {pq.healthyCount > 0 && <div style={{ width: `${(pq.healthyCount * 100) / total}%`, backgroundColor: "var(--motehalo-success)" }} />}
        {pq.cooldownCount > 0 && <div style={{ width: `${(pq.cooldownCount * 100) / total}%`, backgroundColor: "var(--motehalo-warning)" }} />}
        {pq.protectedCount > 0 && <div style={{ width: `${(pq.protectedCount * 100) / total}%`, backgroundColor: "var(--motehalo-accent)" }} />}
        {pq.abnormalCount > 0 && <div style={{ width: `${(pq.abnormalCount * 100) / total}%`, backgroundColor: "var(--motehalo-danger)" }} />}
      </div>

      <div className="grid grid-cols-2 gap-2">
        {(
          [
            ["5h 余量", pq.hourlyTotalPct, pq.hourlySamples, pq.hourlyAvailable],
            ["7d 余量", pq.weeklyTotalPct, pq.weeklySamples, pq.weeklyAvailable],
          ] as const
        ).map(([label, sum, n, avail]) => {
          const avg = n ? sum / Math.max(1, n) : 0;
          return (
            <button
              key={label}
              type="button"
              onClick={() => onGoPool("selected")}
              className="flex flex-col gap-1.5 rounded-[10px] p-2.5 text-left transition-colors hover:brightness-95"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
              title="健康、冷却及低额保护账号已知余量相加"
            >
              <div className="flex items-baseline justify-between gap-1">
                <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {label}
                </span>
                <span className="font-mono text-xs font-bold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                  {n ? `${sum}%` : "—"}
                </span>
              </div>
              <MoteHaloProgressBar height={4} tone={n ? quotaTone(avg) : "accent"} percent={avg} />
              <span className="truncate font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                可用 {n ? `${avail}%` : "—"}
              </span>
            </button>
          );
        })}
      </div>

      {inPoolAccounts.length > 0 && (
        <div className="flex items-end gap-1 pt-0.5" title="各入池账号 5h 实时容量分布">
          {inPoolAccounts.map((acc) => {
            const pct = acc.hasHourly ? Math.max(8, acc.hourlyPct) : 14;
            const color =
              acc.health === "healthy"
                ? acc.lowQuota
                  ? "var(--motehalo-warning)"
                  : "var(--motehalo-success)"
                : acc.health === "cooldown"
                  ? "var(--motehalo-warning)"
                  : acc.health === "protected"
                    ? "var(--motehalo-accent)"
                    : "var(--motehalo-danger)";
            return (
              <button
                key={acc.accountId}
                type="button"
                onClick={() => onGoPool("selected")}
                className="flex h-6 flex-1 items-end rounded-[3px] p-[1px]"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
                title={`${acc.email} · 5h ${acc.hasHourly ? acc.hourlyPct + "%" : "--"} · 权重 ${acc.effectiveWeight ?? 1}`}
              >
                <span className="w-full rounded-[2px]" style={{ height: `${pct}%`, backgroundColor: color }} />
              </button>
            );
          })}
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
        <button type="button" onClick={() => onGoPool("healthy")} className="hover:text-accent-ink">
          健康 <b className="font-mono">{pq.healthyCount}</b>
        </button>
        <button type="button" onClick={() => onGoPool("cooldown")} className="hover:text-accent-ink">
          冷却 <b className="font-mono">{pq.cooldownCount}</b>
        </button>
        {pq.protectedCount > 0 && (
          <button type="button" onClick={() => onGoPool("protected")} className="hover:text-accent-ink">
            保护 <b className="font-mono">{pq.protectedCount}</b>
          </button>
        )}
        <button type="button" onClick={() => onGoPool("abnormal")} className="hover:text-accent-ink">
          异常 <b className="font-mono">{pq.abnormalCount}</b>
        </button>
        {pq.unknownCount > 0 && (
          <button type="button" onClick={() => onGoPool("unknown")} className="hover:text-accent-ink">
            待确认 <b className="font-mono">{pq.unknownCount}</b>
          </button>
        )}
      </div>

      <small>
        {nextRecover
          ? `最早冷却恢复：${fmtEta(nextRecover)}`
          : snapshot.config.options.quotaAware
            ? `配额感知已开启 · 低额阈值 ${snapshot.config.options.lowQuotaThreshold}%`
            : "点击上方容量条可直达号池调权与拨测"}
      </small>
    </section>
  );
};
