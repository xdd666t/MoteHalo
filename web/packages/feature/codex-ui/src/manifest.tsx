import "./locales/zh-CN";
import React, { Suspense } from "react";
import { t } from "@motehalo/core-i18n";
import type { FeatureManifest } from "@motehalo/core-navigation";
import { CodexIcon } from "./CodexIcon";
const ServiceWindow = React.lazy(() => import("./revproxy/CodexRevProxyHost").then((m) => ({ default: m.ServiceWindow })));
const LazyCodexPage = React.lazy(() => import("./CodexPage").then((m) => ({ default: m.CodexPage })));

export const CODEX_ROUTE_ID = "codex";

export const codexFeatureManifest: FeatureManifest = {
  id: CODEX_ROUTE_ID,
  order: 12,
  defaultPinned: true,
  route: {
    id: CODEX_ROUTE_ID,
    label: "Codex",
    shortLabel: "Codex",
    get description() {
      return t("codex:manifest.description");
    },
    phaseStatus: "live",
    keywords: ["codex", "chatgpt", "openai", "oauth", "apikey", "wsl"],
    pinEligible: true,
    fixedSelectable: false,
    visibleInToolbox: true,
  },
  icon: ({ size }) => <CodexIcon size={size} />,
  extraViews: {
    "platform-service": () => (
      <Suspense fallback={<div className="h-screen bg-surface" />}>
        <ServiceWindow />
      </Suspense>
    ),
  },
  renderPage: () => (
    <Suspense fallback={null}>
      <LazyCodexPage />
    </Suspense>
  ),
};
