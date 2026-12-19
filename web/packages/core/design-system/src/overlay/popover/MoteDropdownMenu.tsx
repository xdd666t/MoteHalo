import React from "react";
import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import { cn } from "../../cn";
import { MOTE_OVERLAY_Z } from "../overlayStack";

export const MoteDropdownMenu = DropdownMenu.Root;
export const MoteDropdownMenuTrigger = DropdownMenu.Trigger;
export const MoteDropdownMenuGroup = DropdownMenu.Group;

export interface MoteDropdownMenuContentProps
  extends React.ComponentPropsWithoutRef<typeof DropdownMenu.Content> {
  readonly insideModal?: boolean;
}

export const MoteDropdownMenuContent = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Content>,
  MoteDropdownMenuContentProps
>(({ className, style, sideOffset = 6, collisionPadding = 8, insideModal = false, ...props }, ref) => (
  <DropdownMenu.Portal>
    <DropdownMenu.Content
      ref={ref}
      sideOffset={sideOffset}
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
        transformOrigin: "var(--radix-dropdown-menu-content-transform-origin)",
        ...style,
      }}
      {...props}
    />
  </DropdownMenu.Portal>
));
MoteDropdownMenuContent.displayName = "MoteDropdownMenuContent";

export interface MoteDropdownMenuItemProps
  extends React.ComponentPropsWithoutRef<typeof DropdownMenu.Item> {
  readonly danger?: boolean;
}

export const MoteDropdownMenuItem = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Item>,
  MoteDropdownMenuItemProps
>(({ className, style, danger = false, disabled, ...props }, ref) => (
  <DropdownMenu.Item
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
MoteDropdownMenuItem.displayName = "MoteDropdownMenuItem";

export const MoteDropdownMenuSeparator = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Separator>,
  React.ComponentPropsWithoutRef<typeof DropdownMenu.Separator>
>(({ className, style, ...props }, ref) => (
  <DropdownMenu.Separator
    ref={ref}
    className={cn("my-0.5 h-px", className)}
    style={{ backgroundColor: "var(--mote-border)", ...style }}
    {...props}
  />
));
MoteDropdownMenuSeparator.displayName = "MoteDropdownMenuSeparator";

export const MoteDropdownMenuLabel = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Label>,
  React.ComponentPropsWithoutRef<typeof DropdownMenu.Label>
>(({ className, style, ...props }, ref) => (
  <DropdownMenu.Label
    ref={ref}
    className={cn("px-2.5 py-1 text-[11px] font-semibold", className)}
    style={{ color: "var(--mote-text-tertiary)", ...style }}
    {...props}
  />
));
MoteDropdownMenuLabel.displayName = "MoteDropdownMenuLabel";
