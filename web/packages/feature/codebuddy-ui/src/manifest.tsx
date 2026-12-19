import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { CodeBuddyIcon } from "./CodeBuddyIcon";

const feature = defineStandardPlatformFeature({
  id: "codebuddy",
  order: 29,
  defaultPinned: false,
  label: "CodeBuddy",
  description: "CodeBuddy 国内版 (CN) / 国际版 (Global) 严格双区隔离、资源包积分监控、CN 每日签到与加密多开",
  keywords: ["codebuddy", "codebuddy cn", "tencent", "genie", "ide", "签到"],
  icon: ({ size }) => <CodeBuddyIcon size={size} />,
});

export const CODEBUDDY_ROUTE_ID = feature.routeId;
export const CodeBuddyPage = feature.Page;
export const codebuddyFeatureManifest = feature.manifest;
