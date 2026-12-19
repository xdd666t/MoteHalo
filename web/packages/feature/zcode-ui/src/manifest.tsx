import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { ZCodeIcon } from "./ZCodeIcon";

const feature = defineStandardPlatformFeature({
  id: "zcode",
  order: 30,
  defaultPinned: false,
  label: "ZCode",
  description: "智谱 ZCode (BigModel 国内 / Z.ai 国际) AES-256-GCM 凭据加密、OAuth 与 API Key 双模切号及隔离多开",
  keywords: ["zcode", "z.ai", "zai", "bigmodel", "zhipu", "glm", "智谱"],
  icon: ({ size }) => <ZCodeIcon size={size} />,
});

export const ZCODE_ROUTE_ID = feature.routeId;
export const ZCodePage = feature.Page;
export const zcodeFeatureManifest = feature.manifest;
