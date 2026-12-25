import "./locales/zh-CN";
import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  type PlatformOverviewBodyContext,
} from "@motehalo/ai-sdk";
import type { CopilotPayload, CopilotQuota } from "./types";

const MiniMetricCell: React.FC<{
  readonly label: string;
  readonly pct: number;
  readonly hint: string;
  readonly compact?: boolean;
}> = ({ label, pct, hint, compact }) => {
  const tone = quotaTone(pct);
  const color =
    tone === "danger"
      ? "var(--motehalo-danger)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : "var(--motehalo-text-primary)";
  return (
    <div
      className={compact ? "flex flex-col gap-1 rounded-[7px] px-2 py-1" : "flex flex-col gap-1 rounded-[8px] px-2.5 py-1.5"}
      style={{ backgroundColor: compact ? "var(--motehalo-surface-subtle)" : "var(--motehalo-surface)" }}
    >
      <div className={`flex items-center justify-between gap-1 ${compact ? "text-[10px]" : "text-[11px]"}`}>
        <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
          {label}
        </span>
        <span className="font-mono font-bold tabular-nums" style={{ color }}>
          {pct}%
        </span>
      </div>
      <MoteHaloProgressBar percent={pct} tone={tone} height={3} />
      <div
        className={`flex items-center gap-0.5 truncate font-sans tabular-nums ${compact ? "text-[10px] leading-[14px]" : "text-[10.5px] leading-[15px]"}`}
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <Clock size={compact ? 8 : 9} className="shrink-0 opacity-75" />
        <span className="truncate">{hint}</span>
      </div>
    </div>
  );
};

export const ActiveCopilotSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CopilotPayload, CopilotQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase();
  const resetHint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("copilot:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })
      : t("copilot:common.normal");

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {maskIdentity(p.githubLogin || account.identity, privacyMode)}
        </span>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniMetricCell
          label={q.premium?.hasData ? t("copilot:overview.premiumModels") : t("copilot:overview.copilotQuota")}
          pct={q.isUnlimited ? 100 : q.premium?.hasData ? q.premium.percentage : q.remainingPercent}
          hint={resetHint}
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("copilot:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingCopilotBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CopilotPayload, CopilotQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase();
  const resetHint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("copilot:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })
      : t("copilot:common.normal");

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(p.githubLogin || account.identity, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title={t("copilot:common.refreshingQuota")}
              aria-label={t("copilot:common.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniMetricCell
          label={q.premium?.hasData ? t("copilot:overview.premiumModels") : "Copilot"}
          pct={q.isUnlimited ? 100 : q.premium?.hasData ? q.premium.percentage : q.remainingPercent}
          hint={resetHint}
          compact
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("copilot:common.pendingRefreshQuota")}
        </div>
      )}
    </>
  );
};
