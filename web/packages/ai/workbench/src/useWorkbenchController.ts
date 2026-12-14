import { useEffect, useMemo, useState } from "react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import { showMoteToast } from "@mote/core-design-system";
import { useOptionalMoteNavigation } from "@mote/core-navigation";
import {
  DefaultGlobalAISettings,
  effectiveGroupFilters,
  filterAccountEnvelopes,
  hasActiveAccountFilter,
  normalizeSortBy,
  persistAICurrentFirst,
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
import { usePlatformUsage } from "@mote/ai-usage";
import {
  defaultToCompactItem,
  defaultToTableRow,
  mergeVisibleReorder,
} from "./workbenchHelpers";

const EMPTY_SELECTED_IDS: readonly string[] = [];

export function useWorkbenchController(
  platform: string,
  initialSubTab?: PlatformSubTab,
) {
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
    if (
      snapshot &&
      ((hideAutomationTab && subTab === "automation") || (!showWakeupTab && subTab === "wakeup"))
    ) {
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
      const res = await switchAccount({ platform: cleanPlatform, id });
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

  const client = snapshot?.client;
  const canRestartClient = Boolean(client && (client.clientExeExists || client.installKind === "msix"));

  return {
    cleanPlatform,
    env,
    plugin,
    snapshot,
    overview,
    loading,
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
    busyIds,
    busySwitchKey,
    busyCheckinId,
    activeRefreshKey,
    selectedIds,
    toggleSelect,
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
    nowMs,
    platformUsage,
    usageSummaries,
    accounts,
    groups,
    globalSettings,
    privacy,
    activeAccountId,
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
    isSelectionMode,
    hasActiveFilter,
    canDragSort,
    showFilterPopover,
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
    activeUsageKey,
    compactItems,
    tableRows,
    toolbarCtx,
    canRestartClient,
    recommendedId: snapshot?.summary.recommended?.id,
    recycledCount: overview?.recycledCount ?? 0,
  };
}

export type WorkbenchController = ReturnType<typeof useWorkbenchController>;
