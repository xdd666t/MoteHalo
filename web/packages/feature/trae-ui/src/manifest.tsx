import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { TraeIcon } from "./TraeIcon";

const feature = defineStandardPlatformFeature({
  id: "trae",
  order: 18,
  defaultPinned: false,
  label: "Trae",
  get description() {
    return t("trae:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["trae", "solo", "bytedance", "国内", "国际", "cn", "global", "签到", "checkin"],
  icon: ({ size }) => <TraeIcon size={size} />,
});

export const TRAE_ROUTE_ID = feature.routeId;
export const TraePage = feature.Page;
export const traeFeatureManifest = feature.manifest;
