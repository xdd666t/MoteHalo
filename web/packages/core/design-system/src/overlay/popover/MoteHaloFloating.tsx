import React, { useEffect, useMemo, useRef } from "react";
import * as Popover from "@radix-ui/react-popover";
import { cn } from "../../cn";
import { MOTEHALO_OVERLAY_Z, useMoteHaloEscapeLayer, useRetainedPresence, useRetainedValue } from "../overlayStack";

export type FloatingAnchor =
  | DOMRect
  | { x: number; y: number }
  | { left: number; top: number; width?: number; height?: number }
  | HTMLElement
  | null;

function isNonZeroRect(rect: DOMRect | null): rect is DOMRect {
  return Boolean(
    rect && (rect.width > 0 || rect.height > 0 || rect.left !== 0 || rect.top !== 0),
  );
}

export function createPointRect(x: number, y: number, width = 0, height = 0): DOMRect {
  return {
    x,
    y,
    left: x,
    top: y,
    right: x + width,
    bottom: y + height,
    width,
    height,
    toJSON: () => ({ x, y, left: x, top: y, right: x + width, bottom: y + height, width, height }),
  };
}

export function useWindowEscapeBridge(
  open: boolean,
  onClose: (event: KeyboardEvent) => void,
  enabled = true,
): void {
  useMoteHaloEscapeLayer(open && enabled, onClose);
}

function getElementFloatingDepth(el: Element | null): number {
  const host = el?.closest<HTMLElement>("[data-floating-depth]");
  if (!host) return -1;
  const parsed = Number(host.dataset.floatingDepth);
  return Number.isFinite(parsed) ? parsed : -1;
}

function isInsideDeeperFloatingSurface(target: Node | null, currentDepth: number): boolean {
  if (!(target instanceof Element)) return false;
  return getElementFloatingDepth(target) > currentDepth;
}

function resolveAnchorRectSnapshot(anchor: FloatingAnchor): DOMRect {
  if (anchor && typeof HTMLElement !== "undefined" && anchor instanceof HTMLElement) {
    if (anchor.isConnected) {
      const rect = anchor.getBoundingClientRect();
      if (isNonZeroRect(rect)) return rect;
    }
    return createPointRect(0, 0, 0, 0);
  }
  if (anchor && "left" in anchor && "top" in anchor) {
    return createPointRect(anchor.left, anchor.top, anchor.width ?? 0, anchor.height ?? 0);
  }
  if (anchor && "x" in anchor && "y" in anchor) {
    return createPointRect(anchor.x, anchor.y, 0, 0);
  }
  return createPointRect(0, 0, 0, 0);
}

function resolveVirtualAnchorObject(
  anchor: FloatingAnchor,
  rect: DOMRect,
): { getBoundingClientRect: () => DOMRect } {
  if (anchor && typeof HTMLElement !== "undefined" && anchor instanceof HTMLElement) {
    return anchor;
  }
  return { getBoundingClientRect: () => rect };
}

function useVirtualAnchorRef(open: boolean, anchor: FloatingAnchor) {
  const lastValidRef = useRef<DOMRect | null>(null);
  const measured = useMemo(() => {
    if (!open || !anchor) {
      lastValidRef.current = null;
      return createPointRect(0, 0, 0, 0);
    }
    const rect = resolveAnchorRectSnapshot(anchor);
    if (isNonZeroRect(rect)) {
      lastValidRef.current = rect;
      return rect;
    }
    return lastValidRef.current ?? rect;
  }, [open, anchor]);

  const measurable = useMemo(
    () => (open && anchor ? resolveVirtualAnchorObject(anchor, measured) : null),
    [open, anchor, measured.left, measured.top, measured.width, measured.height],
  );

  const virtualRef = useRef<{ getBoundingClientRect: () => DOMRect } | null>(null);
  virtualRef.current = measurable;
  return virtualRef;
}

function handleMenuKeyboardNavigation(e: React.KeyboardEvent<HTMLDivElement>): void {
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key)) return;
  const items = Array.from(
    e.currentTarget.querySelectorAll<HTMLElement>(
      '[role="menuitem"]:not([disabled]), button:not([disabled])',
    ),
  ).filter(
    (el) => !el.hidden && el.getAttribute("aria-hidden") !== "true" && !el.closest("[hidden]"),
  );
  if (items.length === 0) return;

  const activeIdx = items.indexOf(document.activeElement as HTMLElement);
  let nextIdx = 0;
  if (e.key === "ArrowDown") nextIdx = activeIdx >= 0 ? (activeIdx + 1) % items.length : 0;
  else if (e.key === "ArrowUp") {
    nextIdx = activeIdx >= 0 ? (activeIdx - 1 + items.length) % items.length : items.length - 1;
  } else if (e.key === "End") {
    nextIdx = items.length - 1;
  }

  e.preventDefault();
  items[nextIdx]?.focus();
}

export interface MoteHaloPopoverProps {
  readonly open: boolean;
  readonly onOpenChange: (open: boolean) => void;
  readonly trigger: React.ReactNode;
  readonly children: React.ReactNode;
  readonly side?: "top" | "right" | "bottom" | "left";
  readonly align?: "start" | "center" | "end";
  readonly sideOffset?: number;
  readonly collisionPadding?: number;
  readonly collisionBoundary?: Element | null | ReadonlyArray<Element | null>;
  readonly role?: "dialog" | "menu";
  readonly ariaLabel?: string;
  readonly contentClassName?: string;
  readonly contentStyle?: React.CSSProperties;
  readonly autoFocusContent?: boolean;
  readonly ignoreOutsideSelector?: string;
  readonly testId?: string;
  readonly onEscapeClose?: () => void;
}

/**
 * 全仓统一触发式 Popover 浮层（基于 @radix-ui/react-popover）：
 * 自动视口碰撞翻转、接入 MOTEHALO_OVERLAY_Z 与全局 LIFO Escape 栈，支持 dialog 与 menu 两种语义角色。
 */
export const MoteHaloPopover: React.FC<MoteHaloPopoverProps> = ({
  open,
  onOpenChange,
  trigger,
  children,
  side = "bottom",
  align = "start",
  sideOffset = 6,
  collisionPadding = 8,
  collisionBoundary,
  role = "dialog",
  ariaLabel,
  contentClassName,
  contentStyle,
  autoFocusContent = false,
  ignoreOutsideSelector,
  testId,
  onEscapeClose,
}) => {
  const triggerElRef = useRef<HTMLElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);

  useWindowEscapeBridge(open, () => {
    onEscapeClose?.();
    onOpenChange(false);
  });

  // 兜底监听文档 mousedown：确保纯鼠标事件流（含 jsdom fireEvent.mouseDown）也能可靠收起
  useEffect(() => {
    if (!open || typeof document === "undefined") return;
    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (contentRef.current?.contains(target)) return;
      if (triggerElRef.current?.contains(target)) return;
      if (isInsideDeeperFloatingSurface(target, 0)) return;
      if (ignoreOutsideSelector && target instanceof Element && target.closest(ignoreOutsideSelector)) {
        return;
      }
      onOpenChange(false);
    };
    document.addEventListener("mousedown", onMouseDown, true);
    return () => document.removeEventListener("mousedown", onMouseDown, true);
  }, [open, ignoreOutsideSelector, onOpenChange]);

  const enclosingDialog =
    triggerElRef.current?.closest<HTMLElement>('[role="dialog"][aria-modal="true"]') ?? null;
  const overlayZClass =
    enclosingDialog?.dataset.overlayLayer === "lightbox"
      ? MOTEHALO_OVERLAY_Z.lightboxPopover
      : enclosingDialog
        ? MOTEHALO_OVERLAY_Z.modalPopover
        : MOTEHALO_OVERLAY_Z.popover;

  const resolvedCollisionBoundary = useMemo((): Element | null | Array<Element | null> | undefined => {
    if (collisionBoundary === undefined) return undefined;
    if (collisionBoundary === null || collisionBoundary instanceof Element) {
      return collisionBoundary;
    }
    return [...collisionBoundary];
  }, [collisionBoundary]);

  return (
    <Popover.Root open={open} onOpenChange={onOpenChange}>
      <Popover.Trigger
        asChild
        ref={(node) => {
          triggerElRef.current = node;
        }}
      >
        {trigger}
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          ref={contentRef}
          side={side}
          align={align}
          sideOffset={sideOffset}
          collisionPadding={collisionPadding}
          collisionBoundary={resolvedCollisionBoundary}
          avoidCollisions
          role={role}
          aria-label={ariaLabel}
          data-testid={testId}
          data-floating-depth={0}
          data-popover-surface="true"
          style={{
            transformOrigin: "var(--radix-popover-content-transform-origin)",
            ...contentStyle,
          }}
          onOpenAutoFocus={(e) => {
            if (!autoFocusContent) e.preventDefault();
          }}
          onEscapeKeyDown={(e) => {
            e.preventDefault();
          }}
          onInteractOutside={(e) => {
            const target = e.target as Node | null;
            if (isInsideDeeperFloatingSurface(target, 0)) {
              e.preventDefault();
              return;
            }
            if (
              ignoreOutsideSelector &&
              target instanceof Element &&
              target.closest(ignoreOutsideSelector)
            ) {
              e.preventDefault();
            }
          }}
          onKeyDown={role === "menu" ? handleMenuKeyboardNavigation : undefined}
          className={cn(
            "pointer-events-auto motehalo-popover-surface outline-none",
            overlayZClass,
            contentClassName,
          )}
        >
          {children}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
};

export interface MoteHaloAnchoredSurfaceProps {
  readonly open: boolean;
  readonly anchor: FloatingAnchor;
  readonly onClose: () => void;
  readonly children: React.ReactNode;
  readonly side?: "top" | "right" | "bottom" | "left";
  readonly align?: "start" | "center" | "end";
  readonly sideOffset?: number;
  readonly collisionPadding?: number;
  readonly role?: "dialog" | "menu";
  readonly ariaLabel?: string;
  readonly className?: string;
  readonly style?: React.CSSProperties;
  readonly autoFocusContent?: boolean;
  readonly ignoreOutsideRefs?: ReadonlyArray<React.RefObject<HTMLElement | null>>;
  readonly ignoreOutsideSelector?: string;
  readonly surfaceTag?: string;
  readonly testId?: string;
}

/**
 * 全仓统一虚拟锚点浮层（用于右键菜单、坐标定位菜单、跨 DOM 锚点浮窗）：
 * 支持 HTMLElement / DOMRect / {x,y} 任意锚点、嵌套浮层深度感知与弹窗内自动提权 z-index。
 */
export const MoteHaloAnchoredSurface: React.FC<MoteHaloAnchoredSurfaceProps> = ({
  open,
  anchor,
  onClose,
  children,
  side = "bottom",
  align = "start",
  sideOffset = 6,
  collisionPadding = 8,
  role = "menu",
  ariaLabel,
  className,
  style,
  autoFocusContent = false,
  ignoreOutsideRefs,
  ignoreOutsideSelector,
  surfaceTag,
  testId,
}) => {
  const presence = useRetainedPresence(open && anchor ? anchor : null, "popover");
  const retainedAnchor = presence.value;
  const retainedChildren = useRetainedValue(children, presence.open);
  const virtualRef = useVirtualAnchorRef(presence.present, retainedAnchor);
  useWindowEscapeBridge(presence.open, onClose);

  if (!presence.present || !retainedAnchor) return null;

  const anchorEl = retainedAnchor instanceof HTMLElement ? retainedAnchor : null;
  const floatingDepth = getElementFloatingDepth(anchorEl) + 1;
  const enclosingDialog =
    anchorEl?.closest<HTMLElement>('[role="dialog"][aria-modal="true"]') ?? null;
  const overlayZClass =
    enclosingDialog?.dataset.overlayLayer === "lightbox"
      ? MOTEHALO_OVERLAY_Z.lightboxPopover
      : enclosingDialog
        ? MOTEHALO_OVERLAY_Z.modalPopover
        : floatingDepth > 0
          ? MOTEHALO_OVERLAY_Z.popoverNested
          : MOTEHALO_OVERLAY_Z.popover;

  const handleOutsideEvent = (e: { target: EventTarget | null; preventDefault: () => void }) => {
    const target = e.target as Node | null;
    if (anchorEl?.contains(target)) {
      e.preventDefault();
      return;
    }
    if (ignoreOutsideRefs?.some((ref) => ref.current?.contains(target))) {
      e.preventDefault();
      return;
    }
    if (isInsideDeeperFloatingSurface(target, floatingDepth)) {
      e.preventDefault();
      return;
    }
    if (ignoreOutsideSelector && target instanceof Element && target.closest(ignoreOutsideSelector)) {
      e.preventDefault();
    }
  };

  return (
    <Popover.Root
      open={presence.open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <Popover.Anchor virtualRef={virtualRef} />
      <Popover.Portal>
        <Popover.Content
          side={side}
          align={align}
          sideOffset={sideOffset}
          collisionPadding={collisionPadding}
          avoidCollisions
          role={role}
          aria-label={ariaLabel}
          data-testid={testId}
          data-floating-depth={floatingDepth}
          data-floating-surface={surfaceTag}
          data-popover-surface="true"
          style={{
            transformOrigin: "var(--radix-popover-content-transform-origin)",
            ...style,
          }}
          onOpenAutoFocus={(e) => {
            if (!autoFocusContent) e.preventDefault();
          }}
          onEscapeKeyDown={(e) => {
            e.preventDefault();
          }}
          onInteractOutside={handleOutsideEvent}
          onKeyDown={role === "menu" ? handleMenuKeyboardNavigation : undefined}
          className={cn(
            "pointer-events-auto motehalo-popover-surface outline-none",
            overlayZClass,
            className,
          )}
        >
          {retainedChildren}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
};
