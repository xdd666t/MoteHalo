import React, { Suspense } from "react";
import type { FeatureManifest } from "@motehalo/core-navigation";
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
    description: "Gemini & Claude 5h / Weekly 多模型组实时配额、agy CLI 一键安装与双目标切号",
    phaseStatus: "live",
    keywords: ["antigravity", "ag", "agy", "gemini", "claude", "cloud code", "ultra"],
    pinEligible: true,
    fixedSelectable: false,
    visibleInToolbox: true,
  },
  icon: ({ size }) => <AntigravityIcon size={size} />,
  renderPage: () => <Suspense fallback={null}><LazyAntigravityPage /></Suspense>,
};
