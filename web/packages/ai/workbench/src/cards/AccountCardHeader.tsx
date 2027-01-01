import React from "react";
import { Copy } from "lucide-react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import { PlatformBrandIcon, getAIPlatformPlugin } from "@motehalo/ai-sdk";
import { CardSelectionContext } from "./CardSelectionSupport";

export interface AccountCardErrorIconProps {
  readonly reason: string;
  readonly tone?: "danger" | "warning";
  readonly testId?: string;
  readonly onClick?: () => void;
}

/**
 * 账号卡片顶栏圆形异常指示器（语义高对比警示色）：悬停展示完整异常原因，点击直达风控时间线。
 */
export const AccountCardErrorIcon: React.FC<AccountCardErrorIconProps> = ({
  reason,
  tone = "danger",
  testId,
  onClick,
}) => {
  useAppLocale();
  const cardCtx = React.useContext(CardSelectionContext);
  const handleClick = onClick ?? cardCtx.onOpenRiskTimeline;
  const fgColor = tone === "warning" ? "var(--motehalo-warning-text)" : "var(--motehalo-danger-text)";
  const bgColor = tone === "warning" ? "var(--motehalo-warning-soft)" : "var(--motehalo-danger-soft)";
  const tooltipContent = (
    <div className="flex max-w-[300px] flex-col gap-1">
      <div
        className="flex items-center gap-1.5 text-[11px] font-semibold leading-4"
        style={{ color: fgColor }}
      >
        <span
          className="h-1.5 w-1.5 shrink-0 rounded-full"
          style={{ backgroundColor: fgColor }}
        />
        <span>{t("aiWorkbench:cards.errorReasonTitle")}</span>
      </div>
      <div
        className="text-[11.5px] leading-[1.45] break-words whitespace-pre-wrap"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        {reason}
      </div>
      {handleClick && (
        <div className="pt-0.5 text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:cards.openRiskTimelineHint")}
        </div>
      )}
    </div>
  );

  return (
    <MoteHaloTooltip
      variant="card"
      side="top"
      delayMs={120}
      maxWidth="min(320px, calc(100vw - 16px))"
      testId={testId ? `${testId}-tooltip` : undefined}
      content={tooltipContent}
    >
      <button
        type="button"
        data-testid={testId}
        data-tone={tone}
        aria-label={t("aiWorkbench:cards.errorReasonAria", { reason })}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={
          handleClick
            ? (e) => {
                e.stopPropagation();
                handleClick();
              }
            : undefined
        }
        className={`motehalo-focus-ring inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full transition-transform duration-150 hover:scale-105 ${
          handleClick ? "cursor-pointer" : "cursor-default"
        }`}
        style={{
          backgroundColor: bgColor,
          border: `1px solid color-mix(in srgb, ${fgColor} 45%, transparent)`,
          color: fgColor,
          boxShadow: `0 1px 2px color-mix(in srgb, ${fgColor} 14%, transparent)`,
        }}
      >
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path d="M8 3.6v5.2" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" />
          <circle cx="8" cy="11.9" r="1.2" fill="currentColor" />
        </svg>
      </button>
    </MoteHaloTooltip>
  );
};

export interface AccountCardHeaderProps {
  readonly platform: string;
  readonly title: string;
  readonly subtitle: string;
  readonly copyLabel: string;
  readonly errorReason?: string;
  readonly errorTone?: "danger" | "warning";
  readonly errorTestId?: string;
  readonly onClickError?: () => void;
  readonly badges: React.ReactNode;
  readonly subtitleRight?: React.ReactNode;
  readonly groupName?: string;
  readonly tags?: readonly string[];
  readonly onCopyIdentity: () => void;
}

export const AccountCardHeader: React.FC<AccountCardHeaderProps> = ({
  platform,
  title,
  subtitle,
  copyLabel,
  errorReason,
  errorTone = "danger",
  errorTestId,
  onClickError,
  badges,
  subtitleRight,
  groupName,
  tags,
  onCopyIdentity,
}) => {
  const plugin = getAIPlatformPlugin(platform);
  const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
  const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
  const hasTags = Boolean(subtitleRight || groupName || (tags && tags.length > 0));

  return (
    <div className="flex items-start gap-2">
      <div className="flex shrink-0 items-center pt-0.5">
        <span
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px]"
          style={{ backgroundColor: softBg, color: accent }}
        >
          <PlatformBrandIcon platformId={platform} size={16} />
        </span>
      </div>

      <div className="min-w-0 flex-1">
        <div className="flex items-center justify-between gap-2">
          <div className="flex min-w-0 items-center gap-1">
            <span
              className="truncate text-[13px] font-semibold"
              title={title}
              data-motehalo-tooltip-truncated-only="true"
              style={{ color: "var(--motehalo-text-primary)" }}
            >
              {title}
            </span>
            <button
              type="button"
              title={copyLabel}
              aria-label={copyLabel}
              onPointerDown={(e) => e.stopPropagation()}
              onClick={onCopyIdentity}
              className="shrink-0 rounded p-0.5 opacity-60 cursor-pointer hover:opacity-100"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <Copy size={11} />
            </button>
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {errorReason && (
              <AccountCardErrorIcon reason={errorReason} tone={errorTone} testId={errorTestId} onClick={onClickError} />
            )}
            {badges}
          </div>
        </div>

        {(subtitle || hasTags) && (
          <div className="mt-1 flex items-start justify-between gap-2">
            {subtitle ? (
              <div
                className="min-w-[64px] flex-1 truncate text-[11px] leading-4"
                title={subtitle}
                data-motehalo-tooltip-truncated-only="true"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                {subtitle}
              </div>
            ) : null}
            {hasTags && (
              <div
                className="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-1"
                data-testid="account-card-tags"
              >
                {subtitleRight}
                {groupName && (
                  <span
                    title={groupName}
                    className="max-w-[140px] shrink truncate whitespace-nowrap rounded-md px-1.5 py-0.5 text-[10px] leading-3 font-semibold"
                    style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
                  >
                    {groupName}
                  </span>
                )}
                {(tags ?? []).map((t) => (
                  <span
                    key={t}
                    title={`#${t}`}
                    className="max-w-[120px] shrink truncate whitespace-nowrap rounded-md px-1.5 py-0.5 text-[10px] leading-3 font-medium"
                    style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
                  >
                    #{t}
                  </span>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
