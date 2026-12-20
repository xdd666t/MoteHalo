import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { KiroIcon } from "./KiroIcon";

const feature = defineStandardPlatformFeature({
  id: "kiro",
  order: 22,
  defaultPinned: false,
  label: "Kiro",
  get description() {
    return t("kiro:manifest.description");
  },
  keywords: ["kiro", "aws", "idc", "credits", "amazon"],
  icon: ({ size }) => <KiroIcon size={size} />,
});

export const KIRO_ROUTE_ID = feature.routeId;
export const KiroPage = feature.Page;
export const kiroFeatureManifest = feature.manifest;
