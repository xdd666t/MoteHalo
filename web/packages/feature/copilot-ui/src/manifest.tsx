import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { CopilotIcon } from "./CopilotIcon";

const feature = defineStandardPlatformFeature({
  id: "copilot",
  order: 25,
  defaultPinned: false,
  label: "GitHub Copilot",
  shortLabel: "Copilot",
  description: "GitHub Copilot 设备码授权、高级模型/Chat/补全配额与 VS Code 加密切号多开",
  keywords: ["copilot", "github", "vscode", "ghcp", "补全"],
  icon: ({ size }) => <CopilotIcon size={size} />,
});

export const COPILOT_ROUTE_ID = feature.routeId;
export const CopilotPage = feature.Page;
export const copilotFeatureManifest = feature.manifest;
