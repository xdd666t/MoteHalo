import React from "react";
import { Info, ShieldCheck } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloInput } from "@motehalo/core-design-system";
import {
  getAIPlatformPlugin,
  isPlatformAutoRefreshEnabled,
  isTokenKeepaliveEnabled,
  type PlatformDescriptor,
  type QuotaRefreshStrategySettings,
} from "@motehalo/ai-sdk";
import { PillRow, ToggleRow } from "../../panels/QuotaRefreshLocalSection";

export const PlatformScheduleSection: React.FC<{
  readonly descriptor: PlatformDescriptor;
  readonly strategy: QuotaRefreshStrategySettings;
  readonly platformSettings: Record<string, unknown>;
  readonly onPatchStrategy: (patch: Partial<QuotaRefreshStrategySettings>, debounce?: boolean) => void;
  readonly onChangePlatformSettings: (next: Record<string, unknown>, debounce?: boolean) => void;
}> = ({ descriptor, strategy, platformSettings, onPatchStrategy, onChangePlatformSettings }) => {
  useAppLocale();
  const plugin = getAIPlatformPlugin(descriptor.id);
  const autoRefreshOn = isPlatformAutoRefreshEnabled(strategy, descriptor);
  const dimWhenPaused = autoRefreshOn ? "" : "opacity-60 transition-opacity";

  return (
    <div className="flex flex-col gap-3" data-testid="qrs-tab-schedule">
      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <ToggleRow
          title={t("aiWorkbench:refreshStrategy.autoRefreshTitle", { name: descriptor.displayName })}
          desc={
            autoRefreshOn
              ? t("aiWorkbench:refreshStrategy.autoRefreshDescOn")
              : t("aiWorkbench:refreshStrategy.autoRefreshDescOff")
          }
          checked={autoRefreshOn}
          onChange={(enabled) => onPatchStrategy({ platformAutoRefresh: { [descriptor.id]: enabled } })}
          ariaLabel={t("aiWorkbench:refreshStrategy.autoRefreshAria", { name: descriptor.displayName })}
        />
        <div className={`flex flex-col gap-3 ${dimWhenPaused}`} data-testid="qrs-auto-refresh-dependents">
          <ToggleRow
            borderTop
            title={t("aiWorkbench:refreshStrategy.foregroundTitle")}
            desc={t("aiWorkbench:refreshStrategy.foregroundDesc")}
            checked={strategy.foregroundRefreshEnabled}
            onChange={(v) => onPatchStrategy({ foregroundRefreshEnabled: v })}
            ariaLabel={t("aiWorkbench:refreshStrategy.foregroundTitle")}
          />
          <PillRow
            title={t("aiWorkbench:refreshStrategy.activeIntervalTitle")}
            desc={t("aiWorkbench:refreshStrategy.activeIntervalDesc")}
            ariaLabel={t("aiWorkbench:refreshStrategy.activeIntervalAria")}
            options={[
              { val: 0, label: t("aiWorkbench:refreshStrategy.offLabel") },
              { val: 15, label: "15m" },
              { val: 30, label: "30m" },
              { val: 60, label: "60m" },
            ]}
            value={strategy.activeRefreshMinutes}
            testIdPrefix="qrs-active-interval"
            onChange={(v) => onPatchStrategy({ activeRefreshMinutes: v })}
          />
          <PillRow
            title={t("aiWorkbench:refreshStrategy.autoIntervalTitle")}
            desc={t("aiWorkbench:refreshStrategy.autoIntervalDesc")}
            ariaLabel={t("aiWorkbench:refreshStrategy.autoIntervalAria")}
            options={[
              { val: 0, label: t("aiWorkbench:refreshStrategy.offLabel") },
              { val: 30, label: "30m" },
              { val: 60, label: "60m" },
              { val: 120, label: "120m" },
            ]}
            value={strategy.autoRefreshMinutes}
            testIdPrefix="qrs-auto-interval"
            onChange={(v) => onPatchStrategy({ autoRefreshMinutes: v })}
          />
          {descriptor.supportsLive && (
            <ToggleRow
              borderTop
              title={t("aiWorkbench:refreshStrategy.resetDueTitle")}
              desc={t("aiWorkbench:refreshStrategy.resetDueDesc")}
              checked={strategy.resetDueAutoVerify}
              onChange={(v) => onPatchStrategy({ resetDueAutoVerify: v })}
              ariaLabel={t("aiWorkbench:refreshStrategy.resetDueTitle")}
            />
          )}
        </div>
        {descriptor.supportsTokenKeepalive && (
          <ToggleRow
            borderTop
            title={t("aiWorkbench:refreshStrategy.keepaliveTitle")}
            desc={t("aiWorkbench:refreshStrategy.keepaliveDesc")}
            checked={isTokenKeepaliveEnabled(strategy)}
            onChange={(v) => onPatchStrategy({ tokenKeepaliveEnabled: v })}
            ariaLabel={t("aiWorkbench:refreshStrategy.keepaliveAria", { name: descriptor.displayName })}
          />
        )}
        <div
          className={`flex flex-col gap-2 pt-2 ${dimWhenPaused}`}
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          <ToggleRow
            title={t("aiWorkbench:refreshStrategy.quietHoursTitle")}
            desc={t("aiWorkbench:refreshStrategy.quietHoursDesc")}
            checked={strategy.quietHoursEnabled}
            onChange={(v) => onPatchStrategy({ quietHoursEnabled: v })}
            ariaLabel={t("aiWorkbench:refreshStrategy.quietHoursAria")}
          />
          {strategy.quietHoursEnabled && (
            <div className="flex flex-wrap items-center gap-2 pl-0.5 text-xs">
              <span style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:refreshStrategy.quietTimeLabel")}</span>
              <div className="w-[104px]">
                <MoteHaloInput
                  type="time"
                  aria-label={t("aiWorkbench:refreshStrategy.quietStartAria")}
                  data-testid="qrs-quiet-start"
                  value={strategy.quietHoursStart}
                  onChange={(e) => onPatchStrategy({ quietHoursStart: e.target.value }, true)}
                />
              </div>
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("aiWorkbench:refreshStrategy.toLabel")}</span>
              <div className="w-[104px]">
                <MoteHaloInput
                  type="time"
                  aria-label={t("aiWorkbench:refreshStrategy.quietEndAria")}
                  data-testid="qrs-quiet-end"
                  value={strategy.quietHoursEnd}
                  onChange={(e) => onPatchStrategy({ quietHoursEnd: e.target.value }, true)}
                />
              </div>
            </div>
          )}
        </div>
      </div>
      <div
        className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px] leading-relaxed"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
      >
        <Info size={13} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
        <div className="flex flex-col gap-1">
          <span>{plugin?.refreshTransportDesc ?? t("aiWorkbench:refreshStrategy.defaultTransportDesc")}</span>
          <span>{plugin?.refreshSkipRuleDesc ?? t("aiWorkbench:refreshStrategy.defaultSkipRuleDesc")}</span>
        </div>
      </div>
      {plugin?.renderRefreshStrategyExtra && (
        <div className={dimWhenPaused}>
          {plugin.renderRefreshStrategyExtra({
            platform: descriptor.id,
            settings: platformSettings,
            disabled: false,
            onChange: onChangePlatformSettings,
          })}
        </div>
      )}
      {descriptor.supportsLive && (
        <div
          className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
        >
          <ShieldCheck size={13} className="mt-0.5 shrink-0" />
          <span>{t("aiWorkbench:refreshStrategy.consumptionGuardNote")}</span>
        </div>
      )}
    </div>
  );
};
