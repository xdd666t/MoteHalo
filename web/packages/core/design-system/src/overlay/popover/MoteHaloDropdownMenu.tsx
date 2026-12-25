import React, { createContext, useCallback, useContext, useRef, useState } from "react";
import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import { cn } from "../../cn";
import { MOTEHALO_OVERLAY_Z, useMoteHaloEscapeLayer } from "../overlayStack";

const DropdownTriggerRefContext = createContext<React.MutableRefObject<HTMLElement | null> | null>(null);

export const MoteHaloDropdownMenu: React.FC<React.ComponentPropsWithoutRef<typeof DropdownMenu.Root>> = ({
  open: controlledOpen,
  defaultOpen = false,
  onOpenChange: controlledOnOpenChange,
  ...props
}) => {
  const triggerRef = useRef<HTMLElement | null>(null);
  // @ephemeral-state: 下拉菜单展开态瞬态控制，用于接入全局 LIFO Escape 栈
  const [uncontrolledOpen, setUncontrolledOpen] = useState(defaultOpen);
  const isOpen = controlledOpen !== undefined ? controlledOpen : uncontrolledOpen;

  const setOpenState = useCallback(
    (next: boolean) => {
      if (controlledOpen === undefined) {
        setUncontrolledOpen(next);
      }
      controlledOnOpenChange?.(next);
    },
    [controlledOpen, controlledOnOpenChange],
  );

  // 抢先在全局捕获阶段 LIFO Escape 栈登记，保证弹窗内按 1 次 Esc 仅收起菜单并将焦点还给触发器
  useMoteHaloEscapeLayer(isOpen, () => {
    setOpenState(false);
    queueMicrotask(() => {
      if (triggerRef.current?.isConnected) {
        triggerRef.current.focus({ preventScroll: true });
      }
    });
  });

  return (
    <DropdownTriggerRefContext.Provider value={triggerRef}>
      <DropdownMenu.Root open={isOpen} onOpenChange={setOpenState} {...props} />
    </DropdownTriggerRefContext.Provider>
  );
};

export const MoteHaloDropdownMenuTrigger = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Trigger>,
  React.ComponentPropsWithoutRef<typeof DropdownMenu.Trigger>
>((props, forwardedRef) => {
  const ctxRef = useContext(DropdownTriggerRefContext);
  const mergedRef = useCallback(
    (node: React.ComponentRef<typeof DropdownMenu.Trigger> | null) => {
      if (ctxRef) ctxRef.current = node;
      if (typeof forwardedRef === "function") forwardedRef(node);
      else if (forwardedRef) forwardedRef.current = node;
    },
    [ctxRef, forwardedRef],
  );
  return <DropdownMenu.Trigger ref={mergedRef} {...props} />;
});
MoteHaloDropdownMenuTrigger.displayName = "MoteHaloDropdownMenuTrigger";

export const MoteHaloDropdownMenuGroup = DropdownMenu.Group;

export interface MoteHaloDropdownMenuContentProps
  extends React.ComponentPropsWithoutRef<typeof DropdownMenu.Content> {
  readonly insideModal?: boolean;
}

export const MoteHaloDropdownMenuContent = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Content>,
  MoteHaloDropdownMenuContentProps
>(({ className, style, sideOffset = 6, collisionPadding = 8, insideModal = false, onEscapeKeyDown, ...props }, ref) => (
  <DropdownMenu.Portal>
    <DropdownMenu.Content
      ref={ref}
      sideOffset={sideOffset}
      collisionPadding={collisionPadding}
      onEscapeKeyDown={(e) => {
        onEscapeKeyDown?.(e);
        // 由全局 LIFO MoteHaloEscapeStack 统一接管，防止与外层弹窗双重触发
        e.preventDefault();
      }}
      className={cn(
        "motehalo-popover-surface flex min-w-[168px] flex-col gap-0.5 rounded-[12px] p-1.5 outline-none",
        insideModal ? MOTEHALO_OVERLAY_Z.modalPopover : MOTEHALO_OVERLAY_Z.popover,
        className,
      )}
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-float)",
        color: "var(--motehalo-text-primary)",
        transformOrigin: "var(--radix-dropdown-menu-content-transform-origin)",
        ...style,
      }}
      {...props}
    />
  </DropdownMenu.Portal>
));
MoteHaloDropdownMenuContent.displayName = "MoteHaloDropdownMenuContent";

export interface MoteHaloDropdownMenuItemProps
  extends React.ComponentPropsWithoutRef<typeof DropdownMenu.Item> {
  readonly danger?: boolean;
}

export const MoteHaloDropdownMenuItem = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Item>,
  MoteHaloDropdownMenuItemProps
>(({ className, style, danger = false, disabled, ...props }, ref) => (
  <DropdownMenu.Item
    ref={ref}
    disabled={disabled}
    className={cn(
      "motehalo-focus-ring flex w-full select-none items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-left text-xs font-medium outline-none transition-colors",
      disabled
        ? "cursor-not-allowed opacity-45"
        : danger
          ? "cursor-pointer hover:bg-[var(--motehalo-danger-soft)] focus:bg-[var(--motehalo-danger-soft)]"
          : "cursor-pointer hover:bg-[var(--motehalo-surface-subtle)] focus:bg-[var(--motehalo-surface-subtle)]",
      className,
    )}
    style={{
      color: danger ? "var(--motehalo-danger)" : "var(--motehalo-text-primary)",
      ...style,
    }}
    {...props}
  />
));
MoteHaloDropdownMenuItem.displayName = "MoteHaloDropdownMenuItem";

export const MoteHaloDropdownMenuSeparator = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Separator>,
  React.ComponentPropsWithoutRef<typeof DropdownMenu.Separator>
>(({ className, style, ...props }, ref) => (
  <DropdownMenu.Separator
    ref={ref}
    className={cn("my-0.5 h-px", className)}
    style={{ backgroundColor: "var(--motehalo-border)", ...style }}
    {...props}
  />
));
MoteHaloDropdownMenuSeparator.displayName = "MoteHaloDropdownMenuSeparator";

export const MoteHaloDropdownMenuLabel = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Label>,
  React.ComponentPropsWithoutRef<typeof DropdownMenu.Label>
>(({ className, style, ...props }, ref) => (
  <DropdownMenu.Label
    ref={ref}
    className={cn("px-2.5 py-1 text-[11px] font-semibold", className)}
    style={{ color: "var(--motehalo-text-tertiary)", ...style }}
    {...props}
  />
));
MoteHaloDropdownMenuLabel.displayName = "MoteHaloDropdownMenuLabel";
