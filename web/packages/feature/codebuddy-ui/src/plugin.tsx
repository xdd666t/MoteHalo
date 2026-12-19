import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { maskIdentity } from "@motehalo/ai-sdk";
import { CodeBuddyAccountCard } from "./CodeBuddyAccountCard";
import { CodeBuddyDetailBody } from "./CodeBuddyDetailBody";
import { CodeBuddyIcon } from "./CodeBuddyIcon";
import { CodeBuddyLinkageSection } from "./CodeBuddyLinkageSection";
import {
  ActiveCodeBuddySummary,
  CodeBuddyCheckinToolbarExtra,
  CodeBuddyPartitionPickerExtra,
  CodeBuddyRegionFilterExtra,
  FloatingCodeBuddyBody,
} from "./CodeBuddyOverviewAndFloating";
import {
  formatCodeBuddyPartitionLabel,
  isCodeBuddyCN,
  type CodeBuddyPayload,
  type CodeBuddyQuota,
  type CodeBuddySettings,
} from "./types";

export const codebuddyAIPlugin: AIPlatformClientPlugin<CodeBuddyPayload, CodeBuddyQuota, CodeBuddySettings> = {
  id: "codebuddy",
  displayName: "CodeBuddy",
  shortName: "CodeBuddy",
  route: "codebuddy",
  brandColorLight: "#0052D9",
  brandColorDark: "#4F8CFF",
  brandSoftBg: "rgba(0, 82, 217, 0.12)",
  tierFilterOptions: [
    { value: "ENTERPRISE", label: "企业版" },
    { value: "TEAM", label: "Team" },
    { value: "PRO", label: "Pro" },
    { value: "TRIAL", label: "体验版" },
    { value: "FREE", label: "Free" },
  ],
  shortHint: "国内/国际双区",
  localImportDesc:
    "按所选分区（CodeBuddy CN / 国际版）独立解密本机 state.vscdb 凭据，绝不跨区覆盖。",
  tokenImportPlaceholder: "粘贴 CodeBuddy Access Token、uid+token 或 Cockpit 导出 JSON",
  oauthButtonLabel: "CodeBuddy 授权登录",
  isolationHint:
    "国内版（CodeBuddy CN）与国际版（CodeBuddy）独立 --user-data-dir 与 SecretStorage 加密写入，禁止跨区混写。",
  instanceVariantOptions: [
    { value: "", label: "跟随绑定账号分区（默认）" },
    { value: "codebuddy_cn", label: "CodeBuddy CN（国内版）" },
    { value: "codebuddy", label: "CodeBuddy（国际版）" },
  ],
  supportsExtensionsIsolation: true,
  supportsLocalStateBootstrap: true,
  supportsCliInstance: true,
  cliInstanceLabel: "CodeBuddy CLI",
  launchCliCommand: "codebuddy",
  refreshProfileTags: ["CN / Global 严格隔离", "个人资源包 & 企业用量", "CN 每日签到"],
  refreshTransportDesc:
    "严格按分区域名（codebuddy.cn / codebuddy.ai）刷新令牌、查询资源包或企业用量；国内版额外同步每日签到状态。",
  refreshSkipRuleDesc: "自动跳过需重新授权或已停用的账号。",
  checkinTabLabel: "CodeBuddy CN",
  autoGuardSwitchDesc: "严格遵守国内/国际分区隔离，仅在同分区账号池内择优切号接管",
  clientPathEntries: [
    { key: "codebuddy_cn", label: "CodeBuddy CN" },
    { key: "codebuddy", label: "CodeBuddy 国际版" },
    { key: "codebuddy_cli", label: "CodeBuddy Code CLI (cbc)" },
  ],
  order: 100,
  defaultPinned: false,
  renderIcon: (props) => <CodeBuddyIcon {...props} />,
  renderAccountCard: (ctx) => <CodeBuddyAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? { partition: acc.partitionKey || "codebuddy_cn" };
    const q = acc.quota;
    const part = p.partition || acc.partitionKey || "codebuddy_cn";
    const partLabel = formatCodeBuddyPartitionLabel(part);
    const rawIdentity = p.nickname || p.email || acc.identity || acc.id;
    const chips = q?.hasUsage ? [{ label: partLabel, pct: q.isUnlimited ? 100 : q.remainingPercent }] : [];
    return {
      platform: "codebuddy",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: q?.isUnlimited ? "无限制" : q?.hasUsage ? `${partLabel} · 剩余 ${q.remainingPercent}%` : `${partLabel} · 待刷新`,
      warning: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      canRefresh: true,
      canCheckin: isCodeBuddyCN(part),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? { partition: acc.partitionKey || "codebuddy_cn" };
    const q = acc.quota;
    const part = p.partition || acc.partitionKey || "codebuddy_cn";
    const partLabel = formatCodeBuddyPartitionLabel(part);
    const rawIdentity = p.nickname || p.email || acc.identity || acc.id;
    const summary = q?.isUnlimited
      ? `${partLabel} · 无限制`
      : q?.hasUsage
        ? `${partLabel} · 剩余 ${q.remainingPercent}%`
        : `${partLabel} · 待刷新`;
    return {
      platform: "codebuddy",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (acc.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasUsage ? (q.isUnlimited ? 100 : q.remainingPercent) : undefined,
      statusWarn: acc.requiresReauth ? acc.reauthReason || "需重登" : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
      canCheckin: isCodeBuddyCN(part),
      checkedInToday: p.checkin?.checkedInToday,
    };
  },
  renderDetailBody: (ctx) => <CodeBuddyDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCodeBuddySummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCodeBuddyBody ctx={ctx} />,
  renderToolbarAfterFilterExtra: (ctx) => <CodeBuddyRegionFilterExtra ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <CodeBuddyCheckinToolbarExtra ctx={ctx} />,
  renderImportLocalExtras: (ctx) => <CodeBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <CodeBuddyPartitionPickerExtra ctx={ctx} />,
  renderImportTokenExtras: (ctx) => <CodeBuddyPartitionPickerExtra ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <CodeBuddyLinkageSection ctx={ctx} />,
};
