import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { GrokIcon } from "./GrokIcon";

const feature = defineStandardPlatformFeature({
  id: "grok",
  order: 28,
  defaultPinned: false,
  label: "Grok CLI",
  shortLabel: "Grok",
  get description() {
    return t("grok:manifest.description");
  },
  keywords: ["grok", "xai", "cli", "supergrok", "api key"],
  icon: ({ size }) => <GrokIcon size={size} />,
});

export const GROK_ROUTE_ID = feature.routeId;
export const GrokPage = feature.Page;
export const grokFeatureManifest = feature.manifest;
