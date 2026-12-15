import React from "react";
import { Copy, FileText, FolderOpen, Info, Loader2, RotateCcw, ShieldAlert } from "lucide-react";
import { MoteBadge, MoteButton, MoteSwitch, showMoteToast } from "@mote/core-design-system";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import {
  formatShortDateTime,
  maskIdentity,
  type AutoSwitchEventSummary,
  type AutoSwitchRuntimeView,
} from "@mote/ai-sdk";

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
      return { tone: "neutral", label: "已重置" };
    case "switched":
      return { tone: "success", label: "已切号" };
    case "storm_tripped":
      return { tone: "danger", label: "熔断退避" };
    case "verify_failed":
      return { tone: "warning", label: "验活跳过" };
    case "deferred":
      return { tone: "warning", label: "已暂缓" };
    default:
      return { tone: "neutral", label: "已拦截" };
  }
}

export const AutoSwitchStormBanner: React.FC<{
  readonly view?: AutoSwitchRuntimeView;
  readonly resetting: boolean;
  readonly onReset: () => void;
}> = ({ view, resetting, onReset }) => {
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
        backgroundColor: "var(--mote-warning-soft)",
        border: "1px solid var(--mote-warning)",
        color: "var(--mote-text-primary)",
      }}
    >
      <div className="flex min-w-0 flex-1 items-start gap-2">
        <ShieldAlert size={14} className="mt-0.5 shrink-0" style={{ color: "var(--mote-warning)" }} />
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5 font-semibold">
            <span>
              {paused
                ? "自动切号已暂停"
                : retry
                  ? "操作未确认，冷却后至多重试一次"
                  : view.state === "refresh_blocked"
                    ? "暂缓自动切号"
                    : "防重启风暴熔断退避中"}
            </span>
            {(retry || view.stormActive) && !paused && (
              <MoteBadge tone="warning">
                {retry ? "复查" : `第 ${level} 档`} · 剩 {formatCompactDuration(view.cooldownRemainingSec)}
              </MoteBadge>
            )}
          </div>
          <div className="mt-0.5 text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
            {view.guardDetail || view.stormReason || "短时连续自动重启已达阈值，已自动拉长冷却以保护客户端；可排查后手动解除。"}
          </div>
        </div>
      </div>
      {(paused || view.stormActive) && (
        <MoteButton
          size="sm"
          variant="secondary"
          disabled={resetting}
          data-testid="guard-reset-storm-btn"
          icon={resetting ? <Loader2 size={11} className="animate-spin" /> : <RotateCcw size={11} />}
          onClick={onReset}
        >
          {paused ? "检查后重置保护" : "立即解除熔断"}
        </MoteButton>
      )}
    </div>
  );
};

export const AutoSwitchLastEventStrip: React.FC<{
  readonly view?: AutoSwitchRuntimeView;
  readonly privacy: boolean;
}> = ({ view, privacy }) => {
  const ev = view?.lastEvent;
  if (!ev || (view?.stormActive && ev.kind === "storm_tripped")) return null;
  const meta = eventToneAndLabel(ev.kind);
  const target = ev.targetTitle ? maskIdentity(ev.targetTitle, privacy) : "";
  return (
    <div
      data-testid="guard-last-event-strip"
      className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-[11px]"
      style={{
        backgroundColor: "var(--mote-surface-subtle)",
        border: "1px solid var(--mote-border)",
      }}
    >
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
        <Info size={12} className="shrink-0" style={{ color: "var(--mote-text-tertiary)" }} />
        <MoteBadge tone={meta.tone}>{meta.label}</MoteBadge>
        {target && (
          <span className="font-medium" style={{ color: "var(--mote-text-primary)" }}>
            {target}
          </span>
        )}
        <span className="min-w-0 truncate" style={{ color: "var(--mote-text-secondary)" }} title={ev.detail || ev.reason}>
          {ev.detail || ev.reason}
        </span>
      </div>
      <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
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
  const env = useAppEnvironment();
  const logDir = logPath ? parentDirOf(logPath) : "";

  const handleCopyPath = async () => {
    if (!logPath) return;
    try {
      await env.backend.call("host.writeClipboard", { text: logPath });
      showMoteToast("已复制排障日志路径");
    } catch {
      try {
        await navigator.clipboard?.writeText(logPath);
        showMoteToast("已复制排障日志路径");
      } catch {
        showMoteToast("复制路径失败");
      }
    }
  };

  const handleOpenDir = () => {
    if (!logDir) return;
    void env.backend.call("host.openPath", { path: logDir }).catch(() => {
      showMoteToast("无法打开日志目录");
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
              style={{ color: enabled ? "var(--mote-accent)" : "var(--mote-text-tertiary)" }}
            />
            <span className="whitespace-nowrap" style={{ color: "var(--mote-text-secondary)" }}>
              排障日志收集
            </span>
            <MoteBadge tone={enabled ? "accent" : "neutral"}>{enabled ? "记录中" : "默认关闭"}</MoteBadge>
          </div>
          <MoteSwitch
            checked={enabled}
            ariaLabel="开启自动切号排障日志收集"
            onChange={onToggle}
          />
        </div>
      </div>

      {enabled && logPath && (
        <div
          data-testid="guard-debug-log-pathbar"
          className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2"
          style={{
            backgroundColor: "var(--mote-surface-subtle)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <span
            className="min-w-0 flex-1 truncate font-mono text-[11px]"
            title={logPath}
            style={{ color: "var(--mote-text-secondary)" }}
          >
            {logPath}
          </span>
          <div className="flex shrink-0 items-center gap-1.5">
            <MoteButton
              size="sm"
              variant="ghost"
              data-testid="guard-copy-debug-log-btn"
              icon={<Copy size={11} />}
              onClick={() => void handleCopyPath()}
            >
              复制
            </MoteButton>
            <MoteButton
              size="sm"
              variant="secondary"
              data-testid="guard-open-debug-log-dir-btn"
              icon={<FolderOpen size={11} />}
              onClick={handleOpenDir}
            >
              打开目录
            </MoteButton>
          </div>
        </div>
      )}
    </div>
  );
};
