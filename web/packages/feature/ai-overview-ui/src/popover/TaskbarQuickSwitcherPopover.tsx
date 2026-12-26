import React, { useEffect, useMemo, useState } from "react";
import { RefreshCw } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { useScopedStore, useShallow, useStore } from "@motehalo/core-foundation";
import { MoteHaloButton, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import {
  AITraceKeys,
  createAIStore,
  currentFirstTraceKey,
  derivePinnedAIPlatformsFromTrace,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  parseAICurrentFirst,
  parseAccountTabFilter,
  resolvePlatformQuickView,
  setAllAIPlatformsPinnedInTrace,
  tabFilterTraceKey,
  togglePinnedAIPlatformInTrace,
  useTraceSyncOnWindowActivate,
  type PlatformDescriptor,
} from "@motehalo/ai-sdk";
import { PlatformUsageStrip, openPlatformUsageWindow, usePlatformUsage } from "@motehalo/ai-usage";
import { PopoverPlatformHeader } from "./PopoverPlatformHeader";
import { TaskbarPopoverSkeleton } from "./TaskbarPopoverSkeleton";
import {
  EmptyFloatingBody,
  FallbackFloatingProjectionBody,
  PopoverAccountRowsSection,
  PopoverRecommendedSection,
  PopoverZeroAccountCard,
  normalizePopoverAccountKey,
} from "./TaskbarPopoverParts";

function readQueryPlatform(): string {
  if (typeof window === "undefined") return "";
  return (new URLSearchParams(window.location.search).get("platform") ?? "").trim().toLowerCase();
}

function isAccountRefreshProgressKind(kind: string | undefined): boolean {
  return !kind || kind === "refresh_all" || kind === "batch_refresh" || kind === "import_refresh";
}

export const TaskbarQuickSwitcherPopover: React.FC = () => {
  const locale = useAppLocale();
  const env = useAppEnvironment();
  const store = useScopedStore(() => createAIStore(env.backend, { deferEffects: true }));
  const { overview, loadingOverview, refreshingAll, busySwitchKey, busyRefreshKey, progress } =
    useStore(
      store,
      useShallow((s) => ({
        overview: s.overview,
        loadingOverview: s.loadingOverview,
        refreshingAll: s.refreshingAll,
        busySwitchKey: s.busySwitchKey,
        busyRefreshKey: s.busyRefreshKey,
        progress: s.progress,
      })),
    );

  const plugins = getAllAIPlatformPlugins();
  const catalog = useMemo<readonly PlatformDescriptor[]>(() => {
    if (overview?.catalog && overview.catalog.length > 0) return overview.catalog;
    return plugins.map((p) => ({
      id: p.id,
      displayName: p.displayName,
      shortName: p.shortName,
      microCode: p.shortName.slice(0, 2).toUpperCase(),
      brandColorLight: p.brandColorLight,
      brandColorDark: p.brandColorDark,
      brandSoftBg: p.brandSoftBg,
      glyphKind: p.id,
      subtitle: "",
      order: p.order,
      defaultPinned: p.defaultPinned !== false,
      supportsOAuth: false,
      supportsCheckin: false,
      supportsUsage: false,
      supportsLive: false,
      supportsMulti: false,
      supportsWakeup: false,
    }));
  }, [overview?.catalog, plugins]);

  const readPersistedPlatform = () =>
    (env.traceManager.get(AITraceKeys.aiTaskbarActivePlatform) ?? "").trim().toLowerCase();

  // @ephemeral-state: synced bidirectionally with OperationTrace(ai.taskbar_active_platform) and URL query
  const [platform, setPlatform] = useState<string>(
    () => readQueryPlatform() || readPersistedPlatform() || plugins[0]?.id || "",
  );
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [userPickedPlatform, setUserPickedPlatform] = useState<boolean>(() =>
    Boolean(readQueryPlatform() || readPersistedPlatform()),
  );
  const [traceTick, setTraceTick] = useState(0);
  const [rawPinnedRoutes, setRawPinnedRoutes] = useState<string>(() =>
    env.traceManager.get(OperationTraceKeys.shellPinnedRoutes),
  );

  const syncStateFromTrace = (skipIfQuery = false) => {
    setRawPinnedRoutes(env.traceManager.get(OperationTraceKeys.shellPinnedRoutes));
    const savedPlat = readPersistedPlatform();
    if (savedPlat && (!skipIfQuery || !readQueryPlatform())) {
      setUserPickedPlatform(true);
      setPlatform(savedPlat);
    }
    setTraceTick((n) => n + 1);
  };

  useEffect(() => {
    if (typeof document !== "undefined") {
      document.title = t("aiOverview:popover.windowTitle");
    }
  }, [locale]);

  useEffect(() => {
    void store.getState().loadOverview();
    if (typeof env.traceManager.hydrateFromBackend === "function") {
      void env.traceManager.hydrateFromBackend().then(() => syncStateFromTrace(true));
    }
    return () => { store.dispose?.(); };
  }, [env.traceManager, store]);

  useTraceSyncOnWindowActivate(env, () => syncStateFromTrace(false));

  useEffect(() => {
    const unsubTrace =
      typeof env.traceManager.subscribe === "function"
        ? env.traceManager.subscribe(() => syncStateFromTrace(false))
        : () => {};
    const unsubRemoteTrace = env.backend.subscribe("trace.updated", (payload) => {
      const updates = (payload as { updates?: Record<string, string> } | null)?.updates;
      if (!updates) return;
      if (typeof updates[OperationTraceKeys.shellPinnedRoutes] === "string") {
        setRawPinnedRoutes(updates[OperationTraceKeys.shellPinnedRoutes]);
        if (typeof env.traceManager.hydrateFromBackend === "function") void env.traceManager.hydrateFromBackend();
      }
      if (typeof updates[AITraceKeys.aiTaskbarActivePlatform] === "string") {
        const nextPlat = updates[AITraceKeys.aiTaskbarActivePlatform].trim().toLowerCase();
        if (nextPlat) {
          setUserPickedPlatform(true);
          setPlatform(nextPlat);
        }
      }
      setTraceTick((n) => n + 1);
    });
    const timer = setInterval(() => setNowMs(Date.now()), 30_000);
    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === "Escape" && !ev.defaultPrevented) {
        if (document.querySelector('[data-testid="popover-platform-overflow-panel"]')) return;
        window.close();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    const unsubPlatform = env.backend.subscribe("ai.popoverPlatform", (raw) => {
      const p = (raw as { platform?: string } | null)?.platform?.toLowerCase();
      if (p) {
        setUserPickedPlatform(true);
        setPlatform(p);
      }
      if (typeof env.traceManager.hydrateFromBackend === "function") void env.traceManager.hydrateFromBackend();
    });
    return () => {
      unsubTrace();
      unsubRemoteTrace();
      clearInterval(timer);
      window.removeEventListener("keydown", onKeyDown);
      unsubPlatform();
    };
  }, [env]);

  const pinnedPlatforms = useMemo(() => derivePinnedAIPlatformsFromTrace(rawPinnedRoutes, catalog), [rawPinnedRoutes, catalog]);
  const effectivePlatform = useMemo(
    () => (platform && catalog.some((c) => c.id === platform) ? platform : pinnedPlatforms[0] ?? catalog[0]?.id ?? ""),
    [platform, catalog, pinnedPlatforms],
  );
  const platformCounts = useMemo<Record<string, number>>(() => {
    const out: Record<string, number> = {};
    for (const c of catalog) out[c.id] = 0;
    for (const card of overview?.platforms ?? []) out[card.descriptor.id] = card.accounts.length;
    return out;
  }, [catalog, overview?.platforms]);

  useEffect(() => {
    if (!overview || userPickedPlatform || (platformCounts[effectivePlatform] ?? 0) > 0) return;
    const firstNonEmpty = catalog.find((c) => (platformCounts[c.id] ?? 0) > 0)?.id;
    if (firstNonEmpty) setPlatform(firstNonEmpty);
  }, [overview, effectivePlatform, platformCounts, userPickedPlatform, catalog]);

  const privacy = overview?.globalSettings.privacyMode ?? false;
  const activeCard = useMemo(() => overview?.platforms.find((c) => c.descriptor.id === effectivePlatform), [overview?.platforms, effectivePlatform]);
  const activePlugin = getAIPlatformPlugin(effectivePlatform);
  const usagePlatforms = useMemo<readonly string[]>(
    () => (effectivePlatform && activeCard?.descriptor.supportsUsage ? [effectivePlatform] : []),
    [effectivePlatform, activeCard?.descriptor.supportsUsage],
  );
  const platformUsage = usePlatformUsage(env, usagePlatforms);

  const activeEnvelope = activeCard?.activeEnvelope;
  const activeProjection = useMemo(
    () => (activeCard ? activeCard.summary.activeAccount ?? activeCard.accounts.find((a) => a.id === activeCard.activeAccountId) : undefined),
    [activeCard],
  );
  const activeUsageMeta = useMemo(() => {
    if (!activeCard?.descriptor.supportsUsage) return null;
    if (activeEnvelope) {
      return { accountId: activeEnvelope.id, tier: activeEnvelope.projection.planLabel || "FREE", fallbackKey: activeEnvelope.identity || activeEnvelope.projection.title || activeEnvelope.id };
    }
    if (activeProjection) {
      return { accountId: activeProjection.id, tier: activeProjection.planLabel || "FREE", fallbackKey: activeProjection.title || activeProjection.id };
    }
    return null;
  }, [activeCard?.descriptor.supportsUsage, activeEnvelope, activeProjection]);
  const activeUsageSummary = activeUsageMeta
    ? platformUsage.summariesByPlatform[effectivePlatform]?.[activeUsageMeta.accountId] ??
      platformUsage.summariesByPlatform[effectivePlatform]?.[activeUsageMeta.fallbackKey]
    : undefined;

  const platformTabFilter = useMemo(() => {
    if (!effectivePlatform) return undefined;
    const raw = env.traceManager.get(tabFilterTraceKey(effectivePlatform) as never);
    return raw ? parseAccountTabFilter(raw) : undefined;
  }, [env.traceManager, effectivePlatform, traceTick]);

  const currentFirst = useMemo(() => {
    if (!effectivePlatform) return true;
    return parseAICurrentFirst(env.traceManager.get(currentFirstTraceKey(effectivePlatform) as never));
  }, [env.traceManager, effectivePlatform, traceTick]);

  const quickView = useMemo(() => {
    if (!activeCard) {
      return { platform: effectivePlatform, totalCount: 0, scopedCount: 0, filterScoped: false, visibleKeys: [] as readonly string[], recommended: null, emptyRecommendationHint: "", accountRows: [] as const };
    }
    return resolvePlatformQuickView(activeCard, { tabFilter: platformTabFilter, currentFirst, privacyMode: privacy });
  }, [activeCard, effectivePlatform, platformTabFilter, currentFirst, privacy]);

  const activeRefreshKey = useMemo(() => {
    if (busyRefreshKey) return normalizePopoverAccountKey(busyRefreshKey);
    if (progress?.status === "running" && isAccountRefreshProgressKind(progress.kind) && progress.currentKey) {
      return normalizePopoverAccountKey(progress.currentKey);
    }
    return null;
  }, [busyRefreshKey, progress]);

  const activeAccountId = activeEnvelope?.id ?? activeProjection?.id ?? "";
  const activeCardRefreshing = Boolean(activeAccountId && activeRefreshKey === normalizePopoverAccountKey(`${effectivePlatform}:${activeAccountId}`));
  const refreshing = Boolean(refreshingAll || (progress?.status === "running" && isAccountRefreshProgressKind(progress.kind)));
  const initialLoading = !overview && loadingOverview;
  const loadFailed = !overview && !loadingOverview;

  const handleSwitch = async (accountId: string) => {
    try {
      const res = await store.getState().switchAccount({ platform: effectivePlatform, id: accountId, trigger: "floating" });
      showMoteHaloToast(res.message || t("aiOverview:toast.switchedTo", { label: res.accountLabel }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiOverview:toast.switchFailed"));
    }
  };

  const activePlatformLabel = activePlugin?.displayName ?? activeCard?.descriptor.displayName ?? effectivePlatform;

  return (
    <div
      data-testid="taskbar-quick-switcher-popover"
      className="flex h-screen w-screen flex-col overflow-hidden select-none"
      style={{ backgroundColor: "var(--motehalo-app-bg)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
    >
      <PopoverPlatformHeader
        catalog={catalog}
        activePlatform={effectivePlatform}
        pinnedPlatforms={pinnedPlatforms}
        platformCounts={platformCounts}
        initialLoading={initialLoading}
        refreshing={refreshing}
        onSelectPlatform={(pid) => {
          setUserPickedPlatform(true);
          setPlatform(pid);
          env.traceManager.set(AITraceKeys.aiTaskbarActivePlatform, pid);
          env.traceManager.flush?.({ keepalive: true });
          void env.backend.call("ai.setTaskbarPopoverPlatform", { platform: pid }).catch(() => {});
        }}
        onTogglePlatformPinned={(pid) => {
          const next = togglePinnedAIPlatformInTrace(rawPinnedRoutes, pid, catalog);
          setRawPinnedRoutes(next);
          env.traceManager.set(OperationTraceKeys.shellPinnedRoutes, next);
        }}
        onPinAllPlatforms={() => {
          const next = setAllAIPlatformsPinnedInTrace(rawPinnedRoutes, catalog);
          setRawPinnedRoutes(next);
          env.traceManager.set(OperationTraceKeys.shellPinnedRoutes, next);
        }}
        onRefresh={() => {
          void store.getState().refreshAll(effectivePlatform, quickView.visibleKeys).catch((err) => {
            showMoteHaloToast(err instanceof Error ? err.message : t("aiOverview:toast.refreshFailed"));
          });
          void platformUsage.refreshPlatform(effectivePlatform, true);
        }}
        onOpenMainWindow={() => void env.backend.call("ai.focusMainWindow", { platform: effectivePlatform }).catch(() => {})}
        onClose={() => window.close()}
      />

      {initialLoading ? (
        <TaskbarPopoverSkeleton />
      ) : loadFailed ? (
        <div data-testid="popover-load-error" className="motehalo-animate-fade flex min-h-0 flex-1 flex-col items-center justify-center gap-2.5 p-5 text-center">
          <p className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiOverview:popover.loadError")}</p>
          <MoteHaloButton size="sm" variant="secondary" data-testid="popover-retry-load" icon={<RefreshCw size={12} />} onClick={() => void store.getState().loadOverview()}>
            {t("aiOverview:popover.retryLoad")}
          </MoteHaloButton>
        </div>
      ) : (
        <div className="motehalo-animate-fade flex min-h-0 flex-1 flex-col gap-2.5 overflow-y-auto p-3">
          {quickView.totalCount === 0 && !quickView.filterScoped && !activeEnvelope && !activeProjection ? (
            <PopoverZeroAccountCard
              platformLabel={activePlatformLabel}
              onOpenMainToAdd={() =>
                void env.backend.call("ai.focusMainWindow", { platform: effectivePlatform }).catch(() => {})
              }
            />
          ) : (
            <>
              <div
                className="flex flex-col gap-2 rounded-[12px] p-2.5"
                style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)", boxShadow: "var(--motehalo-shadow-card)" }}
              >
                {activeEnvelope && activePlugin?.renderTaskbarFloatingBody ? (
                  activePlugin.renderTaskbarFloatingBody({ account: activeEnvelope, privacyMode: privacy, nowMs, refreshing: activeCardRefreshing })
                ) : activeProjection ? (
                  <FallbackFloatingProjectionBody projection={activeProjection} privacy={privacy} refreshing={activeCardRefreshing} />
                ) : (
                  <EmptyFloatingBody label={t("aiOverview:popover.noActiveAccount", { name: activePlatformLabel })} />
                )}

                {activeUsageMeta && (
                  <PlatformUsageStrip
                    platform={effectivePlatform}
                    accountId={activeUsageMeta.accountId}
                    tier={activeUsageMeta.tier}
                    summary={activeUsageSummary}
                    currency={platformUsage.currencyByPlatform[effectivePlatform] ?? platformUsage.currency}
                    fxRate={platformUsage.fxRateByPlatform[effectivePlatform] ?? platformUsage.fxRate}
                    testId={`popover-usage-strip-${effectivePlatform}-${activeUsageMeta.accountId}`}
                    onOpenUsage={() =>
                      void openPlatformUsageWindow(env, effectivePlatform, activeUsageSummary?.accountKey || activeUsageMeta.fallbackKey)
                    }
                  />
                )}
              </div>

              <PopoverRecommendedSection
                recInfo={quickView.recommended}
                totalCount={quickView.totalCount}
                filterScoped={quickView.filterScoped}
                emptyHint={quickView.emptyRecommendationHint}
                switchingRec={quickView.recommended ? busySwitchKey === `${effectivePlatform}:${quickView.recommended.id}` : false}
                onSwitch={(id) => void handleSwitch(id)}
              />

              {activePlugin?.renderPopoverLeadingEntry?.({
                platform: effectivePlatform,
                privacyMode: privacy,
                nowMs,
                onSwitched: async () => {
                  await store.getState().loadOverview();
                },
              })}

              <PopoverAccountRowsSection
                effectivePlatform={effectivePlatform}
                accountRows={quickView.accountRows}
                filterScoped={quickView.filterScoped}
                busySwitchKey={busySwitchKey}
                activeRefreshKey={activeRefreshKey}
                onSwitch={(id) => void handleSwitch(id)}
              />
            </>
          )}
        </div>
      )}
    </div>
  );
};
