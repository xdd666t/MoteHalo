import { useCallback, useEffect, useMemo, useRef } from "react";
import { useQueries, useQueryClient, type AppEnvironment } from "@mote/app-desktop-ipc";
import type {
  AccountUsageSummary,
  SmartRefreshStatus,
  UsageCapabilities,
} from "@mote/ai-sdk";

export interface PlatformUsageController {
  readonly summariesByPlatform: Readonly<Record<string, Readonly<Record<string, AccountUsageSummary>>>>;
  readonly capabilitiesByPlatform: Readonly<Record<string, UsageCapabilities>>;
  readonly smartRefreshByPlatform: Readonly<Record<string, SmartRefreshStatus>>;
  readonly currency: string;
  readonly fxRate: number;
  readonly pricingMode: string;
  readonly refreshPlatform: (platform: string, forceScan?: boolean) => Promise<void>;
  readonly refreshPlatforms: (platforms?: readonly string[], forceScan?: boolean) => Promise<void>;
}

export function platformUsageSummaryQueryKey(platform: string) {
  return ["mote", "ai", "usageSummaries", platform.trim().toLowerCase()] as const;
}

export function usePlatformUsage(
  env: AppEnvironment,
  enabledPlatforms: readonly string[],
): PlatformUsageController {
  const queryClient = useQueryClient();
  const normalizedKey = enabledPlatforms
    .map((p) => p.trim().toLowerCase())
    .filter(Boolean)
    .join(",");
  const targets = useMemo(
    () => (normalizedKey ? Array.from(new Set(normalizedKey.split(","))) : []),
    [normalizedKey],
  );
  const targetsRef = useRef<readonly string[]>(targets);
  targetsRef.current = targets;

  const results = useQueries({
    queries: targets.map((platform) => ({
      queryKey: platformUsageSummaryQueryKey(platform),
      queryFn: async () =>
        await env.backend.call("ai.getUsageSummaries", {
          platform,
          forceScan: false,
        }),
      staleTime: 15_000,
    })),
  });

  const refreshPlatform = useCallback(
    async (platform: string, forceScan = false) => {
      const key = platform.trim().toLowerCase();
      if (!key) return;
      try {
        if (forceScan) {
          const res = await env.backend.call("ai.getUsageSummaries", {
            platform: key,
            forceScan: true,
          });
          if (res && typeof res === "object") {
            queryClient.setQueryData(platformUsageSummaryQueryKey(key), res);
          }
          return;
        }
        await queryClient.invalidateQueries({ queryKey: platformUsageSummaryQueryKey(key) });
      } catch {
        // 静默保留上一有效缓存
      }
    },
    [env, queryClient],
  );

  const refreshPlatforms = useCallback(
    async (platforms?: readonly string[], forceScan = false) => {
      const list = platforms ?? targetsRef.current;
      await Promise.all(list.map((p) => refreshPlatform(p, forceScan)));
    },
    [refreshPlatform],
  );

  useEffect(() => {
    if (!normalizedKey || typeof env.backend?.subscribe !== "function") return;
    const pendingPlats = new Set<string>();
    let coalesceTimer: ReturnType<typeof setTimeout> | null = null;
    const flushInvalidations = () => {
      coalesceTimer = null;
      if (typeof document !== "undefined" && document.hidden) return;
      const batch = Array.from(pendingPlats);
      pendingPlats.clear();
      for (const p of batch) {
        void queryClient.invalidateQueries({ queryKey: platformUsageSummaryQueryKey(p) });
      }
    };
    const scheduleInvalidate = (plat: string) => {
      pendingPlats.add(plat);
      if (typeof document !== "undefined" && document.hidden) return;
      if (coalesceTimer !== null) return;
      coalesceTimer = setTimeout(flushInvalidations, 300);
    };
    const onVisibility = () => {
      if (typeof document !== "undefined" && !document.hidden && pendingPlats.size > 0) {
        flushInvalidations();
      }
    };
    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", onVisibility);
    }

    const offUsage = env.backend.subscribe("ai.usageUpdated", (payload) => {
      const evtPlat =
        payload && typeof payload === "object" && typeof payload.platform === "string"
          ? payload.platform.trim().toLowerCase()
          : "";
      if (evtPlat) {
        if (targetsRef.current.includes(evtPlat)) {
          void queryClient.invalidateQueries({ queryKey: platformUsageSummaryQueryKey(evtPlat) });
        }
        return;
      }
      for (const p of targetsRef.current) {
        void queryClient.invalidateQueries({ queryKey: platformUsageSummaryQueryKey(p) });
      }
    });
    const offPlat = env.backend.subscribe("ai.platform.updated", (payload) => {
      const evtPlat =
        payload && typeof payload === "object" && typeof (payload as { platform?: unknown }).platform === "string"
          ? String((payload as { platform?: unknown }).platform).trim().toLowerCase()
          : "";
      if (evtPlat && targetsRef.current.includes(evtPlat)) {
        scheduleInvalidate(evtPlat);
      }
    });
    const offPrefs = env.backend.subscribe("ai.usagePrefsUpdated", (payload) => {
      const evtPlat =
        payload && typeof payload === "object" && typeof (payload as { platform?: unknown }).platform === "string"
          ? String((payload as { platform?: unknown }).platform).trim().toLowerCase()
          : "";
      if (evtPlat && targetsRef.current.includes(evtPlat)) {
        void queryClient.invalidateQueries({ queryKey: platformUsageSummaryQueryKey(evtPlat) });
      }
    });
    return () => {
      if (coalesceTimer !== null) clearTimeout(coalesceTimer);
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", onVisibility);
      }
      offUsage();
      offPlat();
      offPrefs();
    };
  }, [env, normalizedKey, queryClient]);

  const derived = useMemo(() => {
    const summariesByPlatform: Record<string, Readonly<Record<string, AccountUsageSummary>>> = {};
    const capabilitiesByPlatform: Record<string, UsageCapabilities> = {};
    const smartRefreshByPlatform: Record<string, SmartRefreshStatus> = {};
    let currency = "USD";
    let fxRate = 1;
    let pricingMode = "standard";

    for (let i = 0; i < targets.length; i++) {
      const platform = targets[i]!;
      const res = results[i]?.data;
      if (!res || typeof res !== "object") continue;
      summariesByPlatform[platform] = res.summaries ?? {};
      if (res.capabilities) capabilitiesByPlatform[platform] = res.capabilities;
      if (res.smartRefresh) smartRefreshByPlatform[platform] = res.smartRefresh;
      if (res.currency) currency = res.currency;
      if (res.fxRate) fxRate = res.fxRate;
      if (res.pricingMode) pricingMode = res.pricingMode;
    }

    return {
      summariesByPlatform,
      capabilitiesByPlatform,
      smartRefreshByPlatform,
      currency,
      fxRate,
      pricingMode,
    };
  }, [results, targets]);

  return {
    ...derived,
    refreshPlatform,
    refreshPlatforms,
  };
}
