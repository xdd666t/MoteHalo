import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { CursorIcon } from "./CursorIcon";

const feature = defineStandardPlatformFeature({
  id: "cursor",
  order: 24,
  defaultPinned: false,
  label: "Cursor",
  description: "订阅周期窗口、Auto / API 配额、统一计费钱包透视与独立 Profile 多开隔离",
  keywords: ["cursor", "anysphere", "ide", "billing", "钱包"],
  icon: ({ size }) => <CursorIcon size={size} />,
});

export const CURSOR_ROUTE_ID = feature.routeId;
export const CursorPage = feature.Page;
export const cursorFeatureManifest = feature.manifest;
