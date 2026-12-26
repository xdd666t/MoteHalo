import { showMoteHaloToast } from "@motehalo/core-design-system";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import type { StoreApi } from "@motehalo/core-foundation";
import {
  getRouteMetaById,
  MainRouteIds,
  normalizeActiveRouteId,
  normalizePinnedRouteIds,
  parsePinnedRouteIds,
  subscribeFeatureManifests,
  subscribePurgedFeatureRoutes,
} from "@motehalo/core-navigation";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import { normalizeShellSidebarMode } from "../ShellContracts";
import { ShellLayoutSpec } from "../ShellSpecs";
import {
  parseRawRouteIds,
  type ShellPinnedTracker,
  type ShellStoreState,
} from "./shellStoreTypes";

const SHELL_TRACE_KEYS = [
  OperationTraceKeys.shellActiveRoute,
  OperationTraceKeys.shellSidebarMode,
  OperationTraceKeys.shellSidebarHidden,
  OperationTraceKeys.shellSidebarWidth,
  OperationTraceKeys.shellPinnedRoutes,
  OperationTraceKeys.toolboxSearchQuery,
] as const;

export function hydrateShellLocalTrace(
  env: AppEnvironment,
  store: StoreApi<ShellStoreState>,
  pinnedTracker: ShellPinnedTracker,
): void {
  const savedRoute = normalizeActiveRouteId(
    env.traceManager.get(OperationTraceKeys.shellActiveRoute),
  );
  const legacyHidden = env.traceManager.get(OperationTraceKeys.shellSidebarHidden) === "true";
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
  pinnedTracker.setRaw(parseRawRouteIds(rawPinned));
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
}

export function bindShellStoreSubscriptions(
  env: AppEnvironment,
  store: StoreApi<ShellStoreState>,
  pinnedTracker: ShellPinnedTracker,
  onHydrateTrace: () => void,
): Array<() => void> {
  return [
    subscribeFeatureManifests(() => {
      const nextPinned = normalizePinnedRouteIds(pinnedTracker.getRaw());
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
      const curRaw = pinnedTracker.getRaw();
      const nextRaw = curRaw.filter((id) => !purgedSet.has(id));
      if (nextRaw.length !== curRaw.length) {
        pinnedTracker.persistRaw(nextRaw);
      }
      store.setState((prev) => ({
        pinnedRouteIds: normalizePinnedRouteIds(nextRaw),
        visitedRoutes: prev.visitedRoutes.filter((id) => !purgedSet.has(id)),
        activeRoute: purgedSet.has(prev.activeRoute) ? MainRouteIds.toolbox : prev.activeRoute,
      }));
    }),
    env.backend.subscribe("trace.updated", (payload) => {
      const updates = (payload as { updates?: Record<string, string> } | null)?.updates;
      if (!updates || typeof updates !== "object") return;
      env.traceManager.applyRemoteUpdates?.(updates);
      if (SHELL_TRACE_KEYS.some((key) => typeof updates[key] === "string")) {
        onHydrateTrace();
      }
    }),
    env.backend.subscribe("host.windowState", (payload) => {
      if (payload && typeof payload === "object" && typeof payload.maximized === "boolean") {
        store.setState({ windowMaximized: payload.maximized });
      }
    }),
    env.backend.subscribe("host.toast", (payload) => {
      const data = payload as { message?: unknown; tone?: unknown } | null;
      const message = typeof data?.message === "string" ? data.message.trim() : "";
      if (!message) return;
      const rawTone = typeof data?.tone === "string" ? data.tone : "";
      const tone =
        rawTone === "success" || rawTone === "warning" || rawTone === "error" || rawTone === "info"
          ? rawTone
          : undefined;
      showMoteHaloToast(message, tone ? { tone } : undefined);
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
  ];
}

export async function bootstrapShellHostStatus(
  env: AppEnvironment,
  store: StoreApi<ShellStoreState>,
  isDisposed: () => boolean,
  onHydrateTrace: () => void,
): Promise<void> {
  await env.traceManager.hydrateFromBackend();
  if (isDisposed()) return;
  onHydrateTrace();

  const [hostRes] = await Promise.allSettled([env.backend.call("host.windowStatus", {})]);
  if (isDisposed()) return;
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
}
