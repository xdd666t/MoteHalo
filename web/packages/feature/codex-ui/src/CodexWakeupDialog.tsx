import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertCircle,
  CheckCircle2,
  Loader2,
  Search,
  Square,
  Zap,
} from "lucide-react";
import { useAppEnvironment, useTraceString } from "@mote/app-desktop-ipc";
import {
  MoteBadge,
  MoteButton,
  MoteDialogFrame,
  MoteInlineFeedback,
  MoteInput,
  showMoteToast,
} from "@mote/core-design-system";
import {
  maskIdentity,
  planBadgeTone,
  quotaTone,
  useAIStore,
  type PublicAccountEnvelope,
} from "@mote/ai-sdk";
import {
  codexPlanLabel,
  getEffectiveCodexQuota,
  isCodexDisabled,
} from "./codexHelpers";
import {
  CodexWakeupEngineSection,
  isCliInstallBusy,
} from "./CodexWakeupEngineSection";
import { CODEXTraceKeys } from "./generated/traceKeys";
import type {
  CodexCLIStatus,
  CodexPayload,
  CodexQuota,
  CodexWakeupBatchResult,
  CodexWakeupEngine,
  CodexWakeupRecord,
} from "./types";

type CodexAccount = PublicAccountEnvelope<CodexPayload, CodexQuota>;
type WakeupSortBy = "hourly" | "weekly" | "email";

const EMPTY_SELECTED_IDS: readonly string[] = [];

export interface CodexWakeupModelPreset {
  readonly id: string;
  readonly label: string;
  readonly efforts: readonly string[];
  readonly defaultEffort: string;
}

export const CODEX_WAKEUP_MODEL_PRESETS: readonly CodexWakeupModelPreset[] = [
  { id: "gpt-5.6-luna", label: "GPT-5.6 Luna（默认）", efforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium" },
  { id: "gpt-5.6-sol", label: "GPT-5.6 Sol", efforts: ["low", "medium", "high", "xhigh"], defaultEffort: "low" },
  { id: "gpt-5.6-terra", label: "GPT-5.6 Terra", efforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium" },
  { id: "gpt-6-luna", label: "GPT-6 Luna", efforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium" },
  { id: "gpt-6-sol", label: "GPT-6 Sol", efforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium" },
  { id: "gpt-6-astra", label: "GPT-6 Astra", efforts: ["low", "medium", "high", "xhigh"], defaultEffort: "medium" },
  { id: "gpt-6.1-sol", label: "GPT-6.1 Sol", efforts: ["low", "medium", "high", "xhigh", "max", "ultra"], defaultEffort: "low" },
  { id: "gpt-6.1-terra", label: "GPT-6.1 Terra", efforts: ["low", "medium", "high", "xhigh", "max", "ultra"], defaultEffort: "medium" },
  { id: "gpt-6.2-sol", label: "GPT-6.2 Sol", efforts: ["low", "medium", "high", "xhigh", "max", "ultra"], defaultEffort: "low" },
  { id: "gpt-6.2-astra", label: "GPT-6.2 Astra", efforts: ["low", "medium", "high", "xhigh", "max", "ultra"], defaultEffort: "low" },
  { id: "gpt-6.3-astra", label: "GPT-6.3 Astra", efforts: ["low", "medium", "high", "xhigh", "max", "ultra"], defaultEffort: "low" },
];

const EFFORT_LABELS: Record<string, string> = {
  low: "低 (low)",
  medium: "中 (medium)",
  high: "高 (high)",
  xhigh: "超高 (xhigh)",
  max: "最大 (max)",
  ultra: "极致 (ultra)",
};

export function isCodexWakeupEligible(acc: CodexAccount): boolean {
  const p = acc.payload ?? {};
  if (p.authMode === "apikey") return false;
  if (isCodexDisabled(acc) || p.deviceRestricted || p.tokenRevoked || acc.requiresReauth) {
    return false;
  }
  return Boolean(acc.hasCredentials);
}

function resolveHourlyPct(acc: CodexAccount, nowMs: number): number {
  const eff = getEffectiveCodexQuota(acc.quota, nowMs);
  if (eff?.hourly) return eff.hourly.percentage;
  if (acc.quota?.hourlyPresent) return acc.quota.hourlyPercentage;
  return -1;
}

function resolveWeeklyPct(acc: CodexAccount, nowMs: number): number {
  const eff = getEffectiveCodexQuota(acc.quota, nowMs);
  if (eff?.weekly) return eff.weekly.percentage;
  if (acc.quota?.weeklyPresent) return acc.quota.weeklyPercentage;
  return -1;
}

function normalizeSort(raw: string): WakeupSortBy {
  if (raw === "weekly" || raw === "email") return raw;
  return "hourly";
}

function normalizeEngine(raw: string): CodexWakeupEngine {
  return raw === "api" ? "api" : "cli";
}

export interface CodexWakeupDialogProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly accounts: readonly CodexAccount[];
  readonly visibleAccounts: readonly CodexAccount[];
  readonly privacyMode: boolean;
  readonly onCompleted: () => Promise<void> | void;
}

export const CodexWakeupDialog: React.FC<CodexWakeupDialogProps> = ({
  open,
  onClose,
  accounts,
  visibleAccounts,
  privacyMode,
  onCompleted,
}) => {
  const env = useAppEnvironment();
  const pageSelectedIds = useAIStore((s) => s.selectedIds.codex ?? EMPTY_SELECTED_IDS);

  const [engineRaw, setEngineRaw] = useTraceString(CODEXTraceKeys.codexWakeupEngine);
  const [modelRaw, setModelRaw] = useTraceString(CODEXTraceKeys.codexWakeupModel);
  const [effortRaw, setEffortRaw] = useTraceString(CODEXTraceKeys.codexWakeupReasoningEffort);
  const [prompt, setPrompt] = useTraceString(CODEXTraceKeys.codexWakeupPrompt);
  const [sortRaw, setSortRaw] = useTraceString(CODEXTraceKeys.codexWakeupSortBy);

  const engine = normalizeEngine(engineRaw);
  const model = modelRaw.trim() || "gpt-5.6-luna";
  const sortBy = normalizeSort(sortRaw);

  const activePreset = useMemo(
    () => CODEX_WAKEUP_MODEL_PRESETS.find((p) => p.id === model) ?? CODEX_WAKEUP_MODEL_PRESETS[0]!,
    [model],
  );
  const availableEfforts = activePreset.efforts;
  const effort = availableEfforts.includes(effortRaw) ? effortRaw : activePreset.defaultEffort;

  // @ephemeral-state: 弹窗内临时搜索词、CLI 探测结果与本次勾选集合
  const [accountSearch, setAccountSearch] = useState("");
  // @ephemeral-state: 本次一键唤醒目标账号 ID 集合
  const [selectedIds, setSelectedIds] = useState<readonly string[]>([]);
  const [cliStatus, setCliStatus] = useState<CodexCLIStatus | null>(null);
  const [checkingCli, setCheckingCli] = useState(false);
  const [running, setRunning] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [lastResult, setLastResult] = useState<CodexWakeupBatchResult | null>(null);

  const nowMs = Date.now();

  const probeCliStatus = useCallback(async () => {
    setCheckingCli(true);
    try {
      const res = await env.backend.call("codex.wakeupCliStatus", {});
      setCliStatus(res);
    } catch {
      setCliStatus({
        available: false,
        message: "探测本机官方 Codex CLI 失败，请重试或切换为「API 直连」模式",
      });
    } finally {
      setCheckingCli(false);
    }
  }, [env.backend]);

  const eligibleAccounts = useMemo(() => {
    const base = visibleAccounts.length > 0 ? visibleAccounts : accounts;
    const eligible = base.filter(isCodexWakeupEligible);
    if (eligible.length > 0) return eligible;
    return accounts.filter(isCodexWakeupEligible);
  }, [accounts, visibleAccounts]);

  const sortedAccounts = useMemo(() => {
    const list = eligibleAccounts.slice();
    list.sort((a, b) => {
      if (sortBy === "hourly") {
        const diff = resolveHourlyPct(b, nowMs) - resolveHourlyPct(a, nowMs);
        if (diff !== 0) return diff;
      } else if (sortBy === "weekly") {
        const diff = resolveWeeklyPct(b, nowMs) - resolveWeeklyPct(a, nowMs);
        if (diff !== 0) return diff;
      }
      const aName = (a.identity || a.displayName || a.id).toLowerCase();
      const bName = (b.identity || b.displayName || b.id).toLowerCase();
      return aName.localeCompare(bName);
    });
    return list;
  }, [eligibleAccounts, sortBy, nowMs]);

  const fullQuotaIds = useMemo(
    () => sortedAccounts.filter((a) => resolveHourlyPct(a, nowMs) >= 100).map((a) => a.id),
    [sortedAccounts, nowMs],
  );

  useEffect(() => {
    if (!open) return;
    setAccountSearch("");
    setLastResult(null);
    void probeCliStatus();
    const eligibleSet = new Set(sortedAccounts.map((a) => a.id));
    const fromPage = pageSelectedIds.filter((id) => eligibleSet.has(id));
    if (fromPage.length > 0) {
      setSelectedIds(fromPage);
    } else if (sortedAccounts.length === 1) {
      setSelectedIds([sortedAccounts[0]!.id]);
    } else {
      setSelectedIds([]);
    }
  }, [open]);

  const filteredAccounts = useMemo(() => {
    const q = accountSearch.trim().toLowerCase();
    if (!q) return sortedAccounts;
    return sortedAccounts.filter((a) => {
      const hay = [
        a.identity,
        a.displayName,
        a.payload?.accountName,
        a.payload?.planType,
        a.notes,
      ]
        .filter(Boolean)
        .join(" ")
        .toLowerCase();
      return hay.includes(q);
    });
  }, [sortedAccounts, accountSearch]);

  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds]);
  const recordByAccountId = useMemo(() => {
    const map = new Map<string, CodexWakeupRecord>();
    for (const r of lastResult?.records ?? []) {
      map.set(r.accountId, r);
    }
    return map;
  }, [lastResult]);

  const toggleAccount = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const handleSelectModel = (nextModel: string) => {
    setModelRaw(nextModel);
    const preset = CODEX_WAKEUP_MODEL_PRESETS.find((p) => p.id === nextModel);
    if (preset && !preset.efforts.includes(effortRaw)) {
      setEffortRaw(preset.defaultEffort);
    }
  };

  const cliInstalling = isCliInstallBusy(cliStatus);
  const cliUnavailable =
    engine === "cli" && !checkingCli && !cliInstalling && cliStatus !== null && !cliStatus.available;

  useEffect(() => {
    if (!open || !cliInstalling) return;
    let active = true;
    const timer = setInterval(() => {
      void env.backend
        .call("codex.wakeupCliStatus", {})
        .then((next) => {
          if (!active) return;
          setCliStatus(next);
          if (!isCliInstallBusy(next)) {
            if (next.available) {
              showMoteToast(
                `官方 Codex CLI 安装完成${next.version ? `（v${next.version}）` : ""}`,
              );
            } else if (next.installPhase === "failed" && next.installError) {
              showMoteToast(`安装失败：${next.installError}`);
            }
          }
        })
        .catch(() => {});
    }, 600);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [open, cliInstalling, env.backend]);

  const handleInstallCli = async () => {
    try {
      const next = await env.backend.call("codex.installCli", {});
      setCliStatus(next);
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "启动 Codex CLI 安装失败");
    }
  };

  const handleCancelInstallCli = async () => {
    try {
      const next = await env.backend.call("codex.cancelCliInstall", {});
      setCliStatus(next);
    } catch {
      // ignore
    }
  };

  const handleRunWakeup = async () => {
    if (cliUnavailable) {
      showMoteToast("未检测到本机官方 Codex CLI，请先一键安装或切换为「API 直连」模式");
      return;
    }
    const orderedIds = sortedAccounts.map((a) => a.id).filter((id) => selectedSet.has(id));
    if (orderedIds.length === 0) {
      showMoteToast("请至少勾选一个要唤醒的 Codex 账号");
      return;
    }
    setRunning(true);
    setCancelling(false);
    setLastResult(null);
    try {
      const res = await env.backend.call("codex.wakeupAccounts", {
        accountIds: orderedIds,
        engine,
        model,
        reasoningEffort: effort,
        prompt: prompt.trim() || undefined,
        refreshAfter: true,
      });
      setLastResult(res);
      await onCompleted();
      const engineText = res.engine === "cli" ? "官方 CLI" : "API 直连";
      if (res.cancelled) {
        showMoteToast(`${engineText}唤醒已中止：成功 ${res.successCount} · 失败/跳过 ${res.failureCount}`);
      } else if (res.failureCount === 0) {
        showMoteToast(`${engineText}唤醒完成：成功唤醒 ${res.successCount} 个 Codex 账号`);
      } else {
        showMoteToast(`${engineText}唤醒完成：成功 ${res.successCount} 个，失败 ${res.failureCount} 个`);
      }
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "Codex 一键唤醒失败");
    } finally {
      setRunning(false);
      setCancelling(false);
    }
  };

  const handleCancelWakeup = async () => {
    setCancelling(true);
    try {
      await env.backend.call("codex.cancelWakeup", {});
    } catch {
      // ignore
    }
  };

  const allFilteredSelected =
    filteredAccounts.length > 0 && filteredAccounts.every((a) => selectedSet.has(a.id));

  return (
    <MoteDialogFrame
      open={open}
      onClose={() => {
        if (!running) onClose();
      }}
      title="Codex 一键唤醒"
      subtitle="首选本机官方 Codex CLI 真机隔离执行（未安装支持免 Node.js 一键安装），备选 API 直连"
      size="md"
      maxWidth="min(725px, 94vw)"
      fixedHeight="640px"
      testId="codex-wakeup-dialog"
      footer={
        <div className="flex w-full items-center justify-between gap-3">
          {selectedIds.length >= 3 ? (
            <MoteInlineFeedback
              message={`已选 ${selectedIds.length} 个账号，将串行随机间隔执行；同 IP 建议分批或绑独立代理`}
              tone="warning"
              testId="codex-wakeup-batch-warning"
              title={`当前已选 ${selectedIds.length} 个账号，将串行并附带随机间隔执行；若多个账号共用同一出口 IP，建议分批唤醒或绑定独立代理。`}
            />
          ) : (
            <div className="flex min-h-8 min-w-0 flex-1 items-center">
              <span className="truncate text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                已选 {selectedIds.length} / {sortedAccounts.length} 个 OAuth 账号 · 唤醒后自动刷新配额
              </span>
            </div>
          )}
          <div className="flex shrink-0 items-center gap-2">
            {running ? (
              <MoteButton
                variant="secondary"
                disabled={cancelling}
                icon={<Square size={12} />}
                data-testid="codex-wakeup-cancel-btn"
                onClick={() => void handleCancelWakeup()}
              >
                {cancelling ? "正在中止..." : "中止唤醒"}
              </MoteButton>
            ) : (
              <MoteButton variant="secondary" onClick={onClose}>
                关闭
              </MoteButton>
            )}
            <MoteButton
              variant="primary"
              disabled={
                running || selectedIds.length === 0 || cliUnavailable || (engine === "cli" && cliInstalling)
              }
              data-testid="codex-wakeup-start-btn"
              icon={running ? <Loader2 size={13} className="animate-spin" /> : <Zap size={13} />}
              onClick={() => void handleRunWakeup()}
            >
              {running ? "唤醒中..." : `开始唤醒 (${selectedIds.length})`}
            </MoteButton>
          </div>
        </div>
      }
    >
      <div className="flex h-full min-h-0 flex-col gap-2.5 text-xs">
        <CodexWakeupEngineSection
          engine={engine}
          running={running}
          checkingCli={checkingCli}
          cliStatus={cliStatus}
          onSelectEngine={setEngineRaw}
          onProbeCli={() => void probeCliStatus()}
          onInstallCli={() => void handleInstallCli()}
          onCancelInstallCli={() => void handleCancelInstallCli()}
        />

        <div
          className="grid grid-cols-1 gap-2.5 rounded-[11px] p-2.5 sm:grid-cols-3"
          style={{
            backgroundColor: "var(--mote-surface-subtle)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              唤醒模型
            </span>
            <select
              data-testid="codex-wakeup-model-select"
              value={model}
              disabled={running}
              onChange={(e) => handleSelectModel(e.target.value)}
              className="h-8 rounded-[8px] px-2 text-xs outline-none"
              style={{
                backgroundColor: "var(--mote-surface)",
                color: "var(--mote-text-primary)",
                border: "1px solid var(--mote-border)",
              }}
            >
              {CODEX_WAKEUP_MODEL_PRESETS.map((preset) => (
                <option key={preset.id} value={preset.id}>
                  {preset.label}
                </option>
              ))}
              {!CODEX_WAKEUP_MODEL_PRESETS.some((p) => p.id === model) && (
                <option value={model}>{model}</option>
              )}
            </select>
          </label>

          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              推理强度
            </span>
            <select
              data-testid="codex-wakeup-effort-select"
              value={effort}
              disabled={running}
              onChange={(e) => setEffortRaw(e.target.value)}
              className="h-8 rounded-[8px] px-2 text-xs outline-none"
              style={{
                backgroundColor: "var(--mote-surface)",
                color: "var(--mote-text-primary)",
                border: "1px solid var(--mote-border)",
              }}
            >
              {availableEfforts.map((item) => (
                <option key={item} value={item}>
                  {EFFORT_LABELS[item] ?? item}
                </option>
              ))}
            </select>
          </label>

          <label className="flex flex-col gap-1">
            <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              唤醒提示词
            </span>
            <MoteInput
              data-testid="codex-wakeup-prompt-input"
              value={prompt}
              disabled={running}
              onChange={(e) => setPrompt(e.target.value)}
              placeholder="留空默认发送：hi"
            />
          </label>
        </div>

        {lastResult && (
          <div
            data-testid="codex-wakeup-summary"
            className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-[11px]"
            style={{
              backgroundColor:
                lastResult.failureCount === 0
                  ? "var(--mote-success-soft)"
                  : "var(--mote-warning-soft)",
              border: "1px solid var(--mote-border)",
              color: "var(--mote-text-primary)",
            }}
          >
            <div className="flex items-center gap-1.5 font-medium">
              <span>执行完成</span>
              <MoteBadge tone="accent">
                {lastResult.engine === "cli" ? "官方 CLI" : "API 直连"}
              </MoteBadge>
              <MoteBadge tone="neutral">总数 {lastResult.total}</MoteBadge>
              <MoteBadge tone="success">成功 {lastResult.successCount}</MoteBadge>
              {lastResult.failureCount > 0 && (
                <MoteBadge tone="danger">失败 {lastResult.failureCount}</MoteBadge>
              )}
              {lastResult.cancelled && <MoteBadge tone="warning">已中止</MoteBadge>}
            </div>
            <span className="font-mono text-[10px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
              {(lastResult.durationMs / 1000).toFixed(1)}s · {lastResult.model}
            </span>
          </div>
        )}

        <div className="flex flex-wrap items-center justify-between gap-2">
          <div
            className="flex h-8 min-w-[180px] flex-1 items-center rounded-[8px] px-2.5"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px solid var(--mote-border)",
            }}
          >
            <Search size={12} className="mr-1.5 shrink-0" style={{ color: "var(--mote-text-tertiary)" }} />
            <input
              type="text"
              data-testid="codex-wakeup-search"
              value={accountSearch}
              onChange={(e) => setAccountSearch(e.target.value)}
              placeholder="搜索邮箱、工作区或备注..."
              className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--mote-text-tertiary)]"
              style={{ color: "var(--mote-text-primary)" }}
            />
          </div>

          <div className="flex flex-wrap items-center gap-1">
            {(
              [
                { id: "hourly", label: "按 5h 额度" },
                { id: "weekly", label: "按 7d 额度" },
                { id: "email", label: "按邮箱" },
              ] as const
            ).map((opt) => (
              <button
                key={opt.id}
                type="button"
                data-testid={`codex-wakeup-sort-${opt.id}`}
                onClick={() => setSortRaw(opt.id)}
                className="h-7 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors"
                style={{
                  backgroundColor:
                    sortBy === opt.id ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                  color: sortBy === opt.id ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                  border:
                    sortBy === opt.id
                      ? "1px solid var(--mote-accent)"
                      : "1px solid var(--mote-border)",
                }}
              >
                {opt.label}
              </button>
            ))}

            {fullQuotaIds.length > 0 && (
              <button
                type="button"
                disabled={running}
                data-testid="codex-wakeup-select-full"
                onClick={() => setSelectedIds(fullQuotaIds)}
                className="h-7 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--mote-surface-subtle)] disabled:opacity-50"
                style={{
                  color: "var(--mote-success)",
                  border: "1px solid var(--mote-border)",
                }}
              >
                仅选满额 ({fullQuotaIds.length})
              </button>
            )}

            <button
              type="button"
              disabled={running || filteredAccounts.length === 0}
              data-testid="codex-wakeup-toggle-all"
              onClick={() => {
                const visibleSet = new Set(filteredAccounts.map((a) => a.id));
                if (allFilteredSelected) {
                  setSelectedIds((prev) => prev.filter((id) => !visibleSet.has(id)));
                } else {
                  setSelectedIds((prev) => Array.from(new Set([...prev, ...visibleSet])));
                }
              }}
              className="h-7 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--mote-surface-subtle)] disabled:opacity-50"
              style={{
                color: "var(--mote-text-secondary)",
                border: "1px solid var(--mote-border)",
              }}
            >
              {allFilteredSelected ? "取消全选" : "全选"}
            </button>
          </div>
        </div>

        <div
          className="flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto rounded-[11px] p-2"
          style={{
            backgroundColor: "var(--mote-surface-subtle)",
            border: "1px solid var(--mote-border)",
          }}
        >
          {filteredAccounts.length === 0 ? (
            <div className="py-10 text-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
              没有匹配的可唤醒 Codex OAuth 账号
            </div>
          ) : (
            filteredAccounts.map((acc) => {
              const checked = selectedSet.has(acc.id);
              const email = maskIdentity(acc.identity || acc.displayName || acc.id, privacyMode);
              const workspace = acc.payload?.accountName || "";
              const plan = codexPlanLabel(acc);
              const hPct = resolveHourlyPct(acc, nowMs);
              const wPct = resolveWeeklyPct(acc, nowMs);
              const rec = recordByAccountId.get(acc.id);

              return (
                <label
                  key={acc.id}
                  data-testid={`codex-wakeup-row-${acc.id}`}
                  className="flex cursor-pointer flex-col gap-1 rounded-[9px] px-2.5 py-2 transition-colors"
                  style={{
                    backgroundColor: checked ? "var(--mote-surface)" : "transparent",
                    border: checked
                      ? "1px solid var(--mote-accent)"
                      : "1px solid var(--mote-border)",
                  }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={running}
                        onChange={() => toggleAccount(acc.id)}
                        className="h-3.5 w-3.5 shrink-0 accent-[var(--mote-accent)]"
                      />
                      <div className="min-w-0">
                        <div
                          className="truncate text-xs font-medium"
                          style={{ color: "var(--mote-text-primary)" }}
                        >
                          {email}
                        </div>
                        {workspace && (
                          <div
                            className="truncate text-[10px]"
                            style={{ color: "var(--mote-text-tertiary)" }}
                          >
                            {workspace}
                          </div>
                        )}
                      </div>
                    </div>

                    <div className="flex shrink-0 items-center gap-1.5 font-mono text-[11px] tabular-nums">
                      <MoteBadge tone={planBadgeTone(plan)}>{plan}</MoteBadge>
                      <MoteBadge tone={hPct >= 0 ? quotaTone(hPct) : "neutral"}>
                        5h {hPct >= 0 ? `${hPct}%` : "--"}
                      </MoteBadge>
                      <MoteBadge tone={wPct >= 0 ? quotaTone(wPct) : "neutral"}>
                        7d {wPct >= 0 ? `${wPct}%` : "--"}
                      </MoteBadge>
                    </div>
                  </div>

                  {rec && (
                    <div
                      data-testid={`codex-wakeup-result-${acc.id}`}
                      className="flex items-start gap-1.5 pl-5 text-[11px]"
                      style={{
                        color: rec.success ? "var(--mote-success)" : "var(--mote-danger)",
                      }}
                    >
                      {rec.success ? (
                        <CheckCircle2 size={12} className="mt-0.5 shrink-0" />
                      ) : (
                        <AlertCircle size={12} className="mt-0.5 shrink-0" />
                      )}
                      <span className="min-w-0 break-all">
                        {rec.success
                          ? `成功 (${(rec.durationMs / 1000).toFixed(1)}s)${rec.reply ? ` · 回复：${rec.reply}` : ""}${rec.quotaRefreshError ? ` · 配额刷新提示：${rec.quotaRefreshError}` : ""}`
                          : `失败：${rec.error || "未知错误"}`}
                      </span>
                    </div>
                  )}
                </label>
              );
            })
          )}
        </div>
      </div>
    </MoteDialogFrame>
  );
};
