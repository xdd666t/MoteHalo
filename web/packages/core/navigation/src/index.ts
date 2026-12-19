import React, { createContext, useContext, useSyncExternalStore } from "react";
import type { LocalFileRef } from "@motehalo/core-foundation";
import {
  BuiltInToolboxRouteMeta,
  getDefaultHomeRouteId,
  getDefaultPinnedRouteIds,
  getFeatureRegistryRevision,
  getRegisteredFeatureManifest,
  getRegisteredRoutes,
  MainRouteIds,
  subscribeFeatureManifests,
  type MainRouteId,
  type RouteMeta,
} from "./FeatureManifest";

export {
  analyzeDroppedFiles,
  BuiltInToolboxRouteMeta,
  clearFeatureManifests,
  getDefaultHomeRouteId,
  getDefaultPinnedRouteIds,
  getFeatureRegistryRevision,
  getRegisteredCommandEntries,
  getRegisteredExtraView,
  getRegisteredFeatureManifest,
  getRegisteredFeatureManifests,
  getRegisteredRouteRenderers,
  getRegisteredRoutes,
  getRegisteredToolboxExtensions,
  MainRouteIds,
  registerFeatureManifests,
  registerToolboxExtensions,
  subscribeFeatureManifests,
  subscribePurgedFeatureRoutes,
  unregisterFeatureManifests,
  unregisterToolboxExtensions,
  type DropActionSuggestion,
  type FeatureCommandEntry,
  type FeatureManifest,
  type FileKindCounts,
  type MainRouteId,
  type RouteMeta,
  type ToolboxExtensionSection,
} from "./FeatureManifest";

export function useFeatureRegistryRevision(): number {
  return useSyncExternalStore(
    subscribeFeatureManifests,
    getFeatureRegistryRevision,
    getFeatureRegistryRevision,
  );
}

export const PINNED_ROUTES_EMPTY_SENTINEL = "__empty__";

export function getRouteMetaById(id: string | null | undefined): RouteMeta | undefined {
  if (!id) return undefined;
  const clean = id.trim();
  if (clean === MainRouteIds.toolbox) {
    return BuiltInToolboxRouteMeta;
  }
  return getRegisteredFeatureManifest(clean)?.route;
}

export function normalizePinnedRouteIds(rawIds: readonly string[]): MainRouteId[] {
  const main: MainRouteId[] = [];
  const bottom: MainRouteId[] = [];
  for (const raw of rawIds) {
    const id = raw.trim();
    const meta = getRouteMetaById(id);
    if (!meta || !meta.pinEligible) continue;
    if (main.includes(meta.id) || bottom.includes(meta.id)) continue;
    if (meta.pinPlacement === "bottom") {
      bottom.push(meta.id);
    } else {
      main.push(meta.id);
    }
  }
  return [...main, ...bottom];
}

export function parsePinnedRouteIds(raw: string | null | undefined): MainRouteId[] {
  const trimmed = (raw ?? "").trim();
  if (!trimmed) {
    return [...getDefaultPinnedRouteIds()];
  }
  if (trimmed === PINNED_ROUTES_EMPTY_SENTINEL) {
    return [];
  }
  if (trimmed.startsWith("[")) {
    try {
      const parsed = JSON.parse(trimmed);
      if (Array.isArray(parsed)) {
        return normalizePinnedRouteIds(parsed.map(String));
      }
    } catch {
      return [...getDefaultPinnedRouteIds()];
    }
  }
  return normalizePinnedRouteIds(trimmed.split(","));
}

export function serializePinnedRouteIds(ids: readonly MainRouteId[]): string {
  const normalized = normalizePinnedRouteIds(ids);
  return normalized.length === 0 ? PINNED_ROUTES_EMPTY_SENTINEL : normalized.join(",");
}

export function normalizeActiveRouteId(candidate: string | null | undefined): MainRouteId {
  const trimmed = (candidate ?? "").trim();
  if (getRouteMetaById(trimmed)) {
    return trimmed;
  }
  return getDefaultHomeRouteId();
}

export interface FileRelayPayload {
  readonly id: string;
  readonly targetRoute: MainRouteId;
  readonly subTab?: string;
  readonly files: readonly LocalFileRef[];
  readonly textPayload?: string;
  readonly sourceLabel?: string;
}

export interface NavigationContextValue {
  readonly activeRoute: MainRouteId;
  readonly navigate: (route: MainRouteId, opts?: { highlightEngineId?: string }) => void;
  readonly highlightEngineId: string | null;
  readonly clearHighlightEngine: () => void;
  readonly openCommandPalette: () => void;
  readonly pendingRelay: FileRelayPayload | null;
  readonly relayToWorkshop: (payload: Omit<FileRelayPayload, "id">) => void;
  readonly consumeRelay: (route: MainRouteId) => FileRelayPayload | null;
}

const NavigationContext = createContext<NavigationContextValue | null>(null);

export const NavigationProvider: React.FC<{
  readonly value: NavigationContextValue;
  readonly children: React.ReactNode;
}> = ({ value, children }) =>
  React.createElement(NavigationContext.Provider, { value }, children);

export function useOptionalMoteHaloNavigation(): NavigationContextValue | null {
  return useContext(NavigationContext);
}

export function useMoteHaloNavigation(): NavigationContextValue {
  const ctx = useContext(NavigationContext);
  if (!ctx) {
    throw new Error("useMoteHaloNavigation must be used inside NavigationProvider");
  }
  return ctx;
}

export function findRouteMetaOrFirst(route: MainRouteId): RouteMeta {
  return getRouteMetaById(route) ?? getRegisteredRoutes()[0] ?? BuiltInToolboxRouteMeta;
}
