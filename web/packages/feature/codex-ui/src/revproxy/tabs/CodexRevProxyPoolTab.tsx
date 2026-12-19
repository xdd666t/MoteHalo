import React, { useMemo, useState } from "react";
import { Activity, CheckSquare, Loader2, RefreshCw, Search, Sliders, Square, Wand2 } from "lucide-react";
import { useTraceString } from "@motehalo/app-desktop-ipc";
import { maskIdentity, quotaTone, useAIStore } from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton, MoteHaloInput, MoteHaloPopover, MoteHaloProgressBar, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import { formatCompactTokens, formatUsd, type CodexRevProxyPoolAccount, type CodexRevProxySnapshot, type PoolPolicy } from "../types";
import type { RevProxyConfigPatch } from "../useCodexRevProxy";

function poolStatus(health: string, detail?: string, until?: number) {
  if (health === "healthy") return "";
  if (health === "unknown") return "等待引擎确认";
  if (health === "protected") return detail || "低于阈值已保护暂停";
  const quota = detail?.includes("usage_limit_reached") || detail === "额度用尽";
  if (health !== "cooldown" && !quota) return detail === "需重新登录" ? detail : detail || "暂不可用";
  const reset = until && until > Date.now() ? new Date(until) : null;
  const date = reset && reset.toDateString() !== new Date().toDateString() ? `${reset.getMonth() + 1}/${reset.getDate()} ` : "";
  const eta = reset ? `${date}${reset.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", hour12: false })} 恢复` : "恢复时间未知";
  return `${quota ? "额度用尽" : "冷却中"} · ${eta}`;
}

export interface CodexRevProxyPoolTabProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode: boolean;
  readonly busy: boolean;
  readonly onUpdateWhitelist: (ids: readonly string[]) => Promise<void>;
  readonly onUpdateConfig: (patch: RevProxyConfigPatch) => Promise<void>;
  readonly onProbeAccount: (accountId?: string) => Promise<unknown>;
  readonly onRefresh: () => Promise<unknown>;
}

const WeightPopover: React.FC<{
  readonly acc: CodexRevProxyPoolAccount;
  readonly snapshot: CodexRevProxySnapshot;
  readonly busy: boolean;
  readonly onSave: (weight: number, priority: number) => void;
}> = ({ acc, snapshot, busy, onSave }) => {
  // @ephemeral-state: 行内权重调节弹层状态与草稿值
  const [open, setOpen] = useState(false);
  const curW = snapshot.config.options.weights[acc.accountId] ?? 1;
  const curP = snapshot.config.options.priorities[acc.accountId] ?? 0;
  const [w, setW] = useState(String(curW));
  const [p, setP] = useState(String(curP));

  return (
    <MoteHaloPopover
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setW(String(curW));
          setP(String(curP));
        }
        setOpen(next);
      }}
      side="bottom"
      align="end"
      sideOffset={6}
      ariaLabel="调节账号权重与优先级"
      contentClassName="flex w-[224px] flex-col gap-2.5 rounded-[12px] p-3"
      contentStyle={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)", boxShadow: "var(--motehalo-shadow-float)" }}
      trigger={
        <MoteHaloIconButton size="sm" variant="ghost" title="调节权重倍率与优先级" aria-label="调节权重" disabled={busy}>
          <Sliders size={12} />
        </MoteHaloIconButton>
      }
    >
      <div className="text-xs font-semibold">路由权重与优先级</div>
      <label className="flex items-center justify-between gap-2 text-xs">
        <span style={{ color: "var(--motehalo-text-secondary)" }}>权重倍率 (1-1000)</span>
        <MoteHaloInput type="number" min={1} max={1000} value={w} onChange={(e) => setW(e.target.value)} className="w-20 font-mono" />
      </label>
      <label className="flex items-center justify-between gap-2 text-xs">
        <span style={{ color: "var(--motehalo-text-secondary)" }}>优先偏置 (0-100)</span>
        <MoteHaloInput type="number" min={0} max={100} value={p} onChange={(e) => setP(e.target.value)} className="w-20 font-mono" />
      </label>
      <div className="flex justify-end gap-1.5">
        <MoteHaloButton size="sm" variant="secondary" onClick={() => setOpen(false)}>
          取消
        </MoteHaloButton>
        <MoteHaloButton
          size="sm"
          variant="primary"
          onClick={() => {
            onSave(Math.max(1, Math.min(1000, Number(w) || 1)), Math.max(0, Math.min(100, Number(p) || 0)));
            setOpen(false);
          }}
        >
          热生效
        </MoteHaloButton>
      </div>
    </MoteHaloPopover>
  );
};

export const CodexRevProxyPoolTab: React.FC<CodexRevProxyPoolTabProps> = ({
  snapshot,
  privacyMode,
  busy,
  onUpdateWhitelist,
  onUpdateConfig,
  onProbeAccount,
  onRefresh,
}) => {
  const refreshAccount = useAIStore((s) => s.refreshAccount);
  const [query, setQuery] = useTraceString(K.codexRevproxyPoolSearch);
  const [filter, setFilter] = useTraceString(K.codexRevproxyPoolFilter);
  const [group, setGroup] = useTraceString(K.codexRevproxyPoolGroup);
  // @ephemeral-state: 当前正在执行单号刷额或拨测的账号 ID
  const [probingId, setProbingId] = useState<string | null>(null);
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

  const pq = snapshot.poolQuota;
  const pol = snapshot.config.poolPolicy;
  const isAuto = pol.mode === "auto";
  const poolAccounts = useMemo(() => snapshot.poolAccounts, [snapshot.poolAccounts]);
  const groups = useMemo(() => Array.from(new Set(poolAccounts.map((a) => a.groupId).filter(Boolean))) as string[], [poolAccounts]);
  const plans = useMemo(() => Array.from(new Set(poolAccounts.map((a) => a.planType).filter(Boolean))) as string[], [poolAccounts]);
  const whitelistSet = useMemo(() => new Set(snapshot.config.whitelistAccountIds), [snapshot.config.whitelistAccountIds]);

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

  const patchPolicy = (next: Partial<PoolPolicy>) => {
    void onUpdateConfig({ poolPolicy: { ...pol, ...next } });
  };

  const toggleOne = (acc: CodexRevProxyPoolAccount) => {
    if (isAuto) {
      const excl = new Set(pol.excludeAccountIds ?? []);
      if (excl.has(acc.accountId)) excl.delete(acc.accountId);
      else excl.add(acc.accountId);
      patchPolicy({ excludeAccountIds: [...excl] });
      return;
    }
    const next = new Set(whitelistSet);
    if (next.has(acc.accountId)) next.delete(acc.accountId);
    else next.add(acc.accountId);
    void onUpdateWhitelist([...next]);
  };

  const saveWeight = (accountId: string, weight: number, priority: number) => {
    const opts = snapshot.config.options;
    void onUpdateConfig({
      options: {
        ...opts,
        weights: { ...opts.weights, [accountId]: weight },
        priorities: { ...opts.priorities, [accountId]: priority },
      },
    });
  };

  const handleProbe = async (accountId?: string) => {
    setProbingId(accountId ?? "__all__");
    try {
      await onProbeAccount(accountId);
    } finally {
      setProbingId(null);
    }
  };

  const handleRefreshOne = async (accountId: string) => {
    setRefreshingId(accountId);
    try {
      await refreshAccount("codex", accountId, true);
      await onRefresh();
      showMoteHaloToast("账号配额已刷新");
    } catch {
      showMoteHaloToast("刷新配额失败");
    } finally {
      setRefreshingId(null);
    }
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3" data-testid="codex-revproxy-tab-pool">
      <div className="rp-panel flex flex-wrap items-center justify-between gap-2.5 !p-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex items-center gap-1.5 text-xs font-semibold">
            <Wand2 size={13} className="text-accent-ink" />
            号池管理模式
          </span>
          <div className="inline-flex rounded-[8px] p-0.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
            {(
              [
                ["manual", "手动白名单"],
                ["auto", "智能自动号池"],
              ] as const
            ).map(([mode, label]) => (
              <button
                key={mode}
                type="button"
                aria-pressed={pol.mode === mode}
                disabled={busy}
                onClick={() => patchPolicy({ mode })}
                className="rounded-[6px] px-2.5 py-1 text-[11px] font-medium transition-colors"
                style={
                  pol.mode === mode
                    ? { backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-accent)", boxShadow: "0 1px 2px rgba(0,0,0,0.06)" }
                    : { color: "var(--motehalo-text-secondary)" }
                }
              >
                {label}
              </button>
            ))}
          </div>
          {isAuto && (
            <>
              {groups.length > 0 && (
                <select
                  aria-label="自动号池限定分组"
                  value={pol.includeGroups?.[0] ?? ""}
                  onChange={(e) => patchPolicy({ includeGroups: e.target.value ? [e.target.value] : [] })}
                  className="rp-select max-w-32"
                >
                  <option value="">全部分组</option>
                  {groups.map((g) => (
                    <option key={g} value={g}>
                      分组：{g}
                    </option>
                  ))}
                </select>
              )}
              {plans.length > 0 && (
                <select
                  aria-label="自动号池限定套餐"
                  value={pol.includePlans?.[0] ?? ""}
                  onChange={(e) => patchPolicy({ includePlans: e.target.value ? [e.target.value] : [] })}
                  className="rp-select max-w-32"
                >
                  <option value="">全部套餐</option>
                  {plans.map((p) => (
                    <option key={p} value={p}>
                      套餐：{p}
                    </option>
                  ))}
                </select>
              )}
              <div className="flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                <span>自动隔离异常号</span>
                <MoteHaloSwitch
                  checked={pol.autoIsolateAbnormal}
                  ariaLabel="自动隔离异常号"
                  onChange={(v) => patchPolicy({ autoIsolateAbnormal: v })}
                />
              </div>
            </>
          )}
        </div>

        <MoteHaloButton
          size="sm"
          variant="secondary"
          icon={probingId === "__all__" ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
          disabled={busy || probingId !== null || pq.totalCount === 0}
          onClick={() => void handleProbe()}
        >
          全池拨测
        </MoteHaloButton>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          className="flex h-8 min-w-[200px] flex-1 items-center gap-1.5 rounded-[8px] px-2.5"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
        >
          <Search size={12} style={{ color: "var(--motehalo-text-tertiary)" }} />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索账号邮箱、工作区或套餐..."
            className="h-full w-full bg-transparent text-xs outline-none"
            style={{ color: "var(--motehalo-text-primary)" }}
          />
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <MoteHaloBadge tone="accent">
            入池 {pq.totalCount} · 可用 {pq.healthyCount} · 冷却 {pq.cooldownCount}
            {pq.protectedCount > 0 && ` · 保护 ${pq.protectedCount}`}
            {pq.abnormalCount > 0 && ` · 异常 ${pq.abnormalCount}`}
          </MoteHaloBadge>
          {!isAuto && (
            <>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={busy || eligibleIds.length === 0}
                onClick={() => void onUpdateWhitelist([...new Set([...whitelistSet, ...eligibleIds])])}
              >
                全选健康号
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={busy || !filtered.some((a) => whitelistSet.has(a.accountId))}
                onClick={() => void onUpdateWhitelist([...whitelistSet].filter((id) => !removeIds.has(id)))}
              >
                移出所示
              </MoteHaloButton>
            </>
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-1.5 text-xs">
        {[
          ["all", "全部"],
          ["selected", "已入池"],
          ["healthy", "健康"],
          ["cooldown", "冷却"],
          ["protected", "低额保护"],
          ["abnormal", "异常"],
        ].map(([id, name]) => (
          <button key={id} type="button" aria-pressed={filter === id} className="rp-pill" onClick={() => setFilter(id!)}>
            {name}
          </button>
        ))}
        {groups.length > 0 && (
          <select aria-label="账号分组筛选" value={group} onChange={(e) => setGroup(e.target.value)} className="rp-select max-w-36">
            <option value="">全部分组</option>
            {groups.map((id) => (
              <option key={id} value={id}>
                {id}
              </option>
            ))}
          </select>
        )}
      </div>

      <div className="motehalo-scroll-stable flex min-h-0 flex-1 flex-col gap-1.5 overflow-x-hidden overflow-y-auto overscroll-contain [&>*]:shrink-0">
        {filtered.length === 0 ? (
          <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            没有匹配的 Codex 账号
          </div>
        ) : (
          filtered.map((acc) => {
            const checked = acc.whitelisted;
            const hTone = quotaTone(acc.hourlyPct);
            const wTone = quotaTone(acc.weeklyPct);
            const probe = acc.lastProbe;
            return (
              <div
                key={acc.accountId}
                data-testid={`codex-revproxy-pool-item-${acc.accountId}`}
                className="flex min-w-0 w-full items-center justify-between gap-3 rounded-[11px] px-3 py-2.5 transition-colors"
                style={{
                  backgroundColor: checked ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                  border: checked
                    ? "1px solid color-mix(in srgb, var(--motehalo-accent) 38%, var(--motehalo-border))"
                    : "1px solid var(--motehalo-border)",
                }}
              >
                <button
                  type="button"
                  disabled={busy || (!isAuto && !acc.eligible && !checked)}
                  onClick={() => toggleOne(acc)}
                  className="flex min-w-0 flex-1 items-center gap-2.5 text-left disabled:opacity-55"
                >
                  <span style={{ color: checked ? "var(--motehalo-accent)" : "var(--motehalo-text-tertiary)" }}>
                    {checked ? <CheckSquare size={15} /> : <Square size={15} />}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                      <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                        {maskIdentity(acc.email, privacyMode)}
                      </span>
                      {acc.planType && <MoteHaloBadge tone="neutral">{acc.planType}</MoteHaloBadge>}
                      {checked && acc.effectiveWeight !== undefined && (
                        <span
                          className="rounded-[5px] px-1.5 py-0.5 font-mono text-[10px]"
                          style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
                          title="当前热生效的动态权重与优先级"
                        >
                          W:{acc.effectiveWeight} · P:{acc.effectivePriority ?? 0}
                        </span>
                      )}
                      {acc.lowQuota && <MoteHaloBadge tone="warning">{acc.hardProtected ? "硬保护暂停" : "低额降权"}</MoteHaloBadge>}
                      {probe && (
                        <span title={probe.detail}>
                          <MoteHaloBadge tone={probe.ok ? "success" : "danger"}>
                            {probe.ok ? `${probe.latencyMs}ms` : `HTTP ${probe.statusCode || "ERR"}`}
                          </MoteHaloBadge>
                        </span>
                      )}
                    </div>
                    {acc.health !== "healthy" && (
                      <div
                        className="mt-0.5 truncate text-[11px] font-medium"
                        style={{ color: acc.health === "cooldown" || acc.health === "protected" ? "var(--motehalo-warning)" : "var(--motehalo-danger)" }}
                      >
                        {!acc.eligible ? acc.ineligibleReason || "不可入池" : poolStatus(acc.health, acc.statusDetail, acc.cooldownUntil)}
                      </div>
                    )}
                    <div className="mt-0.5 truncate text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {[
                        acc.workspaceName,
                        acc.requests > 0
                          ? `${acc.requests} 次 · ${formatCompactTokens(acc.totalTokens)} Token · ${acc.errors} 失败 · ${formatUsd(acc.estimatedCostUsd)}`
                          : "尚未承载反代请求",
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  </div>
                </button>

                <div className="flex shrink-0 items-center gap-2.5">
                  <div className="grid w-[148px] grid-cols-2 gap-2 font-mono text-[10.5px] tabular-nums">
                    <div className="flex flex-col gap-1">
                      <div className="flex justify-between">
                        <span style={{ color: "var(--motehalo-text-tertiary)" }}>5h</span>
                        <span>{acc.hasHourly ? `${acc.hourlyPct}%` : "--"}</span>
                      </div>
                      <MoteHaloProgressBar percent={acc.hasHourly ? acc.hourlyPct : 0} tone={hTone} height={3} />
                    </div>
                    <div className="flex flex-col gap-1">
                      <div className="flex justify-between">
                        <span style={{ color: "var(--motehalo-text-tertiary)" }}>7d</span>
                        <span>{acc.hasWeekly ? `${acc.weeklyPct}%` : "--"}</span>
                      </div>
                      <MoteHaloProgressBar percent={acc.hasWeekly ? acc.weeklyPct : 0} tone={wTone} height={3} />
                    </div>
                  </div>

                  <div className="flex items-center gap-0.5">
                    <WeightPopover acc={acc} snapshot={snapshot} busy={busy} onSave={(w, p) => saveWeight(acc.accountId, w, p)} />
                    <MoteHaloIconButton
                      size="sm"
                      variant="ghost"
                      title="实时拨测该账号连通性与延迟（0 Token 消耗）"
                      aria-label={`拨测 ${acc.email}`}
                      disabled={busy || probingId !== null || !acc.eligible}
                      onClick={() => void handleProbe(acc.accountId)}
                    >
                      {probingId === acc.accountId ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
                    </MoteHaloIconButton>
                    <MoteHaloIconButton
                      size="sm"
                      variant="ghost"
                      title="刷新该账号最新配额"
                      aria-label={`刷新 ${acc.email} 配额`}
                      disabled={refreshingId !== null}
                      onClick={() => void handleRefreshOne(acc.accountId)}
                    >
                      <RefreshCw size={12} className={refreshingId === acc.accountId ? "animate-spin" : undefined} />
                    </MoteHaloIconButton>
                  </div>
                </div>
              </div>
            );
          })
        )}
      </div>
    </div>
  );
};
