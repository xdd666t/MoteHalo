import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import {
  formatCentsUSD,
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  type PlatformOverviewBodyContext,
} from "@motehalo/ai-sdk";
import type { CursorPayload, CursorQuota } from "./types";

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
        className={`flex items-center gap-0.5 truncate font-mono ${compact ? "text-[9px]" : "text-[10px]"}`}
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <Clock size={compact ? 8 : 9} className="shrink-0 opacity-75" />
        <span className="truncate">{hint}</span>
      </div>
    </div>
  );
};

export const ActiveCursorSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CursorPayload, CursorQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isBanned = account.status === "banned" || account.status === "disabled";
  const plan = (q?.planLabel || q?.planBadge || p.membershipType || "FREE").toUpperCase();
  const walletHint =
    q?.credits?.balanceCents !== undefined ? `钱包 ${formatCentsUSD(q.credits.balanceCents)}` : "";

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(account.identity || p.name || p.authId, privacyMode)}
        </span>
        <MoteHaloBadge tone={isBanned ? "danger" : planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniCell
          label={q.allowancePeriod === "weekly" ? "周窗口" : "月窗口"}
          pct={q.isUnlimited ? 100 : q.remainingPercent}
          hint={
            walletHint ||
            (q.allowanceResetAt && q.allowanceResetAt > nowMs
              ? `${formatRemainingDuration(q.allowanceResetAt, nowMs)}后重置`
              : "正常")
          }
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {walletHint || "尚未拉取配额，点击右上角刷新"}
        </div>
      )}
    </div>
  );
};

export const FloatingCursorBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CursorPayload, CursorQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isBanned = account.status === "banned" || account.status === "disabled";
  const plan = (q?.planLabel || q?.planBadge || p.membershipType || "FREE").toUpperCase();
  const walletHint =
    q?.credits?.balanceCents !== undefined ? `钱包 ${formatCentsUSD(q.credits.balanceCents)}` : "";

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(account.identity || p.name || p.authId, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title="正在刷新配额"
              aria-label="正在刷新配额"
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={isBanned ? "danger" : planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniCell
          label={q.allowancePeriod === "weekly" ? "周窗口" : "月窗口"}
          pct={q.isUnlimited ? 100 : q.remainingPercent}
          hint={
            walletHint ||
            (q.allowanceResetAt && q.allowanceResetAt > nowMs
              ? `${formatRemainingDuration(q.allowanceResetAt, nowMs)}后重置`
              : "正常")
          }
          compact
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {walletHint || "待刷新配额"}
        </div>
      )}
    </>
  );
};
