import React, { useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloButton } from "../../controls";
import "../../locales/zh-CN";
import { MoteHaloDialogSurface, type MoteHaloDialogSize } from "./MoteHaloDialogSurface";
import { MoteHaloOverlayPortal } from "../MoteHaloOverlayPortal";
import { useRetainedValue, type MoteHaloOverlayTier } from "../overlayStack";

export interface MoteHaloDialogFrameProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly title: string;
  readonly subtitle?: string;
  readonly icon?: React.ReactNode;
  readonly headerExtra?: React.ReactNode;
  readonly customHeader?: React.ReactNode;
  readonly customHeaderHasRadixTitle?: boolean;
  readonly hideHeader?: boolean;
  readonly size?: MoteHaloDialogSize;
  readonly tier?: MoteHaloOverlayTier;
  readonly maxWidth?: string;
  readonly fixedHeight?: string;
  readonly maxHeight?: string;
  readonly dismissible?: boolean;
  readonly closeOnBackdrop?: boolean;
  readonly closeOnEscape?: boolean;
  readonly scrollable?: boolean;
  readonly scrollResetKey?: string | number;
  readonly surfaceClassName?: string;
  readonly surfaceStyle?: React.CSSProperties;
  readonly bodyClassName?: string;
  readonly testId?: string;
  readonly onKeyDown?: React.KeyboardEventHandler<HTMLDivElement>;
  readonly onKeyDownCapture?: React.KeyboardEventHandler<HTMLDivElement>;
  readonly footer?: React.ReactNode;
  readonly children: React.ReactNode;
}

/**
 * 声明式居中标准弹窗（基于 @radix-ui/react-dialog）：
 * 内置退场内容快照冻结，避免 open={Boolean(item)} 关闭退场期间内容闪白。
 */
export const MoteHaloDialogFrame: React.FC<MoteHaloDialogFrameProps> = ({
  open,
  onClose,
  title,
  subtitle,
  icon,
  headerExtra,
  customHeader,
  customHeaderHasRadixTitle = false,
  hideHeader = false,
  size = "md",
  tier = "modal",
  maxWidth,
  fixedHeight,
  maxHeight,
  dismissible = true,
  closeOnBackdrop = true,
  closeOnEscape = true,
  scrollable = true,
  scrollResetKey,
  surfaceClassName,
  surfaceStyle,
  bodyClassName,
  testId,
  onKeyDown,
  onKeyDownCapture,
  footer,
  children,
}) => {
  const [nudging, setNudging] = useState(false);

  const retainedTitle = useRetainedValue(title, open);
  const retainedSubtitle = useRetainedValue(subtitle, open);
  const retainedIcon = useRetainedValue(icon, open);
  const retainedFooter = useRetainedValue(footer, open);
  const retainedChildren = useRetainedValue(children, open);
  const retainedHeader = useRetainedValue(customHeader, open);
  const retainedHeaderExtra = useRetainedValue(headerExtra, open);
  const retainedHideHeader = useRetainedValue(hideHeader, open);
  const retainedSize = useRetainedValue(size, open);
  const retainedMaxWidth = useRetainedValue(maxWidth, open);
  const retainedFixedHeight = useRetainedValue(fixedHeight, open);
  const retainedMaxHeight = useRetainedValue(maxHeight, open);
  const retainedDismissible = useRetainedValue(dismissible, open);
  const retainedScrollable = useRetainedValue(scrollable, open);
  const retainedSurfaceClassName = useRetainedValue(surfaceClassName, open);
  const retainedSurfaceStyle = useRetainedValue(surfaceStyle, open);
  const retainedBodyClassName = useRetainedValue(bodyClassName, open);

  const usesDefaultHeader = !retainedHeader && !retainedHideHeader;
  const retainedCustomHasTitle = useRetainedValue(customHeaderHasRadixTitle, open);

  return (
    <MoteHaloOverlayPortal
      open={open}
      onClose={onClose}
      ariaLabel={retainedTitle}
      tier={tier}
      motion="modal"
      dismissible={dismissible}
      closeOnBackdrop={closeOnBackdrop}
      closeOnEscape={closeOnEscape}
      srOnlyTitle={!usesDefaultHeader && !retainedCustomHasTitle}
      onKeyDown={onKeyDown}
      onKeyDownCapture={onKeyDownCapture}
      onNudgeChange={setNudging}
    >
      <MoteHaloDialogSurface
        title={retainedTitle}
        subtitle={retainedSubtitle}
        icon={retainedIcon}
        headerExtra={retainedHeaderExtra}
        customHeader={retainedHeader}
        hideHeader={retainedHideHeader}
        size={retainedSize}
        maxWidth={retainedMaxWidth}
        fixedHeight={retainedFixedHeight}
        maxHeight={retainedMaxHeight}
        dismissible={retainedDismissible}
        asRadixTitle={usesDefaultHeader}
        nudging={nudging}
        scrollable={retainedScrollable}
        scrollResetKey={scrollResetKey}
        surfaceClassName={retainedSurfaceClassName}
        surfaceStyle={retainedSurfaceStyle}
        bodyClassName={retainedBodyClassName}
        footer={retainedFooter}
        testId={testId}
        onClose={onClose}
      >
        {retainedChildren}
      </MoteHaloDialogSurface>
    </MoteHaloOverlayPortal>
  );
};

export interface MoteHaloConfirmDialogProps {
  readonly open: boolean;
  readonly title: string;
  readonly description: string;
  readonly confirmLabel?: string;
  readonly cancelLabel?: string;
  readonly danger?: boolean;
  readonly solidDanger?: boolean;
  readonly busy?: boolean;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
}

export const MoteHaloConfirmDialog: React.FC<MoteHaloConfirmDialogProps> = ({
  open,
  title,
  description,
  confirmLabel,
  cancelLabel,
  danger = false,
  solidDanger = false,
  busy = false,
  onCancel,
  onConfirm,
}) => {
  useAppLocale();
  const retainedDesc = useRetainedValue(description, open);
  const resolvedConfirm = confirmLabel ?? t("designSystem:overlay.confirm");
  const resolvedCancel = cancelLabel ?? t("designSystem:overlay.cancel");

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onCancel}
      title={title}
      size="sm"
      tier="confirm"
      dismissible={!busy}
      footer={
        <>
          <MoteHaloButton variant="secondary" disabled={busy} onClick={onCancel}>
            {resolvedCancel}
          </MoteHaloButton>
          <MoteHaloButton
            variant={danger ? "danger" : "primary"}
            disabled={busy}
            style={
              danger && solidDanger
                ? {
                    backgroundColor: "#e11d48",
                    color: "#FFFFFF",
                    border: "1px solid transparent",
                  }
                : undefined
            }
            onClick={onConfirm}
          >
            {resolvedConfirm}
          </MoteHaloButton>
        </>
      }
    >
      <p className="break-words text-[13px] leading-6 [overflow-wrap:anywhere]" style={{ color: "var(--motehalo-text-secondary)" }}>
        {retainedDesc}
      </p>
    </MoteHaloDialogFrame>
  );
};
