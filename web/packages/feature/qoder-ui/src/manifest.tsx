import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { QoderIcon } from "./QoderIcon";

const feature = defineStandardPlatformFeature({
  id: "qoder",
  order: 20,
  defaultPinned: false,
  label: "Qoder",
  get description() {
    return t("qoder:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["qoder", "alibaba", "国内", "国际", "cn", "global", "签到", "checkin"],
  icon: ({ size }) => <QoderIcon size={size} />,
});

export const QODER_ROUTE_ID = feature.routeId;
export const QoderPage = feature.Page;
export const qoderFeatureManifest = feature.manifest;
