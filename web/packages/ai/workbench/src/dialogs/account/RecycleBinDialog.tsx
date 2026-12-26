import React, { useEffect, useRef, useState } from "react";
import { RotateCcw, Trash2 } from "lucide-react";
import { useAppEnvironment, useRpcQuery } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloIconButton, showMoteHaloToast, useMoteHaloEscapeLayer } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AITraceKeys,
  PlatformBrandIcon,
  formatShortDateTime,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  maskIdentity,
  useAIStore,
} from "@motehalo/ai-sdk";

export interface RecycleBinDialogProps {
  readonly open: boolean;
  readonly initialPlatform?: string;
  readonly privacyMode: boolean;
  readonly onClose: () => void;
}

export const RecycleBinDialog: React.FC<RecycleBinDialogProps> = ({
  open,
  initialPlatform,
  privacyMode,
  onClose,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const loadOverview = useAIStore((s) => s.loadOverview);
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const plugins = getAllAIPlatformPlugins();

  const resolveInitialFilter = () => {
    if (initialPlatform && initialPlatform !== "all") return initialPlatform;
    const saved = env.traceManager?.get(AITraceKeys.aiRecycleBinPlatform)?.trim().toLowerCase();
    return saved || "all";
  };
  // @ephemeral-state: synced with OperationTrace(ai.recycle_bin_platform)
  const [filter, setFilterState] = useState<string>(resolveInitialFilter);
  const setFilter = (next: string) => {
    setFilterState(next);
    env.traceManager?.set(AITraceKeys.aiRecycleBinPlatform, next);
  };
  // @ephemeral-state: 弹窗内一次性确认与操作防连点状态，关闭或切换筛选即重置
  const [confirmEmpty, setConfirmEmpty] = useState(false);
  // @ephemeral-state: 单条永删行内二次确认，关闭或切换筛选即重置
  const [confirmPurgeId, setConfirmPurgeId] = useState<string | null>(null);
  // @ephemeral-state: 当前正在执行中的恢复/永删/清空操作锁，防并发连点
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const busyRef = useRef(false);
  const isBusy = busyAction !== null;

  const recycleQuery = useRpcQuery(
    "ai.listRecycled",
    { platform: filter === "all" ? undefined : filter },
    { enabled: open, staleTime: 0 },
  );
  const entries = Array.isArray(recycleQuery.data) ? recycleQuery.data : [];
  const loading = recycleQuery.isFetching;
  const loadError = recycleQuery.isError;
  const loadErrMsg = recycleQuery.error instanceof Error ? recycleQuery.error.message : t("aiWorkbench:recycle.loadFailed");

  const reload = async () => {
    await recycleQuery.refetch();
  };

  useEffect(() => {
    if (!open) return;
    setConfirmEmpty(false);
    setConfirmPurgeId(null);
  }, [open, filter]);

  useMoteHaloEscapeLayer(open && (confirmPurgeId !== null || confirmEmpty), () => {
    setConfirmPurgeId(null);
    setConfirmEmpty(false);
  });

  const handleEmpty = async () => {
    if (busyRef.current) return;
    busyRef.current = true;
    setBusyAction("empty");
    try {
      await env.backend.call("ai.emptyRecycleBin", {
        platform: filter === "all" ? undefined : filter,
      });
      setConfirmEmpty(false);
      setConfirmPurgeId(null);
      await Promise.all([reload(), loadOverview()]);
      showMoteHaloToast(t("aiWorkbench:recycle.emptiedToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:recycle.emptyFailedToast"), { tone: "error" });
    } finally {
      busyRef.current = false;
      setBusyAction(null);
    }
  };

  const handleRestore = async (recycleId: string, platform: string) => {
    if (busyRef.current) return;
    busyRef.current = true;
    setBusyAction(`restore:${recycleId}`);
    try {
      await env.backend.call("ai.restoreRecycled", { recycleId });
      setConfirmPurgeId(null);
      await Promise.all([reload(), loadOverview(), loadPlatform(platform)]);
      showMoteHaloToast(t("aiWorkbench:recycle.restoredToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:recycle.restoreFailedToast"), { tone: "error" });
    } finally {
      busyRef.current = false;
      setBusyAction(null);
    }
  };

  const handlePurge = async (recycleId: string) => {
    if (busyRef.current) return;
    busyRef.current = true;
    setBusyAction(`purge:${recycleId}`);
    try {
      await env.backend.call("ai.purgeRecycled", { recycleIds: [recycleId] });
      setConfirmPurgeId(null);
      await Promise.all([reload(), loadOverview()]);
      showMoteHaloToast(t("aiWorkbench:recycle.purgedToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:recycle.purgeFailedToast"), { tone: "error" });
    } finally {
      busyRef.current = false;
      setBusyAction(null);
    }
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:recycle.dialogTitle")}
      maxWidth="min(540px, 94vw)"
      fixedHeight="430px"
      footer={
        entries.length > 0 && !loadError ? (
          <div className="flex w-full items-center justify-end gap-2">
            {confirmEmpty ? (
              <>
                <MoteHaloButton size="sm" variant="ghost" disabled={isBusy} onClick={() => setConfirmEmpty(false)}>
                  {t("aiWorkbench:recycle.cancel")}
                </MoteHaloButton>
                <MoteHaloButton size="sm" variant="danger" disabled={isBusy} onClick={() => void handleEmpty()}>
                  {t("aiWorkbench:recycle.confirmEmptyBtn", { count: entries.length })}
                </MoteHaloButton>
              </>
            ) : (
              <MoteHaloButton size="sm" variant="ghost" disabled={isBusy} onClick={() => setConfirmEmpty(true)}>
                {t("aiWorkbench:recycle.emptyBtn")}
              </MoteHaloButton>
            )}
          </div>
        ) : undefined
      }
    >
      <div className="flex min-h-full flex-col gap-3">
        <div className="flex flex-wrap items-center gap-1.5">
          {["all", ...plugins.map((p) => p.id)].map((p) => (
            <button
              key={p}
              type="button"
              onClick={() => setFilter(p)}
              className="h-6 rounded-full px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
              style={{
                backgroundColor: filter === p ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                color: filter === p ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              }}
            >
              {p === "all" ? t("aiWorkbench:recycle.allPlatforms") : (getAIPlatformPlugin(p)?.displayName ?? p)}
            </button>
          ))}
        </div>

        {loading && entries.length === 0 ? (
          <div className="flex flex-1 items-center justify-center py-8 text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:recycle.loading")}
          </div>
        ) : loadError ? (
          <div
            data-testid="recycle-bin-error"
            className="flex flex-1 flex-col items-center justify-center gap-2.5 rounded-[11px] px-4 py-8 text-center text-xs"
            style={{
              backgroundColor: "var(--motehalo-danger-soft)",
              border: "1px solid var(--motehalo-danger)",
              color: "var(--motehalo-danger-text)",
            }}
          >
            <span>{loadErrMsg}</span>
            <MoteHaloButton size="sm" variant="secondary" disabled={loading} onClick={() => void reload()}>
              {t("aiWorkbench:recycle.retry")}
            </MoteHaloButton>
          </div>
        ) : entries.length === 0 ? (
          <div
            data-testid="recycle-bin-empty"
            className="flex flex-1 items-center justify-center rounded-[11px] py-8 text-center text-xs"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px dashed var(--motehalo-border)",
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            {t("aiWorkbench:recycle.emptyState")}
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {entries.map((item) => {
              const plugin = getAIPlatformPlugin(item.platform);
              const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
              const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
              const confirmingPurge = confirmPurgeId === item.recycleId;
              return (
                <div
                  key={item.recycleId}
                  data-testid={`recycle-item-${item.accountId}`}
                  className="flex items-center justify-between gap-2 rounded-[11px] px-3 py-2.5"
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span
                      className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
                      style={{ backgroundColor: softBg, color: accent }}
                    >
                      <PlatformBrandIcon platformId={item.platform} size={14} />
                    </span>
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                          {maskIdentity(item.label, privacyMode)}
                        </span>
                        {item.planLabel && <MoteHaloBadge tone="neutral">{item.planLabel}</MoteHaloBadge>}
                      </div>
                      <div className="font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {t("aiWorkbench:recycle.deletedAtMeta", { platform: plugin?.displayName ?? item.platform, time: formatShortDateTime(item.deletedAt) })}
                      </div>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    {confirmingPurge ? (
                      <>
                        <MoteHaloButton
                          size="sm"
                          variant="danger"
                          data-testid={`recycle-confirm-purge-${item.accountId}`}
                          disabled={isBusy}
                          onClick={() => void handlePurge(item.recycleId)}
                        >
                          {t("aiWorkbench:recycle.confirmPurgeBtn")}
                        </MoteHaloButton>
                        <MoteHaloButton
                          size="sm"
                          variant="ghost"
                          disabled={isBusy}
                          onClick={() => setConfirmPurgeId(null)}
                        >
                          {t("aiWorkbench:recycle.cancel")}
                        </MoteHaloButton>
                      </>
                    ) : (
                      <>
                        <MoteHaloButton
                          size="sm"
                          variant="secondary"
                          disabled={isBusy}
                          icon={<RotateCcw size={11} />}
                          onClick={() => void handleRestore(item.recycleId, item.platform)}
                        >
                          {t("aiWorkbench:recycle.restoreBtn")}
                        </MoteHaloButton>
                        <MoteHaloIconButton
                          size="sm"
                          variant="danger"
                          disabled={isBusy}
                          title={t("aiWorkbench:recycle.purgeTitle")}
                          aria-label={t("aiWorkbench:recycle.purgeTitle")}
                          onClick={() => {
                            setConfirmEmpty(false);
                            setConfirmPurgeId(item.recycleId);
                          }}
                        >
                          <Trash2 size={12} />
                        </MoteHaloIconButton>
                      </>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
