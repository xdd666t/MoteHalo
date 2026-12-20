import "./locales/zh-CN";
import React, { Suspense } from "react";
import type { FeatureManifest } from "@motehalo/core-navigation";
import { t } from "@motehalo/core-i18n";
import { AntigravityIcon } from "./AntigravityIcon";
const LazyAntigravityPage = React.lazy(() => import("./AntigravityPage").then((m) => ({ default: m.AntigravityPage })));

export const ANTIGRAVITY_ROUTE_ID = "antigravity";

export const antigravityFeatureManifest: FeatureManifest = {
  id: ANTIGRAVITY_ROUTE_ID,
  order: 14,
  defaultPinned: true,
  route: {
    id: ANTIGRAVITY_ROUTE_ID,
    label: "Antigravity",
    shortLabel: "Antigravity",
    get description() {
      return t("antigravity:manifest.description");
    },
    phaseStatus: "live",
    keywords: ["antigravity", "ag", "agy", "gemini", "claude", "cloud code", "ultra"],
    pinEligible: true,
    fixedSelectable: false,
    visibleInToolbox: true,
  },
  icon: ({ size }) => <AntigravityIcon size={size} />,
  renderPage: () => <Suspense fallback={null}><LazyAntigravityPage /></Suspense>,
};
