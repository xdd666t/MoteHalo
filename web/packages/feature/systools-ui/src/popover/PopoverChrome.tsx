import "../locales/zh-CN";
import React from "react";
import { AlertCircle, CheckCircle2, ExternalLink, RefreshCw, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";

export interface PopoverPureHeaderProps {
  readonly icon: React.ReactNode;
  readonly title: string;
  readonly badge?: React.ReactNode;
  readonly refreshing?: boolean;
  readonly onRefresh: () => void;
  readonly onOpenMainWindow: () => void;
  readonly onClose: () => void;
  readonly testId?: string;
}

/**
 * 纯净独立任务栏浮窗顶栏：与 AI 快捷切号浮窗严守同一 44px 几何基线，仅呈现本分区标题、关键态与快捷工具按钮。
 */
export const PopoverPureHeader: React.FC<PopoverPureHeaderProps> = ({
  icon,
  title,
  badge,
  refreshing = false,
  onRefresh,
  onOpenMainWindow,
  onClose,
  testId = "systools-popover-header",
}) => {
  useAppLocale();
  return (
  <div
    data-testid={testId}
    className="flex h-[44px] shrink-0 items-center justify-between gap-2 px-3"
    style={{
      backgroundColor: "var(--motehalo-surface)",
      borderBottom: "1px solid var(--motehalo-border)",
    }}
  >
    <div className="flex min-w-0 items-center gap-2">
      <span
        className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
        style={{
          backgroundColor: "var(--motehalo-accent-soft)",
          color: "var(--motehalo-accent-text)",
        }}
      >
        {icon}
      </span>
      <span className="truncate text-[12.5px] font-semibold tracking-[-0.01em]">
        {title}
      </span>
      {badge}
    </div>

    <div className="flex shrink-0 items-center gap-0.5">
      <button
        type="button"
        title={t("systools:popover.refreshNow")}
        aria-label={t("systools:popover.refreshNow")}
        onClick={onRefresh}
        className="motehalo-focus-ring inline-flex h-7 w-7 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{ color: "var(--motehalo-text-secondary)" }}
      >
        <RefreshCw size={13} className={refreshing ? "animate-spin" : undefined} />
      </button>
      <button
        type="button"
        title={t("systools:popover.openMain")}
        aria-label={t("systools:popover.openMainAria")}
        onClick={onOpenMainWindow}
        className="motehalo-focus-ring inline-flex h-7 w-7 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{ color: "var(--motehalo-text-secondary)" }}
      >
        <ExternalLink size={13} />
      </button>
      <button
        type="button"
        title={t("systools:popover.close")}
        aria-label={t("systools:popover.closeAria")}
        onClick={onClose}
        className="motehalo-focus-ring inline-flex h-7 w-7 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{ color: "var(--motehalo-text-secondary)" }}
      >
        <X size={13.5} />
      </button>
    </div>
  </div>
  );
};

export const SysToolsPopoverSkeleton: React.FC = () => (
  <div className="flex min-h-0 flex-1 flex-col gap-2.5 p-3">
    <div
      className="flex flex-col gap-2 rounded-[12px] p-2.5"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex items-center justify-between">
        <span className="motehalo-shimmer h-5 w-24 rounded" />
        <span className="motehalo-shimmer h-5 w-20 rounded" />
      </div>
      <span className="motehalo-shimmer h-[66px] w-full rounded-[8px]" />
      <div className="flex items-center justify-between">
        <span className="motehalo-shimmer h-3.5 w-28 rounded" />
        <span className="motehalo-shimmer h-3.5 w-24 rounded" />
      </div>
    </div>
    <div
      className="flex flex-col gap-2 rounded-[12px] p-2.5"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <span className="motehalo-shimmer h-4 w-28 rounded" />
      <span className="motehalo-shimmer h-8 w-full rounded-[8px]" />
      <span className="motehalo-shimmer h-8 w-full rounded-[8px]" />
      <span className="motehalo-shimmer h-8 w-full rounded-[8px]" />
    </div>
  </div>
);

export interface PopoverNoticeState {
  readonly text: string;
  readonly tone: "ok" | "err";
}

/**
 * 悬浮胶囊轻提示（absolute 脱离文档流，绝不挤压或抖动既有卡片布局）。
 */
export const PopoverFloatingNotice: React.FC<{
  readonly notice: PopoverNoticeState | null;
  readonly onDismiss: () => void;
  readonly testId: string;
}> = ({ notice, onDismiss, testId }) => {
  useAppLocale();
  if (!notice) return null;
  const isErr = notice.tone === "err";
  return (
    <div className="pointer-events-none absolute inset-x-3 bottom-[52px] z-30 flex justify-center">
      <div
        role="status"
        aria-live="polite"
        data-testid={testId}
        className="motehalo-animate-fade pointer-events-auto inline-flex max-w-full items-center gap-1.5 rounded-full px-3 py-1.5 text-[11.5px] font-medium backdrop-blur-md"
        style={{
          backgroundColor: "color-mix(in srgb, var(--motehalo-surface) 92%, transparent)",
          border: isErr
            ? "1px solid color-mix(in srgb, var(--motehalo-danger) 35%, var(--motehalo-border))"
            : "1px solid var(--motehalo-border-strong)",
          color: isErr ? "var(--motehalo-danger-text)" : "var(--motehalo-text-primary)",
          boxShadow: "var(--motehalo-shadow-float)",
        }}
      >
        {isErr ? (
          <AlertCircle size={12.5} className="shrink-0" style={{ color: "var(--motehalo-danger-text)" }} />
        ) : (
          <CheckCircle2 size={12.5} className="shrink-0" style={{ color: "var(--motehalo-success-text)" }} />
        )}
        <span className="truncate">{notice.text}</span>
        <button
          type="button"
          aria-label={t("systools:popover.dismissNoticeAria")}
          onClick={onDismiss}
          className="ml-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full opacity-55 transition-opacity hover:opacity-100 cursor-pointer"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <X size={10.5} />
        </button>
      </div>
    </div>
  );
};
