import "./locales/zh-CN";
import React from "react";
import { ExternalLink } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
  useAppLocale();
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
          label={t("qoder:detail.channel")}
          value={`${formatQoderChannelLabel(channel)} (${channel})`}
        />
        <DetailMetaRow label={t("qoder:detail.planTag")} value={(q?.planTag || p.planType || "--").toUpperCase()} />
        <DetailMetaRow label={t("qoder:detail.userType")} value={q?.userType} />
        <DetailMetaRow
          label={t("qoder:detail.enterpriseManaged")}
          value={t(q?.isEnterpriseManaged ? "qoder:detail.yes" : "qoder:detail.no")}
        />
        <DetailMetaRow label="User ID" value={p.userId} />
        <DetailMetaRow label={t("qoder:detail.lastRefreshed")} value={formatShortDateTime(account.lastRefreshedAt)} />
        <DetailMetaRow label={t("qoder:detail.lastSwitched")} value={formatShortDateTime(account.lastSwitchedAt)} />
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
            <span>{t("qoder:detail.totalRemaining")}</span>
            <span className="font-mono tabular-nums">{q.remainingPercent}%</span>
          </div>
          <MoteHaloProgressBar
            percent={q.remainingPercent}
            tone={quotaTone(q.remainingPercent)}
            height={5}
          />
          {q.userQuota?.present && (
            <DetailMetaRow
              label={t("qoder:detail.planBucket")}
              value={t("qoder:detail.bucketSummary", {
                remaining: formatCredits(q.userQuota.remaining),
                total: formatCredits(q.userQuota.total),
                usedPct: q.userQuota.percentage,
              })}
            />
          )}
          {q.addOnQuota?.present && (
            <DetailMetaRow
              label={t("qoder:detail.addOnBucket")}
              value={t("qoder:detail.bucketSummary", {
                remaining: formatCredits(q.addOnQuota.remaining),
                total: formatCredits(q.addOnQuota.total),
                usedPct: q.addOnQuota.percentage,
              })}
            />
          )}
          {q.sharedCreditPackageUsed ? (
            <DetailMetaRow
              label={t("qoder:detail.sharedBucketUsed")}
              value={formatCredits(q.sharedCreditPackageUsed)}
            />
          ) : null}
          {q.expiresAt && q.expiresAt > nowMs ? (
            <DetailMetaRow
              label={t("qoder:detail.expiresAt")}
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
            <span>{t("qoder:detail.cnCheckinTitle")}</span>
            <MoteHaloBadge tone={p.checkin.checkedInToday ? "success" : "neutral"}>
              {t(p.checkin.checkedInToday ? "qoder:detail.checkedInToday" : "qoder:detail.pendingCheckin")}
            </MoteHaloBadge>
          </div>
          {p.checkin.amount ? (
            <DetailMetaRow label={t("qoder:detail.singleReward")} value={`${formatCredits(p.checkin.amount)} Credits`} />
          ) : null}
          <DetailMetaRow label={t("qoder:detail.lastCheckin")} value={formatShortDateTime(p.checkin.lastCheckinAt)} />
          <DetailMetaRow label={t("qoder:detail.statusNote")} value={p.checkin.lastMessage} />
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
              {t("qoder:detail.openDetailUrl")}
            </MoteHaloButton>
          )}
          {q.upgradeUrl && (
            <MoteHaloButton
              size="sm"
              variant="ghost"
              icon={<ExternalLink size={12} />}
              onClick={() => onOpenExternal(q.upgradeUrl!)}
            >
              {t("qoder:detail.upgradePlan")}
            </MoteHaloButton>
          )}
          {q.addCreditsUrl && (
            <MoteHaloButton
              size="sm"
              variant="ghost"
              icon={<ExternalLink size={12} />}
              onClick={() => onOpenExternal(q.addCreditsUrl!)}
            >
              {t("qoder:detail.buyAddOn")}
            </MoteHaloButton>
          )}
        </div>
      )}
    </div>
  );
};
