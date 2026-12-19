import React from "react";
import { MoteHaloOverlayPortal } from "../MoteHaloOverlayPortal";
import { useRetainedValue } from "../overlayStack";

export interface MoteHaloLightboxProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly ariaLabel: string;
  readonly overlayClassName?: string;
  readonly backdropClassName?: string;
  readonly testId?: string;
  readonly children: React.ReactNode;
}

/**
 * 声明式全屏媒体预览灯箱（基于 @radix-ui/react-dialog）：
 * 深幕布双程平滑淡入/缩放，点击空白舞台安全关闭（防拖出误关 + 200ms 防穿透护盾），退场自动冻结内容。
 */
export const MoteHaloLightbox: React.FC<MoteHaloLightboxProps> = ({
  open,
  onClose,
  ariaLabel,
  overlayClassName = "p-6",
  backdropClassName = "",
  testId,
  children,
}) => {
  const retainedChildren = useRetainedValue(children, open);
  const retainedLabel = useRetainedValue(ariaLabel, open);

  return (
    <MoteHaloOverlayPortal
      open={open}
      onClose={onClose}
      ariaLabel={retainedLabel}
      tier="lightbox"
      motion="lightbox"
      backdropKind="lightbox"
      backdropClassName={backdropClassName}
      containerClassName={`flex-col items-center justify-center ${overlayClassName}`}
      testId={testId}
    >
      <div
        data-lightbox-stage="true"
        className="motehalo-overlay-surface relative z-[1] flex h-full w-full flex-col items-center justify-center"
      >
        {retainedChildren}
      </div>
    </MoteHaloOverlayPortal>
  );
};
