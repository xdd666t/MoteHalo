import type { PercentAutoSwitchConfig } from "@motehalo/ai-sdk";

export interface CopilotPayload {
  githubLogin?: string;
  githubId?: number;
  githubName?: string;
  githubEmail?: string;
  tokenType?: string;
  scope?: string;
  copilotPlan?: string;
  chatEnabled?: boolean;
  tokenBasedBilling?: boolean;
}

export interface CopilotQuotaMetric {
  key: string;
  label: string;
  remaining?: number;
  total?: number;
  percentage: number;
  unlimited?: boolean;
  hasData: boolean;
}

export interface CopilotQuota {
  plan: string;
  chatEnabled: boolean;
  tokenBasedBilling?: boolean;
  premium?: CopilotQuotaMetric;
  chat?: CopilotQuotaMetric;
  inline?: CopilotQuotaMetric;
  remainingPercent: number;
  isUnlimited?: boolean;
  hasUsage: boolean;
  resetAtMs?: number;
  resetDateRaw?: string;
  updatedAt?: number;
}

export interface CopilotSettings {
  autoSwitch: PercentAutoSwitchConfig;
  syncOpenCodeOnSwitch?: boolean;
}
