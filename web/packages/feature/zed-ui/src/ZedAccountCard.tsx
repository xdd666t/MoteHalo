import "./locales/zh-CN";
import React from "react";
import { Clock } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  resolveAccountAuthAlert,
  type PlatformCardRenderContext,
} from "@motehalo/ai-sdk";
import { AccountCardAlertBanner, AccountCardFooter, AccountCardHeader, SortableCardShell } from "@motehalo/ai-workbench";
import type { ZedPayload, ZedQuota } from "./types";

function formatCents(cents?: number): string {
  return `$${((cents ?? 0) / 100).toFixed(2)}`;
}

export const ZedAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<ZedPayload, ZedQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const rawIdentity = p.githubLogin || account.identity || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = (account.projection?.planLabel || q?.plan || p.planRaw || "FREE").toUpperCase();
  const subtitle = [
    p.displayName && p.displayName !== rawIdentity ? maskIdentity(p.displayName, ctx.privacyMode) : undefined,
    p.hasOverdueInvoices ? t("zed:card.overdueInvoices") : undefined,
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert = resolveAccountAuthAlert({
    requiresReauth: account.requiresReauth,
    reauthReason: account.reauthReason,
    quotaError: account.quotaError,
    platformLabel: "Zed",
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
      testId={`zed-card-${account.id}`}
    >
      <AccountCardHeader
        platform="zed"
        title={displayTitle}
        subtitle={subtitle || "Zed IDE"}
        copyLabel={t("zed:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`zed-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("zed:common.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      <div
        className="flex flex-col gap-2 rounded-[10px] px-3 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        {q?.hasTokenSpend ? (
          <div className="flex flex-col gap-1">
            <div className="flex items-center justify-between gap-2 text-[11px]">
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>Token Spend</span>
              <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                {formatCents(q.tokenSpendUsedCents)} / {formatCents(q.tokenSpendLimitCents)} ({q.tokenSpendPercent}%)
              </span>
            </div>
            <MoteHaloProgressBar percent={q.tokenSpendPercent} tone={quotaTone(q.tokenSpendPercent)} height={4} />
          </div>
        ) : null}

        {q?.hasEditPredictions ? (
          <div className="flex flex-col gap-1">
            <div className="flex items-center justify-between gap-2 text-[11px]">
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>Edit Predictions</span>
              <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                {q.editPredictionsUnlimited
                  ? t("zed:card.editPredictionsUnlimited", { used: q.editPredictionsUsed ?? 0 })
                  : `${q.editPredictionsUsed ?? 0} / ${q.editPredictionsLimitRaw || "--"} (${q.editPredictionsPercent}%)`}
              </span>
            </div>
            <MoteHaloProgressBar
              percent={q.editPredictionsUnlimited ? 100 : q.editPredictionsPercent}
              tone={q.editPredictionsUnlimited ? "success" : quotaTone(q.editPredictionsPercent)}
              height={4}
            />
          </div>
        ) : null}

        {!q?.hasTokenSpend && !q?.hasEditPredictions ? (
          <div className="flex items-center justify-between gap-2 text-[11px]">
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("zed:card.quotaLabel")}</span>
            <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
              {q?.isUnlimited ? t("zed:common.unlimited") : q?.hasUsage ? `${q.remainingPercent}%` : t("zed:common.pendingRefresh")}
            </span>
          </div>
        ) : null}

        {q?.billingPeriodEndMs && q.billingPeriodEndMs > nowMs ? (
          <div
            className="flex items-center justify-end gap-1 font-mono text-[10px] tabular-nums"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <Clock size={9} />
            {t("zed:card.periodEndsIn", { wait: formatRemainingDuration(q.billingPeriodEndMs, nowMs) })}
          </div>
        ) : null}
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
              {t("zed:common.reauthBtn")}
            </button>
          }
        />
      )}

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={
          ctx.isActive
            ? t("zed:card.switchActiveTitle")
            : t("zed:card.switchTitle")
        }
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`zed-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`zed-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`zed-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
