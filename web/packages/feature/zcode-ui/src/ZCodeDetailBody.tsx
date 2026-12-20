import "./locales/zh-CN";
import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatShortDateTime,
  maskIdentity,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { formatZCodeProviderLabel, type ZCodePayload, type ZCodeQuota } from "./types";

export const ZCodeDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<ZCodePayload, ZCodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? { provider: account.partitionKey || "bigmodel" };
  const q = account.quota;
  const provLabel = formatZCodeProviderLabel(p.provider || account.partitionKey);
  const isApiKey = p.authMode === "api_key";

  return (
    <div className="flex flex-col gap-3 text-xs">
      <div
        className="grid grid-cols-2 gap-2 rounded-[10px] p-3"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("zcode:detail.provider")}
          </div>
          <div className="mt-0.5 font-semibold">{provLabel}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("zcode:detail.authMode")}
          </div>
          <div className="mt-0.5 font-semibold">{isApiKey ? "API Key" : t("zcode:detail.oauthSession")}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("zcode:detail.identity")}
          </div>
          <div className="mt-0.5 truncate font-mono">
            {maskIdentity(p.email || p.displayName || account.identity, privacyMode)}
          </div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("zcode:detail.plan")}
          </div>
          <div className="mt-0.5 font-semibold">{q?.plan || p.planType || "Free"}</div>
        </div>
        {p.teamPlan && (
          <div className="col-span-2">
            <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("zcode:detail.teamOrgProject")}
            </div>
            <div className="mt-0.5 font-mono text-[11px]">
              {p.teamPlan.organizationId} / {p.teamPlan.projectId}
            </div>
          </div>
        )}
      </div>

      {!isApiKey && q?.items && q.items.length > 0 && (
        <div className="flex flex-col gap-2">
          <div className="font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("zcode:detail.quotaDetails")}
          </div>
          {q.items.map((item, idx) => (
            <div
              key={item.id || `${item.name}-${idx}`}
              className="flex flex-col gap-1.5 rounded-[9px] p-2.5"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="truncate font-medium">{item.name}</span>
                <MoteHaloBadge tone={quotaTone(item.remainingPercent)}>{item.remainingPercent}%</MoteHaloBadge>
              </div>
              <MoteHaloProgressBar percent={item.remainingPercent} tone={quotaTone(item.remainingPercent)} height={4} />
              <div
                className="flex items-center justify-between text-[10px] font-mono"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                <span>
                  {t("zcode:detail.itemStats", { remaining: Math.round(item.remaining), total: Math.round(item.total) })}
                </span>
                {item.resetAt ? <span>{t("zcode:detail.itemReset", { time: formatShortDateTime(item.resetAt * 1000) })}</span> : null}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
