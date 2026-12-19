import React, { useEffect, useRef, useState } from "react";
import { Info } from "lucide-react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import type { UsageModalTab } from "./openUsageWindow";
import { PlatformUsageHeader } from "./components/PlatformUsageHeader";
import { UsageOverviewTab } from "./tabs/UsageOverviewTab";
import { UsageEventsTab } from "./tabs/UsageEventsTab";
import { UsageQuotaPricingTab } from "./tabs/UsageQuotaPricingTab";
import { UsageWeeklyHistoryTab } from "./tabs/UsageWeeklyHistoryTab";
import { UsageThemeStyle } from "./components/UsageSurfaceTokens";
import { usePlatformUsageController } from "./usePlatformUsageController";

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

export const PlatformUsageView: React.FC<PlatformUsageViewProps> = ({
  platform,
  env,
  initialAccountKey = "",
  initialTab = "",
  targetVersion = 0,
  displayCurrency,
  pricingMode: pricingModeInput,
  privacyMode = false,
  standaloneWindow = false,
  onClose,
  onMinimize,
  onMaximize,
  onUpdateDisplayPrefs,
  onOpenSettings,
  onAfterManualScan,
}) => {
  const scrollBodyRef = useRef<HTMLDivElement | null>(null);
  const [isScrolled, setIsScrolled] = useState(false);

  const ctrl = usePlatformUsageController({
    platform,
    env,
    initialAccountKey,
    initialTab,
    targetVersion,
    displayCurrency,
    pricingMode: pricingModeInput,
    privacyMode,
    onUpdateDisplayPrefs,
    onAfterManualScan,
  });

  useEffect(() => {
    if (scrollBodyRef.current) scrollBodyRef.current.scrollTop = 0;
    setIsScrolled(false);
  }, [ctrl.cleanPlatform, ctrl.tab]);

  const {
    plugin,
    platformLabel,
    capabilities,
    dashboard,
    dashLoading,
    eventsPage,
    eventsItems,
    eventsLoading,
    pricing,
    refreshingPricing,
    resettingCalibration,
    scanning,
    recoveryScanning,
    currency,
    pricingMode,
    fxRate,
    extraTabs,
    primaryReplacementTab,
    isSnapshotOnlyMode,
    visibleTabs,
    resetTargetAccount,
    query,
    setQuery,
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
    loadEvents,
    handleManualScan,
    handleCancelRecoveryScan,
    handleTriggerRecoveryScan,
    handleToggleCurrency,
    handleChangePricingMode,
    handleResetCalibration,
    handleRefreshPricing,
  } = ctrl;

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
    plugin?.usagePeriodPresetLabel ?? (capabilities.hasSmartRefresh ? "本轮周限额内用量" : "当前配额周期用量");
  const quotaSectionTitle =
    plugin?.usageQuotaSectionTitle ?? (capabilities.hasSmartRefresh ? "预测周额度与 5 小时窗口校准" : "当前配额周期与额度校准");
  const activeExtraTab = extraTabs.find((t) => t.id === tab);

  return (
    <div
      data-testid="platform-usage-modal"
      className="flex h-full w-full flex-col overflow-hidden"
      style={{
        ...UsageThemeStyle,
        backgroundColor: "var(--usage-canvas)",
        color: "var(--motehalo-text-primary)",
        border: standaloneWindow ? "1px solid var(--motehalo-border)" : undefined,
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
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--usage-card-border)", color: "var(--motehalo-text-secondary)" }}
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
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--usage-card-border)", color: "var(--motehalo-text-secondary)" }}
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
                  hasLatencyMetrics={capabilities.hasLatencyMetrics}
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
                  hasLatencyMetrics={capabilities.hasLatencyMetrics}
                  onChangeQuery={setQuery}
                  onChangeAccount={handleChangeAccountInWindow}
                  onChangeModel={setEventModel}
                  onClearModelGroup={() => setEventModelGroup("")}
                  onChangeStatus={setEventStatus}
                  onLoadMore={() => void loadEvents({ errorsOnly: tab === "errors", offset: eventsItems.length, append: true })}
                  onResetFilters={() => { setQuery(""); resetEventFilters(); }}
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
                  creditsUsed={dashboard?.creditsUsed}
                  creditsTotal={dashboard?.creditsTotal}
                  usdPer100Credits={dashboard?.usdPer100Credits}
                  dailyBurnCredits={dashboard?.dailyBurnCredits}
                  estDaysLeft={dashboard?.estDaysLeft}
                  creditsLedger={dashboard?.creditsLedger ?? []}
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
