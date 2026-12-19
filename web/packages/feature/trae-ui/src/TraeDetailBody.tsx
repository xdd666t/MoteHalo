import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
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
          label="变体渠道"
          value={`${formatTraeVariantLabel(variant)} (${variant})`}
        />
        <DetailMetaRow label="区域" value={p.region} />
        <DetailMetaRow label="套餐" value={(q?.planLabel || p.planType || "--").toUpperCase()} />
        <DetailMetaRow label="计费模型" value={q?.usageModel} />
        <DetailMetaRow label="User ID" value={p.userId} />
        <DetailMetaRow label="最近刷新" value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label="最近切号" value={formatShortDateTime(account.lastSwitchedAt)} />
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
            <span>{q.creditsUnlimited ? "无限积分套餐" : "剩余配额"}</span>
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
                label="积分明细"
                value={`剩余 ${formatCredits(q.creditsRemaining)} / 总额 ${formatCredits(q.creditsLimit)} (已用 ${formatCredits(q.creditsUsed)})`}
              />
            )}
            {q.usageModel === "fast_request" && (
              <DetailMetaRow
                label="Fast 请求"
                value={`剩余 ${formatCredits(q.fastRequestAvailable ?? Math.max(0, (q.fastRequestLimit ?? 0) - (q.fastRequestUsed ?? 0)))} / 总额 ${formatCredits(q.fastRequestLimit)} (已用 ${formatCredits(q.fastRequestUsed)})`}
              />
            )}
            {q.usageModel === "usd" && (
              <>
                <DetailMetaRow
                  label="USD 总额度"
                  value={`已用 ${formatUSD(q.spentUsd)} / 总额 ${formatUSD(q.totalUsd)}`}
                />
                {(q.basicQuota ?? 0) > 0 && (
                  <DetailMetaRow
                    label="基础配额"
                    value={`${formatUSD(q.basicUsage)} / ${formatUSD(q.basicQuota)}`}
                  />
                )}
                {(q.bonusQuota ?? 0) > 0 && (
                  <DetailMetaRow
                    label="赠送配额"
                    value={`${formatUSD(q.bonusUsage)} / ${formatUSD(q.bonusQuota)}`}
                  />
                )}
                {q.payAsYouGoOpen && (
                  <DetailMetaRow
                    label="按量付费"
                    value={`已开启 · ${formatUSD(q.payAsYouGoUsd)}`}
                  />
                )}
              </>
            )}
            {resetAt && resetAt > nowMs ? (
              <DetailMetaRow
                label="下次重置"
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
            <span>Trae CN 每日签到</span>
            <MoteHaloBadge tone={p.checkin.checkedInToday ? "success" : "neutral"}>
              {p.checkin.checkedInToday ? "今日已签" : "待签到"}
            </MoteHaloBadge>
          </div>
          {p.checkin.totalCredits !== undefined && (
            <DetailMetaRow label="累计签到积分" value={formatCredits(p.checkin.totalCredits)} />
          )}
          <DetailMetaRow label="最近签到" value={formatShortDateTime(p.checkin.lastCheckinAt)} />
          <DetailMetaRow label="状态说明" value={p.checkin.lastMessage} />
        </div>
      )}
    </div>
  );
};
