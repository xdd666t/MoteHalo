import "./locales/zh-CN";
import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatShortDateTime,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import type { GrokPayload, GrokQuota } from "./types";

function formatCents(cents?: number): string {
  return `$${((cents ?? 0) / 100).toFixed(2)}`;
}

export const GrokDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<GrokPayload, GrokQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isApiKey = p.authMode === "api_key";
  const plan = isApiKey ? "API KEY" : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();

  return (
    <div className="flex flex-col gap-3 text-xs">
      <div className="grid grid-cols-2 gap-2">
        <div className="rounded-[9px] p-2.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("grok:detail.identity")}
          </div>
          <div className="mt-0.5 truncate font-semibold">
            {maskIdentity(account.displayName || p.email || account.identity, privacyMode)}
          </div>
        </div>
        <div className="rounded-[9px] p-2.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("grok:detail.authAndPlan")}
          </div>
          <div className="mt-0.5 flex items-center gap-1.5">
            <MoteHaloBadge tone={isApiKey ? "neutral" : planBadgeTone(plan)}>{plan}</MoteHaloBadge>
            <MoteHaloBadge tone="neutral">{isApiKey ? "API Key" : "OIDC"}</MoteHaloBadge>
          </div>
        </div>
      </div>

      {isApiKey ? (
        <div className="flex flex-col gap-1.5 rounded-[10px] p-3 text-[11px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div>{t("grok:detail.apiBaseUrl", { url: p.apiBaseUrl || t("grok:detail.officialEndpoint") })}</div>
          <div>{t("grok:detail.modelId", { model: p.apiModel || t("grok:detail.defaultModel") })}</div>
          <div style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("grok:detail.securityNote")}
          </div>
        </div>
      ) : (
        <>
          {q?.hasUsage ? (
            <div className="flex flex-col gap-1.5 rounded-[10px] p-3" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
              <div className="flex items-center justify-between text-[11px]">
                <span className="font-semibold">{t("grok:detail.cycleRemaining")}</span>
                <span className="font-mono font-semibold tabular-nums">{q.remainingPercent}%</span>
              </div>
              <MoteHaloProgressBar percent={q.remainingPercent} tone={quotaTone(q.remainingPercent)} height={6} />
              <div className="grid grid-cols-2 gap-2 pt-1 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                <div>{t("grok:detail.prepaidLabel", { val: q.prepaidBalanceCents !== undefined ? formatCents(q.prepaidBalanceCents) : "--" })}</div>
                <div>
                  {t("grok:detail.onDemandLabel", {
                    val: q.onDemandUsedCents !== undefined
                      ? `${formatCents(q.onDemandUsedCents)} / ${formatCents(q.onDemandCapCents)}`
                      : "--",
                  })}
                </div>
                <div>{t("grok:detail.frequentLabel", { val: q.frequentLimit ? `${q.frequentUsage ?? 0} / ${q.frequentLimit}` : "--" })}</div>
                <div>{t("grok:detail.resetLabel", { val: q.periodEndMs ? formatShortDateTime(q.periodEndMs) : "--" })}</div>
              </div>
              {q.products && q.products.length > 0 ? (
                <div
                  className="mt-1.5 flex flex-col gap-1.5 border-t pt-2"
                  style={{ borderColor: "var(--motehalo-border)" }}
                >
                  <div className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {t("grok:detail.productDetails")}
                  </div>
                  {q.products.map((prod, idx) => {
                    const usedPct =
                      prod.usagePercent !== undefined
                        ? Math.max(0, Math.min(100, Math.round(prod.usagePercent)))
                        : undefined;
                    const remPct = usedPct !== undefined ? Math.max(0, 100 - usedPct) : undefined;
                    return (
                      <div key={`${prod.product}-${idx}`} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 text-[11px]">
                          <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
                            {prod.product}
                          </span>
                          <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                            {prod.used !== undefined && prod.total !== undefined
                              ? `${Math.round(prod.used)} / ${Math.round(prod.total)}`
                              : ""}
                            {usedPct !== undefined
                              ? `${prod.used !== undefined && prod.total !== undefined ? " · " : ""}${t("grok:detail.usedPct", { pct: usedPct })}`
                              : "--"}
                          </span>
                        </div>
                        {remPct !== undefined ? (
                          <MoteHaloProgressBar percent={remPct} tone={quotaTone(remPct)} height={4} />
                        ) : null}
                      </div>
                    );
                  })}
                </div>
              ) : null}
            </div>
          ) : null}
          <div className="grid grid-cols-2 gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <div>{t("grok:detail.principalId", { id: p.principalId || "--" })}</div>
            <div>{t("grok:detail.userId", { id: p.userId || "--" })}</div>
          </div>
        </>
      )}
    </div>
  );
};
