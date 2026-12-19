import React, { useMemo, useState } from "react";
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
import { WakeupHistoryList, WakeupTaskEditorDialog } from "./WakeupPanelParts";

export interface WakeupPanelProps {
  readonly platform: string;
  readonly snapshot: PlatformSnapshot;
}

export const WakeupPanel: React.FC<WakeupPanelProps> = ({ platform, snapshot }) => {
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
    setTaskName(`${displayName} 定时唤醒`);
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

  const deleteWakeupTask = async (id: string) => {
    setBusyWakeupId(id);
    try {
      await env.backend.call("ai.deleteWakeupTask", { platform, id });
      await loadPlatform(platform, true);
    } catch (error) {
      showMoteHaloToast(error instanceof Error ? error.message : "唤醒任务操作失败");
    } finally {
      setBusyWakeupId(null);
    }
  };

  const runWakeupNow = async (id: string) => {
    setBusyWakeupId(id);
    try {
      await env.backend.call("ai.runWakeupTaskNow", { id });
      await loadPlatform(platform, true);
    } catch (error) {
      showMoteHaloToast(error instanceof Error ? error.message : "唤醒任务操作失败");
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
        showMoteHaloToast(error instanceof Error ? error.message : "保存唤醒任务失败");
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
                  {displayName} 定时与重置后唤醒任务
                </h3>
                {!snapshot.globalSettings.wakeupRiskAccepted && (
                  <MoteHaloBadge tone="warning">首次启用需确认</MoteHaloBadge>
                )}
              </div>
              <p className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                按每日时间点或在配额重置点到达后自动执行轻量巡检与窗口预热，提前启动下一轮 5h 计费周期。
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
              {showHistory ? "收起记录" : "执行记录"}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              icon={<Plus size={12} />}
              data-testid="wakeup-create-btn"
              onClick={openCreateTask}
            >
              新建唤醒任务
            </MoteHaloButton>
          </div>
        </div>

        {scopedTasks.length === 0 ? (
          <div
            className="rounded-[11px] px-4 py-8 text-center text-xs"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            暂无 {displayName} 唤醒任务。点击右上角「新建唤醒任务」配置每日定时或重置后触发。
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {scopedTasks.map((t) => {
              const busy = busyWakeupId === t.id;
              return (
                <div
                  key={t.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-[11px] px-3 py-2.5 text-xs"
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                        {t.name}
                      </span>
                      <MoteHaloBadge tone={t.mode === "on_reset" ? "purple" : "accent"}>
                        {t.mode === "on_reset" ? "重置后触发" : `定时 ${(t.times ?? []).join(" / ") || "--"}`}
                      </MoteHaloBadge>
                      <MoteHaloBadge tone="neutral">
                        {t.accountIds && t.accountIds.length > 0 ? `${t.accountIds.length} 个账号` : "全部账号"}
                      </MoteHaloBadge>
                      {t.lastStatus && (
                        <MoteHaloBadge
                          tone={
                            t.lastStatus === "running"
                              ? "neutral"
                              : t.lastStatus === "ok"
                                ? "success"
                                : t.lastStatus === "partial"
                                  ? "warning"
                                  : "danger"
                          }
                        >
                          {t.lastStatus === "running"
                            ? "唤醒中"
                            : t.lastStatus === "ok"
                              ? "上次成功"
                              : t.lastStatus === "partial"
                                ? "部分成功"
                                : "上次失败"}
                        </MoteHaloBadge>
                      )}
                    </div>
                    {t.lastSummary && (
                      <div className="mt-1 truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {formatShortDateTime(t.lastRunAt)} · {t.lastSummary}
                      </div>
                    )}
                  </div>

                  <div className="flex shrink-0 items-center gap-1.5">
                    <MoteHaloSwitch
                      checked={t.enabled}
                      ariaLabel={`启用 ${t.name}`}
                      onChange={(nextEnabled) => {
                        const toggle = () =>
                          upsertWakeupTask({
                            id: t.id,
                            platform: t.platform,
                            name: t.name,
                            enabled: nextEnabled,
                            mode: t.mode,
                            times: t.times,
                            accountIds: t.accountIds,
                            model: t.model,
                          }).catch((error) => {
                            showMoteHaloToast(error instanceof Error ? error.message : "更新唤醒任务失败");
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
                      onClick={() => void runWakeupNow(t.id)}
                    >
                      立即执行
                    </MoteHaloButton>
                    <MoteHaloIconButton size="sm" title="编辑任务" aria-label="编辑任务" onClick={() => openEditTask(t)}>
                      <Edit3 size={12} />
                    </MoteHaloIconButton>
                    <MoteHaloIconButton
                      size="sm"
                      variant="danger"
                      title="删除任务"
                      aria-label="删除任务"
                      disabled={busy}
                      onClick={() => void deleteWakeupTask(t.id)}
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
        title="启用后台唤醒任务说明"
        description="定时或重置后唤醒功能会在后台自动向平台配额接口发起轻量轮询与状态刷新。请合理控制触发频率，避免高频请求触发上游风控。确认启用后本次选择将被记住。"
        confirmLabel="已知晓风险并启用"
        onCancel={() => setPendingRiskAction(null)}
        onConfirm={() => {
          const act = pendingRiskAction;
          setPendingRiskAction(null);
          if (act) {
            void updateGlobalSettings({
              ...snapshot.globalSettings,
              wakeupRiskAccepted: true,
            }).then(() => act());
          }
        }}
      />
    </div>
  );
};
