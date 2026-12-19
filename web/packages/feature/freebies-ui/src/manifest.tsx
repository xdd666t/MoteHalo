import React, { Suspense } from "react";
import type { FeatureManifest } from "@motehalo/core-navigation";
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
    label: "羊毛雷达",
    shortLabel: "羊毛雷达",
    description: "聚合 MoteHalo AI 平台明确协议签到、全网免费大模型额度雷达与本机加密免费 Key 保险箱",
    phaseStatus: "live",
    engineCategory: "system",
    keywords: [
      "freebies",
      "free",
      "token",
      "checkin",
      "wool",
      "aihot",
      "羊毛",
      "薅羊毛",
      "免费额度",
      "每日签到",
      "key",
    ],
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
  commandEntries: [
    {
      id: "cmd-freebies-overview",
      label: "羊毛雷达：今日签到总览",
      description: "聚合 MoteHalo 已接入 AI 平台每日签到进度与免费额度资产总览，一键补签",
      category: "羊毛雷达",
      keywords: ["羊毛", "签到", "总览", "战报", "freebies", "overview"],
      targetRoute: FREEBIES_ROUTE_ID,
      subTab: "overview",
    },
    {
      id: "cmd-freebies-radar",
      label: "羊毛雷达：全网免费额度清单",
      description: "同步 aihot.news/free-tokens.md 与自定义源，筛选折算价值、临期提醒并直达官网领取",
      category: "羊毛雷达",
      keywords: ["雷达", "免费", "token", "aihot", "radar"],
      targetRoute: FREEBIES_ROUTE_ID,
      subTab: "radar",
    },
    {
      id: "cmd-freebies-vault",
      label: "羊毛雷达：免费 API Key 保险箱",
      description: "本机系统密钥加密收纳免费 API Key、自动识别厂商与模型并一键探活复制配置",
      category: "羊毛雷达",
      keywords: ["key", "api", "保险箱", "探活", "vault"],
      targetRoute: FREEBIES_ROUTE_ID,
      subTab: "vault",
    },
    {
      id: "cmd-freebies-policy",
      label: "羊毛雷达：同步与独立代理池",
      description: "配置情报源自动同步周期与免费 Key 探活专用独立代理池",
      category: "羊毛雷达",
      keywords: ["同步", "代理", "proxy", "policy"],
      targetRoute: FREEBIES_ROUTE_ID,
      subTab: "policy",
    },
  ],
};
