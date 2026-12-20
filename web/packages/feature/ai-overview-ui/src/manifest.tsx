import React, { Suspense, useEffect, useMemo } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { useStore } from "@motehalo/core-foundation";
import { t } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import type { FeatureManifest } from "@motehalo/core-navigation";
import { AI_OVERVIEW_ROUTE_ID } from "@motehalo/ai-sdk";
import type { PlatformUsageWindowSettingsSlotProps } from "@motehalo/ai-usage";
import { AIOverviewIcon } from "./AIOverviewIcon";

const LazyAIOverviewPage = React.lazy(() =>
  import("./AIOverviewPage").then((m) => ({ default: m.AIOverviewPage })),
);
const LazyTaskbarQuickSwitcherPopover = React.lazy(() =>
  import("./popover/TaskbarQuickSwitcherPopover").then((m) => ({
    default: m.TaskbarQuickSwitcherPopover,
  })),
);
const LazyPlatformUsageWindowApp = React.lazy(() =>
  import("@motehalo/ai-usage").then((m) => ({ default: m.PlatformUsageWindowApp })),
);
const LazyQuotaRefreshStrategyDialog = React.lazy(() =>
  import("@motehalo/ai-workbench").then((m) => ({ default: m.QuotaRefreshStrategyDialog })),
);

export { AI_OVERVIEW_ROUTE_ID };

const UsageWindowSettingsBridge: React.FC<PlatformUsageWindowSettingsSlotProps> = ({
  open,
  platform,
  settings,
  store,
  onClose,
}) => {
  const env = useAppEnvironment();
  const overview = useStore(store, (s) => s.overview);
  const platforms = useStore(store, (s) => s.platforms);

  useEffect(() => {
    if (!open) return;
    const st = store.getState();
    const targetIds = new Set<string>();
    if (platform) targetIds.add(platform);
    for (const desc of overview?.catalog ?? []) {
      targetIds.add(desc.id);
    }
    for (const pid of targetIds) {
      if (!st.platforms[pid]) {
        void st.loadPlatform(pid);
      }
    }
  }, [open, platform, overview?.catalog, store]);

  const platformSettingsByPlatform = useMemo(() => {
    const out: Record<string, Record<string, unknown>> = {};
    for (const [pid, snap] of Object.entries(platforms)) {
      out[pid] = (snap.platformSettings ?? {}) as Record<string, unknown>;
    }
    return out;
  }, [platforms]);

  return (
    <Suspense fallback={null}>
      <LazyQuotaRefreshStrategyDialog
        open={open}
        initialPlatform={platform || undefined}
        traceManager={env.traceManager}
        catalog={overview?.catalog ?? []}
        settings={settings}
        platformSettingsByPlatform={platformSettingsByPlatform}
        liveQuotaLogPath={overview?.liveQuotaLogPath}
        onClose={onClose}
        onSaveStrategy={async (platform, entry) => {
          const saved = await store.getState().updatePlatformQuotaStrategy(platform, { entry });
          return saved.platformStrategies?.[platform];
        }}
        onAfterSaveRecompute={(platform) => {
          void store.getState().recomputeLiveQuota(platform).catch(() => {});
        }}
        onOpenPath={(path) => {
          void env.backend.call("host.openPath", { path }).catch(() => showMoteHaloToast(t("aiOverview:toast.openPathFailed")));
        }}
        onCopyText={(text, label = t("aiOverview:toast.content")) => {
          void env.backend
            .call("host.writeClipboard", { text })
            .then(() => showMoteHaloToast(t("aiOverview:toast.copiedLabel", { label })))
            .catch(() => showMoteHaloToast(t("aiOverview:toast.copyFailed")));
        }}
      />
    </Suspense>
  );
};

export const aiOverviewFeatureManifest: FeatureManifest = {
  id: AI_OVERVIEW_ROUTE_ID,
  order: 10,
  defaultPinned: true,
  route: {
    id: AI_OVERVIEW_ROUTE_ID,
    get label() {
      return t("aiOverview:route.label");
    },
    get shortLabel() {
      return t("aiOverview:route.shortLabel");
    },
    get description() {
      return t("aiOverview:route.description");
    },
    phaseStatus: "live",
    // @i18n-ignore: bilingual command palette search keywords
    keywords: ["ai", "overview", "quota", "总览", "额度", "切号", "推荐", "全局"],
    pinEligible: true,
    fixedSelectable: false,
    visibleInToolbox: true,
  },
  icon: AIOverviewIcon,
  renderPage: () => (
    <Suspense fallback={null}>
      <LazyAIOverviewPage />
    </Suspense>
  ),
  extraViews: {
    "taskbar-popover": () => (
      <Suspense fallback={null}>
        <LazyTaskbarQuickSwitcherPopover />
      </Suspense>
    ),
    "platform-usage": () => (
      <Suspense fallback={null}>
        <LazyPlatformUsageWindowApp
          renderSettingsDialog={(props) => <UsageWindowSettingsBridge {...props} />}
        />
      </Suspense>
    ),
  },
};
