import React from "react";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import {
  resolvePlatformRefreshStrategy,
  toggleExcludeTagFilter,
  toggleIncludeTagFilter,
  useAIStore,
  type AccountHealth,
  type PlatformSubTab,
} from "@motehalo/ai-sdk";
import { openPlatformUsageWindow, usageLastAccountTraceKey } from "@motehalo/ai-usage";
import { AIHubLoadErrorCard, AIHubLoadingSkeleton } from "./components/AIHubLoadingSkeleton";
import { BatchActionBar } from "./components/BatchActionBar";
import { ClientSyncWarningBanner } from "./components/ClientSyncWarningBanner";
import { PlatformToolbar } from "./components/toolbar/PlatformToolbar";
import { QuotaRefreshModeBadges } from "./dialogs/settings/QuotaRefreshStrategyDialog";
import { AutomationPanel } from "./panels/automation/AutomationPanel";
import { InstancesPanel } from "./panels/instances/InstancesPanel";
import { WakeupPanel } from "./panels/WakeupPanel";
import { useWorkbenchController } from "./useWorkbenchController";
import { WorkbenchAccountsView } from "./WorkbenchAccountsView";
import { isInvalidAccount, toggleStringItem } from "./workbenchHelpers";

export type WorkbenchSubTab = PlatformSubTab;

export interface StandardPlatformWorkbenchProps {
  readonly platform: string;
  readonly initialSubTab?: WorkbenchSubTab;
  readonly headerExtra?: React.ReactNode;
  readonly aboveGrid?: React.ReactNode;
}

/**
 * 标准 AI 平台工作台布局（单行紧凑工具栏、筛选浮层、三视图、隔离多开与自动守护）：
 * 全部平台特有能力通过 `AIPlatformClientPlugin` 声明式元数据与插槽注入，零硬编码平台名。
 */
export const StandardPlatformWorkbench: React.FC<StandardPlatformWorkbenchProps> = ({
  platform,
  initialSubTab,
  headerExtra,
  aboveGrid,
}) => {
  useAppLocale();
  const cliUpdateCount = useAIStore((s) => s.cliUpdateCount);
  const ctrl = useWorkbenchController(platform, initialSubTab);
  const {
    cleanPlatform,
    env,
    plugin,
    snapshot,
    loading,
    loadError,
    loadPlatform,
    filter,
    patchFilter,
    resetFilter,
    selectPreset,
    savePreset,
    deletePreset,
    subTab,
    setSubTab,
    hideAutomationTab,
    showWakeupTab,
    viewMode,
    cycleViewMode,
    currentFirst,
    refreshingAll,
    reconciling,
    batchBusy,
    selectedIds,
    selectAll,
    clearSelection,
    openDialog,
    togglePrivacyMode,
    refreshAll,
    batchRefresh,
    batchUpdateTags,
    batchAssignGroup,
    restartClient,
    upsertTag,
    accounts,
    groups,
    globalSettings,
    privacy,
    groupFilters,
    categoryCounts,
    scopedTags,
    scopedTiers,
    visibleAccounts,
    visibleKeys,
    showFilterPopover,
    handleToggleCurrentFirst,
    handleImportLocal,
    handleReconcile,
    activeUsageKey,
    toolbarCtx,
    canRestartClient,
    recycledCount,
  } = ctrl;

  const floatingExtraNode =
    toolbarCtx && plugin?.renderFloatingExtra ? plugin.renderFloatingExtra(toolbarCtx) : null;
  const externalDrift = useAIStore((s) => s.externalDrifts[cleanPlatform]);
  const dismissExternalDrift = useAIStore((s) => s.dismissExternalDrift);
  const invalidVisibleIds = React.useMemo(
    () => visibleAccounts.filter(isInvalidAccount).map((a) => a.id),
    [visibleAccounts],
  );
  const activeAccount = React.useMemo(
    () => accounts.find((a) => a.id === ctrl.activeAccountId),
    [accounts, ctrl.activeAccountId],
  );

  return (
    <div
      className="flex h-full min-h-0 flex-col overflow-hidden"
      data-testid={`ai-platform-page-${cleanPlatform}`}
    >
      <div className="flex shrink-0 flex-col gap-2.5 px-4 pt-3.5 pb-2">
        <PlatformToolbar
          platform={cleanPlatform}
          viewMode={viewMode}
          privacyMode={privacy}
          refreshingAll={refreshingAll}
          reconciling={reconciling}
          searchQuery={filter.query}
          recycledCount={recycledCount}
          usageMenuLabel={plugin?.usageMenuLabel}
          subTabContext={{
            activeSubTab: subTab,
            accountsCount: accounts.length,
            instancesCount: snapshot?.instances.length ?? 0,
            wakeupCount: snapshot?.wakeupTasks.length ?? 0,
            hideAutomationTab,
            showWakeupTab,
            onChangeSubTab: setSubTab,
          }}
          rightExtra={
            <>
              {headerExtra}
              {toolbarCtx ? plugin?.renderPlatformToolbarExtra?.(toolbarCtx) : null}
            </>
          }
          afterFilterExtra={
            toolbarCtx ? plugin?.renderToolbarAfterFilterExtra?.(toolbarCtx) : null
          }
          moreMenuExtra={
            toolbarCtx && plugin?.renderMoreMenuExtra
              ? (closeMenu) =>
                  plugin.renderMoreMenuExtra?.({
                    snapshot: toolbarCtx.snapshot,
                    refresh: toolbarCtx.refresh,
                    closeMenu,
                  })
              : undefined
          }
          filterConfig={{
            visible: showFilterPopover,
            groups,
            allTags: scopedTags,
            availableTiers: scopedTiers,
            healthCounts: categoryCounts.healthCounts,
            tierCounts: categoryCounts.tierCounts,
            groupCounts: categoryCounts.groupCounts,
            tagCounts: categoryCounts.tagCounts,
            groupFilters,
            tierFilters: filter.tierFilters,
            healthFilters: filter.healthFilters,
            tagFilters: filter.tagFilters,
            excludeTagFilters: filter.excludeTagFilters,
            sortBy: filter.sortBy,
            currentFirst,
            presets: filter.presets,
            activePresetId: filter.activePresetId,
            onToggleGroup: (gid) => {
              const next = toggleStringItem(groupFilters, gid);
              patchFilter({ groupFilters: next, groupId: next[0] ?? "" });
            },
            onToggleTier: (tier) =>
              patchFilter({ tierFilters: toggleStringItem(filter.tierFilters, tier) }),
            onToggleHealth: (h: AccountHealth) =>
              patchFilter({
                healthFilters: filter.healthFilters.includes(h)
                  ? filter.healthFilters.filter((x) => x !== h)
                  : [...filter.healthFilters, h],
              }),
            onToggleTag: (tag) => patchFilter(toggleIncludeTagFilter(filter, tag)),
            onToggleExcludeTag: (tag) => patchFilter(toggleExcludeTagFilter(filter, tag)),
            onClearGroups: () => patchFilter({ groupFilters: [], groupId: "" }),
            onClearTiers: () => patchFilter({ tierFilters: [] }),
            onClearHealth: () => patchFilter({ healthFilters: [] }),
            onClearTags: () => patchFilter({ tagFilters: [], excludeTagFilters: [] }),
            onSortChange: (s) => patchFilter({ sortBy: s }),
            onToggleCurrentFirst: () => handleToggleCurrentFirst(!currentFirst),
            onSelectPreset: selectPreset,
            onSavePreset: savePreset,
            onDeletePreset: deletePreset,
            onResetFilters: resetFilter,
            onOpenGroupManager: () =>
              openDialog({ kind: "group_tags", platform: cleanPlatform, initialTab: "groups" }),
            onOpenTagManager: () =>
              openDialog({ kind: "group_tags", platform: cleanPlatform, initialTab: "tags" }),
          }}
          onSearchChange={(q) => patchFilter({ query: q })}
          onToggleViewMode={() => { cycleViewMode(); }}
          onTogglePrivacy={() => void togglePrivacyMode()}
          onRefreshAll={() => void refreshAll(cleanPlatform, visibleKeys)}
          onOpenImport={() => openDialog({ kind: "import", platform: cleanPlatform })}
          onImportLocal={() => void handleImportLocal()}
          onOpenBackupExport={() => openDialog({ kind: "export", platform: cleanPlatform })}
          onOpenRecycleBin={() => openDialog({ kind: "recycle", platform: cleanPlatform })}
          onOpenSwitchHistory={() => openDialog({ kind: "history", platform: cleanPlatform })}
          onReconcileLocal={() => void handleReconcile()}
          onOpenGroupTagManager={() => openDialog({ kind: "group_tags", platform: cleanPlatform })}
          canRestartClient={canRestartClient}
          onRestartClient={() =>
            void restartClient(cleanPlatform)
              .then(() => showMoteHaloToast(t("aiWorkbench:common.clientRestarted")))
              .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("aiWorkbench:common.restartFailed")))
          }
          onOpenPlatformUsage={
            snapshot?.descriptor.supportsUsage !== false
              ? () => {
                  const lastAcc =
                    env.traceManager.get(usageLastAccountTraceKey(cleanPlatform)) || activeUsageKey;
                  void openPlatformUsageWindow(env, cleanPlatform, lastAcc);
                }
              : undefined
          }
          onOpenUsageRecovery={
            snapshot?.descriptor.supportsUsage !== false
              ? () => openDialog({ kind: "usage_recovery", scope: cleanPlatform })
              : undefined
          }
          refreshStrategyBadge={
            snapshot
              ? QuotaRefreshModeBadges[
                  resolvePlatformRefreshStrategy(globalSettings, snapshot.descriptor).strategy.mode
                ]
              : undefined
          }
          onOpenRefreshStrategy={() => openDialog({ kind: "refresh_strategy", scope: cleanPlatform })}
          cliUpdateBadge={cliUpdateCount > 0 ? String(cliUpdateCount) : undefined}
          onOpenCliManager={() => openDialog({ kind: "cli_manager" })}
          onOpenSettings={() => openDialog({ kind: "settings", platform: cleanPlatform })}
        />

        {subTab === "accounts" && (
          <BatchActionBar
            selectedCount={selectedIds.length}
            totalVisibleCount={visibleAccounts.length}
            invalidVisibleCount={invalidVisibleIds.length}
            singlePlatform={cleanPlatform}
            groups={groups}
            availableTags={scopedTags}
            busy={batchBusy}
            onSelectAllVisible={() =>
              selectAll(
                cleanPlatform,
                visibleAccounts.map((a) => a.id),
              )
            }
            onSelectInvalidVisible={() => {
              if (invalidVisibleIds.length === 0) {
                showMoteHaloToast(t("aiWorkbench:common.selectedInvalidEmpty"));
                return;
              }
              selectAll(cleanPlatform, invalidVisibleIds);
              showMoteHaloToast(t("aiWorkbench:common.selectedInvalidCount", { count: invalidVisibleIds.length }));
            }}
            onInvertSelection={() => {
              const selectedSet = new Set(selectedIds);
              const inverted = visibleAccounts
                .filter((a) => !selectedSet.has(a.id))
                .map((a) => a.id);
              if (inverted.length === 0) clearSelection(cleanPlatform);
              else selectAll(cleanPlatform, inverted);
            }}
            onClearSelection={() => clearSelection(cleanPlatform)}
            onBatchRefresh={() => void batchRefresh(cleanPlatform, selectedIds, true)}
            onBatchUpdateTags={(mode, tags) =>
              void batchUpdateTags(cleanPlatform, selectedIds, tags, mode)
            }
            onCreateTag={async (name) => {
              await upsertTag(cleanPlatform, name);
              return name;
            }}
            onOpenTagManager={() =>
              openDialog({ kind: "group_tags", platform: cleanPlatform, initialTab: "tags" })
            }
            onBatchAssignGroup={(gid) => void batchAssignGroup(cleanPlatform, selectedIds, gid)}
            onBatchExport={() =>
              openDialog({
                kind: "export",
                initialTab: "export",
                platform: cleanPlatform,
                accountIds: selectedIds,
              })
            }
            onBatchDelete={() => {
              if (selectedIds.length === 0) return;
              openDialog({
                kind: "delete_confirm",
                platform: cleanPlatform,
                ids: selectedIds,
                label: t("aiWorkbench:common.selectedAccountsLabel", { count: selectedIds.length }),
              });
            }}
          />
        )}
      </div>

      <div className="flex flex-1 min-h-0 flex-col gap-3 overflow-y-auto px-4 pb-4 pt-3">
        <ClientSyncWarningBanner
          client={snapshot?.client}
          externalDrift={externalDrift}
          privacyMode={privacy}
          alignTargetId={activeAccount?.id}
          alignTargetLabel={activeAccount?.identity || activeAccount?.displayName}
          busyAlign={Boolean(ctrl.busySwitchKey)}
          onAlignAccount={(id) => {
            dismissExternalDrift(cleanPlatform);
            void ctrl.handleSwitch(id);
          }}
          onOpenHistory={() => openDialog({ kind: "history", platform: cleanPlatform })}
          onDismissDrift={() => dismissExternalDrift(cleanPlatform)}
        />
        {aboveGrid}
        {!snapshot ? (
          !loading && loadError ? (
            <AIHubLoadErrorCard
              error={loadError}
              onRetry={() => void loadPlatform(cleanPlatform, true)}
            />
          ) : (
            <AIHubLoadingSkeleton />
          )
        ) : subTab === "instances" ? (
          <InstancesPanel platform={cleanPlatform} snapshot={snapshot} />
        ) : subTab === "automation" ? (
          <AutomationPanel
            platform={cleanPlatform}
            snapshot={snapshot}
            onOpenSettings={() => openDialog({ kind: "settings", platform: cleanPlatform })}
          />
        ) : subTab === "wakeup" ? (
          <WakeupPanel platform={cleanPlatform} snapshot={snapshot} />
        ) : (
          <WorkbenchAccountsView ctrl={ctrl} snapshot={snapshot} />
        )}
      </div>

      {floatingExtraNode && (
        <div className="pointer-events-none fixed bottom-16 right-4 z-40 flex flex-col items-end gap-2">
          {floatingExtraNode}
        </div>
      )}
    </div>
  );
};

export { StandardPlatformWorkbench as PlatformWorkbenchPage };
