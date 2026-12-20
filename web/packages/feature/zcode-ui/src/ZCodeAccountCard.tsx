import "./locales/zh-CN";
import React from "react";
import { Clock, KeyRound, ShieldCheck } from "lucide-react";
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
import { formatZCodeProviderLabel, type ZCodePayload, type ZCodeQuota } from "./types";

export const ZCodeAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<ZCodePayload, ZCodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? { provider: account.partitionKey || "bigmodel" };
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const provider = p.provider || account.partitionKey || "bigmodel";
  const provLabel = formatZCodeProviderLabel(provider);
  const isApiKey = p.authMode === "api_key";

  const rawIdentity = p.displayName || p.email || account.displayName || account.identity || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = isApiKey
    ? "API KEY"
    : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const subtitle = [
    p.email && p.email !== rawIdentity ? maskIdentity(p.email, ctx.privacyMode) : undefined,
    p.teamPlan ? t("zcode:card.teamPlan") : undefined,
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const pct = q?.hasUsage ? q.remainingPercent : 0;
  const tone = quotaTone(pct);
  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert = !isApiKey
    ? resolveAccountAuthAlert({
        requiresReauth: account.requiresReauth,
        reauthReason: account.reauthReason,
        quotaError: account.quotaError,
        platformLabel: "ZCode",
      })
    : null;
  const hasReauthAction = Boolean(!isApiKey && authAlert && ctx.onReauth);
  const alertMessage =
    !isApiKey && (authAlert || account.quotaError)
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
      testId={`zcode-card-${account.id}`}
    >
      <AccountCardHeader
        platform="zcode"
        title={displayTitle}
        subtitle={subtitle || `${provLabel} · ${isApiKey ? "API Key" : "OAuth"}`}
        copyLabel={t("zcode:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`zcode-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(p.email || rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone="neutral">{provLabel}</MoteHaloBadge>
            <MoteHaloBadge tone={isApiKey ? "neutral" : planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("zcode:common.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      <div
        className="flex flex-col gap-2 rounded-[10px] px-3 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        {isApiKey ? (
          <div className="flex items-center justify-between gap-2 text-[11px]">
            <span className="flex items-center gap-1" style={{ color: "var(--motehalo-text-tertiary)" }}>
              <KeyRound size={11} />
              {t("zcode:card.apiKeyMode")}
            </span>
            <span className="font-mono font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {p.apiKeyHint || t("zcode:card.managed")}
            </span>
          </div>
        ) : (
          <>
            <div className="flex items-center justify-between gap-2 text-[11px]">
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>
                {q?.isTeam ? t("zcode:card.teamQuota") : t("zcode:card.billingQuota")}
              </span>
              <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                {q?.hasUsage ? `${Math.round(q.remaining)} / ${Math.round(q.total)} (${pct}%)` : t("zcode:common.pendingRefresh")}
              </span>
            </div>
            {q?.hasUsage ? <MoteHaloProgressBar percent={pct} tone={tone} height={5} /> : null}
            <div
              className="flex items-center justify-between gap-2 text-[10px]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <span className="flex items-center gap-1">
                <ShieldCheck size={10} />
                {t("zcode:card.cryptoIsolated")}
              </span>
              {q?.resetAt && q.resetAt * 1000 > nowMs ? (
                <span className="flex items-center gap-1 font-mono tabular-nums">
                  <Clock size={9} />
                  {t("zcode:common.resetIn", { wait: formatRemainingDuration(q.resetAt * 1000, nowMs) })}
                </span>
              ) : null}
            </div>
          </>
        )}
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
              {t("zcode:common.reauthBtn")}
            </button>
          }
        />
      )}

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={t("zcode:card.switchTitle", { provider: provLabel })}
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`zcode-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={!isApiKey ? ctx.onRefresh : undefined}
        moreButtonTestId={`zcode-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`zcode-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
