import "./locales/zh-CN";
import React from "react";
import { CalendarCheck2, Clock } from "lucide-react";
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
import {
  formatMinimaxRegionLabel,
  type MinimaxCodePayload,
  type MinimaxCodeQuota,
} from "./types";

export const MinimaxCodeAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<MinimaxCodePayload, MinimaxCodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? { region: account.partitionKey || "cn" };
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const region = p.region || account.partitionKey || "cn";
  const regLabel = formatMinimaxRegionLabel(region);

  const rawIdentity = p.nickname || p.email || account.displayName || account.identity || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const subtitle = [
    p.email && p.email !== rawIdentity ? maskIdentity(p.email, ctx.privacyMode) : undefined,
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const pct = q?.hasUsage ? q.remainingPercent : 0;
  const tone = quotaTone(pct);
  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert = resolveAccountAuthAlert({
    requiresReauth: account.requiresReauth,
    reauthReason: account.reauthReason,
    quotaError: account.quotaError,
    platformLabel: "MiniMax Code",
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
      testId={`minimaxcode-card-${account.id}`}
    >
      <AccountCardHeader
        platform="minimaxcode"
        title={displayTitle}
        subtitle={subtitle || `MiniMax Code ${regLabel}`}
        copyLabel={t("minimaxcode:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`minimaxcode-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(p.email || rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone="neutral">{regLabel}</MoteHaloBadge>
            <MoteHaloBadge tone={planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("minimaxcode:common.active")}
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
          <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("minimaxcode:card.creditsBalance")}</span>
          <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {q?.hasUsage ? `${Math.round(q.remainingCredits)} / ${Math.round(q.totalCredits)} (${pct}%)` : t("minimaxcode:common.pendingRefresh")}
          </span>
        </div>
        {q?.hasUsage ? <MoteHaloProgressBar percent={pct} tone={tone} height={5} /> : null}
        <div
          className="flex items-center justify-between gap-2 text-[10px]"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <span className="flex items-center gap-1">
            <CalendarCheck2 size={10} />
            {p.checkin?.checkedInToday
              ? p.checkin.streakDays
                ? t("minimaxcode:card.checkedInStreak", { days: p.checkin.streakDays })
                : t("minimaxcode:card.checkedInToday")
              : t("minimaxcode:card.notCheckedIn")}
          </span>
          {q?.resetAtMs && q.resetAtMs > nowMs ? (
            <span className="flex items-center gap-1 font-mono tabular-nums">
              <Clock size={9} />
              {t("minimaxcode:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })}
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
              {t("minimaxcode:common.reauthBtn")}
            </button>
          }
        />
      )}

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={t("minimaxcode:card.switchTitle", { region: regLabel })}
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`minimaxcode-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`minimaxcode-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`minimaxcode-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        checkin={
          ctx.onCheckin
            ? {
                checkedInToday: Boolean(p.checkin?.checkedInToday),
                busy: Boolean(ctx.busyCheckin),
                testId: `minimaxcode-checkin-${account.id}`,
                onClick: ctx.onCheckin,
              }
            : undefined
        }
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
