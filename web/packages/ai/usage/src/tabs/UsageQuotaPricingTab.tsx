import React, { useState } from "react";
import { Gauge, RotateCcw, Settings2, ShieldCheck, Sparkles } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatBucketCalibrationEvidence,
  formatCycleShort,
  formatLiveQuotaTooltip,
  formatUsageMoney,
  formatUsageTokens,
  maskIdentity,
  predictionSourceLabel,
  quotaTone,
  smartSkipReasonLabel,
  type BucketEstimate,
  type CreditsDeltaEntry,
  type PricingState,
  type SmartRefreshStatus,
} from "@motehalo/ai-sdk";
import { UsageModelPricingCard } from "../sections/UsageModelPricingCard";
import { UsageErrorNotice } from "../components/UsageErrorNotice";
import { BucketCreditsInlineBar, UsageCreditsLedgerCard } from "../sections/UsageCreditsLedgerCard";

export interface UsageQuotaPricingTabProps {
  readonly buckets: readonly BucketEstimate[];
  readonly smartRefresh: SmartRefreshStatus | null;
  readonly pricing: PricingState | null;
  readonly pricingError?: string;
  readonly refreshingPricing: boolean;
  readonly currency: string;
  readonly fxRate: number;
  readonly pricingMode: "standard" | "promo" | string;
  readonly privacyMode: boolean;
  readonly creditsUsed?: number;
  readonly creditsTotal?: number;
  readonly usdPer100Credits?: number;
  readonly dailyBurnCredits?: number;
  readonly estDaysLeft?: number;
  readonly creditsLedger?: readonly CreditsDeltaEntry[];
  readonly showPromoToggle?: boolean;
  readonly sectionTitle?: string;
  readonly smartRefreshNote?: string;
  readonly onRefreshPricing: () => void;
  readonly onRetryPricing?: () => void;
  readonly onChangePricingMode: (mode: "standard" | "promo") => void;
  readonly onOpenSettings?: () => void;
  readonly canResetCalibration?: boolean;
  readonly resettingCalibration?: boolean;
  readonly onResetCalibration?: () => void;
}

const ProfileLabelKeys: Readonly<Record<string, string>> = {
  balanced: "aiUsage:quota.profileBalanced",
  sensitive: "aiUsage:quota.profileSensitive",
  conservative: "aiUsage:quota.profileConservative",
  custom: "aiUsage:quota.profileCustom",
};

const SmartRefreshTelemetrySection: React.FC<{
  readonly smartRefresh: SmartRefreshStatus;
  readonly currency: string;
  readonly fxRate: number;
  readonly privacyMode: boolean;
  readonly smartRefreshNote: string;
  readonly onOpenSettings?: () => void;
}> = ({ smartRefresh, currency, fxRate, privacyMode, smartRefreshNote, onOpenSettings }) => {
  const drop5hRatio =
    smartRefresh.threshold5hPct > 0
      ? Math.min(100, Math.round((smartRefresh.estDrop5hPct / smartRefresh.threshold5hPct) * 100))
      : 0;
  const dropWeeklyRatio =
    smartRefresh.thresholdWeeklyPct > 0
      ? Math.min(100, Math.round((smartRefresh.estDropWeeklyPct / smartRefresh.thresholdWeeklyPct) * 100))
      : 0;
  return (
    <div
      data-testid="usage-smart-refresh-telemetry"
      className="flex flex-col gap-3 rounded-[14px] p-4"
      style={{
        backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Gauge size={14} style={{ color: "var(--usage-primary, var(--motehalo-accent))" }} />
          <span className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("aiUsage:quota.smartRefreshTitle")}
          </span>
          <MoteHaloBadge tone={smartRefresh.enabled ? "success" : "neutral"}>
            {smartRefresh.enabled
              ? t("aiUsage:quota.smartRefreshEnabled", {
                  profile: ProfileLabelKeys[smartRefresh.profile] ? t(ProfileLabelKeys[smartRefresh.profile]!) : smartRefresh.profile,
                })
              : t("aiUsage:quota.smartRefreshDisabled")}
          </MoteHaloBadge>
          {smartRefresh.tier && <MoteHaloBadge tone="accent">{smartRefresh.tier}</MoteHaloBadge>}
        </div>
        {onOpenSettings && (
          <MoteHaloButton size="sm" variant="secondary" icon={<Settings2 size={12} />} onClick={onOpenSettings}>
            {t("aiUsage:quota.adjustStrategy")}
          </MoteHaloButton>
        )}
      </div>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <div
          className="flex h-full flex-col justify-between gap-1.5 rounded-[12px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <div className="flex items-center justify-between text-[12px]">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiUsage:quota.drop5hLabel")}</span>
            <span className="font-medium tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
              {smartRefresh.estDrop5hPct.toFixed(2)}% / {smartRefresh.threshold5hPct.toFixed(1)}%
            </span>
          </div>
          <MoteHaloProgressBar percent={drop5hRatio} tone="accent" height={5} />
          <div className="flex items-center justify-between text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span>
              {t("aiUsage:quota.deltaSinceRefresh", {
                cost: formatUsageMoney(smartRefresh.deltaCostUsd, currency, fxRate),
                reqs: smartRefresh.deltaRequests,
              })}
            </span>
            <span>{t("aiUsage:quota.baseline", { val: formatUsageMoney(smartRefresh.budget5hUsd, currency, fxRate, true) })}</span>
          </div>
        </div>

        <div
          className="flex h-full flex-col justify-between gap-1.5 rounded-[12px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <div className="flex items-center justify-between text-[12px]">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiUsage:quota.dropWeeklyLabel")}</span>
            <span className="font-medium tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
              {smartRefresh.estDropWeeklyPct.toFixed(2)}% / {smartRefresh.thresholdWeeklyPct.toFixed(1)}%
            </span>
          </div>
          <MoteHaloProgressBar percent={dropWeeklyRatio} tone="accent" height={5} />
          <div className="flex items-center justify-between text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span>
              {t("aiUsage:quota.activeMonitoring", {
                account: smartRefresh.activeEmail
                  ? maskIdentity(smartRefresh.activeEmail, privacyMode)
                  : t("aiUsage:quota.noActiveAccount"),
              })}
            </span>
            <span>{t("aiUsage:quota.baseline", { val: formatUsageMoney(smartRefresh.budgetWeeklyUsd, currency, fxRate, true) })}</span>
          </div>
        </div>
      </div>

      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-[11.5px]"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
      >
        <span className="inline-flex items-center gap-1.5">
          <ShieldCheck size={13} style={{ color: "var(--usage-success-fill, var(--motehalo-success))" }} />
          <span>{smartRefreshNote}</span>
        </span>
        <span className="tabular-nums">
          {t("aiUsage:quota.hourlyQuota", { used: smartRefresh.hourlyRefreshesUsed, max: smartRefresh.hourlyRefreshesMax })}
          {smartRefresh.cooldownRemainingSec > 0 ? t("aiUsage:quota.cooldownRemaining", { sec: smartRefresh.cooldownRemainingSec }) : ""}
          {smartRefresh.driftMultiplier > 1 ? t("aiUsage:quota.driftMultiplier", { mult: smartRefresh.driftMultiplier.toFixed(1) }) : ""}
          {smartRefresh.lastSkipReason ? ` · ${smartSkipReasonLabel(smartRefresh.lastSkipReason)}` : ""}
        </span>
      </div>
    </div>
  );
};

export const UsageQuotaPricingTab: React.FC<UsageQuotaPricingTabProps> = ({
  buckets,
  smartRefresh,
  pricing,
  pricingError,
  refreshingPricing,
  currency,
  fxRate,
  pricingMode,
  privacyMode,
  creditsUsed,
  creditsTotal,
  usdPer100Credits,
  dailyBurnCredits,
  estDaysLeft,
  creditsLedger = [],
  showPromoToggle = true,
  sectionTitle = t("aiUsage:quota.defaultSectionTitle"),
  smartRefreshNote = t("aiUsage:quota.defaultSmartRefreshNote"),
  onRefreshPricing,
  onRetryPricing,
  onChangePricingMode,
  onOpenSettings,
  canResetCalibration = false,
  resettingCalibration = false,
  onResetCalibration,
}) => {
  useAppLocale();
  // @ephemeral-state: 二次点击防误触确认态，关闭弹窗即复位
  const [confirmReset, setConfirmReset] = useState(false);

  return (
    <div className="flex flex-col gap-4">
      {/* 1. 各桶预测周/5h额度与 7 天匀速参考 */}
      <div
        className="flex flex-col gap-3 rounded-[14px] p-4"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
          border: "1px solid var(--usage-card-border, var(--motehalo-border))",
        }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Sparkles size={14} style={{ color: "var(--usage-primary, var(--motehalo-accent))" }} />
            <span className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              {sectionTitle}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiUsage:quota.multiCycleSubtitle")}
            </span>
            {canResetCalibration && onResetCalibration && (
              <MoteHaloButton
                size="sm"
                variant={confirmReset ? "danger" : "secondary"}
                data-testid="usage-reset-calibration-btn"
                disabled={resettingCalibration}
                icon={<RotateCcw size={12} className={resettingCalibration ? "animate-spin" : ""} />}
                onClick={() => {
                  if (!confirmReset) {
                    setConfirmReset(true);
                    return;
                  }
                  setConfirmReset(false);
                  onResetCalibration();
                }}
                onBlur={() => setConfirmReset(false)}
              >
                {resettingCalibration
                  ? t("aiUsage:quota.resetting")
                  : confirmReset
                    ? t("aiUsage:quota.confirmReset")
                    : t("aiUsage:quota.resetBtn")}
              </MoteHaloButton>
            )}
          </div>
        </div>

        {buckets.length === 0 ? (
          <div className="py-5 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiUsage:quota.emptyBuckets")}
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {buckets.map((b) => {
              const remPct = Math.round(b.remainingFraction * 1000) / 10;
              const tone = quotaTone(remPct);
              const pace = b.expectedPacePct;
              const confTone =
                b.confidence === "high"
                  ? "success"
                  : b.confidence === "medium"
                    ? "accent"
                    : "neutral";
              return (
                <div
                  key={b.bucketKey}
                  data-testid={`usage-estimate-bucket-${b.bucketKey}`}
                  className="flex h-full flex-col justify-start gap-2 rounded-[12px] p-3.5"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    border: "1px solid var(--usage-card-border, var(--motehalo-border))",
                  }}
                >
                  <div className="flex min-h-[26px] items-start justify-between gap-2 md:min-h-[48px]">
                    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                      <span className="text-[13px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                        {b.label}
                      </span>
                      <MoteHaloBadge tone={confTone}>{predictionSourceLabel(b.source, b.confidence)}</MoteHaloBadge>
                      {(b.hasRemoteGap || (b.estimatedGapCostUsd ?? 0) > 0) && (
                        <MoteHaloBadge tone="warning">{t("aiUsage:quota.remoteGapBadge")}</MoteHaloBadge>
                      )}
                    </div>
                    <span
                      className="shrink-0 text-[15px] font-semibold tracking-[-0.02em] tabular-nums"
                      style={{ color: "var(--motehalo-text-primary)" }}
                    >
                      {remPct.toFixed(1)}%
                    </span>
                  </div>

                  {/* 进度条 + 7 天匀速参考刻度线 */}
                  <div className="relative">
                    <MoteHaloProgressBar percent={remPct} tone={tone} height={6} />
                    {pace != null && pace > 0 && pace < 100 && (
                      <span
                        title={t("aiUsage:quota.paceTooltip", { pct: pace.toFixed(1) })}
                        className="pointer-events-none absolute -top-0.5 h-2.5 w-[2px] rounded-full"
                        style={{
                          left: `${pace}%`,
                          backgroundColor: "var(--motehalo-text-primary)",
                          opacity: 0.72,
                        }}
                      />
                    )}
                  </div>

                  <div className="grid grid-cols-3 gap-2 pt-0.5 text-[11.5px] tabular-nums">
                    <div>
                      <div style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:quota.predictedTotal")}</div>
                      <div className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                        {b.source === "calibrated" || b.source === "cross_window" || b.source === "credit_rate" ? "≈" : "~"}
                        {formatUsageMoney(b.predictedTotalUsd, currency, fxRate, true)}
                      </div>
                    </div>
                    <div>
                      <div style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:quota.estRemaining")}</div>
                      <div
                        className="font-semibold"
                        style={{ color: "var(--usage-success-text, var(--motehalo-success))" }}
                      >
                        {formatUsageMoney(b.remainingUsd, currency, fxRate, true)}
                      </div>
                    </div>
                    <div className="text-right">
                      <div style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {(b.estimatedGapCostUsd ?? 0) > 0 || (b.syncedOtherCostUsd ?? 0) > 0
                          ? t("aiUsage:quota.cycleCombined")
                          : t("aiUsage:quota.cycleObserved")}
                      </div>
                      <div style={{ color: "var(--motehalo-text-secondary)" }}>
                        {(b.estimatedGapCostUsd ?? 0) > 0 || (b.syncedOtherCostUsd ?? 0) > 0
                          ? `${(b.estimatedGapCostUsd ?? 0) > 0 ? "≈" : ""}${formatUsageMoney(
                              b.estimatedTotalCostUsd ??
                                b.observedCostUsd + (b.syncedOtherCostUsd ?? 0) + (b.estimatedGapCostUsd ?? 0),
                              currency,
                              fxRate,
                            )}`
                          : formatUsageMoney(b.observedCostUsd, currency, fxRate)}
                      </div>
                    </div>
                  </div>

                  {b.creditsTotal != null && b.creditsTotal > 0 && (
                    <BucketCreditsInlineBar
                      creditsUsed={b.creditsUsed ?? 0}
                      creditsTotal={b.creditsTotal}
                      usdPer100Credits={b.usdPer100Credits}
                      currency={currency}
                      fxRate={fxRate}
                    />
                  )}

                  {((b.estimatedGapCostUsd ?? 0) > 0 || (b.syncedOtherCostUsd ?? 0) > 0) && (
                    <div
                      data-testid={`usage-estimate-gap-${b.bucketKey}`}
                      className="flex flex-wrap items-center justify-between gap-1.5 rounded-[8px] px-2.5 py-1 text-[11px] tabular-nums"
                      style={{
                        backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
                        color: "var(--motehalo-text-secondary)",
                        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
                      }}
                    >
                      <span>{t("aiUsage:quota.localMeasured", { val: formatUsageMoney(b.observedCostUsd, currency, fxRate) })}</span>
                      {(b.syncedOtherCostUsd ?? 0) > 0 && (
                        <span style={{ color: "var(--motehalo-accent-text)" }}>
                          {t("aiUsage:quota.syncedOther", { val: formatUsageMoney(b.syncedOtherCostUsd, currency, fxRate) })}
                          {(b.syncedDeviceCount ?? 0) > 0 ? t("aiUsage:quota.syncedDevicesShort", { count: b.syncedDeviceCount ?? 0 }) : ""}
                        </span>
                      )}
                      {(b.estimatedGapCostUsd ?? 0) > 0 && (
                        <span style={{ color: "var(--motehalo-warning)" }}>
                          {t("aiUsage:quota.gapFill", { val: formatUsageMoney(b.estimatedGapCostUsd, currency, fxRate) })}
                        </span>
                      )}
                    </div>
                  )}

                  <div
                    className="mt-auto rounded-[7px] px-2 py-1 text-[10.5px] leading-4 tabular-nums"
                    style={{
                      backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
                      color: "var(--motehalo-text-tertiary)",
                    }}
                  >
                    {formatBucketCalibrationEvidence(b, currency, fxRate)}
                  </div>

                  <div
                    className="flex items-center justify-between text-[11px] tabular-nums"
                    style={{ color: "var(--motehalo-text-tertiary)" }}
                  >
                    <span>
                      {t("aiUsage:quota.reqsAndTokens", {
                        reqs: b.observedRequests,
                        tokens: formatUsageTokens(b.observedTokens),
                      })}
                    </span>
                    <span>
                      {b.resetTimeMs
                        ? t("aiUsage:quota.resetTime", { time: formatCycleShort(b.resetTimeMs) })
                        : t("aiUsage:quota.timerNotStarted")}
                    </span>
                  </div>
                  {formatLiveQuotaTooltip(b.live, currency, fxRate) && (
                    <div
                      data-testid={`usage-estimate-live-${b.bucketKey}`}
                      className="rounded-[8px] px-2.5 py-1.5 text-[11px] leading-4"
                      style={{
                        backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
                        color: "var(--motehalo-text-secondary)",
                        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
                      }}
                    >
                      {formatLiveQuotaTooltip(b.live, currency, fxRate)}
                    </div>
                  )}
                </div>
              );
            })}
            {creditsTotal != null && creditsTotal > 0 && (
              <UsageCreditsLedgerCard
                creditsUsed={creditsUsed ?? 0}
                creditsTotal={creditsTotal}
                usdPer100Credits={usdPer100Credits}
                dailyBurnCredits={dailyBurnCredits}
                estDaysLeft={estDaysLeft}
                entries={creditsLedger}
                currency={currency}
                fxRate={fxRate}
                className="md:col-span-2"
              />
            )}
          </div>
        )}
      </div>

      {/* 2. 消费驱动智能刷新引擎实时遥测 */}
      {smartRefresh && (
        <SmartRefreshTelemetrySection
          smartRefresh={smartRefresh}
          currency={currency}
          fxRate={fxRate}
          privacyMode={privacyMode}
          smartRefreshNote={smartRefreshNote}
          onOpenSettings={onOpenSettings}
        />
      )}

      {/* 3. 模型参考单价表 */}
      {pricingError && (
        <UsageErrorNotice stale={Boolean(pricing)} message={pricingError} testId="usage-pricing-error" onRetry={onRetryPricing} />
      )}
      <UsageModelPricingCard
        pricing={pricing}
        refreshingPricing={refreshingPricing}
        pricingMode={pricingMode}
        showPromoToggle={showPromoToggle}
        onRefreshPricing={onRefreshPricing}
        onChangePricingMode={onChangePricingMode}
      />
    </div>
  );
};
