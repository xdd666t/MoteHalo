import React, { useEffect, useMemo, useState } from "react";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloConfirmDialog, showMoteHaloToast } from "@motehalo/core-design-system";
import { useOptionalMoteHaloNavigation } from "@motehalo/core-navigation";
import {
  AITraceKeys,
  DefaultGlobalAISettings,
  getAllAIPlatformPlugins,
  resolvePlatformQuickView,
  useAIStore,
  useAIStoreApi,
  useForegroundActiveRefresh,
  useOverviewSnapshot,
} from "@motehalo/ai-sdk";
import {
  AIEmptyState,
  AIHubLoadingSkeleton,
  AIStoreBoundary,
  CompactAccountTable,
  resolveOverviewRefreshBadge,
} from "@motehalo/ai-workbench";
import { AIOverviewToolbar } from "./AIOverviewToolbar";
import { DashboardOverviewSection } from "./DashboardOverviewSection";
import { buildOverviewSearchRows } from "./overviewSearchRows";

const EMPTY_SELECTED_KEYS = new Set<string>();

const AIOverviewPageContent: React.FC = () => {
  const env = useAppEnvironment();
  const nav = useOptionalMoteHaloNavigation();
  const aiStoreApi = useAIStoreApi();
  const overview = useOverviewSnapshot();
  const loadingOverview = useAIStore((s) => s.loadingOverview);
  const platformsMap = useAIStore((s) => s.platforms);
  const refreshingAll = useAIStore((s) => s.refreshingAll);
  const reconciling = useAIStore((s) => s.reconciling);
  const batchBusy = useAIStore((s) => s.batchBusy);
  const currentFirstByPlatform = useAIStore((s) => s.currentFirstByPlatform);
  const tabFilters = useAIStore((s) => s.tabFilters);
  const busySwitchKey = useAIStore((s) => s.busySwitchKey);
  const busyCheckinId = useAIStore((s) => s.busyCheckinId);
  const importingPlatform = useAIStore((s) => s.importingPlatform);
  const activeRefreshKey = useAIStore(
    (s) =>
      s.busyRefreshKey ??
      (s.progress?.status === "running" && s.progress.currentKey ? s.progress.currentKey : null),
  );
  const loadOverview = useAIStore((s) => s.loadOverview);
  const togglePrivacyMode = useAIStore((s) => s.togglePrivacyMode);
  const refreshAll = useAIStore((s) => s.refreshAll);
  const refreshAccount = useAIStore((s) => s.refreshAccount);
  const importLocal = useAIStore((s) => s.importLocal);
  const importAllLocal = useAIStore((s) => s.importAllLocal);
  const reconcileAll = useAIStore((s) => s.reconcileAll);
  const switchAccount = useAIStore((s) => s.switchAccount);
  const restartClient = useAIStore((s) => s.restartClient);
  const performCheckin = useAIStore((s) => s.performCheckin);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);
  const openDialog = useAIStore((s) => s.openDialog);

  const [searchQuery, setSearchQuery] = useTraceString(AITraceKeys.aiOverviewSearchQuery);
  const [nowMs, setNowMs] = useState(() => Date.now());
  // @ephemeral-state: 重启客户端二次确认瞬态弹窗状态，不持久化
  const [restartConfirmPlatform, setRestartConfirmPlatform] = useState<string | null>(null);

  useEffect(() => {
    if (!overview && !loadingOverview) {
      void loadOverview();
    }
  }, [overview, loadingOverview, loadOverview]);

  useForegroundActiveRefresh("all");

  useEffect(() => {
    const timer = setInterval(() => setNowMs(Date.now()), 30_000);
    return () => clearInterval(timer);
  }, []);

  const globalSettings = overview?.globalSettings ?? DefaultGlobalAISettings;
  const privacy = globalSettings.privacyMode;
  const defaultPlatform =
    overview?.catalog?.[0]?.id ?? getAllAIPlatformPlugins()[0]?.id ?? "";

  const groupNameById = useMemo(() => {
    const map = new Map<string, string>();
    for (const card of overview?.platforms ?? []) {
      for (const g of card.groups ?? []) {
        map.set(g.id, g.name);
      }
    }
    for (const snap of Object.values(platformsMap)) {
      for (const g of snap.groups ?? []) {
        map.set(g.id, g.name);
      }
    }
    return map;
  }, [overview?.platforms, platformsMap]);

  const isSearching = Boolean(searchQuery.trim());

  const searchRows = useMemo(() => {
    if (!overview || !isSearching) return [];
    return buildOverviewSearchRows(overview, searchQuery, groupNameById, privacy, currentFirstByPlatform);
  }, [overview, isSearching, searchQuery, groupNameById, privacy, currentFirstByPlatform]);

  const navigateToPlatform = (platform: string) => {
    nav?.navigate(platform);
  };

  const copyText = (text: string, label = "内容") => {
    void env.backend
      .call("host.writeClipboard", { text })
      .then(() => showMoteHaloToast(`已复制${label}`))
      .catch(() => showMoteHaloToast("复制失败"));
  };

  const handleSwitch = async (platform: string, id: string) => {
    try {
      const res = await switchAccount({
        platform,
        id,
      });
      if (aiStoreApi.getState().switchSession?.minimized) {
        showMoteHaloToast(res.message || `已切换至 ${res.accountLabel}`);
      }
    } catch (err) {
      if (aiStoreApi.getState().switchSession?.minimized) {
        showMoteHaloToast(err instanceof Error ? err.message : "切号失败");
      }
    }
  };

  const handleImportLocal = async (platform: string) => {
    try {
      await importLocal(platform);
      await loadOverview();
      showMoteHaloToast("已从本机客户端导入账号");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "本机导入失败");
    }
  };

  const handleImportAllLocal = async () => {
    try {
      const res = await importAllLocal();
      showMoteHaloToast(
        res.importedCount > 0
          ? `已一键导入 ${res.importedCount} 个本机账号`
          : "未检测到新的本机账号",
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "一键导入失败");
    }
  };

  const handleCheckinAll = async (platform: string) => {
    try {
      const log = await performCheckinAll(platform, "manual");
      showMoteHaloToast(
        `批量签到完成：新签 ${log.successCount} · 已签 ${log.alreadyCheckedCount} · 失败 ${log.failedCount}`,
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "批量签到失败");
    }
  };

  const handleCheckinOne = async (platform: string, id: string) => {
    try {
      const res = await performCheckin(platform, id);
      showMoteHaloToast(res.lastMessage || (res.checkedInToday ? "今日签到已完成" : "签到已提交"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "签到失败");
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden" data-testid="ai-overview-page">
      <div className="flex shrink-0 flex-col gap-2.5 px-4 pt-3.5 pb-2">
        <AIOverviewToolbar
          overview={overview}
          privacyMode={privacy}
          refreshingAll={refreshingAll}
          reconciling={reconciling}
          batchBusy={batchBusy}
          searchQuery={searchQuery}
          refreshStrategyBadge={resolveOverviewRefreshBadge(globalSettings, overview?.catalog ?? [])}
          onSearchChange={setSearchQuery}
          onTogglePrivacy={() => void togglePrivacyMode()}
          onRefreshAll={() => {
            if (!overview) {
              void refreshAll("all");
              return;
            }
            const views = overview.platforms.map((card) =>
              resolvePlatformQuickView(card, {
                tabFilter: tabFilters[card.descriptor.id],
                currentFirst: currentFirstByPlatform[card.descriptor.id] ?? true,
                privacyMode: privacy,
              }),
            );
            const anyScoped = views.some((v) => v.filterScoped);
            const aggregatedKeys = anyScoped ? views.flatMap((v) => v.visibleKeys) : undefined;
            void refreshAll("all", aggregatedKeys);
          }}
          onOpenImport={() => openDialog({ kind: "import", platform: defaultPlatform })}
          onOpenBackupExport={() => openDialog({ kind: "export", platform: "all" })}
          onOpenRecycleBin={() => openDialog({ kind: "recycle" })}
          onOpenSwitchHistory={() => openDialog({ kind: "history" })}
          onReconcileLocal={() =>
            void reconcileAll()
              .then(() => showMoteHaloToast("已完成本机登录态校准"))
              .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : "校准失败"))
          }
          onOpenGroupTagManager={() =>
            openDialog({ kind: "group_tags", platform: defaultPlatform })
          }
          onOpenUsageRecovery={() => openDialog({ kind: "usage_recovery", scope: "all" })}
          onOpenRefreshStrategy={() => openDialog({ kind: "refresh_strategy", scope: "all" })}
          onOpenSettings={() => openDialog({ kind: "settings" })}
          onCheckinAllPlatform={(p) => void handleCheckinAll(p)}
        />
      </div>

      <div className="flex flex-1 min-h-0 flex-col gap-3 overflow-y-auto px-4 pb-4 pt-1">
        {loadingOverview && !overview ? (
          <AIHubLoadingSkeleton />
        ) : !overview ? null : !isSearching ? (
          <DashboardOverviewSection
            overview={overview}
            privacyMode={privacy}
            nowMs={nowMs}
            refreshingAll={refreshingAll}
            busySwitchKey={busySwitchKey}
            importingPlatform={importingPlatform}
            batchBusy={batchBusy}
            hideSummaryBar
            tabFilters={tabFilters}
            onSelectPlatform={navigateToPlatform}
            onSwitchAccount={(p, id) => void handleSwitch(p, id)}
            onRefreshPlatform={(p) => {
              const card = overview.platforms.find((c) => c.descriptor.id === p);
              const visibleKeys = card
                ? resolvePlatformQuickView(card, {
                    tabFilter: tabFilters[p],
                    currentFirst: currentFirstByPlatform[p] ?? true,
                    privacyMode: privacy,
                  }).visibleKeys
                : undefined;
              void refreshAll(p, visibleKeys);
            }}
            onRestartClient={(p) => setRestartConfirmPlatform(p)}
            onImportLocal={(p) => void handleImportLocal(p)}
            onOpenImport={(p) => openDialog({ kind: "import", platform: p, initialTab: "file" })}
            onCheckinAllPlatform={(p) => void handleCheckinAll(p)}
          />
        ) : searchRows.length === 0 ? (
          <AIEmptyState
            singlePlatform={null}
            defaultPlatform={defaultPlatform}
            hasActiveFilter
            onResetFilters={() => setSearchQuery("")}
            onOpenImportFile={(p) => openDialog({ kind: "import", platform: p, initialTab: "file" })}
            onOpenImportOAuth={(p) =>
              openDialog({ kind: "import", platform: p, initialTab: "oauth" })
            }
            onImportLocal={() => void handleImportAllLocal()}
          />
        ) : (
          <CompactAccountTable
            singlePlatform={null}
            hideSelection
            rows={searchRows}
            selectedKeys={EMPTY_SELECTED_KEYS}
            busyRefreshKey={activeRefreshKey}
            busySwitchKey={busySwitchKey}
            busyCheckinId={busyCheckinId}
            onToggleSelect={() => {}}
            onToggleSelectAll={() => {}}
            onCopyIdentity={(id) => copyText(id, "账号标识")}
            onOpenDetail={(p, id) =>
              openDialog({ kind: "detail", platform: p, accountId: id })
            }
            onOpenPlatformTab={navigateToPlatform}
            onSwitch={(p, id) => void handleSwitch(p, id)}
            onOpenLaunchOptions={(p, id, label) =>
              openDialog({ kind: "launch", platform: p, accountId: id, accountLabel: label })
            }
            onExport={(platform, id, label) =>
              openDialog({
                kind: "export",
                initialTab: "export",
                platform,
                accountIds: [id],
                singleAccountLabel: label,
              })
            }
            onEdit={(p, id) => openDialog({ kind: "meta", platform: p, accountId: id })}
            onRefresh={(p, id) =>
              void refreshAccount(p, id, true)
                .then(() => showMoteHaloToast("配额已刷新"))
                .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : "刷新失败"))
            }
            onCheckin={(p, id) => void handleCheckinOne(p, id)}
            onDelete={(platform, id, label) =>
              openDialog({ kind: "delete_confirm", platform, ids: [id], label })
            }
          />
        )}
      </div>
      <MoteHaloConfirmDialog
        open={Boolean(restartConfirmPlatform)}
        title={`重启 ${
          restartConfirmPlatform
            ? overview?.platforms.find((c) => c.descriptor.id === restartConfirmPlatform)?.descriptor
                .displayName ?? restartConfirmPlatform
            : ""
        } 客户端`}
        description="将关闭当前正在运行的客户端进程并重新启动，进行中的会话可能会被中断。确定继续吗？"
        confirmLabel="确认重启"
        danger
        onCancel={() => setRestartConfirmPlatform(null)}
        onConfirm={() => {
          if (!restartConfirmPlatform) return;
          const target = restartConfirmPlatform;
          setRestartConfirmPlatform(null);
          void restartClient(target)
            .then(() => showMoteHaloToast("已重启客户端"))
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : "重启失败"));
        }}
      />
    </div>
  );
};

export const AIOverviewPage: React.FC = () => (
  <AIStoreBoundary>
    <AIOverviewPageContent />
  </AIStoreBoundary>
);
