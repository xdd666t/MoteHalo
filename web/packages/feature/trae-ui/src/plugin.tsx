import type { AIPlatformClientPlugin } from "@mote/ai-sdk";
import { maskIdentity } from "@mote/ai-sdk";
import { TraeAccountCard } from "./TraeAccountCard";
import { TraeDetailBody } from "./TraeDetailBody";
import { TraeIcon } from "./TraeIcon";
import {
  ActiveTraeSummary,
  FloatingTraeBody,
  TraeCheckinToolbarExtra,
  TraeLinkageSection,
  TraeRegionFilterExtra,
  TraeVariantPickerExtra,
} from "./TraeOverviewAndFloating";
import { formatTraeVariantLabel, isTraeCNVariant } from "./traeHelpers";
import type { TraePayload, TraeQuota, TraeSettings } from "./types";

export const traeAIPlugin: AIPlatformClientPlugin<TraePayload, TraeQuota, TraeSettings> = {
  id: "trae",
  displayName: "Trae",
  shortName: "Trae",
  route: "trae",
  brandColorLight: "#0EA5E9",
  brandColorDark: "#38BDF8",
  brandSoftBg: "rgba(14, 165, 233, 0.12)",
  usageMenuLabel: "Trae 用量分析",
  usagePriorBudgetFallback: (tier) => {
    const up = tier.trim().toUpperCase();
    if (up.includes("ULTRA")) return 120;
    if (up.includes("PRO") || up.includes("ENTERPRISE") || up.includes("TEAM")) return 40;
    return 10;
  },
  tierFilterOptions: [
    { value: "ULTRA", label: "ULTRA" },
    { value: "PRO", label: "PRO" },
    { value: "ENTERPRISE", label: "企业版" },
    { value: "FREE", label: "FREE" },
  ],
  shortHint: "四变体",
  localImportDesc:
    "自动使用 ByteCrypto 解密读取本机 Trae 国内版 / 国际版 / SOLO 四变体 storage.json 登录态，导入后自动同步配额与 CN 签到状态。",
  tokenImportPlaceholder:
    "粘贴 Trae storage.json 凭据、token / refresh_token 或 JSON 对象/数组（按上方变体归属）",
  oauthButtonLabel: "Trae 网页授权登录",
  isolationHint:
    "支持四变体独立目录隔离多开 + 粘性设备指纹 + 代理回环桥；切号仅作用同变体实例，互不串写。",
  instanceVariantOptions: [
    { value: "", label: "跟随绑定账号渠道（默认）" },
    { value: "trae_cn", label: "Trae CN（国内版）" },
    { value: "trae", label: "Trae（国际版）" },
    { value: "trae_solo_cn", label: "Trae SOLO CN" },
    { value: "trae_solo", label: "Trae SOLO 国际" },
  ],
  supportsExtensionsIsolation: true,
  refreshProfileTags: ["四变体配额同步", "CN 每日签到", "按变体分区筛选"],
  refreshTransportDesc:
    "按账号变体路由至对应国内 / 国际 / SOLO 接口同步积分、Fast 请求与 USD 用量，CN 变体同步签到状态。",
  refreshSkipRuleDesc: "自动跳过需重新登录的失效账号。",
  checkinTabLabel: "Trae CN",
  autoGuardSwitchDesc: "自动按同变体优先从健康账号池择优切换",
  clientPathEntries: [
    { key: "trae_cn", label: "Trae CN（国内版）" },
    { key: "trae", label: "Trae（国际版）" },
    { key: "trae_solo_cn", label: "TRAE SOLO CN" },
    { key: "trae_solo", label: "TRAE SOLO（国际版）" },
  ],
  getDetailTitle: () => "Trae 账号与配额详情",
  order: 40,
  defaultPinned: false,
  renderIcon: (props) => <TraeIcon {...props} />,
  renderAccountCard: (ctx) => <TraeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { variant: "trae_cn" };
    const q = acc.quota;
    const variant = p.variant || acc.partitionKey || "trae_cn";
    const vLabel = formatTraeVariantLabel(variant);
    const chips = q?.hasUsage
      ? [{ label: vLabel, pct: q.creditsUnlimited ? 100 : q.remainingPercent }]
      : [];
    const rawIdentity = acc.identity || p.userId || p.nickname || acc.id;
    return {
      platform: "trae",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      planLabel: (q?.planLabel || p.planType || vLabel).toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.creditsUnlimited ? `${vLabel} · 无限制` : `${vLabel} · 待刷新`,
      warning: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      canRefresh: true,
      canCheckin: isTraeCNVariant(variant),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { variant: "trae_cn" };
    const q = acc.quota;
    const variant = p.variant || acc.partitionKey || "trae_cn";
    const vLabel = formatTraeVariantLabel(variant);
    const summary = q?.creditsUnlimited
      ? `${vLabel} · 无限制`
      : q?.hasUsage
        ? `${vLabel} · 剩余 ${q.remainingPercent}%`
        : `${vLabel} · 待刷新`;
    const rawIdentity = acc.identity || p.userId || p.nickname || acc.id;
    return {
      platform: "trae",
      id: acc.id,
      title: maskIdentity(p.nickname || acc.identity || p.userId, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (q?.planLabel || p.planType || vLabel).toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.creditsUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isTraeCNVariant(variant),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <TraeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveTraeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingTraeBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <TraeRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <TraeCheckinToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <TraeVariantPickerExtra ctx={ctx} allowAll />,
  renderImportAuthExtras: (ctx) => <TraeVariantPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <TraeVariantPickerExtra ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <TraeLinkageSection ctx={ctx} />,
};
