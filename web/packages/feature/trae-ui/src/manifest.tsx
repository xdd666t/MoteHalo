import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { TraeIcon } from "./TraeIcon";

const feature = defineStandardPlatformFeature({
  id: "trae",
  order: 18,
  defaultPinned: false,
  label: "Trae",
  description: "国内 / 国际 / SOLO 四变体配额看板、区域筛选、云端账单归档与 CN 每日签到",
  keywords: ["trae", "solo", "bytedance", "国内", "国际", "签到"],
  icon: ({ size }) => <TraeIcon size={size} />,
});

export const TRAE_ROUTE_ID = feature.routeId;
export const TraePage = feature.Page;
export const traeFeatureManifest = feature.manifest;
