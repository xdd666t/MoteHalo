import "../locales/zh-CN";
import React from "react";
import { MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatLiveQuotaTooltip,
  formatShortDateTime,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { DetailMetaRow } from "@motehalo/ai-workbench";
import {
  getCodexSubscriptionInfo,
  getCodexWindowLabels,
  getEffectiveCodexQuota,
  isCodexPaidAccountActive,
} from "../codexHelpers";
import type { CodexPayload, CodexQuota } from "../types";

export const CodexDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<CodexPayload, CodexQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const eff = getEffectiveCodexQuota(q, nowMs);
  const winLabels = getCodexWindowLabels(q, nowMs);
  const subInfo = getCodexSubscriptionInfo(
    p.subscriptionActiveUntil,
    nowMs,
    isCodexPaidAccountActive(account),
  );
  const subDetailValue = subInfo
    ? `${subInfo.dateText} (${
        subInfo.tone === "expired"
          ? t("codex:helpers.expired")
          : subInfo.tone === "stale"
            ? t("codex:detail.subPendingSync")
            : t("codex:detail.subRemaining", { label: subInfo.shortLabel })
      })`
    : p.subscriptionActiveUntil?.slice(0, 19);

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
          label={t("codex:detail.authMode")}
          value={p.authMode === "apikey" ? "API Key" : "ChatGPT OAuth"}
        />
        <DetailMetaRow label={t("codex:detail.planType")} value={(p.planType || "--").toUpperCase()} />
        <DetailMetaRow label={t("codex:detail.workspaceName")} value={p.accountName} />
        <DetailMetaRow label={t("codex:detail.accountStructure")} value={p.accountStructure} />
        <DetailMetaRow label={t("codex:detail.subscriptionUntil")} value={subDetailValue} />
        <DetailMetaRow label="Account ID" value={p.accountId} />
        <DetailMetaRow label="Organization ID" value={p.organizationId} />
        <DetailMetaRow label="API Base URL" value={p.apiBaseUrl} />
        <DetailMetaRow label={t("codex:detail.defaultModel")} value={p.apiModel} />
        <DetailMetaRow
          label={t("codex:detail.tokenGeneration")}
          value={p.tokenGeneration ? `v${p.tokenGeneration}` : undefined}
        />
        <DetailMetaRow label={t("codex:detail.lastRefreshed")} value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label={t("codex:detail.lastSwitched")} value={formatShortDateTime(account.lastSwitchedAt)} />
      </div>

      {q && eff && (
        <div className={eff.hourly && eff.weekly ? "grid grid-cols-2 gap-2.5" : "grid grid-cols-1 gap-2.5"}>
          {eff.hourly && (
            <div
              className="rounded-[10px] p-3"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            >
              <div className="flex justify-between text-xs font-semibold">
                <span>{winLabels.hourlyFull}</span>
                <span className="font-mono tabular-nums">{eff.hourly.percentage}%</span>
              </div>
              <div className="my-1.5">
                <MoteHaloProgressBar
                  percent={eff.hourly.percentage}
                  tone={quotaTone(eff.hourly.percentage)}
                  height={5}
                />
              </div>
              <div className="font-sans text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {eff.hourly.resetLabel}
              </div>
              {formatLiveQuotaTooltip(eff.hourly.live) && (
                <div
                  className="mt-1 text-[10px] leading-4"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  {formatLiveQuotaTooltip(eff.hourly.live)}
                </div>
              )}
            </div>
          )}
          {eff.weekly && (
            <div
              className="rounded-[10px] p-3"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            >
              <div className="flex justify-between text-xs font-semibold">
                <span>{winLabels.weeklyFull}</span>
                <span className="font-mono tabular-nums">{eff.weekly.percentage}%</span>
              </div>
              <div className="my-1.5">
                <MoteHaloProgressBar
                  percent={eff.weekly.percentage}
                  tone={quotaTone(eff.weekly.percentage)}
                  height={5}
                />
              </div>
              <div className="font-sans text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {eff.weekly.resetLabel}
              </div>
              {formatLiveQuotaTooltip(eff.weekly.live) && (
                <div
                  className="mt-1 text-[10px] leading-4"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  {formatLiveQuotaTooltip(eff.weekly.live)}
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
