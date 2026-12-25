import "./locales/zh-CN";
import React from "react";
import { Copy, ExternalLink } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatLiveQuotaTooltip,
  formatRemainingDuration,
  formatShortDateTime,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { DetailMetaRow } from "@motehalo/ai-workbench";
import {
  detectAntigravityCloudCodeRestriction,
  formatAntigravityTier,
  getAntigravityForbiddenHint,
  getEffectiveAntigravityQuota,
} from "./antigravityHelpers";
import type { AntigravityPayload, AntigravityQuota } from "./types";

export const AntigravityDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<AntigravityPayload, AntigravityQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, nowMs, onOpenExternal, onCopyText } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const effBuckets = getEffectiveAntigravityQuota(q?.buckets, nowMs, { isForbidden: q?.isForbidden }).buckets;
  const models = q?.models ?? [];
  const credits = q?.credits ?? [];

  return (
    <div className="flex flex-col gap-3">
      <div
        className="flex flex-col gap-1.5 rounded-[11px] p-3"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <DetailMetaRow label={t("antigravity:detail.tier")} value={formatAntigravityTier(q?.subscriptionTier)} />
        <DetailMetaRow label="GCP Project ID" value={p.projectId || q?.projectId} />
        <DetailMetaRow label="GCP Terms of Service" value={t(p.isGcpTos || q?.isGcpTos ? "antigravity:detail.yes" : "antigravity:detail.no")} />
        <DetailMetaRow label="Refresh Token" value={t(account.hasCredentials ? "antigravity:detail.encrypted" : "antigravity:detail.missing")} />
        <DetailMetaRow label={t("antigravity:detail.lastRefreshed")} value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label={t("antigravity:detail.lastSwitched")} value={formatShortDateTime(account.lastSwitchedAt)} />
        {p.agyError ? <DetailMetaRow label={t("antigravity:detail.agyDiag")} value={p.agyError} /> : null}
      </div>

      {p.validationUrl ? (
        <div className="flex flex-wrap items-center gap-2">
          {onOpenExternal && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={<ExternalLink size={12} />}
              onClick={() => onOpenExternal(p.validationUrl!)}
            >
              {t("antigravity:detail.openValidationUrl")}
            </MoteHaloButton>
          )}
          {onCopyText && (
            <MoteHaloButton
              size="sm"
              variant="ghost"
              data-testid="detail-copy-validation-url"
              icon={<Copy size={12} />}
              onClick={() =>
                onCopyText(p.validationUrl!, t("antigravity:detail.validationLinkLabel"))
              }
            >
              {t("antigravity:detail.copyValidationUrl")}
            </MoteHaloButton>
          )}
        </div>
      ) : detectAntigravityCloudCodeRestriction(account) ? (
        <div
          className="rounded-[9px] px-3 py-2 text-xs leading-5"
          style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning)" }}
        >
          {getAntigravityForbiddenHint(account)}
        </div>
      ) : null}

      {credits.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {credits.map((c, idx) => (
            <MoteHaloBadge key={`${c.creditType}-${idx}`} tone="accent">
              {c.creditType}: {c.amount}
            </MoteHaloBadge>
          ))}
        </div>
      )}

      {effBuckets.length > 0 && (
        <div className="grid grid-cols-2 gap-2">
          {effBuckets.map(({ bucket, effective }) => {
            const liveLine = formatLiveQuotaTooltip(effective.live);
            return (
              <div
                key={bucket.key}
                className="rounded-[10px] p-2.5"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
              >
                <div className="flex items-center justify-between gap-2 text-xs font-semibold">
                  <span className="truncate">{bucket.label}</span>
                  <span className="font-mono tabular-nums">{effective.percentage}%</span>
                </div>
                <div className="my-1.5">
                  <MoteHaloProgressBar
                    percent={effective.percentage}
                    tone={quotaTone(effective.percentage)}
                    height={4}
                  />
                </div>
                <div className="font-sans text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {effective.resetLabel}
                </div>
                {liveLine && (
                  <div
                    className="mt-1 text-[10px] leading-4"
                    style={{ color: "var(--motehalo-text-secondary)" }}
                  >
                    {liveLine}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {t("antigravity:detail.modelsTitle", { count: models.length })}
      </div>
      {models.length === 0 ? (
        <div className="py-6 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("antigravity:detail.noModels")}
        </div>
      ) : (
        <div className="flex flex-col gap-1.5">
          {models.map((m) => (
            <div
              key={m.name}
              className="flex flex-col gap-1 rounded-[9px] px-3 py-2"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            >
              <div className="flex items-center justify-between gap-2 text-xs">
                <span
                  className="truncate font-medium"
                  style={{ color: "var(--motehalo-text-primary)" }}
                >
                  {m.displayName}
                </span>
                <span className="font-mono font-semibold tabular-nums">{m.percentage}%</span>
              </div>
              <MoteHaloProgressBar percent={m.percentage} tone={quotaTone(m.percentage)} height={4} />
              <div
                className="flex items-center justify-between text-[10px] font-mono"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                <span>{m.name}</span>
                <span>
                  {m.resetAt && m.resetAt > nowMs
                    ? t("antigravity:detail.resetIn", { duration: formatRemainingDuration(m.resetAt, nowMs) })
                    : "--"}
                </span>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
