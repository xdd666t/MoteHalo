import "./locales/zh-CN";
import React from "react";
import { AlertTriangle, Clock, Layers } from "lucide-react";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatShortDateTime,
  maskIdentity,
  planBadgeTone,
  type PlatformCardRenderContext,
} from "@motehalo/ai-sdk";
import { AccountCardFooter, AccountCardHeader, SortableCardShell } from "@motehalo/ai-workbench";
import type { T3CodePayload, T3CodeQuota } from "./types";

export const T3CodeAccountCard: React.FC<{
  readonly ctx: PlatformCardRenderContext<T3CodePayload, T3CodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const rawIdentity = p.name || p.email || account.displayName || account.identity || account.id;
  const displayTitle = maskIdentity(rawIdentity, ctx.privacyMode);
  const planBadge = (account.projection?.planLabel || q?.plan || p.planType || "CLERK").toUpperCase();
  const subtitle = [
    p.email && p.email !== rawIdentity ? maskIdentity(p.email, ctx.privacyMode) : undefined,
    p.userId && p.userId !== rawIdentity ? p.userId : undefined,
    account.notes,
  ]
    .filter(Boolean)
    .join(" · ");

  const isRefreshing = Boolean(ctx.busyRefresh || ctx.isBusy);
  const isSwitching = Boolean(ctx.busySwitch);
  const alertMessage =
    account.requiresReauth || account.quotaError ? account.quotaError || account.reauthReason : undefined;

  return (
    <SortableCardShell
      id={account.id}
      sortable={Boolean(ctx.sortable)}
      isActive={ctx.isActive}
      selected={ctx.isSelected}
      testId={`t3code-card-${account.id}`}
    >
      <AccountCardHeader
        platform="t3code"
        title={displayTitle}
        subtitle={subtitle || t("t3code:card.defaultSubtitle")}
        copyLabel={t("t3code:card.copyLabel")}
        errorReason={alertMessage}
        errorTestId={`t3code-error-icon-${account.id}`}
        groupName={ctx.groupName}
        tags={account.tags}
        onCopyIdentity={() => ctx.onCopyIdentity?.(p.email || rawIdentity)}
        badges={
          <>
            <MoteHaloBadge tone={planBadgeTone(planBadge)}>{planBadge}</MoteHaloBadge>
            {ctx.isActive && (
              <MoteHaloBadge tone="success" dot>
                {t("t3code:common.active")}
              </MoteHaloBadge>
            )}
          </>
        }
      />

      <div
        className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2.5 text-[11px]"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div className="flex items-center justify-between gap-2">
          <span className="flex items-center gap-1" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <Layers size={11} />
            {t("t3code:card.providerBinding")}
          </span>
          <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {q?.totalProviders
              ? t("t3code:card.boundCount", { bound: q.boundProviders ?? 0, total: q.totalProviders })
              : t("t3code:card.configurableHint")}
          </span>
        </div>
        {p.expiresAt ? (
          <div
            className="flex items-center justify-between gap-2 text-[10px] font-mono"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <span className="flex items-center gap-1">
              <Clock size={9} />
              {t("t3code:card.jwtExpires")}
            </span>
            <span>{formatShortDateTime(p.expiresAt)}</span>
          </div>
        ) : null}
      </div>

      {alertMessage && (
        <div
          className="flex items-center gap-1.5 rounded-[9px] px-2.5 py-1.5 text-[11px]"
          style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger)" }}
        >
          <AlertTriangle size={12} className="shrink-0" />
          <span className="truncate">{alertMessage}</span>
        </div>
      )}

      <AccountCardFooter
        isActive={ctx.isActive}
        isSwitching={isSwitching}
        isRefreshing={isRefreshing}
        switchTitle={t("t3code:card.switchTitle")}
        switchDisabled={isSwitching}
        onSwitch={ctx.onSwitch}
        onOpenLaunchOptions={() => ctx.onOpenLaunch(rawIdentity)}
        exportTestId={`t3code-export-${account.id}`}
        onExport={ctx.onExport ? () => ctx.onExport?.(rawIdentity) : undefined}
        onRefresh={ctx.onRefresh}
        moreButtonTestId={`t3code-more-${account.id}`}
        selected={ctx.isSelected}
        selectTestId={`t3code-select-${account.id}`}
        onToggleSelect={ctx.onToggleSelect}
        onOpenDetail={() => ctx.onOpenDetail()}
        onEdit={ctx.onOpenMeta}
        onDelete={() => ctx.onDelete(rawIdentity)}
      />
    </SortableCardShell>
  );
};
