import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { WindsurfIcon } from "./WindsurfIcon";

const feature = defineStandardPlatformFeature({
  id: "windsurf",
  order: 26,
  defaultPinned: false,
  label: "Windsurf",
  description: "Windsurf Devin Auth & Firebase 双体系账号切换、Prompt/Add-on 积分监控与多开隔离",
  keywords: ["windsurf", "codeium", "devin", "cascade", "ide"],
  icon: ({ size }) => <WindsurfIcon size={size} />,
});

export const WINDSURF_ROUTE_ID = feature.routeId;
export const WindsurfPage = feature.Page;
export const windsurfFeatureManifest = feature.manifest;
