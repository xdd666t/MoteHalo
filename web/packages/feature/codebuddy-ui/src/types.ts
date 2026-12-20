import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";

export interface CodeBuddyCheckinInfo {
  readonly checkedInToday: boolean;
  readonly active: boolean;
  readonly streakDays?: number;
  readonly dailyCredit?: number;
  readonly todayCredit?: number;
  readonly nextStreakDay?: number;
  readonly streakBonusCredit?: number;
  readonly lastCheckinAt?: number;
  readonly lastMessage?: string;
}

export interface CodeBuddyPayload {
  readonly partition: string; // codebuddy_cn | codebuddy
  readonly email?: string;
  readonly uid?: string;
  readonly nickname?: string;
  readonly enterpriseId?: string;
  readonly enterpriseName?: string;
  readonly domain?: string;
  readonly planType?: string;
  readonly paymentType?: string;
  readonly dosageNotifyZh?: string;
  readonly checkin?: CodeBuddyCheckinInfo;
}

export interface CodeBuddyPackage {
  readonly code: string;
  readonly name: string;
  readonly total: number;
  readonly used: number;
  readonly remaining: number;
  readonly unlimited?: boolean;
  readonly expireAt?: number;
}

interface CodeBuddyCreditGroup {
  readonly key: string;
  readonly label: string;
  readonly total: number;
  readonly used: number;
  readonly remaining: number;
  readonly percentage: number;
  readonly expireAt?: number;
}

export interface CodeBuddyQuota {
  readonly plan: string;
  readonly isEnterprise?: boolean;
  readonly totalCredits: number;
  readonly usedCredits: number;
  readonly remainingCredits: number;
  readonly remainingPercent: number;
  readonly isUnlimited?: boolean;
  readonly hasUsage: boolean;
  readonly resetAtMs?: number;
  readonly packages?: readonly CodeBuddyPackage[];
  readonly groups?: readonly CodeBuddyCreditGroup[];
  readonly paymentType?: string;
  readonly dosageNormal?: boolean;
  readonly dosageMessage?: string;
  readonly expiring24h?: number;
  readonly updatedAt: number;
}

export interface CodeBuddySettings {
  readonly autoSwitch: {
    readonly enabled: boolean;
    readonly threshold: number;
    readonly scopeMode?: "all" | "group" | "selected";
    readonly groupId?: string;
    readonly accountIds?: readonly string[];
  };
  readonly autoCheckin: {
    readonly enabled: boolean;
    readonly startTime: string;
    readonly endTime: string;
  };
  readonly syncCliOnSwitch?: boolean;
  readonly syncVscodeExtOnSwitch?: boolean;
  readonly syncJetbrainsOnSwitch?: boolean;
  readonly shareSessionsOnSwitch?: boolean;
}

export function isCodeBuddyCN(partition?: string): boolean {
  const norm = (partition ?? "").trim().toLowerCase();
  return norm === "" || norm === "codebuddy_cn" || norm === "cn";
}

export function formatCodeBuddyPartitionLabel(partition?: string): string {
  return isCodeBuddyCN(partition) ? t("codebuddy:partition.cnShort") : t("codebuddy:partition.globalShort");
}

export const CODEBUDDY_PARTITION_OPTIONS = [
  {
    id: "codebuddy_cn",
    get label() {
      return t("codebuddy:partition.cnOption");
    },
  },
  {
    id: "codebuddy",
    get label() {
      return t("codebuddy:partition.globalOption");
    },
  },
] as const;
