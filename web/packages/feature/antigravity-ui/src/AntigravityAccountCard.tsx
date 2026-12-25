import "./locales/zh-CN";
import React from "react";
import { AlertTriangle, Clock, Copy, ExternalLink } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatLiveQuotaTooltip,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  resolveAccountAuthAlert,
  type PlatformCardRenderContext,
} from "@motehalo/ai-sdk";
import { PlatformUsageStrip } from "@motehalo/ai-usage";
import {
  AccountCardAlertBanner,
  AccountCardFooter,
  AccountCardHeader,
  SortableCardShell,
} from "@motehalo/ai-workbench";
import { AntigravityCliActionButton } from "./cli/AntigravityCliActionButton";
import {
  formatAntigravityTier,
  getAntigravityForbiddenHint,
  getEffectiveAntigravityQuota,
  isAntigravityDisabled,
  isAntigravityCliSignInError,
  resolveAntigravityAlertAction,
} from "./antigravityHelpers";
import { useOptionalAgyCliController } from "./cli/useAgyCliInstaller";
import type { AntigravityPayload, AntigravityQuota } from "./types";

export const AntigravityAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<AntigravityPayload, AntigravityQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const agyCli = useOptionalAgyCliController();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const disabled = isAntigravityDisabled(account);
  const nowMs = ctx.nowMs ?? Date.now();
  const tier = formatAntigravityTier(q?.subscriptionTier);
  const eff = getEffectiveAntigravityQuota(q?.buckets, nowMs, { isForbidden: q?.isForbidden });
  const credits = q?.credits ?? [];
  const rawIdentity = account.identity || account.displayName || account.id;
  const title = maskIdentity(rawIdentity, ctx.privacyMode);
  const subtitle = [credits.length > 0 ? `AI Credits ${credits[0]?.amount}` : "", account.notes]
    .filter(Boolean)
    .join(" · ");

  const alertAction = resolveAntigravityAlertAction(account, {
    agyCliReady: agyCli?.ready ?? false,
    agyCliInstalling: agyCli?.busy ?? false,
    hasInstallHandler: Boolean(agyCli),
  });

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const validationUrl = isAntigravityCliSignInError(account) ? "" : p.validationUrl;
  const hasValidationActions = Boolean(validationUrl && (ctx.onCopyText || ctx.onOpenExternal));
  const hasCliAction = Boolean(
    alertAction?.kind === "install_cli" || alertAction?.kind === "refresh",
  );
  const hasReauthAction = Boolean(alertAction?.kind === "reauth" && ctx.onReauth);
  const authAlert =
    hasReauthAction && !p.pendingOAuth
      ? resolveAccountAuthAlert({
          requiresReauth: account.requiresReauth,
          reauthReason: account.reauthReason,
          quotaError: account.quotaError,
          platformLabel: "Antigravity",
        })
      : null;
  const hasInlineAlertActions = hasValidationActions || hasCliAction || hasReauthAction;
  const alertMessage =
    account.requiresReauth || disabled || q?.isForbidden || p.pendingOAuth || account.quotaError
      ? (authAlert?.summary ??
          account.quotaError) ||
        p.disabledReason ||
        account.reauthReason ||
        (p.pendingOAuth ? t("antigravity:card.alertPendingOAuth") : t("antigravity:card.alertVerifyFallback"))
      : undefined;
  const alertDetail =
    authAlert && authAlert.rawDetail !== authAlert.summary ? authAlert.rawDetail : undefined;

  return (
    <SortableCardShell
      id={account.id}
      sortable={Boolean(ctx.sortable)}
      isActive={ctx.isActive}
      selected={ctx.isSelected}
      testId={`ag-card-${account.id}`}
    >
      <AccountCardHeader
        platform="antigravity"
        title={title}
        subtitle={subtitle}
        copyLabel={t("antigravity:card.copyEmail")}
        errorReason={alertMessage && !hasInlineAlertActions ? alertMessage : undefined}
        errorTestId={`ag-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {p.pendingOAuth && <MoteHaloBadge tone="warning">{t("antigravity:card.pendingAuthBadge")}</MoteHaloBadge>}
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(tier)}>{tier}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("antigravity:card.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      {/* 分组配额桶（Gemini / Claude · 5h / Weekly） */}
      {eff.buckets.length > 0 ? (
        <div className="grid grid-cols-2 gap-2">
          {eff.buckets.map(({ bucket: b, effective }) => {
            const pct = effective.percentage;
            const tone = quotaTone(pct);
            const danger = tone === "danger";
            const liveTip = formatLiveQuotaTooltip(
              effective.live,
              ctx.usageCurrency ?? "USD",
              ctx.usageFxRate ?? 1,
            );
            return (
              <div
                key={b.key}
                title={liveTip}
                className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  border: danger ? "1px solid var(--motehalo-danger)" : "1px solid transparent",
                }}
              >
                <div className="flex items-center justify-between gap-1.5">
                  <span
                    className="truncate text-[11px] font-medium"
                    style={{ color: "var(--motehalo-text-secondary)" }}
                  >
                    {b.label}
                  </span>
                  <span
                    className="font-mono text-[13px] font-bold leading-none tabular-nums"
                    style={{
                      color: danger
                        ? "var(--motehalo-danger)"
                        : tone === "warning"
                          ? "var(--motehalo-warning)"
                          : effective.predictedRestored
                            ? "var(--motehalo-success)"
                            : "var(--motehalo-text-primary)",
                    }}
                  >
                    {pct}%
                  </span>
                </div>
                <MoteHaloProgressBar percent={pct} tone={tone} height={4} />
                <div
                  className="flex items-center gap-1 truncate font-sans text-[10.5px] leading-[15px] tabular-nums"
                  style={{
                    color: effective.expiredReset
                      ? "var(--motehalo-success-text)"
                      : "var(--motehalo-text-tertiary)",
                  }}
                >
                  <Clock size={10} className="shrink-0 opacity-75" />
                  <span className="truncate">{effective.resetLabel}</span>
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        <div
          className="rounded-[10px] px-3 py-2.5 text-xs"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-tertiary)",
          }}
        >
          {p.pendingOAuth
            ? t("antigravity:card.placeholderHint")
            : q?.isForbidden
              ? getAntigravityForbiddenHint(account)
              : t("antigravity:card.noBucketsHint")}
        </div>
      )}

      {/* 缺少 aicode Scope 预警条 */}
      {p.scopeWarning &&
        !(account.requiresReauth || disabled || q?.isForbidden || p.pendingOAuth || account.quotaError) && (
          <div
            data-testid={`ag-scope-warn-${account.id}`}
            className="flex items-center justify-between gap-2 rounded-[9px] px-2.5 py-1.5 text-[11px]"
            style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning)" }}
          >
            <span className="flex min-w-0 items-center gap-1.5 truncate">
              <AlertTriangle size={12} className="shrink-0" />
              <span className="truncate">{p.scopeWarning}</span>
            </span>
            {ctx.onReauth && (
              <button
                type="button"
                onPointerDown={(e) => e.stopPropagation()}
                onClick={ctx.onReauth}
                className="shrink-0 font-semibold underline cursor-pointer"
              >
                {t("antigravity:card.reauth")}
              </button>
            )}
          </div>
        )}

      {/* 403 验证 / CLI 缺失 / 失效告警条（悬停展示完整原文，点击文案直达风控时间线，右侧保留恢复操作） */}
      {alertMessage && hasInlineAlertActions && (
        <AccountCardAlertBanner
          message={alertMessage}
          detail={alertDetail}
          testId={`ag-alert-banner-${account.id}`}
          onOpenRiskTimeline={() => ctx.onOpenDetail("risk")}
          actions={
            <>
              {validationUrl && (
                <>
                  {ctx.onCopyText && (
                    <button
                      type="button"
                      data-testid={`ag-copy-validation-${account.id}`}
                      title={t("antigravity:card.copyValidationTitle")}
                      onPointerDown={(e) => e.stopPropagation()}
                      onClick={() =>
                        ctx.onCopyText?.(validationUrl, t("antigravity:card.validationLinkLabel"))
                      }
                      className="inline-flex items-center gap-0.5 font-semibold underline cursor-pointer"
                    >
                      <Copy size={10} />
                      {t("antigravity:card.copyLink")}
                    </button>
                  )}
                  {ctx.onOpenExternal && (
                    <button
                      type="button"
                      onPointerDown={(e) => e.stopPropagation()}
                      onClick={() => ctx.onOpenExternal?.(validationUrl)}
                      className="inline-flex items-center gap-0.5 font-semibold underline cursor-pointer"
                    >
                      {t("antigravity:card.verifyNow")}
                      <ExternalLink size={10} />
                    </button>
                  )}
                </>
              )}
              {(alertAction?.kind === "install_cli" || alertAction?.kind === "refresh") && (
                <AntigravityCliActionButton
                  action={alertAction}
                  testIdPrefix="ag"
                  accountId={account.id}
                  isRefreshing={isRefreshing}
                  onInstall={agyCli ? () => void agyCli.installOrReveal() : undefined}
                  onRefresh={ctx.onRefresh}
                />
              )}
              {alertAction?.kind === "reauth" && ctx.onReauth && (
                <button
                  type="button"
                  data-testid={`ag-reauth-${account.id}`}
                  onPointerDown={(e) => e.stopPropagation()}
                  onClick={ctx.onReauth}
                  className="font-semibold underline cursor-pointer"
                >
                  {alertAction.label}
                </button>
              )}
            </>
          }
        />
      )}

      {/* 本轮周用量与预测周额度摘要行（点击打开统计浮窗） */}
      <PlatformUsageStrip
        platform="antigravity"
        accountId={account.id}
        tier={tier}
        summary={ctx.usageSummary}
        currency={ctx.usageCurrency ?? "USD"}
        fxRate={ctx.usageFxRate ?? 1}
        testId={`ag-usage-strip-${account.id}`}
        onOpenUsage={
          ctx.onOpenUsage
            ? () => ctx.onOpenUsage?.(ctx.usageSummary?.accountKey || rawIdentity)
            : undefined
        }
      />

      {/* 底栏动作 */}
      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={t(ctx.isActive ? "antigravity:card.switchTitleActive" : "antigravity:card.switchTitle")}
        switchDisabled={isSwitching || Boolean(p.pendingOAuth && !account.hasCredentials)}
        onSwitch={ctx.onSwitch}
        launchOptionsTitle={t("antigravity:card.launchOptionsTitle")}
        launchOptionsAriaLabel={t("antigravity:card.launchOptionsAria")}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`ag-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`ag-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`ag-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        detailTestId={`ag-detail-${account.id}`}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
