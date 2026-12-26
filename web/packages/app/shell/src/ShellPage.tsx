import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  Moon,
  PanelLeftClose,
  PanelLeftDashed,
  PanelLeftOpen,
  Search,
  Sun,
} from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { useScopedStore, type LocalFileRef } from "@motehalo/core-foundation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import {
  getRegisteredRouteRenderers,
  MainRouteIds,
  NavigationProvider,
  useFeatureRegistryRevision,
  type DropActionSuggestion,
  type FileRelayPayload,
  type MainRouteId,
} from "@motehalo/core-navigation";
import { normalizeSettingsSnapshot } from "@motehalo/domain";
import { MoteHaloErrorBoundary, showMoteHaloToast, useMoteHaloTheme, WindowControls } from "@motehalo/core-design-system";
import { CommandPaletteDialog } from "./CommandPaletteDialog";
import { GlobalDropOverlay } from "./GlobalDropOverlay";
import { LegacyHostBanner } from "./LegacyHostBanner";
import { buildSideNavSections, ShellSidebarModes, ShellTestTags } from "./ShellContracts";
import { ShellFooter } from "./ShellFooter";
import { ShellLayoutSpec } from "./ShellSpecs";
import { createShellStore, getDefaultRouteMeta, ShellStoreContext } from "./store/shellStore";
import { SidebarHeader } from "./sidebar/SidebarHeader";
import { SidebarResizeHandle } from "./sidebar/SidebarResizeHandle";
import { SideNav } from "./sidebar/SideNav";
import { ToolboxPage } from "./ToolboxPage";

function useShellGlobalDragHandlers(
  store: ReturnType<typeof ShellStoreContext.useStoreApi>,
  dragDepthRef: React.MutableRefObject<number>,
) {
  useEffect(() => {
    const resetDragOverlay = () => {
      dragDepthRef.current = 0;
      store.getState().setDragActive(false);
    };
    const onVisibility = () => {
      if (document.visibilityState === "hidden") resetDragOverlay();
    };
    window.addEventListener("dragend", resetDragOverlay);
    window.addEventListener("drop", resetDragOverlay);
    window.addEventListener("blur", resetDragOverlay);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.removeEventListener("dragend", resetDragOverlay);
      window.removeEventListener("drop", resetDragOverlay);
      window.removeEventListener("blur", resetDragOverlay);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [dragDepthRef, store]);
  return {
    onDragEnter: (e: React.DragEvent<HTMLDivElement>) => {
      if (e.defaultPrevented || !e.dataTransfer?.types?.includes("Files")) return;
      if ((e.target as HTMLElement | null)?.closest?.('[data-motehalo-local-drop-zone="true"]')) return;
      e.preventDefault();
      dragDepthRef.current += 1;
      store.getState().setDragActive(true);
    },
    onDragOver: (e: React.DragEvent<HTMLDivElement>) => {
      if (e.defaultPrevented || !e.dataTransfer?.types?.includes("Files")) return;
      if ((e.target as HTMLElement | null)?.closest?.('[data-motehalo-local-drop-zone="true"]')) return;
      e.preventDefault();
    },
    onDragLeave: (e: React.DragEvent<HTMLDivElement>) => {
      if (e.defaultPrevented || !e.dataTransfer?.types?.includes("Files")) return;
      if ((e.target as HTMLElement | null)?.closest?.('[data-motehalo-local-drop-zone="true"]')) return;
      e.preventDefault();
      if (e.relatedTarget === null) {
        dragDepthRef.current = 0;
        store.getState().setDragActive(false);
        return;
      }
      dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
      if (dragDepthRef.current === 0) store.getState().setDragActive(false);
    },
    onDrop: (e: React.DragEvent<HTMLDivElement>) => {
      if (e.defaultPrevented || !e.dataTransfer?.files?.length) return;
      if ((e.target as HTMLElement | null)?.closest?.('[data-motehalo-local-drop-zone="true"]')) {
        dragDepthRef.current = 0;
        store.getState().setDragActive(false);
        return;
      }
      e.preventDefault();
      dragDepthRef.current = 0;
      void store.getState().stageBrowserFiles(e.dataTransfer.files, true);
    },
  };
}

export type RouteRendererMap = Partial<Record<MainRouteId, () => React.ReactNode>>;

const ShellToolboxHost: React.FC = () => {
  const store = ShellStoreContext.useStoreApi();
  const { pinnedRouteIds, toolboxSearchQuery } = ShellStoreContext.useShallowSelector((s) => ({
    pinnedRouteIds: s.pinnedRouteIds,
    toolboxSearchQuery: s.toolboxSearchQuery,
  }));

  return (
    <ToolboxPage
      pinnedRouteIds={pinnedRouteIds}
      searchQuery={toolboxSearchQuery}
      onSearchQueryChange={(query) => store.getState().setToolboxSearchQuery(query)}
      onTogglePin={(id) => store.getState().togglePinRoute(id)}
      onOpenRoute={(id) => store.getState().navigate(id)}
    />
  );
};

const ShellCommandPaletteHost: React.FC = () => {
  const store = ShellStoreContext.useStoreApi();
  const open = ShellStoreContext.useSelector((s) => s.commandPaletteOpen);

  return (
    <CommandPaletteDialog
      open={open}
      onClose={() => store.getState().setCommandPaletteOpen(false)}
      onNavigate={(r) => store.getState().navigate(r)}
      onRunCommandEntry={(targetRoute, subTab) =>
        store.getState().relayToWorkshop({
          targetRoute,
          subTab,
          files: [],
          sourceLabel: t("shell:common.commandPaletteSource"),
        })
      }
    />
  );
};

const ShellGlobalDropOverlayHost: React.FC = () => {
  const store = ShellStoreContext.useStoreApi();
  const { dragActive, staging, droppedFiles } = ShellStoreContext.useShallowSelector((s) => ({
    dragActive: s.dragActive,
    staging: s.stagingDrop,
    droppedFiles: s.droppedFiles,
  }));

  const handleDropAction = (action: DropActionSuggestion, files: readonly LocalFileRef[]) => {
    store.getState().setDroppedFiles([]);
    store.getState().relayToWorkshop({
      targetRoute: action.targetRoute,
      subTab: action.subTab,
      files,
      sourceLabel: t("shell:common.globalDropSource"),
    });
  };

  return (
    <GlobalDropOverlay
      dragActive={dragActive}
      staging={staging}
      droppedFiles={droppedFiles}
      onClear={() => store.getState().setDroppedFiles([])}
      onPickAction={handleDropAction}
    />
  );
};

const ShellPageContent: React.FC<{
  readonly routeRenderers: RouteRendererMap;
}> = ({ routeRenderers }) => {
  const env = useAppEnvironment();
  const locale = useAppLocale();
  const theme = useMoteHaloTheme();
  const store = ShellStoreContext.useStoreApi();
  const {
    activeRoute,
    visitedRoutes,
    sidebarMode,
    sidebarWidth,
    pinnedRouteIds,
    highlightEngineId,
    pendingRelay,
    appVersion,
    platformKey,
    windowMaximized,
  } = ShellStoreContext.useShallowSelector((s) => ({
    activeRoute: s.activeRoute,
    visitedRoutes: s.visitedRoutes,
    sidebarMode: s.sidebarMode,
    sidebarWidth: s.sidebarWidth,
    pinnedRouteIds: s.pinnedRouteIds,
    highlightEngineId: s.highlightEngineId,
    pendingRelay: s.pendingRelay,
    appVersion: s.appVersion,
    platformKey: s.platformKey,
    windowMaximized: s.windowMaximized,
  }));
  const isMacOS = platformKey.toLowerCase().startsWith("darwin/");
  const cmdShortcutLabel = isMacOS ? "⌘K" : "Ctrl+K";

  const [viewportWidth, setViewportWidth] = useState<number>(() =>
    typeof window !== "undefined" ? window.innerWidth : 1280,
  );
  const [resizingSidebar, setResizingSidebar] = useState(false);
  const dragDepthRef = useRef(0);
  const mainRef = useRef<HTMLElement>(null);

  useLayoutEffect(() => {
    const active = typeof document !== "undefined" ? document.activeElement : null;
    if (!(active instanceof HTMLElement) || !mainRef.current?.contains(active)) return;
    const pane = active.closest("[data-route-pane]");
    if (pane instanceof HTMLElement && pane.getAttribute("data-route-active") !== "true") {
      active.blur();
    }
  }, [activeRoute]);

  useEffect(() => {
    const onResize = () => setViewportWidth(window.innerWidth);
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        store.getState().toggleCommandPalette();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [store]);

  const registryRev = useFeatureRegistryRevision();
  const liveRouteRenderers = useMemo<RouteRendererMap>(
    () => ({ ...getRegisteredRouteRenderers(), ...routeRenderers }),
    [registryRev, routeRenderers],
  );
  const sideNavSections = useMemo(
    () => buildSideNavSections(pinnedRouteIds, activeRoute),
    [pinnedRouteIds, activeRoute, registryRev, locale],
  );
  const shellLayout = ShellLayoutSpec.forWidth(viewportWidth, sidebarWidth, sidebarMode);
  const maxSidebarWidth = ShellLayoutSpec.maxSidebarWidthForViewport(viewportWidth);
  const activeRouteMeta = useMemo(() => getDefaultRouteMeta(activeRoute), [activeRoute, registryRev, locale]);
  const isRailSidebar = sidebarMode === ShellSidebarModes.rail;
  const isHiddenSidebar = sidebarMode === ShellSidebarModes.hidden;
  const sidebarToggleMeta =
    sidebarMode === ShellSidebarModes.expanded
      ? { label: t("shell:sidebar.toggleToRail"), title: t("shell:sidebar.toggleToRailTitle") }
      : sidebarMode === ShellSidebarModes.rail
        ? { label: t("shell:sidebar.toggleToHidden"), title: t("shell:sidebar.toggleToHiddenTitle") }
        : { label: t("shell:sidebar.toggleToExpanded"), title: t("shell:sidebar.toggleToExpandedTitle") };

  const navCtx = useMemo(
    () => ({
      activeRoute,
      navigate: (route: MainRouteId, opts?: { highlightEngineId?: string }) =>
        store.getState().navigate(route, opts),
      highlightEngineId,
      clearHighlightEngine: () => store.getState().clearHighlightEngine(),
      openCommandPalette: () => store.getState().setCommandPaletteOpen(true),
      pendingRelay,
      relayToWorkshop: (payload: Omit<FileRelayPayload, "id">) =>
        store.getState().relayToWorkshop(payload),
      consumeRelay: (route: MainRouteId) => store.getState().consumeRelay(route),
    }),
    [activeRoute, highlightEngineId, pendingRelay, store],
  );

  const dragHandlers = useShellGlobalDragHandlers(store, dragDepthRef);

  const toggleQuickTheme = () => {
    const nextMode = theme.resolvedDark ? "light" : "dark";
    void env.backend
      .call("settings.snapshot", {})
      .then((raw) => {
        const norm = normalizeSettingsSnapshot(raw);
        return env.backend.call("settings.update", {
          ...norm.settings,
          appearance: { ...norm.settings.appearance, themeMode: nextMode },
        });
      })
      .then(() => {
        theme.applyAppearance({ themeMode: nextMode });
        env.traceManager.set("settings.theme_mode", nextMode);
      })
      .catch((err) => {
        showMoteHaloToast(
          err instanceof Error ? err.message : t("shell:topbar.themeSaveFailed"),
          { tone: "error" },
        );
      });
  };

  const renderRouteBody = (routeId: MainRouteId): React.ReactNode => {
    if (routeId === MainRouteIds.toolbox) {
      return <ShellToolboxHost />;
    }
    const customRenderer = liveRouteRenderers[routeId];
    return customRenderer ? customRenderer() : null;
  };

  return (
    <NavigationProvider value={navCtx}>
      <div
        className="flex h-screen w-screen flex-row overflow-hidden select-none"
        style={{ backgroundColor: "var(--motehalo-app-bg)", color: "var(--motehalo-text-primary)" }}
        {...dragHandlers}
      >
        {/* 左侧 100vh 全高侧边栏（支持图文展开 / 60px 单图标轨 / 完全隐藏三态） */}
        {!isHiddenSidebar && (
          <>
            <aside
              data-testid={ShellTestTags.sidebar}
              data-sidebar-mode={sidebarMode}
              className="flex h-full shrink-0 flex-col overflow-hidden"
              style={{
                width: `${shellLayout.sidebarWidth}px`,
                paddingTop: isMacOS ? "32px" : undefined,
                backgroundColor: "var(--motehalo-rail-bg)",
                borderRight: `${shellLayout.borderWidth}px solid var(--motehalo-border)`,
                transition: resizingSidebar ? "none" : "width 140ms ease",
              }}
            >
              <SidebarHeader
                compactSidebar={shellLayout.compactSidebar}
                iconOnly={shellLayout.iconOnly}
                onStartDrag={() => store.getState().startWindowDrag()}
                onMaximize={() => store.getState().maximizeWindow()}
              />

              <div style={{ height: `${shellLayout.headerBottomSpacing}px`, flexShrink: 0 }} />

              <SideNav
                items={sideNavSections.mainItems}
                bottomItems={sideNavSections.bottomUtilityItems}
                selectedRouteId={activeRoute}
                compactSidebar={shellLayout.compactSidebar}
                iconOnly={shellLayout.iconOnly}
                onSelect={(id) => store.getState().navigate(id)}
                onMoveItem={(oldIndex, newIndex) =>
                  store.getState().moveVisiblePinnedRoute(oldIndex, newIndex)
                }
                onMoveBottomItem={(oldIndex, newIndex) =>
                  store.getState().moveVisibleBottomPinnedRoute(oldIndex, newIndex)
                }
              />

              <ShellFooter
                version={appVersion}
                settingsSelected={activeRoute === MainRouteIds.settings}
                compactSidebar={shellLayout.compactSidebar}
                iconOnly={shellLayout.iconOnly}
                onSelectSettings={() => store.getState().navigate(MainRouteIds.settings)}
              />
            </aside>

            {!isRailSidebar && (
              <SidebarResizeHandle
                currentWidth={shellLayout.sidebarWidth}
                minWidth={ShellLayoutSpec.minSidebarWidth}
                maxWidth={maxSidebarWidth}
                onPreviewWidth={(w) => store.getState().previewSidebarWidth(w, viewportWidth)}
                onCommitWidth={(w) => store.getState().commitSidebarWidth(w, viewportWidth)}
                onResetWidth={() => store.getState().resetSidebarWidth()}
                onDraggingChange={setResizingSidebar}
              />
            )}
          </>
        )}

        {/* 右侧主栏：极薄 36px 顶栏 + Keep-Alive 沉浸主画布 */}
        <div className="flex h-full min-w-0 flex-1 flex-col overflow-hidden">
          <header
            className="flex h-[36px] shrink-0 items-center justify-between gap-2 px-2.5"
            style={
              {
                paddingLeft: isMacOS && isHiddenSidebar ? "76px" : undefined,
                backgroundColor: "var(--motehalo-surface)",
                borderBottom: "1px solid var(--motehalo-border)",
                WebkitAppRegion: "drag",
              } as React.CSSProperties
            }
            onMouseDown={(e) => {
              if (e.button !== 0 || (e.target as HTMLElement).closest("button, input")) return;
              store.getState().startWindowDrag();
            }}
            onDoubleClick={(e) => {
              if (e.button !== 0 || (e.target as HTMLElement).closest("button, input")) return;
              store.getState().maximizeWindow();
            }}
          >
            <div className="flex min-w-0 items-center gap-1.5">
              <button
                type="button"
                data-testid={ShellTestTags.sidebarToggle}
                aria-label={sidebarToggleMeta.label}
                title={sidebarToggleMeta.title}
                onClick={() => store.getState().cycleSidebarMode()}
                className="motehalo-focus-ring inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={
                  {
                    color: "var(--motehalo-text-secondary)",
                    WebkitAppRegion: "no-drag",
                  } as React.CSSProperties
                }
              >
                {isHiddenSidebar ? (
                  <PanelLeftOpen size={15} strokeWidth={1.75} />
                ) : isRailSidebar ? (
                  <PanelLeftDashed size={15} strokeWidth={1.75} />
                ) : (
                  <PanelLeftClose size={15} strokeWidth={1.75} />
                )}
              </button>

              {isHiddenSidebar && (
                <>
                  <span
                    className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-[5px] text-[10px] font-black"
                    style={{
                      backgroundColor: "var(--motehalo-accent)",
                      color: "var(--motehalo-on-accent)",
                    }}
                  >
                    M
                  </span>
                  <span
                    className="text-[12px] font-semibold tracking-tight shrink-0"
                    style={{ color: "var(--motehalo-text-primary)" }}
                  >
                    MoteHalo
                  </span>
                  <span
                    className="text-[11px] shrink-0"
                    style={{ color: "var(--motehalo-border-strong)" }}
                  >
                    /
                  </span>
                </>
              )}

              <span
                className="truncate text-[12px] font-semibold"
                style={{ color: "var(--motehalo-text-primary)" }}
              >
                {activeRouteMeta.label}
              </span>
            </div>

            <div
              className="flex items-center gap-1 shrink-0"
              style={{ WebkitAppRegion: "no-drag" } as React.CSSProperties}
            >
              <button
                type="button"
                data-testid="topbar-command-trigger"
                title={t("shell:topbar.commandTriggerTitle", { shortcut: cmdShortcutLabel })}
                aria-label={t("shell:topbar.commandTriggerAria")}
                onClick={() => store.getState().setCommandPaletteOpen(true)}
                className="motehalo-focus-ring inline-flex h-7 items-center gap-1.5 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                <Search size={13} strokeWidth={1.8} />
                <span className="hidden md:inline font-mono text-[10px]">{cmdShortcutLabel}</span>
              </button>

              <button
                type="button"
                data-testid="topbar-theme-toggle"
                title={theme.resolvedDark ? t("shell:topbar.switchToLight") : t("shell:topbar.switchToDark")}
                aria-label={t("shell:topbar.themeToggleAria")}
                onClick={toggleQuickTheme}
                className="motehalo-focus-ring inline-flex h-7 w-7 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                {theme.resolvedDark ? (
                  <Sun size={14} strokeWidth={1.75} />
                ) : (
                  <Moon size={14} strokeWidth={1.75} />
                )}
              </button>

              {!isMacOS && (
                <>
                  <div className="mx-0.5 h-3.5 w-px" style={{ backgroundColor: "var(--motehalo-border)" }} />

                  <WindowControls
                    maximized={windowMaximized}
                    onMinimize={() => store.getState().minimizeWindow()}
                    onMaximize={() => store.getState().maximizeWindow()}
                    onClose={() => store.getState().closeWindow()}
                  />
                </>
              )}
            </div>
          </header>

          <LegacyHostBanner />

          {/* 主工作区（Keep-Alive 零闪烁切换，100% 独立纵滚） */}
          <main ref={mainRef} className="relative min-h-0 min-w-0 flex-1 overflow-hidden select-text">
            {visitedRoutes.map((routeId) => {
              const visible = routeId === activeRoute;
              const routeMeta = getDefaultRouteMeta(routeId);
              return (
                <div
                  key={routeId}
                  data-route-pane={routeId}
                  data-route-active={visible ? "true" : "false"}
                  inert={!visible || undefined}
                  style={{ display: visible ? "block" : "none" }}
                  className="h-full w-full overflow-y-auto"
                >
                  <MoteHaloErrorBoundary
                    title={t("shell:errorBoundary.title", { label: routeMeta.label })}
                    description={t("shell:errorBoundary.description")}
                    fallbackActionLabel={
                      routeId !== MainRouteIds.toolbox ? t("shell:errorBoundary.backToToolbox") : undefined
                    }
                    onFallbackAction={
                      routeId !== MainRouteIds.toolbox
                        ? () => store.getState().navigate(MainRouteIds.toolbox)
                        : undefined
                    }
                  >
                    {renderRouteBody(routeId)}
                  </MoteHaloErrorBoundary>
                </div>
              );
            })}
          </main>
        </div>

        <ShellCommandPaletteHost />
        <ShellGlobalDropOverlayHost />
      </div>
    </NavigationProvider>
  );
};

export const ShellPage: React.FC<{
  readonly routeRenderers: RouteRendererMap;
}> = ({ routeRenderers }) => {
  const env = useAppEnvironment();
  const store = useScopedStore(() => createShellStore(env, { deferEffects: true }));

  return (
    <ShellStoreContext.Provider store={store}>
      <ShellPageContent routeRenderers={routeRenderers} />
    </ShellStoreContext.Provider>
  );
};
