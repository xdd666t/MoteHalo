import React, { useEffect, useMemo, useState } from "react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import { showMoteToast } from "@mote/core-design-system";
import { useOptionalMoteNavigation } from "@mote/core-navigation";
import {
  DefaultGlobalAISettings,
  resolvePlatformRefreshStrategy,
  effectiveGroupFilters,
  filterAccountEnvelopes,
  hasActiveAccountFilter,
  normalizeSortBy,
  persistAICurrentFirst,
  persistAIViewMode,
  toggleExcludeTagFilter,
  toggleIncludeTagFilter,
  useAIPlatformPlugin,
  useAIStore,
  useForegroundActiveRefresh,
  usePlatformSnapshot,
  usePlatformSubTab,
  usePlatformTabFilter,
  type AccountHealth,
  type CompactAccountItem,
  type PlatformSubTab,
  type UnifiedTableRow,
} from "@mote/ai-sdk";
import { openPlatformUsageWindow, usageLastAccountTraceKey, usePlatformUsage } from "@mote/ai-usage";
import { AIEmptyState } from "./components/AIEmptyState";
import { AIHubLoadingSkeleton } from "./components/AIHubLoadingSkeleton";
import { BatchActionBar } from "./components/BatchActionBar";
import { PlatformToolbar } from "./components/PlatformToolbar";
import { SortableAccountGrid } from "./components/SortableAccountGrid";
import { QuotaRefreshModeBadges } from "./dialogs/QuotaRefreshStrategyDialog";
import { AutomationPanel } from "./panels/AutomationPanel";
import { InstancesPanel } from "./panels/InstancesPanel";
import { WakeupPanel } from "./panels/WakeupPanel";
import { CompactAccountGrid } from "./views/CompactAccountGrid";
import { CompactAccountTable } from "./views/CompactAccountTable";
import {
  defaultToCompactItem,
  defaultToTableRow,
  mergeVisibleReorder,
  toggleStringItem,
} from "./workbenchHelpers";

export type WorkbenchSubTab = PlatformSubTab;

const EMPTY_SELECTED_IDS: readonly string[] = [];

export interface StandardPlatformWorkbenchProps {
  readonly platform: string;
  readonly initialSubTab?: WorkbenchSubTab;
  readonly headerExtra?: React.ReactNode;
  readonly aboveGrid?: React.ReactNode;
}

/**
 * 标准 AI 平台工作台布局（严格复刻 v0.1.37 单行紧凑工具栏、筛选浮层、三视图、隔离多开与自动守护）：
 * 全部平台特有能力通过 `AIPlatformClientPlugin` 声明式元数据与插槽注入，零硬编码平台名。
 */
export const StandardPlatformWorkbench: React.FC<StandardPlatformWorkbenchProps> = ({
  platform,
  initialSubTab,
  headerExtra,
  aboveGrid,
}) => {
  const cleanPlatform = platform.trim().toLowerCase();
  const env = useAppEnvironment();
  const nav = useOptionalMoteNavigation();
  const plugin = useAIPlatformPlugin(cleanPlatform);
  const snapshot = usePlatformSnapshot(cleanPlatform);
  const overview = useAIStore((s) => s.overview);
  const loading = useAIStore((s) => Boolean(s.loadingPlatforms[cleanPlatform]));
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const {
    filter,
    patchFilter,
    resetFilter,
    selectPreset,
    savePreset,
    deletePreset,
  } = usePlatformTabFilter(cleanPlatform);

  const [subTab, setSubTab] = usePlatformSubTab(cleanPlatform, initialSubTab);
  const hideAutomationTab = Boolean(snapshot?.descriptor.autoSwitchUnsupported);
  const showWakeupTab = Boolean(snapshot?.descriptor.supportsWakeup);
  useEffect(() => {
    if (snapshot && ((hideAutomationTab && subTab === "automation") || (!showWakeupTab && subTab === "wakeup"))) {
      setSubTab("accounts");
    }
  }, [snapshot, hideAutomationTab, showWakeupTab, subTab, setSubTab]);
  const viewMode = useAIStore((s) => s.viewMode);
  const cycleViewMode = useAIStore((s) => s.cycleViewMode);
  const currentFirst = useAIStore((s) => s.currentFirst);
  const setCurrentFirst = useAIStore((s) => s.setCurrentFirst);
  const refreshingAll = useAIStore((s) => s.refreshingAll);
  const reconciling = useAIStore((s) => s.reconciling);
  const batchBusy = useAIStore((s) => s.batchBusy);
  const busyIds = useAIStore((s) => s.busyAccountIds);
  const busySwitchKey = useAIStore((s) => s.busySwitchKey);
  const busyCheckinId = useAIStore((s) => s.busyCheckinId);
  const activeRefreshKey = useAIStore(
    (s) =>
      s.busyRefreshKey ??
      (s.progress?.status === "running" && s.progress.currentKey ? s.progress.currentKey : null),
  );
  const selectedIds = useAIStore((s) => s.selectedIds[cleanPlatform] ?? EMPTY_SELECTED_IDS);
  const toggleSelect = useAIStore((s) => s.toggleSelectAccount);
  const selectAll = useAIStore((s) => s.selectAllAccounts);
  const clearSelection = useAIStore((s) => s.clearSelection);
  const openDialog = useAIStore((s) => s.openDialog);
  const togglePrivacyMode = useAIStore((s) => s.togglePrivacyMode);
  const importLocal = useAIStore((s) => s.importLocal);
  const reconcileAll = useAIStore((s) => s.reconcileAll);
  const switchAccount = useAIStore((s) => s.switchAccount);
  const refreshAccount = useAIStore((s) => s.refreshAccount);
  const refreshAll = useAIStore((s) => s.refreshAll);
  const batchRefresh = useAIStore((s) => s.batchRefresh);
  const batchUpdateTags = useAIStore((s) => s.batchUpdateTags);
  const batchAssignGroup = useAIStore((s) => s.batchAssignGroup);
  const reorderAccounts = useAIStore((s) => s.reorderAccounts);
  const restartClient = useAIStore((s) => s.restartClient);
  const performCheckin = useAIStore((s) => s.performCheckin);
  const upsertTag = useAIStore((s) => s.upsertTag);
  const startOAuth = useAIStore((s) => s.startOAuth);

  useForegroundActiveRefresh(cleanPlatform);

  const [nowMs, setNowMs] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNowMs(Date.now()), 30_000);
    return () => clearInterval(timer);
  }, []);

  // 响应外部导航 relay（subTab: accounts / instances / automation）
  const pendingRelayId =
    nav?.pendingRelay?.targetRoute === cleanPlatform ? nav.pendingRelay.id : null;
  useEffect(() => {
    if (!pendingRelayId || !nav) return;
    const relay = nav.consumeRelay(cleanPlatform);
    const sub = relay?.subTab;
    if (sub === "accounts" || sub === "instances" || sub === "automation" || sub === "wakeup") {
      setSubTab(sub);
    }
  }, [pendingRelayId, nav, cleanPlatform, setSubTab]);

  const usagePlatforms = useMemo<readonly string[]>(
    () => (snapshot && snapshot.descriptor.supportsUsage && subTab === "accounts" ? [cleanPlatform] : []),
    [snapshot, subTab, cleanPlatform],
  );
  const platformUsage = usePlatformUsage(env, usagePlatforms);
  const usageSummaries = platformUsage.summariesByPlatform[cleanPlatform];

  const reload = async () => {
    await loadPlatform(cleanPlatform);
  };

  const accounts = snapshot?.accounts ?? [];
  const groups = snapshot?.groups ?? [];
  const registeredTags = snapshot?.tags ?? [];
  const globalSettings =
    snapshot?.globalSettings ?? overview?.globalSettings ?? DefaultGlobalAISettings;
  const privacy = globalSettings.privacyMode;
  const activeAccountId = snapshot?.activeAccountId ?? "";
  const groupFilters = useMemo(() => effectiveGroupFilters(filter), [filter]);

  const groupNameMap = useMemo(() => {
    const m = new Map<string, string>();
    for (const g of groups) m.set(g.id, g.name);
    return m;
  }, [groups]);

  const proxyNameMap = useMemo(() => {
    const m = new Map<string, string>();
    for (const p of snapshot?.proxyProfiles ?? []) m.set(p.id, p.name);
    return m;
  }, [snapshot?.proxyProfiles]);

  const fpNameMap = useMemo(() => {
    const m = new Map<string, string>();
    for (const f of snapshot?.fingerprintProfiles ?? []) m.set(f.id, f.name);
    return m;
  }, [snapshot?.fingerprintProfiles]);

  const categoryCounts = useMemo(() => {
    const healthCounts: Record<AccountHealth, number> = { healthy: 0, abnormal: 0 };
    const tierCounts: Record<string, number> = {};
    const groupCounts: Record<string, number> = {};
    const tagCounts: Record<string, number> = {};
    for (const t of registeredTags) {
      if (t.platform === cleanPlatform && !(t.name in tagCounts)) {
        tagCounts[t.name] = 0;
      }
    }
    for (const acc of accounts) {
      if (acc.projection.health === "healthy" || acc.projection.health === "abnormal") {
        healthCounts[acc.projection.health] += 1;
      }
      const tk = acc.projection.tierKey;
      if (tk) tierCounts[tk] = (tierCounts[tk] ?? 0) + 1;
      const gk = acc.groupId ? acc.groupId : "__ungrouped__";
      groupCounts[gk] = (groupCounts[gk] ?? 0) + 1;
      for (const tg of acc.tags ?? []) {
        if (tg) tagCounts[tg] = (tagCounts[tg] ?? 0) + 1;
      }
    }
    return { healthCounts, tierCounts, groupCounts, tagCounts };
  }, [accounts, registeredTags, cleanPlatform]);

  const scopedTags = useMemo(() => {
    const ordered: string[] = [];
    const seen = new Set<string>();
    const reg = registeredTags
      .filter((t) => t.platform === cleanPlatform)
      .slice()
      .sort((a, b) => a.order - b.order || a.createdAt - b.createdAt);
    for (const t of reg) {
      const lower = t.name.toLowerCase();
      if (seen.has(lower)) continue;
      seen.add(lower);
      ordered.push(t.name);
    }
    for (const tg of Object.keys(categoryCounts.tagCounts)) {
      const lower = tg.toLowerCase();
      if (seen.has(lower)) continue;
      seen.add(lower);
      ordered.push(tg);
    }
    return ordered;
  }, [registeredTags, cleanPlatform, categoryCounts.tagCounts]);

  const scopedTiers = useMemo(() => Object.keys(categoryCounts.tierCounts), [categoryCounts.tierCounts]);

  const visibleAccounts = useMemo(
    () =>
      filterAccountEnvelopes(accounts, filter, {
        activeAccountId,
        currentFirst,
      }),
    [accounts, filter, activeAccountId, currentFirst],
  );

  const visibleKeys = useMemo(
    () => visibleAccounts.map((a) => `${cleanPlatform}:${a.id}`),
    [visibleAccounts, cleanPlatform],
  );

  const selectedKeySet = useMemo(
    () => new Set(selectedIds.map((id) => `${cleanPlatform}:${id}`)),
    [selectedIds, cleanPlatform],
  );

  const isSelectionMode = selectedIds.length > 0;
  const hasActiveFilter = hasActiveAccountFilter(filter);
  const sortNorm = normalizeSortBy(filter.sortBy);
  const canDragSort =
    subTab === "accounts" && sortNorm === "manual" && visibleAccounts.length > 1;
  const showFilterPopover =
    Boolean(snapshot) && subTab === "accounts" && (accounts.length > 0 || hasActiveFilter);

  const copyText = (text: string, label = "内容") => {
    void env.backend
      .call("host.writeClipboard", { text })
      .then(() => showMoteToast(`已复制${label}`))
      .catch(() => showMoteToast("复制失败"));
  };

  const openExternal = (url: string) => {
    void env.backend.call("host.openExternal", { url }).catch(() => {
      showMoteToast("无法打开外部链接");
    });
  };

  const handleToggleCurrentFirst = (next: boolean) => {
    setCurrentFirst(next);
    persistAICurrentFirst(env.traceManager, next);
  };

  const handleReauth = (accId: string) => {
    openDialog({ kind: "import", platform: cleanPlatform, initialTab: "oauth" });
    void startOAuth(cleanPlatform, {
      mode: "browser",
      reauthAccountId: accId,
      extra: { useBuiltinWindow: false },
    }).catch((err) => {
      showMoteToast(err instanceof Error ? err.message : "启动重新授权失败");
    });
  };

  const handleSwitch = async (id: string) => {
    try {
      const res = await switchAccount({
        platform: cleanPlatform,
        id,
      });
      const baseMsg = res.message || `已切换至 ${res.accountLabel}`;
      showMoteToast(res.restartWarn ? `${baseMsg}（${res.restartWarn}）` : baseMsg);
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "切号失败");
    }
  };

  const handleRefreshOne = async (id: string) => {
    try {
      await refreshAccount(cleanPlatform, id, true);
      if (snapshot?.descriptor.supportsUsage) {
        void platformUsage.refreshPlatform(cleanPlatform, true);
      }
      showMoteToast("配额已刷新");
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "刷新配额失败");
    }
  };

  const handleImportLocal = async () => {
    try {
      await importLocal(cleanPlatform);
      showMoteToast("已从本机客户端导入账号");
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "本机导入失败");
    }
  };

  const handleReconcile = async () => {
    try {
      await reconcileAll();
      await loadPlatform(cleanPlatform);
      showMoteToast("已完成本机登录态校准");
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "校准失败");
    }
  };

  const handleCheckinOne = async (id: string) => {
    try {
      const res = await performCheckin(cleanPlatform, id);
      showMoteToast(res.lastMessage || (res.checkedInToday ? "今日签到已完成" : "签到已提交"));
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "签到失败");
    }
  };

  const handleReorder = (reorderedVisibleIds: string[]) => {
    if (!snapshot) return;
    const allSortedIds = accounts
      .slice()
      .sort((a, b) => a.priority - b.priority)
      .map((a) => a.id);
    if (
      currentFirst &&
      activeAccountId &&
      reorderedVisibleIds.includes(activeAccountId) &&
      reorderedVisibleIds[0] !== activeAccountId
    ) {
      handleToggleCurrentFirst(false);
      showMoteToast("已取消当前号置顶以应用手动排序");
    }
    void reorderAccounts(cleanPlatform, mergeVisibleReorder(allSortedIds, reorderedVisibleIds));
  };

  const activeUsageKey = useMemo(() => {
    if (!snapshot || !activeAccountId) return "all";
    const active = snapshot.accounts.find((a) => a.id === activeAccountId);
    const candidate = active?.identity || active?.projection.title || active?.id || "all";
    return candidate.trim().toLowerCase() || "all";
  }, [snapshot, activeAccountId]);

  const buildRowCtx = (acc: (typeof visibleAccounts)[number]) => ({
    isActive: activeAccountId === acc.id,
    privacyMode: privacy,
    nowMs,
    groupName: acc.groupId ? groupNameMap.get(acc.groupId) : undefined,
    refreshing: activeRefreshKey === `${cleanPlatform}:${acc.id}`,
    onOpenExternal: openExternal,
    onCopyText: copyText,
    onReauth: handleReauth,
    onRefresh: (id: string) => void handleRefreshOne(id),
  });

  const compactItems = useMemo<CompactAccountItem[]>(() => {
    if (viewMode !== "compact") return [];
    return visibleAccounts.map((acc) => {
      const ctx = buildRowCtx(acc);
      return plugin?.toCompactItem ? plugin.toCompactItem(acc, ctx) : defaultToCompactItem(acc, ctx);
    });
  }, [viewMode, visibleAccounts, activeAccountId, privacy, nowMs, groupNameMap, activeRefreshKey, cleanPlatform, plugin]);

  const tableRows = useMemo<UnifiedTableRow[]>(() => {
    if (viewMode !== "list") return [];
    return visibleAccounts.map((acc) => {
      const ctx = buildRowCtx(acc);
      return plugin?.toTableRow ? plugin.toTableRow(acc, ctx) : defaultToTableRow(acc, ctx);
    });
  }, [viewMode, visibleAccounts, activeAccountId, privacy, nowMs, groupNameMap, activeRefreshKey, cleanPlatform, plugin]);

  const toolbarCtx = snapshot
    ? {
        snapshot,
        visibleAccounts,
        partitionKey: filter.partitionKey || "all",
        onChangePartitionKey: (key: string) =>
          patchFilter({ partitionKey: key === "all" ? "" : key }),
        refresh: reload,
      }
    : null;

  const floatingExtraNode =
    toolbarCtx && plugin?.renderFloatingExtra ? plugin.renderFloatingExtra(toolbarCtx) : null;

  const client = snapshot?.client;
  const canRestartClient = Boolean(client && (client.clientExeExists || client.installKind === "msix"));
  const recommendedId = snapshot?.summary.recommended?.id;
  const recycledCount = overview?.recycledCount ?? 0;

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
          onToggleViewMode={() => persistAIViewMode(env.traceManager, cycleViewMode())}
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
              .then(() => showMoteToast("已重启客户端"))
              .catch((e) => showMoteToast(e instanceof Error ? e.message : "重启客户端失败"))
          }
          onOpenPlatformUsage={
            snapshot?.descriptor.supportsUsage !== false
              ? () => {
                  const lastAcc = env.traceManager.get(usageLastAccountTraceKey(cleanPlatform)) || activeUsageKey;
                  void openPlatformUsageWindow(env, cleanPlatform, lastAcc);
                }
              : undefined
          }
          onOpenUsageRecovery={
            snapshot?.descriptor.supportsUsage !== false
              ? () => openDialog({ kind: "usage_recovery", scope: cleanPlatform })
              : undefined
          }
          refreshStrategyBadge={snapshot ? QuotaRefreshModeBadges[resolvePlatformRefreshStrategy(globalSettings, snapshot.descriptor).strategy.mode] : undefined}
          onOpenRefreshStrategy={() => openDialog({ kind: "refresh_strategy", scope: cleanPlatform })}
          onOpenSettings={() => openDialog({ kind: "settings", platform: cleanPlatform })}
        />

        {subTab === "accounts" && (
          <BatchActionBar
            selectedCount={selectedIds.length}
            totalVisibleCount={visibleAccounts.length}
            singlePlatform={cleanPlatform}
            groups={groups}
            availableTags={scopedTags}
            busy={batchBusy}
            onSelectAllVisible={() => selectAll(cleanPlatform, visibleAccounts.map((a) => a.id))}
            onInvertSelection={() => {
              const selectedSet = new Set(selectedIds);
              const inverted = visibleAccounts.filter((a) => !selectedSet.has(a.id)).map((a) => a.id);
              if (inverted.length === 0) clearSelection(cleanPlatform);
              else selectAll(cleanPlatform, inverted);
            }}
            onClearSelection={() => clearSelection(cleanPlatform)}
            onBatchRefresh={() => void batchRefresh(cleanPlatform, selectedIds, true)}
            onBatchUpdateTags={(mode, tags) => void batchUpdateTags(cleanPlatform, selectedIds, tags, mode)}
            onCreateTag={async (name) => { await upsertTag(cleanPlatform, name); return name; }}
            onOpenTagManager={() => openDialog({ kind: "group_tags", platform: cleanPlatform, initialTab: "tags" })}
            onBatchAssignGroup={(gid) => void batchAssignGroup(cleanPlatform, selectedIds, gid)}
            onBatchExport={() => openDialog({ kind: "export", initialTab: "export", platform: cleanPlatform, accountIds: selectedIds })}
            onBatchDelete={() => {
              if (selectedIds.length === 0) return;
              openDialog({ kind: "delete_confirm", platform: cleanPlatform, ids: selectedIds, label: `${selectedIds.length} 个已勾选账号` });
            }}
          />
        )}
      </div>

      <div className="flex flex-1 min-h-0 flex-col gap-3 overflow-y-auto px-4 pb-4 pt-2.5">
        {aboveGrid}
        {(loading && !snapshot) || !snapshot ? (
          <AIHubLoadingSkeleton />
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
        ) : visibleAccounts.length === 0 ? (
          <AIEmptyState
            singlePlatform={cleanPlatform}
            defaultPlatform={cleanPlatform}
            hasActiveFilter={hasActiveFilter}
            onResetFilters={resetFilter}
            onOpenImportFile={(p) => openDialog({ kind: "import", platform: p, initialTab: "file" })}
            onOpenImportOAuth={(p) =>
              openDialog({ kind: "import", platform: p, initialTab: "oauth" })
            }
            onImportLocal={() => void handleImportLocal()}
          />
        ) : viewMode === "list" ? (
          <CompactAccountTable
            singlePlatform={cleanPlatform}
            canDragSort={canDragSort}
            rows={tableRows}
            selectedKeys={selectedKeySet}
            busyRefreshKey={activeRefreshKey}
            busySwitchKey={busySwitchKey}
            busyCheckinId={busyCheckinId}
            onReorder={(_p, orderedIds) => handleReorder(orderedIds)}
            onToggleSelect={(p, id) => toggleSelect(p, id)}
            onToggleSelectAll={() =>
              visibleKeys.every((key) => selectedKeySet.has(key))
                ? clearSelection(cleanPlatform)
                : selectAll(
                    cleanPlatform,
                    visibleAccounts.map((a) => a.id),
                  )
            }
            onCopyIdentity={(id) => copyText(id, "账号标识")}
            onOpenDetail={(p, id) =>
              openDialog({ kind: "detail", platform: p, accountId: id, section: "all" })
            }
            onSwitch={(_p, id) => void handleSwitch(id)}
            onOpenLaunchOptions={(p, id, label) =>
              openDialog({ kind: "launch", platform: p, accountId: id, accountLabel: label })
            }
            onExport={(p, id, label) =>
              openDialog({
                kind: "export",
                initialTab: "export",
                platform: p,
                accountIds: [id],
                singleAccountLabel: label,
              })
            }
            onEdit={(p, id) => openDialog({ kind: "meta", platform: p, accountId: id })}
            onRefresh={(_p, id) => void handleRefreshOne(id)}
            onCheckin={
              snapshot.descriptor.supportsCheckin
                ? (_p, id) => void handleCheckinOne(id)
                : undefined
            }
            onDelete={(p, id, label) =>
              openDialog({ kind: "delete_confirm", platform: p, ids: [id], label })
            }
          />
        ) : viewMode === "compact" ? (
          <CompactAccountGrid
            singlePlatform={cleanPlatform}
            canDragSort={canDragSort}
            selectionMode={isSelectionMode}
            items={compactItems}
            selectedKeys={selectedKeySet}
            busyRefreshKey={activeRefreshKey}
            busySwitchKey={busySwitchKey}
            busyCheckinId={busyCheckinId}
            onReorder={(_p, orderedIds) => handleReorder(orderedIds)}
            onToggleSelect={(p, id) => toggleSelect(p, id)}
            onCopyIdentity={(id) => copyText(id, "账号标识")}
            onOpenDetail={(p, id) =>
              openDialog({ kind: "detail", platform: p, accountId: id, section: "all" })
            }
            onSwitch={(_p, id) => void handleSwitch(id)}
            onOpenLaunchOptions={(p, id, label) =>
              openDialog({ kind: "launch", platform: p, accountId: id, accountLabel: label })
            }
            onRefresh={(_p, id) => void handleRefreshOne(id)}
            onCheckin={
              snapshot.descriptor.supportsCheckin
                ? (_p, id) => void handleCheckinOne(id)
                : undefined
            }
            onExport={(p, id, label) =>
              openDialog({
                kind: "export",
                initialTab: "export",
                platform: p,
                accountIds: [id],
                singleAccountLabel: label,
              })
            }
          />
        ) : (
          <SortableAccountGrid
            items={visibleAccounts}
            canDragSort={canDragSort}
            selectionMode={isSelectionMode}
            onToggleSelect={(id) => toggleSelect(cleanPlatform, id)}
            onReorder={handleReorder}
            renderCard={(acc, sortable) => {
              const key = `${cleanPlatform}:${acc.id}`;
              const px = snapshot.accountProxies[acc.id];
              const proxyLabel =
                px?.mode === "profile" && px.profileId
                  ? proxyNameMap.get(px.profileId)
                  : px?.mode === "direct"
                    ? "直连"
                    : undefined;
              const fpId = snapshot.accountFingerprints[acc.id];
              const fingerprintLabel = fpId ? fpNameMap.get(fpId) : undefined;
              const usageSummary =
                usageSummaries?.[acc.id] ??
                usageSummaries?.[acc.identity] ??
                usageSummaries?.[acc.identity.toLowerCase()];

              const ctx = {
                account: acc,
                descriptor: snapshot.descriptor,
                isActive: activeAccountId === acc.id,
                isRecommended: recommendedId === acc.id,
                isSelected: selectedKeySet.has(key),
                isBusy: Boolean(busyIds[acc.id]),
                busyRefresh: activeRefreshKey === key,
                busySwitch: busySwitchKey === key,
                busyCheckin: busyCheckinId === key || busyCheckinId === acc.id,
                sortable,
                nowMs,
                privacyMode: privacy,
                groupName: acc.groupId ? groupNameMap.get(acc.groupId) : undefined,
                proxyLabel,
                fingerprintLabel,
                usageSummary,
                usageCurrency: platformUsage.currency,
                usageFxRate: platformUsage.fxRate,
                onToggleSelect: () => toggleSelect(cleanPlatform, acc.id),
                onCopyIdentity: (identity: string) => copyText(identity, "账号标识"),
                onSwitch: () => void handleSwitch(acc.id),
                onRefresh: () => void handleRefreshOne(acc.id),
                onReauth: () => handleReauth(acc.id),
                onDelete: (label?: string) =>
                  openDialog({
                    kind: "delete_confirm",
                    platform: cleanPlatform,
                    ids: [acc.id],
                    label: label || acc.projection.title || acc.identity || acc.id,
                  }),
                onOpenDetail: (section: "all" | "models" = "all") =>
                  openDialog({
                    kind: "detail",
                    platform: cleanPlatform,
                    accountId: acc.id,
                    section,
                  }),
                onOpenMeta: () =>
                  openDialog({ kind: "meta", platform: cleanPlatform, accountId: acc.id }),
                onOpenLaunch: (label?: string) =>
                  openDialog({
                    kind: "launch",
                    platform: cleanPlatform,
                    accountId: acc.id,
                    accountLabel: label || acc.projection.title || acc.identity || acc.id,
                  }),
                onExport: (label: string) =>
                  openDialog({
                    kind: "export",
                    initialTab: "export",
                    platform: cleanPlatform,
                    accountIds: [acc.id],
                    singleAccountLabel: label,
                  }),
                onOpenUsage: snapshot.descriptor.supportsUsage
                  ? (accountKey?: string) =>
                      void openPlatformUsageWindow(env, cleanPlatform, accountKey || acc.identity || acc.id)
                  : undefined,
                onCheckin: snapshot.descriptor.supportsCheckin
                  ? () => void handleCheckinOne(acc.id)
                  : undefined,
                onOpenExternal: openExternal,
                onCopyText: copyText,
              };

              if (plugin?.renderAccountCard) {
                return plugin.renderAccountCard(ctx);
              }
              return (
                <div key={acc.id} className="rounded-[14px] p-3 text-xs" style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}>
                  {acc.projection.title || acc.identity || acc.id}
                </div>
              );
            }}
          />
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
