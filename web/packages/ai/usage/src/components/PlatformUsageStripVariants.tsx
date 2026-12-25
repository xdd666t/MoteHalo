import React from "react";
import { Activity, ChevronRight } from "lucide-react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AccountUsageSummary } from "@motehalo/ai-sdk";

function formatCrShort(v: number | null | undefined): string {
  if (v == null || !Number.isFinite(v)) return "0";
  if (Math.abs(v) >= 1000) return `${(v / 1000).toFixed(1)}K`;
  if (Math.abs(v - Math.round(v)) < 0.05) return String(Math.round(v));
  return v.toFixed(1);
}

export function TooltipMetricRow({
  label,
  value,
  sub,
  valueColor,
}: {
  readonly label: string;
  readonly value?: React.ReactNode;
  readonly sub?: React.ReactNode;
  readonly valueColor?: string;
}) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <span className="shrink-0 text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {label}
      </span>
      <span className="flex min-w-0 items-baseline justify-end gap-1.5 text-right font-mono tabular-nums">
        {value != null && (
          <span
            className="shrink-0 whitespace-nowrap text-[11px] font-semibold"
            style={{ color: valueColor ?? "var(--motehalo-text-primary)" }}
          >
            {value}
          </span>
        )}
        {sub ? (
          <span className="truncate text-[10px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            {sub}
          </span>
        ) : null}
      </span>
    </div>
  );
}

export function TooltipCardFooter({ hint }: { readonly hint: string }) {
  return (
    <div
      className="mt-0.5 pt-1.5 text-[10px]"
      style={{ borderTop: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}
    >
      {hint}
    </div>
  );
}

export const CreditsLedgerUsageStrip: React.FC<{
  readonly platformLabel: string;
  readonly summary?: AccountUsageSummary;
  readonly resolvedTestId: string;
  readonly onOpenUsage?: () => void;
}> = ({ platformLabel, summary, resolvedTestId, onOpenUsage }) => {
  useAppLocale();
  const hasCr = summary?.creditsTotal != null && summary.creditsTotal > 0;
  const usedCr = summary?.creditsUsed ?? 0;
  const totalCr = summary?.creditsTotal ?? 0;
  const burn = summary?.dailyBurnCredits;
  const daysLeft = summary?.estDaysLeft;

  const tooltipContent = (
    <div className="flex min-w-[236px] flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("aiUsage:strip.creditsTitle", { name: platformLabel })}
        </span>
        <span
          className="rounded-[5px] px-1.5 py-[1px] font-mono text-[9.5px] font-medium"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
        >
          Credits
        </span>
      </div>
      <div className="flex flex-col gap-1">
        <TooltipMetricRow
          label={t("aiUsage:strip.creditsUsedLabel")}
          value={hasCr ? `${formatCrShort(usedCr)} / ${formatCrShort(totalCr)} Cr` : t("aiUsage:strip.creditsPending")}
          valueColor={hasCr ? "var(--motehalo-text-primary)" : "var(--motehalo-text-tertiary)"}
        />
        {burn != null && burn > 0 && (
          <TooltipMetricRow
            label={t("aiUsage:strip.creditsDailyBurn")}
            value={t("aiUsage:strip.creditsDailyVal", { val: burn.toFixed(1) })}
            sub={daysLeft != null && daysLeft > 0 ? t("aiUsage:strip.creditsDaysLeft", { days: Math.round(daysLeft) }) : undefined}
          />
        )}
      </div>
      <div className="text-[10px] leading-[1.4]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiUsage:strip.creditsNoDetailNote")}
      </div>
      <TooltipCardFooter hint={t("aiUsage:strip.creditsFooterHint")} />
    </div>
  );

  return (
    <MoteHaloTooltip variant="card" content={tooltipContent} maxWidth="min(296px, calc(100vw - 16px))" testId={`${resolvedTestId}-tooltip`}>
      <button
        type="button"
        data-testid={resolvedTestId}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={(e) => { e.stopPropagation(); onOpenUsage?.(); }}
        className="group motehalo-focus-ring flex h-7 w-full items-center justify-between gap-2 rounded-[9px] border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] px-2.5 text-left transition-colors cursor-pointer hover:border-[var(--motehalo-border-strong)] hover:bg-[var(--motehalo-surface-hover)]"
      >
        <span className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap">
          <Activity size={11} className="shrink-0 transition-colors" style={{ color: hasCr && usedCr > 0 ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }} />
          {hasCr ? (
            <>
              <span className="font-mono text-[11px] font-semibold leading-none tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                {formatCrShort(usedCr)} Cr
              </span>
              <span className="truncate font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                / {formatCrShort(totalCr)}
              </span>
            </>
          ) : (
            <span className="truncate font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiUsage:strip.creditsPendingShort")}
            </span>
          )}
        </span>
        <span className="flex shrink-0 items-center gap-1.5 whitespace-nowrap">
          {burn != null && burn > 0 && (
            <span className="font-mono text-[10px] font-medium leading-none tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("aiUsage:strip.creditsDailyShort", { val: burn.toFixed(1) })}
            </span>
          )}
          {daysLeft != null && daysLeft > 0 && (
            <span className="font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiUsage:strip.creditsDaysShort", { days: Math.round(daysLeft) })}
            </span>
          )}
          <ChevronRight size={12} className="shrink-0 opacity-60 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:opacity-100" style={{ color: "var(--motehalo-text-secondary)" }} />
        </span>
      </button>
    </MoteHaloTooltip>
  );
};

export const NoLocalLogsUsageStrip: React.FC<{
  readonly summary?: AccountUsageSummary;
  readonly resolvedTestId: string;
  readonly onOpenUsage?: () => void;
}> = ({ summary, resolvedTestId, onOpenUsage }) => {
  useAppLocale();
  const usedCr = summary?.creditsUsed;
  const totCr = summary?.creditsTotal;
  const tooltipContent = (
    <div className="flex min-w-[236px] flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("aiUsage:strip.noLogsTitle")}
        </span>
        <span
          className="rounded-[5px] px-1.5 py-[1px] text-[9.5px] font-medium"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)", border: "1px solid var(--motehalo-border)" }}
        >
          {t("aiUsage:strip.noLogsBadge")}
        </span>
      </div>
      {usedCr != null && totCr != null && totCr > 0 && (
        <TooltipMetricRow
          label={t("aiUsage:strip.noLogsCreditsLabel")}
          value={t("aiUsage:strip.noLogsCreditsVal", { used: formatCrShort(usedCr), total: formatCrShort(totCr) })}
        />
      )}
      <div className="text-[10.5px] leading-[1.45]" style={{ color: "var(--motehalo-text-secondary)" }}>
        {summary?.syncHint || t("aiUsage:strip.noLogsHintFallback")}
      </div>
      <TooltipCardFooter hint={t("aiUsage:strip.noLogsFooterHint")} />
    </div>
  );
  return (
    <MoteHaloTooltip variant="card" content={tooltipContent} maxWidth="min(296px, calc(100vw - 16px))" testId={`${resolvedTestId}-tooltip`}>
      <button
        type="button"
        data-testid={resolvedTestId}
        onPointerDown={(e) => e.stopPropagation()}
        onClick={(e) => { e.stopPropagation(); onOpenUsage?.(); }}
        className="group motehalo-focus-ring flex h-7 w-full items-center justify-between gap-2 rounded-[9px] border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] px-2.5 text-left transition-colors cursor-pointer hover:border-[var(--motehalo-border-strong)] hover:bg-[var(--motehalo-surface-hover)]"
      >
        <span className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap">
          <Activity size={11} className="shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
          <span className="truncate font-mono text-[10px] leading-none tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {usedCr != null && totCr != null && totCr > 0
              ? t("aiUsage:strip.noLogsCreditsShort", { used: formatCrShort(usedCr), total: formatCrShort(totCr) })
              : t("aiUsage:strip.noLogsEmptyShort")}
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-1 whitespace-nowrap">
          <span className="font-mono text-[10px] leading-none" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiUsage:strip.viewDiagnostics")}
          </span>
          <ChevronRight size={12} className="shrink-0 opacity-60 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:opacity-100" style={{ color: "var(--motehalo-text-secondary)" }} />
        </span>
      </button>
    </MoteHaloTooltip>
  );
};
