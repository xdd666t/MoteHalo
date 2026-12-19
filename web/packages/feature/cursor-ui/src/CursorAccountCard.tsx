import React from "react";
import { Clock, Wallet } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import {
  formatCentsUSD,
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  resolveAccountAuthAlert,
  type PlatformCardRenderContext,
} from "@motehalo/ai-sdk";
import { PlatformUsageStrip } from "@motehalo/ai-usage";
import { AccountCardAlertBanner, AccountCardFooter, AccountCardHeader, SortableCardShell } from "@motehalo/ai-workbench";
import type { CursorPayload, CursorQuota } from "./types";

export const CursorAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<CursorPayload, CursorQuota>;
}> = ({ ctx }) => {
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const nowMs = ctx.nowMs ?? Date.now();
  const isBanned = account.status === "banned" || account.status === "disabled";
  const rawIdentity = account.identity || p.name || p.authId || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = (q?.planBadge || p.membershipType || "FREE").toUpperCase();
  const planLabel = q?.planLabel || planBadge;
  const periodLabel = q?.allowancePeriod === "weekly" ? "周窗口余量" : "月窗口余量";
  const subtitle = [
    q?.unifiedBilling ? "统一计费" : undefined,
    p.isEnterprise ? "Enterprise" : p.isTeamMember ? "Team" : undefined,
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const pct = q?.isUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;
  const tone = isBanned ? "danger" : q?.isUnlimited ? "success" : quotaTone(pct);
  const hasWallet = q?.credits?.balanceCents !== undefined;
  const hasOnDemand = q?.onDemandUsedCents !== undefined || q?.teamOnDemandUsedCents !== undefined;
  const hasAutoOrApi = q?.autoPercentUsed !== undefined || q?.apiPercentUsed !== undefined;
  const sandUsage = q?.sandUsage ?? p.sandUsage;

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const authAlert = !isBanned
    ? resolveAccountAuthAlert({
        requiresReauth: account.requiresReauth,
        reauthReason: account.reauthReason,
        quotaError: account.quotaError,
        platformLabel: "Cursor",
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
      testId={`cursor-card-${account.id}`}
    >
      <AccountCardHeader
        platform="cursor"
        title={displayTitle}
        subtitle={subtitle || "Cursor"}
        copyLabel="复制账号标识"
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`cursor-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(rawIdentity)}
        badges={
          <>
            {isBanned && <MoteHaloBadge tone="danger">受限</MoteHaloBadge>}
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(planBadge)}>{planLabel}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                当前
              </MoteHaloBadge>
            )}
          </>
        }
      />

      {isBanned && (
        <AccountCardAlertBanner
          variant="banned"
          message={p.statusReason || "账号当前不可用或已封禁"}
          onOpenRiskTimeline={() => ctx.onOpenDetail("risk")}
        />
      )}

      <div
        className="flex flex-col gap-2 rounded-[10px] px-3 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div className="flex items-center justify-between gap-2 text-[11px]">
          <span style={{ color: "var(--motehalo-text-tertiary)" }}>{periodLabel}</span>
          <div className="flex items-center gap-1.5 font-mono tabular-nums">
            {q?.planLimitCents !== undefined && q.planLimitCents > 0 && (
              <span style={{ color: "var(--motehalo-text-secondary)" }}>
                {formatCentsUSD(q.planUsedCents)} / {formatCentsUSD(q.planLimitCents)}
              </span>
            )}
            <span
              className="font-bold"
              style={{
                color:
                  !q?.hasUsage && !q?.isUnlimited
                    ? "var(--motehalo-text-tertiary)"
                    : tone === "danger"
                      ? "var(--motehalo-danger)"
                      : tone === "warning"
                        ? "var(--motehalo-warning)"
                        : "var(--motehalo-success)",
              }}
            >
              {q?.isUnlimited ? "无限制" : q?.hasUsage ? `${pct}%` : "待刷新"}
            </span>
          </div>
        </div>
        {(q?.hasUsage || q?.isUnlimited) && <MoteHaloProgressBar percent={pct} tone={tone} height={5} />}

        {(hasAutoOrApi || hasWallet || hasOnDemand || sandUsage) && (
          <div className="flex flex-wrap items-center gap-1.5 pt-0.5 text-[10px] font-mono tabular-nums">
            {q?.autoPercentUsed !== undefined && (
              <span
                className="rounded px-1.5 py-0.5"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  color: "var(--motehalo-text-secondary)",
                }}
              >
                Auto {Math.round(q.autoPercentUsed)}%
              </span>
            )}
            {q?.apiPercentUsed !== undefined && (
              <span
                className="rounded px-1.5 py-0.5"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  color: "var(--motehalo-text-secondary)",
                }}
              >
                API {Math.round(q.apiPercentUsed)}%
              </span>
            )}
            {hasWallet && (
              <span
                data-testid={`cursor-wallet-${account.id}`}
                className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-semibold"
                style={{
                  backgroundColor: "var(--motehalo-accent-soft)",
                  color: "var(--motehalo-accent)",
                }}
              >
                <Wallet size={9} />
                钱包 {formatCentsUSD(q?.credits?.balanceCents)}
              </span>
            )}
            {hasOnDemand && (
              <span
                className="rounded px-1.5 py-0.5"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  color: "var(--motehalo-text-secondary)",
                }}
              >
                按量 {formatCentsUSD(q?.onDemandUsedCents ?? q?.teamOnDemandUsedCents)}
                {q?.onDemandLimitCents ?? q?.teamOnDemandLimitCents
                  ? ` / ${formatCentsUSD(q?.onDemandLimitCents ?? q?.teamOnDemandLimitCents)}`
                  : ""}
              </span>
            )}
            {sandUsage && (
              <span
                className="rounded px-1.5 py-0.5"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  color: "var(--motehalo-text-tertiary)",
                }}
              >
                Sand {Math.round(sandUsage.percentUsed)}%{sandUsage.stale ? " (旧)" : ""}
              </span>
            )}
          </div>
        )}

        {q?.allowanceResetAt && q.allowanceResetAt > nowMs ? (
          <div
            className="flex items-center justify-end gap-1 font-mono text-[10px] tabular-nums"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <Clock size={9} />
            {formatRemainingDuration(q.allowanceResetAt, nowMs)}后重置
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
              重新授权
            </button>
          }
        />
      )}

      <PlatformUsageStrip
        platform="cursor"
        accountId={account.id}
        tier={planBadge}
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
            ? "当前已是此账号，点击可再次切号并重启 Cursor"
            : "切到此账号并重启 Cursor"
        }
        switchDisabled={isSwitching || isBanned}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`cursor-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`cursor-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`cursor-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
