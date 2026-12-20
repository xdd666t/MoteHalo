import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { T3CodeIcon } from "./T3CodeIcon";

const feature = defineStandardPlatformFeature({
  id: "t3code",
  order: 32,
  defaultPinned: false,
  label: "T3 Code",
  get description() {
    return t("t3code:manifest.description");
  },
  keywords: ["t3", "t3code", "t3 code", "clerk", "provider"],
  icon: ({ size }) => <T3CodeIcon size={size} />,
});

export const T3CODE_ROUTE_ID = feature.routeId;
export const T3CodePage = feature.Page;
export const t3codeFeatureManifest = feature.manifest;
