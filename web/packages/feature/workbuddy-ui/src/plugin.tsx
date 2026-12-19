import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { formatCredits, maskIdentity } from "@motehalo/ai-sdk";
import { WorkBuddyAccountCard } from "./WorkBuddyAccountCard";
import { WorkBuddyDetailBody } from "./WorkBuddyDetailBody";
import { WorkBuddyIcon } from "./WorkBuddyIcon";
import {
  ActiveWorkBuddySummary,
  FloatingWorkBuddyBody,
  WorkBuddyAutoGuardSection,
  WorkBuddyLinkageSection,
  WorkBuddyPartitionPickerExtra,
  WorkBuddyRegionFilterExtra,
  WorkBuddyToolbarExtra,
} from "./WorkBuddyOverviewAndFloating";
import {
  isWorkBuddyCN,
  type WorkBuddyPayload,
  type WorkBuddyQuota,
  type WorkBuddySettings,
} from "./types";

export const workbuddyAIPlugin: AIPlatformClientPlugin<
  WorkBuddyPayload,
  WorkBuddyQuota,
  WorkBuddySettings
> = {
  id: "workbuddy",
  displayName: "WorkBuddy",
  shortName: "WB",
  route: "workbuddy",
  brandColorLight: "#D97706",
  brandColorDark: "#FBBF24",
  brandSoftBg: "rgba(217, 119, 6, 0.12)",
  usageMenuLabel: "WorkBuddy 用量分析",
  usagePriorBudgetFallback: (tier) => {
    const up = tier.trim().toUpperCase();
    if (up.includes("ULTRA") || up.includes("旗舰") || up.includes("ENTERPRISE") || up.includes("企业")) {
      return 120;
    }
    if (up.includes("PRO") || up.includes("专业")) {
      return 45;
    }
    return 15;
  },
  tierFilterOptions: [
    { value: "ULTRA", label: "旗舰版 / ULTRA" },
    { value: "PRO", label: "专业版 / PRO" },
    { value: "ENTERPRISE", label: "企业版" },
    { value: "TRIAL", label: "试用版" },
    { value: "FREE", label: "免费版" },
  ],
  shortHint: "国内 / 国际双版",
  localImportDesc:
    "自动解密读取 workbuddy-desktop.info（国内版）与 workbuddy-desktop-ai.info（国际版），支持 5.6+ 字段加密与旧版 state.vscdb 回退。",
  tokenImportPlaceholder: "粘贴 WorkBuddy Access Token 或 workbuddy-desktop(-ai).info JSON 内容",
  oauthButtonLabel: "WorkBuddy 扫码 / 网页登录",
  isolationHint:
    "支持国内版与国际版（WorkBuddy AI）双区隔离多开 + 代理绑定 + 粘性设备指纹；停机自动回采最新 Token，严禁跨区混写。",
  instanceVariantOptions: [
    { value: "", label: "跟随绑定账号版本（默认）" },
    { value: "cn", label: "WorkBuddy（国内版）" },
    { value: "workbuddy_ai", label: "WorkBuddy AI（国际版）" },
  ],
  refreshProfileTags: ["国内/国际双版积分包", "24h 临期预警", "CN 每日错峰签到"],
  refreshTransportDesc:
    "按版本严格隔离拉取国内版（copilot.tencent.com）与国际版（workbuddy.ai）积分包明细；国内版同步每日签到状态。",
  refreshSkipRuleDesc: "自动跳过需重新登录的失效账号。",
  checkinTabLabel: "WorkBuddy",
  clientPathEntries: [
    { key: "workbuddy", label: "WorkBuddy 国内版" },
    { key: "workbuddy_ai", label: "WorkBuddy AI 国际版" },
  ],
  order: 30,
  defaultPinned: true,
  renderIcon: (props) => <WorkBuddyIcon {...props} />,
  renderAccountCard: (ctx) => <WorkBuddyAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const creditsText = q?.unlimited
      ? "无限制"
      : q?.hasTotalLeft
        ? `${formatCredits(q.totalLeft)} 积分${(q.expiring24h ?? 0) > 0 ? ` · 临期 ${formatCredits(q.expiring24h)}` : ""}`
        : "待刷新";
    const rawIdentity = acc.identity || p.uid || p.nickname || acc.id;
    const isCN = isWorkBuddyCN(p.partition || acc.partitionKey, p.domain);
    return {
      platform: "workbuddy",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.uid, ctx.privacyMode),
      rawIdentity,
      planLabel: q?.planLabel || "待刷新",
      isActive: ctx.isActive,
      chips: [],
      creditsText,
      warning: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      canRefresh: true,
      canCheckin: isCN,
      checkedInToday: isCN ? p.checkin?.checkedInToday : undefined,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isCN = isWorkBuddyCN(p.partition || acc.partitionKey, p.domain);
    const baseText = q?.unlimited
      ? "无限制"
      : q?.hasTotalLeft
        ? `剩余 ${formatCredits(q.totalLeft)} 积分`
        : "待刷新";
    const expText =
      q && (q.expiring24h ?? 0) > 0 ? ` · 24h到期 ${formatCredits(q.expiring24h)}` : "";
    const rawIdentity = acc.identity || p.uid || p.nickname || acc.id;
    return {
      platform: "workbuddy",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.uid, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: q?.planLabel || "待刷新",
      quotaSummary: baseText + expText,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isCN,
      checkedInToday: isCN ? p.checkin?.checkedInToday : undefined,
    };
  },
  renderDetailBody: (ctx) => <WorkBuddyDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveWorkBuddySummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingWorkBuddyBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <WorkBuddyRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <WorkBuddyToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <WorkBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <WorkBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <WorkBuddyPartitionPickerExtra ctx={ctx} />,
  renderAutoGuardSection: (ctx) => <WorkBuddyAutoGuardSection ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <WorkBuddyLinkageSection ctx={ctx} />,
};
