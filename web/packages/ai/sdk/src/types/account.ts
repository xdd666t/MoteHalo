import type { ReactNode } from "react";
import type { AccountUsageSummary, LiveQuotaWindowMeta } from "./usage";
import type {
  AutoSwitchRuntimeView,
  DeviceFingerprintProfile,
  GlobalAISettings,
  ManagedInstance,
  ProxyBindingConfig,
  ProxyProfileView,
  TaskResumeResult,
  WakeupHistoryEntry,
  WakeupTask,
} from "./infra";

export interface GlyphLayerSpec {
  readonly path: string;
  readonly opacity: number;
}

export interface PathKeySpec {
  readonly key: string;
  readonly label: string;
}

export interface PlatformDescriptor {
  readonly id: string;
  readonly displayName: string;
  readonly shortName: string;
  readonly microCode: string;
  readonly brandColorLight: string;
  readonly brandColorDark: string;
  readonly brandSoftBg?: string;
  readonly glyphKind: string;
  readonly glyphLayers?: readonly GlyphLayerSpec[];
  readonly glyphScale?: number;
  readonly subtitle: string;
  readonly order: number;
  readonly defaultPinned: boolean;
  readonly supportsOAuth: boolean;
  readonly supportsCheckin: boolean;
  readonly supportsUsage: boolean;
  readonly supportsLive: boolean;
  readonly supportsMulti: boolean;
  readonly supportsWakeup: boolean;
  readonly supportsTaskResume?: boolean;
  readonly supportsTokenKeepalive?: boolean;
  readonly autoSwitchUnsupported?: boolean;
  readonly defaultAutoRefreshDisabled?: boolean;
  readonly defaultPollingOffInHybrid?: boolean;
  readonly defaultStrategyMode?: "hybrid" | "local_first" | "remote_first" | "manual_only" | "custom";
  readonly defaultCurrency?: string;
  readonly partitions?: readonly PathKeySpec[];
  readonly pathKeys?: readonly PathKeySpec[];
}

export type AccountHealth = "healthy" | "abnormal";

export interface QuotaChip {
  readonly key?: string;
  readonly label: string;
  readonly percentage: number;
  readonly valueText?: string;
  readonly resetAtMs?: number;
  readonly resetHint?: string;
  readonly tooltip?: string;
  readonly tone?: "success" | "warning" | "danger" | "neutral" | "accent";
  readonly live?: LiveQuotaWindowMeta;
}

export interface AccountProjection {
  readonly id: string;
  readonly platform: string;
  readonly title: string;
  readonly subtitle?: string;
  readonly planLabel: string;
  readonly tierKey: string;
  readonly partitionKey?: string;
  readonly partitionLabel?: string;
  readonly health: AccountHealth;
  readonly score: number;
  readonly secondaryScore?: number;
  readonly priority?: number;
  readonly remainingPct?: number;
  readonly primaryMetric: string;
  readonly secondaryMetric?: string;
  readonly resetAtMs?: number;
  readonly resetHint?: string;
  readonly expiresAtMs?: number;
  readonly quotaChips?: readonly QuotaChip[];
  readonly statusWarning?: string;
  readonly groupId?: string;
  readonly tags?: readonly string[];
  readonly notes?: string;
  readonly searchHaystack: string;
  readonly canRefresh: boolean;
  readonly canSwitch: boolean;
  readonly canCheckin: boolean;
  readonly checkedInToday?: boolean;
  readonly recommendReason?: string;
  readonly eligibleForAuto: boolean;
  readonly unlimited?: boolean;
  readonly expiringSoon?: boolean;
  readonly lastUsedAt?: number;
}

export interface PublicAccountEnvelope<TPayload = Record<string, unknown>, TQuota = Record<string, unknown>> {
  readonly id: string;
  readonly platform: string;
  readonly identity: string;
  readonly displayName?: string;
  readonly partitionKey?: string;
  readonly groupId?: string;
  readonly tags?: readonly string[];
  readonly notes?: string;
  readonly priority: number;
  readonly status?: string;
  readonly requiresReauth: boolean;
  readonly reauthReason?: string;
  readonly quotaError?: string;
  readonly hasCredentials: boolean;
  readonly payload?: TPayload;
  readonly quota?: TQuota;
  readonly projection: AccountProjection;
  readonly createdAt: number;
  readonly lastUsedAt: number;
  readonly lastSwitchedAt?: number;
  readonly lastRefreshedAt: number;
}

export interface PlatformSummary {
  readonly platform: string;
  readonly total: number;
  readonly healthy: number;
  readonly abnormal: number;
  readonly checkinCapable?: number;
  readonly checkedIn?: number;
  readonly extraBadge?: string;
  readonly extraBadgeHint?: string;
  readonly extraBadgeTone?: "neutral" | "success" | "warning" | "danger";
  readonly activeAccount?: AccountProjection;
  readonly recommended?: AccountProjection;
}

export interface ClientTargetStatus {
  readonly id: string;
  readonly label: string;
  readonly detected: boolean;
  readonly running: boolean;
  readonly path?: string;
  readonly activeAccountId?: string;
  readonly activeLabel?: string;
  readonly synced: boolean;
  readonly detail?: string;
}

export interface ClientStatus {
  readonly platform: string;
  readonly displayName: string;
  readonly detected: boolean;
  readonly running: boolean;
  readonly credentialPath?: string;
  readonly clientExePath?: string;
  readonly clientExeExists: boolean;
  readonly installKind?: string;
  readonly storeAppId?: string;
  readonly installedVersion?: string;
  readonly activeAccountId?: string;
  readonly activeLabel?: string;
  readonly diskMatched: boolean;
  readonly syncWarning?: string;
  readonly detail?: string;
  readonly targets?: readonly ClientTargetStatus[];
}

export interface ExternalDriftEvent {
  readonly platform: string;
  readonly displayName: string;
  readonly fromAccountId?: string;
  readonly fromLabel?: string;
  readonly toAccountId: string;
  readonly toLabel: string;
  readonly rebounded: boolean;
  readonly syncWarning?: string;
  readonly detail?: string;
  readonly detectedAtMs: number;
}

export interface AccountGroup {
  readonly id: string;
  readonly platform: string;
  readonly name: string;
  readonly order: number;
  readonly createdAt: number;
}

export interface AccountTag {
  readonly id: string;
  readonly platform: string;
  readonly name: string;
  readonly order: number;
  readonly createdAt: number;
}

export interface OAuthSessionView {
  readonly platform: string;
  readonly mode: string;
  readonly loginId: string;
  readonly authUrl: string;
  readonly builtinWindow?: boolean;
  readonly userCode?: string;
  readonly callbackHint?: string;
  readonly reauthAccountId?: string;
  readonly status: "pending" | "completed" | "failed" | "cancelled";
  readonly error?: string;
  readonly warning?: string;
  readonly validationUrl?: string;
  readonly expiresAt: number;
}

export interface PlatformSnapshot<
  TPayload = Record<string, unknown>,
  TQuota = Record<string, unknown>,
  TSettings = Record<string, unknown>,
> {
  readonly platform: string;
  readonly revision: number;
  readonly descriptor: PlatformDescriptor;
  readonly activeAccountId?: string;
  readonly accounts: readonly PublicAccountEnvelope<TPayload, TQuota>[];
  readonly summary: PlatformSummary;
  readonly client: ClientStatus;
  readonly groups: readonly AccountGroup[];
  readonly tags: readonly AccountTag[];
  readonly instances: readonly ManagedInstance[];
  readonly wakeupTasks: readonly WakeupTask[];
  readonly platformSettings: TSettings;
  readonly globalSettings: GlobalAISettings;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly fingerprintProfiles: readonly DeviceFingerprintProfile[];
  readonly accountProxies: Readonly<Record<string, ProxyBindingConfig>>;
  readonly accountFingerprints: Readonly<Record<string, string>>;
  readonly platformProxy?: ProxyBindingConfig;
  readonly oauthSession?: OAuthSessionView;
  readonly lastTaskResume?: TaskResumeResult;
  readonly autoSwitchView?: AutoSwitchRuntimeView;
  readonly updatedAtMs: number;
}

export interface OverviewPlatformCard {
  readonly descriptor: PlatformDescriptor;
  readonly revision: number;
  readonly activeAccountId?: string;
  readonly activeEnvelope?: PublicAccountEnvelope;
  readonly summary: PlatformSummary;
  readonly client: ClientStatus;
  readonly accounts: readonly AccountProjection[];
  readonly groups?: readonly AccountGroup[];
}

export interface OverviewSnapshot {
  readonly revision: number;
  readonly catalog: readonly PlatformDescriptor[];
  readonly globalSettings: GlobalAISettings;
  readonly platforms: readonly OverviewPlatformCard[];
  readonly totalAccounts: number;
  readonly healthyAccounts: number;
  readonly abnormalAccounts: number;
  readonly recycledCount: number;
  readonly detectedClients: number;
  readonly oauthSession?: OAuthSessionView;
  readonly liveQuotaLogPath?: string;
  readonly updatedAtMs: number;
}

export interface CheckinState {
  readonly checkedInToday: boolean;
  readonly active: boolean;
  readonly lastCheckinAt?: number;
  readonly lastMessage?: string;
  readonly extra?: Record<string, unknown>;
}

export interface CheckinAccountLog {
  readonly accountId: string;
  readonly label: string;
  readonly status: "ok" | "already" | "skipped" | "failed";
  readonly message?: string;
}

export interface CheckinLogRecord {
  readonly id: string;
  readonly platform: string;
  readonly trigger: string;
  readonly successCount: number;
  readonly alreadyCheckedCount: number;
  readonly failedCount: number;
  readonly entries?: readonly CheckinAccountLog[];
  readonly createdAt: number;
}

export interface SwitchOptions {
  readonly platform: string;
  readonly id: string;
  readonly target?: string;
  readonly workDir?: string;
  readonly instanceId?: string;
  readonly trigger?: string;
}

export interface SwitchResult {
  readonly credentialsVerified?: boolean;
  readonly clientReady?: boolean;
  readonly operationId?: string;
  readonly platform: string;
  readonly accountId: string;
  readonly accountLabel: string;
  readonly snapshotId?: string;
  readonly writtenTarget?: string;
  readonly restarted: boolean;
  readonly restartWarn?: string;
  readonly message?: string;
}

export interface SwitchHistoryEntry {
  readonly outcome?: string;
  readonly id: string;
  readonly platform: string;
  readonly accountId: string;
  readonly accountLabel: string;
  readonly trigger: string;
  readonly reason?: string;
  readonly writtenTarget?: string;
  readonly snapshotId?: string;
  readonly canRollback: boolean;
  readonly createdAt: number;
}

export interface RecycledAccountView {
  readonly recycleId: string;
  readonly platform: string;
  readonly accountId: string;
  readonly label: string;
  readonly planLabel?: string;
  readonly deletedAt: number;
}

export interface ProgressTrack {
  readonly key?: string;
  readonly platform?: string;
  readonly done?: number;
  readonly completed?: number;
  readonly total: number;
  readonly succeeded: number;
  readonly failed: number;
  readonly currentKey?: string;
  readonly currentLabel?: string;
  readonly label?: string;
  readonly status: string;
}

export interface SwitchProgressStep {
  readonly key: string;
  readonly title: string;
  readonly detail?: string;
  readonly status: "pending" | "running" | "done" | "skipped" | "warning" | "failed";
  readonly elapsedMs?: number;
}

export interface SwitchSessionCustomTitles {
  readonly running: string;
  readonly completed: string;
  readonly completedWarning?: string;
  readonly failed: string;
  readonly minimizedRunning?: string;
  readonly minimizedCompleted?: string;
  readonly minimizedFailed?: string;
  readonly footerHint?: string;
}

export interface CustomSwitchSessionInit {
  readonly taskId?: string;
  readonly platform: string;
  readonly platformLabel?: string;
  readonly accountId: string;
  readonly accountLabel: string;
  readonly steps: readonly SwitchProgressStep[];
  readonly customTitles?: SwitchSessionCustomTitles;
  readonly customRetry?: () => Promise<void> | void;
}

export interface SwitchSessionState {
  readonly taskId?: string;
  readonly platform: string;
  readonly platformLabel: string;
  readonly accountId: string;
  readonly accountLabel: string;
  readonly trigger: string;
  readonly minimized: boolean;
  readonly status: "running" | "completed" | "failed";
  readonly phase?: string;
  readonly message?: string;
  readonly detail?: string;
  readonly warning?: string;
  readonly error?: string;
  readonly cooldownMs?: number;
  readonly startedAtMs: number;
  readonly finishedAtMs?: number;
  readonly steps: readonly SwitchProgressStep[];
  readonly retryOpts?: SwitchOptions;
  readonly customTitles?: SwitchSessionCustomTitles;
  readonly customRetry?: () => Promise<void> | void;
}

export interface ProgressFailureItem {
  readonly label: string;
  readonly reason: string;
}

export interface ProgressEvent {
  readonly taskId: string;
  readonly kind: string;
  readonly platform?: string;
  readonly accountId?: string;
  readonly trigger?: string;
  readonly phase?: string;
  readonly detail?: string;
  readonly cooldownMs?: number;
  readonly done?: number;
  readonly completed?: number;
  readonly total: number;
  readonly succeeded: number;
  readonly already?: number;
  readonly failed: number;
  readonly currentKey?: string;
  readonly currentLabel?: string;
  readonly label?: string;
  readonly message?: string;
  readonly activeTrack?: string;
  readonly status: "running" | "completed" | "failed" | "cancelled";
  readonly tracks?: readonly ProgressTrack[];
  readonly steps?: readonly SwitchProgressStep[];
  readonly failures?: readonly ProgressFailureItem[];
}

export interface CompactQuotaChip {
  readonly label: string;
  readonly pct: number;
  readonly hint?: string;
  readonly tooltip?: string;
}

export interface CompactAccountItem {
  readonly platform: string;
  readonly id: string;
  readonly title: string;
  readonly rawIdentity: string;
  readonly planLabel: string;
  readonly isActive: boolean;
  readonly chips: readonly CompactQuotaChip[];
  readonly creditsText?: string;
  readonly warning?: string;
  readonly warningTone?: "warning" | "danger";
  readonly alertAction?: ReactNode;
  readonly canRefresh: boolean;
  readonly canCheckin?: boolean;
  readonly checkedInToday?: boolean;
  readonly extraAction?: {
    readonly kind: "install_cli" | "refresh" | "reauth";
    readonly label: string;
    readonly tooltip?: string;
    readonly disabled?: boolean;
    readonly spinning?: boolean;
    readonly onClick: () => void;
  };
}

export interface UnifiedTableRow {
  readonly platform: string;
  readonly id: string;
  readonly title: string;
  readonly rawIdentity: string;
  readonly planLabel: string;
  readonly isActive: boolean;
  readonly groupName?: string;
  readonly tags?: readonly string[];
  readonly notes?: string;
  readonly quotaSummary?: string;
  readonly quotaTooltip?: string;
  readonly quotaPercent?: number;
  readonly primaryMetric?: string;
  readonly secondaryMetric?: string;
  readonly resetHint?: string;
  readonly statusWarn?: string;
  readonly statusWarning?: string;
  readonly warningTone?: "warning" | "danger";
  readonly alertAction?: ReactNode;
  readonly chips?: readonly CompactQuotaChip[];
  readonly canRefresh: boolean;
  readonly canSwitch?: boolean;
  readonly canCheckin?: boolean;
  readonly checkedInToday?: boolean;
  readonly extraAction?: CompactAccountItem["extraAction"];
}

export type AccountDetailTab = "quota" | "risk" | "profile" | "local";

export type AccountRiskEventKind =
  | "risk_triggered"
  | "banned"
  | "reauth_required"
  | "recovered"
  | "manual_note";

export type AccountRiskEventSource = "auto" | "manual" | "baseline";

export interface AccountRiskEvent {
  readonly id: string;
  readonly platform: string;
  readonly accountId: string;
  readonly kind: AccountRiskEventKind | string;
  readonly reasonCode?: string;
  readonly summary: string;
  readonly rawDetail?: string;
  readonly source: AccountRiskEventSource | string;
  readonly note?: string;
  readonly occurredAt: number;
  readonly lastObservedAt?: number;
  readonly resolvedAt?: number;
  readonly durationMs?: number;
  readonly updatedAt?: number;
}

export interface AccountRiskSummary {
  readonly currentlyAtRisk: boolean;
  readonly currentKind?: string;
  readonly currentReasonCode?: string;
  readonly currentSummary?: string;
  readonly currentSinceAt?: number;
  readonly currentDurationMs?: number;
  readonly totalRiskCount: number;
  readonly recoveredCount: number;
  readonly lastRiskAt?: number;
  readonly lastRecoveredAt?: number;
}

export interface AccountCheckinItem {
  readonly id: string;
  readonly trigger?: string;
  readonly status: "ok" | "already" | "skipped" | "failed" | string;
  readonly message?: string;
  readonly createdAt: number;
}

export interface AccountLocalActivity {
  readonly switchHistory: readonly SwitchHistoryEntry[];
  readonly wakeupHistory: readonly WakeupHistoryEntry[];
  readonly checkinLogs: readonly AccountCheckinItem[];
  readonly usageSummary?: AccountUsageSummary;
}

export interface AccountDetailView {
  readonly platform: string;
  readonly accountId: string;
  readonly riskSummary: AccountRiskSummary;
  readonly riskTimeline: readonly AccountRiskEvent[];
  readonly localActivity: AccountLocalActivity;
}
