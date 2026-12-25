import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import {
  formatRemainingDuration,
  formatShortDateTime,
  resolveAccountAuthAlert,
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
        shortLabel: t("codex:helpers.pendingSync"),
        badgeLabel: t("codex:helpers.active"),
        dateText,
        exactRemaining: t("codex:helpers.activePendingSync"),
        timestampMs: ts,
      };
    }
    return {
      tone: "expired",
      daysLeft: 0,
      shortLabel: t("codex:helpers.expired"),
      badgeLabel: t("codex:helpers.expired"),
      dateText,
      exactRemaining: t("codex:helpers.expired"),
      timestampMs: ts,
    };
  }
  if (diffMs < DAY_MS) {
    const hours = Math.max(1, Math.ceil(diffMs / HOUR_MS));
    return {
      tone: "warning",
      daysLeft: 0,
      shortLabel: t("codex:helpers.hoursShort", { hours }),
      badgeLabel: `${hours}h`,
      dateText,
      exactRemaining: formatRemainingDuration(ts, nowMs),
      timestampMs: ts,
    };
  }
  const days = Math.ceil(diffMs / DAY_MS);
  const label = days > 99 ? t("codex:helpers.daysOverflow") : t("codex:helpers.daysShort", { days });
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

export interface CodexWindowLabels {
  readonly hourlyShort: string;
  readonly hourlyFull: string;
  readonly weeklyShort: string;
  readonly weeklyFull: string;
}

export function resolveCodexWindowMinutes(
  windowMinutes: number | undefined,
  resetAtMs: number | undefined,
  updatedAtMs: number | undefined,
  fallbackMinutes: number,
  nowMs?: number,
): number {
  if (windowMinutes != null && windowMinutes > 0) {
    return windowMinutes;
  }
  const anchorMs = updatedAtMs && updatedAtMs > 0 ? updatedAtMs : nowMs && nowMs > 0 ? nowMs : 0;
  if (!resetAtMs || anchorMs <= 0 || resetAtMs <= anchorMs) {
    return fallbackMinutes;
  }
  const spanMins = (resetAtMs - anchorMs) / 60_000;
  if (spanMins <= fallbackMinutes + 60) {
    return fallbackMinutes;
  }
  if (spanMins >= 27 * 1440 && spanMins <= 32 * 1440) {
    return 30 * 1440;
  }
  if (spanMins >= 6 * 1440 && spanMins <= 8 * 1440) {
    return 7 * 1440;
  }
  if (spanMins >= 22 * 60 && spanMins <= 26 * 60) {
    return 1440;
  }
  if (spanMins >= 1440) {
    return Math.round(spanMins / 1440) * 1440;
  }
  return Math.round(spanMins / 60) * 60;
}

export function formatCodexWindowShortLabel(minutes: number): string {
  if (!Number.isFinite(minutes) || minutes <= 0) return "5h";
  if (minutes >= 1440) {
    if (minutes % 1440 === 0) return `${minutes / 1440}d`;
    if (minutes < 48 * 60 && minutes % 60 === 0) return `${minutes / 60}h`;
    return `${Math.round(minutes / 1440)}d`;
  }
  if (minutes >= 60 && minutes % 60 === 0) return `${minutes / 60}h`;
  return `${Math.round(minutes)}m`;
}

export function formatCodexWindowFullLabel(minutes: number, isPrimary: boolean): string {
  const short = formatCodexWindowShortLabel(minutes);
  if (minutes >= 28 * 1440 && minutes <= 31 * 1440) return t("codex:helpers.windowMonth", { short });
  if (minutes >= 6 * 1440 && minutes <= 8 * 1440) return t("codex:helpers.windowWeek", { short });
  if (minutes === 1440) return t("codex:helpers.windowDay", { short });
  if (isPrimary && minutes === 300) return t("codex:helpers.windowPrimary", { short });
  return t("codex:helpers.windowGeneric", { short });
}

export function getCodexWindowLabels(
  q: Partial<CodexQuota> | undefined,
  nowMs?: number,
): CodexWindowLabels {
  const hMins = resolveCodexWindowMinutes(q?.hourlyWindowMinutes, q?.hourlyResetAt, q?.updatedAt, 300, nowMs);
  const wMins = resolveCodexWindowMinutes(q?.weeklyWindowMinutes, q?.weeklyResetAt, q?.updatedAt, 10080, nowMs);
  return {
    hourlyShort: formatCodexWindowShortLabel(hMins),
    hourlyFull: formatCodexWindowFullLabel(hMins, true),
    weeklyShort: formatCodexWindowShortLabel(wMins),
    weeklyFull: formatCodexWindowFullLabel(wMins, false),
  };
}

export interface CodexAlertInfo {
  readonly authAlert: ReturnType<typeof resolveAccountAuthAlert>;
  readonly message: string | undefined;
  readonly tone: "warning" | "danger";
}

export function resolveCodexAlertInfo(acc: CodexEnvelope): CodexAlertInfo {
  const p = acc.payload ?? {};
  const isApiKey = p.authMode === "apikey";
  const disabled = isCodexDisabled(acc);
  const authAlert =
    !isApiKey && !p.deviceRestricted
      ? resolveAccountAuthAlert({
          requiresReauth: acc.requiresReauth,
          reauthReason: acc.reauthReason,
          quotaError: acc.quotaError,
          tokenRevoked: p.tokenRevoked,
          platformLabel: "Codex",
        })
      : null;
  const message = p.deviceRestricted
    ? p.deviceRestrictedReason || acc.quotaError || t("codex:binder.deviceRestricted")
    : disabled
      ? p.disabledReason || authAlert?.summary || acc.reauthReason || acc.quotaError || t("codex:plugin.disabledFallback")
      : authAlert
        ? authAlert.summary
        : acc.quotaError || undefined;
  const isRateLimitAlert =
    !p.deviceRestricted &&
    !disabled &&
    !authAlert &&
    /429|rate[_\s-]?limit|限流|冷却|cooldown/i.test(message ?? "");
  return {
    authAlert,
    message,
    tone: isRateLimitAlert ? "warning" : "danger",
  };
}

export function codexPriorBudgetFallback(tier: string): number {
  const up = tier.trim().toUpperCase();
  if (up.includes("PRO")) return 200;
  if (up.includes("TEAM") || up.includes("ENTERPRISE")) return 60;
  if (up.includes("PLUS")) return 30;
  return 0;
}
