import {
  DefaultGlobalAISettings,
  resolvePlatformRefreshStrategy,
  type GlobalAISettings,
  type PlatformDescriptor,
  type QuotaRefreshStrategySettings,
} from "@mote/ai-sdk";

export type QuotaRefreshMode = QuotaRefreshStrategySettings["mode"];
export type QuotaRefreshStrategyTab = "schedule" | "local";

export const QuotaRefreshModeBadges: Readonly<Record<QuotaRefreshMode, string>> = {
  hybrid: "混合",
  local_first: "本地",
  remote_first: "远端",
  manual_only: "手动",
  custom: "自定义",
};

export const ModeMeta: readonly {
  readonly id: QuotaRefreshMode;
  readonly label: string;
  readonly shortLabel: string;
  readonly hint: string;
}[] = [
  {
    id: "hybrid",
    label: "智能混合",
    shortLabel: "混合",
    hint: "智能混合（推荐）：按平台默认设置启用前台刷新、本地推算与消费驱动刷新，关闭定时巡检。",
  },
  {
    id: "local_first",
    label: "极致本地",
    shortLabel: "本地",
    hint: "极致本地（最低请求）：关闭前台与后台定时轮询，适用平台每 10 秒扫描本地消费，并按平台默认设置核验到期窗口。",
  },
  {
    id: "remote_first",
    label: "远端优先",
    shortLabel: "远端",
    hint: "远端优先（高频对齐）：开启前台刷新、15m 活跃刷新、30m 全量巡检与消费驱动触发（存在限流与风控风险）。",
  },
  {
    id: "manual_only",
    label: "纯手动",
    shortLabel: "手动",
    hint: "纯手动（零后台请求）：关闭后台自动拉取与本地推算，此平台的额度仅在手动刷新时更新。",
  },
  {
    id: "custom",
    label: "自定义",
    shortLabel: "自定义",
    hint: "自定义组合：独立可编辑并持久化保存此平台的远端调度、本地推算与调试日志配置。",
  },
];

export function normalizeStrategyTab(raw: string | undefined): QuotaRefreshStrategyTab {
  return raw === "local" ? raw : "schedule";
}

export function buildPresetStrategy(
  mode: Exclude<QuotaRefreshMode, "custom">,
  desc: PlatformDescriptor,
): QuotaRefreshStrategySettings {
  const defaults = DefaultGlobalAISettings.refreshStrategy;
  const base =
    mode === "hybrid" && desc.defaultPollingOffInHybrid
      ? { ...defaults, foregroundRefreshEnabled: false, activeRefreshMinutes: 0, autoRefreshMinutes: 0, resetDueAutoVerify: false }
      : defaults;
  switch (mode) {
    case "hybrid":
      return {
        ...base,
        mode: "hybrid",
        platformAutoRefresh: { [desc.id]: !desc.defaultAutoRefreshDisabled },
        platformLiveProjection: { [desc.id]: true },
      };
    case "local_first":
      return {
        ...base,
        mode: "local_first",
        foregroundRefreshEnabled: false,
        resetDueAutoVerify: desc.defaultPollingOffInHybrid ? false : base.resetDueAutoVerify,
        localPollSeconds: 10,
        platformAutoRefresh: { [desc.id]: !desc.defaultAutoRefreshDisabled },
        platformLiveProjection: { [desc.id]: true },
      };
    case "remote_first":
      return {
        ...defaults,
        mode: "remote_first",
        activeRefreshMinutes: 15,
        autoRefreshMinutes: 30,
        platformAutoRefresh: { [desc.id]: true },
        platformLiveProjection: { [desc.id]: true },
      };
    case "manual_only":
      return {
        ...defaults,
        mode: "manual_only",
        foregroundRefreshEnabled: false,
        resetDueAutoVerify: false,
        lowQuotaPreGuardVerify: false,
        platformAutoRefresh: { [desc.id]: false },
        platformLiveProjection: { [desc.id]: false },
      };
  }
}

export function resolveOverviewRefreshBadge(settings: GlobalAISettings, catalog: readonly PlatformDescriptor[]): string {
  const modes = new Set(catalog.map((desc) => resolvePlatformRefreshStrategy(settings, desc).strategy.mode));
  if (modes.size > 1) return "多策略";
  return QuotaRefreshModeBadges[modes.values().next().value ?? "hybrid"];
}

export type PendingPollingRiskConfirm =
  | { readonly kind: "active_refresh"; readonly minutes: number }
  | { readonly kind: "auto_refresh"; readonly minutes: number }
  | { readonly kind: "remote_first_preset" };

export function describePollingRisk(pending: PendingPollingRiskConfirm | null): {
  readonly title: string;
  readonly description: string;
  readonly confirmLabel: string;
} {
  if (!pending) {
    return { title: "", description: "", confirmLabel: "已知晓风险，确认开启" };
  }
  if (pending.kind === "active_refresh") {
    return {
      title: "风险警告：开启活跃账号定时刷新",
      description: `开启「当前活跃账号定时刷新（每 ${pending.minutes} 分钟）」后，Mote 会在后台按固定周期向此平台的上游服务端发起配额查询请求。高频或固定周期自动轮询可能触发官方速率限制、风控核验甚至封号风险。建议优先保持关闭，改用切回前台刷新与本地消费推算；如确需开启请自行承担相关风险。`,
      confirmLabel: "已知晓风险，确认开启",
    };
  }
  if (pending.kind === "auto_refresh") {
    return {
      title: "风险警告：开启全量账号池后台巡检",
      description: `开启「全量账号池后台串行巡检（每 ${pending.minutes} 分钟）」后，Mote 会在后台周期性遍历并请求此平台下的全部账号配额接口。多账号持续后台轮询极易触发上游风控、IP 限流或账号封禁风险。建议保持关闭并按需手动刷新；如确需开启请自行承担相关风险。`,
      confirmLabel: "已知晓风险，确认开启",
    };
  }
  return {
    title: "风险警告：切换至「远端优先」模式",
    description:
      "「远端优先」模式会同时开启「当前活跃账号定时刷新（15m）」、「全量账号池后台串行巡检（30m）」以及此平台的后台自动刷新，显著提高后台请求频率并可能触发上游限流、风控核验或封号风险。是否确认切换？",
    confirmLabel: "已知晓风险，确认切换",
  };
}
