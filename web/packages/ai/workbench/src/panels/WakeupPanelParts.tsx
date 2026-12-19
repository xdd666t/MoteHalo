import React from "react";
import { Loader2 } from "lucide-react";
import {
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloInlineFeedback,
  MoteHaloInput,
  MoteHaloSwitch,
} from "@motehalo/core-design-system";
import { formatShortDateTime, type WakeupHistoryEntry } from "@motehalo/ai-sdk";

export interface WakeupHistoryListProps {
  readonly isLoading: boolean;
  readonly isError: boolean;
  readonly history: readonly WakeupHistoryEntry[];
}

export const WakeupHistoryList: React.FC<WakeupHistoryListProps> = ({
  isLoading,
  isError,
  history,
}) => (
  <div className="flex flex-col gap-1.5 pt-2" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
    <div className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
      最近唤醒历史 ({history.length}/50)
    </div>
    {isLoading ? (
      <Loader2 className="animate-spin" size={14} aria-label="读取唤醒记录" />
    ) : isError ? (
      <p role="alert">唤醒记录读取失败，请收起后重试。</p>
    ) : history.length === 0 ? (
      <div className="py-4 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        暂无执行记录
      </div>
    ) : (
      <div className="flex max-h-[200px] flex-col gap-1 overflow-y-auto pr-1">
        {history.map((h) => (
          <div
            key={h.id}
            className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-[11px]"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
          >
            <div className="min-w-0 truncate">
              <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {h.taskName}
              </span>
              <span className="ml-2" style={{ color: "var(--motehalo-text-secondary)" }}>
                {h.summary}
              </span>
            </div>
            <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {formatShortDateTime(h.executedAt)} ({h.durationMs}ms)
            </span>
          </div>
        ))}
      </div>
    )}
  </div>
);

export interface WakeupTaskEditorDialogProps {
  readonly open: boolean;
  readonly editingTaskId?: string;
  readonly taskName: string;
  readonly taskMode: "schedule" | "on_reset";
  readonly taskTimes: string;
  readonly taskEnabled: boolean;
  readonly taskAccountIds: readonly string[];
  readonly accountOptions: readonly { readonly id: string; readonly label: string }[];
  readonly invalidTimes: boolean;
  readonly savingTask: boolean;
  readonly onClose: () => void;
  readonly onChangeName: (v: string) => void;
  readonly onChangeMode: (v: "schedule" | "on_reset") => void;
  readonly onChangeTimes: (v: string) => void;
  readonly onChangeEnabled: (v: boolean) => void;
  readonly onToggleAccountId: (id: string) => void;
  readonly onSubmit: () => void;
}

export const WakeupTaskEditorDialog: React.FC<WakeupTaskEditorDialogProps> = ({
  open,
  editingTaskId,
  taskName,
  taskMode,
  taskTimes,
  taskEnabled,
  taskAccountIds,
  accountOptions,
  invalidTimes,
  savingTask,
  onClose,
  onChangeName,
  onChangeMode,
  onChangeTimes,
  onChangeEnabled,
  onToggleAccountId,
  onSubmit,
}) => (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title={editingTaskId ? "编辑唤醒任务" : "新建唤醒任务"}
    subtitle="按计划时间或窗口重置到达后触发后台轻量配额探针"
    size="sm"
    fixedHeight="450px"
    footer={
      <div className="flex w-full items-center justify-between gap-3">
        <MoteHaloInlineFeedback
          message={invalidTimes ? "请输入有效的 24 小时时间" : ""}
          tone="danger"
          testId="wakeup-task-times-error"
          title="请输入有效的 24 小时时间，例如 08:00, 13:30"
        />
        <div className="flex shrink-0 items-center gap-2">
          <MoteHaloButton variant="secondary" onClick={onClose}>
            取消
          </MoteHaloButton>
          <MoteHaloButton variant="primary" disabled={savingTask || !taskName.trim() || invalidTimes} onClick={onSubmit}>
            {savingTask ? "保存中..." : "保存任务"}
          </MoteHaloButton>
        </div>
      </div>
    }
  >
    <div className="flex flex-col gap-3 text-xs">
      <label className="flex flex-col gap-1">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>任务名称</span>
        <MoteHaloInput value={taskName} onChange={(e) => onChangeName(e.target.value)} placeholder="如：早间 08:00 预热" />
      </label>

      <div className="flex flex-col gap-1">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>触发模式</span>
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
              onClick={() => onChangeMode(opt.id)}
              className="h-8 flex-1 rounded-[8px] text-xs font-medium cursor-pointer"
              style={{
                backgroundColor: taskMode === opt.id ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                color: taskMode === opt.id ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                border: taskMode === opt.id ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
              }}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      {taskMode === "schedule" && (
        <label className="flex flex-col gap-1">
          <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            触发时间点（逗号分隔 24 小时制 HH:MM）
          </span>
          <MoteHaloInput
            aria-invalid={invalidTimes}
            value={taskTimes}
            onChange={(e) => onChangeTimes(e.target.value)}
            placeholder="07:30, 13:00, 18:30"
          />
        </label>
      )}

      <div className="flex flex-col gap-1">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          作用账号（留空表示该平台全部可用账号）
        </span>
        <div
          className="flex max-h-[120px] flex-col gap-1 overflow-y-auto rounded-[9px] p-2"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          {accountOptions.length === 0 ? (
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>暂无可选账号</span>
          ) : (
            accountOptions.map((o) => {
              const checked = taskAccountIds.includes(o.id);
              return (
                <label key={o.id} className="flex cursor-pointer items-center gap-2 py-0.5">
                  <input
                    type="checkbox"
                    checked={checked}
                    onChange={() => onToggleAccountId(o.id)}
                    className="h-3.5 w-3.5 accent-[var(--motehalo-accent)]"
                  />
                  <span className="truncate">{o.label}</span>
                </label>
              );
            })
          )}
        </div>
      </div>

      <div className="flex items-center justify-between pt-1">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>保存后立即启用</span>
        <MoteHaloSwitch checked={taskEnabled} onChange={onChangeEnabled} ariaLabel="保存后立即启用" />
      </div>
    </div>
  </MoteHaloDialogFrame>
);
