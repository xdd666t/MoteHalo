import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { AutoSwitchGuardTunables } from "@motehalo/ai-sdk";

export interface WorkBuddyCheckinInfo {
  readonly checkedInToday: boolean;
  readonly active: boolean;
  readonly streakDays: number;
  readonly dailyCredit?: number;
  readonly todayCredit?: number;
  readonly lastCheckinAt?: number;
  readonly lastMessage?: string;
}

export interface WorkBuddyPayload {
  readonly partition?: string; // cn | workbuddy_ai
  readonly uid?: string;
  readonly nickname?: string;
  readonly enterpriseName?: string;
  readonly domain?: string;
  readonly paymentType?: string;
  readonly checkin?: WorkBuddyCheckinInfo;
}

export function isWorkBuddyCN(partition?: string, domain?: string): boolean {
  const norm = (partition ?? "").trim().toLowerCase();
  if (norm === "workbuddy_ai" || norm === "global" || norm === "intl") return false;
  if (norm === "cn" || norm === "workbuddy" || norm === "workbuddy_cn") return true;
  if ((domain ?? "").toLowerCase().includes("workbuddy.ai")) return false;
  return true;
}

export function formatWorkBuddyPartitionLabel(partition?: string, domain?: string): string {
  return isWorkBuddyCN(partition, domain)
    ? t("workbuddy:partition.cnShort")
    : t("workbuddy:partition.globalShort");
}

export const WORKBUDDY_PARTITION_OPTIONS = [
  {
    id: "cn",
    get label() {
      return t("workbuddy:partition.cnOption");
    },
  },
  {
    id: "workbuddy_ai",
    get label() {
      return t("workbuddy:partition.globalOption");
    },
  },
] as const;

export interface WorkBuddyCreditPackage {
  readonly id: string;
  readonly packageCode: string;
  readonly groupKind: string;
  readonly name: string;
  readonly total: number;
  readonly used: number;
  readonly left: number;
  readonly expireAt?: number;
  readonly refreshAt?: number;
  readonly unlimited?: boolean;
}

export interface WorkBuddyCreditGroup {
  readonly kind: string;
  readonly label: string;
  readonly total: number;
  readonly used: number;
  readonly left: number;
  readonly remainPct: number;
  readonly usedPct?: number;
  readonly timeMs?: number;
  readonly usesExpiry?: boolean;
  readonly expiring?: boolean;
  readonly unlimited?: boolean;
}

export interface WorkBuddyQuota {
  readonly planBadge: string;
  readonly planLabel: string;
  readonly totalLeft: number;
  readonly hasTotalLeft?: boolean;
  readonly unlimited?: boolean;
  readonly expiring24h?: number;
  readonly nextExpiryAt?: number;
  readonly dosageNormal: boolean;
  readonly dosageMessage?: string;
  readonly groups?: readonly WorkBuddyCreditGroup[];
  readonly packages?: readonly WorkBuddyCreditPackage[];
  readonly updatedAt: number;
}

export interface WorkBuddyAlertConfig extends AutoSwitchGuardTunables {
  readonly alertEnabled: boolean;
  readonly autoSwitchEnabled: boolean;
  readonly creditLeftThreshold: number;
  readonly expiryWarningHours: number;
  readonly scopeMode: "all" | "group" | "selected";
  readonly candidateGroupId?: string;
  readonly candidateAccountIds?: readonly string[];
}

export interface WorkBuddySettings {
  readonly alert?: WorkBuddyAlertConfig;
  readonly autoCheckin?: {
    readonly enabled: boolean;
    readonly startTime: string;
    readonly endTime: string;
  };
  readonly shareSessionsOnSwitch?: boolean;
}
