import type { AIPlatformClientPlugin, CompactQuotaChip } from "@motehalo/ai-sdk";
import { formatLiveQuotaTooltip, maskIdentity, resolveAccountAuthAlert } from "@motehalo/ai-sdk";
import { CodexAccountCard } from "./components/CodexAccountCard";
import { CodexDetailBody } from "./components/CodexDetailBody";
import { CodexIcon } from "./CodexIcon";
import { CodexRefreshStrategyExtra } from "./CodexRefreshStrategyExtra";
import { CodexRevProxyCard } from "./revproxy/CodexRevProxyCard";
import { CodexRevProxyMoreMenuItem, CodexRevProxyPopoverEntry } from "./revproxy/CodexRevProxyHost";
import { CodexWakeupToolbarExtra } from "./wakeup/CodexWakeupToolbarExtra";
import {
  ActiveCodexSummary,
  CodexApiKeyImportForm,
  CodexApiKeyMetaExtra,
  CodexAutoGuardSection,
  CodexLinkageSection,
  FloatingCodexBody,
} from "./CodexOverviewAndFloating";
import {
  codexPlanLabel,
  codexPriorBudgetFallback,
  getCodexWindowLabels,
  getEffectiveCodexQuota,
  isCodexDisabled,
} from "./codexHelpers";
import {
  DefaultCodexSmartRefreshSettings,
  type CodexPayload,
  type CodexQuota,
  type CodexSettings,
} from "./types";

export const codexAIPlugin: AIPlatformClientPlugin<CodexPayload, CodexQuota, CodexSettings> = {
  id: "codex",
  displayName: "Codex",
  shortName: "Codex",
  route: "codex",
  brandColorLight: "#10A37F",
  brandColorDark: "#34D399",
  brandSoftBg: "rgba(16, 163, 127, 0.12)",
  usageMenuLabel: "Codex 用量与成本分析",
  usagePeriodLabel: "周额",
  usagePeriodPresetLabel: "本轮周额度周期用量",
  usageQuotaSectionTitle: "周额校准与套餐预算参考",
  usagePriorBudgetFallback: codexPriorBudgetFallback,
  tierFilterOptions: [
    { value: "PRO", label: "PRO / PLUS" },
    { value: "ENTERPRISE", label: "Team / 企业版" },
    { value: "FREE", label: "FREE" },
    { value: "API_KEY", label: "API Key" },
  ],
  shortHint: "OAuth / Key",
  localImportDesc:
    "自动读取 ~/.codex/auth.json、codex_auth.age 或系统凭据库直连凭据（Codex Auth），导入后立即查询 5h / 7d 真实配额。",
  tokenImportPlaceholder:
    "粘贴 Codex refresh_token / auth.json 内容 / sk- API Key，或 JSON 数组批量导入",
  oauthButtonLabel: "ChatGPT OAuth 浏览器授权",
  supportsManualOAuthCallback: true,
  oauthNote: "优先走本机 loopback 回调；也可点击「复制授权链接」粘贴到目标浏览器登录，或手动粘贴回调 URL。",
  isolationHint:
    "支持 App / CLI 隔离多开 + 独立 CODEX_HOME + 代理回环桥 + WSL 目录联动；切号停机自动回采最新 Token。",
  supportsCliInstance: true,
  cliInstanceLabel: "Codex CLI",
  supportsExtensionsIsolation: false,
  launchRestartDesc: "写入 auth.json（及 WSL 联动目录）并重启 Codex Desktop / MSIX 客户端",
  launchCliCommand: "codex",
  refreshProfileTags: ["CLI app-server 配额", "本地推算", "消费触发", "套餐过滤"],
  refreshTransportDesc:
    "经本机官方 Codex CLI app-server 隔离会话读取 5h / 7d、Code Review 与重置券余量，结合本地会话实现实时扣减推算。",
  refreshSkipRuleDesc: "自动跳过 API Key 账号、已撤销令牌及触发设备数量限制的账号。",
  clientPathEntries: [{ key: "codex", label: "Codex" }],
  getAccountMetaTitle: (acc) =>
    acc.payload?.authMode === "apikey" ? "编辑 Codex API Key" : undefined,
  order: 10,
  defaultPinned: true,
  renderIcon: (props) => <CodexIcon {...props} />,
  renderAccountCard: (ctx) => <CodexAccountCard ctx={ctx} />,
  toCompactItem: (acc, ctx) => {
    const p = acc.payload ?? {};
    const isApiKey = p.authMode === "apikey";
    const disabled = isCodexDisabled(acc);
    const eff = getEffectiveCodexQuota(acc.quota, ctx.nowMs);
    const winLabels = getCodexWindowLabels(acc.quota, ctx.nowMs);
    const chips: CompactQuotaChip[] = [];
    if (eff?.hourly) {
      chips.push({
        label: winLabels.hourlyShort,
        pct: eff.hourly.percentage,
        hint: eff.hourly.resetLabel,
        tooltip: formatLiveQuotaTooltip(eff.hourly.live),
      });
    }
    if (eff?.weekly) {
      chips.push({
        label: winLabels.weeklyShort,
        pct: eff.weekly.percentage,
        hint: eff.weekly.resetLabel,
        tooltip: formatLiveQuotaTooltip(eff.weekly.live),
      });
    }
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const authAlert =
      !isApiKey && !p.deviceRestricted
        ? resolveAccountAuthAlert({
            requiresReauth: acc.requiresReauth,
            reauthReason: acc.reauthReason,
            quotaError: acc.quotaError,
            tokenRevoked: p.tokenRevoked,
            platformLabel: "Codex",
          })
        : null;
    return {
      platform: "codex",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      planLabel: codexPlanLabel(acc),
      isActive: ctx.isActive,
      chips,
      creditsText: isApiKey ? `API Key ${p.apiKeyMasked || ""}` : undefined,
      warning: disabled
        ? p.disabledReason || "已失效"
        : authAlert
          ? authAlert.summary
          : acc.quotaError,
      canRefresh: !isApiKey,
    };
  },
  toTableRow: (acc, ctx) => {
    const p = acc.payload ?? {};
    const q = acc.quota;
    const isApiKey = p.authMode === "apikey";
    const disabled = isCodexDisabled(acc);
    const eff = getEffectiveCodexQuota(q, ctx.nowMs);
    const winLabels = getCodexWindowLabels(q, ctx.nowMs);
    const summaryParts: string[] = [];
    if (eff?.hourly) summaryParts.push(`${winLabels.hourlyShort} ${eff.hourly.percentage}%`);
    if (eff?.weekly) summaryParts.push(`${winLabels.weeklyShort} ${eff.weekly.percentage}%`);
    const summary = isApiKey
      ? `API Key ${p.apiKeyMasked || ""}`
      : summaryParts.length > 0
        ? summaryParts.join(" · ")
        : "待刷新";
    const hTip = eff?.hourly?.live ? formatLiveQuotaTooltip(eff.hourly.live) : "";
    const wTip = eff?.weekly?.live ? formatLiveQuotaTooltip(eff.weekly.live) : "";
    const codexTips = [
      hTip ? `${winLabels.hourlyShort}: ${hTip}` : "",
      wTip ? `${winLabels.weeklyShort}: ${wTip}` : "",
    ]
      .filter(Boolean)
      .join("\n");
    const rawIdentity = acc.identity || acc.displayName || acc.id;
    const authAlert =
      !isApiKey && !p.deviceRestricted
        ? resolveAccountAuthAlert({
            requiresReauth: acc.requiresReauth,
            reauthReason: acc.reauthReason,
            quotaError: acc.quotaError,
            tokenRevoked: p.tokenRevoked,
            platformLabel: "Codex",
          })
        : null;
    return {
      platform: "codex",
      id: acc.id,
      title: maskIdentity(rawIdentity, ctx.privacyMode),
      rawIdentity,
      groupName: ctx.groupName,
      tags: acc.tags,
      planLabel: codexPlanLabel(acc),
      quotaSummary: summary,
      quotaTooltip: codexTips || undefined,
      quotaPercent: isApiKey ? undefined : eff && eff.minPercentage >= 0 ? eff.minPercentage : undefined,
      resetHint: eff?.hourly?.resetLabel || eff?.weekly?.resetLabel,
      statusWarn: disabled
        ? p.disabledReason || "已失效"
        : authAlert
          ? authAlert.summary
          : acc.quotaError,
      isActive: ctx.isActive,
      canRefresh: !isApiKey,
    };
  },
  renderDetailBody: (ctx) => <CodexDetailBody ctx={ctx} />,
  renderAccountMetaExtra: (ctx) => <CodexApiKeyMetaExtra ctx={ctx} />,
  renderOverviewActiveBody: (ctx) => <ActiveCodexSummary ctx={ctx} />,
  renderTaskbarFloatingBody: (ctx) => <FloatingCodexBody ctx={ctx} />,
  renderPlatformToolbarExtra: (ctx) => <CodexWakeupToolbarExtra ctx={ctx} />,
  renderLeadingGridCard: (ctx) => <CodexRevProxyCard ctx={ctx} />,
  renderMoreMenuExtra: (ctx) => <CodexRevProxyMoreMenuItem ctx={ctx} />,
  renderPopoverLeadingEntry: (ctx) => <CodexRevProxyPopoverEntry ctx={ctx} />,
  renderImportTab: (ctx) => <CodexApiKeyImportForm ctx={ctx} />,
  renderAutoGuardSection: (ctx) => <CodexAutoGuardSection ctx={ctx} />,
  renderLinkageSettingsSection: (ctx) => <CodexLinkageSection ctx={ctx} />,
  renderRefreshStrategyExtra: ({ settings, disabled, onChange }) => (
    <CodexRefreshStrategyExtra settings={settings} disabled={disabled} onChange={onChange} />
  ),
  resolveRefreshPresetPatch: (mode, current) => {
    const baseSmart = current.smartRefresh ?? DefaultCodexSmartRefreshSettings;
    if (mode === "hybrid") {
      return {
        refreshPlanFilter: [],
        smartRefresh: { ...DefaultCodexSmartRefreshSettings, enabled: true },
      };
    }
    if (mode === "remote_first") {
      return {
        refreshPlanFilter: [],
        smartRefresh: {
          enabled: true,
          drop5hPct: 8,
          dropWeeklyPct: 2,
          minCooldownSeconds: 90,
          maxHourlyRefreshes: 20,
        },
      };
    }
    return {
      refreshPlanFilter: [],
      smartRefresh: { ...baseSmart, enabled: false },
    };
  },
};
