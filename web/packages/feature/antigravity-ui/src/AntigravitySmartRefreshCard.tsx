import "./locales/zh-CN";
import React from "react";
import { Gauge } from "lucide-react";
import { MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AntigravitySmartRefreshMinCooldownSeconds,
  AntigravitySmartRefreshPresets,
  type AntigravitySmartRefreshProfile,
  type AntigravitySmartRefreshSettings,
} from "./types";

export interface AntigravitySmartRefreshCardProps {
  readonly value: AntigravitySmartRefreshSettings;
  readonly disabled?: boolean;
  readonly onChange: (next: AntigravitySmartRefreshSettings, debounce?: boolean) => void;
}

export const AntigravitySmartRefreshCard: React.FC<AntigravitySmartRefreshCardProps> = ({
  value,
  disabled = false,
  onChange,
}) => {
  useAppLocale();
  const selectProfile = (profile: AntigravitySmartRefreshProfile) => {
    if (disabled) return;
    if (profile === "custom") {
      onChange({ ...value, profile: "custom" });
      return;
    }
    onChange({ ...value, ...AntigravitySmartRefreshPresets[profile] });
  };

  const patchCustom = (patch: Partial<AntigravitySmartRefreshSettings>, debounce = true) => {
    if (disabled) return;
    onChange({ ...value, ...patch, profile: "custom" }, debounce);
  };

  return (
    <div
      data-testid="smart-refresh-settings-card"
      className="flex flex-col gap-3 rounded-[12px] p-3.5"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-start gap-2">
          <Gauge size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
          <div>
            <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {t("antigravity:smartRefresh.title")}
            </div>
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("antigravity:smartRefresh.desc")}
            </div>
          </div>
        </div>
        <MoteHaloSwitch
          checked={value.enabled}
          disabled={disabled}
          onChange={(enabled) => onChange({ ...value, enabled })}
          ariaLabel={t("antigravity:smartRefresh.enableAria")}
        />
      </div>

      {value.enabled && (
        <>
          <div
            className="flex flex-wrap items-center justify-between gap-2 pt-2"
            style={{ borderTop: "1px solid var(--motehalo-border)" }}
          >
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("antigravity:smartRefresh.sensitivityLabel")}
            </span>
            <div
              role="radiogroup"
              aria-label={t("antigravity:smartRefresh.sensitivityAria")}
              className="inline-flex items-center gap-0.5 rounded-full p-0.5"
              style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
            >
              {(
                [
                  { id: "balanced", label: t("antigravity:smartRefresh.profileBalanced") },
                  { id: "sensitive", label: t("antigravity:smartRefresh.profileSensitive") },
                  { id: "conservative", label: t("antigravity:smartRefresh.profileConservative") },
                  { id: "custom", label: t("antigravity:smartRefresh.profileCustom") },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  role="radio"
                  disabled={disabled}
                  aria-checked={value.profile === opt.id}
                  data-testid={`smart-refresh-profile-${opt.id}`}
                  onClick={() => selectProfile(opt.id)}
                  className={`motehalo-focus-ring h-6 rounded-full px-2.5 text-[11px] font-medium transition-colors ${disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer"}`}
                  style={{
                    backgroundColor: value.profile === opt.id ? "var(--motehalo-accent-soft)" : "transparent",
                    color: value.profile === opt.id ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  }}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>

          <div className="grid grid-cols-2 gap-2 text-[11px]">
            <ThresholdPair
              label="ULTRA 5X"
              fiveH={value.ultraLite5hDropPct}
              weekly={value.ultraLiteWeeklyDropPct}
              disabled={disabled}
              onChangeFiveH={(v) => patchCustom({ ultraLite5hDropPct: v })}
              onChangeWeekly={(v) => patchCustom({ ultraLiteWeeklyDropPct: v })}
            />
            <ThresholdPair
              label="PRO"
              fiveH={value.pro5hDropPct}
              weekly={value.proWeeklyDropPct}
              disabled={disabled}
              onChangeFiveH={(v) => patchCustom({ pro5hDropPct: v })}
              onChangeWeekly={(v) => patchCustom({ proWeeklyDropPct: v })}
            />
            <ThresholdPair
              label="ULTRA 20X"
              fiveH={value.ultra5hDropPct}
              weekly={value.ultraWeeklyDropPct}
              disabled={disabled}
              onChangeFiveH={(v) => patchCustom({ ultra5hDropPct: v })}
              onChangeWeekly={(v) => patchCustom({ ultraWeeklyDropPct: v })}
            />
            <div
              className="flex flex-col justify-between gap-1.5 rounded-[9px] px-2.5 py-2"
              style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
            >
              <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("antigravity:smartRefresh.cooldownLabel", { seconds: AntigravitySmartRefreshMinCooldownSeconds })}
              </span>
              <div className="flex items-center gap-1.5">
                <input
                  type="number"
                  min={AntigravitySmartRefreshMinCooldownSeconds}
                  max={3600}
                  step={30}
                  disabled={disabled}
                  value={value.minCooldownSeconds}
                  onChange={(e) =>
                    patchCustom({
                      minCooldownSeconds: Math.min(
                        3600,
                        Math.max(AntigravitySmartRefreshMinCooldownSeconds, Number(e.target.value) || 300),
                      ),
                    })
                  }
                  className="h-6 w-16 rounded-[6px] px-2 font-mono text-[11px] outline-none disabled:cursor-not-allowed disabled:opacity-60"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    color: "var(--motehalo-text-primary)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                />
                <span style={{ color: "var(--motehalo-text-tertiary)" }}>{t("antigravity:smartRefresh.cooldownSuffix")}</span>
                <MoteHaloSwitch
                  checked={value.lowQuotaAccelerate}
                  disabled={disabled}
                  onChange={(lowQuotaAccelerate) => patchCustom({ lowQuotaAccelerate }, false)}
                  ariaLabel={t("antigravity:smartRefresh.lowQuotaAria")}
                />
              </div>
            </div>
          </div>
        </>
      )}
    </div>
  );
};

const ThresholdPair: React.FC<{
  readonly label: string;
  readonly fiveH: number;
  readonly weekly: number;
  readonly disabled?: boolean;
  readonly onChangeFiveH: (v: number) => void;
  readonly onChangeWeekly: (v: number) => void;
}> = ({ label, fiveH, weekly, disabled = false, onChangeFiveH, onChangeWeekly }) => (
  <div
    className="flex flex-col gap-1.5 rounded-[9px] px-2.5 py-2"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
  >
    <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
      {label}
    </span>
    <div className="flex items-center gap-2 font-mono text-[11px]">
      <label className="inline-flex items-center gap-1" style={{ color: "var(--motehalo-text-tertiary)" }}>
        5h
        <input
          type="number"
          min={1}
          max={60}
          step={0.5}
          disabled={disabled}
          value={fiveH}
          onChange={(e) => onChangeFiveH(Math.min(60, Math.max(1, Number(e.target.value) || fiveH)))}
          className="h-6 w-12 rounded-[6px] px-1.5 text-center outline-none disabled:cursor-not-allowed disabled:opacity-60"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-primary)",
            border: "1px solid var(--motehalo-border)",
          }}
        />
        %
      </label>
      <label className="inline-flex items-center gap-1" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("antigravity:smartRefresh.weeklyLabel")}
        <input
          type="number"
          min={0.5}
          max={30}
          step={0.5}
          disabled={disabled}
          value={weekly}
          onChange={(e) => onChangeWeekly(Math.min(30, Math.max(0.5, Number(e.target.value) || weekly)))}
          className="h-6 w-12 rounded-[6px] px-1.5 text-center outline-none disabled:cursor-not-allowed disabled:opacity-60"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-primary)",
            border: "1px solid var(--motehalo-border)",
          }}
        />
        %
      </label>
    </div>
  </div>
);
