import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { ZedIcon } from "./ZedIcon";

const feature = defineStandardPlatformFeature({
  id: "zed",
  order: 27,
  defaultPinned: false,
  label: "Zed",
  description: "Zed 原生 RSA 回环 OAuth 登录、Token Spend / Edit Predictions 监控与系统凭据无缝切号",
  keywords: ["zed", "editor", "ide", "edit predictions", "token spend"],
  icon: ({ size }) => <ZedIcon size={size} />,
});

export const ZED_ROUTE_ID = feature.routeId;
export const ZedPage = feature.Page;
export const zedFeatureManifest = feature.manifest;
