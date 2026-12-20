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
import type { CopilotPayload, CopilotQuota, CopilotQuotaMetric } from "./types";

const MetricRow: React.FC<{ readonly metric: CopilotQuotaMetric }> = ({ metric }) => {
  useAppLocale();
  const pct = metric.unlimited ? 100 : metric.percentage;
  const tone = metric.unlimited ? "success" : quotaTone(pct);
  const labelText = metric.unlimited
    ? t("copilot:common.infinite")
    : metric.total && metric.total > 0
      ? `${Math.round(metric.remaining ?? 0)} / ${Math.round(metric.total)} (${pct}%)`
      : `${pct}%`;

  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center justify-between gap-2 text-[11px]">
        <span style={{ color: "var(--motehalo-text-tertiary)" }}>{metric.label}</span>
        <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
          {labelText}
        </span>
      </div>
      <MoteHaloProgressBar percent={pct} tone={tone} height={4} />
    </div>
  );
};

export const CopilotAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<CopilotPayload, CopilotQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const rawIdentity = p.githubLogin || account.identity || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = (account.projection?.planLabel || q?.plan || p.copilotPlan || "FREE").toUpperCase();
  const subtitle = [
    p.githubEmail ? maskIdentity(p.githubEmail, ctx.privacyMode) : undefined,
    q?.chatEnabled === false ? t("copilot:card.chatDisabled") : undefined,
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const metrics = [q?.premium, q?.chat, q?.inline].filter(
    (m): m is CopilotQuotaMetric => Boolean(m && m.hasData),
  );
  const pct = q?.isUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;
  const tone = q?.isUnlimited ? "success" : quotaTone(pct);
  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert = resolveAccountAuthAlert({
    requiresReauth: account.requiresReauth,
    reauthReason: account.reauthReason,
    quotaError: account.quotaError,
    platformLabel: "Copilot",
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
      testId={`copilot-card-${account.id}`}
    >
      <AccountCardHeader
        platform="copilot"
        title={displayTitle}
        subtitle={subtitle || "GitHub Copilot"}
        copyLabel={t("copilot:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`copilot-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("copilot:common.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      <div
        className="flex flex-col gap-2 rounded-[10px] px-3 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        {metrics.length > 0 ? (
          metrics.map((m) => <MetricRow key={m.key} metric={m} />)
        ) : (
          <div className="flex items-center justify-between gap-2 text-[11px]">
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("copilot:card.quotaLabel")}</span>
            <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
              {q?.isUnlimited ? t("copilot:common.unlimited") : q?.hasUsage ? `${pct}%` : t("copilot:common.pendingRefresh")}
            </span>
          </div>
        )}
        {metrics.length === 0 && (q?.hasUsage || q?.isUnlimited) && (
          <MoteHaloProgressBar percent={pct} tone={tone} height={5} />
        )}
        {q?.resetAtMs && q.resetAtMs > nowMs ? (
          <div
            className="flex items-center justify-end gap-1 font-mono text-[10px] tabular-nums"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <Clock size={9} />
            {t("copilot:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })}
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
              {t("copilot:common.reauthBtn")}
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
            ? t("copilot:card.switchActiveTitle")
            : t("copilot:card.switchTitle")
        }
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`copilot-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`copilot-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`copilot-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
