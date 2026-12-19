import React, { useState } from "react";
import { MoteButton } from "../../controls";
import { MoteDialogSurface, type MoteDialogSize } from "./MoteDialogSurface";
import { MoteOverlayPortal } from "../MoteOverlayPortal";
import { useRetainedValue, type MoteOverlayTier } from "../overlayStack";

export interface MoteDialogFrameProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly title: string;
  readonly subtitle?: string;
  readonly icon?: React.ReactNode;
  readonly headerExtra?: React.ReactNode;
  readonly customHeader?: React.ReactNode;
  readonly hideHeader?: boolean;
  readonly size?: MoteDialogSize;
  readonly tier?: MoteOverlayTier;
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
  readonly footer?: React.ReactNode;
  readonly children: React.ReactNode;
}

/**
 * 声明式居中标准弹窗（基于 @radix-ui/react-dialog）：
 * 内置退场内容快照冻结，避免 open={Boolean(item)} 关闭退场期间内容闪白。
 */
export const MoteDialogFrame: React.FC<MoteDialogFrameProps> = ({
  open,
  onClose,
  title,
  subtitle,
  icon,
  headerExtra,
  customHeader,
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

  return (
    <MoteOverlayPortal
      open={open}
      onClose={onClose}
      ariaLabel={retainedTitle}
      tier={tier}
      motion="modal"
      dismissible={dismissible}
      closeOnBackdrop={closeOnBackdrop}
      closeOnEscape={closeOnEscape}
      srOnlyTitle={!usesDefaultHeader}
      onNudgeChange={setNudging}
    >
      <MoteDialogSurface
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
      </MoteDialogSurface>
    </MoteOverlayPortal>
  );
};

export interface MoteConfirmDialogProps {
  readonly open: boolean;
  readonly title: string;
  readonly description: string;
  readonly confirmLabel?: string;
  readonly cancelLabel?: string;
  readonly danger?: boolean;
  readonly busy?: boolean;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
}

export const MoteConfirmDialog: React.FC<MoteConfirmDialogProps> = ({
  open,
  title,
  description,
  confirmLabel = "确认",
  cancelLabel = "取消",
  danger = false,
  busy = false,
  onCancel,
  onConfirm,
}) => {
  const retainedDesc = useRetainedValue(description, open);

  return (
    <MoteDialogFrame
      open={open}
      onClose={onCancel}
      title={title}
      size="sm"
      tier="confirm"
      dismissible={!busy}
      footer={
        <>
          <MoteButton variant="secondary" disabled={busy} onClick={onCancel}>
            {cancelLabel}
          </MoteButton>
          <MoteButton variant={danger ? "danger" : "primary"} disabled={busy} onClick={onConfirm}>
            {confirmLabel}
          </MoteButton>
        </>
      }
    >
      <p className="text-[13px] leading-6" style={{ color: "var(--mote-text-secondary)" }}>
        {retainedDesc}
      </p>
    </MoteDialogFrame>
  );
};
