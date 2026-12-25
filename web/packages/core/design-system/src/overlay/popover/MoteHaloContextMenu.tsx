import React, { useCallback, useState } from "react";
import * as ContextMenu from "@radix-ui/react-context-menu";
import { cn } from "../../cn";
import { MOTEHALO_OVERLAY_Z, useMoteHaloEscapeLayer } from "../overlayStack";

export const MoteHaloContextMenu: React.FC<React.ComponentPropsWithoutRef<typeof ContextMenu.Root>> = ({
  open: controlledOpen,
  onOpenChange: controlledOnOpenChange,
  ...props
}) => {
  // @ephemeral-state: 右键菜单展开态瞬态控制，用于接入全局 LIFO Escape 栈
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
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

  // 抢先在全局捕获阶段 LIFO Escape 栈登记，保证弹窗内按 1 次 Esc 仅收起右键菜单
  useMoteHaloEscapeLayer(isOpen, () => {
    setOpenState(false);
  });

  return <ContextMenu.Root open={isOpen} onOpenChange={setOpenState} {...props} />;
};

export const MoteHaloContextMenuTrigger = ContextMenu.Trigger;
export const MoteHaloContextMenuGroup = ContextMenu.Group;

export interface MoteHaloContextMenuContentProps
  extends React.ComponentPropsWithoutRef<typeof ContextMenu.Content> {
  readonly insideModal?: boolean;
}

export const MoteHaloContextMenuContent = React.forwardRef<
  React.ComponentRef<typeof ContextMenu.Content>,
  MoteHaloContextMenuContentProps
>(({ className, style, collisionPadding = 8, insideModal = false, onEscapeKeyDown, ...props }, ref) => (
  <ContextMenu.Portal>
    <ContextMenu.Content
      ref={ref}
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
        transformOrigin: "var(--radix-context-menu-content-transform-origin)",
        ...style,
      }}
      {...props}
    />
  </ContextMenu.Portal>
));
MoteHaloContextMenuContent.displayName = "MoteHaloContextMenuContent";

export interface MoteHaloContextMenuItemProps
  extends React.ComponentPropsWithoutRef<typeof ContextMenu.Item> {
  readonly danger?: boolean;
}

export const MoteHaloContextMenuItem = React.forwardRef<
  React.ComponentRef<typeof ContextMenu.Item>,
  MoteHaloContextMenuItemProps
>(({ className, style, danger = false, disabled, ...props }, ref) => (
  <ContextMenu.Item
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
MoteHaloContextMenuItem.displayName = "MoteHaloContextMenuItem";

export const MoteHaloContextMenuSeparator = React.forwardRef<
  React.ComponentRef<typeof ContextMenu.Separator>,
  React.ComponentPropsWithoutRef<typeof ContextMenu.Separator>
>(({ className, style, ...props }, ref) => (
  <ContextMenu.Separator
    ref={ref}
    className={cn("my-0.5 h-px", className)}
    style={{ backgroundColor: "var(--motehalo-border)", ...style }}
    {...props}
  />
));
MoteHaloContextMenuSeparator.displayName = "MoteHaloContextMenuSeparator";
