import { useCallback, useEffect, useRef, useState } from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import type {
  PricingState,
  UsageCapabilities,
  UsageDashboardResult,
  UsageEvent,
  UsageEventsPage,
} from "@motehalo/ai-sdk";
import type { UsageDatePreset } from "../tabs/UsageOverviewTab";
import { usageEventQueryTraceKey } from "../usagePrefs";

export const FALLBACK_USAGE_CAPABILITIES: UsageCapabilities = {
  platform: "",
  mode: "token_full",
  sourceKind: "local",
  sourceLabel: "",
  hasCacheMetrics: true,
  hasLatencyMetrics: false,
  hasErrorEvents: true,
  hasBucketPrediction: true,
  hasPricingTable: true,
  hasSmartRefresh: false,
  canManualSync: true,
  dataSourceHint: "",
};

export interface LoadUsageEventsOptions {
  readonly errorsOnly: boolean;
  readonly offset: number;
  readonly append: boolean;
  readonly forceScan?: boolean;
}

export function useUsageTraceQuery(env: AppEnvironment, cleanPlatform: string) {
  const queryTraceKey = usageEventQueryTraceKey(cleanPlatform);
  const [query, setQueryState] = useState<string>(() => env.traceManager?.get(queryTraceKey) ?? "");
  const setQuery = useCallback(
    (next: string) => {
      setQueryState(next);
      env.traceManager?.set(queryTraceKey, next);
    },
    [env.traceManager, queryTraceKey],
  );
  useEffect(() => {
    setQueryState(env.traceManager?.get(queryTraceKey) ?? "");
    if (typeof env.traceManager?.subscribe !== "function") return;
    return env.traceManager.subscribe(() => {
      setQueryState(env.traceManager?.get(queryTraceKey) ?? "");
    });
  }, [env.traceManager, queryTraceKey]);
  return { query, setQuery };
}

interface UseUsageDataSyncArgs {
  readonly env: AppEnvironment;
  readonly cleanPlatform: string;
  readonly tab: string;
  readonly preset: UsageDatePreset;
  readonly accountKey: string;
  readonly modelFilter: string;
  readonly eventModel: string;
  readonly eventModelGroup: string;
  readonly eventStatus: string;
  readonly query: string;
  readonly targetVersion: number;
  readonly propCurrencyInput?: string;
  readonly propPricingModeInput?: string;
  readonly isSnapshotOnlyMode: boolean;
  readonly isDashTab: boolean;
  readonly dashboard: UsageDashboardResult | null;
  readonly skipPropReloadRef: React.MutableRefObject<boolean>;
  readonly loadDashboard: (forceScan?: boolean) => Promise<void>;
  readonly loadEvents: (opts: LoadUsageEventsOptions) => Promise<void>;
  readonly loadPricing: () => Promise<void>;
}

export function useUsageDataSync({
  env,
  cleanPlatform,
  tab,
  preset,
  accountKey,
  modelFilter,
  eventModel,
  eventModelGroup,
  eventStatus,
  query,
  targetVersion,
  propCurrencyInput,
  propPricingModeInput,
  isSnapshotOnlyMode,
  isDashTab,
  dashboard,
  skipPropReloadRef,
  loadDashboard,
  loadEvents,
  loadPricing,
}: UseUsageDataSyncArgs) {
  const lastDashParamsRef = useRef("");
  const inFlightDashBaseRef = useRef("");
  const lastEventsParamsRef = useRef("");

  useEffect(() => {
    if (isDashTab) {
      if (skipPropReloadRef.current) {
        skipPropReloadRef.current = false;
      } else {
        const baseKey = `${cleanPlatform}|${preset}|${accountKey || "all"}|${modelFilter}|${targetVersion}|`;
        const key = `${baseKey}${propPricingModeInput ?? ""}|${propCurrencyInput ?? ""}`;
        const alreadyMatchesDashboard =
          dashboard !== null &&
          dashboard.platform === cleanPlatform &&
          dashboard.preset === preset &&
          dashboard.selectedAccount === (accountKey || "all") &&
          (!propCurrencyInput || dashboard.currency === propCurrencyInput) &&
          (!propPricingModeInput || dashboard.pricingMode === propPricingModeInput) &&
          lastDashParamsRef.current.startsWith(baseKey);
        if (!alreadyMatchesDashboard && inFlightDashBaseRef.current !== baseKey) {
          lastDashParamsRef.current = key;
          inFlightDashBaseRef.current = baseKey;
          void loadDashboard(false).finally(() => {
            if (inFlightDashBaseRef.current === baseKey) {
              inFlightDashBaseRef.current = "";
            }
          });
        }
      }
    }
    if (tab === "quota" && !isSnapshotOnlyMode) void loadPricing();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isDashTab, isSnapshotOnlyMode, loadDashboard, loadPricing, propCurrencyInput, propPricingModeInput, tab, targetVersion]);

  useEffect(() => {
    if (isSnapshotOnlyMode || (tab !== "requests" && tab !== "errors")) return;
    const key = `${cleanPlatform}|${tab}|${query}|${accountKey || "all"}|${eventModel}|${eventModelGroup}|${eventStatus}|${targetVersion}|${propPricingModeInput ?? ""}|${propCurrencyInput ?? ""}`;
    if (lastEventsParamsRef.current === key) return;
    lastEventsParamsRef.current = key;
    void loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
  }, [accountKey, cleanPlatform, eventModel, eventModelGroup, eventStatus, isSnapshotOnlyMode, loadEvents, propCurrencyInput, propPricingModeInput, query, tab, targetVersion]);

  useEffect(() => {
    if (typeof env.backend?.subscribe !== "function") return;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const unsub = env.backend.subscribe("ai.usageUpdated", (payload) => {
      if (!payload || typeof payload !== "object") return;
      const plat = String((payload as { platform?: unknown }).platform ?? "").trim().toLowerCase();
      if (plat && plat !== cleanPlatform) return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        if (isDashTab) void loadDashboard(false);
        else if (tab === "requests" || tab === "errors") {
          void loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
        }
      }, 250);
    });
    return () => {
      if (timer) clearTimeout(timer);
      unsub();
    };
  }, [cleanPlatform, env, isDashTab, loadDashboard, loadEvents, tab]);
}

export function useUsageDataState(args: {
  readonly env: AppEnvironment;
  readonly cleanPlatform: string;
  readonly preset: UsageDatePreset;
  readonly accountKey: string;
  readonly modelFilter: string;
  readonly eventModel: string;
  readonly eventModelGroup: string;
  readonly eventStatus: string;
  readonly query: string;
  readonly isSnapshotOnlyMode: boolean;
}) {
  const {
    env,
    cleanPlatform,
    preset,
    accountKey,
    modelFilter,
    eventModel,
    eventModelGroup,
    eventStatus,
    query,
    isSnapshotOnlyMode,
  } = args;
  const dashSeqRef = useRef(0);
  const evSeqRef = useRef(0);
  const priceSeqRef = useRef(0);
  const [dashboard, setDashboard] = useState<UsageDashboardResult | null>(null);
  const [dashLoading, setDashLoading] = useState(false);
  const [dashError, setDashError] = useState("");
  const [eventsPage, setEventsPage] = useState<UsageEventsPage | null>(null);
  const [eventsItems, setEventsItems] = useState<readonly UsageEvent[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [eventsError, setEventsError] = useState("");
  const [pricing, setPricing] = useState<PricingState | null>(null);
  const [pricingError, setPricingError] = useState("");

  const loadDashboard = useCallback(
    async (forceScan = false) => {
      const seq = ++dashSeqRef.current;
      setDashLoading(true);
      setDashError("");
      try {
        const res = await env.backend.call("ai.getUsageDashboard", {
          platform: cleanPlatform,
          preset,
          accountKey: accountKey || "all",
          modelFilter,
          forceScan,
        });
        if (seq === dashSeqRef.current && res) {
          setDashboard({
            ...res,
            platform: res.platform || cleanPlatform,
            capabilities: res.capabilities ?? FALLBACK_USAGE_CAPABILITIES,
          });
        }
      } catch (err) {
        if (seq === dashSeqRef.current) {
          setDashError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        if (seq === dashSeqRef.current) setDashLoading(false);
      }
    },
    [accountKey, cleanPlatform, env, modelFilter, preset],
  );

  const loadEvents = useCallback(
    async (opts: LoadUsageEventsOptions) => {
      if (isSnapshotOnlyMode) return;
      const seq = ++evSeqRef.current;
      setEventsLoading(true);
      setEventsError("");
      try {
        const res = await env.backend.call("ai.getUsageEvents", {
          platform: cleanPlatform,
          errorsOnly: opts.errorsOnly,
          query,
          accountKey: accountKey || "all",
          model: eventModel,
          modelGroup: eventModelGroup,
          status: opts.errorsOnly ? "all" : eventStatus,
          offset: opts.offset,
          limit: 50,
          forceScan: Boolean(opts.forceScan),
        });
        if (seq === evSeqRef.current && res) {
          setEventsPage(res);
          setEventsItems((prev) => (opts.append ? [...prev, ...(res.items ?? [])] : (res.items ?? [])));
        }
      } catch (err) {
        if (seq === evSeqRef.current) {
          setEventsError(err instanceof Error ? err.message : String(err));
        }
      } finally {
        if (seq === evSeqRef.current) setEventsLoading(false);
      }
    },
    [accountKey, cleanPlatform, env, eventModel, eventModelGroup, eventStatus, isSnapshotOnlyMode, query],
  );

  const loadPricing = useCallback(async () => {
    if (isSnapshotOnlyMode) return;
    const seq = ++priceSeqRef.current;
    setPricingError("");
    try {
      const res = await env.backend.call("ai.getUsagePricing", { platform: cleanPlatform });
      if (seq === priceSeqRef.current && res) setPricing(res);
    } catch (err) {
      if (seq === priceSeqRef.current) {
        setPricingError(err instanceof Error ? err.message : String(err));
      }
    }
  }, [cleanPlatform, env, isSnapshotOnlyMode]);

  return {
    dashboard,
    setDashboard,
    dashLoading,
    dashError,
    eventsPage,
    setEventsPage,
    eventsItems,
    setEventsItems,
    eventsLoading,
    eventsError,
    pricing,
    setPricing,
    pricingError,
    loadDashboard,
    loadEvents,
    loadPricing,
  };
}
