import "./locales/zh-CN";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { t } from "@motehalo/core-i18n";
import { MinimaxCodeIcon } from "./MinimaxCodeIcon";

const feature = defineStandardPlatformFeature({
  id: "minimaxcode",
  order: 31,
  defaultPinned: false,
  label: "MiniMax Code",
  shortLabel: "MiniMax",
  get description() {
    return t("minimaxcode:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["minimax", "minimaxcode", "minimax code", "mcode", "海螺", "签到", "checkin"],
  icon: ({ size }) => <MinimaxCodeIcon size={size} />,
});

export const MINIMAXCODE_ROUTE_ID = feature.routeId;
export const MinimaxCodePage = feature.Page;
export const minimaxcodeFeatureManifest = feature.manifest;
