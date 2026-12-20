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
import {
  formatMinimaxRegionLabel,
  type MinimaxCodePayload,
  type MinimaxCodeQuota,
} from "./types";

export const MinimaxCodeDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<MinimaxCodePayload, MinimaxCodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? { region: account.partitionKey || "cn" };
  const q = account.quota;
  const regLabel = formatMinimaxRegionLabel(p.region || account.partitionKey);

  return (
    <div className="flex flex-col gap-3 text-xs">
      <div
        className="grid grid-cols-2 gap-2 rounded-[10px] p-3"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("minimaxcode:detail.region")}
          </div>
          <div className="mt-0.5 font-semibold">{regLabel === "EN" ? t("minimaxcode:region.en") : t("minimaxcode:region.cn")}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("minimaxcode:detail.plan")}
          </div>
          <div className="mt-0.5 font-semibold">{q?.plan || p.planType || "FREE"}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("minimaxcode:detail.identity")}
          </div>
          <div className="mt-0.5 truncate font-mono">
            {maskIdentity(p.email || p.nickname || account.identity, privacyMode)}
          </div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("minimaxcode:detail.dailyCheckin")}
          </div>
          <div className="mt-0.5 font-semibold">
            {p.checkin?.checkedInToday
              ? t("minimaxcode:detail.checkedInStreak", { days: p.checkin.streakDays ?? 0 })
              : p.checkin?.lastMessage || t("minimaxcode:detail.notCheckedIn")}
          </div>
        </div>
      </div>

      {q?.buckets && q.buckets.length > 0 && (
        <div className="flex flex-col gap-2">
          <div className="font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("minimaxcode:detail.bucketTitle")}
          </div>
          {q.buckets.map((bucket, idx) => {
            const pct = bucket.granted > 0 ? Math.min(100, Math.round((bucket.remaining / bucket.granted) * 100)) : 0;
            return (
              <div
                key={`${bucket.name}-${idx}`}
                className="flex flex-col gap-1.5 rounded-[9px] p-2.5"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate font-medium">{bucket.name}</span>
                  <MoteHaloBadge tone={quotaTone(pct)}>{pct}%</MoteHaloBadge>
                </div>
                <MoteHaloProgressBar percent={pct} tone={quotaTone(pct)} height={4} />
                <div
                  className="flex items-center justify-between text-[10px] font-mono"
                  style={{ color: "var(--motehalo-text-tertiary)" }}
                >
                  <span>
                    {t("minimaxcode:detail.bucketStats", { remaining: Math.round(bucket.remaining), total: Math.round(bucket.granted) })}
                  </span>
                  {bucket.expireAt ? <span>{t("minimaxcode:detail.bucketExpires", { time: formatShortDateTime(bucket.expireAt) })}</span> : null}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
