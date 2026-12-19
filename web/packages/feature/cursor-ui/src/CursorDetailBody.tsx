import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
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
          <span className="text-xs font-semibold">订阅概况</span>
          <MoteHaloBadge tone={planBadgeTone(q?.planBadge || p.membershipType)}>
            {q?.planLabel || p.membershipType || "FREE"}
          </MoteHaloBadge>
        </div>
        <DetailMetaRow label="订阅状态" value={p.subscriptionStatus} />
        <DetailMetaRow
          label="计费模式"
          value={q?.unifiedBilling ? "统一计费 (Unified Billing)" : "标准订阅"}
        />
        <DetailMetaRow label="注册方式" value={p.signUpType} />
        <DetailMetaRow label="Auth ID" value={p.authId} />
        <DetailMetaRow label="最近刷新" value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label="最近切号" value={formatShortDateTime(account.lastSwitchedAt)} />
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
            <span>{q.allowancePeriod === "weekly" ? "周订阅窗口" : "月订阅窗口"}</span>
            <span className="font-mono tabular-nums">
              {q.isUnlimited ? "无限制" : q.hasUsage ? `剩余 ${pct}%` : "--"}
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
              label="套餐用量"
              value={`${formatCentsUSD(q.planUsedCents)} / ${formatCentsUSD(q.planLimitCents)}`}
            />
          )}
          {q.autoPercentUsed !== undefined && (
            <DetailMetaRow label="Auto 已用" value={`${Math.round(q.autoPercentUsed)}%`} />
          )}
          {q.apiPercentUsed !== undefined && (
            <DetailMetaRow label="API 已用" value={`${Math.round(q.apiPercentUsed)}%`} />
          )}
          {q.onDemandUsedCents !== undefined && (
            <DetailMetaRow
              label="个人 On-Demand"
              value={`${formatCentsUSD(q.onDemandUsedCents)}${q.onDemandLimitCents ? ` / ${formatCentsUSD(q.onDemandLimitCents)}` : ""}`}
            />
          )}
          {q.teamOnDemandUsedCents !== undefined && (
            <DetailMetaRow
              label="团队 On-Demand"
              value={`${formatCentsUSD(q.teamOnDemandUsedCents)}${q.teamOnDemandLimitCents ? ` / ${formatCentsUSD(q.teamOnDemandLimitCents)}` : ""}`}
            />
          )}
          {q.credits?.balanceCents !== undefined && (
            <DetailMetaRow
              label="统一计费钱包余额"
              value={`${formatCentsUSD(q.credits.balanceCents)}${q.credits.monthlyUsedCents !== undefined ? ` · 本月已用 ${formatCentsUSD(q.credits.monthlyUsedCents)}` : ""}`}
            />
          )}
          {sandUsage && (
            <DetailMetaRow
              label="Sand 试用额度"
              value={`已用 ${Math.round(sandUsage.percentUsed)}%${sandUsage.stale ? "（缓存）" : ""}`}
            />
          )}
          {q.allowanceResetAt && q.allowanceResetAt > nowMs ? (
            <DetailMetaRow
              label="窗口重置"
              value={`${formatShortDateTime(q.allowanceResetAt)} (${formatRemainingDuration(q.allowanceResetAt, nowMs)})`}
            />
          ) : null}
        </div>
      )}
    </div>
  );
};
