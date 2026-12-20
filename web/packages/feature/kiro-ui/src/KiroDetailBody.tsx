import "./locales/zh-CN";
import React from "react";
import { Ban } from "lucide-react";
import { MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCredits,
  formatRemainingDuration,
  formatShortDateTime,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { DetailMetaRow } from "@motehalo/ai-workbench";
import type { KiroPayload, KiroQuota } from "./types";

export const KiroDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<KiroPayload, KiroQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isBanned = account.status === "banned" || account.status === "disabled";

  return (
    <div className="flex flex-col gap-3">
      {isBanned && (
        <div
          className="flex items-center gap-2 rounded-[10px] px-3 py-2 text-xs font-medium"
          style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger)" }}
        >
          <Ban size={14} className="shrink-0" />
          <span>
            {p.statusReason || t("kiro:detail.bannedBanner")}
          </span>
        </div>
      )}
      <div
        className="flex flex-col gap-1.5 rounded-[11px] p-3"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <DetailMetaRow
          label={t("kiro:detail.authMethod")}
          value={`${p.loginProvider || "--"} (${p.authMethod || "--"})`}
        />
        <DetailMetaRow label={t("kiro:detail.plan")} value={q?.planName || q?.planTier || "--"} />
        <DetailMetaRow label="AWS Region" value={p.idcRegion} />
        <DetailMetaRow label="Issuer / Start URL" value={p.issuerUrl} />
        <DetailMetaRow label="Client ID" value={p.clientId} />
        <DetailMetaRow label="User ID" value={p.userId} />
        <DetailMetaRow label={t("kiro:detail.lastRefresh")} value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label={t("kiro:detail.lastSwitch")} value={formatShortDateTime(account.lastSwitchedAt)} />
      </div>

      {q && q.hasCredits && (
        <div
          className="flex flex-col gap-2 rounded-[11px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between text-xs font-semibold">
            <span>Prompt Credits</span>
            <span className="font-mono tabular-nums">
              {formatCredits(q.creditsRemaining)} / {formatCredits(q.creditsTotal)} (
              {q.remainingPercent}%)
            </span>
          </div>
          <MoteHaloProgressBar
            percent={q.remainingPercent}
            tone={quotaTone(q.remainingPercent)}
            height={5}
          />
          {q.hasBonus && (
            <DetailMetaRow
              label="Bonus / Trial"
              value={`${t("kiro:detail.bonusValue", { rem: formatCredits(q.bonusRemaining), total: formatCredits(q.bonusTotal) })}${q.bonusExpireDays ? t("kiro:detail.bonusDays", { days: q.bonusExpireDays }) : ""}`}
            />
          )}
          {q.usageResetAt && q.usageResetAt > nowMs ? (
            <DetailMetaRow
              label={t("kiro:detail.nextReset")}
              value={`${formatShortDateTime(q.usageResetAt)} (${formatRemainingDuration(q.usageResetAt, nowMs)})`}
            />
          ) : null}
          {q.breakdowns && q.breakdowns.length > 1 ? (
            <div
              className="mt-1 flex flex-col gap-1.5 border-t pt-2"
              style={{ borderColor: "var(--motehalo-border)" }}
            >
              <div className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("kiro:detail.breakdownsTitle", { count: q.breakdowns.length })}
              </div>
              {q.breakdowns.map((item, idx) => (
                <div key={`${item.key}-${idx}`} className="flex flex-col gap-1">
                  <div className="flex items-center justify-between gap-2 text-[11px]">
                    <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {item.displayName || item.key}
                    </span>
                    <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {formatCredits(item.remaining)} / {formatCredits(item.total)} ({item.percentage}%)
                    </span>
                  </div>
                  <MoteHaloProgressBar percent={item.percentage} tone={quotaTone(item.percentage)} height={4} />
                </div>
              ))}
            </div>
          ) : null}
        </div>
      )}
    </div>
  );
};
