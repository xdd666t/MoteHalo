import React, { useState } from "react";
import { Gauge, RefreshCw, RotateCcw, Settings2, ShieldCheck, Sparkles } from "lucide-react";
import { MoteBadge, MoteButton, MoteProgressBar } from "@mote/core-design-system";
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
  type PricingState,
  type SmartRefreshStatus,
} from "@mote/ai-sdk";

export interface UsageQuotaPricingTabProps {
  readonly buckets: readonly BucketEstimate[];
  readonly smartRefresh: SmartRefreshStatus | null;
  readonly pricing: PricingState | null;
  readonly refreshingPricing: boolean;
  readonly currency: string;
  readonly fxRate: number;
  readonly pricingMode: "standard" | "promo" | string;
  readonly privacyMode: boolean;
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
          backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
          border: "1px solid var(--usage-card-border, var(--mote-border))",
        }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Sparkles size={14} style={{ color: "var(--usage-primary, var(--mote-accent))" }} />
            <span className="text-[14px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
              {sectionTitle}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
              多周期累计纯净实测 · 自动隔离跨机断档
            </span>
            {canResetCalibration && onResetCalibration && (
              <MoteButton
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
              </MoteButton>
            )}
          </div>
        </div>

        {buckets.length === 0 ? (
          <div className="py-5 text-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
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
                    backgroundColor: "var(--mote-surface-subtle)",
                    border: "1px solid var(--usage-card-border, var(--mote-border))",
                  }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-[13px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
                        {b.label}
                      </span>
                      <MoteBadge tone={confTone}>{predictionSourceLabel(b.source, b.confidence)}</MoteBadge>
                      {(b.hasRemoteGap || (b.estimatedGapCostUsd ?? 0) > 0) && (
                        <MoteBadge tone="warning">跨端/断层</MoteBadge>
                      )}
                    </div>
                    <span
                      className="text-[15px] font-semibold tracking-[-0.02em] tabular-nums"
                      style={{ color: "var(--mote-text-primary)" }}
                    >
                      {remPct.toFixed(1)}%
                    </span>
                  </div>

                  {/* 进度条 + 7 天匀速参考刻度线 */}
                  <div className="relative">
                    <MoteProgressBar percent={remPct} tone={tone} height={6} />
                    {pace != null && pace > 0 && pace < 100 && (
                      <span
                        title={`7 天匀速参考剩余：${pace.toFixed(1)}%`}
                        className="pointer-events-none absolute -top-0.5 h-2.5 w-[2px] rounded-full"
                        style={{
                          left: `${pace}%`,
                          backgroundColor: "var(--mote-text-primary)",
                          opacity: 0.72,
                        }}
                      />
                    )}
                  </div>

                  <div className="grid grid-cols-3 gap-2 pt-0.5 text-[11.5px] tabular-nums">
                    <div>
                      <div style={{ color: "var(--mote-text-tertiary)" }}>预测总额</div>
                      <div className="font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {b.source === "calibrated" || b.source === "cross_window" ? "≈" : "~"}
                        {formatUsageMoney(b.predictedTotalUsd, currency, fxRate, true)}
                      </div>
                    </div>
                    <div>
                      <div style={{ color: "var(--mote-text-tertiary)" }}>预估剩余</div>
                      <div
                        className="font-semibold"
                        style={{ color: "var(--usage-success-text, var(--mote-success))" }}
                      >
                        {formatUsageMoney(b.remainingUsd, currency, fxRate, true)}
                      </div>
                    </div>
                    <div className="text-right">
                      <div style={{ color: "var(--mote-text-tertiary)" }}>
                        {(b.estimatedGapCostUsd ?? 0) > 0 || (b.syncedOtherCostUsd ?? 0) > 0 ? "本轮综合估算" : "本轮已观测"}
                      </div>
                      <div style={{ color: "var(--mote-text-secondary)" }}>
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

                  {((b.estimatedGapCostUsd ?? 0) > 0 || (b.syncedOtherCostUsd ?? 0) > 0) && (
                    <div
                      data-testid={`usage-estimate-gap-${b.bucketKey}`}
                      className="flex flex-wrap items-center justify-between gap-1.5 rounded-[8px] px-2.5 py-1 text-[11px] tabular-nums"
                      style={{
                        backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
                        color: "var(--mote-text-secondary)",
                        border: "1px solid var(--usage-card-border, var(--mote-border))",
                      }}
                    >
                      <span>本机实测 {formatUsageMoney(b.observedCostUsd, currency, fxRate)}</span>
                      {(b.syncedOtherCostUsd ?? 0) > 0 && (
                        <span style={{ color: "var(--mote-accent)" }}>
                          他机同步 {formatUsageMoney(b.syncedOtherCostUsd, currency, fxRate)}
                          {(b.syncedDeviceCount ?? 0) > 0 ? ` (${b.syncedDeviceCount}台)` : ""}
                        </span>
                      )}
                      {(b.estimatedGapCostUsd ?? 0) > 0 && (
                        <span style={{ color: "var(--mote-warning)" }}>
                          断档弥补 {formatUsageMoney(b.estimatedGapCostUsd, currency, fxRate)}
                        </span>
                      )}
                    </div>
                  )}

                  <div
                    className="rounded-[7px] px-2 py-1 text-[10.5px] leading-4 tabular-nums"
                    style={{
                      backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
                      color: "var(--mote-text-tertiary)",
                    }}
                  >
                    {formatBucketCalibrationEvidence(b, currency, fxRate)}
                  </div>

                  <div
                    className="flex items-center justify-between text-[11px] tabular-nums"
                    style={{ color: "var(--mote-text-tertiary)" }}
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
                        backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
                        color: "var(--mote-text-secondary)",
                        border: "1px solid var(--usage-card-border, var(--mote-border))",
                      }}
                    >
                      {formatLiveQuotaTooltip(b.live, currency, fxRate)}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* 2. 消费驱动智能刷新引擎实时遥测 */}
      {smartRefresh && (
        <div
          data-testid="usage-smart-refresh-telemetry"
          className="flex flex-col gap-3 rounded-[14px] p-4"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
            border: "1px solid var(--usage-card-border, var(--mote-border))",
          }}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Gauge size={14} style={{ color: "var(--usage-primary, var(--mote-accent))" }} />
              <span className="text-[14px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
                消费驱动智能主动刷新
              </span>
              <MoteBadge tone={smartRefresh.enabled ? "success" : "neutral"}>
                {smartRefresh.enabled ? `已启用 · ${ProfileLabels[smartRefresh.profile] ?? smartRefresh.profile}` : "已关闭"}
              </MoteBadge>
              {smartRefresh.tier && <MoteBadge tone="accent">{smartRefresh.tier}</MoteBadge>}
            </div>
            {onOpenSettings && (
              <MoteButton size="sm" variant="secondary" icon={<Settings2 size={12} />} onClick={onOpenSettings}>
                调整触发策略
              </MoteButton>
            )}
          </div>

          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div
              className="flex flex-col gap-1.5 rounded-[12px] p-3"
              style={{
                backgroundColor: "var(--mote-surface-subtle)",
                border: "1px solid var(--usage-card-border, var(--mote-border))",
              }}
            >
              <div className="flex items-center justify-between text-[12px]">
                <span style={{ color: "var(--mote-text-secondary)" }}>5h 估算掉落 / 触发阈值</span>
                <span className="font-medium tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
                  {smartRefresh.estDrop5hPct.toFixed(2)}% / {smartRefresh.threshold5hPct.toFixed(1)}%
                </span>
              </div>
              <MoteProgressBar percent={drop5hRatio} tone="accent" height={5} />
              <div
                className="flex items-center justify-between text-[11px] tabular-nums"
                style={{ color: "var(--mote-text-tertiary)" }}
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
                backgroundColor: "var(--mote-surface-subtle)",
                border: "1px solid var(--usage-card-border, var(--mote-border))",
              }}
            >
              <div className="flex items-center justify-between text-[12px]">
                <span style={{ color: "var(--mote-text-secondary)" }}>周额度估算掉落 / 触发阈值</span>
                <span className="font-medium tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
                  {smartRefresh.estDropWeeklyPct.toFixed(2)}% / {smartRefresh.thresholdWeeklyPct.toFixed(1)}%
                </span>
              </div>
              <MoteProgressBar percent={dropWeeklyRatio} tone="accent" height={5} />
              <div
                className="flex items-center justify-between text-[11px] tabular-nums"
                style={{ color: "var(--mote-text-tertiary)" }}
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
            style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-secondary)" }}
          >
            <span className="inline-flex items-center gap-1.5">
              <ShieldCheck size={13} style={{ color: "var(--usage-success-fill, var(--mote-success))" }} />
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
      <div
        className="overflow-hidden rounded-[14px]"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
          border: "1px solid var(--usage-card-border, var(--mote-border))",
        }}
      >
        <div
          className="flex flex-wrap items-center justify-between gap-2 px-4 py-3"
          style={{ borderBottom: "1px solid var(--usage-card-border, var(--mote-border))" }}
        >
          <div className="flex items-center gap-2">
            <span className="text-[14px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
              模型参考单价（每百万 Token / USD）
            </span>
            {pricing && (
              <span className="text-[11px] tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
                {pricing.status === "live" ? "实时同步" : "内置快照"} · {pricing.checkedAt.slice(0, 10)}
              </span>
            )}
          </div>

          <div className="flex items-center gap-2">
            {showPromoToggle && (
              <div
                className="inline-flex items-center gap-0.5 rounded-full p-[2px]"
                style={{
                  backgroundColor: "var(--usage-pill-track, var(--mote-surface-subtle))",
                  border: "1px solid var(--usage-card-border, var(--mote-border))",
                }}
              >
                {(
                  [
                    { id: "standard", label: "标准价" },
                    { id: "promo", label: "促销价" },
                  ] as const
                ).map((opt) => {
                  const active = pricingMode === opt.id;
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => onChangePricingMode(opt.id)}
                      className="h-[24px] rounded-full px-2.5 text-[11.5px] cursor-pointer transition-colors"
                      style={{
                        fontWeight: active ? 500 : 400,
                        backgroundColor: active ? "var(--usage-pill-active, var(--mote-surface))" : "transparent",
                        color: active ? "var(--mote-text-primary)" : "var(--mote-text-secondary)",
                        boxShadow: active ? "var(--mote-shadow-pill)" : "none",
                      }}
                    >
                      {opt.label}
                    </button>
                  );
                })}
              </div>
            )}
            <MoteButton
              size="sm"
              variant="secondary"
              disabled={refreshingPricing}
              icon={<RefreshCw size={12} className={refreshingPricing ? "animate-spin" : ""} />}
              onClick={onRefreshPricing}
            >
              同步价格/汇率
            </MoteButton>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left text-[13px] tabular-nums">
            <thead>
              <tr
                className="h-9 text-[12px]"
                style={{
                  color: "var(--mote-text-tertiary)",
                  borderBottom: "1px solid var(--usage-card-border, var(--mote-border))",
                }}
              >
                <th className="px-4 font-normal">模型标识</th>
                <th className="px-3 text-right font-normal">未缓存输入</th>
                <th className="px-3 text-right font-normal">缓存读取</th>
                <th className="px-3 text-right font-normal">输出（含思考）</th>
                <th className="px-4 text-right font-normal">备注</th>
              </tr>
            </thead>
            <tbody>
              {(pricing?.rates ?? []).map((r) => {
                const useNext = pricingMode === "standard" && Boolean(r.until && r.nextInput);
                const inp = useNext ? (r.nextInput ?? r.input) : r.input;
                const cache = useNext ? (r.nextCache ?? r.cache) : r.cache;
                const out = useNext ? (r.nextOutput ?? r.output) : r.output;
                return (
                  <tr
                    key={r.model}
                    className="h-11 border-b transition-colors last:border-b-0 hover:bg-[var(--mote-surface-subtle)]"
                    style={{ borderColor: "var(--usage-card-border, var(--mote-border))" }}
                  >
                    <td className="px-4 font-medium" style={{ color: "var(--mote-text-primary)" }}>
                      {r.model}
                    </td>
                    <td className="px-3 text-right" style={{ color: "var(--mote-text-secondary)" }}>
                      ${inp.toFixed(2)}
                    </td>
                    <td
                      className="px-3 text-right"
                      style={{ color: "var(--usage-success-text, var(--mote-success))" }}
                    >
                      ${cache.toFixed(3)}
                    </td>
                    <td className="px-3 text-right" style={{ color: "var(--mote-text-primary)" }}>
                      ${out.toFixed(2)}
                    </td>
                    <td className="px-4 text-right text-[11.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
                      {r.until ? `促销期至 ${r.until}` : r.cacheWrite ? `缓存写入 $${r.cacheWrite}` : "标准计费"}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
};
