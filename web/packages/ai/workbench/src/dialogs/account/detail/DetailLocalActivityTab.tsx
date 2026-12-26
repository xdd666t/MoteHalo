import React from "react";
import { AlertTriangle, ArrowLeftRight, BarChart3, BellRing, CalendarCheck2, HardDrive, RotateCcw } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AccountLocalActivity } from "@motehalo/ai-sdk";
import { formatDurationZh, formatFullDateTime } from "./riskHelpers";

export interface DetailLocalActivityTabProps {
  readonly loading: boolean;
  readonly isError?: boolean;
  readonly errorMessage?: string;
  readonly onRetry?: () => void;
  readonly activity?: AccountLocalActivity;
}

function switchTriggerBadge(trigger: string): {
  readonly tone: "warning" | "accent" | "neutral";
  readonly label: string;
} {
  switch (trigger) {
    case "external_detected":
      return { tone: "warning", label: t("aiWorkbench:detail.triggerExternal") };
    case "auto":
      return { tone: "accent", label: t("aiWorkbench:detail.triggerAuto") };
    case "rollback":
      return { tone: "warning", label: t("aiWorkbench:detail.triggerRollback") };
    case "tray":
      return { tone: "accent", label: t("aiWorkbench:detail.triggerTray") };
    default:
      return { tone: "neutral", label: t("aiWorkbench:detail.triggerManual") };
  }
}

export const DetailLocalActivityTab: React.FC<DetailLocalActivityTabProps> = ({
  loading,
  isError = false,
  errorMessage,
  onRetry,
  activity,
}) => {
  useAppLocale();
  const switches = activity?.switchHistory ?? [];
  const checkins = activity?.checkinLogs ?? [];
  const wakeups = activity?.wakeupHistory ?? [];
  const usage = activity?.usageSummary;

  if (isError && !activity) {
    return (
      <div
        data-testid="local-activity-error"
        className="flex flex-col items-center justify-center gap-2 rounded-[12px] py-12 text-center"
        style={{
          backgroundColor: "var(--motehalo-danger-soft)",
          border: "1px solid var(--motehalo-danger)",
        }}
      >
        <AlertTriangle size={24} style={{ color: "var(--motehalo-danger-text)" }} />
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-danger-text)" }}>
          {t("aiWorkbench:detail.localLoadErrorTitle")}
        </div>
        {errorMessage && (
          <div className="max-w-[360px] text-[11px] leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
            {errorMessage}
          </div>
        )}
        {onRetry && (
          <MoteHaloButton size="sm" variant="secondary" icon={<RotateCcw size={12} />} onClick={onRetry}>
            {t("aiWorkbench:detail.retryBtn")}
          </MoteHaloButton>
        )}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-3.5" data-testid="account-detail-panel-local">
      {isError && (
        <div
          data-testid="local-activity-error-banner"
          className="flex items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-warning-soft)",
            border: "1px solid var(--motehalo-warning)",
            color: "var(--motehalo-warning-text)",
          }}
        >
          <span className="truncate">{errorMessage || t("aiWorkbench:detail.localLoadErrorTitle")}</span>
          {onRetry && (
            <MoteHaloButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={onRetry}>
              {t("aiWorkbench:detail.retryBtn")}
            </MoteHaloButton>
          )}
        </div>
      )}
      <div
        className="flex items-center gap-2 rounded-[10px] px-3 py-2 text-[11px]"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          color: "var(--motehalo-text-secondary)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <HardDrive size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
        <span>{t("aiWorkbench:detail.localOnlyNotice")}</span>
      </div>

      {/* 本机用量统计摘要 */}
      <section
        className="flex flex-col gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          <BarChart3 size={13} />
          <span>{t("aiWorkbench:detail.usageSummaryTitle")}</span>
        </div>
        {usage ? (
          <div className="grid grid-cols-3 gap-2.5">
            <LocalMetricBox label={t("aiWorkbench:detail.usageCostLabel")} value={`$${usage.costUsd.toFixed(2)}`} />
            <LocalMetricBox
              label={t("aiWorkbench:detail.usageReqLabel")}
              value={`${t("aiWorkbench:detail.usageReqValue", { count: usage.requestCount })}${usage.errorCount > 0 ? t("aiWorkbench:detail.usageReqErrSuffix", { errors: usage.errorCount }) : ""}`}
            />
            <LocalMetricBox
              label={t("aiWorkbench:detail.usageTokensLabel")}
              value={
                usage.totalTokens >= 1_000_000
                  ? `${(usage.totalTokens / 1_000_000).toFixed(2)}M`
                  : usage.totalTokens >= 1_000
                    ? `${(usage.totalTokens / 1_000).toFixed(1)}K`
                    : String(usage.totalTokens)
              }
            />
          </div>
        ) : (
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {loading ? t("aiWorkbench:detail.usageLoading") : t("aiWorkbench:detail.usageEmpty")}
          </div>
        )}
      </section>

      {/* 本机切号记录 */}
      <section
        className="flex flex-col gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            <ArrowLeftRight size={13} />
            <span>{t("aiWorkbench:detail.switchHistoryTitle", { count: switches.length })}</span>
          </div>
        </div>
        {switches.length === 0 ? (
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:detail.switchHistoryEmpty")}
          </div>
        ) : (
          <div className="flex flex-col gap-1.5">
            {switches.slice(0, 12).map((item) => {
              const badge = switchTriggerBadge(item.trigger);
              return (
              <div
                key={item.id}
                className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-[11px]"
                style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
              >
                <div className="flex min-w-0 items-center gap-1.5">
                  <MoteHaloBadge tone={badge.tone}>{badge.label}</MoteHaloBadge>
                  <span className="truncate" style={{ color: "var(--motehalo-text-primary)" }}>
                    {item.reason || item.writtenTarget || t("aiWorkbench:detail.switchReasonFallback")}
                  </span>
                </div>
                <span className="shrink-0 font-mono text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {formatFullDateTime(item.createdAt).slice(5, 16)}
                </span>
              </div>
              );
            })}
          </div>
        )}
      </section>

      {/* 签到与唤醒记录 */}
      <div className="grid grid-cols-2 gap-3">
        <section
          className="flex flex-col gap-2 rounded-[12px] p-3.5"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            <CalendarCheck2 size={13} />
            <span>{t("aiWorkbench:detail.recentCheckinsTitle", { count: checkins.length })}</span>
          </div>
          {checkins.length === 0 ? (
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:detail.recentCheckinsEmpty")}
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              {checkins.slice(0, 6).map((c) => (
                <div
                  key={c.id}
                  className="flex items-center justify-between gap-1.5 rounded-[8px] px-2 py-1.5 text-[11px]"
                  style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
                >
                  <span className="truncate" style={{ color: "var(--motehalo-text-primary)" }}>
                    {c.message || c.status}
                  </span>
                  <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {formatFullDateTime(c.createdAt).slice(5, 16)}
                  </span>
                </div>
              ))}
            </div>
          )}
        </section>

        <section
          className="flex flex-col gap-2 rounded-[12px] p-3.5"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            <BellRing size={13} />
            <span>{t("aiWorkbench:detail.recentWakeupsTitle", { count: wakeups.length })}</span>
          </div>
          {wakeups.length === 0 ? (
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:detail.recentWakeupsEmpty")}
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              {wakeups.slice(0, 6).map((w) => (
                <div
                  key={w.id}
                  className="flex items-center justify-between gap-1.5 rounded-[8px] px-2 py-1.5 text-[11px]"
                  style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
                >
                  <span className="truncate" style={{ color: "var(--motehalo-text-primary)" }}>
                    {w.taskName || w.summary}
                    {w.durationMs > 0 ? ` (${formatDurationZh(w.durationMs)})` : ""}
                  </span>
                  <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {formatFullDateTime(w.executedAt).slice(5, 16)}
                  </span>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
};

const LocalMetricBox: React.FC<{ readonly label: string; readonly value: string }> = ({
  label,
  value,
}) => (
  <div
    className="flex flex-col gap-0.5 rounded-[9px] px-2.5 py-2"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
  >
    <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
      {label}
    </span>
    <span className="font-mono text-xs font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
      {value}
    </span>
  </div>
);
