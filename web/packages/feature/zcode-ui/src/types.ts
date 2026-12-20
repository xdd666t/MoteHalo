import "./locales/zh-CN";
import type { PercentAutoSwitchConfig } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";

export interface ZCodeTeamPlan {
  readonly organizationId: string;
  readonly projectId: string;
}

export interface ZCodePayload {
  readonly provider?: string;
  readonly authMode?: "oauth" | "api_key";
  readonly email?: string;
  readonly userId?: string;
  readonly displayName?: string;
  readonly avatarUrl?: string;
  readonly planType?: string;
  readonly teamPlan?: ZCodeTeamPlan;
  readonly apiKeyHint?: string;
  readonly expiresAt?: number;
}

export interface ZCodeQuotaItem {
  readonly id?: string;
  readonly name: string;
  readonly total: number;
  readonly used: number;
  readonly remaining: number;
  readonly resetAt?: number;
  readonly remainingPercent: number;
}

export interface ZCodeQuota {
  readonly plan?: string;
  readonly isTeam?: boolean;
  readonly hasUsage: boolean;
  readonly total: number;
  readonly used: number;
  readonly remaining: number;
  readonly remainingPercent: number;
  readonly resetAt?: number;
  readonly items?: readonly ZCodeQuotaItem[];
  readonly updatedAt?: number;
}

export interface ZCodeSettings {
  readonly autoSwitch?: PercentAutoSwitchConfig;
}

export const ZCODE_PARTITION_OPTIONS = [
  {
    value: "bigmodel",
    get label() {
      return t("zcode:region.bigmodel");
    },
  },
  {
    value: "zai",
    get label() {
      return t("zcode:region.zai");
    },
  },
] as const;

export function isZCodeZai(provider?: string): boolean {
  return (provider ?? "").toLowerCase() === "zai";
}

export function formatZCodeProviderLabel(provider?: string): string {
  return isZCodeZai(provider) ? "Z.ai" : "BigModel";
}
