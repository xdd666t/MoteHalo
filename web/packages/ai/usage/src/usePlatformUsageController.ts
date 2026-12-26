import { useEffect, useMemo, useRef } from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { useAIPlatformPlugin, type UsageCapabilities, type UsageDashboardResult } from "@motehalo/ai-sdk";
import type { UsageModalTab } from "./openUsageWindow";
import type { UsageDatePreset } from "./tabs/UsageOverviewTab";
import { useAccountUsagePrefController } from "./usagePrefs";
import {
  FALLBACK_USAGE_CAPABILITIES,
  useUsageDataState,
  useUsageDataSync,
  useUsageTraceQuery,
} from "./hooks/useUsageDataLoader";
import { useUsageMutations } from "./hooks/useUsageMutations";

const ALL_TABS: readonly {
  readonly id: "overview" | "weekly_history" | "requests" | "errors" | "quota";
  readonly labelKey: string;
}[] = [
  { id: "overview", labelKey: "aiUsage:tabs.overview" },
  { id: "weekly_history", labelKey: "aiUsage:tabs.weeklyHistory" },
  { id: "requests", labelKey: "aiUsage:tabs.requests" },
  { id: "errors", labelKey: "aiUsage:tabs.errors" },
  { id: "quota", labelKey: "aiUsage:tabs.quota" },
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

function useUsageTabsModel(args: {
  readonly plugin: ReturnType<typeof useAIPlatformPlugin<Record<string, unknown>, Record<string, unknown>, Record<string, unknown>>>;
  readonly cleanPlatform: string;
  readonly dashboard: UsageDashboardResult | null;
  readonly dashLoading: boolean;
  readonly capabilities: UsageCapabilities;
  readonly preset: UsageDatePreset;
  readonly accountKey: string;
  readonly privacyMode: boolean;
  readonly currency: string;
  readonly fxRate: number;
  readonly tab: string;
  readonly setTab: (next: string) => void;
  readonly setPreset: (next: UsageDatePreset) => void;
  readonly handleChangeAccountInWindow: (nextAcc: string) => void;
}) {
  const {
    plugin,
    cleanPlatform,
    dashboard,
    dashLoading,
    capabilities,
    preset,
    accountKey,
    privacyMode,
    currency,
    fxRate,
    tab,
    setTab,
    setPreset,
    handleChangeAccountInWindow,
  } = args;

  const locale = useAppLocale();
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
  }, [accountKey, cleanPlatform, currency, dashLoading, dashboard, fxRate, handleChangeAccountInWindow, locale, plugin, preset, privacyMode, setPreset]);

  const primaryReplacementTab = useMemo(
    () => extraTabs.find((t) => t.replacesStandardViews) ?? null,
    [extraTabs],
  );
  const isSnapshotOnlyMode = capabilities.mode === "credits_snapshot" || Boolean(primaryReplacementTab);
  const isDashTab = tab === "overview" || tab === "quota" || tab === "weekly_history" || isSnapshotOnlyMode;

  const visibleTabs = useMemo(() => {
    if (isSnapshotOnlyMode) return [];
    const base: Array<{ readonly id: string; readonly label: string }> = ALL_TABS.filter((tabItem) => {
      if (tabItem.id === "errors") return capabilities.hasErrorEvents;
      if (tabItem.id === "weekly_history") return capabilities.hasBucketPrediction;
      if (tabItem.id === "quota") return capabilities.hasBucketPrediction || capabilities.hasPricingTable;
      return true;
    }).map((tabItem) => ({ id: tabItem.id, label: t(tabItem.labelKey) }));
    for (const ext of extraTabs) {
      if (!ext.replacesStandardViews) base.push({ id: ext.id, label: ext.label });
    }
    return base;
  }, [capabilities.hasBucketPrediction, capabilities.hasErrorEvents, capabilities.hasPricingTable, extraTabs, isSnapshotOnlyMode, locale]);

  useEffect(() => {
    if (visibleTabs.length > 0 && !visibleTabs.some((t) => t.id === tab)) setTab("overview");
  }, [tab, visibleTabs, setTab]);

  return { extraTabs, primaryReplacementTab, isSnapshotOnlyMode, isDashTab, visibleTabs };
}

export function usePlatformUsageController(args: UsePlatformUsageControllerArgs) {
  const {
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
  } = args;
  const cleanPlatform = platform.trim().toLowerCase();
  const plugin = useAIPlatformPlugin(cleanPlatform);
  const platformLabel = plugin?.displayName ?? cleanPlatform;

  const prevPlatformRef = useRef(cleanPlatform);
  const skipPropReloadRef = useRef(false);
  const isSnapshotOnlyRef = useRef(false);
  const isDashTabRef = useRef(true);
  const onResetStateRef = useRef<() => void>(() => {});
  const { query, setQuery } = useUsageTraceQuery(env, cleanPlatform);

  const prefs = useAccountUsagePrefController({
    env, cleanPlatform, initialAccountKey, initialTab, targetVersion,
    onResetTarget: () => onResetStateRef.current(),
  });

  const data = useUsageDataState({
    env, cleanPlatform, query,
    preset: prefs.preset,
    accountKey: prefs.accountKey,
    modelFilter: prefs.modelFilter,
    eventModel: prefs.eventModel,
    eventModelGroup: prefs.eventModelGroup,
    eventStatus: prefs.eventStatus,
    isSnapshotOnlyMode: isSnapshotOnlyRef.current,
  });

  onResetStateRef.current = () => {
    const switchedPlatform = prevPlatformRef.current !== cleanPlatform;
    prevPlatformRef.current = cleanPlatform;
    data.setEventsPage(null);
    data.setEventsItems([]);
    if (switchedPlatform) {
      data.setDashboard(null);
      data.setPricing(null);
    }
  };

  const capabilities = data.dashboard?.capabilities ?? FALLBACK_USAGE_CAPABILITIES;
  const propCurrency = propCurrencyInput || data.dashboard?.currency || "USD";
  const propPricingMode = propPricingModeInput || data.dashboard?.pricingMode || "standard";
  const resetTargetAccount =
    prefs.accountKey && prefs.accountKey !== "all"
      ? prefs.accountKey
      : (data.dashboard?.activeAccountKey ?? "");

  const mutations = useUsageMutations({
    env, cleanPlatform, propCurrency, propPricingMode, propCurrencyInput, propPricingModeInput,
    targetVersion, resetTargetAccount, skipPropReloadRef, onUpdateDisplayPrefs, onAfterManualScan,
    tab: prefs.tab,
    isDashTab: isDashTabRef.current,
    loadDashboard: data.loadDashboard,
    loadEvents: data.loadEvents,
    loadPricing: data.loadPricing,
    setPricing: data.setPricing,
  });

  const fxRate =
    data.dashboard?.currency === mutations.currency
      ? data.dashboard.fxRate
      : (data.pricing?.fxRates?.[mutations.currency] ?? data.dashboard?.fxRate ?? 1);

  const tabsModel = useUsageTabsModel({
    plugin, cleanPlatform, capabilities, privacyMode, fxRate,
    dashboard: data.dashboard,
    dashLoading: data.dashLoading,
    preset: prefs.preset,
    accountKey: prefs.accountKey,
    currency: mutations.currency,
    tab: prefs.tab,
    setTab: prefs.setTab,
    setPreset: prefs.setPreset,
    handleChangeAccountInWindow: prefs.handleChangeAccountInWindow,
  });
  isSnapshotOnlyRef.current = tabsModel.isSnapshotOnlyMode;
  isDashTabRef.current = tabsModel.isDashTab;

  useUsageDataSync({
    env, cleanPlatform, query, targetVersion, propCurrencyInput, propPricingModeInput, skipPropReloadRef,
    tab: prefs.tab,
    preset: prefs.preset,
    accountKey: prefs.accountKey,
    modelFilter: prefs.modelFilter,
    eventModel: prefs.eventModel,
    eventModelGroup: prefs.eventModelGroup,
    eventStatus: prefs.eventStatus,
    isSnapshotOnlyMode: tabsModel.isSnapshotOnlyMode,
    isDashTab: tabsModel.isDashTab,
    dashboard: data.dashboard,
    loadDashboard: data.loadDashboard,
    loadEvents: data.loadEvents,
    loadPricing: data.loadPricing,
  });

  return {
    cleanPlatform, plugin, platformLabel, query, setQuery,
    dashboard: data.dashboard, dashLoading: data.dashLoading, dashError: data.dashError,
    eventsPage: data.eventsPage, eventsItems: data.eventsItems,
    eventsLoading: data.eventsLoading, eventsError: data.eventsError,
    pricing: data.pricing, pricingError: data.pricingError,
    capabilities, fxRate, resetTargetAccount,
    loadDashboard: data.loadDashboard, loadEvents: data.loadEvents, loadPricing: data.loadPricing,
    ...tabsModel,
    ...mutations,
    ...prefs,
  };
}
