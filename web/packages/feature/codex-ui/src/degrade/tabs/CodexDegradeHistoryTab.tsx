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
      return { label: "运行中", tone: "accent" };
    case "cancelling":
      return { label: "终止中", tone: "warning" };
    case "completed":
      return { label: "已完成", tone: "success" };
    case "cancelled":
      return { label: "已终止", tone: "warning" };
    case "interrupted":
      return { label: "已中断", tone: "danger" };
  }
}

export interface CodexDegradeHistoryTabProps {
  readonly onPatchReusePrefs: (batch: CodexDegradeBatch) => void;
}

export const CodexDegradeHistoryTab: React.FC<CodexDegradeHistoryTabProps> = ({
  onPatchReusePrefs,
}) => {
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
        showMoteHaloToast(err instanceof Error ? err.message : "读取检测记录失败");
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
      showMoteHaloToast("保留天数需为 1 到 3650 之间的整数");
      return;
    }
    setSavingRetention(true);
    try {
      const res = await env.backend.call("codex.degradeRetentionSet", { days });
      setRetentionDays(res.days);
      setRetentionInput(String(res.days));
      await env.backend.call("codex.degradeCleanupExpired", {});
      await loadHistory(0);
      showMoteHaloToast(`已更新为保留最近 ${res.days} 天记录`);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "保存保留天数失败");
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
      showMoteHaloToast(err instanceof Error ? err.message : "读取批次详情失败");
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
      showMoteHaloToast(err instanceof Error ? err.message : "读取批次配置失败");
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
      showMoteHaloToast(err instanceof Error ? err.message : "删除记录失败");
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
      showMoteHaloToast("已清空全部历史检测记录");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "清空记录失败");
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
            本机加密数据目录留存（不走 WebDAV 跨机同步）
          </span>
          <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            默认保留最近 7 天测试结果与预览产物，超期自动清理。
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
              aria-label="历史保留天数"
            />
          </div>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            天
          </span>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={savingRetention || retentionInput === String(retentionDays)}
            onClick={() => void handleSaveRetention()}
          >
            保存
          </MoteHaloButton>
          <MoteHaloIconButton
            size="sm"
            title="刷新列表"
            aria-label="刷新检测记录"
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
            清空全部
          </MoteHaloButton>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto pr-0.5">
        {loading && items.length === 0 ? (
          <div className="flex items-center justify-center py-12 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <Loader2 size={14} className="mr-1.5 animate-spin" />
            正在读取检测历史...
          </div>
        ) : items.length === 0 ? (
          <div
            className="rounded-[11px] py-12 text-center text-[11px]"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            暂无 Codex 降智检测历史记录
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
                    <span>{new Date(sum.createdAt).toLocaleString()}</span>
                    <span>
                      完成 {sum.completed}/{sum.total}
                      {sum.failed > 0 ? ` · 失败 ${sum.failed}` : ""}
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
                    查看
                  </MoteHaloButton>
                  <MoteHaloButton
                    size="sm"
                    variant="secondary"
                    disabled={busy || running}
                    icon={<RotateCcw size={11} />}
                    onClick={() => void handleReuseBatch(sum.id)}
                  >
                    复用重测
                  </MoteHaloButton>
                  <MoteHaloIconButton
                    size="sm"
                    variant="danger"
                    title="删除记录"
                    aria-label="删除检测记录"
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
              加载更多
            </MoteHaloButton>
          </div>
        )}
      </div>

      <MoteHaloConfirmDialog
        open={clearConfirmOpen}
        title="清空全部降智检测历史？"
        description="将永久删除所有已结束的本地检测记录及生成产物（运行中批次保留），且不可恢复。"
        confirmLabel="清空全部"
        danger
        busy={savingRetention}
        onCancel={() => setClearConfirmOpen(false)}
        onConfirm={() => void handleClearAll()}
      />
    </div>
  );
};
