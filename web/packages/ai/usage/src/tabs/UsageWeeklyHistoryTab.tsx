import React, { useMemo } from "react";
import { AlertTriangle, ShieldCheck } from "lucide-react";
import { MoteHaloBadge, MoteHaloSelect } from "@motehalo/core-design-system";
import {
  formatCreditUnitRate,
  formatUsageMoney,
  maskIdentity,
  type OfficialQuotaShiftEvent,
  type WeeklyBudgetHistoryEntry,
} from "@motehalo/ai-sdk";
import {
  WeeklyHistoryArchiveTable,
  WeeklyHistoryShiftsSection,
  WeeklyHistoryTrendChart,
} from "./UsageWeeklyHistoryParts";

export interface UsageWeeklyHistoryTabProps {
  readonly entries: readonly WeeklyBudgetHistoryEntry[];
  readonly officialShifts: readonly OfficialQuotaShiftEvent[];
  readonly availableAccounts: readonly string[];
  readonly accountEmail: string;
  readonly currency: string;
  readonly fxRate: number;
  readonly privacyMode: boolean;
  readonly loading?: boolean;
  readonly onChangeAccount: (email: string) => void;
}

export const UsageWeeklyHistoryTab: React.FC<UsageWeeklyHistoryTabProps> = ({
  entries,
  officialShifts,
  availableAccounts,
  accountEmail,
  currency,
  fxRate,
  privacyMode,
  loading = false,
  onChangeAccount,
}) => {
  const chronological = useMemo(
    () => [...entries].sort((a, b) => a.resetTimeMs - b.resetTimeMs),
    [entries],
  );

  const hasCreditUnit = useMemo(
    () => chronological.some((e) => (e.usdPer100Credits ?? 0) > 0),
    [chronological],
  );

  const stats = useMemo(() => {
    if (chronological.length === 0) return { latest: 0, min: 0, max: 0, avg: 0, totalCoveragePct: 0 };
    let minV = Number.POSITIVE_INFINITY;
    let maxV = 0;
    let sumV = 0;
    let countV = 0;
    let sumCov = 0;
    for (const e of chronological) {
      const v = hasCreditUnit
        ? (e.usdPer100Credits ?? 0)
        : e.impliedBudgetUsd > 0
          ? e.impliedBudgetUsd
          : e.finalBudgetUsd;
      if (v > 0) {
        minV = Math.min(minV, v);
        maxV = Math.max(maxV, v);
        sumV += v;
        countV++;
      }
      sumCov += e.cleanDeltaFraction * 100;
    }
    const last = chronological[chronological.length - 1];
    const latest = hasCreditUnit
      ? (last?.usdPer100Credits ?? 0)
      : last
        ? (last.finalBudgetUsd || last.impliedBudgetUsd)
        : 0;
    return {
      latest,
      min: Number.isFinite(minV) ? minV : 0,
      max: maxV,
      avg: countV > 0 ? sumV / countV : 0,
      totalCoveragePct: sumCov,
    };
  }, [chronological, hasCreditUnit]);

  const formatMetricVal = (v: number) =>
    hasCreditUnit ? formatCreditUnitRate(v, currency, fxRate) : formatUsageMoney(v, currency, fxRate, true);

  const cardStyle: React.CSSProperties = {
    backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
    border: "1px solid var(--usage-card-border, var(--motehalo-border))",
  };

  if (loading && entries.length === 0 && officialShifts.length === 0) {
    return (
      <div className="flex flex-col gap-4">
        <div className="h-[196px] animate-pulse rounded-[14px]" style={{ backgroundColor: "var(--usage-cell-empty, var(--motehalo-surface-subtle))" }} />
        <div className="h-[164px] animate-pulse rounded-[14px]" style={{ backgroundColor: "var(--usage-cell-empty, var(--motehalo-surface-subtle))" }} />
      </div>
    );
  }

  return (
    <div data-testid="usage-weekly-history-tab" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2.5">
          <MoteHaloSelect
            compact
            aria-label="周额走势筛选账号"
            data-testid="weekly-history-account-select"
            value={accountEmail || "all"}
            onValueChange={onChangeAccount}
            className="h-[34px] w-auto min-w-[148px] max-w-[260px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
            style={cardStyle}
          >
            <option value="all">全部账号</option>
            {availableAccounts.map((email) => (
              <option key={email} value={email}>{maskIdentity(email, privacyMode)}</option>
            ))}
          </MoteHaloSelect>
          <span className="text-[12px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            按自然重置周期归档最近 52 周实测记录，支持 WebDAV / 备份轻量跨机同步
          </span>
        </div>
        <MoteHaloBadge tone={officialShifts.length > 0 ? "warning" : "success"}>
          {officialShifts.length > 0 ? `检测到 ${officialShifts.length} 次疑似官方额度变动` : "同套餐口径暂未检测到官方暗改"}
        </MoteHaloBadge>
      </div>

      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {hasCreditUnit ? "最新每 100 积分折算价" : "最新稳态周额"}
          </span>
          <span data-testid="weekly-history-latest-budget" className="text-[20px] font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {stats.latest > 0 ? `≈${formatMetricVal(stats.latest)}` : "--"}
          </span>
        </div>
        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {hasCreditUnit ? "每 100 积分历史区间" : "历史实测区间"}
          </span>
          <span className="text-[16px] font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {stats.max > 0 ? `${formatMetricVal(stats.min)} ~ ${formatMetricVal(stats.max)}` : "--"}
          </span>
        </div>
        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>已归档周期 / 累计纯净样本</span>
          <span className="text-[16px] font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {entries.length} 周 · {stats.totalCoveragePct.toFixed(0)}%
          </span>
        </div>
        <div className="flex flex-col gap-1 rounded-[12px] px-3.5 py-3" style={cardStyle}>
          <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>疑似官方暗改留痕</span>
          <span
            className="inline-flex items-center gap-1.5 text-[16px] font-semibold tabular-nums"
            style={{ color: officialShifts.length > 0 ? "var(--motehalo-warning)" : "var(--usage-success-text, var(--motehalo-success))" }}
          >
            {officialShifts.length > 0 ? <AlertTriangle size={15} /> : <ShieldCheck size={15} />}
            <span>{officialShifts.length > 0 ? `${officialShifts.length} 次变动` : "保持稳定"}</span>
          </span>
        </div>
      </div>

      {officialShifts.length > 0 && (
        <WeeklyHistoryShiftsSection
          officialShifts={officialShifts}
          currency={currency}
          fxRate={fxRate}
          privacyMode={privacyMode}
          cardStyle={cardStyle}
        />
      )}

      <WeeklyHistoryTrendChart
        chronological={chronological}
        hasCreditUnit={hasCreditUnit}
        maxBudget={stats.max}
        avgBudget={stats.avg}
        currency={currency}
        fxRate={fxRate}
        cardStyle={cardStyle}
      />

      <WeeklyHistoryArchiveTable
        entries={entries}
        hasCreditUnit={hasCreditUnit}
        accountEmail={accountEmail}
        currency={currency}
        fxRate={fxRate}
        privacyMode={privacyMode}
        cardStyle={cardStyle}
      />
    </div>
  );
};
