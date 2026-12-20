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
import type { KiroPayload, KiroQuota } from "./types";

export const KiroAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<KiroPayload, KiroQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const isBanned = account.status === "banned" || account.status === "disabled";
  const rawIdentity = account.identity || p.userId || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const providerLabel = p.loginProvider || (p.authMethod === "IdC" ? "AWS IdC" : "Social");
  const planLabel = (q?.planName || q?.planTier || "FREE").toUpperCase();
  const subtitle = [providerLabel, p.idcRegion, account.notes].filter(Boolean).join(" · ");
  const pct = q?.hasCredits ? q.remainingPercent : 0;
  const tone = isBanned ? "danger" : quotaTone(pct);
  const bonusPct =
    q?.hasBonus && q.bonusTotal && q.bonusTotal > 0
      ? Math.max(0, Math.min(100, Math.round(((q.bonusRemaining ?? 0) / q.bonusTotal) * 100)))
      : 0;

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert = !isBanned
    ? resolveAccountAuthAlert({
        requiresReauth: account.requiresReauth,
        reauthReason: account.reauthReason,
        quotaError: account.quotaError,
        platformLabel: "Kiro",
      })
    : null;
  const hasReauthAction = Boolean(authAlert && ctx.onReauth);
  const alertMessage =
    !isBanned && (authAlert || account.quotaError)
      ? authAlert?.summary || account.quotaError
      : undefined;
  const alertDetail =
    authAlert && authAlert.rawDetail !== authAlert.summary ? authAlert.rawDetail : undefined;

  return (
    <SortableCardShell
      id={account.id}
      sortable={Boolean(ctx.sortable)}
      isActive={ctx.isActive}
      selected={ctx.isSelected}
      testId={`kiro-card-${account.id}`}
    >
      <AccountCardHeader
        platform="kiro"
        title={displayTitle}
        subtitle={subtitle}
        copyLabel={t("kiro:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`kiro-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {isBanned && <MoteHaloBadge tone="danger">{t("kiro:common.suspended")}</MoteHaloBadge>}
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(planLabel)}>{planLabel}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("kiro:common.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      {isBanned && (
        <AccountCardAlertBanner
          variant="banned"
          testId={`kiro-banned-${account.id}`}
          message={p.statusReason || t("kiro:card.bannedDefaultReason")}
          onOpenRiskTimeline={() => ctx.onOpenDetail("risk")}
        />
      )}

      <div
        className="flex flex-col gap-2 rounded-[10px] px-3 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div className="flex items-center justify-between gap-2 text-[11px]">
          <span style={{ color: "var(--motehalo-text-tertiary)" }}>Prompt Credits</span>
          <div className="flex items-center gap-1.5 font-mono tabular-nums">
            <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {q?.hasCredits
                ? `${formatCredits(q.creditsRemaining)} / ${formatCredits(q.creditsTotal)}`
                : t("kiro:common.pendingRefresh")}
            </span>
            {q?.hasCredits && (
              <span
                className="font-bold"
                style={{
                  color:
                    tone === "danger"
                      ? "var(--motehalo-danger)"
                      : tone === "warning"
                        ? "var(--motehalo-warning)"
                        : "var(--motehalo-success)",
                }}
              >
                {pct}%
              </span>
            )}
          </div>
        </div>
        {q?.hasCredits && <MoteHaloProgressBar percent={pct} tone={tone} height={5} />}

        {q?.hasBonus && (
          <div
            className="flex flex-col gap-1 pt-1"
            style={{ borderTop: "1px dashed var(--motehalo-border)" }}
          >
            <div className="flex items-center justify-between gap-2 text-[10px] font-mono tabular-nums">
              <span style={{ color: "var(--motehalo-text-secondary)" }}>
                Bonus / Trial{q.bonusExpireDays ? ` (${t("kiro:common.daysUnit", { days: q.bonusExpireDays })})` : ""}
              </span>
              <span style={{ color: "var(--motehalo-text-primary)" }}>
                {formatCredits(q.bonusRemaining)} / {formatCredits(q.bonusTotal)}
              </span>
            </div>
            <MoteHaloProgressBar percent={bonusPct} tone={quotaTone(bonusPct)} height={3} />
          </div>
        )}

        <div
          className="flex items-center justify-between gap-2 text-[10px] font-mono"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <span>{q?.hasCredits ? t("kiro:card.usedCredits", { used: formatCredits(q.creditsUsed) }) : providerLabel}</span>
          {q?.usageResetAt && q.usageResetAt > nowMs ? (
            <span className="inline-flex items-center gap-0.5 tabular-nums">
              <Clock size={9} />
              {t("kiro:common.resetIn", { wait: formatRemainingDuration(q.usageResetAt, nowMs) })}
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
              {t("kiro:common.reauthBtn")}
            </button>
          }
        />
      )}

      <PlatformUsageStrip
        platform="kiro"
        accountId={account.id}
        tier={planLabel}
        summary={ctx.usageSummary}
        currency={ctx.usageCurrency ?? "USD"}
        fxRate={ctx.usageFxRate ?? 1}
        onOpenUsage={
          ctx.onOpenUsage
            ? () => ctx.onOpenUsage?.(ctx.usageSummary?.accountKey || rawIdentity)
            : undefined
        }
      />

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={
          ctx.isActive
            ? t("kiro:card.switchActiveTitle")
            : t("kiro:card.switchTitle")
        }
        switchDisabled={isSwitching || isBanned}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`kiro-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`kiro-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`kiro-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
