import React from "react";
import { AlertCircle, CheckCircle2, Loader2, Maximize2, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import { maskIdentity, useAIStore, type SwitchSessionState } from "@motehalo/ai-sdk";
import { ProgressBanner } from "./components/ProgressBanner";

const MinimizedSwitchPill: React.FC<{
  readonly session: SwitchSessionState;
  readonly privacyMode: boolean;
  readonly onRestore: () => void;
  readonly onDismiss: () => void;
}> = ({ session, privacyMode, onRestore, onDismiss }) => {
  useAppLocale();
  const running = session.status === "running";
  const failed = session.status === "failed";
  const color = failed ? "var(--motehalo-danger)" : running ? "var(--motehalo-accent)" : "var(--motehalo-success)";
  const bg = failed ? "var(--motehalo-danger-soft)" : running ? "var(--motehalo-accent-soft)" : "var(--motehalo-success-soft)";
  const label = maskIdentity(session.accountLabel, privacyMode);
  const custom = session.customTitles;
  const statusTitle = running
    ? custom?.minimizedRunning || t("aiWorkbench:banner.minimizedRunning")
    : failed
      ? custom?.minimizedFailed || t("aiWorkbench:banner.minimizedFailed")
      : custom?.minimizedCompleted || t("aiWorkbench:banner.minimizedCompleted");

  return (
    <div
      data-testid="aihub-switch-minimized-pill"
      role="status"
      aria-live="polite"
      className="motehalo-animate-panel pointer-events-auto flex w-[332px] max-w-[calc(100vw-32px)] items-center justify-between gap-2 rounded-[14px] px-3 py-2.5 backdrop-blur-md"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border-strong)",
        boxShadow: "var(--motehalo-shadow-float)",
      }}
    >
      <button
        type="button"
        onClick={onRestore}
        className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 text-left"
      >
        <span
          className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
          style={{ backgroundColor: bg, color }}
        >
          {running ? (
            <Loader2 size={14} className="animate-spin" />
          ) : failed ? (
            <AlertCircle size={14} />
          ) : (
            <CheckCircle2 size={14} />
          )}
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[12.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {statusTitle} · {label}
          </span>
          <span className="block truncate text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {session.detail || session.message || t("aiWorkbench:banner.clickForDetails")}
          </span>
        </span>
      </button>

      <div className="flex shrink-0 items-center gap-1">
        <button
          type="button"
          aria-label={t("aiWorkbench:banner.expandSwitchDialog")}
          title={t("aiWorkbench:banner.expandDetails")}
          onClick={onRestore}
          className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-[7px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <Maximize2 size={12} />
        </button>
        {!running && (
          <button
            type="button"
            aria-label={t("aiWorkbench:banner.dismissSwitchHint")}
            onClick={onDismiss}
            className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-[7px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <X size={12} />
          </button>
        )}
      </div>
    </div>
  );
};

export const AIProgressBannerHost: React.FC = () => {
  const progress = useAIStore((s) => s.progress);
  const checkinProgress = useAIStore((s) => s.checkinProgress);
  const switchSession = useAIStore((s) => s.switchSession);
  const clearCheckinProgress = useAIStore((s) => s.clearCheckinProgress);
  const restoreSwitchSession = useAIStore((s) => s.restoreSwitchSession);
  const dismissSwitchSession = useAIStore((s) => s.dismissSwitchSession);
  const privacyMode = useAIStore((s) => s.overview?.globalSettings.privacyMode ?? false);
  const clearProgress = useAIStore((s) => s.clearProgress);
  const cancelTask = useAIStore((s) => s.cancelTask);

  return (
    <div className="pointer-events-none fixed bottom-4 right-4 z-40 flex flex-col items-end gap-2">
      {switchSession && switchSession.minimized && (
        <MinimizedSwitchPill
          session={switchSession}
          privacyMode={privacyMode}
          onRestore={restoreSwitchSession}
          onDismiss={dismissSwitchSession}
        />
      )}
      {/* 签到浮层固定在刷新浮层上方：两条通道独立，互不挤占 */}
      <ProgressBanner progress={checkinProgress} privacyMode={privacyMode} onDismiss={clearCheckinProgress} />
      <ProgressBanner
        progress={progress}
        privacyMode={privacyMode}
        onDismiss={clearProgress}
        onCancel={(taskId) => void cancelTask(taskId).catch(() => {})}
      />
    </div>
  );
};
