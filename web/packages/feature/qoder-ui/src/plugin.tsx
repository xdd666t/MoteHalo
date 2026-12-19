import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { QoderAccountCard } from "./QoderAccountCard";
import { QoderDetailBody } from "./QoderDetailBody";
import { QoderIcon } from "./QoderIcon";
import {
  ActiveQoderSummary,
  FloatingQoderBody,
  QoderChannelPickerExtra,
  QoderCheckinToolbarExtra,
  QoderRegionFilterExtra,
} from "./QoderOverviewAndFloating";
import { formatQoderChannelLabel, isQoderCNChannel } from "./qoderHelpers";
import type { QoderPayload, QoderQuota, QoderSettings } from "./types";

export const qoderAIPlugin: AIPlatformClientPlugin<QoderPayload, QoderQuota, QoderSettings> = {
  id: "qoder",
  displayName: "Qoder",
  shortName: "Qoder",
  route: "qoder",
  brandColorLight: "#EA580C",
  brandColorDark: "#FB923C",
  brandSoftBg: "rgba(234, 88, 12, 0.12)",
  usageMenuLabel: "Qoder 用量分析",
  usagePriorBudgetFallback: (tier) => {
    const up = tier.trim().toUpperCase();
    if (up.includes("ULTRA")) return 150;
    if (up.includes("PRO") || up.includes("ENTERPRISE") || up.includes("TEAM")) return 60;
    return 15;
  },
  tierFilterOptions: [
    { value: "ULTRA", label: "ULTRA" },
    { value: "PRO", label: "PRO" },
    { value: "ENTERPRISE", label: "企业版" },
    { value: "TRIAL", label: "试用版" },
    { value: "FREE", label: "FREE" },
  ],
  shortHint: "双渠道隔离",
  localImportDesc:
    "按所选渠道（国内版 / 国际版）严格隔离解密本机 Qoder IDE / Desktop / CLI 凭据，绝不跨渠道混用或覆盖。",
  tokenImportPlaceholder: "粘贴 Qoder token / refresh_token 或 JSON 对象/数组（将严格归属上方所选渠道）",
  oauthButtonLabel: "Qoder 授权登录",
  isolationHint:
    "国内/国际双渠道严格隔离多开 + 独立 user-data-dir + 本地态引导；停机自动回采最新 Token，严禁跨渠道混写。",
  instanceVariantOptions: [
    { value: "", label: "跟随绑定账号渠道（默认）" },
    { value: "qoder_cn", label: "Qoder CN（国内版）" },
    { value: "qoder", label: "Qoder（国际版）" },
  ],
  supportsExtensionsIsolation: true,
  supportsLocalStateBootstrap: true,
  refreshProfileTags: ["双渠道严格隔离", "套餐与加量包双桶", "CN 活动签到"],
  refreshTransportDesc:
    "严格按渠道域名（qoder.cn / qoder.com）隔离查询套餐积分桶、加量包与活动签到状态，防跨渠道污染。",
  refreshSkipRuleDesc: "自动跳过需重新登录或渠道不匹配的账号。",
  checkinTabLabel: "Qoder CN",
  autoGuardSwitchDesc: "自动遵守国内/国际严格渠道隔离，仅从同渠道健康账号池择优接管",
  clientPathEntries: [
    { key: "qoder_cn", label: "Qoder CN 客户端" },
    { key: "qoder_cn_ide", label: "Qoder CN IDE" },
    { key: "qoder_cn_cli", label: "Qoder CN CLI (qoderclicn)" },
    { key: "qoder", label: "Qoder 国际版" },
    { key: "qoder_cli", label: "Qoder CLI (qodercli)" },
  ],
  order: 50,
  defaultPinned: false,
  renderIcon: (props) => <QoderIcon {...props} />,
  renderAccountCard: (ctx) => <QoderAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { channel: "qoder_cn" };
    const q = acc.quota;
    const channel = p.channel || acc.partitionKey || "qoder_cn";
    const chLabel = formatQoderChannelLabel(channel);
    const chips = q?.hasUsage ? [{ label: chLabel, pct: q.remainingPercent }] : [];
    const rawIdentity = acc.identity || p.userId || p.displayName || acc.id;
    return {
      platform: "qoder",
      id: acc.id,
      title: maskIdentity(p.displayName || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      planLabel: (q?.planTag || p.planType || chLabel).toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: `${chLabel} · 待刷新`,
      warning: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      canRefresh: true,
      canCheckin: isQoderCNChannel(channel),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { channel: "qoder_cn" };
    const q = acc.quota;
    const channel = p.channel || acc.partitionKey || "qoder_cn";
    const chLabel = formatQoderChannelLabel(channel);
    const summary = q?.hasUsage ? `${chLabel} · 剩余 ${q.remainingPercent}%` : `${chLabel} · 待刷新`;
    const rawIdentity = acc.identity || p.userId || p.displayName || acc.id;
    return {
      platform: "qoder",
      id: acc.id,
      title: maskIdentity(p.displayName || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (q?.planTag || p.planType || chLabel).toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? q.remainingPercent : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isQoderCNChannel(channel),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <QoderDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveQoderSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingQoderBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <QoderRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <QoderCheckinToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <QoderChannelPickerExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <QoderChannelPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <QoderChannelPickerExtra ctx={ctx} />,
};
