import type { AIPlatformClientPlugin } from "@mote/ai-sdk";
import { maskIdentity } from "@mote/ai-sdk";
import { ZCodeAccountCard } from "./ZCodeAccountCard";
import { ZCodeDetailBody } from "./ZCodeDetailBody";
import { ZCodeIcon } from "./ZCodeIcon";
import {
  ActiveZCodeSummary,
  FloatingZCodeBody,
  ZCodeAuthExtras,
  ZCodePartitionPickerExtra,
  ZCodeProviderFilterExtra,
} from "./ZCodeOverviewAndFloating";
import {
  formatZCodeProviderLabel,
  type ZCodePayload,
  type ZCodeQuota,
  type ZCodeSettings,
} from "./types";

export const zcodeAIPlugin: AIPlatformClientPlugin<ZCodePayload, ZCodeQuota, ZCodeSettings> = {
  id: "zcode",
  displayName: "ZCode",
  shortName: "ZCode",
  route: "zcode",
  brandColorLight: "#4F46E5",
  brandColorDark: "#818CF8",
  brandSoftBg: "rgba(79, 70, 229, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "TEAM", label: "Team" },
    { value: "MAX", label: "Max" },
    { value: "PRO", label: "Pro" },
    { value: "START", label: "Start" },
    { value: "FREE", label: "Free" },
    { value: "API_KEY", label: "API Key" },
  ],
  shortHint: "BigModel / Z.ai",
  localImportDesc:
    "自动解密本机 ~/.zcode/v2/credentials.json（支持 enc:v1 与 enc:v2）并扫描 config.json 内已托管的 API Key。",
  tokenImportPlaceholder: "粘贴 ZCode Cockpit 导出 JSON、credentials.json 或带 zcode_jwt_token 的对象",
  oauthButtonLabel: "ZCode 内置窗口一键授权",
  oauthNote: "默认弹出内置无痕窗口自动拦截 zcode:// 回调并同步账号，也可点击「复制授权链接」到外部浏览器登录后手动粘贴回调链接",
  isolationHint:
    "每个 ZCode 多开实例独占 electron/session 与 data/.zcode/v2 目录，并通过 ZCODE_* 环境变量严格隔离。",
  refreshProfileTags: ["BigModel / Z.ai 双区", "个人账单 & Team MCP 配额", "AES-256-GCM 凭据加密"],
  refreshTransportDesc:
    "使用 ZCode 会话 JWT 查询个人 billing/balance 或 BigModel Team MCP 用量；API Key 账号自动跳过远端刷新。",
  refreshSkipRuleDesc: "自动跳过 API Key 模式账号与需重新授权的账号。",
  autoGuardSwitchDesc: "严格在同服务分区（BigModel / Z.ai）内挑选剩余配额最高 OAuth 账号接管",
  clientPathEntries: [{ key: "zcode", label: "ZCode 客户端" }],
  getDetailTitle: () => "ZCode 分区与配额详情",
  order: 105,
  defaultPinned: false,
  renderIcon: (props) => <ZCodeIcon {...props} />,
  renderAccountCard: (ctx) => <ZCodeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { provider: acc.partitionKey || "bigmodel" };
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const provLabel = formatZCodeProviderLabel(p.provider || acc.partitionKey);
    const rawIdentity = p.displayName || p.email || acc.displayName || acc.identity || acc.id;
    const chips = !isApiKey && q?.hasUsage ? [{ label: provLabel, pct: q.remainingPercent }] : [];
    return {
      platform: "zcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: isApiKey ? "API KEY" : (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: isApiKey
        ? `${provLabel} · API Key`
        : q?.hasUsage
          ? `${provLabel} · 剩余 ${q.remainingPercent}%`
          : `${provLabel} · 待刷新`,
      warning: !isApiKey ? (acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError) : undefined,
      canRefresh: !isApiKey,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { provider: acc.partitionKey || "bigmodel" };
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const provLabel = formatZCodeProviderLabel(p.provider || acc.partitionKey);
    const rawIdentity = p.displayName || p.email || acc.displayName || acc.identity || acc.id;
    const summary = isApiKey
      ? `${provLabel} · API Key`
      : q?.hasUsage
        ? `${provLabel} · 剩余 ${q.remainingPercent}%`
        : `${provLabel} · 待刷新`;
    return {
      platform: "zcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: isApiKey ? "API KEY" : (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: !isApiKey && q?.hasUsage ? q.remainingPercent : undefined,
      statusWarn: !isApiKey ? (acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError) : undefined,
      isActive: ctx.isActive,
      canRefresh: !isApiKey,
    };
  },
  renderDetailBody: (ctx) => <ZCodeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveZCodeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingZCodeBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <ZCodeProviderFilterExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <ZCodeAuthExtras ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <ZCodePartitionPickerExtra ctx={ctx} />,
};
