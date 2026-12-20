import "../locales/zh-CN";
import React from "react";
import { Clock, KeyRound } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatLiveQuotaTooltip,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  resolveAccountAuthAlert,
  type EffectiveWindowQuota,
  type PlatformCardRenderContext,
} from "@motehalo/ai-sdk";
import { PlatformUsageStrip } from "@motehalo/ai-usage";
import { AccountCardAlertBanner, AccountCardFooter, AccountCardHeader, SortableCardShell } from "@motehalo/ai-workbench";
import {
  codexPlanLabel,
  getCodexSubscriptionInfo,
  getCodexWindowLabels,
  getEffectiveCodexQuota,
  isCodexDisabled,
  isCodexPaidAccountActive,
  isCodexPaidPlan,
} from "../codexHelpers";
import { CodexSubscriptionStrip } from "./CodexSubscriptionStrip";
import { CodexResetDetails } from "./CodexResetDetails";
import { CodexApiKeyCardOAuthBinder } from "./CodexApiKeyOAuthBinder";
import type { CodexPayload, CodexQuota } from "../types";

const CodexWindowTile: React.FC<{
  readonly label: string;
  readonly window: EffectiveWindowQuota;
  readonly currency?: string;
  readonly fxRate?: number;
}> = ({ label, window: win, currency, fxRate }) => {
  const clamped = win.percentage;
  const tone = quotaTone(clamped);
  const danger = tone === "danger";
  const liveTip = formatLiveQuotaTooltip(win.live, currency, fxRate);
  const pctColor =
    tone === "danger"
      ? "var(--motehalo-danger)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : win.predictedRestored
          ? "var(--motehalo-success)"
          : "var(--motehalo-text-primary)";

  return (
    <div
      title={liveTip}
      className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: danger
          ? "1px solid var(--motehalo-danger)"
          : "1px solid color-mix(in srgb, var(--motehalo-border) 55%, transparent)",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[11px] font-medium"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {label}
        </span>
        <span
          className="font-mono text-[13px] font-bold leading-none tabular-nums"
          style={{ color: pctColor }}
        >
          {clamped}%
        </span>
      </div>
      <MoteHaloProgressBar percent={clamped} tone={tone} height={4} />
      <div
        className="flex items-center gap-1 truncate font-mono text-[10px] leading-[14px] tabular-nums"
        style={{
          color: win.expiredReset ? "var(--motehalo-success)" : "var(--motehalo-text-tertiary)",
        }}
      >
        <Clock size={10} className="shrink-0 opacity-75" />
        <span className="truncate">{win.resetLabel}</span>
      </div>
    </div>
  );
};

export const CodexAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<CodexPayload, CodexQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isApiKey = p.authMode === "apikey";
  const disabled = isCodexDisabled(account);
  const nowMs = ctx.nowMs ?? Date.now();
  const rawIdentity = account.identity || account.displayName || account.id;
  const primaryTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planLabel = codexPlanLabel(account);
  const eff = getEffectiveCodexQuota(q, nowMs);
  const winLabels = getCodexWindowLabels(q, nowMs);
  const subInfo = !isApiKey
    ? getCodexSubscriptionInfo(p.subscriptionActiveUntil, nowMs, isCodexPaidAccountActive(account))
    : null;
  const showMissingSub = !isApiKey && !subInfo && isCodexPaidPlan(p.planType);
  const workspaceName =
    p.accountName ||
    (account.displayName && account.displayName !== rawIdentity ? account.displayName : "");
  const subtitle = [
    workspaceName || "Codex",
    isApiKey ? "API Key" : "",
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert =
    !isApiKey && !p.deviceRestricted
      ? resolveAccountAuthAlert({
          requiresReauth: account.requiresReauth,
          reauthReason: account.reauthReason,
          quotaError: account.quotaError,
          tokenRevoked: p.tokenRevoked,
          platformLabel: "Codex",
        })
      : null;
  const hasReauthAction = Boolean((authAlert || disabled) && !isApiKey && ctx.onReauth);
  const alertMessage = p.deviceRestricted
    ? p.deviceRestrictedReason || account.quotaError
    : disabled
      ? p.disabledReason || authAlert?.summary || account.reauthReason || account.quotaError
      : authAlert
        ? authAlert.summary
        : account.quotaError || undefined;
  const alertDetail =
    authAlert && authAlert.rawDetail !== authAlert.summary ? authAlert.rawDetail : undefined;
  const switchBlockedByAuth = !isApiKey && Boolean(p.deviceRestricted || authAlert);

  return (
    <SortableCardShell
      id={account.id}
      sortable={Boolean(ctx.sortable)}
      isActive={ctx.isActive}
      selected={ctx.isSelected}
      testId={`codex-card-${account.id}`}
    >
      <AccountCardHeader
        platform="codex"
        title={primaryTitle}
        subtitle={subtitle}
        copyLabel={isApiKey ? t("codex:card.copyAccount") : t("codex:card.copyEmail")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`codex-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(planLabel)}>{planLabel}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("codex:card.active")}
              </MoteHaloBadge>
            )}
          </>
        }
        subtitleRight={
          !isApiKey && q && (q.resetCreditsAvailable ?? 0) > 0 ? (
            <CodexResetDetails
              key={account.id}
              account={account}
              onRefresh={ctx.onRefresh}
              title={workspaceName && !ctx.privacyMode ? `${primaryTitle} · ${workspaceName}` : primaryTitle}
              quota={q}
              nowMs={nowMs}
            />
          ) : undefined
        }
      />

      {/* 主体 */}
      {isApiKey ? (
        <div
          className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2.5 text-xs"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className="inline-flex items-center gap-1.5"
              style={{ color: "var(--motehalo-text-secondary)" }}
            >
              <KeyRound size={12} />
              {t("codex:card.keyFingerprint")}
            </span>
            <span className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-primary)" }}>
              {p.apiKeyMasked || "sk-••••"}
            </span>
          </div>
          {p.apiBaseUrl && (
            <div className="flex items-center justify-between gap-2">
              <span className="shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("codex:card.apiBaseUrl")}
              </span>
              <span
                className="truncate font-mono text-[11px]"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                {p.apiBaseUrl}
              </span>
            </div>
          )}
          {p.apiModel && (
            <div className="flex items-center justify-between gap-2">
              <span className="shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("codex:card.defaultModel")}
              </span>
              <span
                className="truncate font-mono text-[11px]"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                {p.apiModel}
              </span>
            </div>
          )}
          {p.apiBaseUrl && (
            <div className="pt-0.5">
              <CodexApiKeyCardOAuthBinder
                accountId={account.id}
                accountLabel={primaryTitle}
                boundOAuthAccountId={p.boundOAuthAccountId}
                isActive={ctx.isActive}
                privacyMode={ctx.privacyMode}
              />
            </div>
          )}
        </div>
      ) : q && eff ? (
        <div className="flex flex-col gap-1.5">
          <div className={eff.hourly && eff.weekly ? "grid grid-cols-2 gap-2" : "grid grid-cols-1 gap-2"}>
            {eff.hourly && (
              <CodexWindowTile
                label={winLabels.hourlyFull}
                window={eff.hourly}
                currency={ctx.usageCurrency}
                fxRate={ctx.usageFxRate}
              />
            )}
            {eff.weekly && (
              <CodexWindowTile
                label={winLabels.weeklyFull}
                window={eff.weekly}
                currency={ctx.usageCurrency}
                fxRate={ctx.usageFxRate}
              />
            )}
          </div>
          {q.codeReviewPresent && (
            <div className="flex flex-wrap items-center gap-1.5 text-[10px] font-mono tabular-nums">
              <span
                className="rounded px-1.5 py-0.5"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  color: "var(--motehalo-text-secondary)",
                }}
              >
                Code Review {q.codeReviewPercentage}%
              </span>
            </div>
          )}
        </div>
      ) : (
        <div
          className="rounded-[10px] px-3 py-2.5 text-xs"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-tertiary)",
          }}
        >
          {t("codex:card.noQuotaHint")}
        </div>
      )}

      {/* 异常 / 失效 / 设备受限提示（悬停展示完整原文，点击文案直达风控时间线） */}
      {alertMessage && hasReauthAction && (
        <AccountCardAlertBanner
          message={alertMessage}
          detail={alertDetail}
          testId={`codex-alert-banner-${account.id}`}
          onOpenRiskTimeline={() => ctx.onOpenDetail("risk")}
          actions={
            <button
              type="button"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={ctx.onReauth}
              className="shrink-0 font-semibold underline cursor-pointer"
            >
              {t("codex:card.reauthBtn")}
            </button>
          }
        />
      )}

      <div className="flex flex-col gap-1.5">
        {!isApiKey && (subInfo || showMissingSub) && (
          <CodexSubscriptionStrip
            accountId={account.id}
            info={subInfo}
            showMissingHint={showMissingSub}
            isRefreshing={isRefreshing}
            onRefresh={ctx.onRefresh}
          />
        )}
        <PlatformUsageStrip
          platform="codex"
          accountId={account.id}
          tier={planLabel}
          summary={ctx.usageSummary}
          currency={ctx.usageCurrency ?? "USD"}
          fxRate={ctx.usageFxRate ?? 1}
          onOpenUsage={
            ctx.onOpenUsage
              ? () =>
                  ctx.onOpenUsage?.(
                    ctx.usageSummary?.accountKey || account.identity || account.displayName || account.id,
                  )
              : undefined
          }
        />
      </div>

      {/* 底栏动作 */}
      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={
          switchBlockedByAuth
            ? t("codex:card.switchBlocked")
            : ctx.isActive
              ? t("codex:card.switchActiveTitle")
              : t("codex:card.switchTitle")
        }
        switchDisabled={isSwitching || switchBlockedByAuth}
        onSwitch={ctx.onSwitch}
        launchOptionsTitle={t("codex:card.launchOptions")}
        launchOptionsAriaLabel={t("codex:card.launchOptions")}
        launchOptionsDisabled={isSwitching}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`codex-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={!isApiKey ? ctx.onRefresh : undefined}
        moreButtonTestId={`codex-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`codex-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
