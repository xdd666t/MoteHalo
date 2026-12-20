import "./locales/zh-CN";
import React, { Suspense } from "react";
import type { FeatureManifest } from "@motehalo/core-navigation";
import { t } from "@motehalo/core-i18n";
import { FreebiesRadarIcon } from "./FreebiesIcons";

const LazyFreebiesPage = React.lazy(() =>
  import("./FreebiesPage").then((m) => ({ default: m.FreebiesPage })),
);

export const FREEBIES_ROUTE_ID = "freebies";

export const freebiesFeatureManifest: FeatureManifest = {
  id: FREEBIES_ROUTE_ID,
  order: 46,
  defaultPinned: true,
  route: {
    id: FREEBIES_ROUTE_ID,
    get label() {
      return t("freebies:manifest.label");
    },
    get shortLabel() {
      return t("freebies:manifest.shortLabel");
    },
    get description() {
      return t("freebies:manifest.description");
    },
    phaseStatus: "live",
    engineCategory: "system",
    // @i18n-ignore: bilingual command palette search keywords
    keywords: ["freebies", "free", "token", "checkin", "wool", "aihot", "羊毛", "薅羊毛", "免费额度", "每日签到", "key"],
    pinEligible: true,
    pinPlacement: "bottom",
    fixedSelectable: false,
    visibleInToolbox: true,
  },
  icon: FreebiesRadarIcon,
  renderPage: () => (
    <Suspense fallback={null}>
      <LazyFreebiesPage />
    </Suspense>
  ),
  get commandEntries() {
    return [
      {
        id: "cmd-freebies-overview",
        label: t("freebies:manifest.cmdOverviewLabel"),
        description: t("freebies:manifest.cmdOverviewDesc"),
        category: t("freebies:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["羊毛", "签到", "总览", "战报", "freebies", "overview", "checkin"],
        targetRoute: FREEBIES_ROUTE_ID,
        subTab: "overview",
      },
      {
        id: "cmd-freebies-radar",
        label: t("freebies:manifest.cmdRadarLabel"),
        description: t("freebies:manifest.cmdRadarDesc"),
        category: t("freebies:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["雷达", "免费", "token", "aihot", "radar", "free"],
        targetRoute: FREEBIES_ROUTE_ID,
        subTab: "radar",
      },
      {
        id: "cmd-freebies-vault",
        label: t("freebies:manifest.cmdVaultLabel"),
        description: t("freebies:manifest.cmdVaultDesc"),
        category: t("freebies:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["key", "api", "保险箱", "探活", "vault", "probe"],
        targetRoute: FREEBIES_ROUTE_ID,
        subTab: "vault",
      },
      {
        id: "cmd-freebies-policy",
        label: t("freebies:manifest.cmdPolicyLabel"),
        description: t("freebies:manifest.cmdPolicyDesc"),
        category: t("freebies:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["同步", "代理", "sync", "proxy", "policy"],
        targetRoute: FREEBIES_ROUTE_ID,
        subTab: "policy",
      },
    ];
  },
};
