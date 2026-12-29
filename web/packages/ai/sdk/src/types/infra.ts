export type AutoSwitchSelectionStrategy = "fefo" | "max_quota" | "priority";
export type AutoSwitchExecutionMode = "turn_boundary" | "immediate_restart";
export type TaskResumeMode = "auto" | "direct_only" | "handoff_only";

export interface AutoSwitchCandidateView {
  readonly id: string;
  readonly title: string;
  readonly subtitle?: string;
  readonly planLabel?: string;
  readonly primaryMetric: string;
  readonly effectivePct?: number;
  readonly reasonTag: string;
  readonly prewarmed?: boolean;
  readonly warmedAtMs?: number;
}

export interface AutoSwitchSkippedAccount {
  readonly id: string;
  readonly title: string;
  readonly reason: "abnormal" | "quarantined" | "low_quota" | "out_of_scope" | "wrong_partition" | string;
  readonly detail?: string;
}

export interface AutoSwitchEventSummary {
  readonly kind: "switched" | "blocked" | "deferred" | "storm_tripped" | "verify_failed" | string;
  readonly reason: string;
  readonly detail?: string;
  readonly targetTitle?: string;
  readonly atMs: number;
}

export interface AutoSwitchRuntimeView {
  readonly guardDetail?: string;
  readonly turnAware?: boolean;
  readonly credentialsOnly?: boolean;
  readonly attempt?: number;
  readonly enabled: boolean;
  readonly state:
    | "disabled"
    | "monitoring"
    | "prewarming"
    | "waiting_turn_end"
    | "storm_cooldown"
    | "cooldown"
    | "no_candidate"
    | "unsupported"
    | string;
  readonly detectionMode: "realtime_watcher" | "adaptive_poll" | string;
  readonly executionMode: AutoSwitchExecutionMode | string;
  readonly selectionStrategy: AutoSwitchSelectionStrategy | string;
  readonly activeAccountId?: string;
  readonly activeTitle?: string;
  readonly activeMetric?: string;
  readonly activeHealth?: string;
  readonly triggerHint?: string;
  readonly burnRatePctPerMin?: number;
  readonly etaSeconds?: number;
  readonly cooldownRemainingSec?: number;
  readonly stormActive?: boolean;
  readonly stormLevel?: number;
  readonly stormReason?: string;
  readonly lastEvent?: AutoSwitchEventSummary;
  readonly debugLogEnabled?: boolean;
  readonly debugLogPath?: string;
  readonly pendingTurnWaitSec?: number;
  readonly pendingTargetTitle?: string;
  readonly lastSignalAgeMs?: number;
  readonly candidates?: readonly AutoSwitchCandidateView[];
  readonly skipped?: readonly AutoSwitchSkippedAccount[];
  readonly quarantinedCount?: number;
  readonly abnormalCount?: number;
  readonly lowQuotaCount?: number;
  readonly outOfScopeCount?: number;
}

export interface AutoSwitchDryRunResult {
  readonly platform: string;
  readonly enabled: boolean;
  readonly wouldTriggerNow: boolean;
  readonly triggerReason?: string;
  readonly urgent?: boolean;
  readonly blockedReason?: string;
  readonly plannedAction: "none" | "sync_idle_credentials" | "turn_boundary_wait" | "immediate_restart" | string;
  readonly clientRunning: boolean;
  readonly detectionMode: "realtime_watcher" | "adaptive_poll" | string;
  readonly nextCandidate?: AutoSwitchCandidateView;
  readonly candidateCount: number;
  readonly evaluatedAtMs: number;
}

export interface TaskResumeResult {
  readonly attempted: boolean;
  readonly succeeded: boolean;
  readonly mode: "direct_resume" | "handoff_relay" | "circuit_open" | "skipped" | "failed" | string;
  readonly sessionId?: string;
  readonly workspaceDir?: string;
  readonly message?: string;
  readonly error?: string;
  readonly relayCount?: number;
  readonly executedAtMs?: number;
}

export interface AutoSwitchGuardTunables {
  readonly selectionStrategy?: AutoSwitchSelectionStrategy;
  readonly executionMode?: AutoSwitchExecutionMode;
  readonly cooldownSeconds?: number;
  readonly urgentBypassCooldown?: boolean;
  readonly minCandidateRemaining?: number;
  readonly failQuarantineMinutes?: number;
  readonly autoResumeEnabled?: boolean;
  readonly autoResumeMode?: TaskResumeMode;
  readonly autoResumePrompt?: string;
  readonly autoResumeMaxRelays?: number;
  readonly autoResumeIncludeGit?: boolean;
  readonly debugLogEnabled?: boolean;
}

export interface PercentAutoSwitchConfig extends AutoSwitchGuardTunables {
  readonly alertEnabled: boolean;
  readonly autoSwitchEnabled: boolean;
  readonly threshold: number;
  readonly scopeMode: "all" | "group" | "selected";
  readonly candidateGroupId?: string;
  readonly candidateAccountIds?: readonly string[];
}

export interface AutoBackupSettings {
  readonly enabled: boolean;
  readonly intervalHours: number;
  readonly retentionDays: number;
  readonly maxCount: number;
  readonly format: "vault" | "encrypted";
  readonly lastBackupAt?: number;
}

export interface QuotaRefreshStrategySettings {
  readonly mode: "hybrid" | "local_first" | "remote_first" | "manual_only" | "custom";
  readonly activeRefreshMinutes: number;
  readonly autoRefreshMinutes: number;
  readonly foregroundRefreshEnabled: boolean;
  readonly quietHoursEnabled: boolean;
  readonly quietHoursStart: string;
  readonly quietHoursEnd: string;
  readonly resetDueAutoVerify: boolean;
  readonly localPollSeconds: number;
  readonly budgetSourceMode: "auto" | "ewma_prior" | "prior_only";
  readonly floorClampPct: number;
  readonly crossResetVirtualAnchor: boolean;
  readonly remoteGapAntiPollution: boolean;
  readonly lowQuotaPreGuardVerify: boolean;
  readonly localCalcDebugLog: boolean;
  readonly tokenKeepaliveEnabled?: boolean;
  readonly platformAutoRefresh?: Readonly<Record<string, boolean>>;
  readonly platformLiveProjection?: Readonly<Record<string, boolean>>;
}

export interface PlatformQuotaStrategyEntry {
  readonly strategy: QuotaRefreshStrategySettings;
  readonly customProfile?: QuotaRefreshStrategySettings;
  readonly pricingMode: "standard" | "promo";
  readonly displayCurrency?: string;
  readonly pluginSettings?: Readonly<Record<string, unknown>>;
  readonly customPluginSettings?: Readonly<Record<string, unknown>>;
}

export interface GlobalAISettings {
  readonly platformStrategies?: Readonly<Record<string, PlatformQuotaStrategyEntry>>;
  readonly platformStrategiesMigratedV1?: boolean;
  readonly platformDefaultModeMigratedV1?: boolean;
  readonly localFirstZeroAutoMigratedV1?: boolean;
  readonly privacyMode: boolean;
  readonly customClientPaths?: Readonly<Record<string, string>>;
  readonly displayCurrency: string;
  readonly pricingMode: "standard" | "promo";
  readonly refreshStrategy: QuotaRefreshStrategySettings;
  readonly quotaRefreshCustomProfile?: QuotaRefreshStrategySettings;
  readonly autoBackup: AutoBackupSettings;
  readonly wakeupRiskAccepted: boolean;
  readonly scheduledPollingResetV1?: boolean;
}

export interface CLIStatusItem {
  readonly id: string;
  readonly platform: string;
  readonly displayName: string;
  readonly packageName?: string;
  readonly description?: string;
  readonly available: boolean;
  readonly compatible: boolean;
  readonly compatReason?: string;
  readonly state: string;
  readonly version?: string;
  readonly latestVersion?: string;
  readonly updateAvailable?: boolean;
  readonly minimumVersion?: string;
  readonly binaryPath?: string;
  readonly configuredPath?: string;
  readonly usesConfiguredPath?: boolean;
  readonly customPathKey?: string;
  readonly source?: string;
  readonly upgradeStrategy?: string;
  readonly upgradeCommand?: string;
  readonly installCommand?: string;
  readonly releaseUrl?: string;
  readonly installDir?: string;
  readonly canUpgrade?: boolean;
  readonly canFallbackManaged?: boolean;
  readonly installing?: boolean;
  readonly installPhase?: string;
  readonly installMethod?: string;
  readonly targetVersion?: string;
  readonly receivedBytes?: number;
  readonly totalBytes?: number;
  readonly installError?: string;
  readonly message?: string;
  readonly checkedAtMs?: number;
}

export interface ProxyProbeResult {
  readonly reachable: boolean;
  readonly latencyMs: number;
  readonly exitIp?: string;
  readonly countryCode?: string;
  readonly countryName?: string;
  readonly region?: string;
  readonly city?: string;
  readonly isp?: string;
  readonly countryMatched: boolean;
  readonly error?: string;
  readonly checkedAt: number;
}

export interface ProxyProfileView {
  readonly id: string;
  readonly name: string;
  readonly scheme: string;
  readonly host: string;
  readonly port: number;
  readonly username?: string;
  readonly hasPassword: boolean;
  readonly displayEndpoint: string;
  readonly expectedCountry?: string;
  readonly bypassList?: string;
  readonly notes?: string;
  readonly lastProbe?: ProxyProbeResult;
  readonly createdAt: number;
  readonly updatedAt: number;
}

export interface ProxyBindingConfig {
  readonly mode?: "account" | "inherit" | "direct" | "profile" | "custom";
  readonly profileId?: string;
  readonly customUrl?: string;
  readonly customUrlRedacted?: string;
  readonly expectedCountry?: string;
  readonly bypassList?: string;
  readonly failClosed?: boolean;
  readonly strictDnsGuard?: boolean;
  readonly webrtcLeakGuard?: boolean;
}

export interface DeviceFingerprintProfile {
  readonly id: string;
  readonly name: string;
  readonly source: "generated" | "captured_host" | "manual";
  readonly platformHint?: string;
  readonly machineId: string;
  readonly macMachineId: string;
  readonly devDeviceId: string;
  readonly sqmId: string;
  readonly serviceMachineId: string;
  readonly cliMachineId: string;
  readonly notes?: string;
  readonly createdAt: number;
  readonly updatedAt: number;
}

export interface ManagedInstance {
  readonly id: string;
  readonly platform: string;
  readonly name: string;
  readonly isDefault?: boolean;
  readonly profileDir: string;
  readonly bindAccountId?: string;
  readonly launchMode: string;
  readonly targetVariant?: string;
  readonly extensionsMode?: string;
  readonly syncEditorPrefs?: boolean;
  readonly workDir?: string;
  readonly extraArgs?: string;
  readonly fingerprintMode?: string;
  readonly fingerprintId?: string;
  readonly inlineFingerprint?: DeviceFingerprintProfile;
  readonly disableTelemetry?: boolean;
  readonly proxy?: ProxyBindingConfig;
  readonly lastPid?: number;
  readonly running: boolean;
  readonly createdAt: number;
  readonly lastLaunchedAt?: number;
  readonly lastExitIp?: string;
  readonly lastExitCountry?: string;
  readonly effectiveProxyLabel?: string;
  readonly activeBridgeAddr?: string;
  readonly localStateReady?: boolean;
  readonly fingerprintLabel?: string;
  readonly fingerprintShort?: string;
  readonly isolationWarnings?: readonly string[];
}

export interface InstancePreflightCheck {
  readonly key: string;
  readonly label: string;
  readonly status: "pass" | "warn" | "block";
  readonly message: string;
  readonly detail?: string;
}

export interface InstancePreflightReport {
  readonly instanceId: string;
  readonly canStart: boolean;
  readonly blockingError?: string;
  readonly effectiveProxyLabel?: string;
  readonly proxyProbe?: ProxyProbeResult;
  readonly checks: readonly InstancePreflightCheck[];
  readonly checkedAt: number;
}

export interface WakeupTask {
  readonly id: string;
  readonly platform: string;
  readonly name: string;
  readonly enabled: boolean;
  readonly mode: "schedule" | "on_reset";
  readonly times?: readonly string[];
  readonly accountIds?: readonly string[];
  readonly model?: string;
  readonly lastRunAt?: number;
  readonly lastStatus?: string;
  readonly lastSummary?: string;
  readonly createdAt: number;
}

export interface WakeupHistoryEntry {
  readonly id: string;
  readonly taskId: string;
  readonly taskName: string;
  readonly platform: string;
  readonly trigger: string;
  readonly total: number;
  readonly succeeded: number;
  readonly failed: number;
  readonly summary: string;
  readonly durationMs: number;
  readonly executedAt: number;
}

export interface ImportPlatformPreview {
  readonly platform: string;
  readonly label: string;
  readonly count: number;
  readonly newCount: number;
  readonly mergeCount: number;
  readonly samples?: readonly string[];
}

export interface ImportSkippedPlatform {
  readonly platform: string;
  readonly count: number;
  readonly reason: string;
}

export interface ImportPreviewResult {
  readonly previewId: string;
  readonly detectedFormat: string;
  readonly sourceLabel: string;
  readonly exportedAt?: string;
  readonly encrypted: boolean;
  readonly needsPassphrase: boolean;
  readonly totalAccounts: number;
  readonly groupCount: number;
  readonly platforms: readonly ImportPlatformPreview[];
  readonly skippedPlatforms?: readonly ImportSkippedPlatform[];
  readonly warnings?: readonly string[];
}

export interface ImportFailureSample {
  readonly platform?: string;
  readonly label?: string;
  readonly reason: string;
}

export interface ImportCommitResult {
  readonly importedCount: number;
  readonly updatedCount: number;
  readonly groupCount: number;
  readonly skippedCount: number;
  readonly skippedReasons?: readonly ImportFailureSample[];
  readonly platforms: readonly string[];
  readonly detectedFormat?: string;
  readonly encrypted?: boolean;
  readonly needsPassphrase?: boolean;
  readonly platformSummaries?: readonly ImportPlatformPreview[];
}

export interface ExportRequest {
  readonly mode: "encrypted" | "cockpit_json";
  readonly platform?: string;
  readonly accountIds?: readonly string[];
  readonly passphrase?: string;
  readonly savePath?: string;
  readonly stripPersonalMeta?: boolean;
}

export interface ExportResult {
  readonly mode: string;
  readonly format: string;
  readonly accountCount: number;
  readonly encrypted: boolean;
  readonly savedPath?: string;
  readonly decryptorPath?: string;
  readonly content?: string;
}

export interface AutoBackupEntry {
  readonly fileName: string;
  readonly filePath: string;
  readonly format: string;
  readonly trigger: string;
  readonly sizeBytes: number;
  readonly accountCount: number;
  readonly createdAt: number;
}
