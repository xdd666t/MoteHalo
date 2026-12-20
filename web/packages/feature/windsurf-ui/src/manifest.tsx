import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { WindsurfIcon } from "./WindsurfIcon";

const feature = defineStandardPlatformFeature({
  id: "windsurf",
  order: 26,
  defaultPinned: false,
  label: "Windsurf",
  get description() {
    return t("windsurf:manifest.description");
  },
  keywords: ["windsurf", "codeium", "devin", "cascade", "ide"],
  icon: ({ size }) => <WindsurfIcon size={size} />,
});

export const WINDSURF_ROUTE_ID = feature.routeId;
export const WindsurfPage = feature.Page;
export const windsurfFeatureManifest = feature.manifest;
