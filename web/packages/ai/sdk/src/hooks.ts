import { useCallback, useEffect, useRef } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { isPlatformAutoRefreshEnabled, resolvePlatformRefreshStrategy } from "./quickView";
import { AIStoreContext, type PlatformSubTab } from "./store/aiStore";
import {
  parseAICurrentFirst,
  parseAIViewMode,
  parsePlatformSubTab,
  persistAICurrentFirst,
  persistAIViewMode,
  persistPlatformSubTab,
} from "./store/traceSync";
import type { OverviewSnapshot, PlatformSnapshot } from "./types";
import {
  DefaultAccountTabFilterState,
  currentFirstTraceKey,
  parseAccountTabFilter,
  serializeAccountTabFilter,
  subTabTraceKey,
  tabFilterTraceKey,
  viewModeTraceKey,
  type AccountTabFilterState,
} from "./filters";

export const useAIStoreApi = AIStoreContext.useStoreApi;
export const useOptionalAIStoreApi = AIStoreContext.useOptionalStoreApi;
export const useAIStore = AIStoreContext.useSelector;
export const useAIShallow = AIStoreContext.useShallowSelector;

export function useOverviewSnapshot(): OverviewSnapshot | null {
  return AIStoreContext.useSelector((s) => s.overview);
}

export function usePlatformSnapshot<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
>(platform: string): PlatformSnapshot<TPayload, TQuota, TSettings> | null {
  const key = platform.trim().toLowerCase();
  const snap = AIStoreContext.useSelector((s) => s.platforms[key] ?? null);
  const storeApi = AIStoreContext.useStoreApi();

  useEffect(() => {
    if (!storeApi.getState().platforms[key] && !storeApi.getState().loadingPlatforms[key]) {
      void storeApi.getState().loadPlatform(key);
    }
  }, [key, storeApi]);

  return snap as PlatformSnapshot<TPayload, TQuota, TSettings> | null;
}

export function usePlatformTabFilter(platform: string): {
  readonly filter: AccountTabFilterState;
  readonly setFilter: (next: AccountTabFilterState) => void;
  readonly patchFilter: (patch: Partial<AccountTabFilterState>) => void;
  readonly resetFilter: () => void;
  readonly selectPreset: (presetId: string) => void;
  readonly savePreset: (name: string, overwriteId?: string) => void;
  readonly deletePreset: (presetId: string) => void;
} {
  const key = platform.trim().toLowerCase();
  const traceKey = tabFilterTraceKey(key);
  const env = useAppEnvironment();
  const filter = AIStoreContext.useSelector((s) => s.tabFilters[key] ?? DefaultAccountTabFilterState);
  const storeApi = AIStoreContext.useStoreApi();
  const hydratedRef = useRef(false);

  useEffect(() => {
    if (hydratedRef.current) return;
    hydratedRef.current = true;
    const raw = env.traceManager.get(traceKey as never);
    if (raw) {
      storeApi.getState().setTabFilter(key, parseAccountTabFilter(raw));
    }
  }, [env.traceManager, key, storeApi, traceKey]);

  const setFilter = useCallback(
    (next: AccountTabFilterState) => {
      storeApi.getState().setTabFilter(key, next);
      env.traceManager.set(traceKey as never, serializeAccountTabFilter(next));
    },
    [env.traceManager, key, storeApi, traceKey],
  );

  const patchFilter = useCallback(
    (patch: Partial<AccountTabFilterState>) => {
      const cur = storeApi.getState().tabFilters[key] ?? DefaultAccountTabFilterState;
      setFilter({ ...cur, ...patch });
    },
    [key, setFilter, storeApi],
  );

  const resetFilter = useCallback(() => {
    const cur = storeApi.getState().tabFilters[key] ?? DefaultAccountTabFilterState;
    setFilter({ ...DefaultAccountTabFilterState, presets: cur.presets });
  }, [key, setFilter, storeApi]);

  const selectPreset = useCallback(
    (presetId: string) => {
      const prevCF = storeApi.getState().currentFirstByPlatform[key] ?? true;
      const next = storeApi.getState().selectConfigPreset(key, presetId);
      env.traceManager.set(traceKey as never, serializeAccountTabFilter(next));
      const nextCF = storeApi.getState().currentFirstByPlatform[key] ?? true;
      if (nextCF !== prevCF) {
        persistAICurrentFirst(env.traceManager, key, nextCF);
      }
    },
    [env.traceManager, key, storeApi, traceKey],
  );

  const savePreset = useCallback(
    (name: string, overwriteId?: string) => {
      const next = storeApi.getState().saveConfigPreset(key, name, overwriteId);
      env.traceManager.set(traceKey as never, serializeAccountTabFilter(next));
    },
    [env.traceManager, key, storeApi, traceKey],
  );

  const deletePreset = useCallback(
    (presetId: string) => {
      const next = storeApi.getState().deleteConfigPreset(key, presetId);
      env.traceManager.set(traceKey as never, serializeAccountTabFilter(next));
    },
    [env.traceManager, key, storeApi, traceKey],
  );

  return { filter, setFilter, patchFilter, resetFilter, selectPreset, savePreset, deletePreset };
}

export function usePlatformSubTab(
  platform: string,
  initialSubTab?: PlatformSubTab,
): readonly [PlatformSubTab, (next: PlatformSubTab) => void] {
  const key = platform.trim().toLowerCase();
  const env = useAppEnvironment();
  const storeApi = AIStoreContext.useStoreApi();
  const subTab = AIStoreContext.useSelector(
    (s) => s.platformSubTabs[key] ?? initialSubTab ?? "accounts",
  );
  const hydratedRef = useRef(false);

  useEffect(() => {
    if (hydratedRef.current) return;
    hydratedRef.current = true;
    const raw = env.traceManager.get(subTabTraceKey(key) as never);
    if (raw) {
      storeApi.getState().setPlatformSubTab(key, parsePlatformSubTab(raw));
    }
  }, [env.traceManager, key, storeApi]);

  const setSubTab = useCallback(
    (next: PlatformSubTab) => {
      storeApi.getState().setPlatformSubTab(key, next);
      persistPlatformSubTab(env.traceManager, key, next);
    },
    [env.traceManager, key, storeApi],
  );

  return [subTab, setSubTab] as const;
}

export function usePlatformViewMode(platform: string) {
  const key = platform.trim().toLowerCase();
  const env = useAppEnvironment();
  const storeApi = AIStoreContext.useStoreApi();
  const viewMode = AIStoreContext.useSelector((s) => s.viewModes[key] ?? "grid");

  useEffect(() => {
    const raw = env.traceManager.get(viewModeTraceKey(key) as never);
    if (raw) {
      const parsed = parseAIViewMode(raw);
      if ((storeApi.getState().viewModes[key] ?? "grid") !== parsed) {
        storeApi.getState().setViewMode(key, parsed);
      }
    }
  }, [env.traceManager, key, storeApi]);

  const cycleViewMode = useCallback(() => {
    const next = storeApi.getState().cycleViewMode(key);
    persistAIViewMode(env.traceManager, key, next);
    return next;
  }, [env.traceManager, key, storeApi]);

  return { viewMode, cycleViewMode } as const;
}

export function usePlatformCurrentFirst(platform: string) {
  const key = platform.trim().toLowerCase();
  const env = useAppEnvironment();
  const storeApi = AIStoreContext.useStoreApi();
  const currentFirst = AIStoreContext.useSelector((s) => s.currentFirstByPlatform[key] ?? true);

  useEffect(() => {
    const raw = env.traceManager.get(currentFirstTraceKey(key) as never);
    if (raw) {
      const parsed = parseAICurrentFirst(raw);
      if ((storeApi.getState().currentFirstByPlatform[key] ?? true) !== parsed) {
        storeApi.getState().setCurrentFirst(key, parsed);
      }
    }
  }, [env.traceManager, key, storeApi]);

  const setCurrentFirst = useCallback(
    (enabled: boolean) => {
      storeApi.getState().setCurrentFirst(key, enabled);
      persistAICurrentFirst(env.traceManager, key, enabled);
    },
    [env.traceManager, key, storeApi],
  );

  return [currentFirst, setCurrentFirst] as const;
}

/** 切回前台时按当前平台策略请求刷新活跃账号。 */
export function useForegroundActiveRefresh(
  platform: string,
  enabled = true,
  cooldownMs = 90_000,
): void {
  const key = platform.trim().toLowerCase();
  const env = useAppEnvironment();
  const storeApi = AIStoreContext.useStoreApi();
  const lastRunRef = useRef(0);

  useEffect(() => {
    if (!enabled) return;
    const maybeTrigger = () => {
      if (typeof document !== "undefined" && document.visibilityState === "hidden") return;
      const now = Date.now();
      if (now - lastRunRef.current < cooldownMs) return;
      const st = storeApi.getState();
      const snapshot = st.platforms[key];
      const settings = st.overview?.globalSettings ?? snapshot?.globalSettings;
      const catalog = st.overview?.catalog;
      const targets = key && key !== "all"
        ? [catalog?.find((desc) => desc.id === key) ?? snapshot?.descriptor ?? { id: key }]
        : catalog;
      if (settings && targets?.length && !targets.some((desc) => {
        const { strategy } = resolvePlatformRefreshStrategy(settings, desc);
        return strategy.foregroundRefreshEnabled && isPlatformAutoRefreshEnabled(strategy, desc);
      })) return;
      lastRunRef.current = now;
      void st.refreshActiveOnForeground(key).catch(() => undefined);
    };
    const onVis = () => {
      if (document.visibilityState === "visible") maybeTrigger();
    };
    window.addEventListener("focus", maybeTrigger);
    document.addEventListener("visibilitychange", onVis);
    const unsubFg = env.backend.subscribe("host.appForeground", () => {
      maybeTrigger();
    });
    return () => {
      window.removeEventListener("focus", maybeTrigger);
      document.removeEventListener("visibilitychange", onVis);
      unsubFg();
    };
  }, [cooldownMs, enabled, env.backend, key, storeApi]);
}
