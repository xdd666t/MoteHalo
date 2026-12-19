import {
  resolveAccountAuthAlert,
  resolveEffectiveWindow,
  type EffectiveWindowQuota,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import type {
  AntigravityPayload,
  AntigravityQuota,
  AntigravityQuotaBucket,
} from "./types";

export type AntigravityEnvelope = PublicAccountEnvelope<AntigravityPayload, AntigravityQuota>;

export function formatAntigravityTier(raw: string | undefined, fallback = "FREE"): string {
  const upper = (raw ?? "").trim().toUpperCase();
  if (!upper) return fallback;
  if (
    upper === "ULTRA_LITE" ||
    upper === "ULTRA LITE" ||
    upper === "5X ULTRA" ||
    upper === "ULTRA 5X" ||
    (upper.includes("ULTRA") && (upper.includes("LITE") || upper.includes("5X")))
  ) {
    return "ULTRA 5X";
  }
  if (upper === "ULTRA" || upper === "20X ULTRA" || upper === "ULTRA 20X") {
    return "ULTRA 20X";
  }
  return upper;
}

export function antigravityPriorBudgetFallback(tier: string): number {
  const up = tier.trim().toUpperCase();
  if (up.includes("20X") || (up.includes("ULTRA") && !up.includes("5X") && !up.includes("LITE"))) {
    return 400;
  }
  if (up.includes("5X") || up.includes("LITE")) return 120;
  if (up.includes("PRO")) return 40;
  return 0;
}

export interface EffectiveAntigravityBucket {
  readonly bucket: AntigravityQuotaBucket;
  readonly effective: EffectiveWindowQuota;
}

export interface EffectiveAntigravityQuota {
  readonly buckets: readonly EffectiveAntigravityBucket[];
  readonly minPercentage: number;
  readonly anyExpired: boolean;
}

function normalizeAGGroupKey(b: AntigravityQuotaBucket): string {
  const g = (b.group ?? "").trim().toLowerCase();
  if (g) return g;
  const k = (b.key ?? "").trim().toLowerCase();
  const colonIdx = k.indexOf(":");
  if (colonIdx > 0) return k.slice(0, colonIdx);
  const underIdx = k.indexOf("_");
  if (underIdx > 0) return k.slice(0, underIdx);
  return k;
}

function isClaudeAntigravityBucket(b: AntigravityQuotaBucket): boolean {
  const combined = `${b.group ?? ""} ${b.key ?? ""} ${b.label ?? ""}`.toLowerCase();
  return combined.includes("claude") || combined.includes("3p") || combined.includes("gpt");
}

function normalizeAGPeriod(b: AntigravityQuotaBucket): "weekly" | "5h" {
  const p = (b.period ?? "").trim().toLowerCase();
  if (p === "weekly" || p.includes("week")) return "weekly";
  const k = (b.key ?? "").trim().toLowerCase();
  if (k.includes("weekly") || k.includes("week")) return "weekly";
  return "5h";
}

function isBucketLocallyExpired(b: AntigravityQuotaBucket, nowMs: number): boolean {
  if (!b.resetAt || b.resetAt <= 0 || nowMs <= 0 || nowMs < b.resetAt) {
    return false;
  }
  if (b.live?.anchorFromReset && b.live.projected) {
    return false;
  }
  return true;
}

export function getEffectiveAntigravityQuota(
  buckets: readonly AntigravityQuotaBucket[] | undefined,
  nowMs: number,
  opts?: { readonly isForbidden?: boolean },
): EffectiveAntigravityQuota {
  if (!buckets || buckets.length === 0) {
    return { buckets: [], minPercentage: -1, anyExpired: false };
  }
  const isForbidden = Boolean(opts?.isForbidden);
  const weeklyActiveExhausted = new Set<string>();
  const weeklyExpiredRestored = new Set<string>();

  for (const bucket of buckets) {
    if (normalizeAGPeriod(bucket) !== "weekly") continue;
    const grp = normalizeAGGroupKey(bucket);
    const clamped = Math.max(0, Math.min(100, Math.round(bucket.percentage)));
    const exhausted = clamped <= 0 || Boolean(bucket.exhausted);
    if (!exhausted) continue;
    if (!isForbidden && isBucketLocallyExpired(bucket, nowMs)) {
      weeklyExpiredRestored.add(grp);
    } else {
      weeklyActiveExhausted.add(grp);
    }
  }

  const items = buckets.map((bucket) => {
    const grp = normalizeAGGroupKey(bucket);
    const period = normalizeAGPeriod(bucket);
    const clamped = Math.max(0, Math.min(100, Math.round(bucket.percentage)));

    if (isForbidden) {
      return {
        bucket,
        effective: {
          percentage: clamped,
          rawPercentage: clamped,
          expiredReset: false,
          predictedRestored: false,
          resetLabel: bucket.exhausted || clamped <= 0 ? "账号受限 · 待验证" : "账号受限",
          live: bucket.live,
        },
      };
    }

    if (period !== "weekly") {
      if (weeklyActiveExhausted.has(grp)) {
        const blockedPct = isBucketLocallyExpired(bucket, nowMs) ? 0 : clamped;
        return {
          bucket,
          effective: {
            percentage: blockedPct,
            rawPercentage: clamped,
            expiredReset: false,
            predictedRestored: false,
            resetLabel: "受周限额阻断",
            live: bucket.live,
          },
        };
      }
      if (clamped <= 0 && (!bucket.resetAt || bucket.resetAt <= 0) && weeklyExpiredRestored.has(grp)) {
        return {
          bucket,
          effective: {
            percentage: 100,
            rawPercentage: clamped,
            expiredReset: true,
            predictedRestored: true,
            resetLabel: "周额已到重置点 · 待同步",
            live: bucket.live,
          },
        };
      }
    }

    return {
      bucket,
      effective: resolveEffectiveWindow(
        bucket.percentage,
        bucket.resetAt,
        nowMs,
        bucket.exhausted,
        bucket.live,
      ),
    };
  });

  const nonClaudeItems = items.filter(({ bucket }) => !isClaudeAntigravityBucket(bucket));
  const summaryItems = nonClaudeItems.length > 0 ? nonClaudeItems : items;

  return {
    buckets: items,
    minPercentage: Math.min(...summaryItems.map((x) => x.effective.percentage)),
    anyExpired: items.some((x) => x.effective.expiredReset),
  };
}

export type AntigravityCliIssueKind = "missing" | "outdated";
export type AntigravityCloudCodeRestrictionKind =
  | "validation_required"
  | "account_disabled"
  | "subscription_required";

export type AntigravityAlertAction =
  | { readonly kind: "install_cli"; readonly label: string; readonly title: string; readonly busy: boolean }
  | { readonly kind: "refresh"; readonly label: string; readonly title: string }
  | { readonly kind: "reauth"; readonly label: string };

export function isAntigravityDisabled(acc: AntigravityEnvelope): boolean {
  return Boolean(acc.payload?.disabled || acc.status === "disabled" || acc.status === "banned");
}

export function detectAntigravityCliIssue(acc: AntigravityEnvelope): AntigravityCliIssueKind | null {
  const reason = (acc.payload?.errorReason ?? "").trim().toUpperCase();
  if (reason === "ANTIGRAVITY_QUOTA_CLI_REQUIRED") return "missing";
  if (reason === "ANTIGRAVITY_QUOTA_CLI_OUTDATED") return "outdated";
  if (!reason && acc.quotaError) {
    if (acc.quotaError.includes("未检测到本机") && acc.quotaError.includes("agy CLI")) {
      return "missing";
    }
    if (acc.quotaError.includes("agy CLI 版本过低")) {
      return "outdated";
    }
  }
  return null;
}

export function isAntigravityCliSignInError(acc: AntigravityEnvelope): boolean {
  const reason = (acc.payload?.errorReason ?? "").trim().toUpperCase();
  const message = (acc.quotaError ?? "").toLowerCase();
  return !acc.payload?.pendingOAuth && (
    reason === "ANTIGRAVITY_QUOTA_AUTH_REQUIRED" ||
    message.includes("please sign in to view account usage") ||
    message.includes("you are not logged into antigravity")
  );
}

export function detectAntigravityCloudCodeRestriction(
  acc: AntigravityEnvelope,
): AntigravityCloudCodeRestrictionKind | null {
  if (isAntigravityCliSignInError(acc)) return null;
  const reason = (acc.payload?.errorReason ?? "").trim().toUpperCase();
  if (reason === "VALIDATION_REQUIRED") return "validation_required";
  if (reason === "ACCOUNT_DISABLED") return "account_disabled";
  if (reason === "SUBSCRIPTION_REQUIRED") return "subscription_required";

  if ((acc.payload?.validationUrl ?? "").trim() !== "") {
    return "validation_required";
  }
  const msg = `${acc.quotaError ?? ""}\n${acc.reauthReason ?? ""}`.toLowerCase();
  if (msg.includes("validation_required") || msg.includes("verify your account")) {
    return "validation_required";
  }
  if (msg.includes("account_disabled") || msg.includes("account has been disabled")) {
    return "account_disabled";
  }
  if (msg.includes("subscription_required") || msg.includes("subscription required")) {
    return "subscription_required";
  }
  return null;
}

export function getAntigravityForbiddenHint(acc: AntigravityEnvelope): string {
  const restriction = detectAntigravityCloudCodeRestriction(acc);
  if (restriction === "validation_required") {
    return (acc.payload?.validationUrl ?? "").trim()
      ? "账号当前受 Cloud Code 验证限制，请先点击下方「去验证」完成 Google 核验后再刷新。"
      : "账号受 Google 核验限制，重复 OAuth 授权无法解除；请切入官方 Antigravity 客户端或在浏览器完成账号验证后刷新。";
  }
  if (restriction === "account_disabled") {
    return "账号已被 Google 停用或受限，已自动熔断停刷。";
  }
  if (restriction === "subscription_required") {
    return "当前账号需要有效订阅才能使用 Antigravity。";
  }
  return "账号当前受 Cloud Code 限制，请完成验证后刷新。";
}

export function resolveAntigravityAlertAction(
  acc: AntigravityEnvelope,
  opts?: {
    readonly agyCliReady?: boolean;
    readonly agyCliInstalling?: boolean;
    readonly hasInstallHandler?: boolean;
  },
): AntigravityAlertAction | null {
  const disabled = isAntigravityDisabled(acc);
  const pendingOAuth = Boolean(acc.payload?.pendingOAuth);
  const cliIssue = detectAntigravityCliIssue(acc);
  if (cliIssue && !disabled && !pendingOAuth) {
    if (opts?.agyCliReady) {
      return {
        kind: "refresh",
        label: "刷新",
        title: "已检测到官方 agy CLI，立即刷新额度",
      };
    }
    if (opts?.hasInstallHandler) {
      if (opts.agyCliInstalling) {
        return {
          kind: "install_cli",
          label: cliIssue === "outdated" ? "升级中..." : "安装中...",
          title: "正在后台安装官方 agy CLI，点击查看进度",
          busy: true,
        };
      }
      return cliIssue === "outdated"
        ? { kind: "install_cli", label: "升级", title: "一键升级官方 agy CLI", busy: false }
        : { kind: "install_cli", label: "安装", title: "一键安装官方 agy CLI", busy: false };
    }
    if (!(acc.requiresReauth || acc.quota?.isForbidden)) {
      return null;
    }
  }

  if (disabled || isAntigravityCliSignInError(acc)) return null;
  if (pendingOAuth) {
    return { kind: "reauth", label: "绑定授权" };
  }
  const restriction = detectAntigravityCloudCodeRestriction(acc);
  if (restriction) {
    return null;
  }
  const errLower = (acc.quotaError ?? "").toLowerCase();
  if (
    acc.requiresReauth ||
    errLower.includes("please sign in") ||
    errLower.includes("you are not logged into antigravity") ||
    errLower.includes("invalid_grant") ||
    Boolean(
      resolveAccountAuthAlert({
        requiresReauth: acc.requiresReauth,
        reauthReason: acc.reauthReason,
        quotaError: acc.quotaError,
        platformLabel: "Antigravity",
      }),
    )
  ) {
    return { kind: "reauth", label: "重新授权" };
  }
  return null;
}
