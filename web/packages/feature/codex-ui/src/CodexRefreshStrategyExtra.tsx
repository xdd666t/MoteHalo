import "./locales/zh-CN";
import React from "react";
import { Gauge } from "lucide-react";
import { MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { NumberFieldCard } from "@motehalo/ai-workbench";
import {
  CodexSmartRefreshMinCooldownSeconds,
  DefaultCodexSmartRefreshSettings,
  type CodexSettings,
  type CodexSmartRefreshSettings,
} from "./types";

const CODEX_REFRESH_PLANS = ["PRO", "PLUS", "TEAM", "FREE"] as const;

export interface CodexRefreshStrategyExtraProps {
  readonly settings: CodexSettings;
  readonly disabled?: boolean;
  readonly onChange: (patch: Partial<CodexSettings>, debounce?: boolean) => void;
}

export const CodexRefreshStrategyExtra: React.FC<CodexRefreshStrategyExtraProps> = ({
  settings,
  disabled = false,
  onChange,
}) => {
  useAppLocale();
  const planFilter = (settings.refreshPlanFilter ?? []).map((p) => p.trim().toUpperCase());
  const smart: CodexSmartRefreshSettings = {
    ...DefaultCodexSmartRefreshSettings,
    ...(settings.smartRefresh ?? {}),
  };

  const togglePlan = (plan: string) => {
    if (disabled) return;
    const upper = plan.toUpperCase();
    const exists = planFilter.includes(upper);
    const nextPlans = exists
      ? planFilter.filter((p) => p !== upper)
      : [...planFilter, upper];
    onChange({ refreshPlanFilter: nextPlans });
  };

  const patchSmart = (patch: Partial<CodexSmartRefreshSettings>, debounce = true) => {
    if (disabled) return;
    onChange({ smartRefresh: { ...smart, ...patch } }, debounce);
  };

  return (
    <div className="flex flex-col gap-3">
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("codex:refresh.planScopeTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:refresh.planScopeHint")}
          </div>
        </div>
        <div className="flex items-center gap-1">
          {CODEX_REFRESH_PLANS.map((plan) => {
            const active = planFilter.includes(plan);
            return (
              <button
                key={plan}
                type="button"
                disabled={disabled}
                data-testid={`qrs-plan-${plan}`}
                onClick={() => togglePlan(plan)}
                className={`h-6 rounded-full px-2 font-mono text-[10px] font-medium ${disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer"}`}
                style={{
                  backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                }}
              >
                {plan}
              </button>
            );
          })}
        </div>
      </div>

      <div
        data-testid="codex-smart-refresh-card"
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-start gap-2">
            <Gauge size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
            <div>
              <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("codex:refresh.smartTitle")}
              </div>
              <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("codex:refresh.smartHint")}
              </div>
            </div>
          </div>
          <MoteHaloSwitch
            checked={smart.enabled}
            disabled={disabled}
            onChange={(enabled) => patchSmart({ enabled }, false)}
            ariaLabel={t("codex:refresh.smartAria")}
          />
        </div>

        {smart.enabled && (
          <div
            className="grid grid-cols-2 gap-2 pt-2 text-[11px]"
            style={{ borderTop: "1px solid var(--motehalo-border)" }}
          >
            <NumberFieldCard
              label={t("codex:refresh.drop5hLabel")}
              suffix="%"
              min={2}
              max={50}
              step={1}
              disabled={disabled}
              testId="qrs-codex-drop-5h"
              value={smart.drop5hPct}
              onChange={(v) => patchSmart({ drop5hPct: Math.min(50, Math.max(2, v)) })}
            />
            <NumberFieldCard
              label={t("codex:refresh.dropWeeklyLabel")}
              suffix="%"
              min={1}
              max={30}
              step={0.5}
              disabled={disabled}
              testId="qrs-codex-drop-weekly"
              value={smart.dropWeeklyPct}
              onChange={(v) => patchSmart({ dropWeeklyPct: Math.min(30, Math.max(1, v)) })}
            />
            <NumberFieldCard
              label={t("codex:refresh.cooldownLabel", { min: CodexSmartRefreshMinCooldownSeconds })}
              suffix={t("codex:refresh.secSuffix")}
              min={CodexSmartRefreshMinCooldownSeconds}
              max={3600}
              step={15}
              disabled={disabled}
              testId="qrs-codex-cooldown"
              value={smart.minCooldownSeconds}
              onChange={(v) =>
                patchSmart({
                  minCooldownSeconds: Math.min(
                    3600,
                    Math.max(CodexSmartRefreshMinCooldownSeconds, Math.round(v)),
                  ),
                })
              }
            />
            <NumberFieldCard
              label={t("codex:refresh.maxHourlyLabel")}
              suffix={t("codex:refresh.timesPerHourSuffix")}
              min={4}
              max={30}
              step={1}
              disabled={disabled}
              testId="qrs-codex-max-hourly"
              value={smart.maxHourlyRefreshes}
              onChange={(v) => patchSmart({ maxHourlyRefreshes: Math.min(30, Math.max(4, Math.round(v))) })}
            />
          </div>
        )}
      </div>
    </div>
  );
};
