import "./locales/zh-CN";
import React from "react";
import { Clock } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCredits,
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  resolveAccountAuthAlert,
  type PlatformCardRenderContext,
} from "@motehalo/ai-sdk";
import { PlatformUsageStrip } from "@motehalo/ai-usage";
import { AccountCardAlertBanner, AccountCardFooter, AccountCardHeader, SortableCardShell } from "@motehalo/ai-workbench";
import { formatQoderChannelLabel, isQoderCNChannel } from "./qoderHelpers";
import type { QoderPayload, QoderQuota } from "./types";

export const QoderAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<QoderPayload, QoderQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? { channel: "qoder_cn" };
  const q = account.quota;
  const chk = p.checkin;
  const nowMs = ctx.nowMs ?? Date.now();
  const channel = p.channel || account.partitionKey || "qoder_cn";
  const isCN = isQoderCNChannel(channel);
  const channelLabel = formatQoderChannelLabel(channel);
  const rawTitle = p.displayName || account.identity || p.userId || account.id;
  const copyId = account.identity || p.userId || p.displayName || account.id;
  const displayTitle = maskIdentity(rawTitle, ctx.privacyMode);
  const planTag = (q?.planTag || p.planType || "FREE").toUpperCase();
  const subtitle = [`Qoder ${channelLabel}`, q?.isEnterpriseManaged ? t("qoder:card.enterpriseManaged") : undefined, account.notes]
    .filter(Boolean)
    .join(" · ");
  const pct = q?.hasUsage ? q.remainingPercent : 0;
  const tone = quotaTone(pct);

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const isCheckingIn = Boolean(ctx.busyCheckin);
  const authAlert = resolveAccountAuthAlert({
    requiresReauth: account.requiresReauth,
    reauthReason: account.reauthReason,
    quotaError: account.quotaError,
    platformLabel: "Qoder",
  });
  const hasReauthAction = Boolean(authAlert && ctx.onReauth);
  const alertMessage = authAlert ? authAlert.summary : account.quotaError || undefined;
  const alertDetail =
    authAlert && authAlert.rawDetail !== authAlert.summary ? authAlert.rawDetail : undefined;

  return (
    <SortableCardShell
      id={account.id}
      sortable={Boolean(ctx.sortable)}
      isActive={ctx.isActive}
      selected={ctx.isSelected}
      testId={`qoder-card-${account.id}`}
    >
      <AccountCardHeader
        platform="qoder"
        title={displayTitle}
        subtitle={subtitle}
        copyLabel={t("qoder:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`qoder-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(copyId)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={isCN ? "warning" : "neutral"}>{channelLabel}</MoteHaloBadge>
            <MoteHaloBadge tone={planBadgeTone(planTag)}>{planTag}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("qoder:card.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      <div
        className="flex flex-col gap-2 rounded-[10px] px-3 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div className="flex items-center justify-between gap-2 text-[11px]">
          <span style={{ color: "var(--motehalo-text-tertiary)" }}>
            {q?.isEnterpriseManaged ? t("qoder:card.enterpriseQuotaLeft") : t("qoder:card.totalQuotaLeft")}
          </span>
          <span
            className="font-mono font-bold tabular-nums"
            style={{
              color: !q?.hasUsage
                ? "var(--motehalo-text-tertiary)"
                : tone === "danger"
                  ? "var(--motehalo-danger)"
                  : tone === "warning"
                    ? "var(--motehalo-warning)"
                    : "var(--motehalo-text-primary)",
            }}
          >
            {q?.hasUsage ? `${pct}%` : t("qoder:card.pendingRefresh")}
          </span>
        </div>
        {q?.hasUsage && <MoteHaloProgressBar percent={pct} tone={tone} height={5} />}

        {q?.userQuota?.present && (
          <div className="flex items-center justify-between gap-2 text-[11px] font-mono tabular-nums">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("qoder:card.planQuota")}</span>
            <span style={{ color: "var(--motehalo-text-primary)" }}>
              {t("qoder:card.leftRatio", {
                remaining: formatCredits(q.userQuota.remaining),
                total: formatCredits(q.userQuota.total),
              })}
            </span>
          </div>
        )}
        {q?.addOnQuota?.present && (
          <div className="flex items-center justify-between gap-2 text-[11px] font-mono tabular-nums">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("qoder:card.addOnQuota")}</span>
            <span style={{ color: "var(--motehalo-text-primary)" }}>
              {t("qoder:card.leftRatio", {
                remaining: formatCredits(q.addOnQuota.remaining),
                total: formatCredits(q.addOnQuota.total),
              })}
            </span>
          </div>
        )}
        <div
          className="flex flex-wrap items-center justify-between gap-2 text-[10px] font-mono"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <span>
            {q?.sharedCreditPackageUsed
              ? t("qoder:card.sharedCreditsUsed", { value: formatCredits(q.sharedCreditPackageUsed) })
              : isCN
                ? t("qoder:card.isolatedCn")
                : t("qoder:card.isolatedGlobal")}
          </span>
          {q?.expiresAt && q.expiresAt > nowMs ? (
            <span className="inline-flex items-center gap-0.5 tabular-nums">
              <Clock size={9} />
              {t("qoder:card.expiresIn", { duration: formatRemainingDuration(q.expiresAt, nowMs) })}
            </span>
          ) : null}
        </div>
      </div>

      {alertMessage && hasReauthAction && (
        <AccountCardAlertBanner
          message={alertMessage}
          detail={alertDetail}
          onOpenRiskTimeline={() => ctx.onOpenDetail("risk")}
          actions={
            <button
              type="button"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={ctx.onReauth}
              className="shrink-0 font-semibold underline cursor-pointer"
            >
              {t("qoder:card.relogin")}
            </button>
          }
        />
      )}

      <PlatformUsageStrip
        platform="qoder"
        accountId={account.id}
        tier={planTag}
        summary={ctx.usageSummary}
        currency={ctx.usageCurrency ?? "USD"}
        fxRate={ctx.usageFxRate ?? 1}
        onOpenUsage={
          ctx.onOpenUsage
            ? () => ctx.onOpenUsage?.(ctx.usageSummary?.accountKey || copyId)
            : undefined
        }
      />

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={
          ctx.isActive
            ? t("qoder:card.switchTitleActive", { channelLabel })
            : t("qoder:card.switchTitle", { channelLabel })
        }
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawTitle)}
        exportTestId={`qoder-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawTitle) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`qoder-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`qoder-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        checkin={
          isCN && ctx.onCheckin
            ? {
                checkedInToday: Boolean(chk?.checkedInToday),
                busy: isCheckingIn,
                testId: `qoder-checkin-${account.id}`,
                onClick: ctx.onCheckin,
              }
            : undefined
        }
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawTitle)}
      />
    </SortableCardShell>
  );
};
