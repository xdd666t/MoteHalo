import "../../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { FolderOpen, Loader2, RefreshCw, RotateCcw, Search, Trash2, X } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloConfirmDialog,
  MoteHaloIconButton,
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
      return { label: t("codex:degrade.history.stInterrupted"), tone: "warning" };
  }
}

export interface CodexDegradeHistoryTabProps {
  readonly activeRunning: boolean;
  readonly onPatchReusePrefs: (batch: CodexDegradeBatch) => void;
}

export const CodexDegradeHistoryTab: React.FC<CodexDegradeHistoryTabProps> = ({
  activeRunning,
  onPatchReusePrefs,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const [items, setItems] = useState<readonly CodexDegradeBatchSummary[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busyState, setBusyState] = useState<{ id: string; action: "view" | "reuse" | "delete" } | null>(null);
  const [retentionDays, setRetentionDays] = useState(7);
  const [retentionInput, setRetentionInput] = useState("7");
  const [savingRetention, setSavingRetention] = useState(false);
  const [clearConfirmOpen, setClearConfirmOpen] = useState(false);
  // @ephemeral-state: 历史记录弹窗内临时筛选词
  const [searchQuery, setSearchQuery] = useState("");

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
    setBusyState({ id, action: "view" });
    try {
      const batch = await env.backend.call("codex.degradeGetBatch", { batchId: id });
      showDegradeHistoryBatch(batch);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.getBatchFailed"));
    } finally {
      setBusyState(null);
    }
  };

  const handleReuseBatch = async (id: string) => {
    if (activeRunning) {
      showMoteHaloToast(t("codex:degrade.history.reuseBlockedTitle"));
      return;
    }
    setBusyState({ id, action: "reuse" });
    try {
      const batch = await env.backend.call("codex.degradeGetBatch", { batchId: id });
      if (reuseDegradeBatchConfig(batch)) {
        onPatchReusePrefs(batch);
      }
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.getConfigFailed"));
    } finally {
      setBusyState(null);
    }
  };

  const handleDeleteBatch = async (id: string) => {
    setBusyState({ id, action: "delete" });
    try {
      await env.backend.call("codex.degradeDelete", { batchId: id });
      clearDegradeDeletedBatch(id);
      setItems((prev) => prev.filter((it) => it.id !== id));
      showMoteHaloToast(t("codex:degrade.history.deletedToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.history.deleteFailed"));
    } finally {
      setBusyState(null);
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

  const filteredItems = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return items;
    return items.filter((sum) => {
      const bench = findDegradeBenchmark(sum.benchmarkId);
      const st = statusMeta(sum.status);
      return [bench?.title ?? sum.benchmarkId, sum.model, sum.effort, st.label]
        .join(" ")
        .toLowerCase()
        .includes(q);
    });
  }, [items, searchQuery]);

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 text-xs">
      <div
        className="flex flex-wrap items-center justify-between gap-2.5 rounded-[12px] px-3.5 py-2.5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <div
          className="flex h-8 min-w-[200px] flex-1 max-w-[320px] items-center rounded-[9px] px-2.5 transition-colors focus-within:border-[var(--motehalo-accent)]"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
        >
          <Search size={12} className="mr-1.5 shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
          <input
            type="text"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder={t("codex:degrade.history.searchPlaceholder")}
            className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
            style={{ color: "var(--motehalo-text-primary)" }}
          />
          {searchQuery && (
            <button
              type="button"
              aria-label={t("codex:degrade.history.clearSearchAria")}
              onClick={() => setSearchQuery("")}
              className="motehalo-animate-icon-pop ml-1 inline-flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded-full transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <X size={10} />
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <div
            className="inline-flex h-8 items-center gap-1.5 rounded-[9px] px-2.5"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
            title={t("codex:degrade.history.subtitle")}
          >
            <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("codex:degrade.history.retentionLabel")}
            </span>
            <input
              type="number"
              min={1}
              max={3650}
              value={retentionInput}
              disabled={savingRetention}
              onChange={(e) => setRetentionInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !savingRetention && retentionInput.trim() !== String(retentionDays)) {
                  e.preventDefault();
                  void handleSaveRetention();
                }
              }}
              aria-label={t("codex:degrade.history.daysAria")}
              className="h-5 w-[44px] rounded-[5px] px-1 text-center font-mono text-[11.5px] tabular-nums outline-none focus:ring-1 focus:ring-[var(--motehalo-accent)]"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-primary)",
                border: "1px solid var(--motehalo-border)",
              }}
            />
            <span className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:degrade.history.daysUnit")}
            </span>
            <button
              type="button"
              disabled={savingRetention || retentionInput.trim() === String(retentionDays)}
              onClick={() => void handleSaveRetention()}
              className="ml-0.5 inline-flex h-5 cursor-pointer items-center rounded-[5px] px-2 text-[10.5px] font-medium transition-colors hover:bg-[var(--motehalo-accent-soft)] disabled:cursor-not-allowed disabled:opacity-40"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-accent-text)",
              }}
            >
              {t("codex:degrade.history.save")}
            </button>
          </div>
          <MoteHaloIconButton
            size="md"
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
            className="h-8"
            disabled={loading || savingRetention || items.length === 0}
            onClick={() => setClearConfirmOpen(true)}
          >
            {t("codex:degrade.history.clearAll")}
          </MoteHaloButton>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto pr-0.5">
        {loading && items.length === 0 ? (
          <div className="motehalo-animate-stage-fast flex flex-1 items-center justify-center py-12 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <Loader2 size={14} className="mr-1.5 animate-spin" />
            {t("codex:degrade.history.loading")}
          </div>
        ) : filteredItems.length === 0 ? (
          <div
            className="motehalo-animate-stage-fast flex flex-1 flex-col items-center justify-center gap-2 rounded-[12px] py-12 text-center text-[11.5px]"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            <span>{items.length === 0 ? t("codex:degrade.history.empty") : t("codex:degrade.history.noMatches")}</span>
            {items.length > 0 && searchQuery && (
              <MoteHaloButton size="sm" variant="secondary" onClick={() => setSearchQuery("")}>
                {t("codex:degrade.history.clearSearchBtn")}
              </MoteHaloButton>
            )}
          </div>
        ) : (
          filteredItems.map((sum) => {
            const bench = findDegradeBenchmark(sum.benchmarkId);
            const st = statusMeta(sum.status);
            const busy = busyState?.id === sum.id;
            const busyAction = busy ? busyState.action : null;
            const running = sum.status === "running" || sum.status === "cancelling";
            const pct = sum.total > 0 ? Math.min(100, Math.round((sum.completed / sum.total) * 100)) : 0;
            return (
              <div
                key={sum.id}
                data-testid={`codex-degrade-history-${sum.id}`}
                onClick={() => { if (!busy) void handleOpenBatch(sum.id); }}
                className="motehalo-animate-card-in flex cursor-pointer flex-wrap items-center justify-between gap-2 rounded-[11px] px-3.5 py-2.5 transition-[border-color,box-shadow,background-color,transform] duration-150 hover:-translate-y-[1px] hover:border-[var(--motehalo-border-strong)] hover:shadow-[var(--motehalo-shadow-pill)]"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  border: "1px solid var(--motehalo-border)",
                }}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="truncate text-[12.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                      {bench?.title ?? sum.benchmarkId}
                    </span>
                    <MoteHaloBadge tone="neutral">{sum.model}</MoteHaloBadge>
                    <MoteHaloBadge tone="neutral">{sum.effort}</MoteHaloBadge>
                    <MoteHaloBadge tone={st.tone}>{st.label}</MoteHaloBadge>
                  </div>
                  <div className="mt-1.5 flex flex-wrap items-center gap-3 font-mono text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    <span>{formatLocaleDateTime(sum.createdAt)}</span>
                    <span className="inline-flex items-center gap-1.5">
                      <span className="h-1.5 w-16 overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-surface-hover)" }}>
                        <span
                          className="block h-full rounded-full transition-[width,background-color] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)]"
                          style={{
                            width: `${pct}%`,
                            backgroundColor: sum.failed > 0 ? "var(--motehalo-warning)" : running ? "var(--motehalo-accent)" : "var(--motehalo-success)",
                          }}
                        />
                      </span>
                      <span>
                        {t("codex:degrade.history.progress", { done: sum.completed, total: sum.total })}
                        {sum.failed > 0 ? t("codex:degrade.history.failedSuffix", { count: sum.failed }) : ""}
                      </span>
                    </span>
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5" onClick={(e) => e.stopPropagation()}>
                  <MoteHaloButton
                    size="sm"
                    variant="secondary"
                    disabled={busy}
                    icon={busyAction === "view" ? <Loader2 size={11} className="animate-spin" /> : <FolderOpen size={11} />}
                    onClick={() => void handleOpenBatch(sum.id)}
                  >
                    {t("codex:degrade.history.view")}
                  </MoteHaloButton>
                  <MoteHaloButton
                    size="sm"
                    variant="secondary"
                    disabled={busy || running || activeRunning}
                    title={activeRunning ? t("codex:degrade.history.reuseBlockedTitle") : undefined}
                    icon={busyAction === "reuse" ? <Loader2 size={11} className="animate-spin" /> : <RotateCcw size={11} />}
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
                    {busyAction === "delete" ? <Loader2 size={12} className="animate-spin" /> : <Trash2 size={12} />}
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
