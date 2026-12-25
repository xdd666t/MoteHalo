import React, { useEffect, useState } from "react";
import { RotateCcw } from "lucide-react";
import { useAppEnvironment, useRpcQuery } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, showMoteHaloToast } from "@motehalo/core-design-system";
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
  const [confirmId, setConfirmId] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  const historyQuery = useRpcQuery(
    "ai.listSwitchHistory",
    { platform: filter === "all" ? undefined : filter },
    { enabled: open, staleTime: 0 },
  );
  const entries = Array.isArray(historyQuery.data) ? historyQuery.data : [];
  const loading = historyQuery.isFetching;

  const reload = async () => {
    await historyQuery.refetch();
  };

  useEffect(() => {
    if (!open) return;
    setConfirmId(null);
  }, [open, filter]);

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

        {loading ? (
          <div className="flex flex-1 items-center justify-center py-8 text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:switchHistory.loading")}
          </div>
        ) : entries.length === 0 ? (
          <div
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
              const isRolling = busyId === h.snapshotId;
              return (
                <div
                  key={h.id}
                  className="flex flex-col gap-1.5 rounded-[11px] px-3 py-2.5"
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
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
                    </div>
                    <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {formatShortDateTime(h.createdAt)}
                    </span>
                  </div>

                  {h.outcome && (
                    <div className="mt-1 break-words text-xs" data-testid="switch-history-outcome">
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
                            disabled={isRolling}
                            onClick={async () => {
                              setBusyId(h.snapshotId!);
                              try {
                                await env.backend.call("ai.rollbackSwitch", { snapshotId: h.snapshotId! });
                                setConfirmId(null);
                                await Promise.all([reload(), loadOverview(), loadPlatform(h.platform)]);
                                showMoteHaloToast(t("aiWorkbench:switchHistory.rollbackDoneToast"));
                              } catch (err) {
                                showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:switchHistory.rollbackFailedToast"));
                              } finally {
                                setBusyId(null);
                              }
                            }}
                          >
                            {t("aiWorkbench:switchHistory.confirmRollbackBtn")}
                          </MoteHaloButton>
                          <MoteHaloButton size="sm" variant="ghost" onClick={() => setConfirmId(null)}>
                            {t("aiWorkbench:switchHistory.cancel")}
                          </MoteHaloButton>
                        </>
                      ) : (
                        <MoteHaloButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={() => setConfirmId(h.id)}>
                          {t("aiWorkbench:switchHistory.rollbackBtn")}
                        </MoteHaloButton>
                      )}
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
