import type { AIPlatformClientPlugin } from "@motehalo/ai-sdk";
import { formatCredits, maskIdentity } from "@motehalo/ai-sdk";
import { KiroAccountCard } from "./KiroAccountCard";
import { KiroCreditsLedgerTab } from "./KiroCreditsLedgerTab";
import { KiroDetailBody } from "./KiroDetailBody";
import { KiroIcon } from "./KiroIcon";
import { ActiveKiroSummary, FloatingKiroBody, KiroOAuthConfigExtra } from "./KiroOverviewAndFloating";
import type { KiroPayload, KiroQuota, KiroSettings } from "./types";

export const kiroAIPlugin: AIPlatformClientPlugin<KiroPayload, KiroQuota, KiroSettings> = {
  id: "kiro",
  displayName: "Kiro",
  shortName: "Kiro",
  route: "kiro",
  brandColorLight: "#7C3AED",
  brandColorDark: "#A78BFA",
  brandSoftBg: "rgba(124, 58, 237, 0.12)",
  usageMenuLabel: "Kiro Credits 扣减账本",
  defaultUsageMetricMode: "credits_ledger",
  tierFilterOptions: [
    { value: "PRO", label: "PRO / PRO+" },
    { value: "ENTERPRISE", label: "Enterprise / Power" },
    { value: "TRIAL", label: "Free Trial" },
    { value: "FREE", label: "FREE" },
  ],
  shortHint: "Social / IdC",
  localImportDesc:
    "自动读取 ~/.aws/sso/cache/kiro-auth-token.json、IdC 设备凭据与 Kiro state.vscdb，导入后查询 Prompt Credits 与封禁状态。",
  tokenImportPlaceholder: "粘贴 ~/.aws/sso/cache/kiro-auth-token.json、refreshToken 或 JSON 对象/数组",
  oauthButtonLabel: "Kiro 浏览器登录授权",
  isolationHint:
    "独立 --user-data-dir + 粘性设备指纹 + 加密代理回环桥；自动跳过上游暂停账号，停机回采最新 SSO 缓存令牌。",
  supportsExtensionsIsolation: true,
  refreshProfileTags: ["Prompt Credits 账本", "Bonus / Trial 追踪", "暂停账号熔断"],
  refreshTransportDesc:
    "调用 Get-Usage-Limits 刷新 Prompt Credits / Bonus 剩余并按增量沉淀至 Credits 扣减账本。",
  refreshSkipRuleDesc: "自动跳过上游已暂停（TemporarilySuspended）与需重新授权的账号。",
  autoGuardSwitchDesc: "自动跳过封禁/需重登账号，挑选剩余配额最高账号接管",
  clientPathEntries: [{ key: "kiro", label: "Kiro" }],
  order: 60,
  defaultPinned: false,
  renderIcon: (props) => <KiroIcon {...props} />,
  renderAccountCard: (ctx) => <KiroAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isBanned = acc.status === "banned" || acc.status === "disabled";
    const chips = q?.hasCredits
      ? [
          {
            label: "Credits",
            pct: q.remainingPercent,
            hint: `${formatCredits(q.creditsRemaining)}/${formatCredits(q.creditsTotal)}`,
          },
        ]
      : [];
    const rawIdentity = acc.identity || p.userId || acc.id;
    return {
      platform: "kiro",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: (q?.planName || q?.planTier || "FREE").toUpperCase(),
      isActive: ctx.isActive,
      chips,
      creditsText: isBanned ? "已暂停" : "待刷新",
      warning: isBanned
        ? p.statusReason || "账号已暂停"
        : acc.requiresReauth
          ? acc.reauthReason || "需重登"
          : acc.quotaError,
      canRefresh: true,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isBanned = acc.status === "banned" || acc.status === "disabled";
    const summary = isBanned
      ? "账号已暂停"
      : q?.hasCredits
        ? `${formatCredits(q.creditsRemaining)} / ${formatCredits(q.creditsTotal)} Credits (${q.remainingPercent}%)`
        : "待刷新";
    const rawIdentity = acc.identity || p.userId || acc.id;
    return {
      platform: "kiro",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: (q?.planName || q?.planTier || "FREE").toUpperCase(),
      quotaSummary: summary,
      quotaPercent: q?.hasCredits ? q.remainingPercent : undefined,
      statusWarn: isBanned
        ? p.statusReason || "账号已暂停"
        : acc.requiresReauth
          ? acc.reauthReason || "需重登"
          : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: true,
    };
  },
  renderDetailBody: (ctx) => <KiroDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveKiroSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingKiroBody ctx={ctx} />,
  renderImportAuthExtras: (ctx) => <KiroOAuthConfigExtra ctx={ctx} />,
  renderUsageExtraTabs: (ctx) => [
    {
      id: "credits",
      label: "Credits 账本",
      replacesStandardViews: true,
      render: () => (
        <KiroCreditsLedgerTab
          dashboard={ctx.dashboard}
          loading={ctx.loading}
          preset={ctx.preset}
          accountKey={ctx.accountKey}
          privacyMode={ctx.privacyMode}
          onChangePreset={ctx.onChangePreset}
          onChangeAccount={ctx.onChangeAccount}
        />
      ),
    },
  ],
};
