import React, { useEffect, useMemo, useState } from "react";
import {
  AlertCircle,
  AlertTriangle,
  Check,
  CheckCircle2,
  FolderCog,
  History,
  Hourglass,
  Loader2,
  Minimize2,
  Network,
  Power,
  RefreshCw,
  Rocket,
  ShieldCheck,
  Square,
  KeyRound,
} from "lucide-react";
import { MoteHaloButton, MoteHaloDialogFrame, useRetainedPresence } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import { maskIdentity, useAIStore, type SwitchProgressStep, type SwitchSessionState } from "@motehalo/ai-sdk";

function formatDurationSec(ms: number): string {
  const safe = Math.max(0, ms);
  if (safe < 1000) return `${safe}ms`;
  return `${(safe / 1000).toFixed(1)}s`;
}

function stepIcon(key: string): React.ReactNode {
  switch (key) {
    case "prepare":
      return <ShieldCheck size={13} strokeWidth={2} />;
    case "start_proxy":
      return <Network size={13} strokeWidth={2} />;
    case "stop_proxy":
      return <Square size={13} strokeWidth={2} />;
    case "stop_client":
      return <Power size={13} strokeWidth={2} />;
    case "write_creds":
      return <KeyRound size={13} strokeWidth={2} />;
    case "cooldown":
      return <Hourglass size={13} strokeWidth={2} />;
    case "launch_client":
      return <Rocket size={13} strokeWidth={2} />;
    default:
      return <CheckCircle2 size={13} strokeWidth={2} />;
  }
}

function resolveStepColors(status: SwitchProgressStep["status"]): {
  badgeBg: string;
  badgeFg: string;
  rowBg: string;
  rowBorder: string;
} {
  switch (status) {
    case "running":
      return {
        badgeBg: "var(--motehalo-accent)",
        badgeFg: "#FFFFFF",
        rowBg: "var(--motehalo-accent-soft)",
        rowBorder: "var(--motehalo-accent-ring)",
      };
    case "done":
      return {
        badgeBg: "var(--motehalo-success-soft)",
        badgeFg: "var(--motehalo-success)",
        rowBg: "transparent",
        rowBorder: "transparent",
      };
    case "warning":
      return {
        badgeBg: "var(--motehalo-warning-soft)",
        badgeFg: "var(--motehalo-warning)",
        rowBg: "var(--motehalo-warning-soft)",
        rowBorder: "var(--motehalo-warning)",
      };
    case "failed":
      return {
        badgeBg: "var(--motehalo-danger-soft)",
        badgeFg: "var(--motehalo-danger)",
        rowBg: "var(--motehalo-danger-soft)",
        rowBorder: "var(--motehalo-danger)",
      };
    default:
      return {
        badgeBg: "var(--motehalo-surface-subtle)",
        badgeFg: "var(--motehalo-text-tertiary)",
        rowBg: "transparent",
        rowBorder: "transparent",
      };
  }
}

const SwitchStepRow: React.FC<{
  readonly step: SwitchProgressStep;
  readonly isLast: boolean;
}> = ({ step, isLast }) => {
  const colors = resolveStepColors(step.status);
  const isRunning = step.status === "running";
  const isPending = step.status === "pending";

  return (
    <div
      data-testid={`switch-step-${step.key}`}
      data-status={step.status}
      className="relative flex gap-3 rounded-[10px] px-2.5 py-2 transition-colors duration-200"
      style={{
        backgroundColor: colors.rowBg,
        border: `1px solid ${colors.rowBorder}`,
      }}
    >
      <div className="relative flex flex-col items-center">
        <span
          className="relative z-[1] inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full transition-colors duration-200"
          style={{ backgroundColor: colors.badgeBg, color: colors.badgeFg }}
        >
          {isRunning ? (
            <Loader2 size={13} strokeWidth={2.2} className="animate-spin" />
          ) : step.status === "done" ? (
            <Check size={13} strokeWidth={2.5} />
          ) : step.status === "failed" ? (
            <AlertCircle size={13} strokeWidth={2.2} />
          ) : step.status === "warning" ? (
            <AlertTriangle size={13} strokeWidth={2.2} />
          ) : (
            stepIcon(step.key)
          )}
        </span>
        {!isLast && (
          <span
            aria-hidden="true"
            className="mt-1 w-[1.5px] flex-1 min-h-[10px] rounded-full transition-colors duration-200"
            style={{
              backgroundColor: step.status === "done" ? "var(--motehalo-success)" : "var(--motehalo-border)",
              opacity: step.status === "done" ? 0.45 : 0.9,
            }}
          />
        )}
      </div>

      <div className="min-w-0 flex-1 pt-0.5">
        <div className="flex items-center justify-between gap-2">
          <span
            className="truncate text-[13px] font-medium leading-5"
            style={{
              color: isPending ? "var(--motehalo-text-tertiary)" : "var(--motehalo-text-primary)",
            }}
          >
            {step.title}
          </span>
          {step.elapsedMs !== undefined && step.elapsedMs > 0 && !isRunning && (
            <span
              className="shrink-0 font-mono text-[11px] tabular-nums"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              {formatDurationSec(step.elapsedMs)}
            </span>
          )}
          {isRunning && (
            <span
              className="inline-flex shrink-0 items-center gap-1 rounded-full px-1.5 py-[1px] text-[10px] font-medium"
              style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-accent-text)" }}
            >
              <span className="h-1.5 w-1.5 rounded-full animate-pulse" style={{ backgroundColor: "var(--motehalo-accent)" }} />
              {t("aiWorkbench:switchProgress.stepRunning")}
            </span>
          )}
        </div>
        {step.detail && (
          <p
            className="mt-0.5 text-[11.5px] leading-[1.45] break-words"
            style={{
              color:
                step.status === "failed"
                  ? "var(--motehalo-danger)"
                  : step.status === "warning"
                    ? "var(--motehalo-warning)"
                    : "var(--motehalo-text-secondary)",
            }}
          >
            {step.detail}
          </p>
        )}
      </div>
    </div>
  );
};

function resolveHeaderMeta(session: SwitchSessionState): {
  title: string;
  icon: React.ReactNode;
  barColor: string;
} {
  const custom = session.customTitles;
  if (session.status === "failed") {
    return {
      title: custom?.failed || t("aiWorkbench:switchProgress.titleFailed"),
      icon: <AlertCircle size={16} strokeWidth={2.1} />,
      barColor: "var(--motehalo-danger)",
    };
  }
  if (session.status === "completed") {
    if (session.warning) {
      return {
        title:
          custom?.completedWarning ||
          (custom?.completed
            ? t("aiWorkbench:switchProgress.titleCompletedWarningSuffix", { title: custom.completed })
            : t("aiWorkbench:switchProgress.titleCompletedWarning")),
        icon: <AlertTriangle size={16} strokeWidth={2.1} />,
        barColor: "var(--motehalo-warning)",
      };
    }
    return {
      title: custom?.completed || t("aiWorkbench:switchProgress.titleCompleted"),
      icon: <CheckCircle2 size={16} strokeWidth={2.1} />,
      barColor: "var(--motehalo-success)",
    };
  }
  return {
    title: custom?.running || t("aiWorkbench:switchProgress.titleRunning"),
    icon: <RefreshCw size={15} strokeWidth={2.1} className="animate-spin" />,
    barColor: "var(--motehalo-accent)",
  };
}

export const SwitchProgressDialog: React.FC = () => {
  useAppLocale();
  const session = useAIStore((s) => s.switchSession);
  const sessionPresence = useRetainedPresence(session, "modal");
  const renderedSession = sessionPresence.value;
  const privacyMode = useAIStore((s) => s.overview?.globalSettings.privacyMode ?? false);
  const minimizeSwitchSession = useAIStore((s) => s.minimizeSwitchSession);
  const dismissSwitchSession = useAIStore((s) => s.dismissSwitchSession);
  const switchAccount = useAIStore((s) => s.switchAccount);
  const openDialog = useAIStore((s) => s.openDialog);

  // @ephemeral-state: 弹窗实时耗时心跳，仅用于当前帧显示，不持久化
  const [nowMs, setNowMs] = useState(() => Date.now());

  const open = Boolean(session && !session.minimized);
  const isRunning = session?.status === "running";
  const hasWarning = Boolean(session?.warning || session?.steps.some((st) => st.status === "warning"));
  const isCleanSuccess = Boolean(session && session.status === "completed" && !hasWarning);

  useEffect(() => {
    if (!open || !session) return;
    setNowMs(Date.now());
    if (!isRunning) return;
    const timer = setInterval(() => {
      setNowMs(Date.now());
    }, 180);
    return () => clearInterval(timer);
  }, [open, session?.startedAtMs, session?.finishedAtMs, isRunning]);

  useEffect(() => {
    if (!open || !isCleanSuccess || !session) return;
    dismissSwitchSession();
  }, [open, isCleanSuccess, session?.finishedAtMs, dismissSwitchSession]);

  const visibleSteps = useMemo(() => {
    if (!renderedSession) return [];
    return renderedSession.steps.filter((st) => st.status !== "skipped");
  }, [renderedSession]);

  if (!sessionPresence.present || !renderedSession) return null;

  const doneCount = visibleSteps.filter((st) => st.status === "done" || st.status === "warning").length;
  const pct =
    renderedSession.status === "completed"
      ? 100
      : visibleSteps.length > 0
        ? Math.max(8, Math.round((doneCount / visibleSteps.length) * 100))
        : 10;

  const elapsedMs = (renderedSession.finishedAtMs ?? nowMs) - renderedSession.startedAtMs;
  const maskedAccount = maskIdentity(renderedSession.accountLabel, privacyMode);
  const header = resolveHeaderMeta(renderedSession);
  const diagnosticText = renderedSession.error || renderedSession.warning || "";
  const needsPathConfig = /(?:路径|\bpath\b)/i.test(diagnosticText); // @i18n-ignore: 匹配中英文路径提示关键字

  const handleCloseRequest = () => {
    if (isRunning) {
      minimizeSwitchSession();
      return;
    }
    dismissSwitchSession();
  };

  const handleRetry = () => {
    if (renderedSession.customRetry) {
      void Promise.resolve(renderedSession.customRetry()).catch(() => {});
      return;
    }
    if (renderedSession.retryOpts) {
      void switchAccount(renderedSession.retryOpts).catch(() => {});
    }
  };

  const footer = (
    <div className="flex w-full items-center justify-between gap-2">
      <div className="min-w-0 flex-1 text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {isRunning ? (
          <span className="truncate block">
            {renderedSession.customTitles?.footerHint || t("aiWorkbench:switchProgress.footerHintDefault")}
          </span>
        ) : null}
      </div>

      <div className="flex shrink-0 items-center gap-2">
        {isRunning && (
          <MoteHaloButton
            variant="secondary"
            size="sm"
            data-testid="switch-progress-minimize"
            onClick={minimizeSwitchSession}
          >
            <Minimize2 size={13} />
            {t("aiWorkbench:switchProgress.minimizeBtn")}
          </MoteHaloButton>
        )}

        {!isRunning && needsPathConfig && (
          <MoteHaloButton
            variant="secondary"
            size="sm"
            onClick={() => {
              dismissSwitchSession();
              openDialog({ kind: "settings", initialTab: "general" });
            }}
          >
            <FolderCog size={13} />
            {t("aiWorkbench:switchProgress.goSetPathBtn")}
          </MoteHaloButton>
        )}

        {renderedSession.status === "failed" && (
          <>
            <MoteHaloButton
              variant="secondary"
              size="sm"
              onClick={() => {
                dismissSwitchSession();
                openDialog({ kind: "history", platform: renderedSession.platform });
              }}
            >
              <History size={13} />
              {t("aiWorkbench:switchProgress.historyBtn")}
            </MoteHaloButton>
            <MoteHaloButton variant="primary" size="sm" data-testid="switch-progress-retry" onClick={handleRetry}>
              <RefreshCw size={13} />
              {t("aiWorkbench:switchProgress.retryBtn")}
            </MoteHaloButton>
          </>
        )}

        {!isRunning && (
          <MoteHaloButton
            variant={renderedSession.status === "failed" ? "secondary" : "primary"}
            size="sm"
            data-testid="switch-progress-close"
            onClick={dismissSwitchSession}
          >
            {t("aiWorkbench:switchProgress.closeBtn")}
          </MoteHaloButton>
        )}
      </div>
    </div>
  );

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={handleCloseRequest}
      title={header.title}
      subtitle={`${renderedSession.platformLabel} · ${maskedAccount}`}
      icon={header.icon}
      size="sm"
      maxWidth="472px"
      dismissible={!isRunning}
      closeOnBackdrop={!isRunning}
      closeOnEscape={!isRunning}
      testId="aihub-switch-progress-dialog"
      footer={footer}
    >
      <div className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-2 text-[11.5px]">
          <span className="truncate font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {renderedSession.detail || renderedSession.message || t("aiWorkbench:switchProgress.runningFallback")}
          </span>
          <span
            className="shrink-0 rounded-full px-2 py-0.5 font-mono text-[11px] tabular-nums"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-secondary)",
            }}
          >
            {t("aiWorkbench:switchProgress.elapsedLabel", { time: formatDurationSec(elapsedMs) })}
          </span>
        </div>

        <div
          role="progressbar"
          aria-label={t("aiWorkbench:switchProgress.progressAria")}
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
              backgroundColor: header.barColor,
              boxShadow: isRunning ? "0 0 8px var(--motehalo-accent-ring)" : undefined,
            }}
          />
        </div>

        <div className="flex flex-col gap-1">
          {visibleSteps.map((step, idx) => (
            <SwitchStepRow key={step.key} step={step} isLast={idx === visibleSteps.length - 1} />
          ))}
        </div>

        {diagnosticText && !isRunning && (
          <div
            data-testid="switch-progress-diagnostic"
            className="rounded-[10px] px-3 py-2 text-[12px] leading-5"
            style={{
              backgroundColor: renderedSession.status === "failed" ? "var(--motehalo-danger-soft)" : "var(--motehalo-warning-soft)",
              color: renderedSession.status === "failed" ? "var(--motehalo-danger)" : "var(--motehalo-warning)",
              border: `1px solid ${renderedSession.status === "failed" ? "var(--motehalo-danger)" : "var(--motehalo-warning)"}`,
            }}
          >
            {diagnosticText}
          </div>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
