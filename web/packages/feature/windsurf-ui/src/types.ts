import type { PercentAutoSwitchConfig } from "@motehalo/ai-sdk";

export interface WindsurfPayload {
  email?: string;
  name?: string;
  tokenType?: string;
  apiServerUrl?: string;
  planName?: string;
  devinAccountId?: string;
  devinOrgId?: string;
}

export interface WindsurfCreditBucket {
  used: number;
  total: number;
  remaining: number;
  percentage: number;
  unlimited?: boolean;
  present: boolean;
}

export interface WindsurfQuota {
  planName: string;
  promptCredits?: WindsurfCreditBucket;
  addOnCredits?: WindsurfCreditBucket;
  remainingPercent: number;
  isUnlimited?: boolean;
  hasUsage: boolean;
  resetAtMs?: number;
  updatedAt?: number;
}

export interface WindsurfSettings {
  autoSwitch: PercentAutoSwitchConfig;
}
