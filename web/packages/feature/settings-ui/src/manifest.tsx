import React, { Suspense } from "react";
import { Settings } from "lucide-react";
import { t } from "@motehalo/core-i18n";
import { MainRouteIds, type FeatureManifest } from "@motehalo/core-navigation";
import "./locales/zh-CN";

const LazySettingsPage = React.lazy(() =>
  import("./SettingsPage").then((m) => ({ default: m.SettingsPage })),
);

export const settingsFeatureManifest: FeatureManifest = {
  id: MainRouteIds.settings,
  order: 90,
  defaultPinned: false,
  route: {
    id: MainRouteIds.settings,
    get label() { return t("settings:route.label"); },
    get shortLabel() { return t("settings:route.shortLabel"); },
    get description() { return t("settings:route.description"); },
    phaseStatus: "live",
    // @i18n-ignore: bilingual search keywords for command palette
    keywords: ["settings", "general", "startup", "theme", "backup", "appearance", "diagnostics", "language", "locale", "设置", "常规", "自启", "外观", "备份", "诊断", "语言"],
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
