import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Info } from "lucide-react";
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
import { PlatformUsageHeader } from "./PlatformUsageHeader";
import { UsageOverviewTab, type UsageDatePreset } from "./UsageOverviewTab";
import { UsageEventsTab } from "./UsageEventsTab";
import { UsageQuotaPricingTab } from "./UsageQuotaPricingTab";
import { UsageWeeklyHistoryTab } from "./UsageWeeklyHistoryTab";
import { UsageThemeStyle } from "./UsageSurfaceTokens";
import { useAccountUsagePrefController, usageEventQueryTraceKey } from "./usagePrefs";

export interface PlatformUsageViewProps {
  readonly platform: string;
  readonly env: AppEnvironment;
  readonly initialAccountKey?: string;
  readonly initialTab?: UsageModalTab;
  readonly targetVersion?: number;
  readonly displayCurrency?: string;
  readonly pricingMode?: string;
  readonly privacyMode?: boolean;
  readonly standaloneWindow?: boolean;
  readonly onClose: () => void;
  readonly onMinimize?: () => void;
  readonly onMaximize?: () => void;
  readonly onUpdateDisplayPrefs?: (patch: {
    readonly displayCurrency?: string;
    readonly pricingMode?: "standard" | "promo";
  }) => Promise<void>;
  readonly onOpenSettings?: () => void;
  readonly onAfterManualScan?: (platform: string) => void;
}

const FALLBACK_CAPABILITIES: UsageCapabilities = {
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

export const PlatformUsageView: React.FC<PlatformUsageViewProps> = ({
  platform,
  env,
  initialAccountKey = "",
  initialTab = "",
  targetVersion = 0,
  displayCurrency: propCurrencyInput,
  pricingMode: propPricingModeInput,
  privacyMode = false,
  standaloneWindow = false,
  onClose,
  onMinimize,
  onMaximize,
  onUpdateDisplayPrefs,
  onOpenSettings,
  onAfterManualScan,
}) => {
  const cleanPlatform = platform.trim().toLowerCase();
  const plugin = useAIPlatformPlugin(cleanPlatform);
  const platformLabel = plugin?.displayName ?? cleanPlatform;

  const dashSeqRef = useRef(0);
  const evSeqRef = useRef(0);
  const prevPlatformRef = useRef(cleanPlatform);
  const lastDashParamsRef = useRef("");
  const lastEventsParamsRef = useRef("");
  const skipPropReloadRef = useRef(false);
  const scrollBodyRef = useRef<HTMLDivElement | null>(null);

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
      setQueryState(env.traceManager.get(queryTraceKey) ?? "");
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
  const [isScrolled, setIsScrolled] = useState(false);

  const {
    accountKey,
    tab,
    preset,
    heatmapMetric,
    modelFilter,
    eventModel,
    eventModelGroup,
    eventStatus,
    setTab,
    setPreset,
    setHeatmapMetric,
    setModelFilter,
    setEventModel,
    setEventModelGroup,
    setEventStatus,
    drillDownToModelGroup,
    handleChangeAccountInWindow,
    resetEventFilters,
  } = useAccountUsagePrefController({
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
    if (isSnapshotOnlyMode) {
      return [];
    }
    const base: Array<{ readonly id: string; readonly label: string }> = ALL_TABS.filter((t) => {
      if (t.id === "errors") return capabilities.hasErrorEvents;
      if (t.id === "weekly_history") return capabilities.hasBucketPrediction;
      if (t.id === "quota") return capabilities.hasBucketPrediction || capabilities.hasPricingTable;
      return true;
    });
    for (const ext of extraTabs) {
      if (!ext.replacesStandardViews) {
        base.push({ id: ext.id, label: ext.label });
      }
    }
    return base;
  }, [capabilities.hasBucketPrediction, capabilities.hasErrorEvents, capabilities.hasPricingTable, extraTabs, isSnapshotOnlyMode]);

  useEffect(() => {
    if (visibleTabs.length > 0 && !visibleTabs.some((t) => t.id === tab)) {
      setTab("overview");
    }
  }, [tab, visibleTabs]);

  useEffect(() => {
    setOptimisticCurrency(null);
  }, [propCurrencyInput, targetVersion]);

  useEffect(() => {
    setOptimisticPricingMode(null);
  }, [propPricingModeInput, targetVersion]);

  useEffect(() => {
    if (scrollBodyRef.current) {
      scrollBodyRef.current.scrollTop = 0;
    }
    setIsScrolled(false);
  }, [cleanPlatform, tab]);

  const loadDashboard = useCallback(
    async (forceScan = false) => {
      const seq = ++dashSeqRef.current;
      setDashLoading(true);
      try {
        const res = (await env.backend.call("ai.getUsageDashboard", {
          platform: cleanPlatform,
          preset,
          accountKey: accountKey || "all",
          modelFilter,
          forceScan,
        })) as unknown as UsageDashboardResult;
        if (seq === dashSeqRef.current && res) {
          setDashboard({
            ...res,
            platform: res.platform || cleanPlatform,
            capabilities: res.capabilities ?? FALLBACK_CAPABILITIES,
          });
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
        const res = (await env.backend.call("ai.getUsageEvents", {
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
        })) as unknown as UsageEventsPage;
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
      const res = (await env.backend.call("ai.getUsagePricing", {
        platform: cleanPlatform,
      })) as unknown as PricingState;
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
    if (tab === "quota" && !isSnapshotOnlyMode) {
      void loadPricing();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isDashTab, isSnapshotOnlyMode, loadDashboard, loadPricing, propCurrencyInput, propPricingModeInput, tab, targetVersion]);

  useEffect(() => {
    if (isSnapshotOnlyMode || (tab !== "requests" && tab !== "errors")) return;
    const key = `${cleanPlatform}|${tab}|${query}|${accountKey || "all"}|${eventModel}|${eventModelGroup}|${eventStatus}|${targetVersion}|${propPricingModeInput ?? ""}|${propCurrencyInput ?? ""}`;
    if (lastEventsParamsRef.current === key) return;
    lastEventsParamsRef.current = key;
    void loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
  }, [accountKey, cleanPlatform, eventModel, eventModelGroup, eventStatus, isSnapshotOnlyMode, loadEvents, propCurrencyInput, propPricingModeInput, query, tab, targetVersion]);

  // 订阅后端 ai.usageUpdated（如 SWR 后台刷新完成或实时配额推进），防抖静默刷新当前视图
  useEffect(() => {
    if (typeof env.backend?.subscribe !== "function") return;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const unsub = env.backend.subscribe("ai.usageUpdated", (payload) => {
      if (!payload || typeof payload !== "object") return;
      const plat = String((payload as { platform?: unknown }).platform ?? "")
        .trim()
        .toLowerCase();
      if (plat && plat !== cleanPlatform) return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        if (isDashTab) {
          void loadDashboard(false);
        } else if (tab === "requests" || tab === "errors") {
          void loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
        }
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
      if (isDashTab) {
        await loadDashboard(true);
      } else {
        await loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false, forceScan: true });
      }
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
      const res = (await env.backend.call("ai.runUsageRecoveryScan", {
        scope: cleanPlatform,
        forceReparse: true,
      })) as unknown as { cancelled?: boolean };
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

  const handleToggleCurrency = async () => {
    const nextCurrency = currency === "USD" ? "CNY" : "USD";
    setOptimisticCurrency(nextCurrency);
    try {
      if (onUpdateDisplayPrefs) {
        skipPropReloadRef.current = true;
        await onUpdateDisplayPrefs({ displayCurrency: nextCurrency });
      }
      if (isDashTab) {
        await loadDashboard(false);
      } else {
        await loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
      }
      if (tab === "quota") await loadPricing();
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
      if (isDashTab) {
        await loadDashboard(false);
      } else {
        await loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
      }
      if (tab === "quota") await loadPricing();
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
      await env.backend.call("ai.resetUsageCalibration", {
        platform: cleanPlatform,
        accountKey: resetTargetAccount,
      });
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
      const res = (await env.backend.call("ai.refreshUsagePricing", {
        platform: cleanPlatform,
      })) as unknown as PricingState;
      if (res) setPricing(res);
      showMoteToast("已同步最新模型参考价与汇率");
    } catch (e) {
      showMoteToast(`同步失败，已保持内置基准：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setRefreshingPricing(false);
    }
  };

  const scanTitle =
    capabilities.sourceKind === "cloud"
      ? `拉取 ${platformLabel} 云端用量明细并刷新统计（带冷却保护）`
      : `重新扫描本机 ${platformLabel} 会话日志并刷新统计`;

  const showNoticeBanner =
    !isSnapshotOnlyMode && !plugin?.hideUsageSourceBadge && Boolean(capabilities.limitationNotice || dashboard?.syncHint);
  const showPromoToggle = Boolean(
    capabilities.hasSmartRefresh || pricing?.rates?.some((r) => Boolean(r.until && r.nextInput)),
  );
  const periodPresetLabel =
    plugin?.usagePeriodPresetLabel ??
    (capabilities.hasSmartRefresh ? "本轮周限额内用量" : "当前配额周期用量");
  const quotaSectionTitle =
    plugin?.usageQuotaSectionTitle ??
    (capabilities.hasSmartRefresh ? "预测周额度与 5 小时窗口校准" : "当前配额周期与额度校准");

  const activeExtraTab = extraTabs.find((t) => t.id === tab);

  return (
    <div
      data-testid="platform-usage-modal"
      className="flex h-full w-full flex-col overflow-hidden"
      style={{
        ...UsageThemeStyle,
        backgroundColor: "var(--usage-canvas)",
        color: "var(--mote-text-primary)",
        border: standaloneWindow ? "1px solid var(--mote-border)" : undefined,
      }}
    >
      <PlatformUsageHeader
        platformLabel={platformLabel}
        visibleTabs={visibleTabs}
        activeTab={tab}
        officialShiftCount={dashboard?.officialShifts?.length ?? 0}
        isSnapshotOnlyMode={isSnapshotOnlyMode}
        currency={currency}
        scanTitle={scanTitle}
        scanning={scanning}
        standaloneWindow={standaloneWindow}
        isScrolled={isScrolled}
        onStartWindowDrag={() => env.backend.startWindowDrag?.()}
        onSelectTab={setTab}
        onToggleCurrency={() => void handleToggleCurrency()}
        onManualScan={() => void handleManualScan()}
        onMinimize={onMinimize}
        onMaximize={onMaximize}
        onClose={onClose}
      />

      <div
        ref={scrollBodyRef}
        onScroll={(e) => {
          const next = e.currentTarget.scrollTop > 4;
          setIsScrolled((prev) => (prev === next ? prev : next));
        }}
        className="min-h-0 flex-1 overflow-y-auto px-6 pt-2 pb-7"
      >
        <div data-testid="platform-usage-content-wrap" className="mx-auto w-full max-w-[1280px]">
          {isSnapshotOnlyMode ? (
            primaryReplacementTab ? (
              primaryReplacementTab.render()
            ) : (
              <div
                className="flex items-start gap-2 rounded-[12px] px-3.5 py-3 text-xs"
                style={{
                  backgroundColor: "var(--mote-surface-subtle)",
                  border: "1px solid var(--usage-card-border)",
                  color: "var(--mote-text-secondary)",
                }}
              >
                <Info size={14} className="mt-0.5 shrink-0" style={{ color: "var(--usage-primary)" }} />
                <span>{capabilities.limitationNotice || "当前平台采用积分快照模式，暂未提供 Token 明细。"}</span>
              </div>
            )
          ) : activeExtraTab ? (
            activeExtraTab.render()
          ) : (
            <div className="flex flex-col gap-4">
              {showNoticeBanner && (
                <div
                  data-testid="platform-usage-notice"
                  className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] px-3.5 py-2.5 text-xs"
                  style={{
                    backgroundColor: "var(--mote-surface-subtle)",
                    border: "1px solid var(--usage-card-border)",
                    color: "var(--mote-text-secondary)",
                  }}
                >
                  <span className="flex min-w-0 items-start gap-2">
                    <Info size={14} className="mt-0.5 shrink-0" style={{ color: "var(--usage-primary)" }} />
                    <span>{dashboard?.syncHint || capabilities.limitationNotice}</span>
                  </span>
                  {capabilities.sourceKind === "cloud" && (
                    <button
                      type="button"
                      disabled={scanning}
                      onClick={() => void handleManualScan()}
                      className="shrink-0 font-medium underline cursor-pointer disabled:opacity-50"
                      style={{ color: "var(--usage-primary)" }}
                    >
                      {scanning ? "同步中..." : "立即同步云端明细"}
                    </button>
                  )}
                </div>
              )}

              {tab === "overview" && (
                <UsageOverviewTab
                  dashboard={dashboard}
                  loading={dashLoading}
                  preset={preset}
                  accountEmail={accountKey}
                  modelFilter={modelFilter}
                  heatmapMetric={heatmapMetric}
                  privacyMode={privacyMode}
                  platformLabel={platformLabel}
                  periodPresetLabel={periodPresetLabel}
                  hasErrorEvents={capabilities.hasErrorEvents}
                  recoveryScanning={recoveryScanning}
                  onChangePreset={setPreset}
                  onChangeAccount={handleChangeAccountInWindow}
                  onChangeHeatmapMetric={setHeatmapMetric}
                  onToggleModelFilter={(mid) => setModelFilter((prev) => (prev === mid ? "" : mid))}
                  onTriggerRecoveryScan={() => void handleTriggerRecoveryScan()}
                  onCancelRecoveryScan={handleCancelRecoveryScan}
                  onDrillDown={({ tab: nextTab, modelGroup }) => {
                    if (nextTab === "errors" && !capabilities.hasErrorEvents) return;
                    drillDownToModelGroup(nextTab, modelGroup);
                  }}
                />
              )}

              {(tab === "requests" || tab === "errors") && (
                <UsageEventsTab
                  errorsOnly={tab === "errors"}
                  page={eventsPage}
                  items={eventsItems}
                  loading={eventsLoading}
                  query={query}
                  accountEmail={accountKey}
                  model={eventModel}
                  modelGroup={eventModelGroup}
                  status={eventStatus}
                  privacyMode={privacyMode}
                  onChangeQuery={setQuery}
                  onChangeAccount={handleChangeAccountInWindow}
                  onChangeModel={setEventModel}
                  onClearModelGroup={() => setEventModelGroup("")}
                  onChangeStatus={setEventStatus}
                  onLoadMore={() =>
                    void loadEvents({
                      errorsOnly: tab === "errors",
                      offset: eventsItems.length,
                      append: true,
                    })
                  }
                  onResetFilters={() => {
                    setQuery("");
                    resetEventFilters();
                  }}
                />
              )}

              {tab === "weekly_history" && (
                <UsageWeeklyHistoryTab
                  entries={dashboard?.weeklyHistory ?? []}
                  officialShifts={dashboard?.officialShifts ?? []}
                  availableAccounts={dashboard?.availableAccounts ?? []}
                  accountEmail={accountKey || dashboard?.selectedAccount || "all"}
                  currency={currency}
                  fxRate={fxRate}
                  privacyMode={privacyMode}
                  loading={dashLoading}
                  onChangeAccount={handleChangeAccountInWindow}
                />
              )}

              {tab === "quota" && (
                <UsageQuotaPricingTab
                  buckets={dashboard?.bucketEstimates ?? []}
                  smartRefresh={capabilities.hasSmartRefresh ? (dashboard?.smartRefresh ?? null) : null}
                  pricing={pricing}
                  refreshingPricing={refreshingPricing}
                  currency={currency}
                  fxRate={fxRate}
                  pricingMode={pricingMode}
                  privacyMode={privacyMode}
                  showPromoToggle={showPromoToggle}
                  sectionTitle={quotaSectionTitle}
                  smartRefreshNote={plugin?.usageSmartRefreshNote}
                  canResetCalibration={Boolean(resetTargetAccount)}
                  resettingCalibration={resettingCalibration}
                  onResetCalibration={() => void handleResetCalibration()}
                  onRefreshPricing={() => void handleRefreshPricing()}
                  onChangePricingMode={(m) => void handleChangePricingMode(m)}
                  onOpenSettings={onOpenSettings}
                />
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
