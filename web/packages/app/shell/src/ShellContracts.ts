import {
  BuiltInToolboxRouteMeta,
  getRegisteredRoutes,
  getRouteMetaById,
  MainRouteIds,
  normalizePinnedRouteIds,
  type MainRouteId,
  type RouteMeta,
} from "@motehalo/core-navigation";

export const ShellSidebarModes = {
  expanded: "expanded",
  rail: "rail",
  hidden: "hidden",
} as const;

export type ShellSidebarMode =
  (typeof ShellSidebarModes)[keyof typeof ShellSidebarModes];

export function normalizeShellSidebarMode(
  raw: string | null | undefined,
  legacyHidden = false,
): ShellSidebarMode {
  const trimmed = (raw ?? "").trim();
  if (trimmed === ShellSidebarModes.rail) return ShellSidebarModes.rail;
  if (trimmed === ShellSidebarModes.hidden) return ShellSidebarModes.hidden;
  if (trimmed === ShellSidebarModes.expanded) {
    return legacyHidden ? ShellSidebarModes.hidden : ShellSidebarModes.expanded;
  }
  return legacyHidden ? ShellSidebarModes.hidden : ShellSidebarModes.expanded;
}

export function nextShellSidebarMode(current: ShellSidebarMode): ShellSidebarMode {
  if (current === ShellSidebarModes.expanded) return ShellSidebarModes.rail;
  if (current === ShellSidebarModes.rail) return ShellSidebarModes.hidden;
  return ShellSidebarModes.expanded;
}

export const SideNavItemStatus = {
  Fixed: "Fixed",
  Pinned: "Pinned",
  TransientSelected: "TransientSelected",
} as const;

export type SideNavItemStatusType =
  (typeof SideNavItemStatus)[keyof typeof SideNavItemStatus];

export interface MoteHaloSideNavItem {
  readonly routeId: MainRouteId;
  readonly label: string;
  readonly fullLabel: string;
  readonly status: SideNavItemStatusType;
  readonly removable: boolean;
  readonly showDragHandle: boolean;
}

export const ShellTestTags = {
  sidebar: "motehalo-sidebar",
  sidebarResizeHandle: "motehalo-sidebar-resize-handle",
  sidebarToggle: "topbar-sidebar-toggle",
  bottomDivider: "motehalo-sidebar-bottom-divider",
  bottomGroup: "motehalo-sidebar-bottom-group",
  footer: "motehalo-sidebar-footer",
  settingsButton: "nav-settings",
  toolbox: "motehalo-toolbox-page",
  toolboxSearch: "toolbox-search-input",
  item: (routeId: string) => `nav-${routeId}`,
  dragHandle: (routeId: string) => `side-nav-drag-handle-${routeId}`,
  toolboxCard: (routeId: string) => `toolbox-card-${routeId}`,
  toolboxPinAction: (routeId: string) => `toolbox-pin-action-${routeId}`,
} as const;

export function getToolboxRouteMetas(): readonly RouteMeta[] {
  return getRegisteredRoutes().filter((route) => route.visibleInToolbox);
}

export const FixedToolboxNavItem: MoteHaloSideNavItem = {
  routeId: MainRouteIds.toolbox,
  get label() {
    return BuiltInToolboxRouteMeta.shortLabel;
  },
  get fullLabel() {
    return BuiltInToolboxRouteMeta.label;
  },
  status: SideNavItemStatus.Fixed,
  removable: false,
  showDragHandle: false,
};

export interface SideNavSections {
  readonly mainItems: readonly MoteHaloSideNavItem[];
  readonly bottomUtilityItems: readonly MoteHaloSideNavItem[];
}

/**
 * 将侧边栏主导航拆分为上方主功能区（可拖拽排序与移除 + 临时选中）与下方固定工具区（系统工具等底部锚定项，固定于百宝箱正上方，支持组内独立拖拽排序与移除）。
 */
export function buildSideNavSections(
  pinnedRouteIds: readonly MainRouteId[],
  activeRoute: MainRouteId,
): SideNavSections {
  const normalizedPinned = normalizePinnedRouteIds(pinnedRouteIds);
  const mainItems: MoteHaloSideNavItem[] = [];
  const bottomUtilityItems: MoteHaloSideNavItem[] = [];

  for (const id of normalizedPinned) {
    const meta = getRouteMetaById(id);
    if (!meta) continue;
    const isBottom = meta.pinPlacement === "bottom";
    const entry: MoteHaloSideNavItem = {
      routeId: meta.id,
      label: meta.shortLabel,
      fullLabel: meta.label,
      status: SideNavItemStatus.Pinned,
      removable: true,
      showDragHandle: true,
    };
    if (isBottom) {
      bottomUtilityItems.push(entry);
    } else {
      mainItems.push(entry);
    }
  }

  if (
    activeRoute !== MainRouteIds.toolbox &&
    activeRoute !== MainRouteIds.settings &&
    !normalizedPinned.includes(activeRoute)
  ) {
    const meta = getRouteMetaById(activeRoute);
    if (meta && meta.pinEligible) {
      const entry: MoteHaloSideNavItem = {
        routeId: meta.id,
        label: meta.shortLabel,
        fullLabel: meta.label,
        status: SideNavItemStatus.TransientSelected,
        removable: false,
        showDragHandle: false,
      };
      if (meta.pinPlacement === "bottom") {
        bottomUtilityItems.push(entry);
      } else {
        mainItems.push(entry);
      }
    }
  }

  return { mainItems, bottomUtilityItems };
}

/**
 * 构建侧边栏主导航完整平铺列表（上方主功能区 + 底部固定工具区）。
 */
export function buildSideNavItems(
  pinnedRouteIds: readonly MainRouteId[],
  activeRoute: MainRouteId,
): MoteHaloSideNavItem[] {
  const { mainItems, bottomUtilityItems } = buildSideNavSections(pinnedRouteIds, activeRoute);
  return [...mainItems, ...bottomUtilityItems];
}

/**
 * 按可见固定项索引重排完整固定路由列表（与 easy_kit 一致，支持 oldIndex -> newIndex 插入语义）。
 */
export function reorderVisiblePinnedRoutes(
  pinnedRouteIds: readonly MainRouteId[],
  visiblePinnedIds: readonly MainRouteId[],
  oldIndex: number,
  newIndex: number,
): MainRouteId[] {
  if (
    oldIndex < 0 ||
    oldIndex >= visiblePinnedIds.length ||
    newIndex < 0 ||
    newIndex > visiblePinnedIds.length
  ) {
    return normalizePinnedRouteIds(pinnedRouteIds);
  }
  const adjustedTarget = newIndex > oldIndex ? newIndex - 1 : newIndex;
  if (adjustedTarget === oldIndex) {
    return normalizePinnedRouteIds(pinnedRouteIds);
  }

  const nextVisible = [...visiblePinnedIds];
  const [moved] = nextVisible.splice(oldIndex, 1);
  if (!moved) {
    return normalizePinnedRouteIds(pinnedRouteIds);
  }
  nextVisible.splice(adjustedTarget, 0, moved);

  const visibleSet = new Set<MainRouteId>(visiblePinnedIds);
  const merged: MainRouteId[] = [];
  let cursor = 0;
  for (const id of normalizePinnedRouteIds(pinnedRouteIds)) {
    if (visibleSet.has(id)) {
      const replacement = nextVisible[cursor++];
      if (replacement) merged.push(replacement);
    } else {
      merged.push(id);
    }
  }
  return normalizePinnedRouteIds(merged);
}
