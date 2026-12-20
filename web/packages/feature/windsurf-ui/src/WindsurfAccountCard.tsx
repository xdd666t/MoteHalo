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
import type { WindsurfPayload, WindsurfQuota } from "./types";

export const WindsurfAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<WindsurfPayload, WindsurfQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const rawIdentity = account.identity || p.email || p.name || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = (account.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase();
  const subtitle = [
    p.tokenType === "devin-session" ? "Devin Auth" : p.tokenType === "firebase" ? "Firebase" : undefined,
    p.name && p.name !== rawIdentity ? p.name : undefined,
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
    platformLabel: "Windsurf",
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
      testId={`windsurf-card-${account.id}`}
    >
      <AccountCardHeader
        platform="windsurf"
        title={displayTitle}
        subtitle={subtitle || "Windsurf"}
        copyLabel={t("windsurf:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`windsurf-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("windsurf:common.active")}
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
          <span style={{ color: "var(--motehalo-text-tertiary)" }}>Prompt Credits</span>
          <span className="font-mono font-bold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {q?.isUnlimited
              ? t("windsurf:common.unlimited")
              : q?.promptCredits?.present
                ? `${Math.round(q.promptCredits.remaining)} / ${Math.round(q.promptCredits.total)} (${pct}%)`
                : q?.hasUsage
                  ? `${pct}%`
                  : t("windsurf:common.pendingRefresh")}
          </span>
        </div>
        {(q?.hasUsage || q?.isUnlimited) && <MoteHaloProgressBar percent={pct} tone={tone} height={5} />}

        {q?.addOnCredits?.present && q.addOnCredits.total > 0 && (
          <div className="flex items-center justify-between gap-2 text-[10.5px] font-mono tabular-nums">
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>Add-on Credits</span>
            <span style={{ color: "var(--motehalo-text-secondary)" }}>
              {Math.round(q.addOnCredits.remaining)} / {Math.round(q.addOnCredits.total)}
            </span>
          </div>
        )}

        {q?.resetAtMs && q.resetAtMs > nowMs ? (
          <div
            className="flex items-center justify-end gap-1 font-mono text-[10px] tabular-nums"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <Clock size={9} />
            {t("windsurf:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })}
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
              {t("windsurf:common.reauthBtn")}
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
            ? t("windsurf:card.switchActiveTitle")
            : t("windsurf:card.switchTitle")
        }
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`windsurf-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`windsurf-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`windsurf-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
