import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { GrokIcon } from "./GrokIcon";

const feature = defineStandardPlatformFeature({
  id: "grok",
  order: 28,
  defaultPinned: false,
  label: "Grok CLI",
  shortLabel: "Grok",
  description: "Grok CLI xAI OIDC 设备码登录、API Key / 第三方模型配置、账单额度与 GROK_HOME 多开",
  keywords: ["grok", "xai", "cli", "supergrok", "api key"],
  icon: ({ size }) => <GrokIcon size={size} />,
});

export const GROK_ROUTE_ID = feature.routeId;
export const GrokPage = feature.Page;
export const grokFeatureManifest = feature.manifest;
