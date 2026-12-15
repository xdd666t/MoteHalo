import React from "react";
import { Coins, History } from "lucide-react";
import { MoteBadge } from "@mote/core-design-system";
import {
  formatCredits,
  formatCreditUnitRate,
  formatUsageDateTime,
  type CreditsDeltaEntry,
} from "@mote/ai-sdk";

export const BucketCreditsInlineBar: React.FC<{
  readonly creditsUsed: number;
  readonly creditsTotal: number;
  readonly usdPer100Credits?: number;
  readonly currency: string;
  readonly fxRate: number;
}> = ({ creditsUsed, creditsTotal, usdPer100Credits, currency, fxRate }) => {
  const remaining = Math.max(0, creditsTotal - creditsUsed);
  return (
    <div
      data-testid="usage-bucket-credits-bar"
      className="flex flex-wrap items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-[11px] tabular-nums"
      style={{
        backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
        border: "1px solid var(--usage-card-border, var(--mote-border))",
      }}
    >
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
        <span style={{ color: "var(--mote-text-secondary)" }}>
          已耗 <strong className="font-semibold" style={{ color: "var(--mote-text-primary)" }}>{formatCredits(creditsUsed)}</strong> / {formatCredits(creditsTotal)} 积分
        </span>
        <span style={{ color: "var(--mote-text-tertiary)" }}>
          余 {formatCredits(remaining)}
        </span>
      </div>
      <span
        className="font-mono font-medium"
        style={{
          color:
            usdPer100Credits != null && usdPer100Credits > 0
              ? "var(--usage-primary, var(--mote-accent))"
              : "var(--mote-text-tertiary)",
        }}
      >
        {usdPer100Credits != null && usdPer100Credits > 0
          ? `100 积分 ≈ ${formatCreditUnitRate(usdPer100Credits, currency, fxRate)}`
          : "100 积分待实测校准"}
      </span>
    </div>
  );
};

export interface UsageCreditsLedgerCardProps {
  readonly creditsUsed: number;
  readonly creditsTotal: number;
  readonly usdPer100Credits?: number;
  readonly dailyBurnCredits?: number;
  readonly estDaysLeft?: number;
  readonly entries: readonly CreditsDeltaEntry[];
  readonly currency: string;
  readonly fxRate: number;
}

export const UsageCreditsLedgerCard: React.FC<UsageCreditsLedgerCardProps> = ({
  creditsUsed,
  creditsTotal,
  usdPer100Credits,
  dailyBurnCredits,
  estDaysLeft,
  entries,
  currency,
  fxRate,
}) => {
  const remaining = Math.max(0, creditsTotal - creditsUsed);
  const recent = entries.slice(0, 16);
  const hasRate = usdPer100Credits != null && usdPer100Credits > 0;

  return (
    <div
      data-testid="usage-credits-ledger-card"
      className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--mote-surface-subtle)",
        border: "1px solid var(--usage-card-border, var(--mote-border))",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5">
          <Coins size={13} style={{ color: "var(--usage-primary, var(--mote-accent))" }} />
          <span className="text-[13px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
            积分消耗与扣减流水
          </span>
        </div>
        <MoteBadge tone={hasRate ? "accent" : "neutral"}>
          {hasRate ? `100 积分 ≈ ${formatCreditUnitRate(usdPer100Credits, currency, fxRate)}` : "待实测校准"}
        </MoteBadge>
      </div>

      <div className="grid grid-cols-3 gap-2 text-[11.5px] tabular-nums">
        <div>
          <div style={{ color: "var(--mote-text-tertiary)" }}>已耗 / 总积分</div>
          <div className="font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            {formatCredits(creditsUsed)} / {formatCredits(creditsTotal)}
          </div>
        </div>
        <div>
          <div style={{ color: "var(--mote-text-tertiary)" }}>当前剩余</div>
          <div className="font-semibold" style={{ color: "var(--usage-success-text, var(--mote-success))" }}>
            {formatCredits(remaining)} 积分
          </div>
        </div>
        <div className="text-right">
          <div style={{ color: "var(--mote-text-tertiary)" }}>日均消耗 / 续航</div>
          <div style={{ color: "var(--mote-text-secondary)" }}>
            {dailyBurnCredits != null && dailyBurnCredits > 0
              ? `${formatCredits(dailyBurnCredits)}/天${estDaysLeft != null && estDaysLeft > 0 ? ` · ~${Math.round(estDaysLeft)}天` : ""}`
              : "待刷新积累"}
          </div>
        </div>
      </div>

      <div
        className="flex min-h-[78px] max-h-[126px] flex-col overflow-y-auto rounded-[8px] px-2.5 py-1.5"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--mote-surface))",
          border: "1px solid var(--usage-card-border, var(--mote-border))",
        }}
      >
        {recent.length === 0 ? (
          <div className="flex flex-1 items-center justify-center gap-1.5 py-4 text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
            <History size={12} />
            <span>刷新账号配额后将自动记录真实积分扣减流水</span>
          </div>
        ) : (
          recent.map((row) => {
            const rem = Math.max(0, row.creditsTotal - row.creditsUsed);
            const hasDelta = row.deltaCredits > 0;
            return (
              <div
                key={row.id}
                className="flex items-center justify-between gap-2 border-b py-1 text-[11px] tabular-nums last:border-b-0"
                style={{ borderColor: "var(--usage-card-border, var(--mote-border))" }}
              >
                <span className="truncate font-mono" style={{ color: "var(--mote-text-tertiary)" }}>
                  {formatUsageDateTime(row.timestampMs, false)}
                </span>
                <div className="flex shrink-0 items-center gap-2.5">
                  <span
                    className="font-mono font-medium"
                    style={{
                      color: hasDelta ? "var(--usage-primary, var(--mote-accent))" : "var(--mote-text-tertiary)",
                    }}
                  >
                    {hasDelta ? `-${formatCredits(row.deltaCredits)} 积分` : "快照锚点"}
                  </span>
                  <span className="font-mono text-[10.5px]" style={{ color: "var(--mote-text-secondary)" }}>
                    余 {formatCredits(rem)}
                  </span>
                </div>
              </div>
            );
          })
        )}
      </div>
    </div>
  );
};
