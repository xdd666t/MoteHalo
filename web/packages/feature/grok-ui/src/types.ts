export interface GrokPayload {
  readonly email?: string;
  readonly authMode?: "oauth" | "api_key";
  readonly firstName?: string;
  readonly lastName?: string;
  readonly userId?: string;
  readonly principalId?: string;
  readonly principalType?: string;
  readonly teamId?: string;
  readonly apiBaseUrl?: string;
  readonly apiModel?: string;
  readonly planType?: string;
  readonly hasGrokCodeAccess?: boolean;
}

interface GrokProductUsage {
  readonly product: string;
  readonly usagePercent?: number;
  readonly used?: number;
  readonly total?: number;
  readonly remaining?: number;
}

export interface GrokQuota {
  readonly plan: string;
  readonly subscriptionStatus?: string;
  readonly isUnifiedBillingUser?: boolean;
  readonly onDemandEnabled?: boolean;
  readonly periodType?: string;
  readonly periodStartMs?: number;
  readonly periodEndMs?: number;
  readonly usedPercent?: number;
  readonly remainingPercent: number;
  readonly weeklyUsed?: number;
  readonly weeklyTotal?: number;
  readonly onDemandUsedCents?: number;
  readonly onDemandCapCents?: number;
  readonly prepaidBalanceCents?: number;
  readonly frequentUsage?: number;
  readonly frequentLimit?: number;
  readonly occasionalUsage?: number;
  readonly occasionalLimit?: number;
  readonly products?: readonly GrokProductUsage[];
  readonly hasUsage: boolean;
  readonly updatedAt: number;
}

export interface GrokSettings {
  readonly autoSwitch: {
    readonly enabled: boolean;
    readonly threshold: number;
    readonly scopeMode?: "all" | "group" | "selected";
    readonly groupId?: string;
    readonly accountIds?: readonly string[];
  };
  readonly syncOpenCodeOnSwitch?: boolean;
}
