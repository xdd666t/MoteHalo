import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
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
            区域分区
          </div>
          <div className="mt-0.5 font-semibold">{regLabel === "EN" ? "国际区 (EN)" : "国内区 (CN)"}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            套餐计划
          </div>
          <div className="mt-0.5 font-semibold">{q?.plan || p.planType || "FREE"}</div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            账号标识
          </div>
          <div className="mt-0.5 truncate font-mono">
            {maskIdentity(p.email || p.nickname || account.identity, privacyMode)}
          </div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            每日签到
          </div>
          <div className="mt-0.5 font-semibold">
            {p.checkin?.checkedInToday
              ? `已签到 · 连签 ${p.checkin.streakDays ?? 0} 天`
              : p.checkin?.lastMessage || "未签到"}
          </div>
        </div>
      </div>

      {q?.buckets && q.buckets.length > 0 && (
        <div className="flex flex-col gap-2">
          <div className="font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
            积分包明细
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
                    剩余 {Math.round(bucket.remaining)} / 总额 {Math.round(bucket.granted)}
                  </span>
                  {bucket.expireAt ? <span>到期：{formatShortDateTime(bucket.expireAt)}</span> : null}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
