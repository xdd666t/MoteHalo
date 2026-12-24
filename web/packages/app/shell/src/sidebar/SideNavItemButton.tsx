import React, { useState } from "react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { GripVertical } from "lucide-react";
import "../locales/zh-CN";
import { RouteGlyph } from "./NavIcons";
import {
  ShellTestTags,
  SideNavItemStatus,
  type MoteHaloSideNavItem,
} from "../ShellContracts";
import { SideNavPixelSpec } from "../ShellSpecs";

export interface SideNavItemButtonProps {
  readonly item: MoteHaloSideNavItem;
  readonly selected: boolean;
  readonly iconOnly?: boolean;
  readonly dragging?: boolean;
  readonly translationY?: number;
  readonly onSelect: () => void;
  readonly onDragHandlePointerDown?: (e: React.PointerEvent<HTMLButtonElement>) => void;
  readonly draggable?: boolean;
  readonly onDragStart?: (e: React.DragEvent<HTMLDivElement>) => void;
  readonly onDragOver?: (e: React.DragEvent<HTMLDivElement>) => void;
  readonly onDrop?: (e: React.DragEvent<HTMLDivElement>) => void;
  readonly onDragEnd?: (e: React.DragEvent<HTMLDivElement>) => void;
}

export const SideNavItemButton: React.FC<SideNavItemButtonProps> = ({
  item,
  selected,
  iconOnly = false,
  dragging = false,
  translationY = 0,
  onSelect,
  onDragHandlePointerDown,
  draggable,
  onDragStart,
  onDragOver,
  onDrop,
  onDragEnd,
}) => {
  useAppLocale();
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [dragHandleHovered, setDragHandleHovered] = useState(false);

  const active = hovered || focused;
  const scale = dragging ? SideNavPixelSpec.draggingScale : 1;

  const backgroundColor = selected
    ? "var(--motehalo-sidebar-item-selected)"
    : active || dragging
      ? "var(--motehalo-sidebar-item-hover)"
      : "transparent";

  const borderColor = selected
    ? "var(--motehalo-sidebar-item-selected-border)"
    : "transparent";

  const labelColor = selected
    ? "var(--motehalo-accent)"
    : active
      ? "var(--motehalo-text-primary)"
      : "var(--motehalo-text-secondary)";

  const boxShadow = dragging
    ? `0 ${SideNavPixelSpec.draggingElevation}px 20px rgba(15, 23, 42, 0.18)`
    : selected
      ? "var(--motehalo-sidebar-item-selected-shadow)"
      : "none";

  const itemHeight = iconOnly
    ? SideNavPixelSpec.railItemHeight
    : SideNavPixelSpec.itemHeight;
  const itemRadius = iconOnly
    ? SideNavPixelSpec.railItemRadius
    : SideNavPixelSpec.itemRadius;
  const indicatorInset = iconOnly
    ? SideNavPixelSpec.railSelectedIndicatorVerticalInset
    : SideNavPixelSpec.selectedIndicatorVerticalInset;
  const iconSize = iconOnly
    ? SideNavPixelSpec.railIconSize
    : SideNavPixelSpec.iconSize;

  const expandedTitle = item.fullLabel;
  const railTooltip = item.label;

  const buttonNode = (
    <div
      draggable={draggable}
      onDragStart={onDragStart}
      onDragOver={onDragOver}
      onDrop={onDrop}
      onDragEnd={onDragEnd}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      className="group/navitem"
      style={{
        position: "relative",
        width: "100%",
        height: `${itemHeight}px`,
        borderRadius: `${itemRadius}px`,
        border: `1px solid ${borderColor}`,
        backgroundColor,
        display: "flex",
        alignItems: "center",
        justifyContent: iconOnly ? "center" : "flex-start",
        padding: iconOnly ? "0" : `0 ${SideNavPixelSpec.itemHorizontalPadding}px`,
        userSelect: "none",
        boxSizing: "border-box",
        transform: `translateY(${translationY}px) scale(${scale})`,
        zIndex: dragging ? 10 : 1,
        boxShadow,
        transition: dragging
          ? "background-color 120ms ease, box-shadow 120ms ease"
          : "transform 140ms cubic-bezier(0.2, 0.8, 0.2, 1), background-color 120ms ease, border-color 120ms ease, box-shadow 120ms ease",
      }}
    >
      {/* 左侧边缘 3.5px 品牌选中指示条 */}
      <span
        aria-hidden="true"
        style={{
          position: "absolute",
          left: "-1px",
          top: `${indicatorInset}px`,
          bottom: `${indicatorInset}px`,
          width: `${SideNavPixelSpec.selectedIndicatorWidth}px`,
          borderTopRightRadius: `${SideNavPixelSpec.indicatorRadius}px`,
          borderBottomRightRadius: `${SideNavPixelSpec.indicatorRadius}px`,
          backgroundColor: selected ? "var(--motehalo-accent)" : "transparent",
          transition: "background-color 140ms ease",
          pointerEvents: "none",
        }}
      />

      <button
        type="button"
        data-testid={ShellTestTags.item(item.routeId)}
        aria-current={selected ? "page" : undefined}
        aria-label={item.fullLabel}
        title={iconOnly ? undefined : expandedTitle}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onClick={onSelect}
        className="motehalo-focus-ring flex h-full min-w-0 flex-1 items-center cursor-pointer bg-transparent border-0 p-0 text-left"
        style={{
          justifyContent: iconOnly ? "center" : "flex-start",
          borderRadius: `${Math.max(4, itemRadius - 1)}px`,
        }}
      >
        <span
          style={{
            display: "inline-flex",
            alignItems: "center",
            justifyContent: "center",
            color: labelColor,
            flexShrink: 0,
            transition: "color 120ms ease",
          }}
        >
          <RouteGlyph routeId={item.routeId} size={iconSize} strokeWidth={1.75} />
        </span>

        {!iconOnly && (
          <>
            <span style={{ width: `${SideNavPixelSpec.labelStartGap}px`, flexShrink: 0 }} />

            <span
              style={{
                flex: 1,
                minWidth: 0,
                fontSize: "13px",
                lineHeight: "18px",
                fontWeight: selected ? 600 : 500,
                color: labelColor,
                whiteSpace: "nowrap",
                overflow: "hidden",
                textOverflow: "ellipsis",
                transition: "color 120ms ease",
              }}
            >
              {item.label}
            </span>
          </>
        )}
      </button>

      {!iconOnly &&
        (item.showDragHandle ? (
          <button
            type="button"
            data-testid={ShellTestTags.dragHandle(item.routeId)}
            aria-label={t("shell:sidebar.dragSortAria", { label: item.label })}
            title={t("shell:sidebar.dragSortAria", { label: item.label })}
            onMouseEnter={() => setDragHandleHovered(true)}
            onMouseLeave={() => setDragHandleHovered(false)}
            onPointerDown={onDragHandlePointerDown}
            className={`motehalo-focus-ring border-0 transition-[opacity,background-color] duration-150 ${
              dragging || dragHandleHovered
                ? "opacity-100"
                : "opacity-0 group-hover/navitem:opacity-85 group-focus-within/navitem:opacity-85 focus-visible:opacity-100"
            }`}
            style={{
              width: `${SideNavPixelSpec.dragHandleWidth}px`,
              height: `${SideNavPixelSpec.dragHandleHeight}px`,
              borderRadius: `${SideNavPixelSpec.dragHandleRadius}px`,
              backgroundColor: dragHandleHovered ? "var(--motehalo-surface-hover)" : "transparent",
              color: "var(--motehalo-text-tertiary)",
              display: "inline-flex",
              alignItems: "center",
              justifyContent: "center",
              boxSizing: "border-box",
              cursor: dragging ? "grabbing" : "pointer",
              flexShrink: 0,
              touchAction: "none",
            }}
          >
            <GripVertical size={SideNavPixelSpec.dragHandleIconSize} strokeWidth={1.75} />
          </button>
        ) : item.status === SideNavItemStatus.TransientSelected ? (
          <span
            style={{
              fontSize: "10px",
              lineHeight: "14px",
              fontWeight: 500,
              padding: "1px 5px",
              borderRadius: "5px",
              backgroundColor: "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-tertiary)",
              flexShrink: 0,
            }}
          >
            {t("shell:common.temporaryBadge")}
          </span>
        ) : null)}
    </div>
  );

  if (!iconOnly || dragging) {
    return buttonNode;
  }

  return (
    <MoteHaloTooltip content={railTooltip} side="right" delayMs={200}>
      {buttonNode}
    </MoteHaloTooltip>
  );
};
