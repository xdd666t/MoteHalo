import React, { useState } from "react";
import { Gauge, RotateCcw, Settings2, ShieldCheck, Sparkles } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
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
import { BucketCreditsInlineBar, UsageCreditsLedgerCard } from "../sections/UsageCreditsLedgerCard";

export interface UsageQuotaPricingTabProps {
  readonly buckets: readonly BucketEstimate[];
  readonly smartRefresh: SmartRefreshStatus | null;
  readonly pricing: PricingState | null;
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
  readonly onChangePricingMode: (mode: "standard" | "promo") => void;
  readonly onOpenSettings?: () => void;
  readonly canResetCalibration?: boolean;
  readonly resettingCalibration?: boolean;
  readonly onResetCalibration?: () => void;
}

const ProfileLabels: Readonly<Record<string, string>> = {
  balanced: "均衡模式",
  sensitive: "灵敏模式",
  conservative: "保守模式",
  custom: "自定义",
};

export const UsageQuotaPricingTab: React.FC<UsageQuotaPricingTabProps> = ({
  buckets,
  smartRefresh,
  pricing,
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
  sectionTitle = "当前配额周期与额度校准",
  smartRefreshNote = "本地增量观测与受控查额 · 无消费零请求",
  onRefreshPricing,
  onChangePricingMode,
  onOpenSettings,
  canResetCalibration = false,
  resettingCalibration = false,
  onResetCalibration,
}) => {
  // @ephemeral-state: 二次点击防误触确认态，关闭弹窗即复位
  const [confirmReset, setConfirmReset] = useState(false);
  const drop5hRatio =
    smartRefresh && smartRefresh.threshold5hPct > 0
      ? Math.min(100, Math.round((smartRefresh.estDrop5hPct / smartRefresh.threshold5hPct) * 100))
      : 0;
  const dropWeeklyRatio =
    smartRefresh && smartRefresh.thresholdWeeklyPct > 0
      ? Math.min(100, Math.round((smartRefresh.estDropWeeklyPct / smartRefresh.thresholdWeeklyPct) * 100))
      : 0;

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
              多周期累计纯净实测 · 自动隔离跨机断档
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
                {resettingCalibration ? "重置中..." : confirmReset ? "确认重置记忆？" : "重置本号校准"}
              </MoteHaloButton>
            )}
          </div>
        </div>

        {buckets.length === 0 ? (
          <div className="py-5 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            当前账号暂无配额桶快照，请先刷新一次账号配额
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
                  className="flex flex-col gap-2 rounded-[12px] p-3.5"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    border: "1px solid var(--usage-card-border, var(--motehalo-border))",
                  }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-[13px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                        {b.label}
                      </span>
                      <MoteHaloBadge tone={confTone}>{predictionSourceLabel(b.source, b.confidence)}</MoteHaloBadge>
                      {(b.hasRemoteGap || (b.estimatedGapCostUsd ?? 0) > 0) && (
                        <MoteHaloBadge tone="warning">跨端/断层</MoteHaloBadge>
                      )}
                    </div>
                    <span
                      className="text-[15px] font-semibold tracking-[-0.02em] tabular-nums"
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
                        title={`7 天匀速参考剩余：${pace.toFixed(1)}%`}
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
                      <div style={{ color: "var(--motehalo-text-tertiary)" }}>预测总额</div>
                      <div className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                        {b.source === "calibrated" || b.source === "cross_window" || b.source === "credit_rate" ? "≈" : "~"}
                        {formatUsageMoney(b.predictedTotalUsd, currency, fxRate, true)}
                      </div>
                    </div>
                    <div>
                      <div style={{ color: "var(--motehalo-text-tertiary)" }}>预估剩余</div>
                      <div
                        className="font-semibold"
                        style={{ color: "var(--usage-success-text, var(--motehalo-success))" }}
                      >
                        {formatUsageMoney(b.remainingUsd, currency, fxRate, true)}
                      </div>
                    </div>
                    <div className="text-right">
                      <div style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {(b.estimatedGapCostUsd ?? 0) > 0 || (b.syncedOtherCostUsd ?? 0) > 0 ? "本轮综合估算" : "本轮已观测"}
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
                      <span>本机实测 {formatUsageMoney(b.observedCostUsd, currency, fxRate)}</span>
                      {(b.syncedOtherCostUsd ?? 0) > 0 && (
                        <span style={{ color: "var(--motehalo-accent)" }}>
                          他机同步 {formatUsageMoney(b.syncedOtherCostUsd, currency, fxRate)}
                          {(b.syncedDeviceCount ?? 0) > 0 ? ` (${b.syncedDeviceCount}台)` : ""}
                        </span>
                      )}
                      {(b.estimatedGapCostUsd ?? 0) > 0 && (
                        <span style={{ color: "var(--motehalo-warning)" }}>
                          断档弥补 {formatUsageMoney(b.estimatedGapCostUsd, currency, fxRate)}
                        </span>
                      )}
                    </div>
                  )}

                  <div
                    className="rounded-[7px] px-2 py-1 text-[10.5px] leading-4 tabular-nums"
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
                      {b.observedRequests} 次 · {formatUsageTokens(b.observedTokens)} Token
                    </span>
                    <span>{b.resetTimeMs ? `重置 ${formatCycleShort(b.resetTimeMs)}` : "未开始计时"}</span>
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
              />
            )}
          </div>
        )}
      </div>

      {/* 2. 消费驱动智能刷新引擎实时遥测 */}
      {smartRefresh && (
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
                消费驱动智能主动刷新
              </span>
              <MoteHaloBadge tone={smartRefresh.enabled ? "success" : "neutral"}>
                {smartRefresh.enabled ? `已启用 · ${ProfileLabels[smartRefresh.profile] ?? smartRefresh.profile}` : "已关闭"}
              </MoteHaloBadge>
              {smartRefresh.tier && <MoteHaloBadge tone="accent">{smartRefresh.tier}</MoteHaloBadge>}
            </div>
            {onOpenSettings && (
              <MoteHaloButton size="sm" variant="secondary" icon={<Settings2 size={12} />} onClick={onOpenSettings}>
                调整触发策略
              </MoteHaloButton>
            )}
          </div>

          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div
              className="flex flex-col gap-1.5 rounded-[12px] p-3"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                border: "1px solid var(--usage-card-border, var(--motehalo-border))",
              }}
            >
              <div className="flex items-center justify-between text-[12px]">
                <span style={{ color: "var(--motehalo-text-secondary)" }}>5h 估算掉落 / 触发阈值</span>
                <span className="font-medium tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                  {smartRefresh.estDrop5hPct.toFixed(2)}% / {smartRefresh.threshold5hPct.toFixed(1)}%
                </span>
              </div>
              <MoteHaloProgressBar percent={drop5hRatio} tone="accent" height={5} />
              <div
                className="flex items-center justify-between text-[11px] tabular-nums"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                <span>
                  自上次刷新新增：{formatUsageMoney(smartRefresh.deltaCostUsd, currency, fxRate)} (
                  {smartRefresh.deltaRequests} 次)
                </span>
                <span>基准 {formatUsageMoney(smartRefresh.budget5hUsd, currency, fxRate, true)}</span>
              </div>
            </div>

            <div
              className="flex flex-col gap-1.5 rounded-[12px] p-3"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                border: "1px solid var(--usage-card-border, var(--motehalo-border))",
              }}
            >
              <div className="flex items-center justify-between text-[12px]">
                <span style={{ color: "var(--motehalo-text-secondary)" }}>周额度估算掉落 / 触发阈值</span>
                <span className="font-medium tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                  {smartRefresh.estDropWeeklyPct.toFixed(2)}% / {smartRefresh.thresholdWeeklyPct.toFixed(1)}%
                </span>
              </div>
              <MoteHaloProgressBar percent={dropWeeklyRatio} tone="accent" height={5} />
              <div
                className="flex items-center justify-between text-[11px] tabular-nums"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                <span>
                  活跃监测：{smartRefresh.activeEmail ? maskIdentity(smartRefresh.activeEmail, privacyMode) : "无活跃账号"}
                </span>
                <span>基准 {formatUsageMoney(smartRefresh.budgetWeeklyUsd, currency, fxRate, true)}</span>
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
              本小时 {smartRefresh.hourlyRefreshesUsed}/{smartRefresh.hourlyRefreshesMax} 次
              {smartRefresh.cooldownRemainingSec > 0 ? ` · 冷却剩余 ${smartRefresh.cooldownRemainingSec}s` : ""}
              {smartRefresh.driftMultiplier > 1 ? ` · 防漂移倍率 ${smartRefresh.driftMultiplier.toFixed(1)}x` : ""}
              {smartRefresh.lastSkipReason ? ` · ${smartSkipReasonLabel(smartRefresh.lastSkipReason)}` : ""}
            </span>
          </div>
        </div>
      )}

      {/* 3. 模型参考单价表 */}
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
