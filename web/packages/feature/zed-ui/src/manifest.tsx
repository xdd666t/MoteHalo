import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { ZedIcon } from "./ZedIcon";

const feature = defineStandardPlatformFeature({
  id: "zed",
  order: 27,
  defaultPinned: false,
  label: "Zed",
  get description() {
    return t("zed:manifest.description");
  },
  keywords: ["zed", "editor", "ide", "edit predictions", "token spend"],
  icon: ({ size }) => <ZedIcon size={size} />,
});

export const ZED_ROUTE_ID = feature.routeId;
export const ZedPage = feature.Page;
export const zedFeatureManifest = feature.manifest;
