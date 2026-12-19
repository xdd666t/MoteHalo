import type { PercentAutoSwitchConfig } from "@motehalo/ai-sdk";

export interface CursorSandUsage {
  readonly percentUsed: number;
  readonly resetAt?: number;
  readonly stale?: boolean;
}

export interface CursorPayload {
  readonly authId?: string;
  readonly name?: string;
  readonly membershipType?: string;
  readonly subscriptionStatus?: string;
  readonly signUpType?: string;
  readonly isEnterprise?: boolean;
  readonly isTeamMember?: boolean;
  readonly statusReason?: string;
  readonly sandUsage?: CursorSandUsage;
}

export interface CursorCreditsSnapshot {
  readonly balanceCents?: number;
  readonly monthlyUsedCents?: number;
  readonly monthlyLimitCents?: number;
  readonly hasUnlimitedMonthlyCap?: boolean;
}

export interface CursorQuota {
  readonly planLabel: string;
  readonly planBadge: string;
  readonly unifiedBilling?: boolean;
  readonly allowancePeriod: string;
  readonly allowanceResetAt?: number;
  readonly usedPercent: number;
  readonly remainingPercent: number;
  readonly hasUsage: boolean;
  readonly autoPercentUsed?: number;
  readonly apiPercentUsed?: number;
  readonly planUsedCents?: number;
  readonly planLimitCents?: number;
  readonly onDemandUsedCents?: number;
  readonly onDemandLimitCents?: number;
  readonly teamOnDemandUsedCents?: number;
  readonly teamOnDemandLimitCents?: number;
  readonly isUnlimited?: boolean;
  readonly credits?: CursorCreditsSnapshot;
  readonly sandUsage?: CursorSandUsage;
  readonly updatedAt: number;
}

export interface CursorSettings {
  readonly autoSwitch?: PercentAutoSwitchConfig;
}
