import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { GrokAccountCard } from "./GrokAccountCard";
import { GrokDetailBody } from "./GrokDetailBody";
import { GrokIcon } from "./GrokIcon";
import { GrokLinkageSection } from "./GrokLinkageSection";
import { ActiveGrokSummary, FloatingGrokBody, GrokApiKeyExtra } from "./GrokOverviewAndFloating";
import type { GrokPayload, GrokQuota, GrokSettings } from "./types";

export const grokAIPlugin: AIPlatformClientPlugin<GrokPayload, GrokQuota, GrokSettings> = {
  id: "grok",
  displayName: "Grok CLI",
  shortName: "Grok",
  route: "grok",
  brandColorLight: "#18181B",
  brandColorDark: "#F4F4F5",
  brandSoftBg: "rgba(113, 113, 122, 0.14)",
  tierFilterOptions: [
    { value: "HEAVY", label: "Heavy" },
    { value: "SUPERGROK", label: "SuperGrok" },
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "TEAM", label: "Team" },
    { value: "PRO", label: "Pro" },
    { value: "FREE", label: "Free" },
    { value: "API_KEY", label: "API Key" },
  ],
  shortHint: "xAI OIDC / API Key",
  localImportDesc:
    "扫描本机 ~/.grok/auth.json 注册表凭据，导入后即时拉取 xAI 账单周期剩余额度与任务配额。",
  tokenImportPlaceholder: "粘贴 ~/.grok/auth.json、Cockpit 导出 JSON 或 xai- 开头的 API Key",
  oauthButtonLabel: "xAI OIDC 设备码授权登录",
  isolationHint:
    "独立 GROK_HOME 隔离目录 + 终端多开；API Key 账号通过 XAI_API_KEY 环境变量注入，密钥绝不写入 config.toml。",
  refreshProfileTags: ["xAI OIDC 自动续期", "账单 / 任务配额", "GROK_HOME 终端多开"],
  refreshTransportDesc: "自动在 OIDC 令牌到期前 5 分钟续期，并拉取 cli-chat-proxy 账单额度与订阅状态。",
  refreshSkipRuleDesc: "自动跳过 API Key 模式账号与需重新授权的账号。",
  autoGuardSwitchDesc: "自动跳过 API Key 与需重登账号，挑选周期剩余额度比例最高账号接管",
  clientPathEntries: [{ key: "grok", label: "Grok CLI" }],
  order: 95,
  defaultPinned: false,
  renderIcon: (props) => <GrokIcon {...props} />,
  renderAccountCard: (ctx) => <GrokAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const rawIdentity = acc.displayName || p.email || acc.identity || acc.id;
    const chips = !isApiKey && q?.hasUsage ? [{ label: "额度", pct: q.remainingPercent }] : [];
    return {
      platform: "grok",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: isApiKey ? "API KEY" : (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: isApiKey ? "API Key" : q?.hasUsage ? `剩余 ${q.remainingPercent}%` : "待刷新",
      warning: !isApiKey ? (acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError) : undefined,
      canRefresh: !isApiKey,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isApiKey = p.authMode === "api_key";
    const rawIdentity = acc.displayName || p.email || acc.identity || acc.id;
    const summary = isApiKey ? "API Key" : q?.hasUsage ? `剩余 ${q.remainingPercent}%` : "待刷新";
    return {
      platform: "grok",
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
  renderDetailBody: (ctx) => <GrokDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveGrokSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingGrokBody ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <GrokApiKeyExtra ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <GrokLinkageSection ctx={ctx} />,
};
