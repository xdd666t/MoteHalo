import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { CopilotIcon } from "./CopilotIcon";

const feature = defineStandardPlatformFeature({
  id: "copilot",
  order: 25,
  defaultPinned: false,
  label: "GitHub Copilot",
  shortLabel: "Copilot",
  get description() {
    return t("copilot:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["copilot", "github", "vscode", "ghcp", "补全", "completion"],
  icon: ({ size }) => <CopilotIcon size={size} />,
});

export const COPILOT_ROUTE_ID = feature.routeId;
export const CopilotPage = feature.Page;
export const copilotFeatureManifest = feature.manifest;
