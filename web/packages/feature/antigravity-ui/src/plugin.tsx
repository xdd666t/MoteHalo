import type { AIPlatformClientPlugin } from "@mote/ai-sdk";
import { formatLiveQuotaTooltip, maskIdentity } from "@mote/ai-sdk";
import { AntigravityAccountCard } from "./AntigravityAccountCard";
import { AntigravityDetailBody } from "./AntigravityDetailBody";
import { AntigravityIcon } from "./AntigravityIcon";
import { AntigravityInlineAlertActions } from "./cli/AntigravityInlineAlertActions";
import {
  ActiveAntigravitySummary,
  AntigravityFloatingHost,
  AntigravityLinkageSection,
  FloatingAntigravityBody,
} from "./AntigravityOverviewAndFloating";
import { AntigravitySmartRefreshCard } from "./AntigravitySmartRefreshCard";
import {
  antigravityPriorBudgetFallback,
  formatAntigravityTier,
  getEffectiveAntigravityQuota,
  isAntigravityDisabled,
} from "./antigravityHelpers";
import {
  AntigravitySmartRefreshPresets,
  DefaultAntigravitySmartRefreshSettings,
  type AntigravityPayload,
  type AntigravityQuota,
  type AntigravitySettings,
} from "./types";

export const antigravityAIPlugin: AIPlatformClientPlugin<
  AntigravityPayload,
  AntigravityQuota,
  AntigravitySettings
> = {
  id: "antigravity",
  displayName: "Antigravity",
  shortName: "AG",
  route: "antigravity",
  brandColorLight: "#2563EB",
  brandColorDark: "#60A5FA",
  brandSoftBg: "rgba(37, 99, 235, 0.12)",
  usageMenuLabel: "Antigravity 用量与预算分析",
  usagePeriodLabel: "周额",
  usagePeriodPresetLabel: "本轮周额度周期用量",
  usageQuotaSectionTitle: "周额校准与模型预算参考",
  usageSmartRefreshNote:
    "配合消费驱动智能主动刷新，仅在本地会话出现新增消耗时按套餐阈值触发官方 agy CLI 对齐。",
  hideUsageSourceBadge: true,
  usagePriorBudgetFallback: antigravityPriorBudgetFallback,
  tierFilterOptions: [
    { value: "ULTRA", label: "ULTRA 20X" },
    { value: "ULTRA_LITE", label: "ULTRA 5X" },
    { value: "PRO", label: "PRO" },
    { value: "FREE", label: "FREE" },
  ],
  shortHint: "Google",
  localImportDesc:
    "自动读取系统凭据库 (Windows 凭据管理器 / macOS Keychain / Linux 密钥环)、~/.gemini 令牌或 IDE state.vscdb，导入后通过官方 agy CLI 同步配额。",
  tokenImportPlaceholder: "粘贴 Google refresh_token (1//...) 或 JSON 对象/数组批量导入",
  oauthButtonLabel: "Google OAuth 浏览器授权",
  supportsManualOAuthCallback: true,
  oauthNote: "优先走本机 loopback 回调；如代理环境回调受阻，可粘贴回调 URL 手动完成绑定。",
  isolationHint:
    "支持 Desktop / IDE / CLI 三形态隔离多开 + 独立 user-data-dir + 粘性设备指纹 + 代理回环桥；停机自动回采最新令牌。",
  instanceVariantOptions: [
    { value: "desktop", label: "Antigravity Desktop" },
    { value: "ide", label: "Antigravity IDE" },
  ],
  supportsCliInstance: true,
  cliInstanceLabel: "Antigravity CLI (agy)",
  supportsExtensionsIsolation: true,
  launchRestartDesc: "切号并原子同步 Desktop / IDE / CLI 凭据后重启目标客户端",
  launchCliCommand: "agy",
  refreshProfileTags: ["agy usage 只读查额", "默认关闭后台巡检", "本地消费实时推算"],
  refreshTransportDesc:
    "后台、前台、智能与全量刷新严格仅运行官方 agy usage --json 只读查额（零 ACP 会话、零模型列表探针）；仅单卡手动强刷按需同步套餐与模型。",
  refreshSkipRuleDesc:
    "默认关闭后台定时与切回前台巡检；如手动开启，串行巡检自动跳过已满 100% 闲置、禁用与需重登账号。",
  clientPathEntries: [
    { key: "antigravity", label: "Antigravity Desktop" },
    { key: "antigravity_ide", label: "Antigravity IDE" },
    { key: "antigravity_cli", label: "Antigravity CLI (agy)" },
  ],
  getDetailTitle: (section) =>
    section === "models" ? "Antigravity 模型配额列表" : "Antigravity 全量模型与配额详情",
  order: 20,
  defaultPinned: true,
  renderIcon: (props) => <AntigravityIcon {...props} />,
  renderAccountCard: (ctx) => <AntigravityAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const disabled = isAntigravityDisabled(acc);
    const eff = getEffectiveAntigravityQuota(q?.buckets, ctx.nowMs, { isForbidden: q?.isForbidden });
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const warning = disabled
      ? p.disabledReason || "已失效"
      : acc.requiresReauth || q?.isForbidden
        ? acc.quotaError || "需验证"
        : acc.quotaError || (p.pendingOAuth ? "待 OAuth 授权" : undefined);
    return {
      platform: "antigravity",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: formatAntigravityTier(q?.subscriptionTier),
      isActive: ctx.isActive,
      chips: eff.buckets.slice(0, 3).map(({ bucket, effective }) => ({
        label: bucket.label.replace(/\s*·\s*/g, " "),
        pct: effective.percentage,
        hint: effective.resetLabel,
        tooltip: formatLiveQuotaTooltip(effective.live),
      })),
      warning,
      alertAction: warning ? (
        <AntigravityInlineAlertActions account={acc} ctx={ctx} testIdPrefix="compact-ag" />
      ) : undefined,
      canRefresh: !p.pendingOAuth,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const disabled = isAntigravityDisabled(acc);
    const eff = getEffectiveAntigravityQuota(q?.buckets, ctx.nowMs, { isForbidden: q?.isForbidden });
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const summary =
      eff.buckets.length > 0
        ? eff.buckets
            .slice(0, 2)
            .map(({ bucket, effective }) => `${bucket.label} ${effective.percentage}%`)
            .join(" · ")
        : p.pendingOAuth
          ? "待 OAuth 授权"
          : q?.isForbidden
            ? "需账号验证"
            : "待刷新";
    const agTips = eff.buckets
      .map(({ bucket, effective }) => {
        const tip = formatLiveQuotaTooltip(effective.live);
        return tip ? `${bucket.label}: ${tip}` : "";
      })
      .filter(Boolean)
      .join("\n");
    const statusWarn = disabled
      ? p.disabledReason || "已失效"
      : acc.requiresReauth || q?.isForbidden
        ? acc.quotaError || "需验证"
        : acc.quotaError || (p.pendingOAuth ? "待 OAuth 授权" : undefined);
    return {
      platform: "antigravity",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: formatAntigravityTier(q?.subscriptionTier),
      quotaSummary: summary,
      quotaTooltip: agTips || undefined,
      quotaPercent: eff.minPercentage >= 0 ? eff.minPercentage : undefined,
      resetHint: eff.buckets[0]?.effective.resetLabel,
      statusWarn,
      alertAction: statusWarn ? (
        <AntigravityInlineAlertActions account={acc} ctx={ctx} testIdPrefix="table-ag" />
      ) : undefined,
      isActive: ctx.isActive,
      canRefresh: !p.pendingOAuth,
    };
  },
  renderDetailBody: (ctx) => <AntigravityDetailBody ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveAntigravitySummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingAntigravityBody ctx={ctx} />,
  renderFloatingExtra: (ctx) => <AntigravityFloatingHost ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <AntigravityLinkageSection ctx={ctx} />,
  renderRefreshStrategyExtra: ({ settings, disabled, onChange }) => (
    <div className="flex flex-col gap-3">
      <div
        data-testid="antigravity-cli-only-notice"
        className="rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
      >
        <div className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
          Antigravity 仅使用官方 agy CLI 查额
        </div>
        <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
          已强制锁定通过官方 agy CLI 持久化隔离档案运行 agy usage --json 拉取配额，绝不直连 Cloud Code 内部接口，后台/全量路径零 ACP 模型探测
        </div>
      </div>
      <AntigravitySmartRefreshCard
        value={settings.smartRefresh ?? DefaultAntigravitySmartRefreshSettings}
        disabled={disabled}
        onChange={(smartRefresh, debounce) => onChange({ smartRefresh }, debounce)}
      />
    </div>
  ),
  resolveRefreshPresetPatch: (mode, current) => {
    const baseSmart = current.smartRefresh ?? DefaultAntigravitySmartRefreshSettings;
    if (mode === "local_first") {
      return {
        smartRefresh: {
          ...DefaultAntigravitySmartRefreshSettings,
          ...AntigravitySmartRefreshPresets.conservative,
          enabled: false,
          profile: "conservative",
        },
      };
    }
    if (mode === "hybrid") {
      return {
        smartRefresh: {
          ...DefaultAntigravitySmartRefreshSettings,
          ...AntigravitySmartRefreshPresets.conservative,
          enabled: true,
          profile: "conservative",
        },
      };
    }
    if (mode === "remote_first") {
      return {
        smartRefresh: {
          ...DefaultAntigravitySmartRefreshSettings,
          ...AntigravitySmartRefreshPresets.sensitive,
          enabled: true,
          profile: "sensitive",
        },
      };
    }
    return {
      smartRefresh: { ...baseSmart, enabled: false },
    };
  },
};
