import "./locales/zh-CN";
import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { formatShortDateTime, maskIdentity, planBadgeTone, quotaTone, type PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import type { CopilotPayload, CopilotQuota, CopilotQuotaMetric } from "./types";

export const CopilotDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<CopilotPayload, CopilotQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase();
  const metrics = [q?.premium, q?.chat, q?.inline].filter(
    (m): m is CopilotQuotaMetric => Boolean(m && m.hasData),
  );

  return (
    <div className="flex flex-col gap-3">
      <div
        className="grid grid-cols-2 gap-2 rounded-[10px] p-3 text-xs"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("copilot:detail.githubUsername")}
          </div>
          <div className="mt-0.5 font-semibold">{maskIdentity(p.githubLogin || account.identity, privacyMode)}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("copilot:detail.plan")}
          </div>
          <div className="mt-0.5">
            <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
          </div>
        </div>
        {p.githubEmail && (
          <div>
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("copilot:detail.email")}
            </div>
            <div className="mt-0.5 truncate">{maskIdentity(p.githubEmail, privacyMode)}</div>
          </div>
        )}
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("copilot:detail.resetAt")}
          </div>
          <div className="mt-0.5 font-mono text-[11px]">
            {q?.resetAtMs ? formatShortDateTime(q.resetAtMs) : q?.resetDateRaw || "--"}
          </div>
        </div>
      </div>

      {metrics.length > 0 && (
        <div className="flex flex-col gap-2">
          {metrics.map((m) => {
            const pct = m.unlimited ? 100 : m.percentage;
            return (
              <div
                key={m.key}
                className="flex flex-col gap-1.5 rounded-[10px] p-3"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
              >
                <div className="flex items-center justify-between text-xs">
                  <span className="font-medium">{m.label}</span>
                  <span className="font-mono font-semibold tabular-nums">
                    {m.unlimited
                      ? t("copilot:common.infinite")
                      : m.total && m.total > 0
                        ? `${Math.round(m.remaining ?? 0)} / ${Math.round(m.total)} (${pct}%)`
                        : `${pct}%`}
                  </span>
                </div>
                <MoteHaloProgressBar percent={pct} tone={m.unlimited ? "success" : quotaTone(pct)} height={5} />
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
