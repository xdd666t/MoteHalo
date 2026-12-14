import type { AppEnvironment } from "@mote/app-desktop-ipc";
import { showMoteToast } from "@mote/core-design-system";
import {
  createScopedStoreContext,
  createStore,
  type DisposableStoreApi,
  type LocalFileRef,
} from "@mote/core-foundation";
import {
  findRouteMetaOrFirst,
  getDefaultHomeRouteId,
  getDefaultPinnedRouteIds,
  getRouteMetaById,
  MainRouteIds,
  normalizeActiveRouteId,
  normalizePinnedRouteIds,
  parsePinnedRouteIds,
  PINNED_ROUTES_EMPTY_SENTINEL,
  subscribeFeatureManifests,
  subscribePurgedFeatureRoutes,
  type FileRelayPayload,
  type MainRouteId,
} from "@mote/core-navigation";
import { OperationTraceKeys } from "@mote/core-persistence";
import {
  buildSideNavItems,
  buildSideNavSections,
  nextShellSidebarMode,
  normalizeShellSidebarMode,
  reorderVisiblePinnedRoutes,
  ShellSidebarModes,
  SideNavItemStatus,
  type MoteSideNavItem,
  type ShellSidebarMode,
  type SideNavSections,
} from "./ShellContracts";
import { ShellLayoutSpec } from "./ShellSpecs";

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

export function selectSideNavSections(
  state: Pick<ShellStoreState, "pinnedRouteIds" | "activeRoute">,
): SideNavSections {
  return buildSideNavSections(state.pinnedRouteIds, state.activeRoute);
}

export function selectSideNavItems(
  state: Pick<ShellStoreState, "pinnedRouteIds" | "activeRoute">,
): MoteSideNavItem[] {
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

export function createShellStore(env: AppEnvironment): ShellStore {
  let disposed = false;
  const unsubs: Array<() => void> = [];
  const defaultHome = getDefaultHomeRouteId();

  const parseRawRouteIds = (raw: string | null | undefined): MainRouteId[] => {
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
  };

  // 保留原始持久化固定列表，避免动态注册的扩展模块在启动挂载前被误剪除
  let rawPinnedRouteIds: MainRouteId[] = [...getDefaultPinnedRouteIds()];

  const persistRawPinnedRoutes = (ids: readonly MainRouteId[]): void => {
    const dedup = Array.from(new Set(ids.map((x) => x.trim()).filter(Boolean)));
    rawPinnedRouteIds = dedup;
    const serialized = dedup.length === 0 ? PINNED_ROUTES_EMPTY_SENTINEL : dedup.join(",");
    env.traceManager.set(OperationTraceKeys.shellPinnedRoutes, serialized);
  };

  const persistPinnedRoutes = (ids: readonly MainRouteId[]): void => {
    const registeredHidden = rawPinnedRouteIds.filter((id) => !getRouteMetaById(id));
    persistRawPinnedRoutes([...normalizePinnedRouteIds(ids), ...registeredHidden]);
  };

  const store = createStore<ShellStoreState>()((set, get) => {
    const applyRoute = (route: MainRouteId, highlightEngineId?: string) => {
      set((prev) => {
        const visitedRoutes = prev.visitedRoutes.includes(route)
          ? prev.visitedRoutes
          : [...prev.visitedRoutes, route];
        return {
          activeRoute: route,
          visitedRoutes,
          ...(highlightEngineId !== undefined ? { highlightEngineId } : {}),
        };
      });
    };

    const applyPinnedRouteIds = (routeIds: readonly MainRouteId[]) => {
      const normalized = normalizePinnedRouteIds(routeIds);
      const prev = get();
      const same =
        normalized.length === prev.pinnedRouteIds.length &&
        normalized.every((id, idx) => id === prev.pinnedRouteIds[idx]);
      if (same) return;
      set({
        pinnedRouteIds: normalized,
      });
    };

    const setSidebarMode = (mode: ShellSidebarMode) => {
      if (get().sidebarMode !== mode) {
        set({ sidebarMode: mode });
      }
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
      persistPinnedRoutes(next);
    };

    const unpinRoute = (routeId: MainRouteId) => {
      const cur = get().pinnedRouteIds;
      if (!cur.includes(routeId)) return;
      const next = normalizePinnedRouteIds(cur.filter((id) => id !== routeId));
      const wasActive = get().activeRoute === routeId;
      applyPinnedRouteIds(next);
      persistPinnedRoutes(next);
      if (wasActive) {
        navigate(MainRouteIds.toolbox);
      }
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
      persistPinnedRoutes(reordered);
    };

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
        if (get().highlightEngineId !== null) {
          set({ highlightEngineId: null });
        }
      },

      setCommandPaletteOpen: (open) => {
        if (get().commandPaletteOpen !== open) {
          set({ commandPaletteOpen: open });
        }
      },

      toggleCommandPalette: () => {
        set((prev) => ({ commandPaletteOpen: !prev.commandPaletteOpen }));
      },

      setDragActive: (active) => {
        if (get().dragActive !== active) {
          set({ dragActive: active });
        }
      },

      setDroppedFiles: (files) => {
        set({ droppedFiles: files, dragActive: false, stagingDrop: false });
      },

      navigate,

      relayToWorkshop: (payload) => {
        const full: FileRelayPayload = {
          ...payload,
          id: `relay-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
        };
        set({ pendingRelay: full });
        navigate(full.targetRoute);
      },

      consumeRelay: (route) => {
        const cur = get().pendingRelay;
        if (!cur || cur.targetRoute !== route) return null;
        set({ pendingRelay: null });
        return cur;
      },

      stageBrowserFiles: async (files, openDropPicker = true) => {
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
          showMoteToast(err instanceof Error ? err.message : "暂存本地文件失败");
          return [];
        }
      },

      pickNativeFiles: async (openDropPicker = true) => {
        try {
          const res = await env.backend.call("host.pickFiles", {
            title: "选择本地文件投递到 Mote",
          });
          if (!res.paths || res.paths.length === 0) return [];
          const refs = await env.backend.registerLocalFiles(res.paths);
          if (refs.length > 0) {
            if (openDropPicker) {
              set({ droppedFiles: refs, dragActive: false, stagingDrop: false });
            }
          }
          return refs;
        } catch {
          return [];
        }
      },

      setSidebarMode,

      cycleSidebarMode: () => {
        setSidebarMode(nextShellSidebarMode(get().sidebarMode));
      },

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

      previewSidebarWidth: (width, viewportWidth) => {
        const clamped = ShellLayoutSpec.clampSidebarWidth(width, viewportWidth);
        if (get().sidebarWidth !== clamped) {
          set({ sidebarWidth: clamped });
        }
      },

      commitSidebarWidth: (width, viewportWidth) => {
        const clamped = ShellLayoutSpec.clampSidebarWidth(width, viewportWidth);
        if (get().sidebarWidth !== clamped) {
          set({ sidebarWidth: clamped });
        }
        env.traceManager.set(OperationTraceKeys.shellSidebarWidth, String(clamped));
      },

      resetSidebarWidth: () => {
        if (get().sidebarWidth !== null) {
          set({ sidebarWidth: null });
        }
        env.traceManager.set(OperationTraceKeys.shellSidebarWidth, "");
      },

      pinRoute,
      unpinRoute,

      togglePinRoute: (routeId) => {
        if (get().pinnedRouteIds.includes(routeId)) {
          unpinRoute(routeId);
        } else {
          pinRoute(routeId);
        }
      },

      moveVisiblePinnedRoute: (oldIndex, newIndex) => {
        reorderPinnedGroup(selectVisiblePinnedRouteIds(get()), oldIndex, newIndex);
      },

      moveVisibleBottomPinnedRoute: (oldIndex, newIndex) => {
        reorderPinnedGroup(selectVisibleBottomPinnedRouteIds(get()), oldIndex, newIndex);
      },

      setToolboxSearchQuery: (query) => {
        if (get().toolboxSearchQuery !== query) {
          set({ toolboxSearchQuery: query });
        }
        env.traceManager.set(OperationTraceKeys.toolboxSearchQuery, query);
      },

      openPath: (path) => {
        void env.backend.call("host.showInFolder", { path }).catch(() => {});
      },

      minimizeWindow: () => {
        void env.backend.call("host.minimizeWindow", {}).catch(() => {});
      },

      maximizeWindow: () => {
        void env.backend
          .call("host.maximizeWindow", {})
          .then((res) => {
            if (!disposed && res && typeof res.maximized === "boolean") {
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
  });

  const hydrateLocalTrace = (): void => {
    const savedRoute = normalizeActiveRouteId(
      env.traceManager.get(OperationTraceKeys.shellActiveRoute),
    );
    const legacyHidden =
      env.traceManager.get(OperationTraceKeys.shellSidebarHidden) === "true";
    const savedMode = normalizeShellSidebarMode(
      env.traceManager.get(OperationTraceKeys.shellSidebarMode),
      legacyHidden,
    );
    const rawWidth = env.traceManager.get(OperationTraceKeys.shellSidebarWidth);
    const parsedWidth = ShellLayoutSpec.parsePersistedSidebarWidth(rawWidth);
    const normalizedWidthStr = parsedWidth === null ? "" : String(parsedWidth);
    if (rawWidth !== "" && rawWidth !== normalizedWidthStr) {
      env.traceManager.set(OperationTraceKeys.shellSidebarWidth, normalizedWidthStr);
    }
    const rawPinned = env.traceManager.get(OperationTraceKeys.shellPinnedRoutes);
    rawPinnedRouteIds = parseRawRouteIds(rawPinned);
    const parsedPinned = normalizePinnedRouteIds(parsePinnedRouteIds(rawPinned));
    const savedToolboxQuery = env.traceManager.get(OperationTraceKeys.toolboxSearchQuery);

    store.setState((prev) => ({
      activeRoute: savedRoute,
      visitedRoutes: prev.visitedRoutes.includes(savedRoute)
        ? prev.visitedRoutes
        : [...prev.visitedRoutes, savedRoute],
      sidebarMode: savedMode,
      sidebarWidth: parsedWidth,
      pinnedRouteIds: parsedPinned,
      toolboxSearchQuery: savedToolboxQuery,
    }));
  };

  hydrateLocalTrace();

  unsubs.push(
    subscribeFeatureManifests(() => {
      const nextPinned = normalizePinnedRouteIds(rawPinnedRouteIds);
      store.setState((prev) => {
        const nextVisited = prev.visitedRoutes.filter(
          (id) => id === MainRouteIds.toolbox || Boolean(getRouteMetaById(id)),
        );
        const activeValid =
          prev.activeRoute === MainRouteIds.toolbox || Boolean(getRouteMetaById(prev.activeRoute));
        const nextActive = activeValid ? prev.activeRoute : MainRouteIds.toolbox;
        const visitedEnsured = nextVisited.includes(nextActive)
          ? nextVisited
          : [...nextVisited, nextActive];
        return {
          activeRoute: nextActive,
          visitedRoutes: visitedEnsured,
          pinnedRouteIds: nextPinned,
        };
      });
    }),
    subscribePurgedFeatureRoutes((purgedIds) => {
      if (purgedIds.length === 0) return;
      const purgedSet = new Set(purgedIds);
      const nextRaw = rawPinnedRouteIds.filter((id) => !purgedSet.has(id));
      if (nextRaw.length !== rawPinnedRouteIds.length) {
        persistRawPinnedRoutes(nextRaw);
      }
      const nextVisible = normalizePinnedRouteIds(nextRaw);
      store.setState((prev) => ({
        pinnedRouteIds: nextVisible,
        visitedRoutes: prev.visitedRoutes.filter((id) => !purgedSet.has(id)),
        activeRoute: purgedSet.has(prev.activeRoute) ? MainRouteIds.toolbox : prev.activeRoute,
      }));
    }),
    env.backend.subscribe("trace.updated", (payload) => {
      const updates = (payload as { updates?: Record<string, string> } | null)?.updates;
      if (!updates || typeof updates !== "object") return;
      env.traceManager.applyRemoteUpdates?.(updates);
      const touchesShell =
        typeof updates[OperationTraceKeys.shellActiveRoute] === "string" ||
        typeof updates[OperationTraceKeys.shellSidebarMode] === "string" ||
        typeof updates[OperationTraceKeys.shellSidebarHidden] === "string" ||
        typeof updates[OperationTraceKeys.shellSidebarWidth] === "string" ||
        typeof updates[OperationTraceKeys.shellPinnedRoutes] === "string" ||
        typeof updates[OperationTraceKeys.toolboxSearchQuery] === "string";
      if (touchesShell) {
        hydrateLocalTrace();
      }
    }),
    env.backend.subscribe("host.windowState", (payload) => {
      if (payload && typeof payload === "object" && typeof payload.maximized === "boolean") {
        store.setState({ windowMaximized: payload.maximized });
      }
    }),
    env.backend.subscribe("host.navigateRoute", (payload) => {
      const targetRoute = typeof payload?.route === "string" ? payload.route.trim() : "";
      if (!targetRoute) return;
      const normalizedRoute = normalizeActiveRouteId(targetRoute);
      const subTab = typeof payload?.subTab === "string" ? payload.subTab.trim() : "";
      if (subTab) {
        store.getState().relayToWorkshop({
          targetRoute: normalizedRoute,
          subTab,
          files: [],
        });
      } else {
        store.getState().navigate(normalizedRoute);
      }
    }),
  );

  void (async () => {
    await env.traceManager.hydrateFromBackend();
    if (disposed) return;
    hydrateLocalTrace();

    const [hostRes] = await Promise.allSettled([env.backend.call("host.windowStatus", {})]);
    if (disposed) return;
    if (hostRes.status === "fulfilled" && hostRes.value) {
      if (hostRes.value.httpBaseUrl) {
        env.backend.setHttpBaseUrl(hostRes.value.httpBaseUrl);
      }
      if (hostRes.value.sessionToken) {
        env.backend.setSessionToken?.(hostRes.value.sessionToken);
      }
      store.setState({
        appVersion: hostRes.value.appVersion,
        platformKey: hostRes.value.platformKey,
        windowMaximized: Boolean(hostRes.value.maximized),
      });
    }
  })();

  return Object.assign(store, {
    dispose: () => {
      if (disposed) return;
      disposed = true;
      for (const unsub of unsubs) {
        unsub();
      }
    },
  });
}

export const ShellStoreContext = createScopedStoreContext<ShellStoreState, ShellStore>(
  "ShellStore",
);
