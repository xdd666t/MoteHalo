import React from "react";
import { Coins, History } from "lucide-react";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCredits,
  formatCreditUnitRate,
  formatUsageDateTime,
  type CreditsDeltaEntry,
} from "@motehalo/ai-sdk";

export const BucketCreditsInlineBar: React.FC<{
  readonly creditsUsed: number;
  readonly creditsTotal: number;
  readonly usdPer100Credits?: number;
  readonly currency: string;
  readonly fxRate: number;
}> = ({ creditsUsed, creditsTotal, usdPer100Credits, currency, fxRate }) => {
  useAppLocale();
  const remaining = Math.max(0, creditsTotal - creditsUsed);
  return (
    <div
      data-testid="usage-bucket-credits-bar"
      className="flex flex-wrap items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-[11px] tabular-nums"
      style={{
        backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
      }}
    >
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
        <span style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("aiUsage:tables.creditsInlineUsed")}{" "}
          <strong className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>{formatCredits(creditsUsed)}</strong>{" "}
          {t("aiUsage:tables.creditsInlineTotal", { total: formatCredits(creditsTotal) })}
        </span>
        <span style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiUsage:tables.creditsInlineRem", { rem: formatCredits(remaining) })}
        </span>
      </div>
      <span
        className="font-mono font-medium"
        style={{
          color:
            usdPer100Credits != null && usdPer100Credits > 0
              ? "var(--usage-primary, var(--motehalo-accent))"
              : "var(--motehalo-text-tertiary)",
        }}
      >
        {usdPer100Credits != null && usdPer100Credits > 0
          ? t("aiUsage:strip.creditRateUnit", { rate: formatCreditUnitRate(usdPer100Credits, currency, fxRate) })
          : t("aiUsage:tables.creditsRatePending")}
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
  readonly className?: string;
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
  className,
}) => {
  useAppLocale();
  const remaining = Math.max(0, creditsTotal - creditsUsed);
  const recent = entries.slice(0, 16);
  const hasRate = usdPer100Credits != null && usdPer100Credits > 0;

  return (
    <div
      data-testid="usage-credits-ledger-card"
      className={`flex flex-col gap-2.5 rounded-[12px] p-3.5 ${className ?? ""}`.trim()}
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--usage-card-border, var(--motehalo-border))",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5">
          <Coins size={13} style={{ color: "var(--usage-primary, var(--motehalo-accent))" }} />
          <span className="text-[13px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("aiUsage:tables.creditsLedgerTitle")}
          </span>
        </div>
        <MoteHaloBadge tone={hasRate ? "accent" : "neutral"}>
          {hasRate
            ? t("aiUsage:strip.creditRateUnit", { rate: formatCreditUnitRate(usdPer100Credits, currency, fxRate) })
            : t("aiUsage:strip.pendingCalibration")}
        </MoteHaloBadge>
      </div>

      <div className="grid grid-cols-3 gap-2 text-[11.5px] tabular-nums">
        <div>
          <div style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:tables.creditsUsedOverTotal")}</div>
          <div className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {formatCredits(creditsUsed)} / {formatCredits(creditsTotal)}
          </div>
        </div>
        <div>
          <div style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:tables.creditsCurrentRem")}</div>
          <div className="font-semibold" style={{ color: "var(--usage-success-text, var(--motehalo-success))" }}>
            {t("aiUsage:tables.creditsRemVal", { val: formatCredits(remaining) })}
          </div>
        </div>
        <div className="text-right">
          <div style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiUsage:tables.creditsBurnRunway")}</div>
          <div style={{ color: "var(--motehalo-text-secondary)" }}>
            {dailyBurnCredits != null && dailyBurnCredits > 0
              ? `${t("aiUsage:tables.creditsBurnVal", { val: formatCredits(dailyBurnCredits) })}${
                  estDaysLeft != null && estDaysLeft > 0
                    ? t("aiUsage:tables.creditsRunwaySuffix", { days: Math.round(estDaysLeft) })
                    : ""
                }`
              : t("aiUsage:tables.creditsPendingAccum")}
          </div>
        </div>
      </div>

      <div
        className="flex min-h-[78px] max-h-[126px] flex-col overflow-y-auto rounded-[8px] px-2.5 py-1.5"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
          border: "1px solid var(--usage-card-border, var(--motehalo-border))",
        }}
      >
        {recent.length === 0 ? (
          <div className="flex flex-1 items-center justify-center gap-1.5 py-4 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <History size={12} />
            <span>{t("aiUsage:tables.creditsEmptyHint")}</span>
          </div>
        ) : (
          recent.map((row) => {
            const rem = Math.max(0, row.creditsTotal - row.creditsUsed);
            const hasDelta = row.deltaCredits > 0;
            return (
              <div
                key={row.id}
                className="flex items-center justify-between gap-2 border-b py-1 text-[11px] tabular-nums last:border-b-0"
                style={{ borderColor: "var(--usage-card-border, var(--motehalo-border))" }}
              >
                <span className="truncate font-mono" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {formatUsageDateTime(row.timestampMs, false)}
                </span>
                <div className="flex shrink-0 items-center gap-2.5">
                  <span
                    className="font-mono font-medium"
                    style={{
                      color: hasDelta ? "var(--usage-primary, var(--motehalo-accent))" : "var(--motehalo-text-tertiary)",
                    }}
                  >
                    {hasDelta
                      ? t("aiUsage:tables.creditsDelta", { val: formatCredits(row.deltaCredits) })
                      : t("aiUsage:tables.creditsSnapshotAnchor")}
                  </span>
                  <span className="font-mono text-[10.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {t("aiUsage:tables.creditsInlineRem", { rem: formatCredits(rem) })}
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
