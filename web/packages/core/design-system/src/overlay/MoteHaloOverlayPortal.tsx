import React, { useCallback, useEffect, useRef, useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { MOTEHALO_MOTION, prefersReducedMotion, type MoteHaloOverlayMotion } from "./motionTokens";
import {
  focusInitialElement,
  MOTEHALO_OVERLAY_RANK,
  MoteHaloOverlayDismissShield,
  trapFocusOnTabKeyDown,
  useBackdropDismiss,
  useFocusRestore,
  useMoteHaloEscapeLayer,
  useOverlayStackOrder,
  type MoteHaloOverlayTier,
} from "./overlayStack";

export interface MoteHaloOverlayPortalProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly ariaLabel: string;
  readonly tier?: MoteHaloOverlayTier;
  readonly motion?: MoteHaloOverlayMotion;
  readonly dismissible?: boolean;
  readonly closeOnBackdrop?: boolean;
  readonly closeOnEscape?: boolean;
  readonly passive?: boolean;
  readonly backdropKind?: "default" | "lightbox";
  readonly backdropClassName?: string;
  readonly containerClassName?: string;
  readonly srOnlyTitle?: boolean;
  readonly testId?: string;
  readonly onOpenAutoFocus?: React.ComponentProps<typeof Dialog.Content>["onOpenAutoFocus"];
  readonly onKeyDown?: React.KeyboardEventHandler<HTMLDivElement>;
  readonly onKeyDownCapture?: React.KeyboardEventHandler<HTMLDivElement>;
  readonly onNudgeChange?: (nudging: boolean) => void;
  readonly children: React.ReactNode;
}

/**
 * 声明式弹层唯一底层 Portal（基于 @radix-ui/react-dialog modal=false）：
 * - 零底页重排/滚动条抖动
 * - 双程 CSS Presence 进退场（播完再卸载）
 * - 动态同层 zIndex 叠加
 * - 全局唯一 LIFO Escape 栈（含 IME 保护）
 * - 拖出防误关 + 200ms 开启保护 + 关后透明防穿透护盾
 * - Tab 焦点锁 + 关后焦点归位 + 不可关态微抖反馈
 */
export const MoteHaloOverlayPortal: React.FC<MoteHaloOverlayPortalProps> = ({
  open,
  onClose,
  ariaLabel,
  tier = "modal",
  motion = "modal",
  dismissible = true,
  closeOnBackdrop = true,
  closeOnEscape = true,
  passive = false,
  backdropKind = "default",
  backdropClassName = "",
  containerClassName = "items-center justify-center p-4",
  srOnlyTitle = true,
  testId,
  onOpenAutoFocus,
  onKeyDown,
  onKeyDownCapture,
  onNudgeChange,
  children,
}) => {
  const contentRef = useRef<HTMLDivElement | null>(null);
  const startedInsideRef = useRef(false);
  const nudgeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const nudgeAnimRef = useRef<Animation | null>(null);
  const [, setNudging] = useState(false);

  const stackOrder = useOverlayStackOrder(open && !passive);
  useFocusRestore(open && !passive);

  const triggerNudge = useCallback(() => {
    if (nudgeTimerRef.current !== null) clearTimeout(nudgeTimerRef.current);
    setNudging(true);
    onNudgeChange?.(true);

    // 用 WAAPI additive 层叠加微抖，避免切换 CSS animation-name 导致结束后重播进场动画而闪烁
    const surface = contentRef.current?.querySelector<HTMLElement>(
      '[data-modal-surface="true"], .motehalo-overlay-surface',
    );
    if (surface && typeof surface.animate === "function" && !prefersReducedMotion()) {
      nudgeAnimRef.current?.cancel();
      nudgeAnimRef.current = surface.animate(
        [
          { transform: "translate3d(0, 0, 0)", offset: 0 },
          { transform: "translate3d(-4px, 0, 0)", offset: 0.25 },
          { transform: "translate3d(4px, 0, 0)", offset: 0.55 },
          { transform: "translate3d(-2px, 0, 0)", offset: 0.8 },
          { transform: "translate3d(0, 0, 0)", offset: 1 },
        ],
        {
          duration: MOTEHALO_MOTION.nudgeMs,
          easing: "cubic-bezier(0.36, 0.07, 0.19, 0.97)",
          composite: "add",
        },
      );
    }

    nudgeTimerRef.current = setTimeout(() => {
      nudgeTimerRef.current = null;
      setNudging(false);
      onNudgeChange?.(false);
    }, MOTEHALO_MOTION.nudgeMs);
  }, [onNudgeChange]);

  useEffect(
    () => () => {
      if (nudgeTimerRef.current !== null) {
        clearTimeout(nudgeTimerRef.current);
        nudgeTimerRef.current = null;
      }
      nudgeAnimRef.current?.cancel();
      nudgeAnimRef.current = null;
    },
    [],
  );

  const backdropDismiss = useBackdropDismiss(open, onClose);

  const canCloseByEscape = !passive && dismissible && closeOnEscape;
  const canCloseByBackdrop = !passive && dismissible && closeOnBackdrop;

  useMoteHaloEscapeLayer(open && !passive, () => {
    if (canCloseByEscape) {
      onClose();
    } else {
      triggerNudge();
    }
  });

  const isWithinLayer = (target: EventTarget | null): boolean => {
    const content = contentRef.current;
    return Boolean(content && target instanceof Node && content.contains(target));
  };

  const isBackdropTarget = (target: EventTarget | null): boolean => {
    const content = contentRef.current;
    if (!content || !(target instanceof Node)) return false;
    const surface = content.querySelector('[data-modal-surface="true"]');
    if (surface) {
      return !surface.contains(target);
    }
    return target === content || (target instanceof HTMLElement && target.dataset.lightboxStage === "true");
  };

  const zIndex = MOTEHALO_OVERLAY_RANK[tier] + stackOrder;
  const backdropBg =
    backdropKind === "lightbox" ? "var(--motehalo-backdrop-lightbox)" : "var(--motehalo-backdrop)";

  return (
    <>
      <Dialog.Root
        modal={false}
        open={open}
        onOpenChange={(next) => {
          if (!next && !passive && dismissible) onClose();
        }}
      >
        <Dialog.Portal>
          <Dialog.Content
            ref={contentRef}
            data-motehalo-overlay-layer="true"
            data-overlay-layer={tier}
            data-overlay-motion={motion}
            data-overlay-rank={String(zIndex)}
            data-testid={testId}
            aria-modal={passive ? undefined : "true"}
            aria-label={ariaLabel}
            aria-describedby={undefined}
            style={{ zIndex }}
            onOpenAutoFocus={(e) => {
              if (passive) {
                e.preventDefault();
                return;
              }
              onOpenAutoFocus?.(e);
              if (!e.defaultPrevented) {
                e.preventDefault();
                focusInitialElement(contentRef.current);
              }
            }}
            onEscapeKeyDown={(e) => {
              // 由全局 LIFO MoteHaloEscapeStack 统一接管，防止 Radix 与栈双重触发
              e.preventDefault();
            }}
            onPointerDownOutside={(e) => e.preventDefault()}
            onFocusOutside={(e) => e.preventDefault()}
            onInteractOutside={(e) => e.preventDefault()}
            onMouseDown={(e) => {
              if (passive || !isWithinLayer(e.target)) return;
              e.stopPropagation();
              startedInsideRef.current = !isBackdropTarget(e.target);
            }}
            onClick={(e) => {
              if (passive || !isWithinLayer(e.target)) return;
              e.stopPropagation();
              const startedInside = startedInsideRef.current;
              startedInsideRef.current = false;
              if (!startedInside && isBackdropTarget(e.target)) {
                if (canCloseByBackdrop) {
                  backdropDismiss.trigger(e);
                } else {
                  triggerNudge();
                }
              }
            }}
            onKeyDownCapture={onKeyDownCapture}
            onKeyDown={(e) => {
              if (passive || !isWithinLayer(e.target)) return;
              e.stopPropagation();
              onKeyDown?.(e);
              if (!e.defaultPrevented) {
                trapFocusOnTabKeyDown(e, contentRef.current);
              }
            }}
            className={`motehalo-overlay-layer fixed inset-0 flex outline-none ${passive ? "pointer-events-none" : ""} ${containerClassName}`}
          >
            <div
              aria-hidden="true"
              data-modal-backdrop="true"
              className={`motehalo-overlay-backdrop pointer-events-none fixed inset-0 ${backdropClassName}`}
              style={{ backgroundColor: backdropBg }}
            />
            {srOnlyTitle && <Dialog.Title className="sr-only">{ariaLabel}</Dialog.Title>}
            {children}
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
      {backdropDismiss.localShieldActive && <MoteHaloOverlayDismissShield />}
    </>
  );
};
