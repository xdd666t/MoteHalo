import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { AppEnvironment } from "@mote/app-desktop-ipc";
import { showMoteToast } from "@mote/core-design-system";
import {
  useAIPlatformPlugin,
  type PricingState,
  type UsageCapabilities,
  type UsageDashboardResult,
  type UsageEvent,
  type UsageEventsPage,
} from "@mote/ai-sdk";
import type { UsageModalTab } from "./openUsageWindow";
import type { UsageDatePreset } from "./UsageOverviewTab";
import { useAccountUsagePrefController, usageEventQueryTraceKey } from "./usagePrefs";

export const FALLBACK_CAPABILITIES: UsageCapabilities = {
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

const ALL_TABS: readonly {
  readonly id: "overview" | "weekly_history" | "requests" | "errors" | "quota";
  readonly label: string;
}[] = [
  { id: "overview", label: "概览" },
  { id: "weekly_history", label: "周额走势" },
  { id: "requests", label: "请求事件" },
  { id: "errors", label: "错误事件" },
  { id: "quota", label: "额度与价格" },
];

export interface UsePlatformUsageControllerArgs {
  readonly platform: string;
  readonly env: AppEnvironment;
  readonly initialAccountKey?: string;
  readonly initialTab?: UsageModalTab;
  readonly targetVersion?: number;
  readonly displayCurrency?: string;
  readonly pricingMode?: string;
  readonly privacyMode?: boolean;
  readonly onUpdateDisplayPrefs?: (patch: {
    readonly displayCurrency?: string;
    readonly pricingMode?: "standard" | "promo";
  }) => Promise<void>;
  readonly onAfterManualScan?: (platform: string) => void;
}

export function usePlatformUsageController({
  platform,
  env,
  initialAccountKey = "",
  initialTab = "",
  targetVersion = 0,
  displayCurrency: propCurrencyInput,
  pricingMode: propPricingModeInput,
  privacyMode = false,
  onUpdateDisplayPrefs,
  onAfterManualScan,
}: UsePlatformUsageControllerArgs) {
  const cleanPlatform = platform.trim().toLowerCase();
  const plugin = useAIPlatformPlugin(cleanPlatform);
  const platformLabel = plugin?.displayName ?? cleanPlatform;

  const dashSeqRef = useRef(0);
  const evSeqRef = useRef(0);
  const prevPlatformRef = useRef(cleanPlatform);
  const lastDashParamsRef = useRef("");
  const lastEventsParamsRef = useRef("");
  const skipPropReloadRef = useRef(false);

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

  const [recoveryScanning, setRecoveryScanning] = useState(false);
  const [dashboard, setDashboard] = useState<UsageDashboardResult | null>(null);
  const [dashLoading, setDashLoading] = useState(false);
  const [eventsPage, setEventsPage] = useState<UsageEventsPage | null>(null);
  const [eventsItems, setEventsItems] = useState<readonly UsageEvent[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [pricing, setPricing] = useState<PricingState | null>(null);
  const [refreshingPricing, setRefreshingPricing] = useState(false);
  const [resettingCalibration, setResettingCalibration] = useState(false);
  const [scanning, setScanning] = useState(false);
  const [optimisticCurrency, setOptimisticCurrency] = useState<string | null>(null);
  const [optimisticPricingMode, setOptimisticPricingMode] = useState<"standard" | "promo" | null>(null);

  const prefs = useAccountUsagePrefController({
    env,
    cleanPlatform,
    initialAccountKey,
    initialTab,
    targetVersion,
    onResetTarget: () => {
      const switchedPlatform = prevPlatformRef.current !== cleanPlatform;
      prevPlatformRef.current = cleanPlatform;
      setEventsPage(null);
      setEventsItems([]);
      if (switchedPlatform) {
        setDashboard(null);
        setPricing(null);
      }
    },
  });

  const {
    accountKey,
    tab,
    preset,
    modelFilter,
    eventModel,
    eventModelGroup,
    eventStatus,
    setTab,
    setPreset,
    handleChangeAccountInWindow,
  } = prefs;

  const capabilities = dashboard?.capabilities ?? FALLBACK_CAPABILITIES;
  const propCurrency = propCurrencyInput || dashboard?.currency || "USD";
  const propPricingMode = propPricingModeInput || dashboard?.pricingMode || "standard";
  const currency = optimisticCurrency ?? propCurrency;
  const pricingMode = optimisticPricingMode ?? propPricingMode;
  const fxRate =
    dashboard?.currency === currency
      ? dashboard.fxRate
      : (pricing?.fxRates?.[currency] ?? dashboard?.fxRate ?? 1);

  const extraTabs = useMemo(() => {
    if (!plugin?.renderUsageExtraTabs) return [];
    return plugin.renderUsageExtraTabs({
      platform: cleanPlatform,
      dashboard,
      loading: dashLoading,
      preset,
      accountKey,
      privacyMode,
      currency,
      fxRate,
      onChangePreset: (next) => setPreset(next as UsageDatePreset),
      onChangeAccount: handleChangeAccountInWindow,
    });
  }, [accountKey, cleanPlatform, currency, dashLoading, dashboard, fxRate, handleChangeAccountInWindow, plugin, preset, privacyMode, setPreset]);

  const primaryReplacementTab = useMemo(
    () => extraTabs.find((t) => t.replacesStandardViews) ?? null,
    [extraTabs],
  );
  const isSnapshotOnlyMode = capabilities.mode === "credits_snapshot" || Boolean(primaryReplacementTab);

  const visibleTabs = useMemo(() => {
    if (isSnapshotOnlyMode) return [];
    const base: Array<{ readonly id: string; readonly label: string }> = ALL_TABS.filter((t) => {
      if (t.id === "errors") return capabilities.hasErrorEvents;
      if (t.id === "weekly_history") return capabilities.hasBucketPrediction;
      if (t.id === "quota") return capabilities.hasBucketPrediction || capabilities.hasPricingTable;
      return true;
    });
    for (const ext of extraTabs) {
      if (!ext.replacesStandardViews) base.push({ id: ext.id, label: ext.label });
    }
    return base;
  }, [capabilities.hasBucketPrediction, capabilities.hasErrorEvents, capabilities.hasPricingTable, extraTabs, isSnapshotOnlyMode]);

  useEffect(() => {
    if (visibleTabs.length > 0 && !visibleTabs.some((t) => t.id === tab)) setTab("overview");
  }, [tab, visibleTabs, setTab]);

  useEffect(() => { setOptimisticCurrency(null); }, [propCurrencyInput, targetVersion]);
  useEffect(() => { setOptimisticPricingMode(null); }, [propPricingModeInput, targetVersion]);

  const loadDashboard = useCallback(
    async (forceScan = false) => {
      const seq = ++dashSeqRef.current;
      setDashLoading(true);
      try {
        const res = await env.backend.call("ai.getUsageDashboard", {
          platform: cleanPlatform,
          preset,
          accountKey: accountKey || "all",
          modelFilter,
          forceScan,
        });
        if (seq === dashSeqRef.current && res) {
          setDashboard({ ...res, platform: res.platform || cleanPlatform, capabilities: res.capabilities ?? FALLBACK_CAPABILITIES });
        }
      } catch {
        // ignore transient error
      } finally {
        if (seq === dashSeqRef.current) setDashLoading(false);
      }
    },
    [accountKey, cleanPlatform, env, modelFilter, preset],
  );

  const loadEvents = useCallback(
    async (opts: { errorsOnly: boolean; offset: number; append: boolean; forceScan?: boolean }) => {
      if (isSnapshotOnlyMode) return;
      const seq = ++evSeqRef.current;
      setEventsLoading(true);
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
      } catch {
        // ignore
      } finally {
        if (seq === evSeqRef.current) setEventsLoading(false);
      }
    },
    [accountKey, cleanPlatform, env, eventModel, eventModelGroup, eventStatus, isSnapshotOnlyMode, query],
  );

  const loadPricing = useCallback(async () => {
    if (isSnapshotOnlyMode) return;
    try {
      const res = await env.backend.call("ai.getUsagePricing", { platform: cleanPlatform });
      if (res) setPricing(res);
    } catch {
      // ignore
    }
  }, [cleanPlatform, env, isSnapshotOnlyMode]);

  const isDashTab = tab === "overview" || tab === "quota" || tab === "weekly_history" || isSnapshotOnlyMode;

  useEffect(() => {
    if (isDashTab) {
      if (skipPropReloadRef.current) {
        skipPropReloadRef.current = false;
      } else {
        const key = `${cleanPlatform}|${preset}|${accountKey || "all"}|${modelFilter}|${targetVersion}|${propPricingModeInput ?? ""}|${propCurrencyInput ?? ""}`;
        const alreadyMatchesDashboard =
          dashboard !== null &&
          dashboard.platform === cleanPlatform &&
          dashboard.preset === preset &&
          dashboard.selectedAccount === (accountKey || "all") &&
          (!propCurrencyInput || dashboard.currency === propCurrencyInput) &&
          (!propPricingModeInput || dashboard.pricingMode === propPricingModeInput) &&
          lastDashParamsRef.current.startsWith(`${cleanPlatform}|${preset}|${accountKey || "all"}|${modelFilter}|${targetVersion}|`);
        if (!alreadyMatchesDashboard) {
          lastDashParamsRef.current = key;
          void loadDashboard(false);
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
        else if (tab === "requests" || tab === "errors") void loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
      }, 250);
    });
    return () => {
      if (timer) clearTimeout(timer);
      unsub();
    };
  }, [cleanPlatform, env, isDashTab, loadDashboard, loadEvents, tab]);

  const handleManualScan = async () => {
    setScanning(true);
    try {
      await env.backend.call("ai.triggerUsageScan", { platform: cleanPlatform, forceReparse: true });
      if (isDashTab) await loadDashboard(true);
      else await loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false, forceScan: true });
      onAfterManualScan?.(cleanPlatform);
    } finally {
      setScanning(false);
    }
  };

  const handleCancelRecoveryScan = () => {
    void env.backend.call("ai.cancelTask", { taskId: "usage_recovery" }).catch(() => {});
  };

  const handleTriggerRecoveryScan = async () => {
    setRecoveryScanning(true);
    try {
      const res = await env.backend.call("ai.runUsageRecoveryScan", { scope: cleanPlatform, forceReparse: true });
      if (res?.cancelled) {
        showMoteToast("已终止重建归属");
        return;
      }
      await loadDashboard(true);
      onAfterManualScan?.(cleanPlatform);
      showMoteToast("已完成本地记录归属重建与周额校准");
    } catch (e) {
      showMoteToast(`重建失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setRecoveryScanning(false);
    }
  };

  const reloadCurrentTab = async () => {
    if (isDashTab) await loadDashboard(false);
    else await loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
    if (tab === "quota") await loadPricing();
  };

  const handleToggleCurrency = async () => {
    const nextCurrency = currency === "USD" ? "CNY" : "USD";
    setOptimisticCurrency(nextCurrency);
    try {
      if (onUpdateDisplayPrefs) {
        skipPropReloadRef.current = true;
        await onUpdateDisplayPrefs({ displayCurrency: nextCurrency });
      }
      await reloadCurrentTab();
    } catch {
      skipPropReloadRef.current = false;
      setOptimisticCurrency(null);
    }
  };

  const handleChangePricingMode = async (mode: "standard" | "promo") => {
    setOptimisticPricingMode(mode);
    try {
      if (onUpdateDisplayPrefs) {
        skipPropReloadRef.current = true;
        await onUpdateDisplayPrefs({ pricingMode: mode });
      }
      await reloadCurrentTab();
    } catch {
      skipPropReloadRef.current = false;
      setOptimisticPricingMode(null);
    }
  };

  const resetTargetAccount =
    accountKey && accountKey !== "all" ? accountKey : (dashboard?.activeAccountKey ?? "");

  const handleResetCalibration = async () => {
    if (!resetTargetAccount) return;
    setResettingCalibration(true);
    try {
      await env.backend.call("ai.resetUsageCalibration", { platform: cleanPlatform, accountKey: resetTargetAccount });
      await loadDashboard(false);
      onAfterManualScan?.(cleanPlatform);
      showMoteToast("已重置该账号校准记忆并基于本地记录重新评估");
    } catch (e) {
      showMoteToast(`重置失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setResettingCalibration(false);
    }
  };

  const handleRefreshPricing = async () => {
    setRefreshingPricing(true);
    try {
      const res = await env.backend.call("ai.refreshUsagePricing", { platform: cleanPlatform });
      if (res) setPricing(res);
      showMoteToast("已同步最新模型参考价与汇率");
    } catch (e) {
      showMoteToast(`同步失败，已保持内置基准：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setRefreshingPricing(false);
    }
  };

  return {
    cleanPlatform,
    plugin,
    platformLabel,
    query,
    setQuery,
    recoveryScanning,
    dashboard,
    dashLoading,
    eventsPage,
    eventsItems,
    eventsLoading,
    pricing,
    refreshingPricing,
    resettingCalibration,
    scanning,
    capabilities,
    currency,
    pricingMode,
    fxRate,
    extraTabs,
    primaryReplacementTab,
    isSnapshotOnlyMode,
    visibleTabs,
    resetTargetAccount,
    loadEvents,
    handleManualScan,
    handleCancelRecoveryScan,
    handleTriggerRecoveryScan,
    handleToggleCurrency,
    handleChangePricingMode,
    handleResetCalibration,
    handleRefreshPricing,
    ...prefs,
  };
}
