import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { CopilotAccountCard } from "./CopilotAccountCard";
import { CopilotDetailBody } from "./CopilotDetailBody";
import { CopilotIcon } from "./CopilotIcon";
import { CopilotLinkageSection } from "./CopilotLinkageSection";
import { ActiveCopilotSummary, FloatingCopilotBody } from "./CopilotOverviewAndFloating";
import type { CopilotPayload, CopilotQuota, CopilotSettings } from "./types";

export const copilotAIPlugin: AIPlatformClientPlugin<CopilotPayload, CopilotQuota, CopilotSettings> = {
  id: "copilot",
  displayName: "GitHub Copilot",
  shortName: "Copilot",
  route: "copilot",
  brandColorLight: "#0969DA",
  brandColorDark: "#58A6FF",
  brandSoftBg: "rgba(9, 105, 218, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "Enterprise" },
    { value: "BUSINESS", label: "Business" },
    { value: "PRO+", label: "Pro+" },
    { value: "PRO", label: "Pro" },
    { value: "FREE", label: "Free" },
  ],
  shortHint: "VS Code",
  localImportDesc:
    "自动解密读取本机 VS Code state.vscdb 中的 GitHub 登录会话，导入后即时拉取 Premium / Chat / Inline 配额。",
  tokenImportPlaceholder: "粘贴 GitHub OAuth Token (gho_/ghu_/ghp_) 或 Cockpit 导出的 JSON 对象/数组",
  oauthButtonLabel: "GitHub 设备码登录授权",
  isolationHint:
    "独立 --user-data-dir + VS Code Electron SafeStorage 加密回写 + 代理回环桥；切号停机自动回采最新 Token。",
  supportsExtensionsIsolation: true,
  refreshProfileTags: ["Premium 高级请求", "Chat / Inline 配额", "周期重置追踪"],
  refreshTransportDesc:
    "直连 GitHub 官方 copilot_internal/v2/token 与 /user 接口刷新订阅计划、高级模型配额与重置日期。",
  refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
  autoGuardSwitchDesc: "自动跳过需重登账号，挑选剩余配额最高账号接管 VS Code",
  clientPathEntries: [{ key: "copilot", label: "VS Code" }],
  order: 80,
  defaultPinned: false,
  renderIcon: (props) => <CopilotIcon {...props} />,
  renderAccountCard: (ctx) => <CopilotAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.githubLogin || acc.identity || acc.id;
    const chips = q?.hasUsage
      ? [
          {
            label: q.premium?.hasData ? "高级" : "配额",
            pct: q.isUnlimited ? 100 : q.premium?.hasData ? q.premium.percentage : q.remainingPercent,
          },
        ]
      : [];
    return {
      platform: "copilot",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited ? "无限制" : q?.hasUsage ? `剩余 ${q.remainingPercent}%` : "待刷新",
      warning: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.githubLogin || acc.identity || acc.id;
    const summary = q?.isUnlimited
      ? "无限制"
      : q?.hasUsage
        ? `剩余 ${q.remainingPercent}%`
        : "待刷新";
    return {
      platform: "copilot",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <CopilotDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCopilotSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCopilotBody ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <CopilotLinkageSection ctx={ctx} />,
};
