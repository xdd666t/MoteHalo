import React, { useLayoutEffect, useRef } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";

export type MoteHaloDialogSize = "sm" | "md" | "lg" | "xl" | "auto";

/** 供自定义弹窗头复用，避免 customHeader 与 Portal sr-only Dialog.Title 双重宣告 */
export const MoteHaloDialogTitle = Dialog.Title;

const DIALOG_SIZE_WIDTH: Record<MoteHaloDialogSize, string> = {
  sm: "440px",
  md: "580px",
  lg: "760px",
  xl: "1040px",
  auto: "640px",
};

export interface MoteHaloDialogSurfaceProps {
  readonly title: string;
  readonly subtitle?: string;
  readonly icon?: React.ReactNode;
  readonly headerExtra?: React.ReactNode;
  readonly customHeader?: React.ReactNode;
  readonly hideHeader?: boolean;
  readonly size?: MoteHaloDialogSize;
  readonly maxWidth?: string;
  readonly fixedHeight?: string;
  readonly maxHeight?: string;
  readonly dismissible?: boolean;
  readonly asRadixTitle?: boolean;
  readonly nudging?: boolean;
  readonly scrollable?: boolean;
  readonly scrollResetKey?: string | number;
  readonly surfaceClassName?: string;
  readonly surfaceStyle?: React.CSSProperties;
  readonly bodyClassName?: string;
  readonly footer?: React.ReactNode;
  readonly testId?: string;
  readonly onClose: () => void;
  readonly children: React.ReactNode;
}

/**
 * 声明式与命令式 100% 同源的弹窗视觉壳（均经由 Radix MoteHaloOverlayPortal 渲染）：
 * 冷浅灰/冷夜单骨架、统一圆角与阴影、稳定滚动槽、32×32 单线关闭钮与拒关微抖反馈。
 */
export const MoteHaloDialogSurface: React.FC<MoteHaloDialogSurfaceProps> = ({
  title,
  subtitle,
  icon,
  headerExtra,
  customHeader,
  hideHeader = false,
  size = "md",
  maxWidth,
  fixedHeight,
  maxHeight = "min(720px, 88vh)",
  dismissible = true,
  asRadixTitle = false,
  nudging = false,
  scrollable = true,
  scrollResetKey,
  surfaceClassName = "",
  surfaceStyle,
  bodyClassName = "",
  footer,
  testId,
  onClose,
  children,
}) => {
  useAppLocale();
  const bodyRef = useRef<HTMLDivElement | null>(null);

  useLayoutEffect(() => {
    if (bodyRef.current && scrollResetKey !== undefined) {
      bodyRef.current.scrollTop = 0;
    }
  }, [scrollResetKey]);

  const resolvedMaxW = maxWidth ?? `min(${DIALOG_SIZE_WIDTH[size]}, 94vw)`;

  return (
    <div
      data-modal-surface="true"
      data-nudging={nudging ? "true" : undefined}
      data-testid={testId}
      className={`motehalo-overlay-surface relative z-[1] flex w-full flex-col overflow-hidden rounded-[16px] ${surfaceClassName}`}
      style={{
        maxWidth: resolvedMaxW,
        height: fixedHeight,
        maxHeight: fixedHeight ? "88vh" : maxHeight,
        backgroundColor: "var(--motehalo-surface)",
        color: "var(--motehalo-text-primary)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-float)",
        ...surfaceStyle,
      }}
    >
      {!hideHeader && (customHeader ? (
        <div className="shrink-0">{customHeader}</div>
      ) : (
        <div
          className={`shrink-0 items-center gap-3 px-5 ${
            headerExtra ? "grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]" : "flex justify-between"
          } ${subtitle ? "py-3.5" : "py-2.5"}`}
          style={{ borderBottom: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex min-w-0 items-center gap-2.5">
            {icon && (
              <span
                className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px]"
                style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
              >
                {icon}
              </span>
            )}
            <div className="min-w-0">
              {asRadixTitle ? (
                <Dialog.Title asChild>
                  <h2
                    className="truncate text-[15px] font-semibold tracking-tight"
                    style={{ color: "var(--motehalo-text-primary)" }}
                  >
                    {title}
                  </h2>
                </Dialog.Title>
              ) : (
                <h2
                  className="truncate text-[15px] font-semibold tracking-tight"
                  style={{ color: "var(--motehalo-text-primary)" }}
                >
                  {title}
                </h2>
              )}
              {subtitle && (
                <p
                  title={subtitle}
                  className="mt-0.5 break-words text-xs leading-snug"
                  style={{ color: "var(--motehalo-text-tertiary)" }}
                >
                  {subtitle}
                </p>
              )}
            </div>
          </div>
          {headerExtra && (
            <div className="flex min-w-0 items-center justify-center" data-testid="dialog-header-center">
              {headerExtra}
            </div>
          )}
          <div className="flex shrink-0 items-center justify-end gap-1.5">
            {dismissible && (
              <button
                type="button"
                aria-label={t("designSystem:overlay.closeDialog")}
                onClick={onClose}
                className="motehalo-focus-ring inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                <X size={16} />
              </button>
            )}
          </div>
        </div>
      ))}

      <div
        ref={bodyRef}
        data-modal-body="true"
        className={`min-h-0 flex-1 ${
          scrollable ? "motehalo-scroll-stable overflow-y-auto px-5 py-4" : "flex flex-col overflow-hidden"
        } ${bodyClassName}`}
      >
        {children}
      </div>

      {footer && (
        <div
          className="flex shrink-0 flex-wrap items-center justify-end gap-2 px-5 py-3"
          style={{
            borderTop: "1px solid var(--motehalo-border)",
            backgroundColor: "var(--motehalo-app-bg)",
          }}
        >
          {footer}
        </div>
      )}
    </div>
  );
};
