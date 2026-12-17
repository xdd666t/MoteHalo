import React from "react";
import { CalendarDays, RefreshCw } from "lucide-react";
import { MoteTooltip } from "@mote/core-design-system";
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
    bg: "color-mix(in srgb, var(--mote-success) 8%, var(--mote-surface))",
    border: "1px solid color-mix(in srgb, var(--mote-success) 20%, transparent)",
    accent: "var(--mote-success)",
    label: "color-mix(in srgb, var(--mote-success) 86%, var(--mote-text-primary))",
    statusText: "有效期内",
    pillBg: "var(--mote-success-soft)",
  },
  warning: {
    bg: "color-mix(in srgb, var(--mote-warning) 10%, var(--mote-surface))",
    border: "1px solid color-mix(in srgb, var(--mote-warning) 26%, transparent)",
    accent: "var(--mote-warning)",
    label: "color-mix(in srgb, var(--mote-warning) 86%, var(--mote-text-primary))",
    statusText: "即将到期",
    pillBg: "var(--mote-warning-soft)",
  },
  stale: {
    bg: "var(--mote-surface-subtle)",
    border: "1px solid var(--mote-border)",
    accent: "var(--mote-text-secondary)",
    label: "var(--mote-text-secondary)",
    statusText: "待同步",
    pillBg: "var(--mote-surface)",
  },
  expired: {
    bg: "color-mix(in srgb, var(--mote-danger) 9%, var(--mote-surface))",
    border: "1px solid color-mix(in srgb, var(--mote-danger) 24%, transparent)",
    accent: "var(--mote-danger)",
    label: "var(--mote-danger)",
    statusText: "已到期",
    pillBg: "var(--mote-danger-soft)",
  },
};

export const CodexSubscriptionStrip: React.FC<CodexSubscriptionStripProps> = ({
  accountId,
  info,
  showMissingHint = false,
  isRefreshing = false,
  onRefresh,
}) => {
  if (!info) {
    if (!showMissingHint) return null;
    return (
      <div
        data-testid={`codex-sub-strip-${accountId}`}
        className="flex h-7 w-full items-center justify-between gap-2 rounded-[9px] px-2.5"
        style={{
          backgroundColor: "var(--mote-surface-subtle)",
          border: "1px solid var(--mote-border)",
        }}
      >
        <span
          className="flex min-w-0 items-center gap-1.5 truncate text-[11px]"
          style={{ color: "var(--mote-text-tertiary)" }}
        >
          <CalendarDays size={12} className="shrink-0 opacity-75" />
          <span className="truncate">订阅有效期 · 暂未获取</span>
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
            style={{ color: "var(--mote-text-secondary)" }}
          >
            <RefreshCw size={10} className={isRefreshing ? "animate-spin" : undefined} />
            刷新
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
        <span className="text-[11px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
          Codex 订阅有效期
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
          <span className="text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            {isStale ? "上次记录到期" : "到期时间"}
          </span>
          <span
            className="font-mono text-[11px] font-semibold tabular-nums"
            style={{ color: "var(--mote-text-primary)" }}
          >
            {info.dateText}
          </span>
        </div>
        <div className="flex items-baseline justify-between gap-3">
          <span className="text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            {isStale ? "当前状态" : "剩余时长"}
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
        style={{ borderTop: "1px solid var(--mote-border)", color: "var(--mote-text-tertiary)" }}
      >
        {isStale
          ? "当前付费套餐处于活跃状态，点击刷新可重新同步工作区最新订阅有效期"
          : "点击卡片刷新按钮可同步最新工作区订阅状态"}
      </div>
    </div>
  );

  return (
    <MoteTooltip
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
              订阅已到期
            </span>
          ) : isStale ? (
            <span className="text-[11px] font-medium leading-none" style={{ color: palette.label }}>
              套餐有效 · 待同步
            </span>
          ) : (
            <>
              <span className="text-[11px] font-medium leading-none" style={{ color: palette.label }}>
                订阅有效期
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
            style={{ color: "var(--mote-text-secondary)" }}
          >
            <RefreshCw size={10} className={isRefreshing ? "animate-spin" : undefined} />
            刷新
          </button>
        ) : (
          <span
            className="truncate font-mono text-[10.5px] leading-none tabular-nums"
            style={{
              color: isExpired
                ? "color-mix(in srgb, var(--mote-danger) 78%, var(--mote-text-secondary))"
                : "var(--mote-text-secondary)",
            }}
          >
            {info.dateText}
          </span>
        )}
      </div>
    </MoteTooltip>
  );
};
