export type AccountAuthAlertKind = "revoked" | "expired" | "reauth";

export interface AccountAuthAlertInput {
  readonly requiresReauth?: boolean;
  readonly reauthReason?: string;
  readonly quotaError?: string;
  readonly tokenRevoked?: boolean;
  readonly platformLabel?: string;
}

export interface AccountAuthAlertInfo {
  readonly kind: AccountAuthAlertKind;
  readonly badgeLabel: string;
  readonly summary: string;
  readonly rawDetail: string;
  readonly errorCode?: string;
}

const REVOKED_TOKENS = [
  "refresh_token_invalidated",
  "token_revoked",
  "token_invalidated",
  "authentication token has been invalidated",
  "已被服务端撤销",
  "令牌已撤销",
  "授权已被撤销",
  "已撤销",
] as const;

const EXPIRED_TOKENS = [
  "token_expired",
  "refresh_token_expired",
  "session_expired",
  "provided authentication token is expired",
  "authentication token is expired",
  "token is expired",
  "token expired",
  "jwt expired",
  "please try signing in again",
  "log out and sign in again",
  "登录态已过期",
  "授权已过期",
  "令牌已过期",
  "会话已过期",
  "会话过期",
  "token 已过期",
  "登录已过期",
] as const;

const REAUTH_TOKENS = [
  "invalid_grant",
  "invalid_refresh_token",
  "invalid_token",
  "invalid_client",
  "auth_required",
  "reauth_required",
  "login_required",
  "重新授权",
  "重新登录",
  "登录已失效",
  "授权已失效",
  "凭据已失效",
  "授权失效",
  "登录态已失效",
  "请重新 oauth 登录",
] as const;

const KNOWN_CODE_TOKENS = [
  "refresh_token_invalidated",
  "token_revoked",
  "token_invalidated",
  "refresh_token_expired",
  "token_expired",
  "session_expired",
  "invalid_grant",
  "invalid_refresh_token",
  "invalid_token",
  "invalid_client",
  "auth_required",
  "reauth_required",
  "login_required",
] as const;

const TRANSIENT_OR_IGNORED_TOKENS = [
  "refresh_token_reused",
  "refresh token has been reused",
  "unsupported_country_region",
] as const;

const NETWORK_NOISE_TOKENS = [
  "proxyconnect",
  "socks connect",
  "tls handshake",
  "certificate",
  "connection refused",
  "context deadline exceeded",
  "i/o timeout",
] as const;

function containsAny(haystack: string, needles: readonly string[]): boolean {
  return needles.some((token) => haystack.includes(token));
}

function extractAuthErrorCode(raw: string, lower: string): string | undefined {
  const jsonCode = raw.match(/"code"\s*:\s*"([a-z0-9_.-]+)"/i)?.[1];
  if (jsonCode) return jsonCode.trim().toLowerCase();
  const bracketCode = raw.match(/\[error_code:([^\]]+)\]/i)?.[1];
  if (bracketCode) return bracketCode.trim().toLowerCase();
  const kvCode = raw.match(/error_code[=:]\s*([a-z0-9_.-]+)/i)?.[1];
  if (kvCode) return kvCode.trim().toLowerCase();
  return KNOWN_CODE_TOKENS.find((token) => lower.includes(token));
}

function isVerboseRawError(text: string): boolean {
  if (text.length > 100) return true;
  if (text.includes("\n") || text.includes("{")) return true;
  if (/https?:\/\//i.test(text)) return true;
  if (/^(?:failed to |get |post |put |delete )/i.test(text)) return true;
  return /body\s*=|content-type\s*=|status\s*=|<!doctype|<html/i.test(text);
}

function isExplicitUnauthorizedText(lower: string): boolean {
  if (!lower.includes("401 unauthorized") && !lower.includes("status=401")) {
    return false;
  }
  if (containsAny(lower, NETWORK_NOISE_TOKENS)) return false;
  return /token|auth|sign in|login|session|grant|expired|revoked|invalidated/i.test(lower);
}

function formatFallbackSummary(
  kind: AccountAuthAlertKind,
  platformLabel?: string,
  errorCode?: string,
): string {
  const prefix = platformLabel ? `${platformLabel} ` : "";
  const codeSuffix = errorCode ? `（${errorCode}）` : "";
  if (kind === "revoked") {
    return `${prefix}授权已被服务端撤销或失效${codeSuffix}，请重新授权`;
  }
  if (kind === "expired") {
    return `${prefix}授权已过期${codeSuffix}，请重新授权`;
  }
  return `${prefix}授权已失效${codeSuffix}，请重新授权`;
}

function badgeForKind(kind: AccountAuthAlertKind): string {
  if (kind === "revoked") return "已撤销";
  if (kind === "expired") return "已过期";
  return "需重登";
}

/**
 * 识别账号是否处于明确的授权撤销 / 过期 / 需重新授权状态，并将冗长原始 JSON/HTTP 报文收敛为可读摘要。
 * 参考 cockpit-tools 处理口径：排除 refresh_token_reused 与地区/代理噪音，避免误标永久失效。
 */
export function resolveAccountAuthAlert(
  input: AccountAuthAlertInput,
): AccountAuthAlertInfo | null {
  const reauthReason = (input.reauthReason ?? "").trim();
  const quotaError = (input.quotaError ?? "").trim();
  const combinedRaw = [reauthReason, quotaError].filter(Boolean).join("\n");
  const lower = combinedRaw.toLowerCase();

  if (!input.tokenRevoked && !input.requiresReauth) {
    if (!lower || containsAny(lower, TRANSIENT_OR_IGNORED_TOKENS)) {
      return null;
    }
    const hasExplicitCode = KNOWN_CODE_TOKENS.some((token) => lower.includes(token));
    if (!hasExplicitCode && containsAny(lower, NETWORK_NOISE_TOKENS)) {
      return null;
    }
  }

  let kind: AccountAuthAlertKind | null = null;
  if (input.tokenRevoked || containsAny(lower, REVOKED_TOKENS)) {
    kind = "revoked";
  } else if (containsAny(lower, EXPIRED_TOKENS)) {
    kind = "expired";
  } else if (
    input.requiresReauth ||
    containsAny(lower, REAUTH_TOKENS) ||
    isExplicitUnauthorizedText(lower)
  ) {
    kind = "reauth";
  }

  if (!kind) return null;

  const errorCode = extractAuthErrorCode(combinedRaw, lower);
  const preferred = reauthReason || quotaError;
  const summary =
    preferred && !isVerboseRawError(preferred)
      ? preferred
      : formatFallbackSummary(kind, input.platformLabel, errorCode);
  const rawDetail = quotaError || reauthReason || summary;

  return {
    kind,
    badgeLabel: badgeForKind(kind),
    summary,
    rawDetail,
    errorCode,
  };
}
