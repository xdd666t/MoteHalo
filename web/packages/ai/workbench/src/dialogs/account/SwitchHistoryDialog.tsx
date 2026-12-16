import React, { useEffect, useState } from "react";
import { RotateCcw } from "lucide-react";
import { useAppEnvironment, useRpcQuery } from "@mote/app-desktop-ipc";
import { MoteBadge, MoteButton, MoteDialogFrame, showMoteToast } from "@mote/core-design-system";
import {
  AITraceKeys,
  PlatformBrandIcon,
  formatShortDateTime,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  maskIdentity,
  useAIStore,
} from "@mote/ai-sdk";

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
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      title="切号审计与快照回滚"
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
                backgroundColor: filter === p ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                color: filter === p ? "var(--mote-accent)" : "var(--mote-text-secondary)",
              }}
            >
              {p === "all" ? "全部平台" : (getAIPlatformPlugin(p)?.displayName ?? p)}
            </button>
          ))}
        </div>

        {loading ? (
          <div className="flex flex-1 items-center justify-center py-8 text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
            正在加载切号记录...
          </div>
        ) : entries.length === 0 ? (
          <div
            className="flex flex-1 items-center justify-center rounded-[11px] py-8 text-center text-xs"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px dashed var(--mote-border)",
              color: "var(--mote-text-tertiary)",
            }}
          >
            暂无切号记录
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {entries.map((h) => {
              const plugin = getAIPlatformPlugin(h.platform);
              const softBg = plugin?.brandSoftBg ?? "var(--mote-accent-soft)";
              const accent = plugin?.brandColorLight ?? "var(--mote-accent)";
              const isRolling = busyId === h.snapshotId;
              return (
                <div
                  key={h.id}
                  className="flex flex-col gap-1.5 rounded-[11px] px-3 py-2.5"
                  style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span
                        className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
                        style={{ backgroundColor: softBg, color: accent }}
                      >
                        <PlatformBrandIcon platformId={h.platform} size={13} />
                      </span>
                      <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {maskIdentity(h.accountLabel, privacyMode)}
                      </span>
                      {h.trigger === "auto" && <MoteBadge tone="purple">自动切号</MoteBadge>}
                      {h.trigger === "external_detected" && <MoteBadge tone="warning">外部变更</MoteBadge>}
                      {h.trigger === "tray" && <MoteBadge tone="accent">托盘切换</MoteBadge>}
                      {h.trigger === "floating" && <MoteBadge tone="accent">悬浮卡</MoteBadge>}
                    </div>
                    <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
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
                      style={{ color: "var(--mote-text-secondary)" }}
                    >
                      依据：{h.reason}
                    </div>
                  )}

                  {h.writtenTarget && (
                    <div className="truncate font-mono text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                      {h.writtenTarget}
                    </div>
                  )}

                  {h.snapshotId && h.canRollback && (
                    <div className="flex items-center justify-end gap-1.5 pt-0.5">
                      {confirmId === h.id ? (
                        <>
                          <MoteButton
                            size="sm"
                            variant="danger"
                            disabled={isRolling}
                            onClick={async () => {
                              setBusyId(h.snapshotId!);
                              try {
                                await env.backend.call("ai.rollbackSwitch", { snapshotId: h.snapshotId! });
                                setConfirmId(null);
                                await Promise.all([reload(), loadOverview(), loadPlatform(h.platform)]);
                                showMoteToast("已回滚至切前本机凭据");
                              } catch (err) {
                                showMoteToast(err instanceof Error ? err.message : "回滚失败");
                              } finally {
                                setBusyId(null);
                              }
                            }}
                          >
                            确认回滚本机凭据
                          </MoteButton>
                          <MoteButton size="sm" variant="ghost" onClick={() => setConfirmId(null)}>
                            取消
                          </MoteButton>
                        </>
                      ) : (
                        <MoteButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={() => setConfirmId(h.id)}>
                          回滚切前状态
                        </MoteButton>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>
    </MoteDialogFrame>
  );
};
