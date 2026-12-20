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
import type { ZedPayload, ZedQuota } from "./types";

function formatCents(cents?: number): string {
  return `$${((cents ?? 0) / 100).toFixed(2)}`;
}

export const ZedDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<ZedPayload, ZedQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.plan || p.planRaw || "FREE").toUpperCase();

  return (
    <div className="flex flex-col gap-3 text-xs">
      <div className="grid grid-cols-2 gap-2">
        <div className="rounded-[9px] p-2.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("zed:detail.username")}
          </div>
          <div className="mt-0.5 truncate font-semibold">
            {maskIdentity(p.githubLogin || account.identity, privacyMode)}
          </div>
        </div>
        <div className="rounded-[9px] p-2.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("zed:detail.plan")}
          </div>
          <div className="mt-0.5 flex items-center gap-1.5">
            <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
            {p.hasOverdueInvoices ? <MoteHaloBadge tone="danger">{t("zed:detail.overdue")}</MoteHaloBadge> : null}
          </div>
        </div>
      </div>

      {q?.hasTokenSpend ? (
        <div className="flex flex-col gap-1.5 rounded-[10px] p-3" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="flex items-center justify-between text-[11px]">
            <span className="font-semibold">Token Spend</span>
            <span className="font-mono tabular-nums">
              {t("zed:detail.tokenSpendValue", {
                used: formatCents(q.tokenSpendUsedCents),
                limit: formatCents(q.tokenSpendLimitCents),
                remaining: formatCents(q.tokenSpendRemainingCents),
              })}
            </span>
          </div>
          <MoteHaloProgressBar percent={q.tokenSpendPercent} tone={quotaTone(q.tokenSpendPercent)} height={6} />
        </div>
      ) : null}

      {q?.hasEditPredictions ? (
        <div className="flex flex-col gap-1.5 rounded-[10px] p-3" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="flex items-center justify-between text-[11px]">
            <span className="font-semibold">Edit Predictions</span>
            <span className="font-mono tabular-nums">
              {q.editPredictionsUnlimited
                ? t("zed:detail.editPredictionsUnlimited", { used: q.editPredictionsUsed ?? 0 })
                : t("zed:detail.editPredictionsLimited", {
                    used: q.editPredictionsUsed ?? 0,
                    limit: q.editPredictionsLimitRaw || "--",
                    pct: q.editPredictionsPercent,
                  })}
            </span>
          </div>
          <MoteHaloProgressBar
            percent={q.editPredictionsUnlimited ? 100 : q.editPredictionsPercent}
            tone={q.editPredictionsUnlimited ? "success" : quotaTone(q.editPredictionsPercent)}
            height={6}
          />
        </div>
      ) : null}

      <div className="grid grid-cols-2 gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <div>{t("zed:detail.userId", { id: p.userId || "--" })}</div>
        <div>
          {t("zed:detail.billingEnd", { time: q?.billingPeriodEndMs ? formatShortDateTime(q.billingPeriodEndMs) : "--" })}
        </div>
      </div>
    </div>
  );
};
