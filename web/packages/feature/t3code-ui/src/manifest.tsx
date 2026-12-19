import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { T3CodeIcon } from "./T3CodeIcon";

const feature = defineStandardPlatformFeature({
  id: "t3code",
  order: 32,
  defaultPinned: false,
  label: "T3 Code",
  description: "T3 Code Clerk 会话切号、Codex/Antigravity Provider 账号绑定、只读用量快照与隔离多开",
  keywords: ["t3", "t3code", "t3 code", "clerk", "provider"],
  icon: ({ size }) => <T3CodeIcon size={size} />,
});

export const T3CODE_ROUTE_ID = feature.routeId;
export const T3CodePage = feature.Page;
export const t3codeFeatureManifest = feature.manifest;
