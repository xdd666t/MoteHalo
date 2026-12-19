import React from "react";
import * as ContextMenu from "@radix-ui/react-context-menu";
import { cn } from "../../cn";
import { MOTE_OVERLAY_Z } from "../overlayStack";

export const MoteContextMenu = ContextMenu.Root;
export const MoteContextMenuTrigger = ContextMenu.Trigger;
export const MoteContextMenuGroup = ContextMenu.Group;

export interface MoteContextMenuContentProps
  extends React.ComponentPropsWithoutRef<typeof ContextMenu.Content> {
  readonly insideModal?: boolean;
}

export const MoteContextMenuContent = React.forwardRef<
  React.ComponentRef<typeof ContextMenu.Content>,
  MoteContextMenuContentProps
>(({ className, style, collisionPadding = 8, insideModal = false, ...props }, ref) => (
  <ContextMenu.Portal>
    <ContextMenu.Content
      ref={ref}
      collisionPadding={collisionPadding}
      className={cn(
        "mote-popover-surface flex min-w-[168px] flex-col gap-0.5 rounded-[12px] p-1.5 outline-none",
        insideModal ? MOTE_OVERLAY_Z.modalPopover : MOTE_OVERLAY_Z.popover,
        className,
      )}
      style={{
        backgroundColor: "var(--mote-surface)",
        border: "1px solid var(--mote-border)",
        boxShadow: "var(--mote-shadow-float)",
        color: "var(--mote-text-primary)",
        transformOrigin: "var(--radix-context-menu-content-transform-origin)",
        ...style,
      }}
      {...props}
    />
  </ContextMenu.Portal>
));
MoteContextMenuContent.displayName = "MoteContextMenuContent";

export interface MoteContextMenuItemProps
  extends React.ComponentPropsWithoutRef<typeof ContextMenu.Item> {
  readonly danger?: boolean;
}

export const MoteContextMenuItem = React.forwardRef<
  React.ComponentRef<typeof ContextMenu.Item>,
  MoteContextMenuItemProps
>(({ className, style, danger = false, disabled, ...props }, ref) => (
  <ContextMenu.Item
    ref={ref}
    disabled={disabled}
    className={cn(
      "mote-focus-ring flex w-full select-none items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-left text-xs font-medium outline-none transition-colors",
      disabled
        ? "cursor-not-allowed opacity-45"
        : danger
          ? "cursor-pointer hover:bg-[var(--mote-danger-soft)] focus:bg-[var(--mote-danger-soft)]"
          : "cursor-pointer hover:bg-[var(--mote-surface-subtle)] focus:bg-[var(--mote-surface-subtle)]",
      className,
    )}
    style={{
      color: danger ? "var(--mote-danger)" : "var(--mote-text-primary)",
      ...style,
    }}
    {...props}
  />
));
MoteContextMenuItem.displayName = "MoteContextMenuItem";

export const MoteContextMenuSeparator = React.forwardRef<
  React.ComponentRef<typeof ContextMenu.Separator>,
  React.ComponentPropsWithoutRef<typeof ContextMenu.Separator>
>(({ className, style, ...props }, ref) => (
  <ContextMenu.Separator
    ref={ref}
    className={cn("my-0.5 h-px", className)}
    style={{ backgroundColor: "var(--mote-border)", ...style }}
    {...props}
  />
));
MoteContextMenuSeparator.displayName = "MoteContextMenuSeparator";
