import React, { useState } from "react";
import { AlertCircle, Ban, Check, CheckCircle2, ChevronDown, ChevronUp, Clock, Eye, EyeOff, Loader2, RefreshCw, Square, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { maskIdentity, type ProgressEvent, type ProgressFailureItem, type ProgressTrack } from "@motehalo/ai-sdk";

const KindLabelKey: Record<string, string> = {
  import_refresh: "aiWorkbench:banner.kindImportRefresh",
  refresh_all: "aiWorkbench:banner.kindRefreshAll",
  batch_refresh: "aiWorkbench:banner.kindRefreshAll",
  batch_checkin: "aiWorkbench:banner.kindBatchCheckin",
  switch_account: "aiWorkbench:banner.kindSwitch",
  switch: "aiWorkbench:banner.kindSwitch",
  install_cli: "aiWorkbench:banner.kindInstallCli",
};

function resolveKindLabel(kind: string): string {
  return t(KindLabelKey[kind] ?? "aiWorkbench:banner.kindBackground");
}

const CancellableKinds = new Set(["refresh_all", "batch_refresh", "batch_checkin"]);

function computePercent(completed: number, total: number): number {
  if (total <= 0) return 0;
  return Math.max(0, Math.min(100, Math.round((completed / total) * 100)));
}

function trackBarColor(track: ProgressTrack): string {
  if (track.status === "completed") {
    return track.failed > 0 ? "var(--motehalo-warning)" : "var(--motehalo-success)";
  }
  if (track.status === "running") {
    return "var(--motehalo-accent)";
  }
  return "var(--motehalo-text-tertiary)";
}

const ProgressTrackRow: React.FC<{
  readonly track: ProgressTrack;
  readonly isActive: boolean;
  readonly privacyMode: boolean;
}> = ({ track, isActive, privacyMode }) => {
  useAppLocale();
  const trackKey = track.key ?? track.platform ?? "track";
  const isVisible = trackKey === "visible";
  const isRunning = track.status === "running";
  const isDone = track.status === "completed";
  const isSkipped = track.status === "skipped";
  const isPending = track.status === "pending";
  const isCancelled = track.status === "cancelled";
  const completed = track.completed ?? track.done ?? 0;
  const pct = isDone ? 100 : computePercent(completed, track.total);
  const fillColor = trackBarColor(track);

  const iconColor = isRunning
    ? "var(--motehalo-accent)"
    : isDone
      ? track.failed > 0
        ? "var(--motehalo-warning)"
        : "var(--motehalo-success)"
      : "var(--motehalo-text-tertiary)";

  const TrackIcon = isVisible ? Eye : EyeOff;
  const rawActiveLabel = track.currentLabel ?? track.currentKey ?? "";
  const activeLabel = rawActiveLabel ? maskIdentity(rawActiveLabel, privacyMode) : "";

  return (
    <div
      data-testid={`aihub-progress-track-${trackKey}`}
      data-status={track.status}
      className="flex flex-col gap-1.5 rounded-[10px] px-2.5 py-2 transition-all duration-200"
      style={{
        backgroundColor: isRunning || isActive ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
        border:
          isRunning || isActive
            ? "1px solid var(--motehalo-accent-ring)"
            : isSkipped
              ? "1px dashed var(--motehalo-border)"
              : "1px solid var(--motehalo-border)",
        opacity: isSkipped ? 0.78 : 1,
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <TrackIcon size={12} strokeWidth={1.9} className="shrink-0" style={{ color: iconColor }} />
          <span
            className="truncate text-[11.5px] font-medium"
            style={{ color: isSkipped || isPending ? "var(--motehalo-text-secondary)" : "var(--motehalo-text-primary)" }}
          >
            {track.label || (isVisible ? t("aiWorkbench:banner.trackVisible") : t("aiWorkbench:banner.trackHidden"))}
          </span>

          {isRunning && (
            <span
              className="inline-flex shrink-0 items-center gap-1 rounded-full px-1.5 py-[1px] text-[10px] font-medium"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-accent-text)",
              }}
            >
              <span className="h-1.5 w-1.5 rounded-full animate-pulse" style={{ backgroundColor: "var(--motehalo-accent)" }} />
              {t("aiWorkbench:banner.trackRunning")}
            </span>
          )}
          {isPending && (
            <span
              className="inline-flex shrink-0 items-center gap-1 rounded-full px-1.5 py-[1px] text-[10px]"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              <Clock size={9} strokeWidth={2} />
              {t("aiWorkbench:banner.trackPending")}
            </span>
          )}
          {isCancelled && (
            <span
              className="inline-flex shrink-0 items-center rounded-full px-1.5 py-[1px] text-[10px]"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              {t("aiWorkbench:banner.trackCancelled")}
            </span>
          )}
          {isDone && (
            <span
              className="inline-flex shrink-0 items-center gap-0.5 rounded-full px-1.5 py-[1px] text-[10px] font-medium"
              style={{
                backgroundColor: track.failed > 0 ? "var(--motehalo-warning-soft)" : "var(--motehalo-success-soft)",
                color: track.failed > 0 ? "var(--motehalo-warning)" : "var(--motehalo-success)",
              }}
            >
              <Check size={9} strokeWidth={2.4} />
              {track.failed > 0 ? t("aiWorkbench:banner.trackFailedCount", { count: track.failed }) : t("aiWorkbench:banner.trackCompleted")}
            </span>
          )}
          {isSkipped && (
            <span
              className="inline-flex shrink-0 items-center rounded-full px-1.5 py-[1px] text-[10px]"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              {isVisible ? t("aiWorkbench:banner.trackNoMatch") : t("aiWorkbench:banner.trackNoHidden")}
            </span>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] tabular-nums">
          <span
            className="font-medium"
            style={{ color: isSkipped || isPending ? "var(--motehalo-text-tertiary)" : "var(--motehalo-text-primary)" }}
          >
            {completed}/{track.total}
          </span>
          {!isSkipped && (
            <span className="w-[30px] text-right" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {pct}%
            </span>
          )}
        </div>
      </div>

      <div
        role="progressbar"
        aria-label={track.label || (isVisible ? t("aiWorkbench:banner.trackVisible") : t("aiWorkbench:banner.trackHidden"))}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
        className="w-full overflow-hidden rounded-full"
        style={{
          height: isRunning ? 5 : 4,
          backgroundColor: isRunning ? "var(--motehalo-surface)" : "var(--motehalo-border)",
        }}
      >
        <div
          className={`h-full rounded-full transition-[width,background-color] duration-300 ease-out${isRunning && pct === 0 ? " animate-pulse" : ""}`}
          style={{
            width: isRunning && pct === 0 ? "8%" : `${pct}%`,
            backgroundColor: fillColor,
            boxShadow: isRunning ? "0 0 8px var(--motehalo-accent-ring)" : undefined,
          }}
        />
      </div>

      {isRunning && activeLabel && (
        <div
          className="flex items-center gap-1.5 text-[10.5px] leading-tight"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <Loader2 size={10} className="shrink-0 animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="truncate">{activeLabel}</span>
        </div>
      )}
    </div>
  );
};

const ProgressFailureList: React.FC<{
  readonly taskId: string;
  readonly failedCount: number;
  readonly failures: readonly ProgressFailureItem[];
  readonly defaultOpen: boolean;
  readonly privacyMode: boolean;
}> = ({ taskId, failedCount, failures, defaultOpen, privacyMode }) => {
  useAppLocale();
  // @ephemeral-state: 浮层进度卡片单次任务失败明细展开状态，随任务结束丢弃
  const [toggled, setToggled] = useState<Readonly<Record<string, boolean>>>({});
  const expanded = toggled[taskId] ?? defaultOpen;
  if (failures.length === 0) return null;
  const shownCount = Math.max(failedCount, failures.length);
  return (
    <div className="px-3 pb-2.5" data-testid="aihub-progress-failures">
      <button
        type="button"
        aria-expanded={expanded}
        data-testid="aihub-progress-failures-toggle"
        onClick={() => setToggled((prev) => ({ ...prev, [taskId]: !expanded }))}
        className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2 py-1 text-[10.5px] font-medium transition-colors"
        style={{
          backgroundColor: "var(--motehalo-danger-soft)",
          color: "var(--motehalo-danger-text)",
        }}
      >
        <span>{t("aiWorkbench:banner.failuresSummary", { count: shownCount })}</span>
        {expanded ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
      </button>
      {expanded && (
        <ul
          className="mt-1.5 flex max-h-[112px] flex-col gap-1 overflow-y-auto rounded-[8px] p-2 text-[10.5px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          {failures.map((item, idx) => (
            <li key={`${item.label}-${idx}`} className="flex flex-col gap-0.5 leading-snug">
              <span className="truncate font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {maskIdentity(item.label, privacyMode)}
              </span>
              <span className="break-words" style={{ color: "var(--motehalo-text-secondary)" }}>
                {item.reason}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
};

export const ProgressBanner: React.FC<{
  readonly progress: ProgressEvent | null;
  readonly privacyMode?: boolean;
  readonly onDismiss: () => void;
  readonly onCancel?: (taskId: string) => void;
}> = ({ progress, privacyMode = false, onDismiss, onCancel }) => {
  useAppLocale();
  if (!progress || progress.kind.startsWith("install_") || progress.kind === "usage_recovery") return null;

  const cancelled = progress.status === "cancelled";
  const allFailed = progress.status === "failed";
  const done = progress.status === "completed" || allFailed || cancelled;
  const cancelLabel = progress.kind === "batch_checkin" ? t("aiWorkbench:banner.cancelCheckin") : t("aiWorkbench:banner.cancelRefresh");
  const cancellable = !done && Boolean(onCancel) && CancellableKinds.has(progress.kind);
  const completed = progress.completed ?? progress.done ?? 0;
  const pct = done && progress.status === "completed" ? 100 : computePercent(completed, progress.total);
  const hasDualTracks = Boolean(progress.tracks && progress.tracks.length > 0);
  const overallColor = cancelled
    ? "var(--motehalo-text-tertiary)"
    : allFailed
      ? "var(--motehalo-danger)"
      : done
        ? progress.failed > 0
          ? "var(--motehalo-warning)"
          : "var(--motehalo-success)"
        : "var(--motehalo-accent)";
  const badgeBg = cancelled
    ? "var(--motehalo-surface-subtle)"
    : allFailed
      ? "var(--motehalo-danger-soft)"
      : done
        ? progress.failed > 0
          ? "var(--motehalo-warning-soft)"
          : "var(--motehalo-success-soft)"
        : "var(--motehalo-accent-soft)";
  const rawCurrent = progress.currentLabel ?? progress.label ?? progress.message ?? "";
  const maskedCurrent = rawCurrent ? maskIdentity(rawCurrent, privacyMode) : "";
  const failures = progress.failures ?? [];

  return (
    <div
      data-testid="aihub-progress-banner"
      role="status"
      aria-live="polite"
      className="motehalo-animate-panel pointer-events-auto flex w-[332px] max-w-[calc(100vw-32px)] flex-col overflow-hidden rounded-[14px] backdrop-blur-md"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border-strong)",
        boxShadow: "var(--motehalo-shadow-float)",
      }}
    >
      {/* 顶部极细全局进度光带 */}
      <div className="h-[2px] w-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
        <div
          className="h-full transition-[width,background-color] duration-300 ease-out"
          style={{ width: `${pct}%`, backgroundColor: overallColor }}
        />
      </div>

      {/* 标题与总览统计 */}
      <div className="flex items-center justify-between gap-2 px-3 pt-2.5 pb-2">
        <div className="flex min-w-0 items-center gap-2">
          {cancellable ? (
            <button
              type="button"
              data-testid="aihub-progress-cancel"
              aria-label={cancelLabel}
              title={cancelLabel}
              onClick={() => onCancel?.(progress.taskId)}
              className="group relative flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:brightness-95"
              style={{ backgroundColor: badgeBg, color: overallColor }}
            >
              <Loader2 size={22} strokeWidth={1.6} className="absolute animate-spin opacity-60" />
              <Square size={9} strokeWidth={0} fill="currentColor" className="transition-transform group-hover:scale-110" />
            </button>
          ) : (
            <div
              className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[8px]"
              style={{ backgroundColor: badgeBg, color: overallColor }}
            >
              {cancelled ? (
                <Ban size={13} strokeWidth={2} />
              ) : done ? (
                progress.failed > 0 || progress.status === "failed" ? (
                  <AlertCircle size={13} strokeWidth={2} />
                ) : (
                  <CheckCircle2 size={13} strokeWidth={2} />
                )
              ) : (
                <RefreshCw size={12} strokeWidth={2} className="animate-spin" />
              )}
            </div>
          )}
          <div className="flex min-w-0 items-center gap-1.5">
            <span className="truncate text-[12.5px] font-semibold tracking-[-0.01em]" style={{ color: "var(--motehalo-text-primary)" }}>
              {resolveKindLabel(progress.kind)}
            </span>
            <span
              className="shrink-0 rounded-full px-1.5 py-[1px] font-mono text-[10.5px] font-medium tabular-nums"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-secondary)",
              }}
            >
              {completed}/{progress.total}
            </span>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5 font-mono text-[10.5px] tabular-nums">
          {cancelled && <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiWorkbench:banner.cancelledBadge")}</span>}
          {(progress.succeeded > 0 || (done && !cancelled && !allFailed && !(progress.failed > 0 && progress.succeeded === 0) && !progress.already)) && (
            <span style={{ color: "var(--motehalo-success-text)" }}>
              {progress.succeeded}
              {progress.kind === "batch_checkin" ? t("aiWorkbench:banner.suffixNewCheckin") : t("aiWorkbench:banner.suffixSuccess")}
            </span>
          )}
          {(progress.already ?? 0) > 0 && (
            <span style={{ color: "var(--motehalo-accent-text)" }}>{progress.already}{t("aiWorkbench:banner.suffixAlready")}</span>
          )}
          {progress.failed > 0 && <span style={{ color: "var(--motehalo-danger-text)" }}>{progress.failed}{t("aiWorkbench:banner.suffixFailed")}</span>}
          <button
            type="button"
            aria-label={t("aiWorkbench:banner.closeProgressAria")}
            onClick={onDismiss}
            className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-[7px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <X size={12} strokeWidth={2} />
          </button>
        </div>
      </div>

      {/* 双轨进度主体 / 单轨降级展示 */}
      {hasDualTracks ? (
        <div className="flex flex-col gap-2 px-3 pb-3">
          {progress.tracks!.map((track, idx) => {
            const tk = track.key ?? track.platform ?? String(idx);
            return (
              <ProgressTrackRow
                key={tk}
                track={track}
                isActive={progress.activeTrack === tk}
                privacyMode={privacyMode}
              />
            );
          })}
        </div>
      ) : (
        <div className="flex flex-col gap-1.5 px-3 pb-3">
          {maskedCurrent && !done && (
            <div className="flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              <Loader2 size={10} className="shrink-0 animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
              <span className="truncate">{maskedCurrent}</span>
            </div>
          )}
          <div
            role="progressbar"
            aria-label={resolveKindLabel(progress.kind)}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={pct}
            className="h-[5px] w-full overflow-hidden rounded-full"
            style={{ backgroundColor: "var(--motehalo-border)" }}
          >
            <div
              className="h-full rounded-full transition-[width,background-color] duration-300 ease-out"
              style={{
                width: `${pct}%`,
                backgroundColor: overallColor,
                boxShadow: !done && pct > 0 ? "0 0 8px var(--motehalo-accent-ring)" : undefined,
              }}
            />
          </div>
        </div>
      )}

      {failures.length > 0 && (
        <ProgressFailureList
          taskId={progress.taskId}
          failedCount={progress.failed}
          failures={failures}
          defaultOpen={allFailed}
          privacyMode={privacyMode}
        />
      )}
    </div>
  );
};
