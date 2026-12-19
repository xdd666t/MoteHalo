import type { PercentAutoSwitchConfig } from "@motehalo/ai-sdk";

export interface KiroPayload {
  readonly userId?: string;
  readonly loginProvider?: string;
  readonly authMethod?: string; // social | IdC
  readonly idcRegion?: string;
  readonly issuerUrl?: string;
  readonly clientId?: string;
  readonly statusReason?: string;
}

export interface KiroUsageBreakdownItem {
  readonly key: string;
  readonly displayName: string;
  readonly used: number;
  readonly total: number;
  readonly remaining: number;
  readonly percentage: number;
  readonly resetAt?: number;
}

export interface KiroQuota {
  readonly planName: string;
  readonly planTier?: string;
  readonly creditsTotal: number;
  readonly creditsUsed: number;
  readonly creditsRemaining: number;
  readonly remainingPercent: number;
  readonly hasCredits: boolean;
  readonly bonusTotal?: number;
  readonly bonusRemaining?: number;
  readonly bonusExpireDays?: number;
  readonly hasBonus?: boolean;
  readonly usageResetAt?: number;
  readonly breakdowns?: readonly KiroUsageBreakdownItem[];
  readonly updatedAt: number;
}

export interface KiroSettings {
  readonly autoSwitch?: PercentAutoSwitchConfig;
}
