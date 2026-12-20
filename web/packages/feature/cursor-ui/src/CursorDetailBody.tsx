import "./locales/zh-CN";
import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCentsUSD,
  formatRemainingDuration,
  formatShortDateTime,
  planBadgeTone,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { DetailMetaRow } from "@motehalo/ai-workbench";
import type { CursorPayload, CursorQuota } from "./types";

export const CursorDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<CursorPayload, CursorQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const pct = q?.isUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;
  const sandUsage = q?.sandUsage ?? p.sandUsage;

  return (
    <div className="flex flex-col gap-3">
      <div
        className="flex flex-col gap-1.5 rounded-[11px] p-3"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex items-center justify-between pb-1">
          <span className="text-xs font-semibold">{t("cursor:detail.subscriptionTitle")}</span>
          <MoteHaloBadge tone={planBadgeTone(q?.planBadge || p.membershipType)}>
            {q?.planLabel || p.membershipType || "FREE"}
          </MoteHaloBadge>
        </div>
        <DetailMetaRow label={t("cursor:detail.subscriptionStatus")} value={p.subscriptionStatus} />
        <DetailMetaRow
          label={t("cursor:detail.billingMode")}
          value={q?.unifiedBilling ? t("cursor:detail.billingUnified") : t("cursor:detail.billingStandard")}
        />
        <DetailMetaRow label={t("cursor:detail.signUpType")} value={p.signUpType} />
        <DetailMetaRow label="Auth ID" value={p.authId} />
        <DetailMetaRow label={t("cursor:detail.lastRefresh")} value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label={t("cursor:detail.lastSwitch")} value={formatShortDateTime(account.lastSwitchedAt)} />
      </div>

      {q && (
        <div
          className="flex flex-col gap-2 rounded-[11px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between text-xs font-semibold">
            <span>{q.allowancePeriod === "weekly" ? t("cursor:detail.weeklyWindow") : t("cursor:detail.monthlyWindow")}</span>
            <span className="font-mono tabular-nums">
              {q.isUnlimited ? t("cursor:common.unlimited") : q.hasUsage ? t("cursor:common.remainingPct", { pct }) : "--"}
            </span>
          </div>
          {(q.hasUsage || q.isUnlimited) && (
            <MoteHaloProgressBar
              percent={pct}
              tone={q.isUnlimited ? "success" : quotaTone(pct)}
              height={5}
            />
          )}
          {q.planLimitCents !== undefined && (
            <DetailMetaRow
              label={t("cursor:detail.planUsage")}
              value={`${formatCentsUSD(q.planUsedCents)} / ${formatCentsUSD(q.planLimitCents)}`}
            />
          )}
          {q.autoPercentUsed !== undefined && (
            <DetailMetaRow label={t("cursor:detail.autoUsed")} value={`${Math.round(q.autoPercentUsed)}%`} />
          )}
          {q.apiPercentUsed !== undefined && (
            <DetailMetaRow label={t("cursor:detail.apiUsed")} value={`${Math.round(q.apiPercentUsed)}%`} />
          )}
          {q.onDemandUsedCents !== undefined && (
            <DetailMetaRow
              label={t("cursor:detail.personalOnDemand")}
              value={`${formatCentsUSD(q.onDemandUsedCents)}${q.onDemandLimitCents ? ` / ${formatCentsUSD(q.onDemandLimitCents)}` : ""}`}
            />
          )}
          {q.teamOnDemandUsedCents !== undefined && (
            <DetailMetaRow
              label={t("cursor:detail.teamOnDemand")}
              value={`${formatCentsUSD(q.teamOnDemandUsedCents)}${q.teamOnDemandLimitCents ? ` / ${formatCentsUSD(q.teamOnDemandLimitCents)}` : ""}`}
            />
          )}
          {q.credits?.balanceCents !== undefined && (
            <DetailMetaRow
              label={t("cursor:detail.walletBalance")}
              value={`${formatCentsUSD(q.credits.balanceCents)}${q.credits.monthlyUsedCents !== undefined ? t("cursor:detail.walletMonthlyUsed", { amount: formatCentsUSD(q.credits.monthlyUsedCents) }) : ""}`}
            />
          )}
          {sandUsage && (
            <DetailMetaRow
              label={t("cursor:detail.sandUsage")}
              value={`${t("cursor:detail.sandValue", { pct: Math.round(sandUsage.percentUsed) })}${sandUsage.stale ? t("cursor:detail.sandStale") : ""}`}
            />
          )}
          {q.allowanceResetAt && q.allowanceResetAt > nowMs ? (
            <DetailMetaRow
              label={t("cursor:detail.windowReset")}
              value={`${formatShortDateTime(q.allowanceResetAt)} (${formatRemainingDuration(q.allowanceResetAt, nowMs)})`}
            />
          ) : null}
        </div>
      )}
    </div>
  );
};
