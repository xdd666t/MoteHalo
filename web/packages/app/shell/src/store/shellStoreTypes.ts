import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import {
  createScopedStoreContext,
  type DisposableStoreApi,
  type LocalFileRef,
} from "@motehalo/core-foundation";
import {
  findRouteMetaOrFirst,
  getDefaultPinnedRouteIds,
  getRouteMetaById,
  normalizePinnedRouteIds,
  PINNED_ROUTES_EMPTY_SENTINEL,
  type FileRelayPayload,
  type MainRouteId,
} from "@motehalo/core-navigation";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import {
  buildSideNavItems,
  buildSideNavSections,
  ShellSidebarModes,
  SideNavItemStatus,
  type MoteHaloSideNavItem,
  type ShellSidebarMode,
  type SideNavSections,
} from "../ShellContracts";

export interface ShellStoreState {
  readonly activeRoute: MainRouteId;
  readonly visitedRoutes: readonly MainRouteId[];
  readonly sidebarMode: ShellSidebarMode;
  readonly sidebarWidth: number | null;
  readonly pinnedRouteIds: readonly MainRouteId[];
  readonly toolboxSearchQuery: string;

  readonly commandPaletteOpen: boolean;
  readonly highlightEngineId: string | null;
  readonly droppedFiles: readonly LocalFileRef[];
  readonly stagingDrop: boolean;
  readonly dragActive: boolean;

  readonly pendingRelay: FileRelayPayload | null;

  readonly appVersion: string;
  readonly platformKey: string;
  readonly windowMaximized: boolean;

  readonly clearHighlightEngine: () => void;
  readonly setCommandPaletteOpen: (open: boolean) => void;
  readonly toggleCommandPalette: () => void;
  readonly setDragActive: (active: boolean) => void;
  readonly setDroppedFiles: (files: readonly LocalFileRef[]) => void;

  readonly navigate: (route: MainRouteId, opts?: { highlightEngineId?: string }) => void;
  readonly relayToWorkshop: (payload: Omit<FileRelayPayload, "id">) => void;
  readonly consumeRelay: (route: MainRouteId) => FileRelayPayload | null;
  readonly stageBrowserFiles: (
    files: FileList | readonly File[],
    openDropPicker?: boolean,
  ) => Promise<LocalFileRef[]>;
  readonly pickNativeFiles: (openDropPicker?: boolean) => Promise<LocalFileRef[]>;

  readonly setSidebarMode: (mode: ShellSidebarMode) => void;
  readonly cycleSidebarMode: () => void;
  readonly toggleSidebarRail: () => void;
  readonly toggleSidebarHidden: () => void;
  readonly previewSidebarWidth: (width: number, viewportWidth?: number) => void;
  readonly commitSidebarWidth: (width: number, viewportWidth?: number) => void;
  readonly resetSidebarWidth: () => void;

  readonly pinRoute: (routeId: MainRouteId) => void;
  readonly unpinRoute: (routeId: MainRouteId) => void;
  readonly togglePinRoute: (routeId: MainRouteId) => void;
  readonly moveVisiblePinnedRoute: (oldIndex: number, newIndex: number) => void;
  readonly moveVisibleBottomPinnedRoute: (oldIndex: number, newIndex: number) => void;
  readonly setToolboxSearchQuery: (query: string) => void;

  readonly openPath: (path: string) => void;
  readonly minimizeWindow: () => void;
  readonly maximizeWindow: () => void;
  readonly closeWindow: () => void;
  readonly startWindowDrag: () => void;
}

export type ShellStore = DisposableStoreApi<ShellStoreState>;

export interface ShellPinnedTracker {
  getRaw(): readonly MainRouteId[];
  setRaw(ids: readonly MainRouteId[]): void;
  persistRaw(ids: readonly MainRouteId[]): void;
  persistVisible(ids: readonly MainRouteId[]): void;
}

export function parseRawRouteIds(raw: string | null | undefined): MainRouteId[] {
  const trimmed = (raw ?? "").trim();
  if (!trimmed) return [...getDefaultPinnedRouteIds()];
  if (trimmed === PINNED_ROUTES_EMPTY_SENTINEL) return [];
  if (trimmed.startsWith("[")) {
    try {
      const parsed = JSON.parse(trimmed);
      if (Array.isArray(parsed)) {
        return Array.from(new Set(parsed.map((v) => String(v).trim()).filter(Boolean)));
      }
    } catch {
      return [...getDefaultPinnedRouteIds()];
    }
  }
  return Array.from(new Set(trimmed.split(",").map((s) => s.trim()).filter(Boolean)));
}

export function createShellPinnedTracker(env: AppEnvironment): ShellPinnedTracker {
  // 保留原始持久化固定列表，避免动态注册的扩展模块在启动挂载前被误剪除
  let rawPinnedRouteIds: MainRouteId[] = [...getDefaultPinnedRouteIds()];

  const persistRaw = (ids: readonly MainRouteId[]): void => {
    const dedup = Array.from(new Set(ids.map((x) => x.trim()).filter(Boolean)));
    rawPinnedRouteIds = dedup;
    const serialized = dedup.length === 0 ? PINNED_ROUTES_EMPTY_SENTINEL : dedup.join(",");
    env.traceManager.set(OperationTraceKeys.shellPinnedRoutes, serialized);
  };

  return {
    getRaw: () => rawPinnedRouteIds,
    setRaw: (ids) => {
      rawPinnedRouteIds = [...ids];
    },
    persistRaw,
    persistVisible: (ids) => {
      const registeredHidden = rawPinnedRouteIds.filter((id) => !getRouteMetaById(id));
      persistRaw([...normalizePinnedRouteIds(ids), ...registeredHidden]);
    },
  };
}

export function selectSideNavSections(
  state: Pick<ShellStoreState, "pinnedRouteIds" | "activeRoute">,
): SideNavSections {
  return buildSideNavSections(state.pinnedRouteIds, state.activeRoute);
}

export function selectSideNavItems(
  state: Pick<ShellStoreState, "pinnedRouteIds" | "activeRoute">,
): MoteHaloSideNavItem[] {
  return buildSideNavItems(state.pinnedRouteIds, state.activeRoute);
}

export function selectVisiblePinnedRouteIds(
  state: Pick<ShellStoreState, "pinnedRouteIds" | "activeRoute">,
): MainRouteId[] {
  return selectSideNavSections(state)
    .mainItems
    .filter((item) => item.status === SideNavItemStatus.Pinned)
    .map((item) => item.routeId);
}

export function selectVisibleBottomPinnedRouteIds(
  state: Pick<ShellStoreState, "pinnedRouteIds" | "activeRoute">,
): MainRouteId[] {
  return selectSideNavSections(state)
    .bottomUtilityItems
    .filter((item) => item.status === SideNavItemStatus.Pinned)
    .map((item) => item.routeId);
}

export function isSidebarHidden(state: Pick<ShellStoreState, "sidebarMode">): boolean {
  return state.sidebarMode === ShellSidebarModes.hidden;
}

export function isSidebarRail(state: Pick<ShellStoreState, "sidebarMode">): boolean {
  return state.sidebarMode === ShellSidebarModes.rail;
}

export function getDefaultRouteMeta(route: MainRouteId) {
  return findRouteMetaOrFirst(route);
}

export const ShellStoreContext = createScopedStoreContext<ShellStoreState, ShellStore>(
  "ShellStore",
);
