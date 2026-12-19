import type { LiveQuotaWindowMeta } from "@motehalo/ai-sdk";

export interface AntigravityPayload {
  readonly projectId?: string;
  readonly isGcpTos?: boolean;
  readonly tokenExpirySec?: number;
  readonly oauthScope?: string;
  readonly scopeWarning?: string;
  readonly pendingOAuth?: boolean;
  readonly disabled?: boolean;
  readonly disabledReason?: string;
  readonly quotaErrorCode?: number;
  readonly errorReason?: string;
  readonly validationUrl?: string;
  readonly agyError?: string;
}

export interface AntigravityQuotaBucket {
  readonly key: string;
  readonly group: string;
  readonly period: string;
  readonly label: string;
  readonly percentage: number;
  readonly remainingFraction?: number;
  readonly resetAt?: number;
  readonly resetRaw?: string;
  readonly exhausted?: boolean;
  readonly live?: LiveQuotaWindowMeta;
}

export interface AntigravityModelQuota {
  readonly name: string;
  readonly displayName: string;
  readonly percentage: number;
  readonly resetAt?: number;
  readonly resetRaw?: string;
}

export interface AntigravityCredit {
  readonly creditType: string;
  readonly amount: string;
  readonly minUsage?: string;
}

export interface AntigravityQuota {
  readonly subscriptionTier?: string;
  readonly tierId?: string;
  readonly projectId?: string;
  readonly isGcpTos?: boolean;
  readonly isForbidden?: boolean;
  readonly stale?: boolean;
  readonly buckets?: readonly AntigravityQuotaBucket[];
  readonly models?: readonly AntigravityModelQuota[];
  readonly credits?: readonly AntigravityCredit[];
  readonly updatedAt: number;
}

export type AntigravitySmartRefreshProfile = "balanced" | "sensitive" | "conservative" | "custom";

export interface AntigravitySmartRefreshSettings {
  readonly enabled: boolean;
  readonly profile: AntigravitySmartRefreshProfile;
  readonly minCooldownSeconds: number;
  readonly maxHourlyRefreshes: number;
  readonly ultraLite5hDropPct: number;
  readonly ultraLiteWeeklyDropPct: number;
  readonly ultra5hDropPct: number;
  readonly ultraWeeklyDropPct: number;
  readonly pro5hDropPct: number;
  readonly proWeeklyDropPct: number;
  readonly free5hDropPct: number;
  readonly freeWeeklyDropPct: number;
  readonly lowQuotaAccelerate: boolean;
}

export const AntigravitySmartRefreshMinCooldownSeconds = 180;

export const AntigravitySmartRefreshPresets: Readonly<
  Record<Exclude<AntigravitySmartRefreshProfile, "custom">, Omit<AntigravitySmartRefreshSettings, "enabled">>
> = {
  balanced: {
    profile: "balanced",
    minCooldownSeconds: 300,
    maxHourlyRefreshes: 6,
    ultraLite5hDropPct: 15,
    ultraLiteWeeklyDropPct: 5,
    ultra5hDropPct: 10,
    ultraWeeklyDropPct: 3,
    pro5hDropPct: 20,
    proWeeklyDropPct: 8,
    free5hDropPct: 25,
    freeWeeklyDropPct: 10,
    lowQuotaAccelerate: true,
  },
  sensitive: {
    profile: "sensitive",
    minCooldownSeconds: 180,
    maxHourlyRefreshes: 10,
    ultraLite5hDropPct: 10,
    ultraLiteWeeklyDropPct: 3,
    ultra5hDropPct: 6,
    ultraWeeklyDropPct: 2,
    pro5hDropPct: 15,
    proWeeklyDropPct: 5,
    free5hDropPct: 20,
    freeWeeklyDropPct: 8,
    lowQuotaAccelerate: true,
  },
  conservative: {
    profile: "conservative",
    minCooldownSeconds: 600,
    maxHourlyRefreshes: 4,
    ultraLite5hDropPct: 25,
    ultraLiteWeeklyDropPct: 8,
    ultra5hDropPct: 15,
    ultraWeeklyDropPct: 5,
    pro5hDropPct: 30,
    proWeeklyDropPct: 12,
    free5hDropPct: 35,
    freeWeeklyDropPct: 15,
    lowQuotaAccelerate: false,
  },
};

export const DefaultAntigravitySmartRefreshSettings: AntigravitySmartRefreshSettings = {
  enabled: false,
  ...AntigravitySmartRefreshPresets.conservative,
};

export interface AntigravitySettings {
  readonly smartRefresh?: AntigravitySmartRefreshSettings;
  readonly backgroundPoolRefresh?: boolean;
  readonly syncIde?: boolean;
  readonly syncCli?: boolean;
  readonly stopExternalAcp?: boolean;
}

export interface AgyCLIInstallStatus {
  readonly supported: boolean;
  readonly minimumVersion: string;
  readonly ready: boolean;
  readonly state: string;
  readonly resolvedPath?: string;
  readonly installedVersion?: string;
  readonly targetVersion?: string;
  readonly installCommand?: string;
  readonly phase: string;
  readonly receivedBytes: number;
  readonly totalBytes?: number;
  readonly error?: string;
  readonly errorDetail?: string;
}
