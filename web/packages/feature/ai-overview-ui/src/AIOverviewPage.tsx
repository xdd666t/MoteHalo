import React, { useEffect, useMemo, useState } from "react";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloConfirmDialog, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "./locales/zh-CN";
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
  useAppLocale();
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
  const cliUpdateCount = useAIStore((s) => s.cliUpdateCount);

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

  const copyText = (text: string, label = t("aiOverview:toast.content")) => {
    void env.backend
      .call("host.writeClipboard", { text })
      .then(() => showMoteHaloToast(t("aiOverview:toast.copiedLabel", { label })))
      .catch(() => showMoteHaloToast(t("aiOverview:toast.copyFailed")));
  };

  const handleSwitch = async (platform: string, id: string) => {
    try {
      const res = await switchAccount({
        platform,
        id,
      });
      if (aiStoreApi.getState().switchSession?.minimized) {
        showMoteHaloToast(res.message || t("aiOverview:toast.switchedTo", { label: res.accountLabel }));
      }
    } catch (err) {
      if (aiStoreApi.getState().switchSession?.minimized) {
        showMoteHaloToast(err instanceof Error ? err.message : t("aiOverview:toast.switchFailed"));
      }
    }
  };

  const handleImportLocal = async (platform: string) => {
    try {
      await importLocal(platform);
      await loadOverview();
      showMoteHaloToast(t("aiOverview:toast.importedLocal"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiOverview:toast.importLocalFailed"));
    }
  };

  const handleImportAllLocal = async () => {
    try {
      const res = await importAllLocal();
      showMoteHaloToast(
        res.importedCount > 0
          ? t("aiOverview:toast.importedAllLocal", { count: res.importedCount })
          : t("aiOverview:toast.noNewLocalAccounts"),
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiOverview:toast.importAllFailed"));
    }
  };

  const handleCheckinAll = async (platform: string) => {
    try {
      const log = await performCheckinAll(platform, "manual");
      showMoteHaloToast(
        t("aiOverview:toast.checkinAllDone", {
          success: log.successCount,
          already: log.alreadyCheckedCount,
          failed: log.failedCount,
        }),
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiOverview:toast.checkinAllFailed"));
    }
  };

  const handleCheckinOne = async (platform: string, id: string) => {
    try {
      const res = await performCheckin(platform, id);
      showMoteHaloToast(
        res.lastMessage ||
          (res.checkedInToday ? t("aiOverview:toast.checkinDone") : t("aiOverview:toast.checkinSubmitted")),
      );
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiOverview:toast.checkinFailed"));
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
              .then(() => showMoteHaloToast(t("aiOverview:toast.reconcileDone")))
              .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("aiOverview:toast.reconcileFailed")))
          }
          onOpenGroupTagManager={() =>
            openDialog({ kind: "group_tags", platform: defaultPlatform })
          }
          onOpenUsageRecovery={() => openDialog({ kind: "usage_recovery", scope: "all" })}
          onOpenRefreshStrategy={() => openDialog({ kind: "refresh_strategy", scope: "all" })}
          cliUpdateBadge={cliUpdateCount > 0 ? String(cliUpdateCount) : undefined}
          onOpenCliManager={() => openDialog({ kind: "cli_manager" })}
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
            onCopyIdentity={(id) => copyText(id, t("aiOverview:toast.accountId"))}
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
                .then(() => showMoteHaloToast(t("aiOverview:toast.quotaRefreshed")))
                .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("aiOverview:toast.refreshFailed")))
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
        title={t("aiOverview:restartConfirm.title", {
          name: restartConfirmPlatform
            ? overview?.platforms.find((c) => c.descriptor.id === restartConfirmPlatform)?.descriptor
                .displayName ?? restartConfirmPlatform
            : "",
        })}
        description={t("aiOverview:restartConfirm.description")}
        confirmLabel={t("aiOverview:restartConfirm.confirmLabel")}
        danger
        onCancel={() => setRestartConfirmPlatform(null)}
        onConfirm={() => {
          if (!restartConfirmPlatform) return;
          const target = restartConfirmPlatform;
          setRestartConfirmPlatform(null);
          void restartClient(target)
            .then(() => showMoteHaloToast(t("aiOverview:toast.clientRestarted")))
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("aiOverview:toast.restartFailed")));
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
