import type { RpcMethodMap } from "@mote/app-desktop-ipc";
export type Report = RpcMethodMap["codex.revproxyReport"]["resp"];
export type Routing = RpcMethodMap["codex.revproxyStatus"]["resp"]["config"]["options"];
export type Client = RpcMethodMap["codex.revproxyStatus"]["resp"]["config"]["clients"][number];
export type CodexRevProxyModalTab = "analysis" | "overview" | "pool" | "logs" | "settings";

declare module "@mote/app-desktop-ipc" {
  interface BackendEventTopicMap {
    "codex.revproxy.activity": { active: CodexRevProxyLogRecord[] };
    "codex.revproxy.updated": {
      readonly updatedAtMs: number;
      readonly running: boolean;
      readonly activeMode: boolean;
    };
  }
}

interface CodexRevProxyPublicConfig {
  readonly clients: readonly Client[];
  readonly advanced: boolean;
  readonly independent: boolean;
  readonly options: Routing;
  readonly port: number;
  readonly routingStrategy: string;
  readonly whitelistAccountIds: readonly string[];
  readonly boundOAuthAccountId?: string;
  readonly autoRestartCodex: boolean;
  readonly syncWsl: boolean;
  readonly customBinaryPath?: string;
  readonly apiKeyMasked: string;
  readonly baseUrl: string;
}

interface CodexRevProxyBoundOAuthInfo {
  readonly accountId: string;
  readonly email: string;
  readonly workspaceName?: string;
  readonly planType?: string;
  readonly status: string;
  readonly statusDetail?: string;
  readonly inPool: boolean;
}

export interface CodexRevProxyEngineInfo {
  readonly installed: boolean;
  readonly binaryPath?: string;
  readonly source: string;
  readonly version?: string;
  readonly latestVersion?: string;
  readonly updateAvailable: boolean;
  readonly downloading: boolean;
  readonly downloadPercent: number;
  readonly downloadStage?: string;
  readonly downloadError?: string;
  readonly assetName?: string;
  readonly checkedAt?: number;
}

interface CodexRevProxyPoolQuota {
  readonly totalCount: number;
  readonly healthyCount: number;
  readonly cooldownCount: number;
  readonly unknownCount: number;
  readonly abnormalCount: number;
  readonly hasHourly: boolean;
  readonly hourlySamples: number;
  readonly weeklySamples: number;
  readonly hourlyAvailable: number;
  readonly weeklyAvailable: number;
  readonly hourlyTotalPct: number;
  readonly hasWeekly: boolean;
  readonly weeklyTotalPct: number;
}

interface CodexRevProxyUsageStats {
  readonly totalRequests: number;
  readonly successRequests: number;
  readonly errorRequests: number;
  readonly canceledRequests: number;
  readonly successRatePct: number;
  readonly totalTokens: number;
  readonly inputTokens: number;
  readonly outputTokens: number;
  readonly cachedTokens: number;
  readonly cacheHitRatePct: number;
  readonly estimatedCostUsd: number;
  readonly avgLatencyMs: number;
  readonly todayRequests: number;
  readonly todayTokens: number;
  readonly todayCostUsd: number;
}

export interface CodexRevProxyPoolAccount {
  readonly accountId: string;
  readonly email: string;
  readonly workspaceName?: string;
  readonly planType?: string;
  readonly groupId?: string;
  readonly whitelisted: boolean;
  readonly eligible: boolean;
  readonly ineligibleReason?: string;
  readonly health: string;
  readonly cooldownUntil?: number;
  readonly statusDetail?: string;
  readonly hasHourly: boolean;
  readonly hourlyPct: number;
  readonly hourlyResetAt?: number;
  readonly hasWeekly: boolean;
  readonly weeklyPct: number;
  readonly weeklyResetAt?: number;
  readonly requests: number;
  readonly errors: number;
  readonly totalTokens: number;
  readonly inputTokens: number;
  readonly outputTokens: number;
  readonly cachedTokens: number;
  readonly estimatedCostUsd: number;
  readonly lastRequestAt?: number;
}

export interface CodexRevProxyModelStat {
  readonly model: string;
  readonly requests: number;
  readonly errors: number;
  readonly totalTokens: number;
  readonly inputTokens: number;
  readonly outputTokens: number;
  readonly cachedTokens: number;
  readonly estimatedCostUsd: number;
  readonly avgLatencyMs: number;
}

export interface CodexRevProxySnapshot {
  readonly active: readonly CodexRevProxyLogRecord[];
  readonly meterError?: string;
  readonly running: boolean;
  readonly activeMode: boolean;
  readonly startedAtMs?: number;
  readonly uptimeSec: number;
  readonly listenAddr: string;
  readonly baseUrl: string;
  readonly pid?: number;
  readonly lastError?: string;
  readonly config: CodexRevProxyPublicConfig;
  readonly boundOAuth?: CodexRevProxyBoundOAuthInfo;
  readonly engine: CodexRevProxyEngineInfo;
  readonly poolQuota: CodexRevProxyPoolQuota;
  readonly stats: CodexRevProxyUsageStats;
  readonly poolAccounts: readonly CodexRevProxyPoolAccount[];
  readonly modelStats: readonly CodexRevProxyModelStat[];
  readonly recentProcessLogs: readonly string[];
  readonly updatedAtMs: number;
}

export type CodexRevProxyLogRecord = RpcMethodMap["codex.revproxyLogs"]["resp"]["items"][number];

export interface CodexRevProxyLogsPage {
  readonly items: readonly CodexRevProxyLogRecord[];
  readonly total: number;
  readonly hasMore: boolean;
}

export function formatCompactTokens(tokens: number): string {
  if (!Number.isFinite(tokens) || tokens <= 0) return "0";
  if (tokens >= 1_000_000_000) return `${(tokens / 1_000_000_000).toFixed(2)}B`;
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(2)}M`;
  if (tokens >= 1_000) return `${(tokens / 1_000).toFixed(1)}K`;
  return String(Math.round(tokens));
}

export function formatUsd(amount: number): string {
  if (!Number.isFinite(amount) || amount <= 0) return "$0.00";
  if (amount < 0.01) return "<$0.01";
  return `$${amount.toFixed(2)}`;
}

export function formatUptime(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return "0s";
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

export function formatShortTime(tsMs: number): string {
  if (!Number.isFinite(tsMs) || tsMs <= 0) return "--";
  const d = new Date(tsMs);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  const ss = String(d.getSeconds()).padStart(2, "0");
  return `${hh}:${mm}:${ss}`;
}

export function normalizeModalTab(raw: string): CodexRevProxyModalTab {
  if (raw === "analysis" || raw === "pool" || raw === "logs" || raw === "settings") return raw;
  return "overview";
}

export function normalizeRevProxySnapshot(raw: CodexRevProxySnapshot): CodexRevProxySnapshot {
  return {
    ...raw,
    config: {
      ...raw.config,
      whitelistAccountIds: Array.isArray(raw.config?.whitelistAccountIds) ? raw.config.whitelistAccountIds : [],
    },
    poolAccounts: Array.isArray(raw.poolAccounts) ? raw.poolAccounts : [],
    modelStats: Array.isArray(raw.modelStats) ? raw.modelStats : [],
    recentProcessLogs: Array.isArray(raw.recentProcessLogs) ? raw.recentProcessLogs : [],
  };
}
