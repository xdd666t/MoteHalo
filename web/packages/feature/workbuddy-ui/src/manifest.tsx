import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { WorkBuddyIcon } from "./WorkBuddyIcon";

const feature = defineStandardPlatformFeature({
  id: "workbuddy",
  order: 16,
  defaultPinned: true,
  label: "WorkBuddy",
  get description() {
    return t("workbuddy:manifest.description");
  },
  // @i18n-ignore: bilingual command palette search keywords
  keywords: ["workbuddy", "wb", "积分", "credits", "签到", "checkin", "tencent", "国内版", "cn"],
  icon: ({ size }) => <WorkBuddyIcon size={size} />,
});

export const WORKBUDDY_ROUTE_ID = feature.routeId;
export const WorkBuddyPage = feature.Page;
export const workbuddyFeatureManifest = feature.manifest;
