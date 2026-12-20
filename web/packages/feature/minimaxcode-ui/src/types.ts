import "./locales/zh-CN";
import type { PercentAutoSwitchConfig } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";

export interface MinimaxCodeCheckinInfo {
  readonly checkedInToday: boolean;
  readonly active: boolean;
  readonly streakDays?: number;
  readonly points?: number;
  readonly bonusPoints?: number;
  readonly dayIndex?: number;
  readonly lastCheckinAt?: number;
  readonly lastMessage?: string;
}

export interface MinimaxCodePayload {
  readonly region?: string;
  readonly email?: string;
  readonly uid?: string;
  readonly nickname?: string;
  readonly tokenType?: string;
  readonly expiresAt?: number;
  readonly authFile?: string;
  readonly planType?: string;
  readonly checkin?: MinimaxCodeCheckinInfo;
}

export interface MinimaxCodeCreditBucket {
  readonly name: string;
  readonly granted: number;
  readonly remaining: number;
  readonly expireAt?: number;
}

export interface MinimaxCodeQuota {
  readonly plan?: string;
  readonly hasUsage: boolean;
  readonly totalCredits: number;
  readonly remainingCredits: number;
  readonly usedCredits: number;
  readonly remainingPercent: number;
  readonly resetAtMs?: number;
  readonly buckets?: readonly MinimaxCodeCreditBucket[];
  readonly updatedAt?: number;
}

export interface MinimaxCodeSettings {
  readonly autoSwitch?: PercentAutoSwitchConfig;
  readonly autoCheckin?: {
    readonly enabled: boolean;
    readonly startTime: string;
    readonly endTime: string;
  };
}

export const MINIMAXCODE_PARTITION_OPTIONS = [
  {
    value: "cn",
    get label() {
      return t("minimaxcode:region.cn");
    },
  },
  {
    value: "en",
    get label() {
      return t("minimaxcode:region.en");
    },
  },
] as const;

export function isMinimaxCN(region?: string): boolean {
  return (region ?? "cn").toLowerCase() !== "en";
}

export function formatMinimaxRegionLabel(region?: string): string {
  return isMinimaxCN(region) ? "CN" : "EN";
}
