import React from "react";
import { RefreshCw } from "lucide-react";
import { MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { PricingState } from "@motehalo/ai-sdk";

export interface UsageModelPricingCardProps {
  readonly pricing: PricingState | null;
  readonly refreshingPricing: boolean;
  readonly pricingMode: "standard" | "promo" | string;
  readonly showPromoToggle?: boolean;
  readonly onRefreshPricing: () => void;
  readonly onChangePricingMode: (mode: "standard" | "promo") => void;
}

export const UsageModelPricingCard: React.FC<UsageModelPricingCardProps> = ({
  pricing,
  refreshingPricing,
  pricingMode,
  showPromoToggle = false,
  onRefreshPricing,
  onChangePricingMode,
}) => {
  useAppLocale();
  return (
  <div
    className="overflow-hidden rounded-[14px]"
    style={{
      backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
      border: "1px solid var(--usage-card-border, var(--motehalo-border))",
    }}
  >
    <div
      className="flex flex-wrap items-center justify-between gap-2 px-4 py-3"
      style={{ borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))" }}
    >
      <div className="flex items-center gap-2">
        <span className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("aiUsage:tables.pricingTitle")}
        </span>
        {pricing && (
          <span className="text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {pricing.status === "live" ? t("aiUsage:tables.pricingLive") : t("aiUsage:tables.pricingSnapshot")} · {pricing.checkedAt.slice(0, 10)}
          </span>
        )}
      </div>

      <div className="flex items-center gap-2">
        {showPromoToggle && (
          <div
            className="inline-flex items-center gap-0.5 rounded-full p-[2px]"
            style={{
              backgroundColor: "var(--usage-pill-track, var(--motehalo-surface-subtle))",
              border: "1px solid var(--usage-card-border, var(--motehalo-border))",
            }}
          >
            {(
              [
                { id: "standard", label: t("aiUsage:tables.modeStandard") },
                { id: "promo", label: t("aiUsage:tables.modePromo") },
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
                    backgroundColor: active ? "var(--usage-pill-active, var(--motehalo-surface))" : "transparent",
                    color: active ? "var(--motehalo-text-primary)" : "var(--motehalo-text-secondary)",
                    boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
                  }}
                >
                  {opt.label}
                </button>
              );
            })}
          </div>
        )}
        <MoteHaloButton
          size="sm"
          variant="secondary"
          disabled={refreshingPricing}
          icon={<RefreshCw size={12} className={refreshingPricing ? "animate-spin" : ""} />}
          onClick={onRefreshPricing}
        >
          {t("aiUsage:tables.syncPricingBtn")}
        </MoteHaloButton>
      </div>
    </div>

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
            <th className="px-4 font-normal">{t("aiUsage:tables.colModelId")}</th>
            <th className="px-3 text-right font-normal">{t("aiUsage:tables.colUncachedInput")}</th>
            <th className="px-3 text-right font-normal">{t("aiUsage:tables.colCacheRead")}</th>
            <th className="px-3 text-right font-normal">{t("aiUsage:tables.colOutputThinking")}</th>
            <th className="px-4 text-right font-normal">{t("aiUsage:tables.colNote")}</th>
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
                className="h-11 border-b transition-colors last:border-b-0 hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ borderColor: "var(--usage-card-border, var(--motehalo-border))" }}
              >
                <td className="px-4 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                  {r.model}
                </td>
                <td className="px-3 text-right" style={{ color: "var(--motehalo-text-secondary)" }}>
                  ${inp.toFixed(2)}
                </td>
                <td
                  className="px-3 text-right"
                  style={{ color: "var(--usage-success-text, var(--motehalo-success))" }}
                >
                  ${cache.toFixed(3)}
                </td>
                <td className="px-3 text-right" style={{ color: "var(--motehalo-text-primary)" }}>
                  ${out.toFixed(2)}
                </td>
                <td className="px-4 text-right text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {r.until
                    ? t("aiUsage:tables.promoUntil", { date: r.until })
                    : r.cacheWrite
                      ? t("aiUsage:tables.cacheWritePrice", { price: r.cacheWrite })
                      : t("aiUsage:tables.standardBilling")}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  </div>
  );
};
