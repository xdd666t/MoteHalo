import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AutoSwitchGuardTunables, LiveQuotaWindowMeta } from "@motehalo/ai-sdk";

export interface CodexPayload {
  readonly authMode?: "oauth" | "apikey";
  readonly userId?: string;
  readonly planType?: string;
  readonly accountId?: string;
  readonly organizationId?: string;
  readonly accountName?: string;
  readonly accountStructure?: string;
  readonly subscriptionActiveUntil?: string;
  readonly apiBaseUrl?: string;
  readonly apiModel?: string;
  readonly apiKeyMasked?: string;
  readonly boundOAuthAccountId?: string;
  readonly tokenGeneration?: number;
  readonly tokenRevoked?: boolean;
  readonly disabled?: boolean;
  readonly disabledReason?: string;
  readonly deviceRestricted?: boolean;
  readonly deviceRestrictedReason?: string;
}

export interface CodexQuota {
  readonly hourlyPercentage: number;
  readonly hourlyPresent: boolean;
  readonly hourlyResetAt?: number;
  readonly hourlyWindowMinutes?: number;
  readonly weeklyPercentage: number;
  readonly weeklyPresent: boolean;
  readonly weeklyResetAt?: number;
  readonly weeklyWindowMinutes?: number;
  readonly codeReviewPercentage?: number;
  readonly codeReviewPresent?: boolean;
  readonly resetCreditsAvailable?: number;
  readonly resetCredits?: readonly { readonly grantedAt?: number; readonly expiresAt?: number }[];
  readonly hourlyLive?: LiveQuotaWindowMeta;
  readonly weeklyLive?: LiveQuotaWindowMeta;
  readonly updatedAt: number;
}

export interface CodexAutoSwitchConfig extends AutoSwitchGuardTunables {
  readonly alertEnabled: boolean;
  readonly autoSwitchEnabled: boolean;
  readonly primaryThreshold: number;
  readonly secondaryThreshold: number;
  readonly scopeMode: "all" | "group" | "selected";
  readonly candidateGroupId?: string;
  readonly candidateAccountIds?: readonly string[];
}

export const CodexSmartRefreshMinCooldownSeconds = 90;

export interface CodexSmartRefreshSettings {
  readonly enabled: boolean;
  readonly drop5hPct: number;
  readonly dropWeeklyPct: number;
  readonly minCooldownSeconds: number;
  readonly maxHourlyRefreshes: number;
}

export const DefaultCodexSmartRefreshSettings: CodexSmartRefreshSettings = {
  enabled: true,
  drop5hPct: 12,
  dropWeeklyPct: 5,
  minCooldownSeconds: 180,
  maxHourlyRefreshes: 10,
};

export interface CodexSettings {
  readonly autoSwitch?: CodexAutoSwitchConfig;
  readonly smartRefresh?: CodexSmartRefreshSettings;
  readonly refreshPlanFilter?: readonly string[];
  readonly syncWsl?: boolean;
  readonly wslConfigDir?: string;
  readonly restartAppOnSwitch?: boolean;
  readonly specifiedAppPath?: string;
  readonly syncOpenCodeOnSwitch?: boolean;
  readonly restartOpenCodeOnSwitch?: boolean;
  readonly syncOpenClawOnSwitch?: boolean;
  readonly syncHermesOnSwitch?: boolean;
}

export interface CodexCLIStatus {
  readonly available: boolean;
  readonly compatible: boolean;
  readonly compatReason?: string;
  readonly binaryPath?: string;
  readonly version?: string;
  readonly latestVersion?: string;
  readonly updateAvailable?: boolean;
  readonly canUpgrade?: boolean;
  readonly source?: string;
  readonly message?: string;
  readonly installDir?: string;
  readonly installing?: boolean;
  readonly installPhase?: string;
  readonly targetVersion?: string;
  readonly receivedBytes?: number;
  readonly totalBytes?: number;
  readonly installError?: string;
}

export interface CodexModelOption {
  readonly id: string;
  readonly displayName: string;
  readonly description?: string;
  readonly defaultEffort: string;
  readonly supportedEfforts: readonly string[];
  readonly isDefault?: boolean;
  readonly hidden?: boolean;
}

export interface CodexModelCatalog {
  readonly models: readonly CodexModelOption[];
  readonly defaultModel: string;
  readonly source: string;
  readonly updatedAt?: number;
}

export interface CodexWakeupRecord {
  readonly accountId: string;
  readonly email: string;
  readonly workspaceName?: string;
  readonly engine: string;
  readonly success: boolean;
  readonly model: string;
  readonly reasoningEffort: string;
  readonly reply?: string;
  readonly error?: string;
  readonly quotaRefreshError?: string;
  readonly durationMs: number;
}

export interface CodexWakeupBatchResult {
  readonly total: number;
  readonly successCount: number;
  readonly failureCount: number;
  readonly cancelled?: boolean;
  readonly engine: string;
  readonly model: string;
  readonly prompt: string;
  readonly durationMs: number;
  readonly records: readonly CodexWakeupRecord[];
}

export type CodexDegradeBatchStatus =
  | "running"
  | "cancelling"
  | "completed"
  | "cancelled"
  | "interrupted";

export type CodexDegradeItemStatus =
  | "queued"
  | "running"
  | "completed"
  | "failed"
  | "cancelled"
  | "interrupted";

export interface CodexDegradeTokenUsage {
  readonly inputTokens?: number;
  readonly cachedInputTokens?: number;
  readonly outputTokens?: number;
  readonly totalTokens?: number;
}

export interface CodexDegradeQuotaSnapshot {
  readonly consumedPercent?: number;
  readonly beforeRemainingPercent?: number;
  readonly remainingPercent?: number;
  readonly windowMinutes?: number;
  readonly resetAt?: number;
}

export interface CodexDegradeItem {
  readonly id: string;
  readonly accountId: string;
  readonly accountEmail: string;
  readonly workspaceName?: string;
  readonly planType?: string;
  readonly status: CodexDegradeItemStatus;
  readonly stage?: string;
  readonly streamChars?: number;
  readonly startedAt?: number;
  readonly finishedAt?: number;
  readonly roundIndex?: number;
  readonly totalRounds?: number;
  readonly replyPreview?: string;
  readonly hasHtml: boolean;
  readonly error?: string;
  readonly responseModel?: string;
  readonly reroutedFrom?: string;
  readonly usage?: CodexDegradeTokenUsage;
  readonly quota?: CodexDegradeQuotaSnapshot;
}

export interface CodexDegradeBatch {
  readonly id: string;
  readonly revision: number;
  readonly createdAt: number;
  readonly finishedAt?: number;
  readonly status: CodexDegradeBatchStatus;
  readonly benchmarkId: string;
  readonly prompt: string;
  readonly model: string;
  readonly effort: string;
  readonly concurrency: number;
  readonly refreshAfter: boolean;
  readonly transport: string;
  readonly items: readonly CodexDegradeItem[];
  readonly error?: string;
}

export interface CodexDegradeArtifact {
  readonly rawReply: string;
  readonly html?: string;
  readonly subReplies?: readonly string[];
  readonly subExpectedCounts?: readonly number[];
}

export interface CodexDegradeBatchSummary {
  readonly id: string;
  readonly createdAt: number;
  readonly finishedAt?: number;
  readonly status: CodexDegradeBatchStatus;
  readonly benchmarkId: string;
  readonly model: string;
  readonly effort: string;
  readonly total: number;
  readonly completed: number;
  readonly failed: number;
}

export const CODEX_DEGRADE_CONCURRENCY_OPTIONS: readonly {
  readonly value: 1 | 2 | 3 | 5;
  readonly label: string;
}[] = [
  { value: 1, get label() { return t("codex:degrade.concurrency.c1"); } },
  { value: 2, get label() { return t("codex:degrade.concurrency.c2"); } },
  { value: 3, get label() { return t("codex:degrade.concurrency.c3"); } },
  { value: 5, get label() { return t("codex:degrade.concurrency.c5"); } },
];

export function normalizeCodexDegradeConcurrency(raw: string): number {
  const n = Number(raw);
  return CODEX_DEGRADE_CONCURRENCY_OPTIONS.some((option) => option.value === n) ? n : 1;
}

export function isCodexDegradeRunning(batch: CodexDegradeBatch | null): boolean {
  return batch?.status === "running" || batch?.status === "cancelling";
}

export function countCodexDegradeCompleted(batch: CodexDegradeBatch): number {
  return batch.items.filter((it) => it.status !== "queued" && it.status !== "running").length;
}
