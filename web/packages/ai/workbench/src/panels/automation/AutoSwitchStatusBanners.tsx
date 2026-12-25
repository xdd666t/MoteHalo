import React from "react";
import { Copy, FileText, FolderOpen, Info, Loader2, RotateCcw, ShieldAlert } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import {
  formatShortDateTime,
  maskIdentity,
  type AutoSwitchEventSummary,
  type AutoSwitchRuntimeView,
} from "@motehalo/ai-sdk";

function formatCompactDuration(sec?: number): string {
  if (!sec || sec <= 0) return "0s";
  if (sec < 60) return `${sec}s`;
  const mins = Math.floor(sec / 60);
  const rem = sec % 60;
  return rem > 0 ? `${mins}m${rem}s` : `${mins}m`;
}

function parentDirOf(filePath: string): string {
  const trimmed = filePath.trim();
  const idx = Math.max(trimmed.lastIndexOf("\\"), trimmed.lastIndexOf("/"));
  return idx > 0 ? trimmed.slice(0, idx) : trimmed;
}

function eventToneAndLabel(kind: AutoSwitchEventSummary["kind"]): {
  readonly tone: "success" | "warning" | "danger" | "neutral";
  readonly label: string;
} {
  switch (kind) {
    case "reset":
      return { tone: "neutral", label: t("aiWorkbench:automation.eventReset") };
    case "switched":
      return { tone: "success", label: t("aiWorkbench:automation.eventSwitched") };
    case "storm_tripped":
      return { tone: "danger", label: t("aiWorkbench:automation.eventStormTripped") };
    case "verify_failed":
      return { tone: "warning", label: t("aiWorkbench:automation.eventVerifyFailed") };
    case "deferred":
      return { tone: "warning", label: t("aiWorkbench:automation.eventDeferred") };
    default:
      return { tone: "neutral", label: t("aiWorkbench:automation.eventBlocked") };
  }
}

export const AutoSwitchStormBanner: React.FC<{
  readonly view?: AutoSwitchRuntimeView;
  readonly resetting: boolean;
  readonly onReset: () => void;
}> = ({ view, resetting, onReset }) => {
  useAppLocale();
  if (!view?.enabled) return null;
  const paused = view.state === "paused";
  const retry = view.state === "retry_wait";
  if (!view.stormActive && !paused && !retry && view.state !== "refresh_blocked") return null;
  const level = view.stormLevel && view.stormLevel > 0 ? view.stormLevel : 1;
  return (
    <div
      data-testid="guard-storm-banner"
      className="flex flex-wrap items-center justify-between gap-2.5 rounded-[10px] px-3 py-2.5 text-xs"
      style={{
        backgroundColor: "var(--motehalo-warning-soft)",
        border: "1px solid var(--motehalo-warning)",
        color: "var(--motehalo-text-primary)",
      }}
    >
      <div className="flex min-w-0 flex-1 items-start gap-2">
        <ShieldAlert size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-warning)" }} />
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5 font-semibold">
            <span>
              {paused
                ? t("aiWorkbench:automation.stormPausedTitle")
                : retry
                  ? t("aiWorkbench:automation.stormRetryTitle")
                  : view.state === "refresh_blocked"
                    ? t("aiWorkbench:automation.stormRefreshBlockedTitle")
                    : t("aiWorkbench:automation.stormActiveTitle")}
            </span>
            {(retry || view.stormActive) && !paused && (
              <MoteHaloBadge tone="warning">
                {retry ? t("aiWorkbench:automation.stormBadgeRetry") : t("aiWorkbench:automation.stormBadgeLevel", { level })}
                {t("aiWorkbench:automation.stormBadgeRemaining", { time: formatCompactDuration(view.cooldownRemainingSec) })}
              </MoteHaloBadge>
            )}
          </div>
          <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {view.guardDetail || view.stormReason || t("aiWorkbench:automation.stormFallbackDetail")}
          </div>
        </div>
      </div>
      {(paused || view.stormActive) && (
        <MoteHaloButton
          size="sm"
          variant="secondary"
          disabled={resetting}
          data-testid="guard-reset-storm-btn"
          icon={resetting ? <Loader2 size={11} className="animate-spin" /> : <RotateCcw size={11} />}
          onClick={onReset}
        >
          {paused ? t("aiWorkbench:automation.stormResetPausedBtn") : t("aiWorkbench:automation.stormResetActiveBtn")}
        </MoteHaloButton>
      )}
    </div>
  );
};

export const AutoSwitchLastEventStrip: React.FC<{
  readonly view?: AutoSwitchRuntimeView;
  readonly privacy: boolean;
}> = ({ view, privacy }) => {
  useAppLocale();
  const ev = view?.lastEvent;
  if (!ev || (view?.stormActive && ev.kind === "storm_tripped")) return null;
  const meta = eventToneAndLabel(ev.kind);
  const target = ev.targetTitle ? maskIdentity(ev.targetTitle, privacy) : "";
  return (
    <div
      data-testid="guard-last-event-strip"
      className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-[11px]"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
        <Info size={12} className="shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
        <MoteHaloBadge tone={meta.tone}>{meta.label}</MoteHaloBadge>
        {target && (
          <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {target}
          </span>
        )}
        <span className="min-w-0 truncate" style={{ color: "var(--motehalo-text-secondary)" }} title={ev.detail || ev.reason}>
          {ev.detail || ev.reason}
        </span>
      </div>
      <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {formatShortDateTime(ev.atMs)}
      </span>
    </div>
  );
};

export const AutoSwitchDebugLogRow: React.FC<{
  readonly enabled: boolean;
  readonly logPath?: string;
  readonly leading?: React.ReactNode;
  readonly onToggle: (next: boolean) => void;
}> = ({ enabled, logPath, leading, onToggle }) => {
  useAppLocale();
  const env = useAppEnvironment();
  const logDir = logPath ? parentDirOf(logPath) : "";

  const handleCopyPath = async () => {
    if (!logPath) return;
    try {
      await env.backend.call("host.writeClipboard", { text: logPath });
      showMoteHaloToast(t("aiWorkbench:automation.copiedLogPath"));
    } catch {
      try {
        await navigator.clipboard?.writeText(logPath);
        showMoteHaloToast(t("aiWorkbench:automation.copiedLogPath"));
      } catch {
        showMoteHaloToast(t("aiWorkbench:automation.copyPathFailed"));
      }
    }
  };

  const handleOpenDir = () => {
    if (!logDir) return;
    void env.backend.call("host.openPath", { path: logDir }).catch(() => {
      showMoteHaloToast(t("aiWorkbench:automation.openLogDirFailed"));
    });
  };

  return (
    <div className="flex flex-col gap-2.5" data-testid="guard-debug-log-row">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 text-xs">
        {leading && <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1.5">{leading}</div>}
        <div className="flex items-center gap-2.5">
          <div className="flex min-w-0 items-center gap-1.5">
            <FileText
              size={12}
              className="shrink-0"
              style={{ color: enabled ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}
            />
            <span className="whitespace-nowrap" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("aiWorkbench:automation.debugLogLabel")}
            </span>
            <MoteHaloBadge tone={enabled ? "accent" : "neutral"}>{enabled ? t("aiWorkbench:automation.debugLogOn") : t("aiWorkbench:automation.debugLogOff")}</MoteHaloBadge>
          </div>
          <MoteHaloSwitch
            checked={enabled}
            ariaLabel={t("aiWorkbench:automation.debugLogAria")}
            onChange={onToggle}
          />
        </div>
      </div>

      {enabled && logPath && (
        <div
          data-testid="guard-debug-log-pathbar"
          className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <span
            className="min-w-0 flex-1 truncate font-mono text-[11px]"
            title={logPath}
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {logPath}
          </span>
          <div className="flex shrink-0 items-center gap-1.5">
            <MoteHaloButton
              size="sm"
              variant="ghost"
              data-testid="guard-copy-debug-log-btn"
              icon={<Copy size={11} />}
              onClick={() => void handleCopyPath()}
            >
              {t("aiWorkbench:automation.copyBtn")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="secondary"
              data-testid="guard-open-debug-log-dir-btn"
              icon={<FolderOpen size={11} />}
              onClick={handleOpenDir}
            >
              {t("aiWorkbench:automation.openDirBtn")}
            </MoteHaloButton>
          </div>
        </div>
      )}
    </div>
  );
};
