import React, { useMemo, useState } from "react";
import { AlarmClock, Edit3, History, Loader2, Play, Plus, Trash2 } from "lucide-react";
import { useAppEnvironment, useRpcQuery, useTraceBool } from "@mote/app-desktop-ipc";
import {
  MoteBadge,
  MoteButton,
  MoteConfirmDialog,
  MoteDialogFrame,
  MoteInlineFeedback,
  MoteIconButton,
  MoteInput,
  MoteSwitch,
  showMoteToast,
} from "@mote/core-design-system";
import {
  AITraceKeys,
  formatShortDateTime,
  maskIdentity,
  useAIPlatformPlugin,
  useAIStore,
  type PlatformSnapshot,
  type WakeupHistoryEntry,
  type WakeupTask,
} from "@mote/ai-sdk";

export interface WakeupPanelProps {
  readonly platform: string;
  readonly snapshot: PlatformSnapshot;
}

export const WakeupPanel: React.FC<WakeupPanelProps> = ({ platform, snapshot }) => {
  const env = useAppEnvironment();
  const plugin = useAIPlatformPlugin(platform);
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const [showHistory, setShowHistory] = useTraceBool(AITraceKeys.aiAutomationShowHistory);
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
  const accent = plugin?.brandColorLight ?? snapshot.descriptor.brandColorLight ?? "var(--mote-accent)";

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

  const historyQuery = useRpcQuery("ai.listWakeupHistory", { platform }, {
    queryKey: ["ai.listWakeupHistory", platform, scopedTasks.map(t => [t.id, t.lastRunAt, t.lastStatus])],
    enabled: showHistory && supportsWakeup,
    networkMode: "always",
    staleTime: 0,
    select: (entries) => entries.slice(0, 50) as WakeupHistoryEntry[],
  });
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
      showMoteToast(error instanceof Error ? error.message : "唤醒任务操作失败");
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
      showMoteToast(error instanceof Error ? error.message : "唤醒任务操作失败");
    } finally {
      setBusyWakeupId(null);
    }
  };

  const times = taskTimes.split(/[,，\s]+/).filter(Boolean);
  const invalidTimes = taskMode === "schedule" &&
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
        showMoteToast(error instanceof Error ? error.message : "保存唤醒任务失败");
      } finally {
        setSavingTask(false);
      }
    };

    if (taskEnabled) {
      runWithRiskConfirmation(execute);
    } else {
      await execute();
    }
  };

  return (
    <div className="flex flex-col gap-3.5" data-testid={`wakeup-panel-${platform}`}>
      <section
        className="flex flex-col gap-3 rounded-[14px] p-4"
        style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <AlarmClock size={15} style={{ color: accent }} />
            <div>
              <div className="flex items-center gap-2">
                <h3 className="text-[13px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                  {displayName} 定时与重置后唤醒任务
                </h3>
                {!snapshot.globalSettings.wakeupRiskAccepted && (
                  <MoteBadge tone="warning">首次启用需确认</MoteBadge>
                )}
              </div>
              <p className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                按每日时间点或在配额重置点到达后自动执行轻量巡检与窗口预热，提前启动下一轮 5h 计费周期。
              </p>
            </div>
          </div>
          <div className="flex items-center gap-1.5">
            <MoteButton
              size="sm"
              variant="secondary"
              icon={<History size={12} />}
              onClick={() => setShowHistory((v) => !v)}
            >
              {showHistory ? "收起记录" : "执行记录"}
            </MoteButton>
            <MoteButton
              size="sm"
              variant="primary"
              icon={<Plus size={12} />}
              data-testid="wakeup-create-btn"
              onClick={openCreateTask}
            >
              新建唤醒任务
            </MoteButton>
          </div>
        </div>

        {scopedTasks.length === 0 ? (
          <div
            className="rounded-[11px] px-4 py-8 text-center text-xs"
            style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-tertiary)" }}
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
                  style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {t.name}
                      </span>
                      <MoteBadge tone={t.mode === "on_reset" ? "purple" : "accent"}>
                        {t.mode === "on_reset" ? "重置后触发" : `定时 ${(t.times ?? []).join(" / ") || "--"}`}
                      </MoteBadge>
                      <MoteBadge tone="neutral">
                        {t.accountIds && t.accountIds.length > 0 ? `${t.accountIds.length} 个账号` : "全部账号"}
                      </MoteBadge>
                      {t.lastStatus && (
                        <MoteBadge
                          tone={
                            t.lastStatus === "running" ? "neutral" : t.lastStatus === "ok"
                              ? "success"
                              : t.lastStatus === "partial"
                                ? "warning"
                                : "danger"
                          }
                        >
                          {t.lastStatus === "running" ? "唤醒中" : t.lastStatus === "ok" ? "上次成功" : t.lastStatus === "partial" ? "部分成功" : "上次失败"}
                        </MoteBadge>
                      )}
                    </div>
                    {t.lastSummary && (
                      <div className="mt-1 truncate text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                        {formatShortDateTime(t.lastRunAt)} · {t.lastSummary}
                      </div>
                    )}
                  </div>

                  <div className="flex shrink-0 items-center gap-1.5">
                    <MoteSwitch
                      checked={t.enabled}
                      ariaLabel={`启用 ${t.name}`}
                      onChange={(nextEnabled) => {
                        const exec = async () => {
                          await upsertWakeupTask({
                            id: t.id,
                            platform: t.platform,
                            name: t.name,
                            enabled: nextEnabled,
                            mode: t.mode,
                            times: t.times,
                            accountIds: t.accountIds,
                            model: t.model,
                          });
                        };
                        const toggle = () => exec().catch((error) => {
                          showMoteToast(error instanceof Error ? error.message : "更新唤醒任务失败");
                        });
                        if (nextEnabled) runWithRiskConfirmation(toggle);
                        else void toggle();
                      }}
                    />
                    <MoteButton
                      size="sm"
                      variant="secondary"
                      disabled={busy}
                      icon={busy ? <Loader2 size={11} className="animate-spin" /> : <Play size={11} />}
                      onClick={() => void runWakeupNow(t.id)}
                    >
                      立即执行
                    </MoteButton>
                    <MoteIconButton size="sm" title="编辑任务" aria-label="编辑任务" onClick={() => openEditTask(t)}>
                      <Edit3 size={12} />
                    </MoteIconButton>
                    <MoteIconButton
                      size="sm"
                      variant="danger"
                      title="删除任务"
                      aria-label="删除任务"
                      disabled={busy}
                      onClick={() => void deleteWakeupTask(t.id)}
                    >
                      <Trash2 size={12} />
                    </MoteIconButton>
                  </div>
                </div>
              );
            })}
          </div>
        )}

        {showHistory && (
          <div className="flex flex-col gap-1.5 pt-2" style={{ borderTop: "1px solid var(--mote-border)" }}>
            <div className="text-[11px] font-semibold" style={{ color: "var(--mote-text-secondary)" }}>
              最近唤醒历史 ({history.length}/50)
            </div>
            {historyQuery.isLoading ? (
              <Loader2 className="animate-spin" size={14} aria-label="读取唤醒记录" />
            ) : historyQuery.isError ? (
              <p role="alert">唤醒记录读取失败，请收起后重试。</p>
            ) : history.length === 0 ? (
              <div className="py-4 text-center text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                暂无执行记录
              </div>
            ) : (
              <div className="flex max-h-[200px] flex-col gap-1 overflow-y-auto pr-1">
                {history.map((h) => (
                  <div
                    key={h.id}
                    className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-[11px]"
                    style={{ backgroundColor: "var(--mote-surface-subtle)" }}
                  >
                    <div className="min-w-0 truncate">
                      <span className="font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {h.taskName}
                      </span>
                      <span className="ml-2" style={{ color: "var(--mote-text-secondary)" }}>
                        {h.summary}
                      </span>
                    </div>
                    <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
                      {formatShortDateTime(h.executedAt)} ({h.durationMs}ms)
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </section>

      <MoteDialogFrame
        open={taskDialogOpen}
        onClose={() => setTaskDialogOpen(false)}
        title={editingTaskId ? "编辑唤醒任务" : "新建唤醒任务"}
        subtitle="按计划时间或窗口重置到达后触发后台轻量配额探针"
        size="sm"
        fixedHeight="450px"
        footer={
          <div className="flex w-full items-center justify-between gap-3">
            <MoteInlineFeedback
              message={invalidTimes ? "请输入有效的 24 小时时间" : ""}
              tone="danger"
              testId="wakeup-task-times-error"
              title="请输入有效的 24 小时时间，例如 08:00, 13:30"
            />
            <div className="flex shrink-0 items-center gap-2">
              <MoteButton variant="secondary" onClick={() => setTaskDialogOpen(false)}>
                取消
              </MoteButton>
              <MoteButton variant="primary" disabled={savingTask || !taskName.trim() || invalidTimes} onClick={() => void submitTask()}>
                {savingTask ? "保存中..." : "保存任务"}
              </MoteButton>
            </div>
          </div>
        }
      >
        <div className="flex flex-col gap-3 text-xs">
          <label className="flex flex-col gap-1">
            <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>任务名称</span>
            <MoteInput value={taskName} onChange={(e) => setTaskName(e.target.value)} placeholder="如：早间 08:00 预热" />
          </label>

          <div className="flex flex-col gap-1">
            <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>触发模式</span>
            <div className="flex items-center gap-2">
              {(
                [
                  { id: "schedule", label: "每日定时 (HH:MM)" },
                  { id: "on_reset", label: "窗口重置后自动触发" },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setTaskMode(opt.id)}
                  className="h-8 flex-1 rounded-[8px] text-xs font-medium cursor-pointer"
                  style={{
                    backgroundColor: taskMode === opt.id ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                    color: taskMode === opt.id ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                    border: taskMode === opt.id ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
                  }}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>

          {taskMode === "schedule" && (
            <label className="flex flex-col gap-1">
              <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>
                触发时间点（逗号分隔 24 小时制 HH:MM）
              </span>
              <MoteInput aria-invalid={invalidTimes} value={taskTimes} onChange={(e) => setTaskTimes(e.target.value)} placeholder="07:30, 13:00, 18:30" />
            </label>
          )}

          <div className="flex flex-col gap-1">
            <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>
              作用账号（留空表示该平台全部可用账号）
            </span>
            <div
              className="flex max-h-[120px] flex-col gap-1 overflow-y-auto rounded-[9px] p-2"
              style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
            >
              {wakeupAccountOptions.length === 0 ? (
                <span style={{ color: "var(--mote-text-tertiary)" }}>暂无可选账号</span>
              ) : (
                wakeupAccountOptions.map((o) => {
                  const checked = taskAccountIds.includes(o.id);
                  return (
                    <label key={o.id} className="flex cursor-pointer items-center gap-2 py-0.5">
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() =>
                          setTaskAccountIds((prev) =>
                            checked ? prev.filter((id) => id !== o.id) : [...prev, o.id],
                          )
                        }
                        className="h-3.5 w-3.5 accent-[var(--mote-accent)]"
                      />
                      <span className="truncate">{o.label}</span>
                    </label>
                  );
                })
              )}
            </div>
          </div>

          <div className="flex items-center justify-between pt-1">
            <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>保存后立即启用</span>
            <MoteSwitch checked={taskEnabled} onChange={setTaskEnabled} ariaLabel="保存后立即启用" />
          </div>
        </div>
      </MoteDialogFrame>

      <MoteConfirmDialog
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
