import "./locales/zh-CN";
import React from "react";
import { CalendarClock, Coins, Flame, Info } from "lucide-react";
import { MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCycleShort,
  formatUsageDateTime,
  maskIdentity,
  type UsageDashboardResult,
} from "@motehalo/ai-sdk";
import { UsageSparkline } from "@motehalo/ai-usage";

export interface KiroCreditsLedgerTabProps {
  readonly dashboard: UsageDashboardResult | null;
  readonly loading?: boolean;
  readonly preset?: string;
  readonly accountKey: string;
  readonly privacyMode?: boolean;
  readonly onChangePreset?: (preset: string) => void;
  readonly onChangeAccount?: (key: string) => void;
}

const KiroPresets: readonly { readonly id: string; readonly labelKey: string }[] = [
  { id: "weeklyQuota", labelKey: "kiro:ledger.presetCycle" },
  { id: "week", labelKey: "kiro:ledger.presetWeek" },
  { id: "30d", labelKey: "kiro:ledger.preset30d" },
  { id: "all", labelKey: "kiro:ledger.presetAll" },
];

export const KiroCreditsLedgerTab: React.FC<KiroCreditsLedgerTabProps> = ({
  dashboard,
  loading = false,
  preset = "weeklyQuota",
  accountKey,
  privacyMode = false,
  onChangePreset,
  onChangeAccount,
}) => {
  useAppLocale();
  if (loading && !dashboard) {
    return (
      <div className="flex flex-col gap-3">
        <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <div
              key={i}
              className="h-[118px] animate-pulse rounded-[12px]"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            />
          ))}
        </div>
      </div>
    );
  }

  const ledger = dashboard?.creditsLedger ?? [];
  const accounts = dashboard?.availableAccounts ?? [];
  const usedCr = dashboard?.creditsUsed ?? 0;
  const totalCr = dashboard?.creditsTotal ?? 0;
  const dailyBurn = dashboard?.dailyBurnCredits;
  const estDays = dashboard?.estDaysLeft;
  const normalizedPreset =
    preset === "weeklyQuota" || preset === "week" || preset === "30d" || preset === "all"
      ? preset
      : "weeklyQuota";

  return (
    <div className="flex flex-col gap-4" data-testid="kiro-credits-ledger-view">
      {/* 顶部诚实边界说明 */}
      <div
        className="flex items-start gap-2 rounded-[12px] px-3.5 py-2.5 text-xs"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          color: "var(--motehalo-text-secondary)",
        }}
      >
        <Info
          size={14}
          className="mt-0.5 shrink-0"
          style={{ color: "var(--usage-primary, var(--motehalo-accent))" }}
        />
        <span>
          {dashboard?.capabilities?.limitationNotice || t("kiro:ledger.defaultNotice")}
        </span>
      </div>

      {/* 筛选栏 */}
      <div className="flex flex-wrap items-center gap-2.5">
        <MoteHaloSelect
          compact
          aria-label={t("kiro:ledger.timeRangeAria")}
          value={normalizedPreset}
          onValueChange={(v) => onChangePreset?.(v)}
          className="h-[34px] w-auto min-w-[144px] whitespace-nowrap rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          {KiroPresets.map((opt) => (
            <option key={opt.id} value={opt.id}>
              {t(opt.labelKey)}
            </option>
          ))}
        </MoteHaloSelect>

        <MoteHaloSelect
          compact
          aria-label={t("kiro:ledger.accountFilterAria")}
          value={accountKey || dashboard?.selectedAccount || "all"}
          onValueChange={(v) => onChangeAccount?.(v)}
          className="h-[34px] w-auto min-w-[144px] max-w-[240px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <option value="all">{t("kiro:ledger.allAccounts")}</option>
          {accounts.map((a) => (
            <option key={a} value={a}>
              {maskIdentity(a, privacyMode)}
            </option>
          ))}
        </MoteHaloSelect>

        {dashboard?.rangeResetMs ? (
          <span
            className="text-[12px] tabular-nums"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            {t("kiro:ledger.nextReset", { time: formatCycleShort(dashboard.rangeResetMs) })}
          </span>
        ) : null}
      </div>

      {/* 三张 Credits 核心 KPI 卡 */}
      <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
        <div
          className="flex flex-col justify-between gap-2 rounded-[14px] px-4 py-[15px]"
          style={{
            background: "var(--usage-metric-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("kiro:ledger.usedTitle")}
            </span>
            <span
              className="inline-flex h-7 w-7 items-center justify-center rounded-[8px]"
              style={{
                backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
                color: "var(--usage-primary, var(--motehalo-accent))",
              }}
            >
              <Coins size={14} />
            </span>
          </div>
          <div
            className="text-[26px] font-semibold leading-[1.2] tracking-[-0.025em] tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {usedCr.toFixed(1)}
          </div>
          <div
            className="text-[12px] tabular-nums"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {t("kiro:ledger.usedMeta", {
              total: totalCr > 0 ? totalCr.toFixed(0) : "-",
              remaining: totalCr > 0 ? Math.max(0, totalCr - usedCr).toFixed(1) : "-",
            })}
          </div>
          <UsageSparkline
            values={(dashboard?.series ?? []).map((p) => p.costUsd)}
            idSuffix="kiro-cr"
          />
        </div>

        <div
          className="flex flex-col justify-between gap-2 rounded-[14px] px-4 py-[15px]"
          style={{
            background: "var(--usage-metric-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("kiro:ledger.burnTitle")}
            </span>
            <span
              className="inline-flex h-7 w-7 items-center justify-center rounded-[8px]"
              style={{
                backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
                color: "var(--usage-primary, var(--motehalo-accent))",
              }}
            >
              <Flame size={14} />
            </span>
          </div>
          <div
            className="text-[26px] font-semibold leading-[1.2] tracking-[-0.025em] tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {dailyBurn != null && dailyBurn > 0 ? `${dailyBurn.toFixed(1)} Cr` : "-"}
          </div>
          <div
            className="text-[12px] tabular-nums"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {estDays != null && estDays > 0
              ? t("kiro:ledger.estDays", { days: Math.round(estDays) })
              : t("kiro:ledger.estPending")}
          </div>
        </div>

        <div
          className="flex flex-col justify-between gap-2 rounded-[14px] px-4 py-[15px]"
          style={{
            background: "var(--usage-metric-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("kiro:ledger.obsTitle")}
            </span>
            <span
              className="inline-flex h-7 w-7 items-center justify-center rounded-[8px]"
              style={{
                backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
                color: "var(--usage-primary, var(--motehalo-accent))",
              }}
            >
              <CalendarClock size={14} />
            </span>
          </div>
          <div
            className="text-[26px] font-semibold leading-[1.2] tracking-[-0.025em] tabular-nums"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {ledger.length}
          </div>
          <div className="text-[12px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("kiro:ledger.obsMeta")}
          </div>
        </div>
      </div>

      {/* Credits 快照扣减流水表 */}
      <div
        className="overflow-hidden rounded-[14px]"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
          border: "1px solid var(--usage-card-border, var(--motehalo-border))",
        }}
      >
        <div
          className="flex items-center justify-between px-4 py-3"
          style={{ borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))" }}
        >
          <span className="text-[14px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("kiro:ledger.tableTitle")}
          </span>
          <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("kiro:ledger.tableSubtitle")}
          </span>
        </div>
        {ledger.length === 0 ? (
          <div className="py-8 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("kiro:ledger.emptyHint")}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left text-[13px] tabular-nums">
              <thead>
                <tr
                  className="h-9 text-[12px]"
                  style={{
                    color: "var(--motehalo-text-tertiary)",
                    borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))",
                  }}
                >
                  <th className="px-4 font-normal">{t("kiro:ledger.colTime")}</th>
                  <th className="px-3 font-normal">{t("kiro:ledger.colAccount")}</th>
                  <th className="px-3 text-right font-normal">{t("kiro:ledger.colDelta")}</th>
                  <th className="px-3 text-right font-normal">{t("kiro:ledger.colTotal")}</th>
                  <th className="px-4 text-right font-normal">{t("kiro:ledger.colRemaining")}</th>
                </tr>
              </thead>
              <tbody>
                {ledger.map((row) => (
                  <tr
                    key={row.id}
                    className="h-11 border-b transition-colors last:border-b-0 hover:bg-[var(--motehalo-surface-subtle)]"
                    style={{ borderColor: "var(--usage-card-border, var(--motehalo-border))" }}
                  >
                    <td
                      className="px-4 text-[12px]"
                      style={{ color: "var(--motehalo-text-secondary)" }}
                    >
                      {formatUsageDateTime(row.timestampMs)}
                    </td>
                    <td
                      className="px-3 text-[12px]"
                      style={{ color: "var(--motehalo-text-primary)" }}
                    >
                      {maskIdentity(row.accountLabel, privacyMode)}
                    </td>
                    <td
                      className="px-3 text-right font-medium"
                      style={{
                        color:
                          row.deltaCredits > 0
                            ? "var(--motehalo-warning)"
                            : "var(--motehalo-text-tertiary)",
                      }}
                    >
                      {row.deltaCredits > 0 ? `+${row.deltaCredits.toFixed(2)} Cr` : "0"}
                    </td>
                    <td
                      className="px-3 text-right"
                      style={{ color: "var(--motehalo-text-secondary)" }}
                    >
                      {row.creditsUsed.toFixed(1)} / {row.creditsTotal.toFixed(0)}
                    </td>
                    <td
                      className="px-4 text-right font-medium"
                      style={{ color: "var(--motehalo-text-primary)" }}
                    >
                      {row.remainingPercent}%
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
};
