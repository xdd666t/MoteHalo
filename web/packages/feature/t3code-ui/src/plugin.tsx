import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { T3CodeAccountCard } from "./T3CodeAccountCard";
import { T3CodeDetailBody } from "./T3CodeDetailBody";
import { T3CodeIcon } from "./T3CodeIcon";
import {
  ActiveT3CodeSummary,
  FloatingT3CodeBody,
  T3CodeToolbarExtra,
} from "./T3CodeOverviewAndFloating";
import type { T3CodePayload, T3CodeQuota, T3CodeSettings } from "./types";

export const t3codeAIPlugin: AIPlatformClientPlugin<T3CodePayload, T3CodeQuota, T3CodeSettings> = {
  id: "t3code",
  displayName: "T3 Code",
  shortName: "T3 Code",
  route: "t3code",
  brandColorLight: "#7C3AED",
  brandColorDark: "#A78BFA",
  brandSoftBg: "rgba(124, 58, 237, 0.12)",
  shortHint: "Clerk 会话 + Provider 绑定",
  localImportDesc: "扫描本机 ~/.t3/userdata/clerk/clerk-tokens.json 中的 Clerk 会话凭据并自动导入。",
  tokenImportPlaceholder: "粘贴 T3 Code Clerk JWT（按行分隔）、clerk-tokens.json 或导出 JSON",
  isolationHint: "每个多开实例使用独立 T3CODE_HOME 目录隔离 Clerk 会话与 Provider 配置。",
  refreshProfileTags: ["Clerk JWT 校验", "Provider 状态汇总", "只读用量快照"],
  refreshTransportDesc: "本地解析 Clerk JWT 有效期并只读扫描 T3 Code Provider 绑定与缓存快照。",
  refreshSkipRuleDesc: "仅本地离线解析，不向外部服务器发送敏感凭据。",
  clientPathEntries: [{ key: "t3code", label: "T3 Code 客户端" }],
  order: 115,
  defaultPinned: false,
  renderIcon: (props) => <T3CodeIcon {...props} />,
  renderAccountCard: (ctx) => <T3CodeAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.name || p.email || acc.displayName || acc.identity || acc.id;
    return {
      platform: "t3code",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "CLERK").toUpperCase(),
      isActive: ctx.isActive,
      chips: [],
      creditsText: q?.totalProviders ? `Provider ${q.boundProviders ?? 0}/${q.totalProviders}` : "Clerk 会话",
      warning: acc.requiresReauth ? acc.reauthReason || "需重导" : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const rawIdentity = p.name || p.email || acc.displayName || acc.identity || acc.id;
    return {
      platform: "t3code",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "CLERK").toUpperCase(),
      quotaSummary: q?.totalProviders ? `Provider ${q.boundProviders ?? 0}/${q.totalProviders}` : "Clerk 会话",
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重导" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <T3CodeDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveT3CodeSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingT3CodeBody ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <T3CodeToolbarExtra ctx={ctx} />,
};
