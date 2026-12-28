package gateway

import "motehalo/backend/internal/core/contract"

const (
	TraceModalTabKey         = "codex.revproxy_modal_tab"
	TraceRiskNoticeReadKey   = "codex.revproxy_risk_notice_read"
	TraceCardHiddenKey       = "codex.revproxy_card_hidden"
	TraceSidebarCollapsedKey = "codex.revproxy_sidebar_collapsed"
	TraceRecipeToolKey       = "codex.revproxy_recipe_tool"
)

func MergeTraceDefaults(dst map[string]string) map[string]string {
	dst["codex.revproxy_pool_search"] = ""
	dst["codex.revproxy_pool_filter"] = "all"
	dst["codex.revproxy_pool_group"] = ""
	dst["codex.revproxy_filters"] = "{}"
	dst["codex.revproxy_range"] = "1h"
	dst["codex.revproxy_metric"] = "n"
	dst["codex.revproxy_advanced"] = "false"
	dst["codex.revproxy_columns"] = "default"
	dst[TraceModalTabKey] = "overview"
	dst[TraceRiskNoticeReadKey] = "false"
	dst[TraceCardHiddenKey] = "false"
	dst[TraceSidebarCollapsedKey] = "false"
	dst[TraceRecipeToolKey] = "codex"
	return dst
}

func RPCSchemas() []contract.RPCSchemaEntry {
	const logTS = "{ id: string; timestampMs: number; method: string; path: string; model: string; accountId?: string; accountLabel?: string; statusCode: number; outcome: string; latencyMs: number; inputTokens: number; outputTokens: number; cachedTokens: number; totalTokens: number; estimatedCostUsd: number; stream: boolean; errorMessage?: string; clientId?: string; requestModel?: string; responseModel?: string; reasoning?: string; tier?: string; reasoningTokens?: number; ttftMs?: number; savedUsd?: number }"
	const optsTS = "{ affinity: boolean; minutes: number; inherit: boolean; retries: number; wait: number; sse: number; keepAlive: number; tls: number; weights: Record<string, number>; priorities: Record<string, number>; quotaAware: boolean; lowQuotaThreshold: number; hardProtectLowQuota: boolean; upstreamWebSockets: boolean; modelAliases?: Record<string, string>; defaultReasoning?: string; forceReasoning?: boolean; defaultServiceTier?: string; forceServiceTier?: boolean }"
	const poolPolTS = "{ mode: string; includeGroups?: string[]; includePlans?: string[]; excludeAccountIds?: string[]; autoIsolateAbnormal: boolean }"
	const clientTS = "{ id: string; name: string; enabled: boolean; dailyCostLimitUsd?: number; monthlyCostLimitUsd?: number; dailyTokenLimit?: number; allowedModels?: string[]; modelAliases?: Record<string, string>; defaultReasoning?: string; defaultServiceTier?: string; dayTokens?: number; dayCostUsd?: number; monthCostUsd?: number }"
	const totals = "{ n: number; errors: number; canceled: number; tokens: number; input: number; cached: number; output: number; latency: number; cost: number; saved: number; last: number; p50: number; p95: number; totalP50: number; totalP95: number }"
	const keyed = "Record<string, " + totals + ">"
	const pubCfgTS = "{ independent: boolean; advanced: boolean; clients: Array<" + clientTS + ">; options: " + optsTS + "; poolPolicy: " + poolPolTS + "; port: number; routingStrategy: string; whitelistAccountIds: string[]; boundOAuthAccountId?: string; autoRestartCodex: boolean; syncWsl: boolean; customBinaryPath?: string; apiKeyMasked: string; baseUrl: string }"
	const boundOAuthTS = "{ accountId: string; email: string; workspaceName?: string; planType?: string; status: string; statusDetail?: string; inPool: boolean; suggestedAccountId?: string }"
	const engTS = "{ installed: boolean; binaryPath?: string; source: string; version?: string; latestVersion?: string; updateAvailable: boolean; downloading: boolean; downloadPercent: number; downloadStage?: string; downloadError?: string; assetName?: string; checkedAt?: number }"
	const pqTS = "{ totalCount: number; healthyCount: number; cooldownCount: number; abnormalCount: number; unknownCount: number; protectedCount: number; hourlySamples: number; weeklySamples: number; hourlyAvailable: number; weeklyAvailable: number; hasHourly: boolean; hourlyTotalPct: number; hasWeekly: boolean; weeklyTotalPct: number }"
	const statsTS = "{ totalRequests: number; successRequests: number; errorRequests: number; canceledRequests: number; successRatePct: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; cacheHitRatePct: number; estimatedCostUsd: number; avgLatencyMs: number; todayRequests: number; todayTokens: number; todayCostUsd: number }"
	const probeTS = "{ accountId: string; ok: boolean; statusCode: number; latencyMs: number; detail: string; checkedAtMs: number }"
	const accTS = "{ accountId: string; email: string; workspaceName?: string; planType?: string; groupId?: string; tags?: string[]; whitelisted: boolean; autoIncluded?: boolean; eligible: boolean; ineligibleReason?: string; health: string; cooldownUntil?: number; statusDetail?: string; effectiveWeight?: number; effectivePriority?: number; lowQuota?: boolean; hardProtected?: boolean; lastProbe?: " + probeTS + "; hasHourly: boolean; hourlyPct: number; hourlyResetAt?: number; hasWeekly: boolean; weeklyPct: number; weeklyResetAt?: number; requests: number; errors: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; estimatedCostUsd: number; lastRequestAt?: number }"
	const modTS = "{ model: string; requests: number; errors: number; totalTokens: number; inputTokens: number; outputTokens: number; cachedTokens: number; estimatedCostUsd: number; avgLatencyMs: number }"
	const wdTS = "{ crashCount: number; restartCount: number; reloadCount: number; circuitOpen: boolean; lastCrashAt?: number; lastRecoveredAt?: number }"
	const docTS = "{ checkedAtMs: number; overall: string; score: number; items: Array<{ key: string; title: string; status: string; summary: string; suggestion?: string }> }"
	const snapTS = "{ active: Array<" + logTS + ">; meterError?: string; running: boolean; activeMode: boolean; startedAtMs?: number; uptimeSec: number; listenAddr: string; baseUrl: string; pid?: number; lastError?: string; watchdog: " + wdTS + "; config: " + pubCfgTS + "; boundOAuth?: " + boundOAuthTS + "; engine: " + engTS + "; poolQuota: " + pqTS + "; stats: " + statsTS + "; poolAccounts: Array<" + accTS + ">; modelStats: Array<" + modTS + ">; recentProcessLogs: string[]; updatedAtMs: number }"
	return []contract.RPCSchemaEntry{
		{Method: "codex.revproxyStartService", ReqTS: "Record<string, never>", RespTS: snapTS},
		{Method: "codex.revproxyCheck", ReqTS: "{ model?: string }", RespTS: "{ models: string[]; latency: number }"},
		{Method: "codex.revproxyClient", ReqTS: "{ action: string; id?: string; name?: string; enabled?: boolean; dailyCostLimitUsd?: number; monthlyCostLimitUsd?: number; dailyTokenLimit?: number; allowedModels?: string[]; modelAliases?: Record<string, string>; defaultReasoning?: string; defaultServiceTier?: string }", RespTS: snapTS},
		{Method: "codex.revproxyReport", ReqTS: "{ from: number; to?: number; accountId?: string; clientId?: string; model?: string }", RespTS: "{ total: " + totals + "; today: " + totals + "; series: " + keyed + "; clients: " + keyed + "; accounts: " + keyed + "; models: " + keyed + "; outcomes: " + keyed + "; since: number; bytes: number; step: number }"},
		{Method: "codex.revproxyStatus", ReqTS: "Record<string, never>", RespTS: snapTS},
		{Method: "codex.revproxyLogs", ReqTS: "{ outcome?: string; model?: string; accountId?: string; search?: string; before?: number; beforeId?: string; clientId?: string; from?: number; to?: number; minLatency?: number; missOnly?: boolean; limit?: number }", RespTS: "{ items: Array<" + logTS + ">; total: number; hasMore: boolean }"},
		{Method: "codex.revproxyClearLogs", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "codex.revproxyUpdateConfig", ReqTS: "{ options?: " + optsTS + "; poolPolicy?: " + poolPolTS + "; force?: boolean; port?: number; routingStrategy?: string; boundOAuthAccountId?: string; autoRestartCodex?: boolean; syncWsl?: boolean; customBinaryPath?: string; regenerateApiKey?: boolean }", RespTS: snapTS},
		{Method: "codex.revproxyBindOAuth", ReqTS: "{ accountId: string; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyUpdateWhitelist", ReqTS: "{ accountIds: string[] }", RespTS: snapTS},
		{Method: "codex.revproxySwitchAndStart", ReqTS: "{ launchCodex?: boolean; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyStop", ReqTS: "{ all?: boolean; restoreCodex?: boolean; taskId?: string }", RespTS: snapTS},
		{Method: "codex.revproxyOpenCodex", ReqTS: "Record<string, never>", RespTS: "{ ok: boolean }"},
		{Method: "codex.revproxyCheckEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyDownloadEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyUninstallEngine", ReqTS: "Record<string, never>", RespTS: engTS},
		{Method: "codex.revproxyRevealKey", ReqTS: "{ id?: string }", RespTS: "{ apiKey: string; baseUrl: string }"},
		{Method: "codex.revproxyProbeAccount", ReqTS: "{ accountId?: string }", RespTS: "{ results: Array<" + probeTS + "> }"},
		{Method: "codex.revproxyDoctor", ReqTS: "Record<string, never>", RespTS: docTS},
		{Method: "codex.revproxyReload", ReqTS: "Record<string, never>", RespTS: snapTS},
	}
}
