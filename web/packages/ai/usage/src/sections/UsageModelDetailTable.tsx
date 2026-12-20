import React from "react";
import { ArrowUpRight } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  cacheHitColor,
  formatTtftShort,
  formatUsageMoney,
  formatUsageTokens,
  type UsageDashboardResult,
} from "@motehalo/ai-sdk";
import { modelChartColor } from "../components/UsageCharts";
import { formatCompactCount } from "../components/UsageSurfaceTokens";

export interface UsageModelDetailTableProps {
  readonly models: UsageDashboardResult["models"];
  readonly currency: string;
  readonly fxRate: number;
  readonly hasLatencyMetrics?: boolean;
  readonly onDrillDown: (opts: { tab: "requests" | "errors"; modelGroup?: string }) => void;
}

export const UsageModelDetailTable: React.FC<UsageModelDetailTableProps> = ({
  models,
  currency,
  fxRate,
  hasLatencyMetrics = true,
  onDrillDown,
}) => {
  useAppLocale();
  const hasAnyTtft = models.some((m) => m.avgTtftMs != null);
  const hasAnySpeed = models.some((m) => m.avgTps != null || m.peakTps != null);
  const showSpeedCols = hasAnySpeed || hasLatencyMetrics;
  const showTtftCol = hasAnyTtft || (hasLatencyMetrics && !hasAnySpeed);

  return (
  <section
    className="overflow-hidden rounded-[14px]"
    style={{
      backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
      border: "1px solid var(--usage-card-border, var(--motehalo-border))",
    }}
  >
    <div
      className="flex items-center justify-between px-4 py-3"
      style={{ borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))" }}
    >
      <h2 className="text-[14px] font-medium leading-[1.35]" style={{ color: "var(--motehalo-text-primary)" }}>
        {t("aiUsage:tables.modelDetailTitle")}
      </h2>
      <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiUsage:tables.modelDetailHint")}
      </span>
    </div>
    {models.length === 0 ? (
      <div className="py-6 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiUsage:tables.modelDetailEmpty")}
      </div>
    ) : (
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-left text-[13px] tabular-nums">
          <thead>
            <tr
              className="h-9 text-[12px]"
              style={{
                color: "var(--motehalo-text-tertiary)",
                borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))",
              }}
            >
              <th className="px-4 font-normal">{t("aiUsage:tables.colModel")}</th>
              <th className="px-3 text-right font-normal">{t("aiUsage:tables.colRequests")}</th>
              <th className="px-3 text-right font-normal">{t("aiUsage:tables.colTokens")}</th>
              <th className="px-3 text-right font-normal">{t("aiUsage:tables.colCacheHit")}</th>
              <th className={`${showSpeedCols || showTtftCol ? "px-3" : "px-4"} text-right font-normal`}>{t("aiUsage:tables.colCost")}</th>
              {showTtftCol && <th className="px-3 text-right font-normal">{t("aiUsage:tables.colAvgTtft")}</th>}
              {showSpeedCols && (
                <>
                  <th className="px-3 text-right font-normal">{t("aiUsage:tables.colAvgSpeed")}</th>
                  <th className="px-4 text-right font-normal">{t("aiUsage:tables.colPeakSpeed")}</th>
                </>
              )}
            </tr>
          </thead>
          <tbody>
            {models.map((m, idx) => (
              <tr
                key={m.id || idx}
                onClick={() => onDrillDown({ tab: "requests", modelGroup: m.id })}
                className="group h-11 cursor-pointer border-b transition-colors last:border-b-0 hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ borderColor: "var(--usage-card-border, var(--motehalo-border))" }}
              >
                <td className="px-4 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                  <span className="inline-flex items-center gap-2">
                    <span
                      className="h-[7px] w-[7px] shrink-0 rounded-full"
                      style={{
                        backgroundColor: `color-mix(in oklab, ${modelChartColor(idx)} 82%, var(--motehalo-surface))`,
                      }}
                    />
                    <span>{m.id || t("aiUsage:tables.unknownModel")}</span>
                    <ArrowUpRight size={12} className="opacity-35 transition-opacity group-hover:opacity-80" />
                  </span>
                </td>
                <td className="px-3 text-right" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {formatCompactCount(m.requests)}
                </td>
                <td className="px-3 text-right" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {formatUsageTokens(m.tokens)}
                </td>
                <td
                  className="px-3 text-right font-medium"
                  style={{
                    color:
                      m.cacheHitPercent != null && m.cacheHitPercent >= 80
                        ? "var(--usage-success-text, var(--motehalo-success))"
                        : cacheHitColor(m.cacheHitPercent),
                  }}
                >
                  {m.cacheHitPercent != null ? `${m.cacheHitPercent.toFixed(1)}%` : "-"}
                </td>
                <td
                  className={`${showSpeedCols || showTtftCol ? "px-3" : "px-4"} text-right font-medium`}
                  style={{ color: "var(--motehalo-text-primary)" }}
                >
                  {m.costUsd != null ? formatUsageMoney(m.costUsd, currency, fxRate) : "-"}
                </td>
                {showTtftCol && (
                  <td className="px-3 text-right" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {formatTtftShort(m.avgTtftMs)}
                  </td>
                )}
                {showSpeedCols && (
                  <>
                    <td className="px-3 text-right" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {m.avgTps != null ? `${m.avgTps.toFixed(1)} tok/s` : "-"}
                    </td>
                    <td className="px-4 text-right" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {m.peakTps != null ? `${m.peakTps.toFixed(1)} tok/s` : "-"}
                    </td>
                  </>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )}
  </section>
  );
};
