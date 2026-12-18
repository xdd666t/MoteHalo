import React from "react";
import { Clock, Coins } from "lucide-react";
import { MoteBadge, MoteProgressBar } from "@mote/core-design-system";
import {
  formatCredits,
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  resolveAccountAuthAlert,
  type PlatformCardRenderContext,
} from "@mote/ai-sdk";
import { PlatformUsageStrip } from "@mote/ai-usage";
import { AccountCardAlertBanner, AccountCardFooter, AccountCardHeader, SortableCardShell } from "@mote/ai-workbench";
import {
  formatWorkBuddyPartitionLabel,
  isWorkBuddyCN,
  type WorkBuddyPayload,
  type WorkBuddyQuota,
} from "./types";

export const WorkBuddyAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<WorkBuddyPayload, WorkBuddyQuota>;
}> = ({ ctx }) => {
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
        copyLabel="复制账号标识"
        errorReason={alertMessage && !hasReauthAction ? alertMessage : undefined}
        errorTestId={`wb-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(copyId)}
        badges={
          <>
            {authAlert && <MoteBadge tone="danger">{authAlert.badgeLabel}</MoteBadge>}
            {!isCN && <MoteBadge tone="neutral">AI 国际版</MoteBadge>}
            <MoteBadge tone={planBadgeTone(q?.planBadge)}>{q?.planLabel || "待刷新"}</MoteBadge>
            {ctx.isActive && (
              <MoteBadge tone="success" dot>
                当前
              </MoteBadge>
            )}
          </>
        }
      />

      {/* 总积分主视觉 + 24h 临期预警 */}
      <div
        className="flex items-center justify-between gap-2 rounded-[10px] px-3 py-2"
        style={{ backgroundColor: "var(--mote-surface-subtle)" }}
      >
        <div className="min-w-0">
          <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
            可用总积分
          </div>
          <div className="mt-0.5 flex items-baseline gap-2">
            <span
              className="font-mono text-[20px] font-bold leading-none tabular-nums"
              style={{ color: "var(--mote-text-primary)" }}
            >
              {q?.unlimited ? "无限制" : q?.hasTotalLeft ? formatCredits(q.totalLeft) : "--"}
            </span>
            {q && !q.dosageNormal && q.dosageMessage && (
              <span
                className="truncate text-[11px] font-medium"
                style={{ color: "var(--mote-warning)" }}
              >
                {q.dosageMessage}
              </span>
            )}
          </div>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-1">
          {hasExpiring24h && (
            <MoteBadge tone="warning">24h 到期 {formatCredits(q?.expiring24h)}</MoteBadge>
          )}
          {q?.packages && q.packages.length > 0 && (
            <button
              type="button"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={() => ctx.onOpenDetail("all")}
              className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline"
              style={{ color: "var(--mote-accent)" }}
            >
              <Coins size={11} />
              查看 {q.packages.length} 个积分包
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
                    style={{ color: "var(--mote-text-secondary)" }}
                  >
                    <span className="font-medium">{g.label}</span>
                    {g.expiring && (
                      <span
                        className="rounded px-1 text-[10px] font-semibold"
                        style={{
                          backgroundColor: "var(--mote-warning-soft)",
                          color: "var(--mote-warning)",
                        }}
                      >
                        临期
                      </span>
                    )}
                  </span>
                  <div className="flex shrink-0 items-center gap-2 font-mono tabular-nums">
                    <span style={{ color: "var(--mote-text-primary)" }}>
                      {g.unlimited ? "无限" : `${formatCredits(g.left)} / ${formatCredits(g.total)}`}
                    </span>
                    {g.timeMs && g.timeMs > nowMs && (
                      <span
                        className="inline-flex items-center gap-0.5 text-[10px]"
                        style={{
                          color: g.expiring ? "var(--mote-warning)" : "var(--mote-text-tertiary)",
                        }}
                      >
                        <Clock size={9} />
                        {formatRemainingDuration(g.timeMs, nowMs)}
                      </span>
                    )}
                  </div>
                </div>
                <MoteProgressBar percent={g.unlimited ? 100 : g.remainPct} tone={tone} height={4} />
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
          onOpenRiskTimeline={() => ctx.onOpenDetail("all", "risk")}
          actions={
            <button
              type="button"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={ctx.onReauth}
              className="shrink-0 font-semibold underline cursor-pointer"
            >
              重新登录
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
        switchTitle={
          ctx.isActive
            ? "当前已是此账号，点击可再次切号并重启客户端"
            : "切到此账号并重启客户端"
        }
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`wb-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        refreshTitle="刷新积分与签到状态"
        refreshAriaLabel="刷新积分与签到状态"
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
        detailLabel="查看详情"
        onOpenDetail={() => ctx.onOpenDetail("all")}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
