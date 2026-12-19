import { defineStandardPlatformFeature } from "@motehalo/ai-workbench";
import { WorkBuddyIcon } from "./WorkBuddyIcon";

const feature = defineStandardPlatformFeature({
  id: "workbuddy",
  order: 16,
  defaultPinned: true,
  label: "WorkBuddy",
  description: "国内版个人/企业积分包到期预警、5.6+ 加密回写校验与每日自动签到",
  keywords: ["workbuddy", "wb", "积分", "签到", "tencent", "国内版"],
  icon: ({ size }) => <WorkBuddyIcon size={size} />,
});

export const WORKBUDDY_ROUTE_ID = feature.routeId;
export const WorkBuddyPage = feature.Page;
export const workbuddyFeatureManifest = feature.manifest;
