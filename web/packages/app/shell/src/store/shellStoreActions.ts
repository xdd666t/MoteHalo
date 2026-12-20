import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import {
  getDefaultHomeRouteId,
  getDefaultPinnedRouteIds,
  getRouteMetaById,
  MainRouteIds,
  normalizeActiveRouteId,
  normalizePinnedRouteIds,
  type FileRelayPayload,
  type MainRouteId,
} from "@motehalo/core-navigation";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import {
  nextShellSidebarMode,
  reorderVisiblePinnedRoutes,
  ShellSidebarModes,
  type ShellSidebarMode,
} from "../ShellContracts";
import { ShellLayoutSpec } from "../ShellSpecs";
import {
  isSidebarHidden,
  selectVisibleBottomPinnedRouteIds,
  selectVisiblePinnedRouteIds,
  type ShellPinnedTracker,
  type ShellStoreState,
} from "./shellStoreTypes";

type ShellSet = (
  partial:
    | Partial<ShellStoreState>
    | ((state: ShellStoreState) => Partial<ShellStoreState>),
) => void;
type ShellGet = () => ShellStoreState;

interface ShellActionContext {
  readonly env: AppEnvironment;
  readonly pinnedTracker: ShellPinnedTracker;
  readonly isDisposed: () => boolean;
  readonly set: ShellSet;
  readonly get: ShellGet;
}

function buildNavigationAndSidebarActions(ctx: ShellActionContext) {
  const { env, pinnedTracker, set, get } = ctx;

  const applyRoute = (route: MainRouteId, highlightEngineId?: string) => {
    set((prev) => ({
      activeRoute: route,
      visitedRoutes: prev.visitedRoutes.includes(route)
        ? prev.visitedRoutes
        : [...prev.visitedRoutes, route],
      ...(highlightEngineId !== undefined ? { highlightEngineId } : {}),
    }));
  };

  const applyPinnedRouteIds = (routeIds: readonly MainRouteId[]) => {
    const normalized = normalizePinnedRouteIds(routeIds);
    const prev = get();
    const same =
      normalized.length === prev.pinnedRouteIds.length &&
      normalized.every((id, idx) => id === prev.pinnedRouteIds[idx]);
    if (!same) set({ pinnedRouteIds: normalized });
  };

  const setSidebarMode = (mode: ShellSidebarMode) => {
    if (get().sidebarMode !== mode) set({ sidebarMode: mode });
    env.traceManager.set(OperationTraceKeys.shellSidebarMode, mode);
    env.traceManager.set(
      OperationTraceKeys.shellSidebarHidden,
      String(mode === ShellSidebarModes.hidden),
    );
  };

  const navigate = (route: MainRouteId, opts?: { highlightEngineId?: string }) => {
    const normalized = normalizeActiveRouteId(route);
    applyRoute(normalized, opts?.highlightEngineId);
    env.traceManager.set(OperationTraceKeys.shellActiveRoute, normalized);
  };

  const pinRoute = (routeId: MainRouteId) => {
    const meta = getRouteMetaById(routeId);
    if (!meta || !meta.pinEligible) return;
    const cur = get().pinnedRouteIds;
    if (cur.includes(routeId)) return;
    const next = normalizePinnedRouteIds([...cur, routeId]);
    applyPinnedRouteIds(next);
    pinnedTracker.persistVisible(next);
  };

  const unpinRoute = (routeId: MainRouteId) => {
    const cur = get().pinnedRouteIds;
    if (!cur.includes(routeId)) return;
    const next = normalizePinnedRouteIds(cur.filter((id) => id !== routeId));
    const wasActive = get().activeRoute === routeId;
    applyPinnedRouteIds(next);
    pinnedTracker.persistVisible(next);
    if (wasActive) navigate(MainRouteIds.toolbox);
  };

  const reorderPinnedGroup = (
    visibleIds: readonly MainRouteId[],
    oldIndex: number,
    newIndex: number,
  ) => {
    const cur = get();
    const reordered = reorderVisiblePinnedRoutes(
      cur.pinnedRouteIds,
      visibleIds,
      oldIndex,
      newIndex,
    );
    if (reordered.join(",") === cur.pinnedRouteIds.join(",")) return;
    applyPinnedRouteIds(reordered);
    pinnedTracker.persistVisible(reordered);
  };

  return {
    navigate,
    setSidebarMode,
    cycleSidebarMode: () => setSidebarMode(nextShellSidebarMode(get().sidebarMode)),
    toggleSidebarRail: () => {
      const next =
        get().sidebarMode === ShellSidebarModes.rail
          ? ShellSidebarModes.expanded
          : ShellSidebarModes.rail;
      setSidebarMode(next);
    },
    toggleSidebarHidden: () => {
      const next = isSidebarHidden(get())
        ? ShellSidebarModes.expanded
        : ShellSidebarModes.hidden;
      setSidebarMode(next);
    },
    previewSidebarWidth: (width: number, viewportWidth?: number) => {
      const clamped = ShellLayoutSpec.clampSidebarWidth(width, viewportWidth);
      if (get().sidebarWidth !== clamped) set({ sidebarWidth: clamped });
    },
    commitSidebarWidth: (width: number, viewportWidth?: number) => {
      const clamped = ShellLayoutSpec.clampSidebarWidth(width, viewportWidth);
      if (get().sidebarWidth !== clamped) set({ sidebarWidth: clamped });
      env.traceManager.set(OperationTraceKeys.shellSidebarWidth, String(clamped));
    },
    resetSidebarWidth: () => {
      if (get().sidebarWidth !== null) set({ sidebarWidth: null });
      env.traceManager.set(OperationTraceKeys.shellSidebarWidth, "");
    },
    pinRoute,
    unpinRoute,
    togglePinRoute: (routeId: MainRouteId) => {
      if (get().pinnedRouteIds.includes(routeId)) unpinRoute(routeId);
      else pinRoute(routeId);
    },
    moveVisiblePinnedRoute: (oldIndex: number, newIndex: number) => {
      reorderPinnedGroup(selectVisiblePinnedRouteIds(get()), oldIndex, newIndex);
    },
    moveVisibleBottomPinnedRoute: (oldIndex: number, newIndex: number) => {
      reorderPinnedGroup(selectVisibleBottomPinnedRouteIds(get()), oldIndex, newIndex);
    },
  };
}

function buildFileRelayAndWindowActions(
  ctx: ShellActionContext,
  navigate: ShellStoreState["navigate"],
) {
  const { env, isDisposed, set, get } = ctx;
  return {
    relayToWorkshop: (payload: Omit<FileRelayPayload, "id">) => {
      const full: FileRelayPayload = {
        ...payload,
        id: `relay-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
      };
      set({ pendingRelay: full });
      navigate(full.targetRoute);
    },
    consumeRelay: (route: MainRouteId) => {
      const cur = get().pendingRelay;
      if (!cur || cur.targetRoute !== route) return null;
      set({ pendingRelay: null });
      return cur;
    },
    stageBrowserFiles: async (files: FileList | readonly File[], openDropPicker = true) => {
      const list = Array.from(files);
      if (list.length === 0) return [];
      set({ stagingDrop: true, dragActive: false });
      try {
        const refs = await env.backend.stageFiles(list);
        if (openDropPicker) {
          set({ droppedFiles: refs, dragActive: false, stagingDrop: false });
        } else {
          set({ stagingDrop: false });
        }
        return refs;
      } catch (err) {
        set({ stagingDrop: false });
        showMoteHaloToast(err instanceof Error ? err.message : t("shell:dropOverlay.stageFailed"));
        return [];
      }
    },
    pickNativeFiles: async (openDropPicker = true) => {
      try {
        const res = await env.backend.call("host.pickFiles", {
          title: t("shell:dropOverlay.pickFilesTitle"),
        });
        if (!res.paths || res.paths.length === 0) return [];
        const refs = await env.backend.registerLocalFiles(res.paths);
        if (refs.length > 0 && openDropPicker) {
          set({ droppedFiles: refs, dragActive: false, stagingDrop: false });
        }
        return refs;
      } catch {
        return [];
      }
    },
    openPath: (path: string) => {
      void env.backend.call("host.showInFolder", { path }).catch(() => {});
    },
    minimizeWindow: () => {
      void env.backend.call("host.minimizeWindow", {}).catch(() => {});
    },
    maximizeWindow: () => {
      void env.backend
        .call("host.maximizeWindow", {})
        .then((res) => {
          if (!isDisposed() && res && typeof res.maximized === "boolean") {
            set({ windowMaximized: res.maximized });
          }
        })
        .catch(() => {});
    },
    closeWindow: () => {
      void env.backend.call("host.closeWindow", {}).catch(() => {});
    },
    startWindowDrag: () => {
      env.backend.startWindowDrag();
    },
  };
}

export function createShellStoreInitialState(ctx: ShellActionContext): ShellStoreState {
  const { env, set, get } = ctx;
  const defaultHome = getDefaultHomeRouteId();
  const navAndSidebar = buildNavigationAndSidebarActions(ctx);
  const relayAndWindow = buildFileRelayAndWindowActions(ctx, navAndSidebar.navigate);

  return {
    activeRoute: defaultHome,
    visitedRoutes: [defaultHome],
    sidebarMode: ShellSidebarModes.expanded,
    sidebarWidth: null,
    pinnedRouteIds: [...getDefaultPinnedRouteIds()],
    toolboxSearchQuery: "",
    commandPaletteOpen: false,
    highlightEngineId: null,
    droppedFiles: [],
    stagingDrop: false,
    dragActive: false,
    pendingRelay: null,
    appVersion: "0.1.0",
    platformKey: "windows/amd64",
    windowMaximized: false,
    clearHighlightEngine: () => {
      if (get().highlightEngineId !== null) set({ highlightEngineId: null });
    },
    setCommandPaletteOpen: (open) => {
      if (get().commandPaletteOpen !== open) set({ commandPaletteOpen: open });
    },
    toggleCommandPalette: () => {
      set((prev) => ({ commandPaletteOpen: !prev.commandPaletteOpen }));
    },
    setDragActive: (active) => {
      if (get().dragActive !== active) set({ dragActive: active });
    },
    setDroppedFiles: (files) => {
      set({ droppedFiles: files, dragActive: false, stagingDrop: false });
    },
    setToolboxSearchQuery: (query) => {
      if (get().toolboxSearchQuery !== query) set({ toolboxSearchQuery: query });
      env.traceManager.set(OperationTraceKeys.toolboxSearchQuery, query);
    },
    ...navAndSidebar,
    ...relayAndWindow,
  };
}
