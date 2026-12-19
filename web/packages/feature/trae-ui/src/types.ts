import type { PercentAutoSwitchConfig } from "@motehalo/ai-sdk";

export type TraeVariant = "trae_cn" | "trae" | "trae_solo_cn" | "trae_solo";

export interface TraePayload {
  readonly userId?: string;
  readonly nickname?: string;
  readonly variant: TraeVariant;
  readonly region?: string;
  readonly planType?: string;
  readonly planResetAt?: number;
  readonly statusReason?: string;
  readonly checkin?: {
    readonly checkedInToday: boolean;
    readonly active: boolean;
    readonly totalCredits?: number;
    readonly lastCheckinAt?: number;
    readonly lastMessage?: string;
  };
}

export interface TraeQuota {
  readonly planLabel: string;
  readonly usageModel: "credits" | "fast_request" | "usd" | "unknown";
  readonly usedPercent: number;
  readonly remainingPercent: number;
  readonly hasUsage: boolean;
  readonly usageExhausted?: boolean;
  readonly isCanceled?: boolean;
  readonly spentUsd?: number;
  readonly totalUsd?: number;
  readonly basicQuota?: number;
  readonly basicUsage?: number;
  readonly bonusQuota?: number;
  readonly bonusUsage?: number;
  readonly payAsYouGoOpen?: boolean;
  readonly payAsYouGoUsd?: number;
  readonly fastRequestUsed?: number;
  readonly fastRequestLimit?: number;
  readonly fastRequestAvailable?: number;
  readonly creditsUsed?: number;
  readonly creditsLimit?: number;
  readonly creditsRemaining?: number;
  readonly creditsUnlimited?: boolean;
  readonly nextBillingAt?: number;
  readonly resetAt?: number;
  readonly updatedAt: number;
}

export interface TraeSettings {
  readonly autoSwitch?: PercentAutoSwitchConfig;
  readonly autoCheckin?: {
    readonly enabled: boolean;
    readonly startTime: string;
    readonly endTime: string;
  };
  readonly shareSessionsOnSwitch?: boolean;
}
