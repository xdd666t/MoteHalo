import React from "react";
import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import { cn } from "../../cn";
import { MOTEHALO_OVERLAY_Z } from "../overlayStack";

export const MoteHaloDropdownMenu = DropdownMenu.Root;
export const MoteHaloDropdownMenuTrigger = DropdownMenu.Trigger;
export const MoteHaloDropdownMenuGroup = DropdownMenu.Group;

export interface MoteHaloDropdownMenuContentProps
  extends React.ComponentPropsWithoutRef<typeof DropdownMenu.Content> {
  readonly insideModal?: boolean;
}

export const MoteHaloDropdownMenuContent = React.forwardRef<
  React.ComponentRef<typeof DropdownMenu.Content>,
  MoteHaloDropdownMenuContentProps
>(({ className, style, sideOffset = 6, collisionPadding = 8, insideModal = false, ...props }, ref) => (
  <DropdownMenu.Portal>
    <DropdownMenu.Content
      ref={ref}
      sideOffset={sideOffset}
      collisionPadding={collisionPadding}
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
