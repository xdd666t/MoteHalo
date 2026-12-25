export interface T3CodePayload {
  readonly email?: string;
  readonly userId?: string;
  readonly sessionId?: string;
  readonly name?: string;
  readonly planType?: string;
  readonly authMode?: string;
  readonly tokenFingerprint?: string;
  readonly expiresAt?: number;
  readonly stateDir?: string;
}

export interface T3CodeQuota {
  readonly plan?: string;
  readonly hasUsage?: boolean;
  readonly boundProviders?: number;
  readonly totalProviders?: number;
  readonly totalCostUsd?: number;
  readonly totalTokens?: number;
  readonly rangeDays?: number;
  readonly updatedAt?: number;
}

export interface T3CodeSettings {
  readonly defaultRangeDays?: number;
}

export interface T3CodeProviderInstanceView {
  readonly instanceId: string;
  readonly driver: string;
  readonly displayName: string;
  readonly enabled: boolean;
  readonly boundAccountId?: string;
  readonly boundAccountName?: string;
  readonly boundPlan?: string;
  readonly boundRemaining?: number;
  readonly homePath?: string;
  readonly authStatus?: string;
  readonly statusMessage?: string;
  readonly updatedAt?: number;
}

export interface T3CodeBindableAccountView {
  readonly platform: string;
  readonly accountId: string;
  readonly title: string;
  readonly subtitle?: string;
  readonly planLabel?: string;
  readonly remainingPct?: number;
  readonly health?: string;
}

export interface T3CodeProviderWorkspaceView {
  readonly t3InstanceId: string;
  readonly stateDir: string;
  readonly t3Running: boolean;
  readonly providers: readonly T3CodeProviderInstanceView[];
  readonly bindableAccounts: readonly T3CodeBindableAccountView[];
}

export interface T3CodeUsageSummaryResponse {
  readonly instanceId: string;
  readonly stateDir: string;
  readonly t3Running: boolean;
  readonly liveConnected: boolean;
  readonly fromCache: boolean;
  readonly rangeDays: number;
  readonly fetchedAt?: number;
  readonly summary?: {
    readonly source?: string;
    readonly providerCount?: number;
    readonly totalModels?: number;
    readonly providers?: readonly {
      readonly instanceId?: string;
      readonly driver?: string;
      readonly displayName?: string;
      readonly status?: string;
      readonly modelCount?: number;
      readonly checkedAt?: string;
    }[];
  };
  readonly error?: string;
  readonly errorCode?: string;
}
