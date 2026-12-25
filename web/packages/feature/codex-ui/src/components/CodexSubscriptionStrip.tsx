import "../locales/zh-CN";
import React from "react";
import { CalendarDays, RefreshCw } from "lucide-react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { CodexSubscriptionInfo } from "../codexHelpers";

export interface CodexSubscriptionStripProps {
  readonly accountId: string;
  readonly info: CodexSubscriptionInfo | null;
  readonly showMissingHint?: boolean;
  readonly isRefreshing?: boolean;
  readonly onRefresh?: () => void;
}

const TONE_STYLE: Record<
  CodexSubscriptionInfo["tone"],
  {
    readonly bg: string;
    readonly border: string;
    readonly accent: string;
    readonly label: string;
    readonly statusText: string;
    readonly pillBg: string;
  }
> = {
  active: {
    bg: "color-mix(in srgb, var(--motehalo-success) 8%, var(--motehalo-surface))",
    border: "1px solid color-mix(in srgb, var(--motehalo-success) 20%, transparent)",
    accent: "var(--motehalo-success-text)",
    label: "color-mix(in srgb, var(--motehalo-success-text) 86%, var(--motehalo-text-primary))",
    get statusText() { return t("codex:sub.active"); },
    pillBg: "var(--motehalo-success-soft)",
  },
  warning: {
    bg: "color-mix(in srgb, var(--motehalo-warning) 10%, var(--motehalo-surface))",
    border: "1px solid color-mix(in srgb, var(--motehalo-warning) 26%, transparent)",
    accent: "var(--motehalo-warning-text)",
    label: "color-mix(in srgb, var(--motehalo-warning-text) 86%, var(--motehalo-text-primary))",
    get statusText() { return t("codex:sub.warning"); },
    pillBg: "var(--motehalo-warning-soft)",
  },
  stale: {
    bg: "var(--motehalo-surface-subtle)",
    border: "1px solid var(--motehalo-border)",
    accent: "var(--motehalo-text-secondary)",
    label: "var(--motehalo-text-secondary)",
    get statusText() { return t("codex:sub.stale"); },
    pillBg: "var(--motehalo-surface)",
  },
  expired: {
    bg: "color-mix(in srgb, var(--motehalo-danger) 9%, var(--motehalo-surface))",
    border: "1px solid color-mix(in srgb, var(--motehalo-danger) 24%, transparent)",
    accent: "var(--motehalo-danger-text)",
    label: "var(--motehalo-danger-text)",
    get statusText() { return t("codex:sub.expired"); },
    pillBg: "var(--motehalo-danger-soft)",
  },
};

export const CodexSubscriptionStrip: React.FC<CodexSubscriptionStripProps> = ({
  accountId,
  info,
  showMissingHint = false,
  isRefreshing = false,
  onRefresh,
}) => {
  useAppLocale();
  if (!info) {
    if (!showMissingHint) return null;
    return (
      <div
        data-testid={`codex-sub-strip-${accountId}`}
        className="flex h-7 w-full items-center justify-between gap-2 rounded-[9px] px-2.5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <span
          className="flex min-w-0 items-center gap-1.5 truncate text-[11px]"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <CalendarDays size={12} className="shrink-0 opacity-75" />
          <span className="truncate">{t("codex:sub.missing")}</span>
        </span>
        {onRefresh && (
          <button
            type="button"
            disabled={isRefreshing}
            data-testid={`codex-sub-refresh-${accountId}`}
            onPointerDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              onRefresh();
            }}
            className="inline-flex shrink-0 items-center gap-1 text-[10.5px] font-medium cursor-pointer transition-opacity hover:opacity-100 disabled:cursor-not-allowed disabled:opacity-45"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <RefreshCw size={10} className={isRefreshing ? "animate-spin" : undefined} />
            {t("codex:sub.refresh")}
          </button>
        )}
      </div>
    );
  }

  const palette = TONE_STYLE[info.tone];
  const isExpired = info.tone === "expired";
  const isStale = info.tone === "stale";

  const tooltipContent = (
    <div className="flex min-w-[216px] flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("codex:sub.title")}
        </span>
        <span
          className="rounded-[5px] px-1.5 py-[1px] text-[9.5px] font-semibold"
          style={{ backgroundColor: palette.pillBg, color: palette.accent }}
        >
          {palette.statusText}
        </span>
      </div>
      <div className="flex flex-col gap-1">
        <div className="flex items-baseline justify-between gap-3">
          <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {isStale ? t("codex:sub.lastRecordedExpiry") : t("codex:sub.expiryTime")}
          </span>
          <span
            className="font-mono text-[11px] font-semibold tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {info.dateText}
          </span>
        </div>
        <div className="flex items-baseline justify-between gap-3">
          <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {isStale ? t("codex:sub.currentStatus") : t("codex:sub.remainingDuration")}
          </span>
          <span
            className="font-mono text-[11px] font-semibold tabular-nums"
            style={{ color: palette.accent }}
          >
            {info.exactRemaining}
          </span>
        </div>
      </div>
      <div
        className="mt-0.5 pt-1.5 text-[10px]"
        style={{ borderTop: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}
      >
        {isStale
          ? t("codex:sub.staleHint")
          : t("codex:sub.activeHint")}
      </div>
    </div>
  );

  return (
    <MoteHaloTooltip
      variant="card"
      content={tooltipContent}
      maxWidth="min(276px, calc(100vw - 16px))"
      testId={`codex-sub-strip-${accountId}-tooltip`}
    >
      <div
        data-testid={`codex-sub-strip-${accountId}`}
        data-subscription-tone={info.tone}
        className="flex h-7 w-full items-center justify-between gap-2 rounded-[9px] px-2.5 transition-colors"
        style={{
          backgroundColor: palette.bg,
          border: palette.border,
        }}
      >
        <span className="flex min-w-0 items-center gap-1.5 whitespace-nowrap">
          <CalendarDays size={12} className="shrink-0" style={{ color: palette.accent }} />
          {isExpired ? (
            <span className="text-[11px] font-semibold leading-none" style={{ color: palette.accent }}>
              {t("codex:sub.expiredLabel")}
            </span>
          ) : isStale ? (
            <span className="text-[11px] font-medium leading-none" style={{ color: palette.label }}>
              {t("codex:sub.staleLabel")}
            </span>
          ) : (
            <>
              <span className="text-[11px] font-medium leading-none" style={{ color: palette.label }}>
                {t("codex:sub.validLabel")}
              </span>
              <span
                className="font-mono text-[11.5px] font-bold leading-none tabular-nums"
                style={{ color: palette.accent }}
              >
                {info.shortLabel}
              </span>
            </>
          )}
        </span>
        {isStale && onRefresh ? (
          <button
            type="button"
            disabled={isRefreshing}
            data-testid={`codex-sub-refresh-${accountId}`}
            onPointerDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              onRefresh();
            }}
            className="inline-flex shrink-0 items-center gap-1 text-[10.5px] font-medium cursor-pointer transition-opacity hover:opacity-100 disabled:cursor-not-allowed disabled:opacity-45"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <RefreshCw size={10} className={isRefreshing ? "animate-spin" : undefined} />
            {t("codex:sub.refresh")}
          </button>
        ) : (
          <span
            className="truncate font-mono text-[10.5px] leading-none tabular-nums"
            style={{
              color: isExpired
                ? "color-mix(in srgb, var(--motehalo-danger-text) 82%, var(--motehalo-text-secondary))"
                : "var(--motehalo-text-secondary)",
            }}
          >
            {info.dateText}
          </span>
        )}
      </div>
    </MoteHaloTooltip>
  );
};
