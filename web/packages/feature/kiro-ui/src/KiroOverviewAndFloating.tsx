import "./locales/zh-CN";
import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { useTraceState } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloInput, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCredits,
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  type PlatformImportTabExtraContext,
  type PlatformOverviewBodyContext,
} from "@motehalo/ai-sdk";
import { KIROTraceKeys } from "./generated/traceKeys";
import type { KiroPayload, KiroQuota } from "./types";

const MiniCell: React.FC<{
  readonly label: string;
  readonly pct: number;
  readonly hint: string;
  readonly compact?: boolean;
}> = ({ label, pct, hint, compact = false }) => {
  const tone = quotaTone(pct);
  const color =
    tone === "danger"
      ? "var(--motehalo-danger)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : "var(--motehalo-text-primary)";
  return (
    <div
      className={
        compact
          ? "flex flex-col gap-1 rounded-[7px] px-2 py-1"
          : "flex flex-col gap-1 rounded-[8px] px-2.5 py-1.5"
      }
      style={{
        backgroundColor: compact ? "var(--motehalo-surface-subtle)" : "var(--motehalo-surface)",
      }}
    >
      <div
        className={`flex items-center justify-between gap-1 ${compact ? "text-[10px]" : "text-[11px]"}`}
      >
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

export const ActiveKiroSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<KiroPayload, KiroQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isBanned = account.status === "banned" || account.status === "disabled";
  const plan = (q?.planName || q?.planTier || "FREE").toUpperCase();

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(account.identity || p.userId, privacyMode)}
        </span>
        <MoteHaloBadge tone={isBanned ? "danger" : planBadgeTone(plan)}>
          {isBanned ? t("kiro:common.suspended") : plan}
        </MoteHaloBadge>
      </div>
      {q?.hasCredits ? (
        <MiniCell
          label={`Prompt Credits (${formatCredits(q.creditsRemaining)}/${formatCredits(q.creditsTotal)})`}
          pct={q.remainingPercent}
          hint={
            q.usageResetAt && q.usageResetAt > nowMs
              ? t("kiro:common.resetIn", { wait: formatRemainingDuration(q.usageResetAt, nowMs) })
              : t("kiro:common.normal")
          }
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {isBanned ? p.statusReason || t("kiro:overview.floatingSuspended") : t("kiro:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingKiroBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<KiroPayload, KiroQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isBanned = account.status === "banned" || account.status === "disabled";
  const plan = (q?.planName || q?.planTier || "FREE").toUpperCase();

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(account.identity || p.userId, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title={t("kiro:common.refreshingQuota")}
              aria-label={t("kiro:common.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={isBanned ? "danger" : planBadgeTone(plan)}>
          {isBanned ? t("kiro:common.suspended") : plan}
        </MoteHaloBadge>
      </div>
      {q?.hasCredits ? (
        <MiniCell
          label={`Credits ${formatCredits(q.creditsRemaining)}/${formatCredits(q.creditsTotal)}`}
          pct={q.remainingPercent}
          hint={
            q.usageResetAt && q.usageResetAt > nowMs
              ? t("kiro:common.resetIn", { wait: formatRemainingDuration(q.usageResetAt, nowMs) })
              : t("kiro:common.normal")
          }
          compact
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {isBanned ? t("kiro:common.accountSuspended") : t("kiro:overview.floatingPending")}
        </div>
      )}
    </>
  );
};

type KiroOAuthMode = "google" | "github" | "builder_id" | "idc";

const KiroModeOptions: readonly { readonly id: KiroOAuthMode; readonly label: string }[] = [
  { id: "google", label: "Google" },
  { id: "github", label: "GitHub" },
  { id: "builder_id", label: "AWS Builder ID" },
  { id: "idc", label: "Enterprise IdC" },
];

const normalizeKiroOAuthMode = (raw: string): KiroOAuthMode =>
  raw === "github" || raw === "builder_id" || raw === "idc" ? raw : "google";

export const KiroOAuthConfigExtra: React.FC<{ readonly ctx: PlatformImportTabExtraContext }> = ({
  ctx,
}) => {
  useAppLocale();
  const [mode, setMode] = useTraceState<KiroOAuthMode>(
    KIROTraceKeys.kiroOauthMode,
    normalizeKiroOAuthMode,
  );
  const region = typeof ctx.oauthExtra?.region === "string" ? ctx.oauthExtra.region : "us-east-1";
  const startUrl = typeof ctx.oauthExtra?.startUrl === "string" ? ctx.oauthExtra.startUrl : "";

  const selectMode = (next: KiroOAuthMode) => {
    setMode(next);
    const backendMode =
      next === "builder_id" ? "builder_id" : next === "idc" ? "enterprise" : "social";
    ctx.onChangeOAuthMode?.(backendMode);
    if (next === "builder_id" || next === "idc") {
      ctx.onChangeOAuthExtra?.({ region: region || "us-east-1", startUrl });
    }
  };

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("kiro:overview.authModeLabel")}
        </span>
        {KiroModeOptions.map((opt) => (
          <button
            key={opt.id}
            type="button"
            onClick={() => selectMode(opt.id)}
            className="h-6 cursor-pointer rounded-full px-2.5 text-[11px] font-medium transition-colors"
            style={{
              backgroundColor: mode === opt.id ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
              color: mode === opt.id ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: mode === opt.id ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            {opt.label}
          </button>
        ))}
      </div>
      {(mode === "builder_id" || mode === "idc") && (
        <div className="grid grid-cols-2 gap-2">
          <MoteHaloInput
            value={region}
            onChange={(e) => ctx.onChangeOAuthExtra?.({ region: e.target.value })}
            placeholder={t("kiro:overview.regionPlaceholder")}
          />
          {mode === "idc" && (
            <MoteHaloInput
              value={startUrl}
              onChange={(e) => ctx.onChangeOAuthExtra?.({ startUrl: e.target.value })}
              placeholder="Enterprise Start URL (https://...)"
            />
          )}
        </div>
      )}
    </div>
  );
};
