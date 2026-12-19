import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { MinimaxCodeAccountCard } from "./MinimaxCodeAccountCard";
import { MinimaxCodeDetailBody } from "./MinimaxCodeDetailBody";
import { MinimaxCodeIcon } from "./MinimaxCodeIcon";
import {
  ActiveMinimaxCodeSummary,
  FloatingMinimaxCodeBody,
  MinimaxCodeCheckinToolbarExtra,
  MinimaxCodePartitionPickerExtra,
  MinimaxCodeRegionFilterExtra,
} from "./MinimaxCodeOverviewAndFloating";
import {
  formatMinimaxRegionLabel,
  type MinimaxCodePayload,
  type MinimaxCodeQuota,
  type MinimaxCodeSettings,
} from "./types";

export const minimaxcodeAIPlugin: AIPlatformClientPlugin<
  MinimaxCodePayload,
  MinimaxCodeQuota,
  MinimaxCodeSettings
> = {
  id: "minimaxcode",
  displayName: "MiniMax Code",
  shortName: "MiniMax",
  route: "minimaxcode",
  brandColorLight: "#E11D48",
  brandColorDark: "#FB7185",
  brandSoftBg: "rgba(225, 29, 72, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "MAX", label: "Max" },
    { value: "PRO", label: "Pro" },
    { value: "PLUS", label: "Plus" },
    { value: "FREE", label: "Free" },
  ],
  shortHint: "CN / EN 双区 + 签到",
  localImportDesc:
    "扫描本机 ~/.minimax/auth/**/auth.json 凭据并自动拉取用户信息、套餐积分与每日签到状态。",
  tokenImportPlaceholder: "粘贴 MiniMax Code Access Token（按行分隔）或 Cockpit 导出 JSON",
  oauthButtonLabel: "MiniMax Code PKCE 设备码登录",
  isolationHint:
    "每个多开实例使用独立 MINIMAX_DATA_DIR 与 --data-dir 目录，自动重算 auth.json 记录键并同步写入 auth-state.json。",
  refreshProfileTags: ["PKCE S256 令牌续期", "CN / EN 套餐积分", "每日签到联动"],
  refreshTransportDesc:
    "令牌到期前自动经 /oauth2/token 续期，按所属区域拉取工作区套餐、积分包明细与签到状态。",
  refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
  checkinTabLabel: "MiniMax Code",
  autoGuardSwitchDesc: "按同区域（CN / EN）挑选套餐积分剩余比例最高的账号接管",
  clientPathEntries: [{ key: "minimaxcode", label: "MiniMax Code 客户端" }],
  order: 110,
  defaultPinned: false,
  renderIcon: (props) => <MinimaxCodeIcon {...props} />,
  renderAccountCard: (ctx) => <MinimaxCodeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { region: acc.partitionKey || "cn" };
    const q = acc.quota;
    const regLabel = formatMinimaxRegionLabel(p.region || acc.partitionKey);
    const rawIdentity = p.nickname || p.email || acc.displayName || acc.identity || acc.id;
    const chips = q?.hasUsage ? [{ label: regLabel, pct: q.remainingPercent }] : [];
    return {
      platform: "minimaxcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.hasUsage ? `${regLabel} · 剩余 ${q.remainingPercent}%` : `${regLabel} · 待刷新`,
      warning: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      canRefresh: true,
      canCheckin: true,
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { region: acc.partitionKey || "cn" };
    const q = acc.quota;
    const regLabel = formatMinimaxRegionLabel(p.region || acc.partitionKey);
    const rawIdentity = p.nickname || p.email || acc.displayName || acc.identity || acc.id;
    const summary = q?.hasUsage ? `${regLabel} · 剩余 ${q.remainingPercent}%` : `${regLabel} · 待刷新`;
    return {
      platform: "minimaxcode",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? q.remainingPercent : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: true,
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <MinimaxCodeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveMinimaxCodeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingMinimaxCodeBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <MinimaxCodeRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <MinimaxCodeCheckinToolbarExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <MinimaxCodePartitionPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <MinimaxCodePartitionPickerExtra ctx={ctx} />,
};
