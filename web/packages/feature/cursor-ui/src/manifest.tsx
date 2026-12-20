import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { CursorIcon } from "./CursorIcon";

const feature = defineStandardPlatformFeature({
  id: "cursor",
  order: 24,
  defaultPinned: false,
  label: "Cursor",
  get description() {
    return t("cursor:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["cursor", "anysphere", "ide", "billing", "钱包", "wallet"],
  icon: ({ size }) => <CursorIcon size={size} />,
});

export const CURSOR_ROUTE_ID = feature.routeId;
export const CursorPage = feature.Page;
export const cursorFeatureManifest = feature.manifest;
