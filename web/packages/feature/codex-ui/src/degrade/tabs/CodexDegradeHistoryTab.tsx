import "../../locales/zh-CN";
import React, { useCallback, useEffect, useState } from "react";
import { FolderOpen, Loader2, RefreshCw, RotateCcw, Trash2 } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloConfirmDialog,
  MoteHaloIconButton,
  MoteHaloInput,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import { formatLocaleDateTime, t, useAppLocale } from "@motehalo/core-i18n";
import type { CodexDegradeBatch, CodexDegradeBatchSummary } from "../../types";
import { findDegradeBenchmark } from "../engine/benchmarks";
import {
  clearAllDegradeLocalState,
  clearDegradeDeletedBatch,
  reuseDegradeBatchConfig,
  showDegradeHistoryBatch,
} from "../useCodexDegradeStore";

function statusMeta(status: CodexDegradeBatchSummary["status"]): {
  label: string;
  tone: "neutral" | "accent" | "success" | "danger" | "warning";
} {
  switch (status) {
    case "running":
      return { label: t("codex:degrade.history.stRunning"), tone: "accent" };
    case "cancelling":
      return { label: t("codex:degrade.history.stCancelling"), tone: "warning" };
    case "completed":
      return { label: t("codex:degrade.history.stCompleted"), tone: "success" };
    case "cancelled":
      return { label: t("codex:degrade.history.stCancelled"), tone: "warning" };
    case "interrupted":
      return { label: t("codex:degrade.history.stInterrupted"), tone: "danger" };
  }
}

export interface CodexDegradeHistoryTabProps {
  readonly onPatchReusePrefs: (batch: CodexDegradeBatch) => void;
}

export const CodexDegradeHistoryTab: React.FC<CodexDegradeHistoryTabProps> = ({
  onPatchReusePrefs,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const [items, setItems] = useState<readonly CodexDegradeBatchSummary[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [retentionDays, setRetentionDays] = useState(7);
  const [retentionInput, setRetentionInput] = useState("7");
  const [savingRetention, setSavingRetention] = useState(false);
  const [clearConfirmOpen, setClearConfirmOpen] = useState(false);

  const loadHistory = useCallback(
    async (offset: number) => {
      setLoading(true);
      try {
        const res = await env.backend.call("codex.degradeHistory", { offset, limit: 20 });
        setItems((prev) =>
          offset === 0
            ? res.items
            : [...prev, ...res.items.filter((x) => !prev.some((p) => p.id === x.id))],
        );
        setHasMore(res.hasMore);
      } catch (err) {
        showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.loadFailed"));
      } finally {
        setLoading(false);
      }
    },
    [env.backend],
  );

  useEffect(() => {
    void loadHistory(0);
    void env.backend
      .call("codex.degradeRetentionGet", {})
      .then((res) => {
        setRetentionDays(res.days);
        setRetentionInput(String(res.days));
      })
      .catch(() => {});
  }, [env.backend, loadHistory]);

  const handleSaveRetention = async () => {
    const days = Number(retentionInput);
    if (!Number.isInteger(days) || days < 1 || days > 3650) {
      showMoteHaloToast(t("codex:degrade.history.retentionInvalid"));
      return;
    }
    setSavingRetention(true);
    try {
      const res = await env.backend.call("codex.degradeRetentionSet", { days });
      setRetentionDays(res.days);
      setRetentionInput(String(res.days));
      await env.backend.call("codex.degradeCleanupExpired", {});
      await loadHistory(0);
      showMoteHaloToast(t("codex:degrade.history.retentionSaved", { days: res.days }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.retentionSaveFailed"));
    } finally {
      setSavingRetention(false);
    }
  };

  const handleOpenBatch = async (id: string) => {
    setBusyId(id);
    try {
      const batch = await env.backend.call("codex.degradeGetBatch", { batchId: id });
      showDegradeHistoryBatch(batch);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.getBatchFailed"));
    } finally {
      setBusyId(null);
    }
  };

  const handleReuseBatch = async (id: string) => {
    setBusyId(id);
    try {
      const batch = await env.backend.call("codex.degradeGetBatch", { batchId: id });
      onPatchReusePrefs(batch);
      reuseDegradeBatchConfig(batch);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.getConfigFailed"));
    } finally {
      setBusyId(null);
    }
  };

  const handleDeleteBatch = async (id: string) => {
    setBusyId(id);
    try {
      await env.backend.call("codex.degradeDelete", { batchId: id });
      clearDegradeDeletedBatch(id);
      setItems((prev) => prev.filter((it) => it.id !== id));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.deleteFailed"));
    } finally {
      setBusyId(null);
    }
  };

  const handleClearAll = async () => {
    setSavingRetention(true);
    try {
      await env.backend.call("codex.degradeClearAll", {});
      clearAllDegradeLocalState();
      setClearConfirmOpen(false);
      await loadHistory(0);
      showMoteHaloToast(t("codex:degrade.history.clearedToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.clearFailed"));
    } finally {
      setSavingRetention(false);
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 text-xs">
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[11px] px-3.5 py-2.5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex flex-col gap-0.5">
          <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codex:degrade.history.title")}
          </span>
          <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:degrade.history.subtitle")}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <div className="w-[72px]">
            <MoteHaloInput
              type="number"
              min={1}
              max={3650}
              value={retentionInput}
              disabled={savingRetention}
              onChange={(e) => setRetentionInput(e.target.value)}
              aria-label={t("codex:degrade.history.daysAria")}
            />
          </div>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codex:degrade.history.daysUnit")}
          </span>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={savingRetention || retentionInput === String(retentionDays)}
            onClick={() => void handleSaveRetention()}
          >
            {t("codex:degrade.history.save")}
          </MoteHaloButton>
          <MoteHaloIconButton
            size="sm"
            title={t("codex:degrade.history.refreshTitle")}
            aria-label={t("codex:degrade.history.refreshAria")}
            disabled={loading}
            onClick={() => void loadHistory(0)}
          >
            <RefreshCw size={12} className={loading ? "animate-spin" : ""} />
          </MoteHaloIconButton>
          <MoteHaloButton
            size="sm"
            variant="danger"
            disabled={loading || savingRetention || items.length === 0}
            onClick={() => setClearConfirmOpen(true)}
          >
            {t("codex:degrade.history.clearAll")}
          </MoteHaloButton>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto pr-0.5">
        {loading && items.length === 0 ? (
          <div className="flex items-center justify-center py-12 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <Loader2 size={14} className="mr-1.5 animate-spin" />
            {t("codex:degrade.history.loading")}
          </div>
        ) : items.length === 0 ? (
          <div
            className="rounded-[11px] py-12 text-center text-[11px]"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            {t("codex:degrade.history.empty")}
          </div>
        ) : (
          items.map((sum) => {
            const bench = findDegradeBenchmark(sum.benchmarkId);
            const st = statusMeta(sum.status);
            const busy = busyId === sum.id;
            const running = sum.status === "running" || sum.status === "cancelling";
            return (
              <div
                key={sum.id}
                data-testid={`codex-degrade-history-${sum.id}`}
                className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2.5"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  border: "1px solid var(--motehalo-border)",
                }}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="truncate font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                      {bench?.title ?? sum.benchmarkId}
                    </span>
                    <MoteHaloBadge tone="neutral">{sum.model}</MoteHaloBadge>
                    <MoteHaloBadge tone="neutral">{sum.effort}</MoteHaloBadge>
                    <MoteHaloBadge tone={st.tone}>{st.label}</MoteHaloBadge>
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-2 font-mono text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    <span>{formatLocaleDateTime(sum.createdAt)}</span>
                    <span>
                      {t("codex:degrade.history.progress", { done: sum.completed, total: sum.total })}
                      {sum.failed > 0 ? t("codex:degrade.history.failedSuffix", { count: sum.failed }) : ""}
                    </span>
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  <MoteHaloButton
                    size="sm"
                    variant="secondary"
                    disabled={busy}
                    icon={<FolderOpen size={11} />}
                    onClick={() => void handleOpenBatch(sum.id)}
                  >
                    {t("codex:degrade.history.view")}
                  </MoteHaloButton>
                  <MoteHaloButton
                    size="sm"
                    variant="secondary"
                    disabled={busy || running}
                    icon={<RotateCcw size={11} />}
                    onClick={() => void handleReuseBatch(sum.id)}
                  >
                    {t("codex:degrade.history.reuse")}
                  </MoteHaloButton>
                  <MoteHaloIconButton
                    size="sm"
                    variant="danger"
                    title={t("codex:degrade.history.deleteTitle")}
                    aria-label={t("codex:degrade.history.deleteAria")}
                    disabled={busy || running}
                    onClick={() => void handleDeleteBatch(sum.id)}
                  >
                    <Trash2 size={12} />
                  </MoteHaloIconButton>
                </div>
              </div>
            );
          })
        )}

        {hasMore && (
          <div className="flex justify-center pt-1">
            <MoteHaloButton size="sm" variant="secondary" disabled={loading} onClick={() => void loadHistory(items.length)}>
              {t("codex:degrade.history.loadMore")}
            </MoteHaloButton>
          </div>
        )}
      </div>

      <MoteHaloConfirmDialog
        open={clearConfirmOpen}
        title={t("codex:degrade.history.confirmClearTitle")}
        description={t("codex:degrade.history.confirmClearDesc")}
        confirmLabel={t("codex:degrade.history.clearAll")}
        danger
        busy={savingRetention}
        onCancel={() => setClearConfirmOpen(false)}
        onConfirm={() => void handleClearAll()}
      />
    </div>
  );
};
