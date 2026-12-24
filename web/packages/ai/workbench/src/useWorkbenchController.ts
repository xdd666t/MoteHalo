import { useEffect, useMemo, useState } from "react";
import { useAppEnvironment, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t } from "@motehalo/core-i18n";
import { useOptionalMoteHaloNavigation } from "@motehalo/core-navigation";
import {
  DefaultGlobalAISettings,
  effectiveGroupFilters,
  filterAccountEnvelopes,
  hasActiveAccountFilter,
  normalizeSortBy,
  useAIPlatformPlugin,
  useAIStore,
  useAIStoreApi,
  useForegroundActiveRefresh,
  usePlatformCurrentFirst,
  usePlatformSnapshot,
  usePlatformSubTab,
  usePlatformTabFilter,
  usePlatformViewMode,
  type PublicAccountEnvelope,
  type AccountHealth,
  type AccountTabFilterState,
  type CompactAccountItem,
  type PlatformSnapshot,
  type PlatformSubTab,
  type UnifiedTableRow,
} from "@motehalo/ai-sdk";
import { usePlatformUsage, type PlatformUsageController } from "@motehalo/ai-usage";
import {
  defaultToCompactItem,
  defaultToTableRow,
  mergeVisibleReorder,
} from "./workbenchHelpers";

const EMPTY_SELECTED_IDS: readonly string[] = [];

function useWorkbenchStoreBindings(cleanPlatform: string) {
  const storeApi = useAIStoreApi();
  return {
    switchSessionMinimized: () => Boolean(storeApi.getState().switchSession?.minimized),
    overview: useAIStore((s) => s.overview),
    loading: useAIStore((s) => Boolean(s.loadingPlatforms[cleanPlatform])),
    loadError: useAIStore((s) => s.platformErrors[cleanPlatform] ?? null),
    loadPlatform: useAIStore((s) => s.loadPlatform),
    refreshingAll: useAIStore((s) => s.refreshingAll),
    reconciling: useAIStore((s) => s.reconciling),
    batchBusy: useAIStore((s) => s.batchBusy),
    busyIds: useAIStore((s) => s.busyAccountIds),
    busySwitchKey: useAIStore((s) => s.busySwitchKey),
    busyCheckinId: useAIStore((s) => s.busyCheckinId),
    activeRefreshKey: useAIStore(
      (s) =>
        s.busyRefreshKey ??
        (s.progress?.status === "running" && s.progress.currentKey ? s.progress.currentKey : null),
    ),
    selectedIds: useAIStore((s) => s.selectedIds[cleanPlatform] ?? EMPTY_SELECTED_IDS),
    toggleSelect: useAIStore((s) => s.toggleSelectAccount),
    selectAll: useAIStore((s) => s.selectAllAccounts),
    clearSelection: useAIStore((s) => s.clearSelection),
    openDialog: useAIStore((s) => s.openDialog),
    togglePrivacyMode: useAIStore((s) => s.togglePrivacyMode),
    importLocal: useAIStore((s) => s.importLocal),
    reconcileAll: useAIStore((s) => s.reconcileAll),
    switchAccount: useAIStore((s) => s.switchAccount),
    refreshAccount: useAIStore((s) => s.refreshAccount),
    refreshAll: useAIStore((s) => s.refreshAll),
    batchRefresh: useAIStore((s) => s.batchRefresh),
    batchUpdateTags: useAIStore((s) => s.batchUpdateTags),
    batchAssignGroup: useAIStore((s) => s.batchAssignGroup),
    reorderAccounts: useAIStore((s) => s.reorderAccounts),
    restartClient: useAIStore((s) => s.restartClient),
    performCheckin: useAIStore((s) => s.performCheckin),
    upsertTag: useAIStore((s) => s.upsertTag),
    startOAuth: useAIStore((s) => s.startOAuth),
  };
}

function useWorkbenchCatalogModel(args: {
  readonly snapshot: PlatformSnapshot | null;
  readonly cleanPlatform: string;
  readonly filter: AccountTabFilterState;
  readonly activeAccountId: string;
  readonly currentFirst: boolean;
  readonly selectedIds: readonly string[];
}) {
  const { snapshot, cleanPlatform, filter, activeAccountId, currentFirst, selectedIds } = args;
  const accounts = snapshot?.accounts ?? [];
  const groups = snapshot?.groups ?? [];
  const registeredTags = snapshot?.tags ?? [];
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
      if (t.platform === cleanPlatform && !(t.name in tagCounts)) tagCounts[t.name] = 0;
    }
    for (const acc of accounts) {
      if (acc.projection.health === "healthy" || acc.projection.health === "abnormal") {
        healthCounts[acc.projection.health] += 1;
      }
      const tk = acc.projection.tierKey.trim().toUpperCase();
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
    () => filterAccountEnvelopes(accounts, filter, { activeAccountId, currentFirst }),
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
  const activeUsageKey = useMemo(() => {
    if (!snapshot || !activeAccountId) return "all";
    const active = snapshot.accounts.find((a) => a.id === activeAccountId);
    const candidate = active?.identity || active?.projection.title || active?.id || "all";
    return candidate.trim().toLowerCase() || "all";
  }, [snapshot, activeAccountId]);

  return {
    accounts,
    groups,
    groupFilters,
    groupNameMap,
    proxyNameMap,
    fpNameMap,
    categoryCounts,
    scopedTags,
    scopedTiers,
    visibleAccounts,
    visibleKeys,
    selectedKeySet,
    activeUsageKey,
  };
}

function buildWorkbenchActions(args: {
  readonly env: AppEnvironment;
  readonly cleanPlatform: string;
  readonly snapshot: PlatformSnapshot | null;
  readonly accounts: readonly PublicAccountEnvelope[];
  readonly activeAccountId: string;
  readonly currentFirst: boolean;
  readonly setCurrentFirst: (enabled: boolean) => void;
  readonly platformUsage: PlatformUsageController;
  readonly store: ReturnType<typeof useWorkbenchStoreBindings>;
}) {
  const { env, cleanPlatform, snapshot, accounts, activeAccountId, currentFirst, setCurrentFirst, platformUsage, store } = args;

  const copyText = (text: string, label = t("aiWorkbench:common.content")) => {
    void env.backend
      .call("host.writeClipboard", { text })
      .then(() => showMoteHaloToast(t("aiWorkbench:common.copiedLabel", { label })))
      .catch(() => showMoteHaloToast(t("aiWorkbench:common.copyFailed")));
  };
  const openExternal = (url: string) => {
    void env.backend.call("host.openExternal", { url }).catch(() => {
      showMoteHaloToast(t("aiWorkbench:common.openExternalFailed"));
    });
  };
  const handleToggleCurrentFirst = (next: boolean) => {
    setCurrentFirst(next);
  };
  const handleReauth = (accId: string) => {
    store.openDialog({ kind: "import", platform: cleanPlatform, initialTab: "oauth" });
    void store
      .startOAuth(cleanPlatform, {
        mode: "browser",
        reauthAccountId: accId,
        extra: { useBuiltinWindow: false },
      })
      .catch((err) => {
        showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:common.reauthFailed"));
      });
  };
  const handleSwitch = async (id: string) => {
    try {
      const res = await store.switchAccount({ platform: cleanPlatform, id });
      // 若切号弹窗已转入后台，则在完成时补一条轻量 Toast 回执；弹窗展开时由弹窗自身清晰呈现结果。
      if (store.switchSessionMinimized()) {
        const baseMsg = res.message || t("aiWorkbench:common.switchedTo", { label: res.accountLabel });
        const text = res.restartWarn
          ? `${baseMsg}${t("aiWorkbench:common.detailParen", { text: res.restartWarn })}`
          : baseMsg;
        showMoteHaloToast(text);
      }
    } catch (err) {
      if (store.switchSessionMinimized()) {
        showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:common.switchFailed"));
      }
    }
  };
  const handleRefreshOne = async (id: string) => {
    try {
      await store.refreshAccount(cleanPlatform, id, true);
      if (snapshot?.descriptor.supportsUsage) {
        void platformUsage.refreshPlatform(cleanPlatform, true);
      }
      showMoteHaloToast(t("aiWorkbench:common.quotaRefreshed"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:common.refreshQuotaFailed"));
    }
  };
  const handleImportLocal = async () => {
    try {
      await store.importLocal(cleanPlatform);
      showMoteHaloToast(t("aiWorkbench:common.importedLocal"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:common.importLocalFailed"));
    }
  };
  const handleReconcile = async () => {
    try {
      await store.reconcileAll();
      await store.loadPlatform(cleanPlatform);
      showMoteHaloToast(t("aiWorkbench:common.reconcileDone"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:common.reconcileFailed"));
    }
  };
  const handleCheckinOne = async (id: string) => {
    try {
      const res = await store.performCheckin(cleanPlatform, id);
      showMoteHaloToast(res.lastMessage || (res.checkedInToday ? t("aiWorkbench:common.checkinDone") : t("aiWorkbench:common.checkinSubmitted")));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:common.checkinFailed"));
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
      showMoteHaloToast(t("aiWorkbench:common.disabledCurrentFirstForSort"));
    }
    void store.reorderAccounts(cleanPlatform, mergeVisibleReorder(allSortedIds, reorderedVisibleIds));
  };

  return {
    copyText,
    openExternal,
    handleToggleCurrentFirst,
    handleReauth,
    handleSwitch,
    handleRefreshOne,
    handleImportLocal,
    handleReconcile,
    handleCheckinOne,
    handleReorder,
  };
}

function useWorkbenchViewItems(args: {
  readonly viewMode: string;
  readonly cleanPlatform: string;
  readonly visibleAccounts: readonly PublicAccountEnvelope[];
  readonly activeAccountId: string;
  readonly privacy: boolean;
  readonly nowMs: number;
  readonly groupNameMap: ReadonlyMap<string, string>;
  readonly activeRefreshKey: string | null;
  readonly plugin: ReturnType<
    typeof useAIPlatformPlugin<Record<string, unknown>, Record<string, unknown>, Record<string, unknown>>
  >;
  readonly actions: ReturnType<typeof buildWorkbenchActions>;
}) {
  const {
    viewMode, cleanPlatform, visibleAccounts, activeAccountId,
    privacy, nowMs, groupNameMap, activeRefreshKey, plugin, actions,
  } = args;
  const buildRowCtx = (acc: PublicAccountEnvelope) => ({
    isActive: activeAccountId === acc.id,
    privacyMode: privacy,
    nowMs,
    groupName: acc.groupId ? groupNameMap.get(acc.groupId) : undefined,
    refreshing: activeRefreshKey === `${cleanPlatform}:${acc.id}`,
    onOpenExternal: actions.openExternal,
    onCopyText: actions.copyText,
    onReauth: actions.handleReauth,
    onRefresh: (id: string) => void actions.handleRefreshOne(id),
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
  return { compactItems, tableRows };
}

export function useWorkbenchController(
  platform: string,
  initialSubTab?: PlatformSubTab,
) {
  const cleanPlatform = platform.trim().toLowerCase();
  const env = useAppEnvironment();
  const nav = useOptionalMoteHaloNavigation();
  const plugin = useAIPlatformPlugin(cleanPlatform);
  const snapshot = usePlatformSnapshot(cleanPlatform);
  const store = useWorkbenchStoreBindings(cleanPlatform);
  const { viewMode, cycleViewMode } = usePlatformViewMode(cleanPlatform);
  const [currentFirst, setCurrentFirst] = usePlatformCurrentFirst(cleanPlatform);
  const filterState = usePlatformTabFilter(cleanPlatform);

  const [subTab, setSubTab] = usePlatformSubTab(cleanPlatform, initialSubTab);
  const hideAutomationTab = Boolean(snapshot?.descriptor.autoSwitchUnsupported);
  const showWakeupTab = Boolean(snapshot?.descriptor.supportsWakeup);
  useEffect(() => {
    if (
      snapshot &&
      ((hideAutomationTab && subTab === "automation") || (!showWakeupTab && subTab === "wakeup"))
    ) {
      setSubTab("accounts");
    }
  }, [snapshot, hideAutomationTab, showWakeupTab, subTab, setSubTab]);

  useForegroundActiveRefresh(cleanPlatform);

  const [nowMs, setNowMs] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNowMs(Date.now()), 30_000);
    return () => clearInterval(timer);
  }, []);

  const pendingRelayId = nav?.pendingRelay?.targetRoute === cleanPlatform ? nav.pendingRelay.id : null;
  useEffect(() => {
    if (!pendingRelayId || !nav) return;
    const sub = nav.consumeRelay(cleanPlatform)?.subTab;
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

  const globalSettings = snapshot?.globalSettings ?? store.overview?.globalSettings ?? DefaultGlobalAISettings;
  const privacy = globalSettings.privacyMode;
  const activeAccountId = snapshot?.activeAccountId ?? "";

  const catalog = useWorkbenchCatalogModel({
    snapshot,
    cleanPlatform,
    filter: filterState.filter,
    activeAccountId,
    currentFirst,
    selectedIds: store.selectedIds,
  });

  const actions = buildWorkbenchActions({
    env,
    cleanPlatform,
    snapshot,
    accounts: catalog.accounts,
    activeAccountId,
    currentFirst,
    setCurrentFirst,
    platformUsage,
    store,
  });

  const { compactItems, tableRows } = useWorkbenchViewItems({
    viewMode,
    cleanPlatform,
    visibleAccounts: catalog.visibleAccounts,
    activeAccountId,
    privacy,
    nowMs,
    groupNameMap: catalog.groupNameMap,
    activeRefreshKey: store.activeRefreshKey,
    plugin,
    actions,
  });

  const hasActiveFilter = hasActiveAccountFilter(filterState.filter);
  const canDragSort =
    subTab === "accounts" && normalizeSortBy(filterState.filter.sortBy) === "manual" && catalog.visibleAccounts.length > 1;
  const showFilterPopover = Boolean(snapshot) && subTab === "accounts" && (catalog.accounts.length > 0 || hasActiveFilter);
  const toolbarCtx = snapshot
    ? {
        snapshot,
        visibleAccounts: catalog.visibleAccounts,
        partitionKey: filterState.filter.partitionKey || "all",
        onChangePartitionKey: (key: string) =>
          filterState.patchFilter({ partitionKey: key === "all" ? "" : key }),
        refresh: async () => { await store.loadPlatform(cleanPlatform); },
      }
    : null;
  const client = snapshot?.client;

  return {
    cleanPlatform,
    env,
    plugin,
    snapshot,
    ...store,
    viewMode,
    cycleViewMode,
    currentFirst,
    setCurrentFirst,
    ...filterState,
    subTab,
    setSubTab,
    hideAutomationTab,
    showWakeupTab,
    nowMs,
    platformUsage,
    usageSummaries,
    globalSettings,
    privacy,
    activeAccountId,
    ...catalog,
    isSelectionMode: store.selectedIds.length > 0,
    hasActiveFilter,
    canDragSort,
    showFilterPopover,
    ...actions,
    compactItems,
    tableRows,
    toolbarCtx,
    canRestartClient: Boolean(client && (client.clientExeExists || client.installKind === "msix")),
    recommendedId: snapshot?.summary.recommended?.id,
    recycledCount: store.overview?.recycledCount ?? 0,
  };
}

export type WorkbenchController = ReturnType<typeof useWorkbenchController>;
