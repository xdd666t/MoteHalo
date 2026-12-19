import type { RpcMethodMap } from "@motehalo/app-desktop-ipc";

export type Report = RpcMethodMap["codex.revproxyReport"]["resp"];
export type Routing = RpcMethodMap["codex.revproxyStatus"]["resp"]["config"]["options"];
export type PoolPolicy = RpcMethodMap["codex.revproxyStatus"]["resp"]["config"]["poolPolicy"];
export type RevProxyClient = RpcMethodMap["codex.revproxyStatus"]["resp"]["config"]["clients"][number];
export type RevProxyClientPatch = RpcMethodMap["codex.revproxyClient"]["req"];
export type RevProxyProbeResult = RpcMethodMap["codex.revproxyProbeAccount"]["resp"]["results"][number];
export type RevProxyDoctorReport = RpcMethodMap["codex.revproxyDoctor"]["resp"];
export type CodexRevProxySnapshot = RpcMethodMap["codex.revproxyStatus"]["resp"];
export type CodexRevProxyEngineInfo = CodexRevProxySnapshot["engine"];
export type CodexRevProxyPoolAccount = CodexRevProxySnapshot["poolAccounts"][number];
export type CodexRevProxyLogRecord = RpcMethodMap["codex.revproxyLogs"]["resp"]["items"][number];

export type CodexRevProxyModalTab = "overview" | "pool" | "routing" | "logs" | "analysis" | "settings";

declare module "@motehalo/app-desktop-ipc" {
  interface BackendEventTopicMap {
    "codex.revproxy.activity": { active: CodexRevProxyLogRecord[] };
    "codex.revproxy.updated": {
      readonly updatedAtMs: number;
      readonly running: boolean;
      readonly activeMode: boolean;
    };
  }
}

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
  if (raw === "analysis" || raw === "pool" || raw === "routing" || raw === "logs" || raw === "settings") {
    return raw;
  }
  return "overview";
}

export function normalizeRevProxySnapshot(raw: CodexRevProxySnapshot): CodexRevProxySnapshot {
  return {
    ...raw,
    active: Array.isArray(raw.active) ? raw.active : [],
    watchdog: raw.watchdog ?? { crashCount: 0, restartCount: 0, reloadCount: 0, circuitOpen: false },
    config: {
      ...raw.config,
      clients: Array.isArray(raw.config?.clients) ? raw.config.clients : [],
      whitelistAccountIds: Array.isArray(raw.config?.whitelistAccountIds) ? raw.config.whitelistAccountIds : [],
      poolPolicy: raw.config?.poolPolicy ?? { mode: "manual", autoIsolateAbnormal: true },
    },
    poolQuota: {
      ...raw.poolQuota,
      protectedCount: raw.poolQuota?.protectedCount ?? 0,
    },
    poolAccounts: Array.isArray(raw.poolAccounts) ? raw.poolAccounts : [],
    modelStats: Array.isArray(raw.modelStats) ? raw.modelStats : [],
    recentProcessLogs: Array.isArray(raw.recentProcessLogs) ? raw.recentProcessLogs : [],
  };
}
