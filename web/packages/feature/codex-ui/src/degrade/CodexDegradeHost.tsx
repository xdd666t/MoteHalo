import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Loader2, Minus, ShieldCheck, X } from "lucide-react";
import { useAppEnvironment, useTraceBool, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, showMoteHaloToast } from "@motehalo/core-design-system";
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
  dismissDegradeBatch,
  ensureDegradePolling,
  minimizeDegradeDialog,
  receiveDegradeBatch,
  setDegradeCustomPrompt,
  setDegradeSelectedAccounts,
  setDegradeView,
  startDegradeBatch,
  syncActiveDegradeFromBackend,
  useCodexDegradeStore,
} from "./useCodexDegradeStore";

export const CodexDegradeHost: React.FC = () => {
  const env = useAppEnvironment();
  const snapshot = usePlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>("codex");
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const visible = useCodexDegradeStore((s) => s.visible);
  const view = useCodexDegradeStore((s) => s.view);
  const active = useCodexDegradeStore((s) => s.active);
  const inspectBatch = useCodexDegradeStore((s) => s.inspectBatch);
  const selectedIds = useCodexDegradeStore((s) => s.selectedAccountIds);
  const customPrompt = useCodexDegradeStore((s) => s.customPrompt);
  const starting = useCodexDegradeStore((s) => s.starting);

  const [benchmarkIdRaw, setBenchmarkIdRaw] = useTraceString(CODEXTraceKeys.codexDegradeBenchmarkId);
  const [modelRaw, setModelRaw] = useTraceString(CODEXTraceKeys.codexDegradeModel);
  const [effortRaw, setEffortRaw] = useTraceString(CODEXTraceKeys.codexDegradeReasoningEffort);
  const [concurrencyRaw, setConcurrencyRaw] = useTraceString(CODEXTraceKeys.codexDegradeConcurrency);
  const [refreshAfter, setRefreshAfter] = useTraceBool(CODEXTraceKeys.codexDegradeRefreshAfter);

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
        message: "探测本机官方 Codex CLI 失败，请重试",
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
        showMoteHaloToast(`发现新版本官方 Codex CLI v${next.latestVersion}，可点击升级`);
      } else {
        showMoteHaloToast(`已是最新官方 Codex CLI${next.version ? `（v${next.version}）` : ""}`);
      }
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "检查 Codex CLI 更新失败");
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
            showMoteHaloToast(`官方 Codex CLI 已就绪${next.version ? `（v${next.version}）` : ""}`);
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
      showMoteHaloToast(err instanceof Error ? err.message : "启动 Codex CLI 安装失败");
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
    if (activeBenchmark.id === "animation" && customPrompt.trim()) return customPrompt.trim();
    return activeBenchmark.prompt;
  }, [activeBenchmark, customPrompt]);

  const activeRunning = isCodexDegradeRunning(active);
  const setupDisabled = starting || activeRunning;
  const cliUnavailable = !checkingCli && !cliInstalling && cliStatus !== null && !isCliReadyAndCompatible(cliStatus);

  const handleStart = async () => {
    if (cliUnavailable || cliInstalling) {
      showMoteHaloToast("请先完成本机官方 Codex CLI 安装或升级");
      return;
    }
    if (selectedIds.length === 0) {
      showMoteHaloToast("请至少选择一个待测 Codex OAuth 账号");
      return;
    }
    const benchId = activeBenchmark?.id ?? "animation";
    if (benchId !== "modeltrace" && !effectivePrompt) {
      showMoteHaloToast("检测提示词不能为空");
      return;
    }
    const { model, effort } = resolveDegradeSelection(catalog.models, modelRaw, effortRaw);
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
      showMoteHaloToast(err instanceof Error ? err.message : "启动降智检测失败");
    }
  };

  const displayBatch = view === "results" ? (inspectBatch ?? active) : null;
  const isShowingActive = Boolean(displayBatch && active && displayBatch.id === active.id);

  const customHeader = (
    <div
      className="grid shrink-0 grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3 px-5 py-3"
      style={{ borderBottom: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <span
          className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px]"
          style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}
        >
          <ShieldCheck size={16} />
        </span>
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            <h2 className="truncate text-[14.5px] font-semibold tracking-tight" style={{ color: "var(--motehalo-text-primary)" }}>
              Codex 降智检测
            </h2>
            <MoteHaloBadge tone="success">CLI 沙盒</MoteHaloBadge>
          </div>
          <p className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            融合 Magpie 指纹与 Cockpit 视觉/逻辑基准
          </p>
        </div>
      </div>

      {/* 中央分段 Tab：新建检测 / 当前结果 / 检测记录 */}
      <div
        role="tablist"
        aria-label="Codex 降智检测视图"
        className="inline-flex h-8 shrink-0 items-center gap-0.5 rounded-[9px] p-0.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <button
          type="button"
          role="tab"
          aria-selected={view === "setup"}
          disabled={setupDisabled}
          data-testid="codex-degrade-tab-setup"
          onClick={() => setDegradeView("setup")}
          className="inline-flex h-[26px] cursor-pointer items-center rounded-[7px] px-2.5 text-[11.5px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-45"
          style={{
            backgroundColor: view === "setup" ? "var(--motehalo-surface)" : "transparent",
            color: view === "setup" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
            boxShadow: view === "setup" ? "var(--motehalo-shadow-pill)" : undefined,
          }}
        >
          新建检测
        </button>

        {active && (
          <button
            type="button"
            role="tab"
            aria-selected={view === "results"}
            data-testid="codex-degrade-tab-results"
            onClick={() => setDegradeView("results")}
            className="inline-flex h-[26px] cursor-pointer items-center gap-1.5 rounded-[7px] px-2.5 text-[11.5px] font-medium transition-colors"
            style={{
              backgroundColor: view === "results" ? "var(--motehalo-surface)" : "transparent",
              color: view === "results" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
              boxShadow: view === "results" ? "var(--motehalo-shadow-pill)" : undefined,
            }}
          >
            {activeRunning && <Loader2 size={11} className="animate-spin" />}
            <span>{inspectBatch ? "历史查看" : "当前结果"}</span>
          </button>
        )}

        <button
          type="button"
          role="tab"
          aria-selected={view === "history"}
          data-testid="codex-degrade-tab-history"
          onClick={() => setDegradeView("history")}
          className="inline-flex h-[26px] cursor-pointer items-center rounded-[7px] px-2.5 text-[11.5px] font-medium transition-colors"
          style={{
            backgroundColor: view === "history" ? "var(--motehalo-surface)" : "transparent",
            color: view === "history" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
            boxShadow: view === "history" ? "var(--motehalo-shadow-pill)" : undefined,
          }}
        >
          检测记录
        </button>
      </div>

      {/* 右侧操作：最小化（收起为左下角浮窗）与关闭（同样优雅收起） */}
      <div className="flex shrink-0 items-center justify-end gap-1">
        <button
          type="button"
          data-testid="codex-degrade-minimize-btn"
          aria-label="最小化到左下角浮窗"
          title="最小化到左下角浮窗"
          onClick={minimizeDegradeDialog}
          className="motehalo-focus-ring inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <Minus size={15} />
        </button>
        <button
          type="button"
          data-testid="codex-degrade-close-btn"
          aria-label="关闭降智检测弹窗"
          title={active ? "关闭弹窗并保留左下角浮窗" : "关闭弹窗"}
          onClick={minimizeDegradeDialog}
          className="motehalo-focus-ring inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <X size={16} />
        </button>
      </div>
    </div>
  );

  const footerNode =
    view === "setup" ? (
      <div className="flex w-full items-center justify-between gap-2">
        <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          已选 {selectedIds.length} 个 OAuth 账号 · app-server 只读沙盒 · 实时流式反馈
        </span>
        <div className="flex items-center gap-2">
          <MoteHaloButton variant="secondary" onClick={minimizeDegradeDialog}>
            关闭
          </MoteHaloButton>
          <MoteHaloButton
            variant="primary"
            disabled={setupDisabled || selectedIds.length === 0 || cliUnavailable || cliInstalling}
            data-testid="codex-degrade-start-btn"
            icon={starting ? <Loader2 size={13} className="animate-spin" /> : <ShieldCheck size={13} />}
            onClick={() => void handleStart()}
          >
            {starting ? "启动中..." : `开始检测 (${selectedIds.length})`}
          </MoteHaloButton>
        </div>
      </div>
    ) : undefined;

  return (
    <>
      <MoteHaloDialogFrame
        open={visible}
        onClose={minimizeDegradeDialog}
        title="Codex 降智检测"
        customHeader={customHeader}
        size="xl"
        tier="modal"
        maxWidth="min(980px, 94vw)"
        fixedHeight="min(680px, 86vh)"
        scrollable={false}
        bodyClassName="flex min-h-0 flex-1 flex-col overflow-hidden px-5 py-4"
        testId="codex-degrade-dialog"
        footer={footerNode}
      >
        {view === "setup" && (
          <CodexDegradeSetupTab
            accounts={accounts}
            visibleAccounts={accounts}
            privacyMode={privacyMode}
            selectedIds={selectedIds}
            customPrompt={customPrompt}
            starting={setupDisabled}
            checkingCli={checkingCli}
            checkingUpdate={checkingUpdate}
            cliStatus={cliStatus}
            models={catalog.models}
            loadingModels={catalog.loading}
            onRefreshModels={() => void catalog.refresh()}
            onChangeSelectedIds={setDegradeSelectedAccounts}
            onChangeCustomPrompt={setDegradeCustomPrompt}
            onProbeCli={() => void probeCliStatus()}
            onInstallCli={() => void handleInstallCli()}
            onCancelInstallCli={() => void handleCancelInstallCli()}
            onCheckCliUpdate={() => void handleCheckUpdate()}
          />
        )}

        {view === "results" && displayBatch && (
          <CodexDegradeResultsTab
            batch={displayBatch}
            isActiveBatch={isShowingActive}
            privacyMode={privacyMode}
            onCancel={() => {
              void cancelDegradeBatch(env.backend, displayBatch.id).catch((err) => {
                showMoteHaloToast(err instanceof Error ? err.message : "终止失败");
              });
            }}
            onNewTest={() => setDegradeView("setup")}
            onDismissActive={() => {
              void dismissDegradeBatch(env.backend, displayBatch.id).catch((err) => {
                showMoteHaloToast(err instanceof Error ? err.message : "收起失败");
              });
            }}
          />
        )}

        {view === "history" && (
          <CodexDegradeHistoryTab
            onPatchReusePrefs={(b: CodexDegradeBatch) => {
              setBenchmarkIdRaw(b.benchmarkId);
              setModelRaw(b.model);
              setEffortRaw(b.effort);
              setConcurrencyRaw(String(b.concurrency));
              setRefreshAfter(Boolean(b.refreshAfter));
              receiveDegradeBatch(b);
            }}
          />
        )}
      </MoteHaloDialogFrame>

      <CodexDegradeFloatingPill />
    </>
  );
};
