import type { AccountHealth, BucketEstimate, LiveQuotaWindowMeta } from "./types";

export interface CurrencySymbolMeta {
  readonly symbol: string;
  readonly decimals: number;
  readonly label: string;
}

export const UsageCurrencyMeta: Readonly<Record<string, CurrencySymbolMeta>> = {
  USD: { symbol: "$", decimals: 2, label: "USD ($)" },
  CNY: { symbol: "¥", decimals: 2, label: "CNY (¥)" },
  HKD: { symbol: "HK$", decimals: 2, label: "HKD (HK$)" },
  TWD: { symbol: "NT$", decimals: 2, label: "TWD (NT$)" },
  EUR: { symbol: "€", decimals: 2, label: "EUR (€)" },
  GBP: { symbol: "£", decimals: 2, label: "GBP (£)" },
  JPY: { symbol: "¥", decimals: 0, label: "JPY (¥)" },
  KRW: { symbol: "₩", decimals: 0, label: "KRW (₩)" },
  SGD: { symbol: "S$", decimals: 2, label: "SGD (S$)" },
};

const CURRENCY_SYMBOLS = UsageCurrencyMeta;

export function formatCurrencyAmount(usd: number | undefined | null, currency = "USD", fxRate = 1): string {
  if (usd == null || !Number.isFinite(usd)) return "--";
  const code = currency.toUpperCase();
  const meta = CURRENCY_SYMBOLS[code] ?? CURRENCY_SYMBOLS.USD;
  const val = usd * (Number.isFinite(fxRate) && fxRate > 0 ? fxRate : 1);
  if (Math.abs(val) > 0 && Math.abs(val) < 0.01 && meta.decimals > 0) {
    return `<${meta.symbol}0.01`;
  }
  return `${meta.symbol}${val.toFixed(meta.decimals)}`;
}

export function formatCompactTokens(tokens: number | undefined | null): string {
  if (tokens == null || !Number.isFinite(tokens) || tokens <= 0) return "0";
  if (tokens >= 1_000_000_000) return `${(tokens / 1_000_000_000).toFixed(2)}B`;
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(2)}M`;
  if (tokens >= 10_000) return `${(tokens / 1_000).toFixed(1)}K`;
  if (tokens >= 1_000) return `${(tokens / 1_000).toFixed(2)}K`;
  return String(Math.round(tokens));
}

export function formatCompactNumber(v: number | undefined | null): string {
  if (v == null || !Number.isFinite(v)) return "--";
  if (Math.abs(v) >= 10_000) return `${(v / 1000).toFixed(1)}k`;
  if (Math.abs(v) >= 1_000) return v.toLocaleString(undefined, { maximumFractionDigits: 2 });
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/\.?0+$/, "");
}

export function formatRelativeTime(tsMs: number | undefined | null, nowMs = Date.now()): string {
  if (!tsMs || !Number.isFinite(tsMs)) return "从未";
  const diffSec = Math.floor((nowMs - tsMs) / 1000);
  if (diffSec < 60) return "刚刚";
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins} 分钟前`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return `${hrs} 小时前`;
  const days = Math.floor(hrs / 24);
  if (days < 30) return `${days} 天前`;
  return new Date(tsMs).toLocaleDateString();
}

export function formatResetTimeHint(resetAtMs: number | undefined | null, nowMs = Date.now()): string {
  if (!resetAtMs || !Number.isFinite(resetAtMs)) return "";
  const delta = resetAtMs - nowMs;
  if (delta <= 0) return "已重置";
  const mins = Math.max(1, Math.floor(delta / 60_000));
  if (mins < 60) return `${mins}m`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 48) {
    const rem = mins % 60;
    return rem > 0 && hrs < 10 ? `${hrs}h${rem}m` : `${hrs}h`;
  }
  return `${Math.round(hrs / 24)}d`;
}

export function maskEmailOrIdentity(raw: string, privacyMode: boolean): string {
  if (!privacyMode || !raw) return raw;
  const at = raw.indexOf("@");
  if (at > 1) {
    const local = raw.slice(0, at);
    const domain = raw.slice(at + 1);
    const maskedLocal = local.length <= 2 ? `${local[0]}*` : `${local.slice(0, 2)}***`;
    return `${maskedLocal}@${domain}`;
  }
  if (raw.length <= 4) return "****";
  return `${raw.slice(0, 2)}***${raw.slice(-2)}`;
}

export function healthTone(health: AccountHealth): "success" | "danger" | "neutral" {
  switch (health) {
    case "healthy":
      return "success";
    case "abnormal":
      return "danger";
    default:
      return "neutral";
  }
}

export function healthLabel(health: AccountHealth): string {
  switch (health) {
    case "healthy":
      return "正常";
    case "abnormal":
      return "异常";
    default:
      return health;
  }
}

export function quotaColor(pct: number): string {
  if (pct <= 20) return "var(--motehalo-danger)";
  if (pct <= 50) return "var(--motehalo-warning)";
  return "var(--motehalo-success)";
}

/** 2f31a4b 精确配额进度色语义（<=20 danger / <=50 warning / else success）。 */
export function quotaTone(pct: number): "danger" | "warning" | "success" {
  if (pct <= 20) return "danger";
  if (pct <= 50) return "warning";
  return "success";
}

/** 2f31a4b 精确套餐徽章色调。 */
export function planBadgeTone(
  plan: string | undefined,
): "accent" | "purple" | "warning" | "success" | "neutral" {
  const upper = (plan ?? "").toUpperCase();
  if (upper.includes("ULTRA") || upper.includes("FLAGSHIP")) return "warning";
  if (upper.includes("TEAM") || upper.includes("ENTERPRISE") || upper.includes("BUSINESS") || upper.includes("NEON")) return "purple";
  if (upper.includes("PRO") || upper.includes("PLUS") || upper.includes("API")) return "accent";
  if (upper.includes("FREE") || upper.includes("TRIAL")) return "neutral";
  return "neutral";
}

export function maskIdentity(raw: string | undefined, privacyMode: boolean): string {
  return maskEmailOrIdentity(raw ?? "", privacyMode);
}

export function formatCredits(v: number | undefined | null): string {
  if (v == null || !Number.isFinite(v)) return "--";
  if (Math.abs(v) >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (Math.abs(v) >= 10_000) return `${(v / 1_000).toFixed(1)}k`;
  return Number.isInteger(v) ? v.toLocaleString("en-US") : v.toFixed(1).replace(/\.0$/, "");
}

export function formatCentsUSD(cents: number | undefined | null): string {
  if (cents == null || !Number.isFinite(cents)) return "--";
  return `$${(cents / 100).toFixed(2)}`;
}

export function formatRemainingDuration(targetMs: number | undefined | null, nowMs = Date.now()): string {
  if (!targetMs || !Number.isFinite(targetMs)) return "--";
  const diff = targetMs - nowMs;
  if (diff <= 0) return "即将";
  const totalMins = Math.max(1, Math.floor(diff / 60_000));
  if (totalMins < 60) return `${totalMins}分钟`;
  const hrs = Math.floor(totalMins / 60);
  const remMins = totalMins % 60;
  if (hrs < 24) return remMins > 0 ? `${hrs}小时${remMins}分` : `${hrs}小时`;
  const days = Math.floor(hrs / 24);
  const remHrs = hrs % 24;
  return remHrs > 0 ? `${days}天${remHrs}小时` : `${days}天`;
}

export function formatShortDateTime(ms: number | undefined | null): string {
  if (!ms || !Number.isFinite(ms)) return "--";
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return "--";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatUsageTokens(val: number | null | undefined): string {
  if (val == null || !Number.isFinite(val)) return "-";
  const abs = Math.abs(val);
  if (abs >= 1e9) return `${(val / 1e9).toFixed(2)}B`;
  if (abs >= 1e6) return `${(val / 1e6).toFixed(abs >= 1e8 ? 1 : 2)}M`;
  if (abs >= 1e3) return `${(val / 1e3).toFixed(abs >= 1e5 ? 0 : 1)}K`;
  return String(Math.round(val));
}

export function formatUsageMoney(
  usdValue: number | null | undefined,
  currency = "USD",
  fxRate = 1,
  compactBudget = false,
): string {
  if (usdValue == null || !Number.isFinite(usdValue)) return "-";
  const code = UsageCurrencyMeta[currency] ? currency : "USD";
  const meta = UsageCurrencyMeta[code];
  const rate = code === "USD" ? 1 : fxRate > 0 ? fxRate : 1;
  const amount = usdValue * rate;
  const abs = Math.abs(amount);
  const sign = amount < 0 ? "-" : "";
  if (compactBudget && abs >= 100) {
    return `${sign}${meta.symbol}${Math.round(abs)}`;
  }
  if (meta.decimals === 0) {
    if (abs === 0) return `${meta.symbol}0`;
    if (abs >= 1) return `${sign}${meta.symbol}${Math.round(abs).toLocaleString("en-US")}`;
    return `${sign}< ${meta.symbol}1`;
  }
  if (abs !== 0 && abs < 0.01) {
    return `${sign}${meta.symbol}${abs.toFixed(4)}`;
  }
  return `${sign}${meta.symbol}${abs.toFixed(2)}`;
}

export function formatCreditUnitRate(
  usdPer100Credits: number | null | undefined,
  currency = "USD",
  fxRate = 1,
): string {
  if (usdPer100Credits == null || !Number.isFinite(usdPer100Credits) || usdPer100Credits <= 0) return "-";
  const code = UsageCurrencyMeta[currency] ? currency : "USD";
  const meta = UsageCurrencyMeta[code];
  const rate = code === "USD" ? 1 : fxRate > 0 ? fxRate : 1;
  const amount = usdPer100Credits * rate;
  if (meta.decimals === 0) {
    if (amount >= 1) return `${meta.symbol}${Math.round(amount).toLocaleString("en-US")}`;
    return `${meta.symbol}${amount.toFixed(2)}`;
  }
  if (amount < 0.01) {
    return `${meta.symbol}${amount.toFixed(4).replace(/0+$/, "")}`;
  }
  if (amount < 0.1) {
    return `${meta.symbol}${amount.toFixed(3).replace(/0$/, "")}`;
  }
  return `${meta.symbol}${amount.toFixed(2)}`;
}

export function formatUsageDateTime(ms: number | null | undefined, withSeconds = true): string {
  if (!ms || !Number.isFinite(ms)) return "-";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  const datePart = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  const timePart = withSeconds
    ? `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
    : `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return `${datePart} ${timePart}`;
}

export function formatCycleShort(ms: number | null | undefined): string {
  if (!ms || !Number.isFinite(ms)) return "-";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getMonth() + 1)}/${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatTtftShort(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms) || ms <= 0) return "-";
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(1)}s`;
}

export function cacheHitColor(pct: number | null | undefined, hasAnomaly = false): string {
  if (hasAnomaly) return "var(--motehalo-danger)";
  if (pct == null || !Number.isFinite(pct)) return "var(--motehalo-text-tertiary)";
  if (pct >= 80) return "var(--motehalo-success)";
  if (pct >= 50) return "var(--motehalo-warning)";
  return "var(--motehalo-danger)";
}

export function predictionSourceLabel(source: string, confidence: string): string {
  if (source === "official") return "官方账单额度";
  if (source === "calibrated") {
    if (confidence === "high") return "实测高置信校准";
    if (confidence === "medium") return "实测校准";
    return "实测初校准";
  }
  if (source === "ewma") return "历史周期记忆";
  if (source === "cross_window") return "双窗比例推导";
  if (source === "credit_rate") return "共享积分单价";
  if (source === "tier_pool") return "同套餐实测基准";
  return "套餐先验参考";
}

export function formatBucketCalibrationEvidence(
  bucket: BucketEstimate,
  currency: string,
  fxRate: number,
): string {
  if (bucket.source === "official") return "官方账单接口直接返回";
  if (bucket.source === "calibrated") {
    const cov = bucket.totalCleanDeltaFraction || bucket.cleanDeltaFraction || 0;
    const cyclePrefix =
      (bucket.calibratedCycleCount ?? 0) > 1 && cov > 0
        ? `累计 ${bucket.calibratedCycleCount} 周期 (${(cov * 100).toFixed(0)}% 纯净样本) · `
        : "";
    if (
      (bucket.cleanSegmentCount ?? 0) > 0 &&
      (bucket.cleanDeltaFraction ?? 0) > 0 &&
      (bucket.cleanObservedCostUsd ?? 0) > 0
    ) {
      const reqPart = (bucket.cleanRequests ?? 0) > 0 ? ` · ${bucket.cleanRequests} 次` : "";
      const deltaPart =
        (bucket.cleanDeltaCredits ?? 0) > 0
          ? `Δ${formatCredits(bucket.cleanDeltaCredits)} 积分`
          : `Δ${((bucket.cleanDeltaFraction ?? 0) * 100).toFixed(1)}%`;
      return `${cyclePrefix}实测反推 · ${bucket.cleanSegmentCount} 段干净采样 · Δ${formatUsageMoney(bucket.cleanObservedCostUsd ?? 0, currency, fxRate)} / ${deltaPart}${reqPart}`;
    }
    return `${cyclePrefix}本周期实测反推校准`;
  }
  if (bucket.source === "cross_window") return "经 5h↔周额同步跌幅比例推导";
  if (bucket.source === "credit_rate") {
    if ((bucket.usdPer100Credits ?? 0) > 0) {
      return `沿用本平台实测积分单价（100 积分 ≈ ${formatCreditUnitRate(bucket.usdPer100Credits, currency, fxRate)}），按本号总积分等比推算`;
    }
    return "参考本平台实测积分单价推算";
  }
  if (bucket.source === "ewma") {
    if ((bucket.calibratedCycleCount ?? 0) > 0 && (bucket.totalCleanDeltaFraction ?? 0) > 0) {
      return `沿用历史 ${bucket.calibratedCycleCount} 周期实测记忆（累计 ${((bucket.totalCleanDeltaFraction ?? 0) * 100).toFixed(0)}% 纯净样本）`;
    }
    return "沿用本账号过往周期实测记忆";
  }
  if (bucket.source === "tier_pool") return "参考本机同套餐活跃账号实测基准";
  return "收集实测中（累计 ≥2%~3% 真实纯净掉额后自动切为实测反推）";
}

export function formatUsagePresetShortLabel(preset?: string): string {
  switch ((preset ?? "").trim()) {
    case "today":
      return "今日";
    case "24h":
      return "24h";
    case "yesterday":
      return "昨日";
    case "week":
      return "本周";
    case "30d":
      return "30天";
    case "all":
      return "累计";
    default:
      return "本轮";
  }
}

export function formatUsagePresetTitle(preset?: string): string {
  switch ((preset ?? "").trim()) {
    case "today":
      return "今日";
    case "24h":
      return "近 24 小时";
    case "yesterday":
      return "昨日";
    case "week":
      return "本周";
    case "30d":
      return "近 30 天";
    case "all":
      return "全部记录";
    default:
      return "本轮周额";
  }
}

export function smartSkipReasonLabel(reason?: string): string {
  if (!reason) return "";
  if (reason === "cooldown") return "处于安全冷却期内";
  if (reason === "hourly_cap") return "已达本小时安全上限";
  if (reason === "below_threshold") return "累计消费未达触发阈值";
  if (reason === "no_disk_changes") return "无新增本地调用（零请求）";
  if (reason === "account_skipped") return "当前账号已跳过后台刷新";
  if (reason.startsWith("risk_guard:")) return "已触发风控退避保护";
  if (reason === "refresh_error") return "上次官方 CLI 刷新异常";
  return reason;
}

export interface EffectiveWindowQuota {
  readonly percentage: number;
  readonly rawPercentage: number;
  readonly expiredReset: boolean;
  readonly predictedRestored: boolean;
  readonly resetLabel: string;
  readonly live?: LiveQuotaWindowMeta;
}

export function resolveEffectiveWindow(
  rawPct: number,
  resetAt: number | undefined,
  nowMs: number,
  exhausted = false,
  live?: LiveQuotaWindowMeta,
): EffectiveWindowQuota {
  const clamped = Math.max(0, Math.min(100, Math.round(rawPct)));
  if (resetAt && resetAt > 0 && nowMs > 0 && resetAt <= nowMs) {
    if (live?.anchorFromReset && live.projected) {
      const estResetAt = live.estimatedResetAtMs;
      if (estResetAt && estResetAt > nowMs) {
        return {
          percentage: clamped,
          rawPercentage: clamped,
          expiredReset: false,
          predictedRestored: false,
          resetLabel: `${formatRemainingDuration(estResetAt, nowMs)}后重置`,
          live,
        };
      }
      return {
        percentage: clamped,
        rawPercentage: clamped,
        expiredReset: false,
        predictedRestored: false,
        resetLabel: exhausted || clamped <= 0 ? "已耗尽" : "正常",
        live,
      };
    }
    return {
      percentage: clamped < 100 ? 100 : clamped,
      rawPercentage: clamped,
      expiredReset: true,
      predictedRestored: clamped < 100,
      resetLabel: "已到重置点 · 待同步",
      live,
    };
  }
  if (resetAt && resetAt > nowMs) {
    return {
      percentage: clamped,
      rawPercentage: clamped,
      expiredReset: false,
      predictedRestored: false,
      resetLabel: `${formatRemainingDuration(resetAt, nowMs)}后重置`,
      live,
    };
  }
  return {
    percentage: clamped,
    rawPercentage: clamped,
    expiredReset: false,
    predictedRestored: false,
    resetLabel: exhausted || clamped <= 0 ? "已耗尽" : "正常",
    live,
  };
}

function formatClockHHMM(tsMs: number | undefined): string {
  if (!tsMs || tsMs <= 0) return "";
  const d = new Date(tsMs);
  if (Number.isNaN(d.getTime())) return "";
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${hh}:${mm}`;
}

export function formatLiveReconcileBrief(live: LiveQuotaWindowMeta | undefined): string | null {
  if (!live || !live.lastReconciledAtMs || !live.lastReconcileKind) return null;
  const delta = live.lastCorrectionDeltaPct ?? 0;
  const sign = delta > 0 ? "+" : "";
  const deltaText = `${sign}${delta.toFixed(1)}%`;
  switch (live.lastReconcileKind) {
    case "remote_gap":
      return `上次校验：对齐跨端消耗 (${deltaText})`;
    case "suspected_remote_gap":
      return `上次校验：发现并发跨端消耗 (${deltaText})，已隔离防污染`;
    case "reset_aligned":
      return "上次校验：新周期已对齐";
    case "aligned":
      return Math.abs(delta) < 0.2 ? "上次校验：与远端精确一致" : `上次校验：偏差 ${deltaText} 已对齐`;
    default:
      return null;
  }
}

export function formatLiveQuotaTooltip(
  live: LiveQuotaWindowMeta | undefined,
  currency = "USD",
  fxRate = 1,
): string | undefined {
  if (!live) return undefined;
  const parts: string[] = [];
  if (live.projected) {
    const anchorClock = formatClockHHMM(live.anchorAtMs);
    const baseLabel = live.anchorFromReset
      ? `重置点满血起算 ${live.anchorPercentage}%${anchorClock ? ` (${anchorClock})` : ""}`
      : `远端基准 ${live.anchorPercentage}%${anchorClock ? ` (${anchorClock})` : ""}`;
    parts.push(baseLabel);
    parts.push(
      `本机新增 -${live.estimatedDropPct.toFixed(1)}% (${formatUsageMoney(live.deltaCostUsd, currency, fxRate)} / ${live.deltaRequests}次)`,
    );
    if (live.budgetUsd > 0) {
      parts.push(
        `容量基准 ${formatUsageMoney(live.budgetUsd, currency, fxRate, true)} (${predictionSourceLabel(live.budgetSource, live.budgetConfidence)})`,
      );
    }
    if (live.floorClamped) {
      parts.push("已启用安全封底，待远端核验");
    }
  }
  const brief = formatLiveReconcileBrief(live);
  if (brief) parts.push(brief);
  return parts.length > 0 ? parts.join("\n") : undefined;
}
