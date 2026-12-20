// 侧边栏主导航区：上方为可 Pointer 拖拽排序的主功能列表，经水平分割线分隔后，下方为底部工具区（如系统工具与羊毛雷达，支持组内独立拖拽排序）及固定「百宝箱」入口；侧边栏项固定/移除统一在百宝箱工作台管理。

import React, { useEffect, useRef, useState } from "react";
import type { MainRouteId } from "@motehalo/core-navigation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import { FixedToolboxNavItem, ShellTestTags, type MoteHaloSideNavItem } from "../ShellContracts";
import { SideNavPixelSpec, sideNavItemTranslationY } from "../ShellSpecs";
import { SideNavItemButton } from "./SideNavItemButton";

export interface SideNavProps {
  readonly items: readonly MoteHaloSideNavItem[];
  readonly bottomItems?: readonly MoteHaloSideNavItem[];
  readonly selectedRouteId: MainRouteId;
  readonly compactSidebar: boolean;
  readonly iconOnly?: boolean;
  readonly onSelect: (routeId: MainRouteId) => void;
  readonly onMoveItem: (oldIndex: number, newIndex: number) => void;
  readonly onMoveBottomItem?: (oldIndex: number, newIndex: number) => void;
}

interface PointerDragState {
  readonly routeId: MainRouteId;
  readonly startIndex: number;
  readonly startClientY: number;
  readonly currentOffsetPx: number;
  readonly targetIndex: number;
}

interface SortableNavGroupProps {
  readonly items: readonly MoteHaloSideNavItem[];
  readonly selectedRouteId: MainRouteId;
  readonly iconOnly: boolean;
  readonly stepPx: number;
  readonly onSelect: (routeId: MainRouteId) => void;
  readonly onMoveItem?: (oldIndex: number, newIndex: number) => void;
}

const SortableNavGroup: React.FC<SortableNavGroupProps> = ({
  items,
  selectedRouteId,
  iconOnly,
  stepPx,
  onSelect,
  onMoveItem,
}) => {
  const [htmlDragIndex, setHtmlDragIndex] = useState<number | null>(null);
  const [pointerDrag, setPointerDrag] = useState<PointerDragState | null>(null);
  const pointerDragRef = useRef<PointerDragState | null>(null);
  pointerDragRef.current = pointerDrag;
  const onMoveItemRef = useRef(onMoveItem);
  onMoveItemRef.current = onMoveItem;

  const draggableItems = items.filter((item) => item.showDragHandle);
  const isPointerDragging = pointerDrag !== null;

  useEffect(() => {
    if (!isPointerDragging) return;

    const previousCursor = document.body.style.cursor;
    const previousUserSelect = document.body.style.userSelect;
    document.body.style.cursor = "grabbing";
    document.body.style.userSelect = "none";

    const handlePointerMove = (e: PointerEvent) => {
      const current = pointerDragRef.current;
      if (!current) return;
      const rawDelta = e.clientY - current.startClientY;
      const minDelta = -current.startIndex * stepPx;
      const maxDelta = Math.max(0, (draggableItems.length - 1 - current.startIndex) * stepPx);
      const clampedDelta = Math.max(minDelta, Math.min(maxDelta, rawDelta));
      const deltaSteps = Math.round(clampedDelta / stepPx);
      const targetIndex = Math.max(
        0,
        Math.min(draggableItems.length - 1, current.startIndex + deltaSteps),
      );
      setPointerDrag({
        ...current,
        currentOffsetPx: clampedDelta,
        targetIndex,
      });
    };

    const finishPointerDrag = () => {
      const current = pointerDragRef.current;
      pointerDragRef.current = null;
      setPointerDrag(null);
      if (!current) return;
      if (current.targetIndex !== current.startIndex) {
        const newIndex =
          current.targetIndex > current.startIndex
            ? current.targetIndex + 1
            : current.targetIndex;
        onMoveItemRef.current?.(current.startIndex, newIndex);
      }
    };

    const cancelPointerDrag = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      pointerDragRef.current = null;
      setPointerDrag(null);
    };

    window.addEventListener("pointermove", handlePointerMove);
    window.addEventListener("pointerup", finishPointerDrag);
    window.addEventListener("pointercancel", finishPointerDrag);
    window.addEventListener("blur", finishPointerDrag);
    window.addEventListener("keydown", cancelPointerDrag);
    return () => {
      document.body.style.cursor = previousCursor;
      document.body.style.userSelect = previousUserSelect;
      window.removeEventListener("pointermove", handlePointerMove);
      window.removeEventListener("pointerup", finishPointerDrag);
      window.removeEventListener("pointercancel", finishPointerDrag);
      window.removeEventListener("blur", finishPointerDrag);
      window.removeEventListener("keydown", cancelPointerDrag);
    };
  }, [isPointerDragging, draggableItems.length, stepPx]);

  return (
    <>
      {items.map((item, idx) => {
        const isDragging = pointerDrag?.routeId === item.routeId;
        const translationY = pointerDrag
          ? sideNavItemTranslationY(
              item.routeId,
              pointerDrag.routeId,
              pointerDrag.startIndex,
              pointerDrag.targetIndex,
              pointerDrag.currentOffsetPx,
              stepPx,
              idx,
            )
          : 0;

        return (
          <SideNavItemButton
            key={item.routeId}
            item={item}
            selected={selectedRouteId === item.routeId}
            iconOnly={iconOnly}
            dragging={isDragging}
            translationY={translationY}
            onSelect={() => onSelect(item.routeId)}
            onDragHandlePointerDown={
              item.showDragHandle
                ? (e) => {
                    if (e.button !== 0) return;
                    e.preventDefault();
                    e.stopPropagation();
                    setPointerDrag({
                      routeId: item.routeId,
                      startIndex: idx,
                      startClientY: e.clientY,
                      currentOffsetPx: 0,
                      targetIndex: idx,
                    });
                  }
                : undefined
            }
            draggable={item.showDragHandle}
            onDragStart={() => setHtmlDragIndex(idx)}
            onDragOver={(e) => {
              if (item.showDragHandle) {
                e.preventDefault();
              }
            }}
            onDrop={() => {
              if (htmlDragIndex !== null && htmlDragIndex !== idx && item.showDragHandle) {
                const targetNewIndex = idx > htmlDragIndex ? idx + 1 : idx;
                onMoveItem?.(htmlDragIndex, targetNewIndex);
              }
              setHtmlDragIndex(null);
            }}
            onDragEnd={() => setHtmlDragIndex(null)}
          />
        );
      })}
    </>
  );
};

export const SideNav: React.FC<SideNavProps> = ({
  items,
  bottomItems = [],
  selectedRouteId,
  compactSidebar,
  iconOnly = false,
  onSelect,
  onMoveItem,
  onMoveBottomItem,
}) => {
  useAppLocale();
  const stepPx =
    (iconOnly ? SideNavPixelSpec.railItemHeight : SideNavPixelSpec.itemHeight) +
    SideNavPixelSpec.customItemSpacing;
  const horizontalPadding = iconOnly
    ? SideNavPixelSpec.railContainerHorizontalPadding
    : compactSidebar
      ? SideNavPixelSpec.compactContainerHorizontalPadding
      : SideNavPixelSpec.containerHorizontalPadding;

  return (
    <nav
      aria-label={t("shell:sidebar.mainNavAria")}
      style={{
        flex: 1,
        minHeight: 0,
        overflowY: "auto",
        overflowX: "hidden",
        display: "flex",
        flexDirection: "column",
        padding: `${SideNavPixelSpec.containerVerticalPadding}px ${horizontalPadding}px`,
        boxSizing: "border-box",
      }}
    >
      {items.length === 0 ? (
        !iconOnly && (
          <div
            style={{
              padding: `${SideNavPixelSpec.emptyTopPadding}px ${SideNavPixelSpec.emptyHorizontalPadding}px 2px ${SideNavPixelSpec.emptyHorizontalPadding}px`,
              fontSize: "11px",
              lineHeight: "15px",
              fontWeight: 600,
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            {t("shell:sidebar.emptyPinned")}
          </div>
        )
      ) : (
        <div
          style={{
            display: "flex",
            flexDirection: "column",
            gap: `${SideNavPixelSpec.customItemSpacing}px`,
            flexShrink: 0,
          }}
        >
          <SortableNavGroup
            items={items}
            selectedRouteId={selectedRouteId}
            iconOnly={iconOnly}
            stepPx={stepPx}
            onSelect={onSelect}
            onMoveItem={onMoveItem}
          />
        </div>
      )}

      {/* 分割线分隔上方功能区与底部固定工具区（底部工具项独立排序 + 固定百宝箱） */}
      {items.length > 0 || !iconOnly ? (
        <div
          role="separator"
          aria-orientation="horizontal"
          data-testid={ShellTestTags.bottomDivider}
          style={{
            height: "1px",
            backgroundColor: "var(--motehalo-border)",
            margin: `${SideNavPixelSpec.bottomDividerVerticalMargin}px ${
              iconOnly
                ? SideNavPixelSpec.railBottomDividerHorizontalInset
                : SideNavPixelSpec.bottomDividerHorizontalInset
            }px`,
            flexShrink: 0,
          }}
        />
      ) : (
        <div
          style={{
            height: `${SideNavPixelSpec.emptyFixedTopSpacing}px`,
            flexShrink: 0,
          }}
        />
      )}

      <div
        data-testid={ShellTestTags.bottomGroup}
        style={{
          display: "flex",
          flexDirection: "column",
          gap: `${SideNavPixelSpec.customItemSpacing}px`,
          flexShrink: 0,
        }}
      >
        <SortableNavGroup
          items={bottomItems}
          selectedRouteId={selectedRouteId}
          iconOnly={iconOnly}
          stepPx={stepPx}
          onSelect={onSelect}
          onMoveItem={onMoveBottomItem}
        />

        <SideNavItemButton
          item={FixedToolboxNavItem}
          selected={selectedRouteId === FixedToolboxNavItem.routeId}
          iconOnly={iconOnly}
          onSelect={() => onSelect(FixedToolboxNavItem.routeId)}
        />
      </div>
    </nav>
  );
};
