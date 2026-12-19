import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { MinimaxCodeIcon } from "./MinimaxCodeIcon";

const feature = defineStandardPlatformFeature({
  id: "minimaxcode",
  order: 31,
  defaultPinned: false,
  label: "MiniMax Code",
  shortLabel: "MiniMax",
  description: "MiniMax Code 国内 (CN) / 国际 (EN) PKCE 设备码登录、套餐积分监控、每日签到与隔离多开",
  keywords: ["minimax", "minimaxcode", "minimax code", "mcode", "海螺", "签到"],
  icon: ({ size }) => <MinimaxCodeIcon size={size} />,
});

export const MINIMAXCODE_ROUTE_ID = feature.routeId;
export const MinimaxCodePage = feature.Page;
export const minimaxcodeFeatureManifest = feature.manifest;
