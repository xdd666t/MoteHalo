import "./locales/zh-CN";
import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCredits,
  formatRemainingDuration,
  formatShortDateTime,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { DetailMetaRow } from "@motehalo/ai-workbench";
import { formatTraeVariantLabel, formatUSD, isTraeCNVariant } from "./traeHelpers";
import type { TraePayload, TraeQuota } from "./types";

export const TraeDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<TraePayload, TraeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, nowMs } = ctx;
  const p = account.payload ?? { variant: "trae_cn" };
  const q = account.quota;
  const variant = p.variant || account.partitionKey || "trae_cn";
  const resetAt = q?.resetAt || q?.nextBillingAt || p.planResetAt;
  const pct = q?.creditsUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;

  return (
    <div className="flex flex-col gap-3">
      <div
        className="flex flex-col gap-1.5 rounded-[11px] p-3"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <DetailMetaRow
          label={t("trae:detail.variantChannel")}
          value={`${formatTraeVariantLabel(variant)} (${variant})`}
        />
        <DetailMetaRow label={t("trae:detail.region")} value={p.region} />
        <DetailMetaRow label={t("trae:detail.plan")} value={(q?.planLabel || p.planType || "--").toUpperCase()} />
        <DetailMetaRow label={t("trae:detail.billingModel")} value={q?.usageModel} />
        <DetailMetaRow label="User ID" value={p.userId} />
        <DetailMetaRow label={t("trae:detail.lastRefreshed")} value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label={t("trae:detail.lastSwitched")} value={formatShortDateTime(account.lastSwitchedAt)} />
      </div>

      {q && (q.hasUsage || q.creditsUnlimited) && (
        <div
          className="flex flex-col gap-2 rounded-[11px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between text-xs font-semibold">
            <span>{t(q.creditsUnlimited ? "trae:detail.unlimitedPlan" : "trae:detail.remainingQuota")}</span>
            <span className="font-mono tabular-nums">{pct}%</span>
          </div>
          <MoteHaloProgressBar
            percent={pct}
            tone={q.creditsUnlimited ? "success" : quotaTone(pct)}
            height={5}
          />
          <div className="flex flex-col gap-1 pt-1">
            {q.usageModel === "credits" && (
              <DetailMetaRow
                label={t("trae:detail.creditsBreakdown")}
                value={t("trae:detail.creditsSummary", {
                  remaining: formatCredits(q.creditsRemaining),
                  total: formatCredits(q.creditsLimit),
                  used: formatCredits(q.creditsUsed),
                })}
              />
            )}
            {q.usageModel === "fast_request" && (
              <DetailMetaRow
                label={t("trae:detail.fastRequest")}
                value={t("trae:detail.creditsSummary", {
                  remaining: formatCredits(
                    q.fastRequestAvailable ?? Math.max(0, (q.fastRequestLimit ?? 0) - (q.fastRequestUsed ?? 0)),
                  ),
                  total: formatCredits(q.fastRequestLimit),
                  used: formatCredits(q.fastRequestUsed),
                })}
              />
            )}
            {q.usageModel === "usd" && (
              <>
                <DetailMetaRow
                  label={t("trae:detail.usdTotal")}
                  value={t("trae:detail.usdSummary", {
                    spent: formatUSD(q.spentUsd),
                    total: formatUSD(q.totalUsd),
                  })}
                />
                {(q.basicQuota ?? 0) > 0 && (
                  <DetailMetaRow
                    label={t("trae:detail.basicQuota")}
                    value={`${formatUSD(q.basicUsage)} / ${formatUSD(q.basicQuota)}`}
                  />
                )}
                {(q.bonusQuota ?? 0) > 0 && (
                  <DetailMetaRow
                    label={t("trae:detail.bonusQuota")}
                    value={`${formatUSD(q.bonusUsage)} / ${formatUSD(q.bonusQuota)}`}
                  />
                )}
                {q.payAsYouGoOpen && (
                  <DetailMetaRow
                    label={t("trae:detail.payg")}
                    value={t("trae:detail.paygEnabled", { value: formatUSD(q.payAsYouGoUsd) })}
                  />
                )}
              </>
            )}
            {resetAt && resetAt > nowMs ? (
              <DetailMetaRow
                label={t("trae:detail.nextReset")}
                value={`${formatShortDateTime(resetAt)} (${formatRemainingDuration(resetAt, nowMs)})`}
              />
            ) : null}
          </div>
        </div>
      )}

      {isTraeCNVariant(variant) && p.checkin && (
        <div
          className="flex flex-col gap-1.5 rounded-[11px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between text-xs font-semibold">
            <span>{t("trae:detail.cnCheckinTitle")}</span>
            <MoteHaloBadge tone={p.checkin.checkedInToday ? "success" : "neutral"}>
              {t(p.checkin.checkedInToday ? "trae:detail.checkedInToday" : "trae:detail.pendingCheckin")}
            </MoteHaloBadge>
          </div>
          {p.checkin.totalCredits !== undefined && (
            <DetailMetaRow label={t("trae:detail.totalCheckinCredits")} value={formatCredits(p.checkin.totalCredits)} />
          )}
          <DetailMetaRow label={t("trae:detail.lastCheckin")} value={formatShortDateTime(p.checkin.lastCheckinAt)} />
          <DetailMetaRow label={t("trae:detail.statusNote")} value={p.checkin.lastMessage} />
        </div>
      )}
    </div>
  );
};
