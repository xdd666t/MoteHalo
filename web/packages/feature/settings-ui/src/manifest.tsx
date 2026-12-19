import React, { Suspense } from "react";
import { Settings } from "lucide-react";
import { MainRouteIds, type FeatureManifest } from "@motehalo/core-navigation";

const LazySettingsPage = React.lazy(() =>
  import("./SettingsPage").then((m) => ({ default: m.SettingsPage })),
);

export const settingsFeatureManifest: FeatureManifest = {
  id: MainRouteIds.settings,
  order: 90,
  defaultPinned: false,
  route: {
    id: MainRouteIds.settings,
    label: "设置",
    shortLabel: "设置",
    description: "常规启动与更新、外观主题、云端与本地加密备份及运行诊断",
    phaseStatus: "live",
    keywords: ["settings", "general", "startup", "theme", "backup", "appearance", "diagnostics", "设置", "常规", "自启", "外观", "备份", "诊断"],
    pinEligible: false,
    fixedSelectable: true,
    visibleInToolbox: false,
  },
  icon: Settings,
  renderPage: () => (
    <Suspense fallback={null}>
      <LazySettingsPage />
    </Suspense>
  ),
};
