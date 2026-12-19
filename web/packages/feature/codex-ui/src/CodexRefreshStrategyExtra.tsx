import React from "react";
import { Gauge } from "lucide-react";
import { MoteHaloSwitch } from "@motehalo/core-design-system";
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
            Codex 后台巡检套餐范围
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            留空则巡检全部套餐；可仅勾选付费套餐跳过 Free 节省请求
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
                  color: active ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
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
            <Gauge size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent)" }} />
            <div>
              <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                Codex 消费驱动主动刷新
              </div>
              <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                监测本地 .codex/sessions 消费增量，估算跌幅达到阈值时自动刷新当前活跃 Codex 账号（无消费零请求）
              </div>
            </div>
          </div>
          <MoteHaloSwitch
            checked={smart.enabled}
            disabled={disabled}
            onChange={(enabled) => patchSmart({ enabled }, false)}
            ariaLabel="启用 Codex 消费驱动主动刷新"
          />
        </div>

        {smart.enabled && (
          <div
            className="grid grid-cols-2 gap-2 pt-2 text-[11px]"
            style={{ borderTop: "1px solid var(--motehalo-border)" }}
          >
            <NumberFieldCard
              label="5h 窗口跌幅触发阈值（2~50%）"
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
              label="7d 周窗口跌幅触发阈值（1~30%）"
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
              label={`安全硬冷却下限（≥${CodexSmartRefreshMinCooldownSeconds} 秒）`}
              suffix="秒"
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
              label="每小时最高触发上限（4~30 次）"
              suffix="次/h"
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
