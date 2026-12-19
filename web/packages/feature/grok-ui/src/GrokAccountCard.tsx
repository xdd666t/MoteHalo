import React from "react";
import { Clock, KeyRound } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import {
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  resolveAccountAuthAlert,
  type PlatformCardRenderContext,
} from "@motehalo/ai-sdk";
import { AccountCardAlertBanner, AccountCardFooter, AccountCardHeader, SortableCardShell } from "@motehalo/ai-workbench";
import type { GrokPayload, GrokQuota } from "./types";

function formatCents(cents?: number): string {
  return `$${((cents ?? 0) / 100).toFixed(2)}`;
}

export const GrokAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<GrokPayload, GrokQuota>;
}> = ({ ctx }) => {
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const isApiKey = p.authMode === "api_key";
  const rawIdentity = account.displayName || p.email || account.identity || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = isApiKey
    ? "API KEY"
    : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const subtitle = isApiKey
    ? [p.apiModel || "xAI Official Key", p.apiBaseUrl, account.notes].filter(Boolean).join(" · ")
    : [p.email && p.email !== rawIdentity ? maskIdentity(p.email, ctx.privacyMode) : undefined, account.notes]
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
        platformLabel: "Grok",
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
      testId={`grok-card-${account.id}`}
    >
      <AccountCardHeader
        platform="grok"
        title={displayTitle}
        subtitle={subtitle || "Grok CLI"}
        copyLabel="复制 Grok 标识"
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`grok-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={isApiKey ? "neutral" : planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                当前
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
            <span className="flex items-center gap-1.5" style={{ color: "var(--motehalo-text-secondary)" }}>
              <KeyRound size={12} />
              <span>通过 XAI_API_KEY 注入（不写入 config.toml）</span>
            </span>
          </div>
        ) : (
          <>
            <div className="flex items-center justify-between gap-2 text-[11px]">
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>
                {q?.periodType?.toUpperCase().includes("WEEK") ? "周配额剩余" : "周期配额剩余"}
              </span>
              <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                {q?.hasUsage ? `${pct}%` : "待刷新"}
              </span>
            </div>
            {q?.hasUsage ? <MoteHaloProgressBar percent={pct} tone={tone} height={5} /> : null}
            <div className="flex flex-wrap items-center justify-between gap-1 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {q?.prepaidBalanceCents !== undefined ? (
                <span className="font-mono tabular-nums">预付余额 {formatCents(q.prepaidBalanceCents)}</span>
              ) : (
                <span />
              )}
              {q?.periodEndMs && q.periodEndMs > nowMs ? (
                <span className="flex items-center gap-1 font-mono tabular-nums">
                  <Clock size={9} />
                  {formatRemainingDuration(q.periodEndMs, nowMs)}后重置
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
              重新授权
            </button>
          }
        />
      )}

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={isApiKey ? "设为当前 API Key（启动终端时自动注入环境变量）" : "切到此 Grok CLI 账号（写入 ~/.grok/auth.json）"}
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`grok-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={isApiKey ? undefined : ctx.onRefresh}
        moreButtonTestId={`grok-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`grok-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
