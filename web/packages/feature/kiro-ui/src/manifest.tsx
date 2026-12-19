import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { KiroIcon } from "./KiroIcon";

const feature = defineStandardPlatformFeature({
  id: "kiro",
  order: 22,
  defaultPinned: false,
  label: "Kiro",
  description: "AWS Social / IdC 登录、Prompt Credits 余额刷新与专属 Credits 扣减账本",
  keywords: ["kiro", "aws", "idc", "credits", "amazon"],
  icon: ({ size }) => <KiroIcon size={size} />,
});

export const KIRO_ROUTE_ID = feature.routeId;
export const KiroPage = feature.Page;
export const kiroFeatureManifest = feature.manifest;
