import "./locales/zh-CN";
import React from "react";
import { Clock, Coins } from "lucide-react";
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
import {
  formatWorkBuddyPartitionLabel,
  isWorkBuddyCN,
  type WorkBuddyPayload,
  type WorkBuddyQuota,
} from "./types";

export const WorkBuddyAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<WorkBuddyPayload, WorkBuddyQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const chk = p.checkin;
  const nowMs = ctx.nowMs ?? Date.now();
  const rawIdentity = p.nickname || account.identity || p.uid || account.id;
  const copyId = account.identity || p.uid || p.nickname || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const groups = q?.groups ?? [];
  const hasExpiring24h = (q?.expiring24h ?? 0) > 0;
  const isCN = isWorkBuddyCN(p.partition || account.partitionKey, p.domain);
  const partLabel = formatWorkBuddyPartitionLabel(p.partition || account.partitionKey, p.domain);
  const subtitle = [`WorkBuddy ${partLabel}`, p.enterpriseName, account.notes]
    .filter(Boolean)
    .join(" · ");

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const isCheckingIn = Boolean(ctx.busyCheckin);
  const authAlert = resolveAccountAuthAlert({
    requiresReauth: account.requiresReauth,
    reauthReason: account.reauthReason,
    quotaError: account.quotaError,
    platformLabel: "WorkBuddy",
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
      testId={`wb-card-${account.id}`}
    >
      <AccountCardHeader
        platform="workbuddy"
        title={displayTitle}
        subtitle={subtitle}
        copyLabel={t("workbuddy:card.copyLabel")}
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`wb-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(copyId)}
        badges={
          <>
            {authAlert && <MoteHaloBadge tone="danger">{authAlert.badgeLabel}</MoteHaloBadge>}
            {!isCN && <MoteHaloBadge tone="neutral">{t("workbuddy:card.globalBadge")}</MoteHaloBadge>}
            <MoteHaloBadge tone={planBadgeTone(q?.planBadge)}>{q?.planLabel || t("workbuddy:card.pendingRefresh")}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("workbuddy:card.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      {/* 总积分主视觉 + 24h 临期预警 */}
      <div
        className="flex items-center justify-between gap-2 rounded-[10px] px-3 py-2"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div className="min-w-0">
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("workbuddy:card.availableTotal")}
          </div>
          <div className="mt-0.5 flex items-baseline gap-2">
            <span
              className="font-mono text-[20px] font-bold leading-none tabular-nums"
              style={{ color: "var(--motehalo-text-primary)" }}
            >
              {q?.unlimited ? t("workbuddy:card.unlimited") : q?.hasTotalLeft ? formatCredits(q.totalLeft) : "--"}
            </span>
            {q && !q.dosageNormal && q.dosageMessage && (
              <span
                className="truncate text-[11px] font-medium"
                style={{ color: "var(--motehalo-warning)" }}
              >
                {q.dosageMessage}
              </span>
            )}
          </div>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-1">
          {hasExpiring24h && (
            <MoteHaloBadge tone="warning">
              {t("workbuddy:card.expiring24h", { value: formatCredits(q?.expiring24h) })}
            </MoteHaloBadge>
          )}
          {q?.packages && q.packages.length > 0 && (
            <button
              type="button"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={() => ctx.onOpenDetail()}
              className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline"
              style={{ color: "var(--motehalo-accent-text)" }}
            >
              <Coins size={11} />
              {t("workbuddy:card.viewPackages", { count: q.packages.length })}
            </button>
          )}
        </div>
      </div>

      {/* 四分组积分明细条 */}
      {groups.length > 0 && (
        <div className="flex flex-col gap-1.5">
          {groups.map((g) => {
            const tone = g.unlimited ? "success" : quotaTone(g.remainPct);
            return (
              <div key={g.kind} className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2 text-[11px]">
                  <span
                    className="flex min-w-0 items-center gap-1.5"
                    style={{ color: "var(--motehalo-text-secondary)" }}
                  >
                    <span className="font-medium">{g.label}</span>
                    {g.expiring && (
                      <span
                        className="rounded px-1 text-[10px] font-semibold"
                        style={{
                          backgroundColor: "var(--motehalo-warning-soft)",
                          color: "var(--motehalo-warning)",
                        }}
                      >
                        {t("workbuddy:card.expiringTag")}
                      </span>
                    )}
                  </span>
                  <div className="flex shrink-0 items-center gap-2 font-mono tabular-nums">
                    <span style={{ color: "var(--motehalo-text-primary)" }}>
                      {g.unlimited
                        ? t("workbuddy:card.infiniteShort")
                        : `${formatCredits(g.left)} / ${formatCredits(g.total)}`}
                    </span>
                    {g.timeMs && g.timeMs > nowMs && (
                      <span
                        className="inline-flex items-center gap-0.5 text-[10px]"
                        style={{
                          color: g.expiring ? "var(--motehalo-warning)" : "var(--motehalo-text-tertiary)",
                        }}
                      >
                        <Clock size={9} />
                        {formatRemainingDuration(g.timeMs, nowMs)}
                      </span>
                    )}
                  </div>
                </div>
                <MoteHaloProgressBar percent={g.unlimited ? 100 : g.remainPct} tone={tone} height={4} />
              </div>
            );
          })}
        </div>
      )}

      {/* 异常 / 重授权提示（仅含可点击恢复操作时展示；纯异常改在顶栏红感叹号悬停展示） */}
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
              {t("workbuddy:card.relogin")}
            </button>
          }
        />
      )}

      <PlatformUsageStrip
        platform="workbuddy"
        accountId={account.id}
        tier={q?.planBadge || q?.planLabel || "FREE"}
        summary={ctx.usageSummary}
        currency={ctx.usageCurrency ?? "USD"}
        fxRate={ctx.usageFxRate ?? 1}
        onOpenUsage={
          ctx.onOpenUsage
            ? () => ctx.onOpenUsage?.(ctx.usageSummary?.accountKey || copyId)
            : undefined
        }
      />

      {/* 底栏动作 */}
      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={t(ctx.isActive ? "workbuddy:card.switchTitleActive" : "workbuddy:card.switchTitle")}
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`wb-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        refreshTitle={t("workbuddy:card.refreshTitle")}
        refreshAriaLabel={t("workbuddy:card.refreshTitle")}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`wb-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`wb-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        checkin={
          isCN && ctx.onCheckin
            ? {
                checkedInToday: Boolean(chk?.checkedInToday),
                busy: isCheckingIn,
                testId: `wb-checkin-${account.id}`,
                onClick: ctx.onCheckin,
              }
            : undefined
        }
        detailLabel={t("workbuddy:card.detailLabel")}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
