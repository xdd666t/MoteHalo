import React, { useEffect, useRef, useState } from "react";
import { RotateCcw } from "lucide-react";
import { useAppEnvironment, useRpcQuery } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, showMoteHaloToast, useMoteHaloEscapeLayer } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AITraceKeys,
  PlatformBrandIcon,
  formatShortDateTime,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  maskIdentity,
  useAIStore,
  type SwitchHistoryEntry,
} from "@motehalo/ai-sdk";

type HistoryTone = "normal" | "danger" | "warning" | "accent";

function classifyHistoryEntry(h: SwitchHistoryEntry): { readonly tone: HistoryTone; readonly statusLabel?: string } {
  const low = (h.outcome ?? "").toLowerCase();
  // @i18n-ignore: 匹配后端切号结果双语关键字
  if (low.includes("失败") || low.includes("异常") || low.includes("failed") || low.includes("error")) {
    return { tone: "danger", statusLabel: t("aiWorkbench:switchHistory.statusFailed") };
  }
  // @i18n-ignore: 匹配后端切号结果双语关键字
  if (low.includes("未确认") || low.includes("unconfirmed") || h.trigger === "external_detected") {
    // @i18n-ignore: 匹配后端切号结果双语关键字
    return { tone: "warning", statusLabel: low.includes("未确认") || low.includes("unconfirmed") ? t("aiWorkbench:switchHistory.statusUnconfirmed") : undefined };
  }
  if (h.trigger === "rollback") {
    return { tone: "accent" };
  }
  return { tone: "normal" };
}

function historyAccentColor(tone: HistoryTone): string | undefined {
  if (tone === "danger") return "var(--motehalo-danger)";
  if (tone === "warning") return "var(--motehalo-warning)";
  if (tone === "accent") return "var(--motehalo-accent)";
  return undefined;
}

export interface SwitchHistoryDialogProps {
  readonly open: boolean;
  readonly initialPlatform?: string;
  readonly privacyMode: boolean;
  readonly onClose: () => void;
}

export const SwitchHistoryDialog: React.FC<SwitchHistoryDialogProps> = ({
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
    const saved = env.traceManager?.get(AITraceKeys.aiSwitchHistoryPlatform)?.trim().toLowerCase();
    return saved || "all";
  };
  // @ephemeral-state: synced with OperationTrace(ai.switch_history_platform)
  const [filter, setFilterState] = useState<string>(resolveInitialFilter);
  const setFilter = (next: string) => {
    setFilterState(next);
    env.traceManager?.set(AITraceKeys.aiSwitchHistoryPlatform, next);
  };
  // @ephemeral-state: 弹窗内单次确认与全局回滚互斥锁，关闭即重置
  const [confirmId, setConfirmId] = useState<string | null>(null);
  // @ephemeral-state: 回滚操作进行中的快照 ID，防止同弹窗并发写凭据
  const [busyId, setBusyId] = useState<string | null>(null);
  const busyRef = useRef(false);
  const anyRolling = busyId !== null;

  const historyQuery = useRpcQuery(
    "ai.listSwitchHistory",
    { platform: filter === "all" ? undefined : filter },
    { enabled: open, staleTime: 0 },
  );
  const entries = Array.isArray(historyQuery.data) ? historyQuery.data : [];
  const loading = historyQuery.isFetching;
  const loadError = historyQuery.isError;
  const loadErrMsg = historyQuery.error instanceof Error ? historyQuery.error.message : t("aiWorkbench:switchHistory.loadFailed");

  const reload = async () => {
    await historyQuery.refetch();
  };

  useEffect(() => {
    if (!open) return;
    setConfirmId(null);
  }, [open, filter]);

  useMoteHaloEscapeLayer(open && confirmId !== null, () => {
    setConfirmId(null);
  });

  const handleRollback = async (h: SwitchHistoryEntry) => {
    if (busyRef.current || !h.snapshotId) return;
    busyRef.current = true;
    setBusyId(h.snapshotId);
    try {
      await env.backend.call("ai.rollbackSwitch", { snapshotId: h.snapshotId });
      setConfirmId(null);
      await Promise.all([reload(), loadOverview(), loadPlatform(h.platform)]);
      showMoteHaloToast(t("aiWorkbench:switchHistory.rollbackDoneToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:switchHistory.rollbackFailedToast"), { tone: "error" });
    } finally {
      busyRef.current = false;
      setBusyId(null);
    }
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:switchHistory.dialogTitle")}
      maxWidth="min(540px, 94vw)"
      fixedHeight="430px"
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
              {p === "all" ? t("aiWorkbench:switchHistory.allPlatforms") : (getAIPlatformPlugin(p)?.displayName ?? p)}
            </button>
          ))}
        </div>

        {loading && entries.length === 0 ? (
          <div className="flex flex-1 items-center justify-center py-8 text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:switchHistory.loading")}
          </div>
        ) : loadError ? (
          <div
            data-testid="switch-history-error"
            className="flex flex-1 flex-col items-center justify-center gap-2.5 rounded-[11px] px-4 py-8 text-center text-xs"
            style={{
              backgroundColor: "var(--motehalo-danger-soft)",
              border: "1px solid var(--motehalo-danger)",
              color: "var(--motehalo-danger-text)",
            }}
          >
            <span>{loadErrMsg}</span>
            <MoteHaloButton size="sm" variant="secondary" disabled={loading} onClick={() => void reload()}>
              {t("aiWorkbench:switchHistory.retry")}
            </MoteHaloButton>
          </div>
        ) : entries.length === 0 ? (
          <div
            data-testid="switch-history-empty"
            className="flex flex-1 items-center justify-center rounded-[11px] py-8 text-center text-xs"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px dashed var(--motehalo-border)",
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            {t("aiWorkbench:switchHistory.emptyState")}
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {entries.map((h) => {
              const plugin = getAIPlatformPlugin(h.platform);
              const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
              const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
              const { tone, statusLabel } = classifyHistoryEntry(h);
              const edgeColor = historyAccentColor(tone);
              const snapshotExpired = Boolean(h.snapshotId) && !h.canRollback;
              return (
                <div
                  key={h.id}
                  data-testid={`switch-history-item-${h.id}`}
                  data-tone={tone}
                  className="flex flex-col gap-1.5 rounded-[11px] px-3 py-2.5"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    border: "1px solid var(--motehalo-border)",
                    borderLeft: edgeColor ? `3px solid ${edgeColor}` : "1px solid var(--motehalo-border)",
                  }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                      <span
                        className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
                        style={{ backgroundColor: softBg, color: accent }}
                      >
                        <PlatformBrandIcon platformId={h.platform} size={13} />
                      </span>
                      <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                        {maskIdentity(h.accountLabel, privacyMode)}
                      </span>
                      {h.trigger === "auto" && <MoteHaloBadge tone="purple">{t("aiWorkbench:switchHistory.triggerAuto")}</MoteHaloBadge>}
                      {h.trigger === "external_detected" && <MoteHaloBadge tone="warning">{t("aiWorkbench:switchHistory.triggerExternal")}</MoteHaloBadge>}
                      {h.trigger === "tray" && <MoteHaloBadge tone="accent">{t("aiWorkbench:switchHistory.triggerTray")}</MoteHaloBadge>}
                      {h.trigger === "floating" && <MoteHaloBadge tone="accent">{t("aiWorkbench:switchHistory.triggerFloating")}</MoteHaloBadge>}
                      {h.trigger === "rollback" && <MoteHaloBadge tone="accent">{t("aiWorkbench:switchHistory.triggerRollback")}</MoteHaloBadge>}
                      {statusLabel && <MoteHaloBadge tone={tone === "danger" ? "danger" : "warning"}>{statusLabel}</MoteHaloBadge>}
                    </div>
                    <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {formatShortDateTime(h.createdAt)}
                    </span>
                  </div>

                  {h.outcome && (
                    <div
                      className="mt-1 break-words text-xs"
                      data-testid="switch-history-outcome"
                      style={{ color: tone === "danger" ? "var(--motehalo-danger-text)" : tone === "warning" ? "var(--motehalo-warning-text)" : "var(--motehalo-text-primary)" }}
                    >
                      {h.outcome}
                    </div>
                  )}
                  {h.reason && (
                    <div
                      data-testid="switch-history-reason"
                      className="text-[11px] leading-relaxed"
                      style={{ color: "var(--motehalo-text-secondary)" }}
                    >
                      {t("aiWorkbench:switchHistory.reasonPrefix", { reason: h.reason })}
                    </div>
                  )}

                  {h.writtenTarget && (
                    <div className="truncate font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {h.writtenTarget}
                    </div>
                  )}

                  {h.snapshotId && h.canRollback && (
                    <div className="flex items-center justify-end gap-1.5 pt-0.5">
                      {confirmId === h.id ? (
                        <>
                          <MoteHaloButton
                            size="sm"
                            variant="danger"
                            disabled={anyRolling}
                            onClick={() => void handleRollback(h)}
                          >
                            {t("aiWorkbench:switchHistory.confirmRollbackBtn")}
                          </MoteHaloButton>
                          <MoteHaloButton size="sm" variant="ghost" disabled={anyRolling} onClick={() => setConfirmId(null)}>
                            {t("aiWorkbench:switchHistory.cancel")}
                          </MoteHaloButton>
                        </>
                      ) : (
                        <MoteHaloButton
                          size="sm"
                          variant="secondary"
                          disabled={anyRolling}
                          icon={<RotateCcw size={11} />}
                          onClick={() => setConfirmId(h.id)}
                        >
                          {t("aiWorkbench:switchHistory.rollbackBtn")}
                        </MoteHaloButton>
                      )}
                    </div>
                  )}
                  {snapshotExpired && (
                    <div className="flex items-center justify-end pt-0.5">
                      <span
                        data-testid="switch-history-snapshot-expired"
                        className="text-[10.5px]"
                        style={{ color: "var(--motehalo-text-tertiary)" }}
                      >
                        {t("aiWorkbench:switchHistory.snapshotExpired")}
                      </span>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
