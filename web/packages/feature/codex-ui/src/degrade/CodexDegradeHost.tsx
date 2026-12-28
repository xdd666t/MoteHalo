import "../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ArrowUpCircle, CheckCircle2, Loader2, Maximize2, Minimize2, Minus, RefreshCw, ShieldCheck, X } from "lucide-react";
import { useAppEnvironment, useTraceBool, useTraceString } from "@motehalo/app-desktop-ipc";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloDialogTitle,
  MoteHaloSegmentedTabs,
  showMoteHaloToast,
  type SegmentedTabItem,
} from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { useAIStore, usePlatformSnapshot } from "@motehalo/ai-sdk";
import { isCliInstallBusy, isCliReadyAndCompatible } from "../cli/CodexCliBanner";
import { useCodexModelCatalog } from "../cli/useCodexModelCatalog";
import { isCodexWakeupEligible } from "../wakeup/CodexWakeupDialog";
import { CODEXTraceKeys } from "../generated/traceKeys";
import {
  isCodexDegradeRunning,
  normalizeCodexDegradeConcurrency,
  type CodexCLIStatus,
  type CodexDegradeBatch,
  type CodexPayload,
  type CodexQuota,
  type CodexSettings,
} from "../types";
import { findDegradeBenchmark } from "./engine/benchmarks";
import { CodexDegradeFloatingPill } from "./CodexDegradeFloatingPill";
import { CodexDegradeHistoryTab } from "./tabs/CodexDegradeHistoryTab";
import { CodexDegradeResultsTab } from "./tabs/CodexDegradeResultsTab";
import { CodexDegradeSetupTab, resolveDegradeSelection } from "./tabs/CodexDegradeSetupTab";
import {
  cancelDegradeBatch,
  ensureDegradePolling,
  minimizeDegradeDialog,
  receiveDegradeBatch,
  setDegradeAnimationPrompt,
  setDegradeCustomPrompt,
  setDegradeSelectedAccounts,
  setDegradeView,
  startDegradeBatch,
  syncActiveDegradeFromBackend,
  useCodexDegradeStore,
} from "./useCodexDegradeStore";

type HostTab = "setup" | "results" | "history";

const CodexDegradeHostHeader: React.FC<{
  readonly cliReady: boolean;
  readonly cliStatus: CodexCLIStatus | null;
  readonly checkingUpdate: boolean;
  readonly hostTabs: readonly SegmentedTabItem<HostTab>[];
  readonly view: HostTab;
  readonly setupDisabled: boolean;
  readonly hasActive: boolean;
  readonly expanded: boolean;
  readonly onInstallCli: () => void;
  readonly onCheckUpdate: () => void;
  readonly onTabChange: (next: HostTab) => void;
  readonly onToggleExpand: () => void;
  readonly onMinimize: () => void;
}> = ({
  cliReady,
  cliStatus,
  checkingUpdate,
  hostTabs,
  view,
  setupDisabled,
  hasActive,
  expanded,
  onInstallCli,
  onCheckUpdate,
  onTabChange,
  onToggleExpand,
  onMinimize,
}) => (
  <div
    className="flex shrink-0 items-center justify-between gap-2 px-4 py-2.5 sm:gap-3 sm:px-5"
    style={{ borderBottom: "1px solid var(--motehalo-border)" }}
  >
    <div className="flex min-w-0 flex-1 items-center gap-2">
      <span
        className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px]"
        style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
      >
        <ShieldCheck size={16} />
      </span>
      <div className="min-w-0">
        <div className="flex min-w-0 items-center gap-1.5">
          <MoteHaloDialogTitle asChild>
            <h2 className="shrink-0 whitespace-nowrap text-[14.5px] font-semibold leading-snug tracking-tight" style={{ color: "var(--motehalo-text-primary)" }}>
              {t("codex:degrade.host.title")}
            </h2>
          </MoteHaloDialogTitle>
          {cliReady && cliStatus?.updateAvailable && cliStatus.latestVersion ? (
            <button
              type="button"
              data-testid="codex-degrade-cli-ready"
              onClick={onInstallCli}
              className="motehalo-animate-fade inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-medium transition-opacity hover:opacity-85"
              style={{
                backgroundColor: "var(--motehalo-accent-soft)",
                color: "var(--motehalo-accent-text)",
                border: "1px solid var(--motehalo-accent-ring)",
              }}
            >
              <ArrowUpCircle size={10} />
              {t("codex:degrade.host.cliUpdateBadge", { version: cliStatus.latestVersion })}
            </button>
          ) : cliReady ? (
            <button
              type="button"
              data-testid="codex-degrade-cli-ready"
              disabled={checkingUpdate}
              onClick={onCheckUpdate}
              title={t("codex:degrade.host.cliCheckUpdateTitle")}
              className="motehalo-animate-fade group inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-medium transition-colors hover:brightness-95 disabled:opacity-60"
              style={{
                backgroundColor: "var(--motehalo-success-soft)",
                color: "var(--motehalo-success-text)",
              }}
            >
              {checkingUpdate ? (
                <Loader2 size={10} className="animate-spin" />
              ) : (
                <CheckCircle2 size={10} className="group-hover:hidden" />
              )}
              {!checkingUpdate && <RefreshCw size={10} className="hidden group-hover:inline" />}
              <span className="tabular-nums">
                {cliStatus?.version
                  ? t("codex:degrade.host.cliReadyBadge", { version: cliStatus.version })
                  : t("codex:degrade.host.cliReadyLabel")}
              </span>
            </button>
          ) : (
            <MoteHaloBadge tone="neutral">{t("codex:degrade.host.badge")}</MoteHaloBadge>
          )}
        </div>
        <p className="truncate text-[11px] leading-snug" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:degrade.host.subtitle")}
        </p>
      </div>
    </div>

    <div className="flex shrink-0 items-center justify-center">
      <MoteHaloSegmentedTabs
        variant="subtle"
        size="sm"
        className="flex-nowrap"
        items={hostTabs}
        value={view}
        onChange={(next) => {
          if (next === "setup" && setupDisabled) {
            showMoteHaloToast(t("codex:degrade.host.setupDisabledToast"));
            return;
          }
          onTabChange(next);
        }}
      />
    </div>

    <div className="flex shrink-0 items-center justify-end gap-1">
      {hasActive && (
        <button
          type="button"
          data-testid="codex-degrade-minimize-btn"
          aria-label={t("codex:degrade.host.minimizeAria")}
          title={t("codex:degrade.host.minimizeAria")}
          onClick={onMinimize}
          className="motehalo-focus-ring motehalo-animate-icon-pop inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-[8px] transition-[background-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface-subtle)] active:scale-90"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <Minus size={15} />
        </button>
      )}
      <button
        type="button"
        data-testid="codex-degrade-expand-btn"
        aria-label={expanded ? t("codex:degrade.host.restoreAria") : t("codex:degrade.host.expandAria")}
        title={expanded ? t("codex:degrade.host.restoreAria") : t("codex:degrade.host.expandAria")}
        aria-pressed={expanded}
        onClick={onToggleExpand}
        className="motehalo-focus-ring inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-[8px] transition-[background-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface-subtle)] active:scale-90"
        style={{ color: "var(--motehalo-text-secondary)" }}
      >
        <span key={expanded ? "restore" : "expand"} className="motehalo-animate-icon-pop inline-flex">
          {expanded ? <Minimize2 size={14} /> : <Maximize2 size={14} />}
        </span>
      </button>
      <button
        type="button"
        data-testid="codex-degrade-close-btn"
        aria-label={t("codex:degrade.host.closeAria")}
        title={hasActive ? t("codex:degrade.host.closeKeepPill") : t("codex:degrade.host.closePlain")}
        onClick={onMinimize}
        className="motehalo-focus-ring inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-[8px] transition-[background-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface-subtle)] active:scale-90"
        style={{ color: "var(--motehalo-text-secondary)" }}
      >
        <X size={16} />
      </button>
    </div>
  </div>
);

export const CodexDegradeHost: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const snapshot = usePlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>("codex");
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const visible = useCodexDegradeStore((s) => s.visible);
  const view = useCodexDegradeStore((s) => s.view);
  const active = useCodexDegradeStore((s) => s.active);
  const inspectBatch = useCodexDegradeStore((s) => s.inspectBatch);
  const selectedIds = useCodexDegradeStore((s) => s.selectedAccountIds);
  const customPrompt = useCodexDegradeStore((s) => s.customPrompt);
  const animationPrompt = useCodexDegradeStore((s) => s.animationPrompt);
  const starting = useCodexDegradeStore((s) => s.starting);

  const [benchmarkIdRaw, setBenchmarkIdRaw] = useTraceString(CODEXTraceKeys.codexDegradeBenchmarkId);
  const [modelRaw, setModelRaw] = useTraceString(CODEXTraceKeys.codexDegradeModel);
  const [effortRaw, setEffortRaw] = useTraceString(CODEXTraceKeys.codexDegradeReasoningEffort);
  const [concurrencyRaw, setConcurrencyRaw] = useTraceString(CODEXTraceKeys.codexDegradeConcurrency);
  const [refreshAfter, setRefreshAfter] = useTraceBool(CODEXTraceKeys.codexDegradeRefreshAfter);
  const [dialogExpanded, setDialogExpanded] = useTraceBool(CODEXTraceKeys.codexDegradeDialogExpanded);

  const [cliStatus, setCliStatus] = useState<CodexCLIStatus | null>(null);
  const [checkingCli, setCheckingCli] = useState(false);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const catalog = useCodexModelCatalog(visible);

  const accounts = snapshot?.accounts ?? [];
  const privacyMode = snapshot?.globalSettings.privacyMode ?? false;

  const probeCliStatus = useCallback(async () => {
    setCheckingCli(true);
    try {
      const res = await env.backend.call("codex.wakeupCliStatus", {});
      setCliStatus(res);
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

  // 启动时恢复活动批次并静默清理超期记录
  useEffect(() => {
    void syncActiveDegradeFromBackend(env.backend);
    void env.backend.call("codex.degradeCleanupExpired", {}).catch(() => {});
  }, [env.backend]);

  // 有运行中批次时以 800ms 轻量单飞轮询同步（切页或收起为左下角浮窗后同样保持同步）
  useEffect(() => {
    return ensureDegradePolling(env.backend, (finished) => {
      if (finished.refreshAfter) {
        void loadPlatform("codex");
      }
    });
  }, [env.backend, active?.id, active?.status, loadPlatform]);

  // 弹窗打开时刷新 CLI 状态并在未勾选时自动选中单账号
  useEffect(() => {
    if (!visible) return;
    void probeCliStatus();
    if (selectedIds.length === 0) {
      const eligible = accounts.filter(isCodexWakeupEligible);
      if (eligible.length === 1) {
        setDegradeSelectedAccounts([eligible[0]!.id]);
      }
    }
  }, [visible, probeCliStatus]);

  const cliInstalling = isCliInstallBusy(cliStatus);
  useEffect(() => {
    if (!visible || !cliInstalling) return;
    let alive = true;
    const timer = setInterval(() => {
      void env.backend
        .call("codex.wakeupCliStatus", {})
        .then((next) => {
          if (!alive) return;
          setCliStatus(next);
          if (!isCliInstallBusy(next) && isCliReadyAndCompatible(next)) {
            showMoteHaloToast(t("codex:cli.alertReadyToast", { version: next.version ? ` (v${next.version})` : "" }));
          }
        })
        .catch(() => {});
    }, 600);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, [visible, cliInstalling, env.backend]);

  const handleInstallCli = async () => {
    try {
      const next = await env.backend.call("codex.installCli", {});
      setCliStatus(next);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:cli.startInstallOnlyFailed"));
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

  const activeBenchmark = findDegradeBenchmark(benchmarkIdRaw);
  const effectivePrompt = useMemo(() => {
    if (!activeBenchmark) return customPrompt.trim();
    if (activeBenchmark.id === "custom") return customPrompt.trim();
    if (activeBenchmark.id === "animation") return animationPrompt.trim() || activeBenchmark.prompt;
    return activeBenchmark.prompt;
  }, [activeBenchmark, customPrompt, animationPrompt]);

  const activeRunning = isCodexDegradeRunning(active);
  const setupDisabled = starting || activeRunning;
  const cliUnavailable = !checkingCli && !cliInstalling && cliStatus !== null && !isCliReadyAndCompatible(cliStatus);

  const handleStart = async () => {
    if (cliUnavailable || cliInstalling) {
      showMoteHaloToast(t("codex:cli.needInstallToast"));
      return;
    }
    if (selectedIds.length === 0) {
      showMoteHaloToast(t("codex:degrade.host.selectAtLeastOne"));
      return;
    }
    const benchId = activeBenchmark?.id ?? "animation";
    if (benchId !== "modeltrace" && !effectivePrompt) {
      showMoteHaloToast(t("codex:degrade.host.promptRequired"));
      return;
    }
    const { model, effort } = resolveDegradeSelection(catalog.models, modelRaw, effortRaw, catalog.defaultModel);
    try {
      await startDegradeBatch(env.backend, {
        accountIds: selectedIds,
        benchmarkId: benchId,
        prompt: benchId === "modeltrace" ? undefined : effectivePrompt,
        model,
        reasoningEffort: effort,
        concurrency: normalizeCodexDegradeConcurrency(concurrencyRaw),
        refreshAfter,
      });
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.host.startFailed"));
    }
  };

  const displayBatch = view === "results" ? (inspectBatch ?? active) : null;
  const isHistoryView = view === "results" && Boolean(inspectBatch);
  const activeTabValue: HostTab = isHistoryView ? "history" : view;
  const cliReady = !checkingCli && !cliInstalling && isCliReadyAndCompatible(cliStatus);
  const concurrencyVal = normalizeCodexDegradeConcurrency(concurrencyRaw);
  const plannedCalls =
    selectedIds.length * ((activeBenchmark?.id ?? "animation") === "modeltrace" ? 3 : 1);

  const hostTabs: SegmentedTabItem<HostTab>[] = [
    { id: "setup", label: t("codex:degrade.host.tabSetup"), testId: "codex-degrade-tab-setup" },
  ];
  if (active) {
    hostTabs.push({
      id: "results",
      label: t("codex:degrade.host.tabResults"),
      icon: activeRunning ? <Loader2 size={11} className="animate-spin" /> : undefined,
      count: active.items.length > 0 ? active.items.length : undefined,
      testId: "codex-degrade-tab-results",
    });
  }
  hostTabs.push({ id: "history", label: t("codex:degrade.host.tabHistory"), testId: "codex-degrade-tab-history" });

  const customHeader = (
    <CodexDegradeHostHeader
      cliReady={cliReady}
      cliStatus={cliStatus}
      checkingUpdate={checkingUpdate}
      hostTabs={hostTabs}
      view={activeTabValue}
      setupDisabled={setupDisabled}
      hasActive={Boolean(active)}
      expanded={dialogExpanded}
      onInstallCli={() => void handleInstallCli()}
      onCheckUpdate={() => void handleCheckUpdate()}
      onTabChange={setDegradeView}
      onToggleExpand={() => setDialogExpanded(!dialogExpanded)}
      onMinimize={minimizeDegradeDialog}
    />
  );

  const footerNode =
    view === "setup" ? (
      <div key="setup-footer" className="motehalo-animate-fade flex w-full items-center justify-between gap-2">
        <span className="truncate text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {selectedIds.length > 0
            ? t("codex:degrade.host.footerSummary", {
                count: selectedIds.length,
                calls: plannedCalls,
                concurrency: concurrencyVal,
              })
            : t("codex:degrade.host.footerEmpty")}
        </span>
        <div className="flex shrink-0 items-center gap-2">
          <MoteHaloButton
            variant="primary"
            disabled={setupDisabled || selectedIds.length === 0 || cliUnavailable || cliInstalling}
            data-testid="codex-degrade-start-btn"
            icon={starting ? <Loader2 size={13} className="animate-spin" /> : <ShieldCheck size={13} />}
            onClick={() => void handleStart()}
          >
            {starting ? t("codex:degrade.host.startingBtn") : t("codex:degrade.host.startBtn", { count: selectedIds.length })}
          </MoteHaloButton>
        </div>
      </div>
    ) : undefined;

  return (
    <>
      <MoteHaloDialogFrame
        open={visible}
        onClose={minimizeDegradeDialog}
        title={t("codex:degrade.host.title")}
        customHeader={customHeader}
        customHeaderHasRadixTitle
        size="xl"
        tier="modal"
        maxWidth={dialogExpanded ? "calc(100vw - 32px)" : "min(1040px, 90vw)"}
        fixedHeight={dialogExpanded ? "calc(100vh - 32px)" : "min(680px, 86vh)"}
        surfaceClassName="motehalo-dialog-resizable"
        surfaceStyle={{ maxHeight: dialogExpanded ? "calc(100vh - 32px)" : "86vh" }}
        scrollable={false}
        bodyClassName="flex min-h-0 flex-1 flex-col overflow-hidden px-4 py-3"
        testId="codex-degrade-dialog"
        footer={footerNode}
      >
        {view === "setup" && (
          <div key="setup" className="motehalo-animate-stage flex h-full min-h-0 flex-1 flex-col">
            <CodexDegradeSetupTab
              accounts={accounts}
              visibleAccounts={accounts}
              privacyMode={privacyMode}
              selectedIds={selectedIds}
              customPrompt={customPrompt}
              animationPrompt={animationPrompt}
              starting={setupDisabled}
              checkingCli={checkingCli}
              checkingUpdate={checkingUpdate}
              cliStatus={cliStatus}
              models={catalog.models}
              defaultModel={catalog.defaultModel}
              loadingModels={catalog.loading}
              onRefreshModels={() => void catalog.refresh()}
              onChangeSelectedIds={setDegradeSelectedAccounts}
              onChangeCustomPrompt={setDegradeCustomPrompt}
              onChangeAnimationPrompt={setDegradeAnimationPrompt}
              onStart={() => void handleStart()}
              onProbeCli={() => void probeCliStatus()}
              onInstallCli={() => void handleInstallCli()}
              onCancelInstallCli={() => void handleCancelInstallCli()}
              onCheckCliUpdate={() => void handleCheckUpdate()}
            />
          </div>
        )}

        {view === "results" && displayBatch && (
          <div
            key={isHistoryView ? `history-${displayBatch.id}` : "results"}
            className="motehalo-animate-stage flex h-full min-h-0 flex-1 flex-col"
          >
            <CodexDegradeResultsTab
              batch={displayBatch}
              isHistoryView={isHistoryView}
              privacyMode={privacyMode}
              onCancel={() => {
                void cancelDegradeBatch(env.backend, displayBatch.id).catch((err) => {
                  showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.host.cancelFailed"));
                });
              }}
              onBackToHistory={() => setDegradeView("history")}
            />
          </div>
        )}

        {view === "history" && (
          <div key="history" className="motehalo-animate-stage flex h-full min-h-0 flex-1 flex-col">
            <CodexDegradeHistoryTab
              activeRunning={activeRunning}
              onPatchReusePrefs={(b: CodexDegradeBatch) => {
                setBenchmarkIdRaw(b.benchmarkId);
                setModelRaw(b.model);
                setEffortRaw(b.effort);
                setConcurrencyRaw(String(b.concurrency));
                setRefreshAfter(Boolean(b.refreshAfter));
                receiveDegradeBatch(b);
              }}
            />
          </div>
        )}
      </MoteHaloDialogFrame>

      <CodexDegradeFloatingPill />
    </>
  );
};
