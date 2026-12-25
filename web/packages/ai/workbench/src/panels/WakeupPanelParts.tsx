import React from "react";
import { Loader2 } from "lucide-react";
import {
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloInlineFeedback,
  MoteHaloInput,
  MoteHaloSwitch,
} from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
}) => {
  useAppLocale();
  return (
  <div className="flex flex-col gap-1.5 pt-2" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
    <div className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
      {t("aiWorkbench:wakeup.historyTitle", { count: history.length })}
    </div>
    {isLoading ? (
      <Loader2 className="animate-spin" size={14} aria-label={t("aiWorkbench:wakeup.historyLoadingAria")} />
    ) : isError ? (
      <p role="alert">{t("aiWorkbench:wakeup.historyError")}</p>
    ) : history.length === 0 ? (
      <div className="py-4 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiWorkbench:wakeup.historyEmpty")}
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
};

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
}) => {
  useAppLocale();
  return (
  <MoteHaloDialogFrame
    open={open}
    onClose={onClose}
    title={editingTaskId ? t("aiWorkbench:wakeup.editorEditTitle") : t("aiWorkbench:wakeup.editorCreateTitle")}
    subtitle={t("aiWorkbench:wakeup.editorSubtitle")}
    size="sm"
    fixedHeight="450px"
    footer={
      <div className="flex w-full items-center justify-between gap-3">
        <MoteHaloInlineFeedback
          message={invalidTimes ? t("aiWorkbench:wakeup.invalidTimeShort") : ""}
          tone="danger"
          testId="wakeup-task-times-error"
          title={t("aiWorkbench:wakeup.invalidTimeTitle")}
        />
        <div className="flex shrink-0 items-center gap-2">
          <MoteHaloButton variant="secondary" onClick={onClose}>
            {t("aiWorkbench:wakeup.cancel")}
          </MoteHaloButton>
          <MoteHaloButton variant="primary" disabled={savingTask || !taskName.trim() || invalidTimes} onClick={onSubmit}>
            {savingTask ? t("aiWorkbench:wakeup.saving") : t("aiWorkbench:wakeup.saveTask")}
          </MoteHaloButton>
        </div>
      </div>
    }
  >
    <div className="flex flex-col gap-3 text-xs">
      <label className="flex flex-col gap-1">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:wakeup.nameLabel")}</span>
        <MoteHaloInput value={taskName} onChange={(e) => onChangeName(e.target.value)} placeholder={t("aiWorkbench:wakeup.namePlaceholder")} />
      </label>

      <div className="flex flex-col gap-1">
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:wakeup.modeLabel")}</span>
        <div className="flex items-center gap-2">
          {(
            [
              { id: "schedule", label: t("aiWorkbench:wakeup.modeScheduleLabel") },
              { id: "on_reset", label: t("aiWorkbench:wakeup.modeOnResetLabel") },
            ] as const
          ).map((opt) => (
            <button
              key={opt.id}
              type="button"
              onClick={() => onChangeMode(opt.id)}
              className="h-8 flex-1 rounded-[8px] text-xs font-medium cursor-pointer"
              style={{
                backgroundColor: taskMode === opt.id ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                color: taskMode === opt.id ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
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
            {t("aiWorkbench:wakeup.timesLabel")}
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
          {t("aiWorkbench:wakeup.accountsLabel")}
        </span>
        <div
          className="flex max-h-[120px] flex-col gap-1 overflow-y-auto rounded-[9px] p-2"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          {accountOptions.length === 0 ? (
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiWorkbench:wakeup.noAccountsHint")}</span>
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
        <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:wakeup.enableAfterSave")}</span>
        <MoteHaloSwitch checked={taskEnabled} onChange={onChangeEnabled} ariaLabel={t("aiWorkbench:wakeup.enableAfterSave")} />
      </div>
    </div>
  </MoteHaloDialogFrame>
  );
};
