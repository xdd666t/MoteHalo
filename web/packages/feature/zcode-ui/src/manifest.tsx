import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { ZCodeIcon } from "./ZCodeIcon";

const feature = defineStandardPlatformFeature({
  id: "zcode",
  order: 30,
  defaultPinned: false,
  label: "ZCode",
  get description() {
    return t("zcode:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["zcode", "z.ai", "zai", "bigmodel", "zhipu", "glm", "智谱"],
  icon: ({ size }) => <ZCodeIcon size={size} />,
});

export const ZCODE_ROUTE_ID = feature.routeId;
export const ZCodePage = feature.Page;
export const zcodeFeatureManifest = feature.manifest;
