import "../../locales/zh-CN";
import React, { useMemo, useState } from "react";
import { Activity, CheckSquare, Loader2, RefreshCw, Search, Sliders, Square, Wand2 } from "lucide-react";
import { useTraceString } from "@motehalo/app-desktop-ipc";
import { maskIdentity, quotaTone, useAIStore } from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton, MoteHaloInput, MoteHaloPopover, MoteHaloProgressBar, MoteHaloSelect, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { getAppLocale, t, useAppLocale } from "@motehalo/core-i18n";
import { CODEX_DEGRADE_TAG, hasCodexDegradeTag } from "../../degrade/engine/degradeTagHelper";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import { formatCompactTokens, formatUsd, type CodexRevProxyPoolAccount, type CodexRevProxySnapshot, type PoolPolicy } from "../types";
import type { RevProxyConfigPatch } from "../useCodexRevProxy";

function poolStatus(health: string, detail?: string, until?: number) {
  if (health === "healthy") return "";
  if (health === "unknown") return t("codex:revproxy.tabs.pool.stUnknown");
  if (health === "protected") return detail || t("codex:revproxy.tabs.pool.stProtected");
  // @i18n-ignore: legacy backend status literal matching
  const quota = detail?.includes("usage_limit_reached") || detail === "额度用尽";
  // @i18n-ignore: legacy backend status literal matching
  if (health !== "cooldown" && !quota) return detail === "需重新登录" ? t("codex:revproxy.tabs.pool.stReauthNeeded") : detail || t("codex:revproxy.tabs.pool.stUnavailable");
  const reset = until && until > Date.now() ? new Date(until) : null;
  const date = reset && reset.toDateString() !== new Date().toDateString() ? `${reset.getMonth() + 1}/${reset.getDate()} ` : "";
  const eta = reset ? t("codex:revproxy.tabs.pool.etaRecover", { time: `${date}${reset.toLocaleTimeString(getAppLocale(), { hour: "2-digit", minute: "2-digit", hour12: false })}` }) : t("codex:revproxy.tabs.pool.etaUnknown");
  return `${quota ? t("codex:revproxy.tabs.pool.stQuotaExhausted") : t("codex:revproxy.tabs.pool.stCooldown")} · ${eta}`;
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
  useAppLocale();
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
      ariaLabel={t("codex:revproxy.tabs.pool.weightAria")}
      contentClassName="flex w-[224px] flex-col gap-2.5 rounded-[12px] p-3"
      contentStyle={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)", boxShadow: "var(--motehalo-shadow-float)" }}
      trigger={
        <MoteHaloIconButton size="sm" variant="ghost" title={t("codex:revproxy.tabs.pool.weightTitle")} aria-label={t("codex:revproxy.tabs.pool.weightIconAria")} disabled={busy}>
          <Sliders size={12} />
        </MoteHaloIconButton>
      }
    >
      <div className="text-xs font-semibold">{t("codex:revproxy.tabs.pool.weightHeading")}</div>
      <label className="flex items-center justify-between gap-2 text-xs">
        <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:revproxy.tabs.pool.weightLabel")}</span>
        <MoteHaloInput type="number" min={1} max={1000} value={w} onChange={(e) => setW(e.target.value)} className="w-20 font-mono" />
      </label>
      <label className="flex items-center justify-between gap-2 text-xs">
        <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:revproxy.tabs.pool.priorityLabel")}</span>
        <MoteHaloInput type="number" min={0} max={100} value={p} onChange={(e) => setP(e.target.value)} className="w-20 font-mono" />
      </label>
      <div className="flex justify-end gap-1.5">
        <MoteHaloButton size="sm" variant="secondary" onClick={() => setOpen(false)}>
          {t("codex:revproxy.tabs.pool.cancel")}
        </MoteHaloButton>
        <MoteHaloButton
          size="sm"
          variant="primary"
          onClick={() => {
            onSave(Math.max(1, Math.min(1000, Number(w) || 1)), Math.max(0, Math.min(100, Number(p) || 0)));
            setOpen(false);
          }}
        >
          {t("codex:revproxy.tabs.pool.applyHot")}
        </MoteHaloButton>
      </div>
    </MoteHaloPopover>
  );
};

function matchesPoolFilter(acc: CodexRevProxyPoolAccount, filter: string): boolean {
  if (filter === "all") return true;
  if (filter === "selected") return acc.whitelisted;
  if (filter === "degraded") return hasCodexDegradeTag(acc.tags);
  return acc.whitelisted && acc.health === filter;
}

const PoolAccountRow: React.FC<{
  readonly acc: CodexRevProxyPoolAccount;
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode: boolean;
  readonly busy: boolean;
  readonly isAuto: boolean;
  readonly probingId: string | null;
  readonly refreshingId: string | null;
  readonly onToggle: (acc: CodexRevProxyPoolAccount) => void;
  readonly onSaveWeight: (accountId: string, weight: number, priority: number) => void;
  readonly onProbe: (accountId: string) => void;
  readonly onRefreshOne: (accountId: string) => void;
}> = ({ acc, snapshot, privacyMode, busy, isAuto, probingId, refreshingId, onToggle, onSaveWeight, onProbe, onRefreshOne }) => {
  const checked = acc.whitelisted;
  const degraded = hasCodexDegradeTag(acc.tags);
  const hTone = quotaTone(acc.hourlyPct);
  const wTone = quotaTone(acc.weeklyPct);
  const probe = acc.lastProbe;
  return (
    <div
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
        onClick={() => onToggle(acc)}
        className="flex min-w-0 flex-1 items-center gap-2.5 text-left disabled:opacity-55"
      >
        <span style={{ color: checked ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}>
          {checked ? <CheckSquare size={15} /> : <Square size={15} />}
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {maskIdentity(acc.email, privacyMode)}
            </span>
            {acc.planType && <MoteHaloBadge tone="neutral">{acc.planType}</MoteHaloBadge>}
            {degraded && <MoteHaloBadge tone="danger">#{CODEX_DEGRADE_TAG}</MoteHaloBadge>}
            {checked && acc.effectiveWeight !== undefined && (
              <span
                className="rounded-[5px] px-1.5 py-0.5 font-mono text-[10px]"
                style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
                title={t("codex:revproxy.tabs.pool.weightTip")}
              >
                W:{acc.effectiveWeight} · P:{acc.effectivePriority ?? 0}
              </span>
            )}
            {acc.lowQuota && <MoteHaloBadge tone="warning">{acc.hardProtected ? t("codex:revproxy.tabs.pool.hardProtected") : t("codex:revproxy.tabs.pool.lowQuotaDown")}</MoteHaloBadge>}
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
              style={{ color: acc.health === "cooldown" || acc.health === "protected" ? "var(--motehalo-warning-text)" : "var(--motehalo-danger-text)" }}
            >
              {!acc.eligible ? acc.ineligibleReason || t("codex:revproxy.tabs.pool.ineligible") : poolStatus(acc.health, acc.statusDetail, acc.cooldownUntil)}
            </div>
          )}
          <div className="mt-0.5 truncate text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {[
              acc.workspaceName,
              acc.requests > 0
                ? t("codex:revproxy.tabs.pool.itemStats", {
                    req: acc.requests,
                    tokens: formatCompactTokens(acc.totalTokens),
                    err: acc.errors,
                    cost: formatUsd(acc.estimatedCostUsd),
                  })
                : t("codex:revproxy.tabs.pool.noRequestsYet"),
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
          <WeightPopover acc={acc} snapshot={snapshot} busy={busy} onSave={(w, p) => onSaveWeight(acc.accountId, w, p)} />
          <MoteHaloIconButton
            size="sm"
            variant="ghost"
            title={t("codex:revproxy.tabs.pool.probeOneTitle")}
            aria-label={t("codex:revproxy.tabs.pool.probeOneAria", { email: acc.email })}
            disabled={busy || probingId !== null || !acc.eligible}
            onClick={() => onProbe(acc.accountId)}
          >
            {probingId === acc.accountId ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
          </MoteHaloIconButton>
          <MoteHaloIconButton
            size="sm"
            variant="ghost"
            title={t("codex:revproxy.tabs.pool.refreshOneTitle")}
            aria-label={t("codex:revproxy.tabs.pool.refreshOneAria", { email: acc.email })}
            disabled={refreshingId !== null}
            onClick={() => onRefreshOne(acc.accountId)}
          >
            <RefreshCw size={12} className={refreshingId === acc.accountId ? "animate-spin" : undefined} />
          </MoteHaloIconButton>
        </div>
      </div>
    </div>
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
  useAppLocale();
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

  const selectedDegradedIds = useMemo(
    () => poolAccounts.filter((a) => a.whitelisted && hasCodexDegradeTag(a.tags)).map((a) => a.accountId),
    [poolAccounts],
  );

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return poolAccounts.filter(
      (a) =>
        (!group || !poolAccounts.some((row) => row.groupId === group) || a.groupId === group) &&
        matchesPoolFilter(a, filter) &&
        [a.email, a.workspaceName, a.planType, ...(a.tags ?? [])].some((v) => v?.toLowerCase().includes(q)),
    );
  }, [query, poolAccounts, group, filter]);

  const eligibleIds = filtered
    .filter((a) => a.eligible && a.health === "healthy" && !hasCodexDegradeTag(a.tags))
    .map((a) => a.accountId);
  const removeIds = new Set(filtered.map((a) => a.accountId));

  const patchPolicy = (next: Partial<PoolPolicy>) => {
    void onUpdateConfig({ poolPolicy: { ...pol, ...next } });
  };

  const deselectDegraded = () => {
    if (selectedDegradedIds.length === 0) return;
    const degradedSet = new Set(selectedDegradedIds);
    if (isAuto) {
      patchPolicy({ excludeAccountIds: Array.from(new Set([...(pol.excludeAccountIds ?? []), ...selectedDegradedIds])) });
      return;
    }
    void onUpdateWhitelist([...whitelistSet].filter((id) => !degradedSet.has(id)));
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
      showMoteHaloToast(t("codex:revproxy.tabs.pool.quotaRefreshed"));
    } catch {
      showMoteHaloToast(t("codex:revproxy.tabs.pool.quotaFailed"));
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
            {t("codex:revproxy.tabs.pool.modeTitle")}
          </span>
          <div className="inline-flex rounded-[8px] p-0.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
            {(
              [
                ["manual", t("codex:revproxy.tabs.pool.modeManual")],
                ["auto", t("codex:revproxy.tabs.pool.modeAuto")],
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
                    ? { backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-accent-text)", boxShadow: "0 1px 2px rgba(0,0,0,0.06)" }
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
                <MoteHaloSelect
                  compact
                  aria-label={t("codex:revproxy.tabs.pool.autoGroupAria")}
                  value={pol.includeGroups?.[0] ?? ""}
                  onValueChange={(val) => patchPolicy({ includeGroups: val ? [val] : [] })}
                  style={{ backgroundColor: "var(--motehalo-surface)" }}
                  className="h-[30px] w-auto min-w-[100px] max-w-32 rounded-[8px] pl-2.5 pr-2 text-xs"
                >
                  <option value="">{t("codex:revproxy.tabs.pool.allGroups")}</option>
                  {groups.map((g) => (
                    <option key={g} value={g}>
                      {t("codex:revproxy.tabs.pool.groupPrefix", { g })}
                    </option>
                  ))}
                </MoteHaloSelect>
              )}
              {plans.length > 0 && (
                <MoteHaloSelect
                  compact
                  aria-label={t("codex:revproxy.tabs.pool.autoPlanAria")}
                  value={pol.includePlans?.[0] ?? ""}
                  onValueChange={(val) => patchPolicy({ includePlans: val ? [val] : [] })}
                  style={{ backgroundColor: "var(--motehalo-surface)" }}
                  className="h-[30px] w-auto min-w-[100px] max-w-32 rounded-[8px] pl-2.5 pr-2 text-xs"
                >
                  <option value="">{t("codex:revproxy.tabs.pool.allPlans")}</option>
                  {plans.map((p) => (
                    <option key={p} value={p}>
                      {t("codex:revproxy.tabs.pool.planPrefix", { p })}
                    </option>
                  ))}
                </MoteHaloSelect>
              )}
              <div className="flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                <span>{t("codex:revproxy.tabs.pool.autoIsolate")}</span>
                <MoteHaloSwitch
                  checked={pol.autoIsolateAbnormal}
                  ariaLabel={t("codex:revproxy.tabs.pool.autoIsolate")}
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
          {t("codex:revproxy.tabs.pool.probeAll")}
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
            placeholder={t("codex:revproxy.tabs.pool.searchPlaceholder")}
            className="h-full w-full bg-transparent text-xs outline-none"
            style={{ color: "var(--motehalo-text-primary)" }}
          />
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <MoteHaloBadge tone="accent">
            {t("codex:revproxy.tabs.pool.summary", { total: pq.totalCount, healthy: pq.healthyCount, cooldown: pq.cooldownCount })}
            {pq.protectedCount > 0 && t("codex:revproxy.tabs.pool.summaryProtected", { count: pq.protectedCount })}
            {pq.abnormalCount > 0 && t("codex:revproxy.tabs.pool.summaryAbnormal", { count: pq.abnormalCount })}
            {selectedDegradedIds.length > 0 && t("codex:revproxy.tabs.pool.summaryDegraded", { count: selectedDegradedIds.length })}
          </MoteHaloBadge>
          {!isAuto && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              title={t("codex:revproxy.tabs.pool.selectHealthyTitle", { tag: CODEX_DEGRADE_TAG })}
              disabled={busy || eligibleIds.length === 0}
              onClick={() => void onUpdateWhitelist([...new Set([...whitelistSet, ...eligibleIds])])}
            >
              {t("codex:revproxy.tabs.pool.selectHealthy")}
            </MoteHaloButton>
          )}
          {(!isAuto || selectedDegradedIds.length > 0) && (
            <MoteHaloButton
              size="sm"
              variant={selectedDegradedIds.length > 0 ? "danger" : "secondary"}
              data-testid="codex-revproxy-deselect-degraded"
              title={t("codex:revproxy.tabs.pool.deselectDegradedTitle", { tag: CODEX_DEGRADE_TAG })}
              disabled={busy || selectedDegradedIds.length === 0}
              onClick={deselectDegraded}
            >
              {selectedDegradedIds.length > 0
                ? t("codex:revproxy.tabs.pool.deselectDegradedCount", { count: selectedDegradedIds.length })
                : t("codex:revproxy.tabs.pool.deselectDegraded")}
            </MoteHaloButton>
          )}
          {!isAuto && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              disabled={busy || !filtered.some((a) => whitelistSet.has(a.accountId))}
              onClick={() => void onUpdateWhitelist([...whitelistSet].filter((id) => !removeIds.has(id)))}
            >
              {t("codex:revproxy.tabs.pool.removeShown")}
            </MoteHaloButton>
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-1.5 text-xs">
        {[
          ["all", t("codex:revproxy.tabs.pool.fAll")],
          ["selected", t("codex:revproxy.tabs.pool.fSelected")],
          ["healthy", t("codex:revproxy.tabs.pool.fHealthy")],
          ["cooldown", t("codex:revproxy.tabs.pool.fCooldown")],
          ["protected", t("codex:revproxy.tabs.pool.fProtected")],
          ["abnormal", t("codex:revproxy.tabs.pool.fAbnormal")],
          ["degraded", t("codex:revproxy.tabs.pool.fDegraded")],
        ].map(([id, name]) => (
          <button key={id} type="button" aria-pressed={filter === id} className="rp-pill" onClick={() => setFilter(id!)}>
            {name}
          </button>
        ))}
        {groups.length > 0 && (
          <MoteHaloSelect
            compact
            aria-label={t("codex:revproxy.tabs.pool.groupFilterAria")}
            value={group}
            onValueChange={setGroup}
            style={{ backgroundColor: "var(--motehalo-surface)" }}
            className="h-[30px] w-auto min-w-[100px] max-w-36 rounded-[8px] pl-2.5 pr-2 text-xs"
          >
            <option value="">{t("codex:revproxy.tabs.pool.allGroups")}</option>
            {groups.map((id) => (
              <option key={id} value={id}>
                {id}
              </option>
            ))}
          </MoteHaloSelect>
        )}
      </div>

      <div className="motehalo-scroll-stable flex min-h-0 flex-1 flex-col gap-1.5 overflow-x-hidden overflow-y-auto overscroll-contain [&>*]:shrink-0">
        {filtered.length === 0 ? (
          <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:revproxy.tabs.pool.empty")}
          </div>
        ) : (
          filtered.map((acc) => (
            <PoolAccountRow
              key={acc.accountId}
              acc={acc}
              snapshot={snapshot}
              privacyMode={privacyMode}
              busy={busy}
              isAuto={isAuto}
              probingId={probingId}
              refreshingId={refreshingId}
              onToggle={toggleOne}
              onSaveWeight={saveWeight}
              onProbe={(id) => void handleProbe(id)}
              onRefreshOne={(id) => void handleRefreshOne(id)}
            />
          ))
        )}
      </div>
    </div>
  );
};
