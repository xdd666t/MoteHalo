// 桌面壳层与侧边栏像素/响应规格（对标 easy_kit ShellSpecs）

import { ShellSidebarModes, type ShellSidebarMode } from "./ShellContracts";

export interface ShellLayoutSpecValue {
  readonly width: number;
  readonly iconOnly: boolean;
  readonly compactSidebar: boolean;
  readonly sidebarWidth: number;
  readonly borderWidth: number;
  readonly headerBottomSpacing: number;
  readonly sideNavHorizontalPadding: number;
  readonly footerLeftPadding: number;
}

export const ShellLayoutSpec = {
  sidebarWidth: 208,
  compactSidebarWidth: 178,
  railSidebarWidth: 60,
  minSidebarWidth: 156,
  maxSidebarWidth: 360,
  minContentWidth: 480,
  compactSidebarWidthThreshold: 188,
  compactSidebarBreakpoint: 980,
  sidebarResizeStep: 12,
  sidebarResizeHandleHitWidth: 8,
  sidebarResizeHandleIndicatorWidth: 2,
  borderWidth: 1,

  /**
   * 计算当前视口宽度下侧边栏允许的最大宽度，确保主工作区保留足够可读空间。
   */
  maxSidebarWidthForViewport(viewportWidth?: number): number {
    if (
      typeof viewportWidth !== "number" ||
      !Number.isFinite(viewportWidth) ||
      viewportWidth <= 0
    ) {
      return ShellLayoutSpec.maxSidebarWidth;
    }
    const viewportBound = Math.floor(viewportWidth - ShellLayoutSpec.minContentWidth);
    return Math.max(
      ShellLayoutSpec.minSidebarWidth,
      Math.min(ShellLayoutSpec.maxSidebarWidth, viewportBound),
    );
  },

  /**
   * 将目标宽度取整并钳制在合法区间内。
   */
  clampSidebarWidth(width: number, viewportWidth?: number): number {
    const maxAllowed = ShellLayoutSpec.maxSidebarWidthForViewport(viewportWidth);
    if (!Number.isFinite(width)) {
      return ShellLayoutSpec.sidebarWidth;
    }
    return Math.max(
      ShellLayoutSpec.minSidebarWidth,
      Math.min(maxAllowed, Math.round(width)),
    );
  },

  /**
   * 解析持久化侧栏宽度文本；空值或非法值回退 null（跟随响应式默认宽度）。
   */
  parsePersistedSidebarWidth(raw: string | null | undefined): number | null {
    const trimmed = (raw ?? "").trim();
    if (!trimmed) {
      return null;
    }
    const parsed = Number(trimmed);
    if (!Number.isFinite(parsed) || parsed <= 0) {
      return null;
    }
    return ShellLayoutSpec.clampSidebarWidth(parsed);
  },

  forWidth(
    width: number,
    preferredSidebarWidth?: number | null,
    sidebarMode: ShellSidebarMode = ShellSidebarModes.expanded,
  ): ShellLayoutSpecValue {
    if (sidebarMode === ShellSidebarModes.rail) {
      return {
        width,
        iconOnly: true,
        compactSidebar: true,
        sidebarWidth: ShellLayoutSpec.railSidebarWidth,
        borderWidth: ShellLayoutSpec.borderWidth,
        headerBottomSpacing: 10,
        sideNavHorizontalPadding: SideNavPixelSpec.railContainerHorizontalPadding,
        footerLeftPadding: 0,
      };
    }

    const hasCustomWidth =
      typeof preferredSidebarWidth === "number" &&
      Number.isFinite(preferredSidebarWidth) &&
      preferredSidebarWidth > 0;
    const sidebarWidth = hasCustomWidth
      ? ShellLayoutSpec.clampSidebarWidth(preferredSidebarWidth, width)
      : width < ShellLayoutSpec.compactSidebarBreakpoint
        ? ShellLayoutSpec.compactSidebarWidth
        : ShellLayoutSpec.sidebarWidth;
    const compactSidebar = hasCustomWidth
      ? sidebarWidth < ShellLayoutSpec.compactSidebarWidthThreshold
      : width < ShellLayoutSpec.compactSidebarBreakpoint;

    return {
      width,
      iconOnly: false,
      compactSidebar,
      sidebarWidth,
      borderWidth: ShellLayoutSpec.borderWidth,
      headerBottomSpacing: 12,
      sideNavHorizontalPadding: compactSidebar ? 7 : 9,
      footerLeftPadding: compactSidebar ? 10 : 14,
    };
  },
} as const;

export const SidebarHeaderPixelSpec = {
  paddingStart: 14,
  compactPaddingStart: 10,
  paddingTop: 14,
  railPaddingTop: 12,
  paddingEnd: 10,
  compactPaddingEnd: 8,
  paddingBottom: 6,
  logoSize: 34,
  compactLogoSize: 30,
  railLogoSize: 32,
  logoFontSize: 16,
  compactLogoFontSize: 14,
  railLogoFontSize: 15,
  logoRadius: 10,
  titleGap: 10,
  brandFontSize: 17,
  compactBrandFontSize: 15,
} as const;

export const SideNavPixelSpec = {
  containerHorizontalPadding: 9,
  compactContainerHorizontalPadding: 7,
  railContainerHorizontalPadding: 8,
  containerVerticalPadding: 2,
  fixedTopSpacing: 4,
  emptyFixedTopSpacing: 6,
  bottomDividerVerticalMargin: 7,
  bottomDividerHorizontalInset: 6,
  railBottomDividerHorizontalInset: 8,
  customItemSpacing: 5,
  itemHeight: 46,
  railItemHeight: 42,
  itemRadius: 12,
  railItemRadius: 11,
  itemHorizontalPadding: 13,
  selectedIndicatorWidth: 3.5,
  selectedIndicatorVerticalInset: 14,
  railSelectedIndicatorVerticalInset: 11,
  indicatorRadius: 4,
  iconSize: 18,
  railIconSize: 19,
  labelStartGap: 11,
  dragHandleWidth: 24,
  dragHandleHeight: 24,
  dragHandleRadius: 7,
  dragHandleIconSize: 15,
  draggingScale: 1.02,
  draggingElevation: 8,
  emptyTopPadding: 10,
  emptyHorizontalPadding: 6,
} as const;

export const ShellFooterPixelSpec = {
  paddingStart: 14,
  compactPaddingStart: 10,
  paddingTop: 10,
  paddingEnd: 10,
  paddingBottom: 12,
  settingsButtonSize: 30,
  railSettingsButtonSize: 34,
  settingsButtonRadius: 9,
  railSettingsButtonRadius: 10,
  settingsIconSize: 16,
  railSettingsIconSize: 17,
} as const;

export function formatShellVersion(version: string): string {
  const clean = version.trim().replace(/^[vV]/, "");
  return clean ? `V${clean}` : "—";
}

/**
 * 计算 Pointer 拖拽过程中每一条侧边栏项的垂直位移动画量，使兄弟项丝滑让位。
 */
export function sideNavItemTranslationY(
  itemRouteId: string,
  draggingRouteId: string | null,
  dragStartIndex: number,
  dragTargetIndex: number,
  dragOffsetPx: number,
  stepPx: number,
  itemIndex?: number,
): number {
  if (!draggingRouteId || dragStartIndex < 0 || dragTargetIndex < 0) {
    return 0;
  }
  if (itemRouteId === draggingRouteId) {
    return dragOffsetPx;
  }
  if (itemIndex === undefined) {
    return 0;
  }
  if (
    dragStartIndex < dragTargetIndex &&
    itemIndex > dragStartIndex &&
    itemIndex <= dragTargetIndex
  ) {
    return -stepPx;
  }
  if (
    dragStartIndex > dragTargetIndex &&
    itemIndex >= dragTargetIndex &&
    itemIndex < dragStartIndex
  ) {
    return stepPx;
  }
  return 0;
}
