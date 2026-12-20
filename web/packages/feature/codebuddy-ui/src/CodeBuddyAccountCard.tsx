import "./locales/zh-CN";
import React from "react";
import { AlertTriangle, CalendarCheck2, Clock } from "lucide-react";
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
  formatCodeBuddyPartitionLabel,
  isCodeBuddyCN,
  type CodeBuddyPayload,
  type CodeBuddyQuota,
} from "./types";

export const CodeBuddyAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<CodeBuddyPayload, CodeBuddyQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? { partition: account.partitionKey || "codebuddy_cn" };
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const part = p.partition || account.partitionKey || "codebuddy_cn";
  const isCN = isCodeBuddyCN(part);
  const partLabel = formatCodeBuddyPartitionLabel(part);

  const rawIdentity = p.nickname || p.email || account.identity || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const subtitle = [
    p.email && p.email !== rawIdentity ? maskIdentity(p.email, ctx.privacyMode) : undefined,
    p.enterpriseName,
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const pct = q?.isUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;
  const tone = q?.isUnlimited ? "success" : quotaTone(pct);
  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert = resolveAccountAuthAlert({
    requiresReauth: account.requiresReauth,
    reauthReason: account.reauthReason,
    quotaError: account.quotaError,
    platformLabel: "CodeBuddy",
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
      testId={`codebuddy-card-${account.id}`}
    >
      <AccountCardHeader
        platform="codebuddy"
        title={displayTitle}
        subtitle={subtitle || (isCN ? "CodeBuddy CN" : "CodeBuddy Global")}
        copyLabel={t("codebuddy:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`codebuddy-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(p.email || rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone="neutral">{partLabel}</MoteHaloBadge>
            <MoteHaloBadge tone={planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {q?.expiring24h && q.expiring24h > 0 ? (
              <MoteHaloBadge tone="warning">
                {t("codebuddy:card.expiring24h", { value: Math.round(q.expiring24h) })}
              </MoteHaloBadge>
            ) : null}
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("codebuddy:card.active")}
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
            {q?.isEnterprise ? t("codebuddy:card.enterpriseCredits") : t("codebuddy:card.packageCredits")}
          </span>
          <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {q?.isUnlimited
              ? t("codebuddy:card.unlimited")
              : q?.hasUsage
                ? `${Math.round(q.remainingCredits)} / ${Math.round(q.totalCredits)} (${pct}%)`
                : t("codebuddy:card.pendingRefresh")}
          </span>
        </div>
        {q?.hasUsage || q?.isUnlimited ? <MoteHaloProgressBar percent={pct} tone={tone} height={5} /> : null}
        <div className="flex items-center justify-between gap-2 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {isCN ? (
            <span className="flex items-center gap-1">
              <CalendarCheck2 size={10} />
              {p.checkin?.checkedInToday
                ? `${t("codebuddy:card.checkedInToday")}${p.checkin.streakDays ? t("codebuddy:card.streakDays", { days: p.checkin.streakDays }) : ""}`
                : t("codebuddy:card.notCheckedInCN")}
            </span>
          ) : (
            <span>{t("codebuddy:card.globalIsolated")}</span>
          )}
          {q?.resetAtMs && q.resetAtMs > nowMs ? (
            <span className="flex items-center gap-1 font-mono tabular-nums">
              <Clock size={9} />
              {t("codebuddy:card.resetIn", { duration: formatRemainingDuration(q.resetAtMs, nowMs) })}
            </span>
          ) : null}
        </div>
      </div>

      {q && q.dosageNormal === false && q.dosageMessage && !(alertMessage && hasReauthAction) ? (
        <div
          className="flex items-center gap-1.5 rounded-[9px] px-2.5 py-1.5 text-[11px]"
          style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning)" }}
        >
          <AlertTriangle size={12} className="shrink-0" />
          <span className="truncate">{q.dosageMessage}</span>
        </div>
      ) : null}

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
              {t("codebuddy:card.reauth")}
            </button>
          }
        />
      )}

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={t("codebuddy:card.switchTitle", { partLabel })}
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`codebuddy-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`codebuddy-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`codebuddy-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        checkin={
          isCN && ctx.onCheckin
            ? {
                checkedInToday: Boolean(p.checkin?.checkedInToday),
                busy: Boolean(ctx.busyCheckin),
                testId: `codebuddy-checkin-${account.id}`,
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
