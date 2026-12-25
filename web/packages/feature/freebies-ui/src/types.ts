import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";

export type FreebiesToolId = "overview" | "radar" | "vault" | "policy";

export type OfferCategory = "daily" | "weekly" | "monthly" | "other";
export type TrackStatus = "none" | "watching" | "claimed" | "ignored";

export interface PolicyConfig {
  readonly autoRefreshFeedHours: number;
}

export interface FeedSource {
  readonly id: string;
  readonly name: string;
  readonly kind: "aihot_md" | "custom_md" | "custom_json" | "manual";
  readonly url: string;
  readonly enabled: boolean;
  readonly builtIn: boolean;
  readonly etag?: string;
  readonly lastFetchedAt?: number;
  readonly sourceUpdated?: string;
  readonly lastError?: string;
  readonly cooldownMin: number;
  readonly attributionUrl?: string;
  readonly itemCount: number;
  readonly updatedAt: number;
}

export interface OfferItem {
  readonly id: string;
  readonly feedId: string;
  readonly category: OfferCategory;
  readonly title: string;
  readonly provider: string;
  readonly valueText: string;
  readonly cnyValue: number;
  readonly howToClaim: string;
  readonly usableModels: string;
  readonly thresholds: readonly string[];
  readonly validityText: string;
  readonly deadlineAt?: number;
  readonly deadlineText?: string;
  readonly verifiedAtText?: string;
  readonly claimUrl: string;
  readonly diffStatus: "" | "new" | "changed" | "removed";
  readonly expiringSoon: boolean;
  readonly firstSeenAt: number;
  readonly lastSeenAt: number;
  readonly removedAt?: number;
  readonly trackStatus: TrackStatus;
  readonly starred: boolean;
  readonly linkedKeyId?: string;
  readonly note?: string;
}

export interface VaultKeyView {
  readonly id: string;
  readonly name: string;
  readonly provider: string;
  readonly apiStyle: "openai" | "anthropic" | "gemini" | "custom";
  readonly baseUrl: string;
  readonly keyMask: string;
  readonly hasKey: boolean;
  readonly freeModels: readonly string[];
  readonly dailyLimitText?: string;
  readonly expiresAt?: number;
  readonly expiringSoon: boolean;
  readonly proxyId?: string;
  readonly linkedOfferId?: string;
  readonly probeUrl?: string;
  readonly status: "unknown" | "healthy" | "expiring" | "expired" | "error";
  readonly lastProbeAt?: number;
  readonly lastLatencyMs?: number;
  readonly lastBalanceText?: string;
  readonly lastModelsCount?: number;
  readonly lastError?: string;
  readonly notes?: string;
  readonly createdAt: number;
  readonly updatedAt: number;
}

export interface ProxyView {
  readonly id: string;
  readonly name: string;
  readonly scheme: "http" | "https" | "socks5" | "socks5h";
  readonly host: string;
  readonly port: number;
  readonly username?: string;
  readonly hasPassword: boolean;
  readonly enabled: boolean;
  readonly lastLatencyMs?: number;
  readonly lastTestAt?: number;
  readonly lastError?: string;
  readonly createdAt: number;
  readonly updatedAt: number;
}

interface AICheckinPlatformSummary {
  readonly platformId: string;
  readonly displayName: string;
  readonly shortName: string;
  readonly totalAccounts: number;
  readonly checkedInTodayCount: number;
  readonly pendingCount: number;
  readonly lastCheckinAt?: number;
  readonly lastMessage?: string;
}

interface OverviewStats {
  readonly date: string;
  readonly aiPlatforms: readonly AICheckinPlatformSummary[];
  readonly totalAllAccounts: number;
  readonly doneAllToday: number;
  readonly pendingAllToday: number;
  readonly activeOffersCount: number;
  readonly newOffersCount: number;
  readonly expiringOffersCount: number;
  readonly totalCnyValue: number;
  readonly vaultKeysCount: number;
  readonly vaultHealthyCount: number;
  readonly vaultExpiringCount: number;
}

export interface VaultProviderHint {
  readonly id: string;
  readonly name: string;
  readonly baseUrl: string;
  readonly apiStyle: "openai" | "anthropic" | "gemini" | "custom";
}

export interface SmartVaultImportResult {
  readonly status: "saved" | "needs_base_url";
  readonly key?: VaultKeyView;
  readonly detectedKeyMask?: string;
  readonly detectedStyle?: string;
  readonly message: string;
  readonly suggestedProviders?: readonly VaultProviderHint[];
}

export interface FreebiesSnapshot {
  readonly overview: OverviewStats;
  readonly policy: PolicyConfig;
  readonly feeds: readonly FeedSource[];
  readonly offers: readonly OfferItem[];
  readonly vaultKeys: readonly VaultKeyView[];
  readonly proxies: readonly ProxyView[];
  readonly updatedAtMs: number;
}

export function formatCnyValue(value: number | null | undefined): string {
  const num = Number(value ?? 0);
  if (!Number.isFinite(num)) return "0";
  return num.toLocaleString("en-US", { maximumFractionDigits: 2 });
}

export function formatShortTime(ts?: number): string {
  if (!ts || ts <= 0) return "--";
  const d = new Date(ts);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatDeadlineCountdown(deadlineAt?: number): string {
  if (!deadlineAt || deadlineAt <= 0) return "";
  const diffMs = deadlineAt - Date.now();
  if (diffMs <= 0) return t("freebies:types.deadlinePassed");
  const days = Math.ceil(diffMs / (24 * 3600 * 1000));
  if (days <= 1) return t("freebies:types.deadline24h");
  return t("freebies:types.deadlineDays", { days });
}
