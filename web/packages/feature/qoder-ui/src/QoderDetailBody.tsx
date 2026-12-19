import React from "react";
import { ExternalLink } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
import {
  formatCredits,
  formatRemainingDuration,
  formatShortDateTime,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { DetailMetaRow } from "@motehalo/ai-workbench";
import { formatQoderChannelLabel, isQoderCNChannel } from "./qoderHelpers";
import type { QoderPayload, QoderQuota } from "./types";

export const QoderDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<QoderPayload, QoderQuota>;
}> = ({ ctx }) => {
  const { account, nowMs, onOpenExternal } = ctx;
  const p = account.payload ?? { channel: "qoder_cn" };
  const q = account.quota;
  const channel = p.channel || account.partitionKey || "qoder_cn";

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
          label="隔离渠道"
          value={`${formatQoderChannelLabel(channel)} (${channel})`}
        />
        <DetailMetaRow label="套餐标签" value={(q?.planTag || p.planType || "--").toUpperCase()} />
        <DetailMetaRow label="用户类型" value={q?.userType} />
        <DetailMetaRow label="企业托管" value={q?.isEnterpriseManaged ? "是" : "否"} />
        <DetailMetaRow label="User ID" value={p.userId} />
        <DetailMetaRow label="最近刷新" value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label="最近切号" value={formatShortDateTime(account.lastSwitchedAt)} />
      </div>

      {q && q.hasUsage && (
        <div
          className="flex flex-col gap-2 rounded-[11px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between text-xs font-semibold">
            <span>综合剩余配额</span>
            <span className="font-mono tabular-nums">{q.remainingPercent}%</span>
          </div>
          <MoteHaloProgressBar
            percent={q.remainingPercent}
            tone={quotaTone(q.remainingPercent)}
            height={5}
          />
          {q.userQuota?.present && (
            <DetailMetaRow
              label="套餐积分桶"
              value={`剩 ${formatCredits(q.userQuota.remaining)} / ${formatCredits(q.userQuota.total)} (已用 ${q.userQuota.percentage}%)`}
            />
          )}
          {q.addOnQuota?.present && (
            <DetailMetaRow
              label="加量包积分桶"
              value={`剩 ${formatCredits(q.addOnQuota.remaining)} / ${formatCredits(q.addOnQuota.total)} (已用 ${q.addOnQuota.percentage}%)`}
            />
          )}
          {q.sharedCreditPackageUsed ? (
            <DetailMetaRow
              label="共享积分包已用"
              value={formatCredits(q.sharedCreditPackageUsed)}
            />
          ) : null}
          {q.expiresAt && q.expiresAt > nowMs ? (
            <DetailMetaRow
              label="配额到期"
              value={`${formatShortDateTime(q.expiresAt)} (${formatRemainingDuration(q.expiresAt, nowMs)})`}
            />
          ) : null}
        </div>
      )}

      {isQoderCNChannel(channel) && p.checkin && (
        <div
          className="flex flex-col gap-1.5 rounded-[11px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between text-xs font-semibold">
            <span>Qoder CN 活动签到</span>
            <MoteHaloBadge tone={p.checkin.checkedInToday ? "success" : "neutral"}>
              {p.checkin.checkedInToday ? "今日已签" : "待签到"}
            </MoteHaloBadge>
          </div>
          {p.checkin.amount ? (
            <DetailMetaRow label="单次奖励" value={`${formatCredits(p.checkin.amount)} Credits`} />
          ) : null}
          <DetailMetaRow label="最近签到" value={formatShortDateTime(p.checkin.lastCheckinAt)} />
          <DetailMetaRow label="状态说明" value={p.checkin.lastMessage} />
        </div>
      )}

      {(q?.detailUrl || q?.upgradeUrl || q?.addCreditsUrl) && onOpenExternal && (
        <div className="flex flex-wrap gap-2">
          {q.detailUrl && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={<ExternalLink size={12} />}
              onClick={() => onOpenExternal(q.detailUrl!)}
            >
              配额详情页
            </MoteHaloButton>
          )}
          {q.upgradeUrl && (
            <MoteHaloButton
              size="sm"
              variant="ghost"
              icon={<ExternalLink size={12} />}
              onClick={() => onOpenExternal(q.upgradeUrl!)}
            >
              升级套餐
            </MoteHaloButton>
          )}
          {q.addCreditsUrl && (
            <MoteHaloButton
              size="sm"
              variant="ghost"
              icon={<ExternalLink size={12} />}
              onClick={() => onOpenExternal(q.addCreditsUrl!)}
            >
              购买加量包
            </MoteHaloButton>
          )}
        </div>
      )}
    </div>
  );
};
