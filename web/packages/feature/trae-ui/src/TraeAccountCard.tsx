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
import { formatTraeVariantLabel, formatUSD, isTraeCNVariant } from "./traeHelpers";
import type { TraePayload, TraeQuota } from "./types";

export const TraeAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<TraePayload, TraeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? { variant: "trae_cn" };
  const q = account.quota;
  const chk = p.checkin;
  const nowMs = ctx.nowMs ?? Date.now();
  const variant = p.variant || account.partitionKey || "trae_cn";
  const isCN = isTraeCNVariant(variant);
  const variantLabel = formatTraeVariantLabel(variant);
  const rawTitle = p.nickname || account.identity || p.userId || account.id;
  const copyId = account.identity || p.userId || p.nickname || account.id;
  const displayTitle = maskIdentity(rawTitle, ctx.privacyMode);
  const planLabel = (q?.planLabel || p.planType || "FREE").toUpperCase();
  const subtitle = [`Trae ${variantLabel}`, p.region, account.notes].filter(Boolean).join(" · ");
  const resetAt = q?.resetAt || q?.nextBillingAt || p.planResetAt;

  const pct = q?.creditsUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;
  const tone = q?.creditsUnlimited ? "success" : q?.usageExhausted ? "danger" : quotaTone(pct);

  const primaryMetric = (() => {
    if (!q) return { label: t("trae:card.quotaStatus"), value: t("trae:card.pendingRefresh"), detail: "" };
    if (q.creditsUnlimited)
      return {
        label: t("trae:card.creditsQuota"),
        value: t("trae:card.unlimited"),
        detail: t("trae:card.cnUnlimitedDetail"),
      };
    if (q.usageModel === "credits") {
      return {
        label: t("trae:card.availableCredits"),
        value: `${formatCredits(q.creditsRemaining)} / ${formatCredits(q.creditsLimit)}`,
        detail: t("trae:card.usedDetail", { value: formatCredits(q.creditsUsed) }),
      };
    }
    if (q.usageModel === "fast_request") {
      return {
        label: t("trae:card.fastRequestLeft"),
        value: `${formatCredits(q.fastRequestAvailable ?? Math.max(0, (q.fastRequestLimit ?? 0) - (q.fastRequestUsed ?? 0)))} / ${formatCredits(q.fastRequestLimit)}`,
        detail: t("trae:card.usedDetail", { value: formatCredits(q.fastRequestUsed) }),
      };
    }
    if (q.usageModel === "usd") {
      return {
        label: t("trae:card.usdQuotaUsage"),
        value: `${formatUSD(q.spentUsd)} / ${formatUSD(q.totalUsd)}`,
        detail: q.payAsYouGoOpen ? t("trae:card.paygOpen", { value: formatUSD(q.payAsYouGoUsd) }) : "",
      };
    }
    return {
      label: t("trae:card.remainingQuota"),
      value: q.hasUsage ? `${pct}%` : t("trae:card.pendingRefresh"),
      detail: "",
    };
  })();

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const isCheckingIn = Boolean(ctx.busyCheckin);
  const authAlert = resolveAccountAuthAlert({
    requiresReauth: account.requiresReauth,
    reauthReason: account.reauthReason,
    quotaError: account.quotaError || p.statusReason,
    platformLabel: "Trae",
  });
  const hasReauthAction = Boolean(authAlert && ctx.onReauth);
  const alertMessage = authAlert
    ? authAlert.summary
    : account.quotaError || p.statusReason || undefined;
  const alertDetail =
    authAlert && authAlert.rawDetail !== authAlert.summary ? authAlert.rawDetail : undefined;

  return (
    <SortableCardShell
      id={account.id}
      sortable={Boolean(ctx.sortable)}
      isActive={ctx.isActive}
      selected={ctx.isSelected}
      testId={`trae-card-${account.id}`}
    >
      <AccountCardHeader
        platform="trae"
        title={displayTitle}
        subtitle={subtitle}
        copyLabel={t("trae:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`trae-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(copyId)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={isCN ? "warning" : "neutral"}>{variantLabel}</MoteHaloBadge>
            <MoteHaloBadge tone={planBadgeTone(planLabel)}>{planLabel}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("trae:card.active")}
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
          <span style={{ color: "var(--motehalo-text-tertiary)" }}>{primaryMetric.label}</span>
          <div className="flex items-center gap-1.5 font-mono tabular-nums">
            <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {primaryMetric.value}
            </span>
            {q?.hasUsage && !q.creditsUnlimited && (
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
        {(q?.hasUsage || q?.creditsUnlimited) && (
          <MoteHaloProgressBar percent={pct} tone={tone} height={5} />
        )}
        <div
          className="flex flex-wrap items-center justify-between gap-2 text-[10px] font-mono"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <span>
            {primaryMetric.detail ||
              t(q?.isCanceled ? "trae:card.canceled" : q?.usageExhausted ? "trae:card.exhausted" : "trae:card.normal")}
          </span>
          {resetAt && resetAt > nowMs ? (
            <span className="inline-flex items-center gap-0.5 tabular-nums">
              <Clock size={9} />
              {t("trae:card.resetIn", { duration: formatRemainingDuration(resetAt, nowMs) })}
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
              {t("trae:card.relogin")}
            </button>
          }
        />
      )}

      <PlatformUsageStrip
        platform="trae"
        accountId={account.id}
        tier={planLabel}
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
        switchTitle={t(ctx.isActive ? "trae:card.switchTitleActive" : "trae:card.switchTitle")}
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawTitle)}
        exportTestId={`trae-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawTitle) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`trae-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`trae-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        checkin={
          isCN && ctx.onCheckin
            ? {
                checkedInToday: Boolean(chk?.checkedInToday),
                busy: isCheckingIn,
                testId: `trae-checkin-${account.id}`,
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
