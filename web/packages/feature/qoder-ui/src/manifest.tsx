import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { QoderIcon } from "./QoderIcon";

const feature = defineStandardPlatformFeature({
  id: "qoder",
  order: 20,
  defaultPinned: false,
  label: "Qoder",
  description: "国内 / 国际严格渠道隔离配额、CN 活动签到与多开实例一键初始化",
  keywords: ["qoder", "alibaba", "国内", "国际", "签到"],
  icon: ({ size }) => <QoderIcon size={size} />,
});

export const QODER_ROUTE_ID = feature.routeId;
export const QoderPage = feature.Page;
export const qoderFeatureManifest = feature.manifest;
