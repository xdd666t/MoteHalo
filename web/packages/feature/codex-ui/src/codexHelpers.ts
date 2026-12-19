import {
  formatRemainingDuration,
  formatShortDateTime,
  resolveEffectiveWindow,
  type EffectiveWindowQuota,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import type { CodexPayload, CodexQuota } from "./types";

const HOUR_MS = 3_600_000;
const DAY_MS = 24 * HOUR_MS;

export type CodexSubscriptionTone = "active" | "warning" | "stale" | "expired";

export interface CodexSubscriptionInfo {
  readonly tone: CodexSubscriptionTone;
  readonly daysLeft: number;
  readonly shortLabel: string;
  readonly badgeLabel: string;
  readonly dateText: string;
  readonly exactRemaining: string;
  readonly timestampMs: number;
}

export function parseCodexSubscriptionMs(raw: string | undefined | null): number | null {
  const trimmed = (raw ?? "").trim();
  if (!trimmed) return null;
  if (/^\d+$/.test(trimmed)) {
    let n = Number(trimmed);
    if (!Number.isFinite(n) || n <= 0) return null;
    if (n < 1_000_000_000_000) n *= 1000;
    return Number.isNaN(new Date(n).getTime()) ? null : n;
  }
  const parsed = Date.parse(trimmed);
  return Number.isFinite(parsed) ? parsed : null;
}

export function isCodexPaidPlan(planType: string | undefined): boolean {
  const up = (planType ?? "").trim().toUpperCase();
  if (!up || up === "FREE" || up === "CHATGPT" || up.includes("API")) return false;
  return (
    up.includes("PLUS") ||
    up.includes("PRO") ||
    up.includes("TEAM") ||
    up.includes("ENTERPRISE") ||
    up.includes("BUSINESS") ||
    up.includes("EDU")
  );
}

export function getCodexSubscriptionInfo(
  subscriptionActiveUntil: string | undefined | null,
  nowMs = Date.now(),
  paidActive = false,
): CodexSubscriptionInfo | null {
  const ts = parseCodexSubscriptionMs(subscriptionActiveUntil);
  if (ts == null) return null;
  const diffMs = ts - nowMs;
  const dateText = formatShortDateTime(ts);
  if (diffMs <= 0) {
    if (paidActive) {
      return {
        tone: "stale",
        daysLeft: 0,
        shortLabel: "待同步",
        badgeLabel: "有效",
        dateText,
        exactRemaining: "套餐有效 · 到期日待同步",
        timestampMs: ts,
      };
    }
    return {
      tone: "expired",
      daysLeft: 0,
      shortLabel: "已到期",
      badgeLabel: "已到期",
      dateText,
      exactRemaining: "已到期",
      timestampMs: ts,
    };
  }
  if (diffMs < DAY_MS) {
    const hours = Math.max(1, Math.ceil(diffMs / HOUR_MS));
    return {
      tone: "warning",
      daysLeft: 0,
      shortLabel: `${hours}小时`,
      badgeLabel: `${hours}h`,
      dateText,
      exactRemaining: formatRemainingDuration(ts, nowMs),
      timestampMs: ts,
    };
  }
  const days = Math.ceil(diffMs / DAY_MS);
  const label = days > 99 ? "99+天" : `${days}天`;
  return {
    tone: days <= 7 ? "warning" : "active",
    daysLeft: days,
    shortLabel: label,
    badgeLabel: label,
    dateText,
    exactRemaining: formatRemainingDuration(ts, nowMs),
    timestampMs: ts,
  };
}

export type CodexEnvelope = PublicAccountEnvelope<CodexPayload, CodexQuota>;

export interface EffectiveCodexQuota {
  readonly hourly: EffectiveWindowQuota | null;
  readonly weekly: EffectiveWindowQuota | null;
  readonly minPercentage: number;
  readonly anyExpired: boolean;
}

export function getEffectiveCodexQuota(
  q: CodexQuota | undefined,
  nowMs: number,
): EffectiveCodexQuota | null {
  if (!q || (!q.hourlyPresent && !q.weeklyPresent)) return null;
  const hourly = q.hourlyPresent
    ? resolveEffectiveWindow(
        q.hourlyPercentage,
        q.hourlyResetAt,
        nowMs,
        q.hourlyPercentage <= 0,
        q.hourlyLive,
      )
    : null;
  const weekly = q.weeklyPresent
    ? resolveEffectiveWindow(
        q.weeklyPercentage,
        q.weeklyResetAt,
        nowMs,
        q.weeklyPercentage <= 0,
        q.weeklyLive,
      )
    : null;
  const vals: number[] = [];
  if (hourly) vals.push(hourly.percentage);
  if (weekly) vals.push(weekly.percentage);
  return {
    hourly,
    weekly,
    minPercentage: vals.length > 0 ? Math.min(...vals) : -1,
    anyExpired: Boolean(hourly?.expiredReset || weekly?.expiredReset),
  };
}

export function isCodexDisabled(acc: CodexEnvelope): boolean {
  return Boolean(acc.payload?.disabled || acc.status === "disabled" || acc.status === "banned");
}

export function isCodexPaidAccountActive(acc: CodexEnvelope): boolean {
  const p = acc.payload ?? {};
  if (p.authMode === "apikey" || !isCodexPaidPlan(p.planType)) return false;
  if (isCodexDisabled(acc) || acc.requiresReauth || p.tokenRevoked || p.deviceRestricted) {
    return false;
  }
  return !acc.quotaError && Boolean(acc.quota && (acc.quota.hourlyPresent || acc.quota.weeklyPresent));
}

export function codexPlanLabel(acc: CodexEnvelope): string {
  const p = acc.payload ?? {};
  const isApiKey = p.authMode === "apikey";
  return (p.planType || (isApiKey ? "API KEY" : "CHATGPT")).toUpperCase();
}

export function codexPriorBudgetFallback(tier: string): number {
  const up = tier.trim().toUpperCase();
  if (up.includes("PRO")) return 200;
  if (up.includes("TEAM") || up.includes("ENTERPRISE")) return 60;
  if (up.includes("PLUS")) return 30;
  return 0;
}
