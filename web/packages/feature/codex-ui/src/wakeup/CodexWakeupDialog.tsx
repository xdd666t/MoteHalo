import "../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Loader2, Square, Zap } from "lucide-react";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloInlineFeedback,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { useAIStore, type PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { isCodexDisabled } from "../codexHelpers";
import { CodexCliBanner, isCliInstallBusy, isCliReadyAndCompatible } from "../cli/CodexCliBanner";
import { DEFAULT_CODEX_MODEL, useCodexModelCatalog } from "../cli/useCodexModelCatalog";
import {
  CodexWakeupAccountSection,
  CodexWakeupModelConfigBar,
  resolveHourlyPct,
  resolveWeeklyPct,
  type WakeupSortBy,
} from "./CodexWakeupParts";
import { CODEXTraceKeys } from "../generated/traceKeys";
import type {
  CodexCLIStatus,
  CodexPayload,
  CodexQuota,
  CodexWakeupBatchResult,
  CodexWakeupRecord,
} from "../types";

type CodexAccount = PublicAccountEnvelope<CodexPayload, CodexQuota>;
const EMPTY_SELECTED_IDS: readonly string[] = [];

export function isCodexWakeupEligible(acc: CodexAccount): boolean {
  const p = acc.payload ?? {};
  if (p.authMode === "apikey") return false;
  if (isCodexDisabled(acc) || p.deviceRestricted || p.tokenRevoked || acc.requiresReauth) return false;
  return Boolean(acc.hasCredentials);
}

function normalizeSort(raw: string): WakeupSortBy {
  return raw === "weekly" || raw === "email" ? raw : "hourly";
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
  useAppLocale();
  const env = useAppEnvironment();
  const pageSelectedIds = useAIStore((s) => s.selectedIds.codex ?? EMPTY_SELECTED_IDS);

  const [modelRaw, setModelRaw] = useTraceString(CODEXTraceKeys.codexWakeupModel);
  const [effortRaw, setEffortRaw] = useTraceString(CODEXTraceKeys.codexWakeupReasoningEffort);
  const [prompt, setPrompt] = useTraceString(CODEXTraceKeys.codexWakeupPrompt);
  const [sortRaw, setSortRaw] = useTraceString(CODEXTraceKeys.codexWakeupSortBy);

  const catalog = useCodexModelCatalog(open);
  const model = modelRaw.trim() || catalog.defaultModel || DEFAULT_CODEX_MODEL;
  const sortBy = normalizeSort(sortRaw);

  const activePreset = useMemo(
    () => catalog.models.find((p) => p.id === model) ?? catalog.models[0]!,
    [catalog.models, model],
  );
  const availableEfforts =
    activePreset.supportedEfforts.length > 0
      ? activePreset.supportedEfforts
      : (["low", "medium", "high", "xhigh", "max", "ultra"] as const);
  const effort = availableEfforts.includes(effortRaw) ? effortRaw : activePreset.defaultEffort || "medium";

  // @ephemeral-state: 弹窗内临时搜索词、CLI 探测结果与本次勾选集合
  const [accountSearch, setAccountSearch] = useState("");
  // @ephemeral-state: 本次一键唤醒目标账号 ID 集合
  const [selectedIds, setSelectedIds] = useState<readonly string[]>([]);
  const [cliStatus, setCliStatus] = useState<CodexCLIStatus | null>(null);
  const [checkingCli, setCheckingCli] = useState(false);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [running, setRunning] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [lastResult, setLastResult] = useState<CodexWakeupBatchResult | null>(null);

  const nowMs = Date.now();

  const probeCliStatus = useCallback(async () => {
    setCheckingCli(true);
    try {
      setCliStatus(await env.backend.call("codex.wakeupCliStatus", {}));
    } catch {
      setCliStatus({
        available: false,
        compatible: false,
        message: t("codex:cli.probeFailed"),
      });
    } finally {
      setCheckingCli(false);
    }
  }, [env.backend]);

  const handleCheckUpdate = useCallback(async () => {
    setCheckingUpdate(true);
    try {
      const next = await env.backend.call("codex.checkCliUpdate", {});
      setCliStatus(next);
      if (next.updateAvailable && next.latestVersion) {
        showMoteHaloToast(t("codex:cli.updateFoundToast", { version: next.latestVersion }));
      } else {
        showMoteHaloToast(t("codex:cli.upToDateToast", { version: next.version ? ` (v${next.version})` : "" }));
      }
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:cli.checkUpdateFailed"));
    } finally {
      setCheckingUpdate(false);
    }
  }, [env.backend]);

  const eligibleAccounts = useMemo(() => {
    const base = visibleAccounts.length > 0 ? visibleAccounts : accounts;
    const eligible = base.filter(isCodexWakeupEligible);
    return eligible.length > 0 ? eligible : accounts.filter(isCodexWakeupEligible);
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
      return (a.identity || a.displayName || a.id).toLowerCase().localeCompare((b.identity || b.displayName || b.id).toLowerCase());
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
    if (fromPage.length > 0) setSelectedIds(fromPage);
    else if (sortedAccounts.length === 1) setSelectedIds([sortedAccounts[0]!.id]);
    else setSelectedIds([]);
  }, [open]);

  const filteredAccounts = useMemo(() => {
    const q = accountSearch.trim().toLowerCase();
    if (!q) return sortedAccounts;
    return sortedAccounts.filter((a) =>
      [a.identity, a.displayName, a.payload?.accountName, a.payload?.planType, a.notes].filter(Boolean).join(" ").toLowerCase().includes(q),
    );
  }, [sortedAccounts, accountSearch]);

  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds]);
  const recordByAccountId = useMemo(() => {
    const map = new Map<string, CodexWakeupRecord>();
    for (const r of lastResult?.records ?? []) map.set(r.accountId, r);
    return map;
  }, [lastResult]);

  const cliInstalling = isCliInstallBusy(cliStatus);
  const cliUnavailable =
    !checkingCli && !cliInstalling && cliStatus !== null && !isCliReadyAndCompatible(cliStatus);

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
            if (isCliReadyAndCompatible(next)) showMoteHaloToast(t("codex:cli.alertReadyToast", { version: next.version ? ` (v${next.version})` : "" }));
            else if (next.installPhase === "failed" && next.installError) showMoteHaloToast(t("codex:wakeup.opFailed", { error: next.installError }));
          }
        })
        .catch(() => {});
    }, 600);
    return () => { active = false; clearInterval(timer); };
  }, [open, cliInstalling, env.backend]);

  const handleRunWakeup = async () => {
    if (cliUnavailable || cliInstalling) {
      showMoteHaloToast(t("codex:cli.needInstallToast"));
      return;
    }
    const orderedIds = sortedAccounts.map((a) => a.id).filter((id) => selectedSet.has(id));
    if (orderedIds.length === 0) {
      showMoteHaloToast(t("codex:wakeup.selectAtLeastOne"));
      return;
    }
    setRunning(true);
    setCancelling(false);
    setLastResult(null);
    try {
      const res = await env.backend.call("codex.wakeupAccounts", {
        accountIds: orderedIds,
        model,
        reasoningEffort: effort,
        prompt: prompt.trim() || undefined,
        refreshAfter: true,
      });
      setLastResult(res);
      await onCompleted();
      if (res.cancelled) showMoteHaloToast(t("codex:wakeup.cancelledToast", { ok: res.successCount, fail: res.failureCount }));
      else if (res.failureCount === 0) showMoteHaloToast(t("codex:wakeup.doneAllToast", { ok: res.successCount }));
      else showMoteHaloToast(t("codex:wakeup.donePartialToast", { ok: res.successCount, fail: res.failureCount }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:wakeup.wakeupFailed"));
    } finally {
      setRunning(false);
      setCancelling(false);
    }
  };

  const allFilteredSelected = filteredAccounts.length > 0 && filteredAccounts.every((a) => selectedSet.has(a.id));

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={() => { if (!running) onClose(); }}
      title={t("codex:wakeup.dialogTitle")}
      subtitle={t("codex:wakeup.dialogSubtitle")}
      size="md"
      maxWidth="min(725px, 94vw)"
      fixedHeight="640px"
      testId="codex-wakeup-dialog"
      footer={
        <div className="flex w-full items-center justify-between gap-3">
          {selectedIds.length >= 3 ? (
            <MoteHaloInlineFeedback
              message={t("codex:wakeup.batchWarnShort", { count: selectedIds.length })}
              tone="warning"
              testId="codex-wakeup-batch-warning"
              title={t("codex:wakeup.batchWarnFull", { count: selectedIds.length })}
            />
          ) : (
            <div className="flex min-h-8 min-w-0 flex-1 items-center">
              <span className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("codex:wakeup.selectedSummary", { selected: selectedIds.length, total: sortedAccounts.length })}
              </span>
            </div>
          )}
          <div className="flex shrink-0 items-center gap-2">
            {running ? (
              <MoteHaloButton
                variant="secondary"
                disabled={cancelling}
                icon={<Square size={12} />}
                data-testid="codex-wakeup-cancel-btn"
                onClick={() => { setCancelling(true); void env.backend.call("codex.cancelWakeup", {}).catch(() => {}); }}
              >
                {cancelling ? t("codex:wakeup.cancelling") : t("codex:wakeup.cancelBtn")}
              </MoteHaloButton>
            ) : (
              <MoteHaloButton variant="secondary" onClick={onClose}>{t("codex:wakeup.closeBtn")}</MoteHaloButton>
            )}
            <MoteHaloButton
              variant="primary"
              disabled={running || selectedIds.length === 0 || cliUnavailable || cliInstalling}
              data-testid="codex-wakeup-start-btn"
              icon={running ? <Loader2 size={13} className="animate-spin" /> : <Zap size={13} />}
              onClick={() => void handleRunWakeup()}
            >
              {running ? t("codex:wakeup.runningBtn") : t("codex:wakeup.startBtn", { count: selectedIds.length })}
            </MoteHaloButton>
          </div>
        </div>
      }
    >
      <div className="flex h-full min-h-0 flex-col gap-2.5 text-xs">
        <CodexCliBanner
          testIdPrefix="codex-wakeup"
          checkingCli={checkingCli}
          checkingUpdate={checkingUpdate}
          cliStatus={cliStatus}
          readyTitle={t("codex:wakeup.readyTitle")}
          readyHint={t("codex:wakeup.readyHint")}
          onProbeCli={() => void probeCliStatus()}
          onInstallCli={() => void env.backend.call("codex.installCli", {}).then(setCliStatus).catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("codex:cli.startInstallFailed")))}
          onCancelInstallCli={() => void env.backend.call("codex.cancelCliInstall", {}).then(setCliStatus).catch(() => {})}
          onCheckUpdate={() => void handleCheckUpdate()}
        />

        <CodexWakeupModelConfigBar
          models={catalog.models}
          loadingModels={catalog.loading}
          model={model}
          effort={effort}
          availableEfforts={availableEfforts}
          prompt={prompt}
          running={running}
          onRefreshModels={() => void catalog.refresh()}
          onSelectModel={(nextModel) => {
            setModelRaw(nextModel);
            const preset = catalog.models.find((p) => p.id === nextModel);
            if (preset && !preset.supportedEfforts.includes(effortRaw)) setEffortRaw(preset.defaultEffort || "medium");
          }}
          onSelectEffort={setEffortRaw}
          onChangePrompt={setPrompt}
        />

        {lastResult && (
          <div
            data-testid="codex-wakeup-summary"
            className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-[11px]"
            style={{
              backgroundColor: lastResult.failureCount === 0 ? "var(--motehalo-success-soft)" : "var(--motehalo-warning-soft)",
              border: "1px solid var(--motehalo-border)",
              color: "var(--motehalo-text-primary)",
            }}
          >
            <div className="flex items-center gap-1.5 font-medium">
              <span>{t("codex:wakeup.execDone")}</span>
              <MoteHaloBadge tone="accent">{t("codex:wakeup.officialCli")}</MoteHaloBadge>
              <MoteHaloBadge tone="neutral">{t("codex:wakeup.totalBadge", { count: lastResult.total })}</MoteHaloBadge>
              <MoteHaloBadge tone="success">{t("codex:wakeup.okBadge", { count: lastResult.successCount })}</MoteHaloBadge>
              {lastResult.failureCount > 0 && <MoteHaloBadge tone="danger">{t("codex:wakeup.failBadge", { count: lastResult.failureCount })}</MoteHaloBadge>}
              {lastResult.cancelled && <MoteHaloBadge tone="warning">{t("codex:wakeup.cancelledBadge")}</MoteHaloBadge>}
            </div>
            <span className="font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
              {(lastResult.durationMs / 1000).toFixed(1)}s · {lastResult.model}
            </span>
          </div>
        )}

        <CodexWakeupAccountSection
          accountSearch={accountSearch}
          sortBy={sortBy}
          running={running}
          filteredAccounts={filteredAccounts}
          selectedSet={selectedSet}
          fullQuotaIds={fullQuotaIds}
          allFilteredSelected={allFilteredSelected}
          privacyMode={privacyMode}
          nowMs={nowMs}
          recordByAccountId={recordByAccountId}
          onSearchChange={setAccountSearch}
          onSortChange={setSortRaw}
          onSelectFullQuota={() => setSelectedIds(fullQuotaIds)}
          onToggleSelectAll={() => {
            const visibleSet = new Set(filteredAccounts.map((a) => a.id));
            if (allFilteredSelected) setSelectedIds((prev) => prev.filter((id) => !visibleSet.has(id)));
            else setSelectedIds((prev) => Array.from(new Set([...prev, ...visibleSet])));
          }}
          onToggleAccount={(id) =>
            setSelectedIds((prev) => (prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id]))
          }
        />
      </div>
    </MoteHaloDialogFrame>
  );
};
