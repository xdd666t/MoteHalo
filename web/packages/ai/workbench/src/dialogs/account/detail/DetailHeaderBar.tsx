import React from "react";
import { Activity, Clock, Gauge, ShieldAlert, ShieldCheck, UserCog, X } from "lucide-react";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  maskIdentity,
  planBadgeTone,
  type AccountDetailTab,
  type AccountRiskSummary,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import { formatDurationZh, formatRelativeAgo, getRiskKindVisual } from "./riskHelpers";

export interface DetailHeaderBarProps {
  readonly account: PublicAccountEnvelope;
  readonly groupName?: string;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly activeTab: AccountDetailTab;
  readonly riskSummary?: AccountRiskSummary;
  readonly riskCount: number;
  readonly onChangeTab: (tab: AccountDetailTab) => void;
  readonly onClose: () => void;
}

const TAB_ITEMS: ReadonlyArray<{
  readonly id: AccountDetailTab;
  readonly labelKey: string;
  readonly icon: React.ComponentType<{ size?: number; className?: string }>;
}> = [
  { id: "quota", labelKey: "aiWorkbench:detail.tabQuota", icon: Gauge },
  { id: "risk", labelKey: "aiWorkbench:detail.tabRisk", icon: ShieldAlert },
  { id: "profile", labelKey: "aiWorkbench:detail.tabProfile", icon: UserCog },
  { id: "local", labelKey: "aiWorkbench:detail.tabLocal", icon: Activity },
];

export const DetailHeaderBar: React.FC<DetailHeaderBarProps> = ({
  account,
  groupName,
  privacyMode,
  nowMs,
  activeTab,
  riskSummary,
  riskCount,
  onChangeTab,
  onClose,
}) => {
  useAppLocale();
  const plugin = getAIPlatformPlugin(account.platform);
  const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
  const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
  const rawIdentity = account.projection.title || account.identity || account.id;
  const maskedId = maskIdentity(rawIdentity, privacyMode);
  const isAtRisk = Boolean(riskSummary?.currentlyAtRisk || account.projection.health === "abnormal");
  const riskVisual = isAtRisk
    ? getRiskKindVisual(riskSummary?.currentKind || "risk_triggered")
    : null;

  const activeDuration =
    isAtRisk && riskSummary?.currentSinceAt
      ? formatDurationZh(Math.max(0, nowMs - riskSummary.currentSinceAt))
      : "";
  const totalRiskCount = riskSummary?.totalRiskCount ?? 0;

  return (
    <div
      className="flex flex-col"
      style={{ borderBottom: "1px solid var(--motehalo-border)" }}
    >
      {/* 顶部账号状态总览行 */}
      <div className="flex items-start justify-between gap-3 px-5 pt-4 pb-3">
        <div className="flex min-w-0 flex-1 items-center gap-3">
          <span
            className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px]"
            style={{ backgroundColor: softBg, color: accent }}
          >
            <PlatformBrandIcon platformId={account.platform} size={18} />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <h2
                className="max-w-[340px] truncate text-[15px] font-semibold tracking-tight"
                style={{ color: "var(--motehalo-text-primary)" }}
              >
                {maskedId}
              </h2>
              {account.projection.planLabel && (
                <MoteHaloBadge tone={planBadgeTone(account.projection.planLabel)}>
                  {account.projection.planLabel}
                </MoteHaloBadge>
              )}
              {isAtRisk && riskVisual ? (
                <MoteHaloBadge tone={riskVisual.tone} dot>
                  {riskVisual.label}
                </MoteHaloBadge>
              ) : (
                <MoteHaloBadge tone="success" dot>
                  {t("aiWorkbench:detail.statusNormal")}
                </MoteHaloBadge>
              )}
            </div>
            <div
              className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <span>{plugin?.displayName ?? account.platform}</span>
              {groupName && <span>{t("aiWorkbench:detail.groupPrefix", { name: groupName })}</span>}
              <span className="inline-flex items-center gap-1 tabular-nums">
                {totalRiskCount > 0 ? (
                  <>
                    <ShieldAlert size={11} style={{ color: "var(--motehalo-danger)" }} />
                    <span>{t("aiWorkbench:detail.riskCountTotal", { count: totalRiskCount })}</span>
                  </>
                ) : (
                  <>
                    <ShieldCheck size={11} style={{ color: "var(--motehalo-success)" }} />
                    <span>{t("aiWorkbench:detail.riskCountZero")}</span>
                  </>
                )}
              </span>
              {activeDuration ? (
                <span className="inline-flex items-center gap-1 tabular-nums" style={{ color: "var(--motehalo-danger)" }}>
                  <Clock size={11} />
                  <span>{t("aiWorkbench:detail.activeDuration", { dur: activeDuration })}</span>
                </span>
              ) : riskSummary?.lastRecoveredAt ? (
                <span className="inline-flex items-center gap-1 tabular-nums">
                  <Clock size={11} />
                  <span>{t("aiWorkbench:detail.lastRecovered", { ago: formatRelativeAgo(riskSummary.lastRecoveredAt, nowMs) })}</span>
                </span>
              ) : null}
            </div>
          </div>
        </div>

        <button
          type="button"
          onClick={onClose}
          aria-label={t("aiWorkbench:detail.closeAria")}
          data-testid="account-detail-close"
          className="motehalo-focus-ring inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px] transition-colors cursor-pointer"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <X size={16} />
        </button>
      </div>

      {/* 固定高度 4 Tab 导航条 */}
      <div
        role="tablist"
        aria-label={t("aiWorkbench:detail.tabsAria")}
        className="flex items-center gap-1 px-5 pb-2.5"
      >
        {TAB_ITEMS.map((tab) => {
          const Icon = tab.icon;
          const active = activeTab === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={active}
              data-testid={`account-detail-tab-${tab.id}`}
              onClick={() => onChangeTab(tab.id)}
              className="motehalo-focus-ring inline-flex h-8 items-center gap-1.5 rounded-[9px] px-3 text-[12px] font-medium transition-colors cursor-pointer"
              style={{
                backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
                color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              }}
            >
              <Icon size={13} className="shrink-0" />
              <span>{t(tab.labelKey)}</span>
              {tab.id === "risk" && riskCount > 0 && (
                <span
                  className="inline-flex min-w-[18px] items-center justify-center rounded-full px-1.5 py-0.5 font-mono text-[10px] leading-none tabular-nums"
                  style={{
                    backgroundColor: isAtRisk ? "var(--motehalo-danger-soft)" : "var(--motehalo-surface-subtle)",
                    color: isAtRisk ? "var(--motehalo-danger)" : "var(--motehalo-text-secondary)",
                  }}
                >
                  {riskCount}
                </span>
              )}
            </button>
          );
        })}
      </div>
    </div>
  );
};
