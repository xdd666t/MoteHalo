import React, { useMemo } from "react";
import { useTraceString } from "@mote/app-desktop-ipc";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import { CheckSquare, Search, Square } from "lucide-react";
import { MoteBadge, MoteButton, MoteProgressBar } from "@mote/core-design-system";
import { maskIdentity, quotaTone } from "@mote/ai-sdk";
import { formatCompactTokens, formatUsd, type CodexRevProxySnapshot } from "../types";

export function poolStatus(health: string, detail?: string, until?: number) {
  if (health === "healthy") return "";
  if (health === "unknown") return "等待引擎确认";
  const quota = detail?.includes("usage_limit_reached") || detail === "额度用尽";
  if (health !== "cooldown" && !quota) return detail === "需重新登录" ? detail : "暂不可用";
  const reset = until && until > Date.now() ? new Date(until) : null;
  const date = reset && reset.toDateString() !== new Date().toDateString() ? `${reset.getMonth() + 1}/${reset.getDate()} ` : "";
  const eta = reset
    ? `${date}${reset.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false })} 恢复`
    : "恢复时间未知";
  return `${quota ? "额度用尽" : "冷却中"} · ${eta}`;
}

export interface CodexRevProxyPoolTabProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode: boolean;
  readonly busy: boolean;
  readonly onUpdateWhitelist: (ids: readonly string[]) => Promise<void>;
}

export const CodexRevProxyPoolTab: React.FC<CodexRevProxyPoolTabProps> = ({
  snapshot,
  privacyMode,
  busy,
  onUpdateWhitelist,
}) => {
  const [query, setQuery] = useTraceString(K.codexRevproxyPoolSearch);
  const [filter, setFilter] = useTraceString(K.codexRevproxyPoolFilter);
  const [group, setGroup] = useTraceString(K.codexRevproxyPoolGroup);
  const groups = Array.from(new Set(snapshot.poolAccounts.map((a) => a.groupId).filter(Boolean)));
  const pq = snapshot.poolQuota;
  const poolAccounts = useMemo(
    () => (Array.isArray(snapshot.poolAccounts) ? snapshot.poolAccounts : []),
    [snapshot.poolAccounts],
  );
  const whitelistSet = useMemo(
    () => new Set(Array.isArray(snapshot.config.whitelistAccountIds) ? snapshot.config.whitelistAccountIds : []),
    [snapshot.config.whitelistAccountIds],
  );
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return poolAccounts.filter(
      (a) =>
        (!group || !poolAccounts.some((row) => row.groupId === group) || a.groupId === group) &&
        (filter === "all" || (filter === "selected" ? a.whitelisted : a.whitelisted && a.health === filter)) &&
        [a.email, a.workspaceName, a.planType].some((v) => v?.toLowerCase().includes(q)),
    );
  }, [query, poolAccounts, group, filter]);
  const eligibleIds = filtered.filter((a) => a.eligible && a.health === "healthy").map((a) => a.accountId);
  const removeIds = new Set(filtered.map((a) => a.accountId));

  const toggleOne = (id: string) => {
    const next = new Set(whitelistSet);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    void onUpdateWhitelist([...next]);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3" data-testid="codex-revproxy-tab-pool">
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] p-2.5"
        style={{
          backgroundColor: "var(--mote-surface-subtle)",
          border: "1px solid var(--mote-border)",
        }}
      >
        <div
          className="flex h-8 min-w-[180px] flex-1 items-center gap-1.5 rounded-[8px] px-2.5"
          style={{
            backgroundColor: "var(--mote-surface)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <Search size={12} style={{ color: "var(--mote-text-tertiary)" }} />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索账号邮箱、工作区或套餐..."
            className="h-full w-full bg-transparent text-xs outline-none"
            style={{ color: "var(--mote-text-primary)" }}
          />
        </div>
        <div className="flex items-center gap-1.5">
          <MoteBadge tone="accent">
            已选 {whitelistSet.size} · 可用 {pq.healthyCount} · 冷却 {pq.cooldownCount}
            {pq.abnormalCount > 0 && ` · 异常 ${pq.abnormalCount}`}
            {pq.unknownCount > 0 && ` · 未知 ${pq.unknownCount}`}
          </MoteBadge>
          <MoteButton
            size="sm"
            variant="secondary"
            disabled={busy || eligibleIds.length === 0}
            onClick={() => void onUpdateWhitelist([...new Set([...whitelistSet, ...eligibleIds])])}
          >
            全选健康号
          </MoteButton>
          <MoteButton
            size="sm"
            variant="secondary"
            disabled={busy || !filtered.some((a) => whitelistSet.has(a.accountId))}
            onClick={() => void onUpdateWhitelist([...whitelistSet].filter((id) => !removeIds.has(id)))}
          >
            移出所示
          </MoteButton>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2 text-xs text-ink-muted">
        {[
          ["all", "全部"],
          ["selected", "已入池"],
          ["healthy", "健康"],
          ["cooldown", "冷却"],
          ["abnormal", "异常"],
          ["unknown", "未知"],
        ].map(([id, name]) => (
          <button type="button" key={id} aria-pressed={filter === id} className="rp-pill" onClick={() => setFilter(id!)}>
            {name}
          </button>
        ))}
        {groups.length > 0 && (
          <select aria-label="账号分组" value={group} onChange={(e) => setGroup(e.target.value)} className="rp-input max-w-36">
            <option value="">全部分组</option>
            {groups.map((id) => (
              <option key={id} value={id}>
                {id}
              </option>
            ))}
          </select>
        )}
        <span className="ml-auto text-[11px]">手动入池 · 继承账号代理</span>
      </div>

      <div className="mote-scroll-stable flex min-h-0 flex-1 flex-col gap-1.5 overflow-x-hidden overflow-y-auto overscroll-contain [&>*]:shrink-0">
        {filtered.length === 0 ? (
          <div className="py-10 text-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
            没有匹配的 Codex 账号
          </div>
        ) : (
          filtered.map((acc) => {
            const checked = whitelistSet.has(acc.accountId);
            const hTone = quotaTone(acc.hourlyPct);
            const wTone = quotaTone(acc.weeklyPct);
            return (
              <button
                key={acc.accountId}
                type="button"
                disabled={busy || (!acc.eligible && !checked)}
                data-testid={`codex-revproxy-pool-item-${acc.accountId}`}
                onClick={() => toggleOne(acc.accountId)}
                className="flex min-w-0 w-full overflow-hidden items-center justify-between gap-3 rounded-[11px] px-3 py-2.5 text-left transition-colors cursor-pointer disabled:cursor-not-allowed disabled:opacity-55"
                style={{
                  backgroundColor: checked ? "color-mix(in srgb, #10A37F 8%, var(--mote-surface))" : "var(--mote-surface)",
                  border: checked
                    ? "1px solid color-mix(in srgb, #10A37F 42%, var(--mote-border))"
                    : "1px solid var(--mote-border)",
                }}
              >
                <div className="flex min-w-0 flex-1 items-center gap-2.5">
                  <span style={{ color: checked ? "#10A37F" : "var(--mote-text-tertiary)" }}>
                    {checked ? <CheckSquare size={15} /> : <Square size={15} />}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex min-w-0 items-center gap-1.5 overflow-hidden">
                      <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {maskIdentity(acc.email, privacyMode)}
                      </span>
                      {acc.planType && <MoteBadge tone="neutral">{acc.planType}</MoteBadge>}
                    </div>
                    {acc.health !== "healthy" && (
                      <div
                        className="mt-1 truncate text-[11px] font-medium"
                        style={{ color: acc.health === "cooldown" ? "var(--mote-warning)" : "var(--mote-danger)" }}
                      >
                        {!acc.eligible
                          ? acc.ineligibleReason || "不可入池"
                          : poolStatus(acc.health, acc.statusDetail, acc.cooldownUntil)}
                      </div>
                    )}
                    <div className="mt-0.5 truncate text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
                      {[
                        acc.workspaceName,
                        acc.requests > 0
                          ? `${acc.requests} 次 · ${formatCompactTokens(acc.totalTokens)} Token · ${acc.errors} 失败 · ${formatUsd(acc.estimatedCostUsd)} 折算`
                          : "尚未承载反代请求",
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  </div>
                </div>

                <div className="grid w-[160px] shrink-0 grid-cols-2 gap-2 font-mono text-[10.5px] tabular-nums">
                  <div className="flex flex-col gap-1">
                    <div className="flex justify-between">
                      <span style={{ color: "var(--mote-text-tertiary)" }}>5h</span>
                      <span style={{ color: "var(--mote-text-primary)" }}>{acc.hasHourly ? `${acc.hourlyPct}%` : "--"}</span>
                    </div>
                    <MoteProgressBar percent={acc.hasHourly ? acc.hourlyPct : 0} tone={hTone} height={3} />
                  </div>
                  <div className="flex flex-col gap-1">
                    <div className="flex justify-between">
                      <span style={{ color: "var(--mote-text-tertiary)" }}>7d</span>
                      <span style={{ color: "var(--mote-text-primary)" }}>{acc.hasWeekly ? `${acc.weeklyPct}%` : "--"}</span>
                    </div>
                    <MoteProgressBar percent={acc.hasWeekly ? acc.weeklyPct : 0} tone={wTone} height={3} />
                  </div>
                </div>
              </button>
            );
          })
        )}
      </div>
    </div>
  );
};
