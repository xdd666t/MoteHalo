import React, { useMemo, useRef, useState } from "react";
import { AlarmClock, Edit3, History, Loader2, Play, Plus, Trash2 } from "lucide-react";
import { useAppEnvironment, useRpcQuery, useTraceBool } from "@motehalo/app-desktop-ipc";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloConfirmDialog,
  MoteHaloIconButton,
  MoteHaloSwitch,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import {
  automationShowHistoryTraceKey,
  formatShortDateTime,
  maskIdentity,
  useAIPlatformPlugin,
  useAIStore,
  type PlatformSnapshot,
  type WakeupHistoryEntry,
  type WakeupTask,
} from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { WakeupHistoryList, WakeupTaskEditorDialog } from "./WakeupPanelParts";

export interface WakeupPanelProps {
  readonly platform: string;
  readonly snapshot: PlatformSnapshot;
}

export const WakeupPanel: React.FC<WakeupPanelProps> = ({ platform, snapshot }) => {
  useAppLocale();
  const env = useAppEnvironment();
  const plugin = useAIPlatformPlugin(platform);
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const [showHistory, setShowHistory] = useTraceBool(automationShowHistoryTraceKey(platform) as never);
  const [busyWakeupId, setBusyWakeupId] = useState<string | null>(null);
  const [taskDialogOpen, setTaskDialogOpen] = useState(false);
  const [editingTaskId, setEditingTaskId] = useState<string | undefined>(undefined);
  const [taskName, setTaskName] = useState("");
  const [taskMode, setTaskMode] = useState<"schedule" | "on_reset">("schedule");
  const [taskTimes, setTaskTimes] = useState("08:00, 13:30");
  const [taskEnabled, setTaskEnabled] = useState(false);
  const [taskAccountIds, setTaskAccountIds] = useState<string[]>([]);
  const [savingTask, setSavingTask] = useState(false);
  const [pendingRiskAction, setPendingRiskAction] = useState<(() => Promise<void>) | null>(null);
  const [riskBusy, setRiskBusy] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<WakeupTask | null>(null);
  const deleteBusyRef = useRef(false);
  const riskBusyRef = useRef(false);

  const supportsWakeup = Boolean(snapshot.descriptor.supportsWakeup);
  const privacyMode = snapshot.globalSettings.privacyMode;
  const displayName = plugin?.displayName ?? snapshot.descriptor.displayName ?? platform;
  const accent = plugin?.brandColorLight ?? snapshot.descriptor.brandColorLight ?? "var(--motehalo-accent)";

  const scopedTasks = useMemo(
    () => snapshot.wakeupTasks.filter((t) => t.platform === platform),
    [platform, snapshot.wakeupTasks],
  );
  const wakeupAccountOptions = useMemo(
    () =>
      snapshot.accounts
        .filter((a) => a.projection.canRefresh)
        .map((a) => ({
          id: a.id,
          label: maskIdentity(a.projection.title || a.id, privacyMode),
        })),
    [privacyMode, snapshot.accounts],
  );

  const historyQuery = useRpcQuery(
    "ai.listWakeupHistory",
    { platform },
    {
      queryKey: ["ai.listWakeupHistory", platform, scopedTasks.map((t) => [t.id, t.lastRunAt, t.lastStatus])],
      enabled: showHistory && supportsWakeup,
      networkMode: "always",
      staleTime: 0,
      select: (entries) => entries.slice(0, 50) as WakeupHistoryEntry[],
    },
  );
  const history = historyQuery.data ?? [];

  const runWithRiskConfirmation = (action: () => Promise<void>) => {
    if (snapshot.globalSettings.wakeupRiskAccepted) {
      void action();
      return;
    }
    setPendingRiskAction(() => action);
  };

  const openCreateTask = () => {
    setEditingTaskId(undefined);
    setTaskName(t("aiWorkbench:wakeup.defaultTaskName", { name: displayName }));
    setTaskMode("schedule");
    setTaskTimes("08:00, 13:30");
    setTaskEnabled(false);
    setTaskAccountIds([]);
    setTaskDialogOpen(true);
  };

  const openEditTask = (t: WakeupTask) => {
    setEditingTaskId(t.id);
    setTaskName(t.name);
    setTaskMode(t.mode === "on_reset" ? "on_reset" : "schedule");
    setTaskTimes((t.times ?? []).join(", "));
    setTaskEnabled(t.enabled);
    setTaskAccountIds([...(t.accountIds ?? [])]);
    setTaskDialogOpen(true);
  };

  const upsertWakeupTask = async (payload: Record<string, unknown>) => {
    await env.backend.call("ai.upsertWakeupTask", payload);
    await loadPlatform(platform, true);
  };

  const deleteWakeupTask = async (id: string): Promise<boolean> => {
    setBusyWakeupId(id);
    try {
      await env.backend.call("ai.deleteWakeupTask", { platform, id });
      await loadPlatform(platform, true);
      return true;
    } catch (error) {
      showMoteHaloToast(error instanceof Error ? error.message : t("aiWorkbench:wakeup.opFailedToast"), { tone: "error" });
      return false;
    } finally {
      setBusyWakeupId(null);
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleteBusyRef.current) return;
    deleteBusyRef.current = true;
    try {
      if (await deleteWakeupTask(deleteTarget.id)) setDeleteTarget(null);
    } finally {
      deleteBusyRef.current = false;
    }
  };

  const handleConfirmRisk = async () => {
    const act = pendingRiskAction;
    if (!act || riskBusyRef.current) return;
    riskBusyRef.current = true;
    setRiskBusy(true);
    try {
      await updateGlobalSettings({
        ...snapshot.globalSettings,
        wakeupRiskAccepted: true,
      });
      setPendingRiskAction(null);
      await act();
    } catch (error) {
      showMoteHaloToast(
        error instanceof Error ? error.message : t("aiWorkbench:wakeup.riskSaveFailedToast"),
        { tone: "error" },
      );
    } finally {
      riskBusyRef.current = false;
      setRiskBusy(false);
    }
  };

  const runWakeupNow = async (id: string) => {
    setBusyWakeupId(id);
    try {
      await env.backend.call("ai.runWakeupTaskNow", { id });
      await loadPlatform(platform, true);
    } catch (error) {
      showMoteHaloToast(error instanceof Error ? error.message : t("aiWorkbench:wakeup.opFailedToast"), { tone: "error" });
    } finally {
      setBusyWakeupId(null);
    }
  };

  const times = taskTimes.split(/[,，\s]+/).filter(Boolean);
  const invalidTimes =
    taskMode === "schedule" &&
    (!times.length || times.some((value) => !/^(?:[01]?\d|2[0-3]):[0-5]\d$/.test(value)));

  const submitTask = async () => {
    if (!taskName.trim() || invalidTimes) return;
    const parsedTimes = [...new Set(times.map((value) => value.padStart(5, "0")))];
    const execute = async () => {
      setSavingTask(true);
      try {
        await upsertWakeupTask({
          id: editingTaskId,
          platform,
          name: taskName.trim(),
          enabled: taskEnabled,
          mode: taskMode,
          times: taskMode === "schedule" ? parsedTimes : [],
          accountIds: taskAccountIds,
          model: scopedTasks.find((task) => task.id === editingTaskId)?.model,
        });
        setTaskDialogOpen(false);
      } catch (error) {
        showMoteHaloToast(error instanceof Error ? error.message : t("aiWorkbench:wakeup.saveFailedToast"), { tone: "error" });
      } finally {
        setSavingTask(false);
      }
    };
    if (taskEnabled) runWithRiskConfirmation(execute);
    else await execute();
  };

  return (
    <div className="flex flex-col gap-3.5" data-testid={`wakeup-panel-${platform}`}>
      <section
        className="flex flex-col gap-3 rounded-[14px] p-4"
        style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <AlarmClock size={15} style={{ color: accent }} />
            <div>
              <div className="flex items-center gap-2">
                <h3 className="text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                  {t("aiWorkbench:wakeup.panelTitle", { name: displayName })}
                </h3>
                {!snapshot.globalSettings.wakeupRiskAccepted && (
                  <MoteHaloBadge tone="warning">{t("aiWorkbench:wakeup.firstTimeBadge")}</MoteHaloBadge>
                )}
              </div>
              <p className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:wakeup.panelDesc")}
              </p>
            </div>
          </div>
          <div className="flex items-center gap-1.5">
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={<History size={12} />}
              onClick={() => setShowHistory((v) => !v)}
            >
              {showHistory ? t("aiWorkbench:wakeup.hideHistory") : t("aiWorkbench:wakeup.showHistory")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              icon={<Plus size={12} />}
              data-testid="wakeup-create-btn"
              onClick={openCreateTask}
            >
              {t("aiWorkbench:wakeup.createBtn")}
            </MoteHaloButton>
          </div>
        </div>

        {scopedTasks.length === 0 ? (
          <div
            className="rounded-[11px] px-4 py-8 text-center text-xs"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            {t("aiWorkbench:wakeup.emptyHint", { name: displayName })}
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {scopedTasks.map((item) => {
              const busy = busyWakeupId === item.id;
              return (
                <div
                  key={item.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-[11px] px-3 py-2.5 text-xs"
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                        {item.name}
                      </span>
                      <MoteHaloBadge tone={item.mode === "on_reset" ? "purple" : "accent"}>
                        {item.mode === "on_reset" ? t("aiWorkbench:wakeup.modeOnResetBadge") : t("aiWorkbench:wakeup.modeScheduleBadge", { times: (item.times ?? []).join(" / ") || "--" })}
                      </MoteHaloBadge>
                      <MoteHaloBadge tone="neutral">
                        {item.accountIds && item.accountIds.length > 0 ? t("aiWorkbench:wakeup.accountCountBadge", { count: item.accountIds.length }) : t("aiWorkbench:wakeup.allAccountsBadge")}
                      </MoteHaloBadge>
                      {item.lastStatus && (
                        <MoteHaloBadge
                          tone={
                            item.lastStatus === "running"
                              ? "neutral"
                              : item.lastStatus === "ok"
                                ? "success"
                                : item.lastStatus === "partial"
                                  ? "warning"
                                  : "danger"
                          }
                        >
                          {item.lastStatus === "running"
                            ? t("aiWorkbench:wakeup.statusRunning")
                            : item.lastStatus === "ok"
                              ? t("aiWorkbench:wakeup.statusOk")
                              : item.lastStatus === "partial"
                                ? t("aiWorkbench:wakeup.statusPartial")
                                : t("aiWorkbench:wakeup.statusFailed")}
                        </MoteHaloBadge>
                      )}
                    </div>
                    {item.lastSummary && (
                      <div className="mt-1 truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {formatShortDateTime(item.lastRunAt)} · {item.lastSummary}
                      </div>
                    )}
                  </div>

                  <div className="flex shrink-0 items-center gap-1.5">
                    <MoteHaloSwitch
                      checked={item.enabled}
                      ariaLabel={t("aiWorkbench:wakeup.enableAria", { name: item.name })}
                      onChange={(nextEnabled) => {
                        const toggle = () =>
                          upsertWakeupTask({
                            id: item.id,
                            platform: item.platform,
                            name: item.name,
                            enabled: nextEnabled,
                            mode: item.mode,
                            times: item.times,
                            accountIds: item.accountIds,
                            model: item.model,
                          }).catch((error) => {
                            showMoteHaloToast(error instanceof Error ? error.message : t("aiWorkbench:wakeup.updateFailedToast"), { tone: "error" });
                          });
                        if (nextEnabled) runWithRiskConfirmation(toggle);
                        else void toggle();
                      }}
                    />
                    <MoteHaloButton
                      size="sm"
                      variant="secondary"
                      disabled={busy}
                      icon={busy ? <Loader2 size={11} className="animate-spin" /> : <Play size={11} />}
                      onClick={() => void runWakeupNow(item.id)}
                    >
                      {t("aiWorkbench:wakeup.runNowBtn")}
                    </MoteHaloButton>
                    <MoteHaloIconButton size="sm" title={t("aiWorkbench:wakeup.editTaskTitle")} aria-label={t("aiWorkbench:wakeup.editTaskTitle")} onClick={() => openEditTask(item)}>
                      <Edit3 size={12} />
                    </MoteHaloIconButton>
                    <MoteHaloIconButton
                      size="sm"
                      variant="danger"
                      title={t("aiWorkbench:wakeup.deleteTaskTitle")}
                      aria-label={t("aiWorkbench:wakeup.deleteTaskTitle")}
                      disabled={busy}
                      onClick={() => setDeleteTarget(item)}
                    >
                      <Trash2 size={12} />
                    </MoteHaloIconButton>
                  </div>
                </div>
              );
            })}
          </div>
        )}

        {showHistory && (
          <WakeupHistoryList
            isLoading={historyQuery.isLoading}
            isError={historyQuery.isError}
            history={history}
          />
        )}
      </section>

      <WakeupTaskEditorDialog
        open={taskDialogOpen}
        editingTaskId={editingTaskId}
        taskName={taskName}
        taskMode={taskMode}
        taskTimes={taskTimes}
        taskEnabled={taskEnabled}
        taskAccountIds={taskAccountIds}
        accountOptions={wakeupAccountOptions}
        invalidTimes={invalidTimes}
        savingTask={savingTask}
        onClose={() => setTaskDialogOpen(false)}
        onChangeName={setTaskName}
        onChangeMode={setTaskMode}
        onChangeTimes={setTaskTimes}
        onChangeEnabled={setTaskEnabled}
        onToggleAccountId={(id) =>
          setTaskAccountIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
        }
        onSubmit={() => void submitTask()}
      />

      <MoteHaloConfirmDialog
        open={Boolean(pendingRiskAction)}
        busy={riskBusy}
        title={t("aiWorkbench:wakeup.riskDialogTitle")}
        description={t("aiWorkbench:wakeup.riskDialogDesc")}
        confirmLabel={t("aiWorkbench:wakeup.riskDialogConfirm")}
        onCancel={() => { if (!riskBusyRef.current) setPendingRiskAction(null); }}
        onConfirm={() => void handleConfirmRisk()}
      />

      <MoteHaloConfirmDialog
        open={deleteTarget !== null}
        danger
        busy={Boolean(deleteTarget && busyWakeupId === deleteTarget.id)}
        title={t("aiWorkbench:wakeup.deleteConfirmTitle")}
        description={
          deleteTarget
            ? t("aiWorkbench:wakeup.deleteConfirmDesc", { name: deleteTarget.name })
            : ""
        }
        confirmLabel={t("aiWorkbench:wakeup.deleteConfirmBtn")}
        onCancel={() => { if (!deleteBusyRef.current) setDeleteTarget(null); }}
        onConfirm={() => void handleConfirmDelete()}
      />
    </div>
  );
};
