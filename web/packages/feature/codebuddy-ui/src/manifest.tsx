import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { CodeBuddyIcon } from "./CodeBuddyIcon";

const feature = defineStandardPlatformFeature({
  id: "codebuddy",
  order: 29,
  defaultPinned: false,
  label: "CodeBuddy",
  get description() {
    return t("codebuddy:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["codebuddy", "codebuddy cn", "tencent", "genie", "ide", "签到", "checkin"],
  icon: ({ size }) => <CodeBuddyIcon size={size} />,
});

export const CODEBUDDY_ROUTE_ID = feature.routeId;
export const CodeBuddyPage = feature.Page;
export const codebuddyFeatureManifest = feature.manifest;
