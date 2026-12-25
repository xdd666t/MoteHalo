export interface LiveQuotaWindowMeta {
  readonly projected: boolean;
  readonly anchorPercentage: number;
  readonly anchorFraction: number;
  readonly anchorAtMs: number;
  readonly anchorFromReset?: boolean;
  readonly estimatedResetAtMs?: number;
  readonly resetUnstarted?: boolean;
  readonly estimatedDropPct: number;
  readonly deltaCostUsd: number;
  readonly deltaRequests: number;
  readonly budgetUsd: number;
  readonly budgetSource: string;
  readonly budgetConfidence: string;
  readonly floorClamped?: boolean;
  readonly unpricedRequests?: number;
  readonly lastReconciledAtMs?: number;
  readonly lastCorrectionDeltaPct?: number;
  readonly lastReconcileKind?: string;
}

export interface UsageCapabilities {
  readonly platform: string;
  readonly mode: string;
  readonly sourceKind: string;
  readonly sourceLabel: string;
  readonly hasCacheMetrics: boolean;
  readonly hasLatencyMetrics: boolean;
  readonly hasErrorEvents: boolean;
  readonly hasBucketPrediction: boolean;
  readonly hasPricingTable: boolean;
  readonly hasSmartRefresh: boolean;
  readonly canManualSync: boolean;
  readonly dataSourceHint: string;
  readonly limitationNotice?: string;
}

export interface CacheAnomaly {
  readonly kind: string;
  readonly gapMs: number;
  readonly prevHit: number;
  readonly curHit: number;
  readonly prevCache: number;
  readonly curCache: number;
  readonly prevTotalIn: number;
}

export interface UsageEvent {
  readonly id: string;
  readonly conversationId: string;
  readonly stepIndex: number;
  readonly projectName?: string;
  readonly projectPath?: string;
  readonly timestampMs: number;
  readonly model: string;
  readonly role?: string;
  readonly kind?: string;
  readonly accountEmail?: string;
  readonly inputTokens: number;
  readonly cacheReadTokens: number;
  readonly outputTokens: number;
  readonly thinkingTokens?: number;
  readonly responseTokens?: number;
  readonly cacheHitPercent?: number;
  readonly ttftMs?: number;
  readonly streamingMs?: number;
  readonly durationMs?: number;
  readonly tpsDurationMs?: number;
  readonly tps?: number;
  readonly wholeTps?: number;
  readonly tpsMode?: string;
  readonly costUsd?: number;
  readonly credits?: number;
  readonly status: "success" | "error" | "recorded";
  readonly error?: string;
  readonly retries?: number;
  readonly retryErrors?: readonly string[];
  readonly cacheAnomaly?: CacheAnomaly;
}

export interface BucketEstimate {
  readonly bucketKey: string;
  readonly poolKey: string;
  readonly period: string;
  readonly label: string;
  readonly remainingFraction: number;
  readonly cycleStartMs: number;
  readonly resetTimeMs?: number;
  readonly predictedTotalUsd: number;
  readonly remainingUsd: number;
  readonly observedCostUsd: number;
  readonly syncedOtherCostUsd?: number;
  readonly syncedDeviceCount?: number;
  readonly estimatedGapCostUsd?: number;
  readonly estimatedTotalCostUsd?: number;
  readonly observedTokens: number;
  readonly observedRequests: number;
  readonly confidence: string;
  readonly source: string;
  readonly hasRemoteGap?: boolean;
  readonly cleanSegmentCount?: number;
  readonly cleanDeltaFraction?: number;
  readonly cleanObservedCostUsd?: number;
  readonly cleanRequests?: number;
  readonly totalCleanDeltaFraction?: number;
  readonly calibratedCycleCount?: number;
  readonly ratioHintSource?: string;
  readonly tierPoolSource?: boolean;
  readonly creditsUsed?: number;
  readonly creditsTotal?: number;
  readonly cleanDeltaCredits?: number;
  readonly usdPer100Credits?: number;
  readonly creditRateSource?: string;
  readonly expectedPacePct?: number;
  readonly live?: LiveQuotaWindowMeta;
}

export interface SmartRefreshStatus {
  readonly enabled: boolean;
  readonly profile: string;
  readonly activeAccountId?: string;
  readonly activeEmail?: string;
  readonly tier?: string;
  readonly activePool?: string;
  readonly deltaCostUsd: number;
  readonly deltaRequests: number;
  readonly estDrop5hPct: number;
  readonly threshold5hPct: number;
  readonly estDropWeeklyPct: number;
  readonly thresholdWeeklyPct: number;
  readonly budget5hUsd: number;
  readonly budgetWeeklyUsd: number;
  readonly driftMultiplier: number;
  readonly cooldownRemainingSec: number;
  readonly hourlyRefreshesUsed: number;
  readonly hourlyRefreshesMax: number;
  readonly lastCheckAtMs?: number;
  readonly lastTriggeredAtMs?: number;
  readonly lastTriggerReason?: string;
  readonly lastSkipReason?: string;
}

export interface CreditsDeltaEntry {
  readonly id: string;
  readonly accountId: string;
  readonly accountKey?: string;
  readonly accountLabel: string;
  readonly timestampMs: number;
  readonly creditsUsed: number;
  readonly deltaCredits: number;
  readonly creditsTotal: number;
  readonly bonusUsed?: number;
  readonly remainingPercent: number;
  readonly resetAtMs?: number;
}

export interface AccountUsageSummary {
  readonly accountId: string;
  readonly accountKey: string;
  readonly email: string;
  readonly tier: string;
  readonly windowStatus: string;
  readonly windowStartMs: number;
  readonly windowEndMs?: number;
  readonly windowResetMs?: number;
  readonly activePreset?: string;
  readonly activeRangeLabel?: string;
  readonly requestCount: number;
  readonly successCount: number;
  readonly errorCount: number;
  readonly totalTokens: number;
  readonly inputTokens: number;
  readonly cacheReadTokens: number;
  readonly outputTokens: number;
  readonly cacheHitPercent?: number;
  readonly costUsd: number;
  readonly observedCostUsd?: number;
  readonly syncedOtherCostUsd?: number;
  readonly syncedDeviceCount?: number;
  readonly estimatedGapCostUsd?: number;
  readonly estimatedTotalCostUsd?: number;
  readonly hasRemoteGap?: boolean;
  readonly gapRatioPct?: number;
  readonly unattributedCount?: number;
  readonly cacheSavingsUsd: number;
  readonly predictedWeeklyUsd: number;
  readonly remainingWeeklyUsd: number;
  readonly predicted5hUsd: number;
  readonly predictionSource: string;
  readonly predictionConfidence: string;
  readonly totalCleanDeltaFraction?: number;
  readonly calibratedCycleCount?: number;
  readonly budgetScopeLabel?: string;
  readonly calibrationNote?: string;
  readonly buckets?: readonly BucketEstimate[];
  readonly metricMode: string;
  readonly periodLabel?: string;
  readonly officialCostUsd?: number;
  readonly officialLimitUsd?: number;
  readonly creditsUsed?: number;
  readonly creditsTotal?: number;
  readonly usdPer100Credits?: number;
  readonly creditRateSource?: string;
  readonly dailyBurnCredits?: number;
  readonly estDaysLeft?: number;
  readonly syncStatus?: string;
  readonly syncHint?: string;
}

export interface UsageSummariesResponse {
  readonly platform: string;
  readonly updatedAtMs: number;
  readonly currency: string;
  readonly fxRate: number;
  readonly pricingMode: string;
  readonly capabilities: UsageCapabilities;
  readonly summaries: Readonly<Record<string, AccountUsageSummary>>;
  readonly smartRefresh?: SmartRefreshStatus;
}

export interface HealthBucket {
  readonly good: number;
  readonly errors: number;
  readonly recorded: number;
  readonly retryErrorCount: number;
}

export interface SeriesPoint {
  readonly requests: number;
  readonly tokens: number;
  readonly costUsd: number;
}

export interface HeatmapCell {
  readonly startMs: number;
  readonly endMs: number;
  readonly requests: number;
  readonly tokens: number;
  readonly costUsd: number;
}

export interface ModelStat {
  readonly id: string;
  readonly requests: number;
  readonly success: number;
  readonly errors: number;
  readonly recorded: number;
  readonly retryErrorCount: number;
  readonly tokens: number;
  readonly inputTokens: number;
  readonly cacheReadTokens: number;
  readonly outputTokens: number;
  readonly thinkingTokens: number;
  readonly cacheHitPercent?: number;
  readonly costUsd?: number;
  readonly priced: number;
  readonly avgTtftMs?: number;
  readonly p50TtftMs?: number;
  readonly p90TtftMs?: number;
  readonly avgTps?: number;
  readonly peakTps?: number;
  readonly healthBuckets: readonly HealthBucket[];
}

export interface UsageDashboardQuery {
  readonly platform: string;
  readonly preset?: string;
  readonly accountKey?: string;
  readonly modelFilter?: string;
  readonly forceScan?: boolean;
}

export interface UsageDashboardResult {
  readonly platform: string;
  readonly capabilities: UsageCapabilities;
  readonly updatedAtMs: number;
  readonly preset: string;
  readonly rangeStartMs: number;
  readonly rangeEndMs: number;
  readonly rangeResetMs?: number;
  readonly rangeStatus: string;
  readonly activeAccountKey?: string;
  readonly selectedAccount: string;
  readonly availableAccounts: readonly string[];
  readonly hasUnattributed: boolean;
  readonly totalRequests: number;
  readonly successCount: number;
  readonly errorCount: number;
  readonly recordedCount: number;
  readonly retryErrorCount: number;
  readonly totalTokens: number;
  readonly inputTokens: number;
  readonly cacheReadTokens: number;
  readonly outputTokens: number;
  readonly thinkingTokens: number;
  readonly cacheHitPercent?: number;
  readonly costUsd?: number;
  readonly observedCostUsd?: number;
  readonly syncedOtherCostUsd?: number;
  readonly syncedDeviceCount?: number;
  readonly estimatedGapCostUsd?: number;
  readonly estimatedTotalCostUsd?: number;
  readonly hasRemoteGap?: boolean;
  readonly unattributedCount?: number;
  readonly pricedCount: number;
  readonly avgCostUsd?: number;
  readonly cacheSavingsUsd: number;
  readonly currency: string;
  readonly fxRate: number;
  readonly pricingMode: string;
  readonly series: readonly SeriesPoint[];
  readonly heatmap: readonly HeatmapCell[];
  readonly models: readonly ModelStat[];
  readonly bucketEstimates?: readonly BucketEstimate[];
  readonly smartRefresh?: SmartRefreshStatus;
  readonly syncStatus?: string;
  readonly syncHint?: string;
  readonly creditsUsed?: number;
  readonly creditsTotal?: number;
  readonly rangeCreditsUsed?: number;
  readonly usdPer100Credits?: number;
  readonly creditRateSource?: string;
  readonly dailyBurnCredits?: number;
  readonly estDaysLeft?: number;
  readonly creditsLedger?: readonly CreditsDeltaEntry[];
  readonly weeklyHistory?: readonly WeeklyBudgetHistoryEntry[];
  readonly officialShifts?: readonly OfficialQuotaShiftEvent[];
  readonly extra?: Record<string, unknown>;
}

export interface WeeklyBudgetHistoryEntry {
  readonly id: string;
  readonly platform: string;
  readonly accountKey: string;
  readonly bucketKey: string;
  readonly poolKey?: string;
  readonly label?: string;
  readonly tier?: string;
  readonly pricingMode?: string;
  readonly cycleStartMs: number;
  readonly resetTimeMs: number;
  readonly impliedBudgetUsd: number;
  readonly finalBudgetUsd: number;
  readonly baselineBeforeUsd?: number;
  readonly shiftKind?: string;
  readonly shiftPct?: number;
  readonly cleanCostUsd: number;
  readonly cleanDeltaFraction: number;
  readonly cleanRequests: number;
  readonly cleanSegments: number;
  readonly observedLocalUsd: number;
  readonly syncedOtherUsd?: number;
  readonly estimatedGapUsd?: number;
  readonly hasRemoteGap?: boolean;
  readonly creditsUsed?: number;
  readonly creditsTotal?: number;
  readonly cleanDeltaCredits?: number;
  readonly usdPer100Credits?: number;
  readonly confidence: string;
  readonly updatedAt: number;
}

export interface OfficialQuotaShiftEvent {
  readonly id: string;
  readonly platform: string;
  readonly accountKey: string;
  readonly bucketKey: string;
  readonly poolKey?: string;
  readonly label?: string;
  readonly tier?: string;
  readonly pricingMode?: string;
  readonly cycleStartMs: number;
  readonly resetTimeMs: number;
  readonly detectedAtMs: number;
  readonly kind: "shrink" | "expand" | string;
  readonly unitKind?: string;
  readonly baselineBeforeUsd: number;
  readonly newBudgetUsd: number;
  readonly shiftPct: number;
  readonly cleanDeltaFraction: number;
  readonly cleanRequests: number;
  readonly evidence?: string;
}

export interface WeeklyBudgetHistoryResult {
  readonly platform: string;
  readonly accountKey: string;
  readonly entries: readonly WeeklyBudgetHistoryEntry[];
  readonly officialShifts: readonly OfficialQuotaShiftEvent[];
}

export interface UsageEventsQuery {
  readonly platform: string;
  readonly errorsOnly?: boolean;
  readonly query?: string;
  readonly accountKey?: string;
  readonly model?: string;
  readonly modelGroup?: string;
  readonly status?: string;
  readonly offset?: number;
  readonly limit?: number;
  readonly forceScan?: boolean;
}

export interface UsageEventsPage {
  readonly platform: string;
  readonly capabilities: UsageCapabilities;
  readonly updatedAtMs: number;
  readonly total: number;
  readonly offset: number;
  readonly limit: number;
  readonly hasMore: boolean;
  readonly currency: string;
  readonly fxRate: number;
  readonly pricingMode: string;
  readonly availableAccounts: readonly string[];
  readonly availableModels: readonly string[];
  readonly hasUnattributed: boolean;
  readonly anomalyCount: number;
  readonly syncStatus?: string;
  readonly syncHint?: string;
  readonly items: readonly UsageEvent[];
}

export interface PricingRate {
  readonly model: string;
  readonly input: number;
  readonly cache: number;
  readonly output: number;
  readonly cacheWrite?: number;
  readonly cacheWriteTtl?: string;
  readonly until?: string;
  readonly nextInput?: number;
  readonly nextCache?: number;
  readonly nextOutput?: number;
  readonly source: string;
  readonly verifiedAt: string;
}

export interface PricingState {
  readonly platform: string;
  readonly rates: readonly PricingRate[];
  readonly checkedAt: string;
  readonly source: string;
  readonly status: string;
  readonly currency: string;
  readonly pricingMode: string;
  readonly fxRates: Readonly<Record<string, number>>;
  readonly fxUpdatedAt?: number;
  readonly fxSource?: string;
}

export interface AccountUsagePref {
  readonly platform: string;
  readonly accountKey: string;
  readonly preset: string;
  readonly activeTab: string;
  readonly heatmapMetric: "tokens" | "requests" | "cost" | string;
  readonly modelFilter?: string;
  readonly eventModel?: string;
  readonly eventModelGroup?: string;
  readonly eventStatus?: string;
  readonly updatedAt: number;
}

export interface AccountUsagePrefPatch {
  readonly platform: string;
  readonly accountKey: string;
  readonly preset?: string;
  readonly activeTab?: string;
  readonly heatmapMetric?: string;
  readonly modelFilter?: string;
  readonly eventModel?: string;
  readonly eventModelGroup?: string;
  readonly eventStatus?: string;
}

export interface UsageAttributionReport {
  readonly instanceBoundDirs: number;
  readonly logAnchors: number;
  readonly windowAnchors: number;
  readonly credMtimeAnchors: number;
}

export interface PlatformRecoverySummary {
  readonly platform: string;
  readonly displayName: string;
  readonly sourceLabel: string;
  readonly supportsLocalScan: boolean;
  readonly candidateFiles: number;
  readonly instanceDirs: number;
  readonly totalBytes: number;
  readonly newestFileMs?: number;
  readonly bootstrappedAt?: number;
  readonly lastScanAt?: number;
  readonly accountCount: number;
  readonly gapAccountCount: number;
  readonly unattributedCount: number;
  readonly totalParsedEvents: number;
  readonly availableAccountKeys?: readonly string[];
  readonly needsBootstrap: boolean;
}

export interface UsageRecoveryStatus {
  readonly shouldPrompt: boolean;
  readonly promptReason?: string;
  readonly promptFingerprint: string;
  readonly totalFiles: number;
  readonly totalGapAccounts: number;
  readonly totalUnattributed: number;
  readonly platforms: readonly PlatformRecoverySummary[];
}

export interface PlatformRecoveryRunResult {
  readonly platform: string;
  readonly displayName: string;
  readonly scannedFiles: number;
  readonly parsedEvents: number;
  readonly attributedEvents: number;
  readonly unattributedEvents: number;
  readonly calibratedAccounts: number;
  readonly gapAccounts: number;
  readonly attribution?: UsageAttributionReport;
  readonly availableAccountKeys?: readonly string[];
  readonly error?: string;
}

export interface UsageRecoveryRunResult {
  readonly scope: string;
  readonly cancelled?: boolean;
  readonly completedAtMs: number;
  readonly totalEvents: number;
  readonly totalAttributed: number;
  readonly totalUnattributed: number;
  readonly totalCalibrated: number;
  readonly platforms: readonly PlatformRecoveryRunResult[];
}
