import React from "react";
import { HexColorPicker } from "react-colorful";
import { Check, Monitor, Moon, RotateCcw, Sun } from "lucide-react";
import type { AppSettings, ThemeMode } from "@motehalo/domain";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { AccentPresets, MoteHaloBadge, MoteHaloButton, MoteHaloCard } from "@motehalo/core-design-system";
import "../locales/zh-CN";

export interface AppearanceSettingsSectionProps {
  readonly settings: AppSettings;
  readonly onSaveSettings: (next: AppSettings, toastMsg?: string) => Promise<void> | void;
  readonly onScheduleSaveSettings: (next: AppSettings) => void;
}

const DEFAULT_ACCENT = "#2563EB";

export const AppearanceSettingsSection: React.FC<AppearanceSettingsSectionProps> = ({
  settings,
  onSaveSettings,
  onScheduleSaveSettings,
}) => {
  useAppLocale();
  const { appearance } = settings;
  const accentUpper = appearance.accentColor.toUpperCase();

  return (
    <div className="grid gap-3.5 md:grid-cols-2" data-testid="settings-appearance-section">
      {/* 左栏：主题与 360° 强调色 */}
      <MoteHaloCard className="flex flex-col gap-5 p-5">
        <div>
          <div className="text-[14px] font-semibold">{t("settings:appearance.themeTitle")}</div>
          <div className="mt-2.5 grid grid-cols-3 gap-2">
            {(
              [
                { id: "system", label: t("settings:appearance.themeSystem"), icon: <Monitor size={14} /> },
                { id: "light", label: t("settings:appearance.themeLight"), icon: <Sun size={14} /> },
                { id: "dark", label: t("settings:appearance.themeDark"), icon: <Moon size={14} /> },
              ] as const
            ).map((item) => {
              const active = appearance.themeMode === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  data-testid={`theme-mode-${item.id}`}
                  onClick={() =>
                    void onSaveSettings({
                      ...settings,
                      appearance: { ...appearance, themeMode: item.id as ThemeMode },
                    })
                  }
                  className="motehalo-focus-ring flex h-9 items-center justify-center gap-1.5 rounded-[10px] text-xs font-medium cursor-pointer transition-all"
                  style={{
                    backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                    color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
                  }}
                >
                  {item.icon}
                  {item.label}
                </button>
              );
            })}
          </div>
        </div>

        <div className="flex flex-col gap-3 pt-4" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
          <div className="flex items-center justify-between gap-2">
            <div>
              <div className="text-[14px] font-semibold">{t("settings:appearance.accentTitle")}</div>
              <div className="text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("settings:appearance.accentDesc")}
              </div>
            </div>
            <div className="flex items-center gap-1.5">
              {accentUpper !== DEFAULT_ACCENT && (
                <MoteHaloButton
                  size="sm"
                  variant="ghost"
                  icon={<RotateCcw size={12} />}
                  onClick={() =>
                    void onSaveSettings({
                      ...settings,
                      appearance: { ...appearance, accentColor: DEFAULT_ACCENT },
                    })
                  }
                >
                  {t("settings:appearance.resetDefault")}
                </MoteHaloButton>
              )}
              <span
                className="rounded-full px-2.5 py-0.5 font-mono text-xs font-semibold"
                style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
              >
                {accentUpper}
              </span>
            </div>
          </div>

          <HexColorPicker
            color={appearance.accentColor}
            onChange={(hex) =>
              onScheduleSaveSettings({
                ...settings,
                appearance: { ...appearance, accentColor: hex.toUpperCase() },
              })
            }
            style={{ width: "100%", height: "148px" }}
          />

          <div className="grid grid-cols-6 gap-2 p-1">
            {AccentPresets.map((preset) => {
              const selected = preset.hex.toUpperCase() === accentUpper;
              return (
                <button
                  key={preset.id}
                  type="button"
                  title={preset.label}
                  aria-label={preset.label}
                  onClick={() =>
                    void onSaveSettings({
                      ...settings,
                      appearance: { ...appearance, accentColor: preset.hex },
                    })
                  }
                  className="flex h-8 items-center justify-center rounded-[9px] cursor-pointer transition-transform hover:scale-105"
                  style={{
                    backgroundColor: preset.hex,
                    boxShadow: selected ? "0 0 0 2px var(--motehalo-surface), 0 0 0 4px var(--motehalo-text-primary)" : "none",
                  }}
                >
                  {selected && <Check size={14} strokeWidth={2.8} color="#ffffff" />}
                </button>
              );
            })}
          </div>
        </div>
      </MoteHaloCard>

      {/* 右栏：字号、界面缩放与实时预览 */}
      <MoteHaloCard className="flex flex-col gap-5 p-5">
        <div>
          <div className="flex items-center justify-between">
            <span className="text-[14px] font-semibold">{t("settings:appearance.fontSizeTitle")}</span>
            <span className="font-mono text-xs tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {appearance.fontSize}px
            </span>
          </div>
          <div className="mt-2.5 grid grid-cols-3 gap-2">
            {([14, 16, 18] as const).map((sz) => {
              const active = appearance.fontSize === sz;
              return (
                <button
                  key={sz}
                  type="button"
                  onClick={() =>
                    void onSaveSettings({
                      ...settings,
                      appearance: { ...appearance, fontSize: sz },
                    })
                  }
                  className="motehalo-focus-ring h-9 rounded-[10px] text-xs font-medium cursor-pointer transition-all"
                  style={{
                    backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                    color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
                  }}
                >
                  {sz === 14 ? t("settings:appearance.font14") : sz === 16 ? t("settings:appearance.font16") : t("settings:appearance.font18")}
                </button>
              );
            })}
          </div>
        </div>

        <div className="pt-4" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
          <div className="flex items-center justify-between gap-2">
            <span className="text-[14px] font-semibold">{t("settings:appearance.uiScaleTitle")}</span>
            <div className="flex items-center gap-1.5">
              {appearance.uiScale !== 100 && (
                <MoteHaloButton
                  size="sm"
                  variant="ghost"
                  icon={<RotateCcw size={12} />}
                  onClick={() =>
                    void onSaveSettings({
                      ...settings,
                      appearance: { ...appearance, uiScale: 100 },
                    })
                  }
                >
                  {t("settings:appearance.reset")}
                </MoteHaloButton>
              )}
              <span className="font-mono text-xs font-semibold tabular-nums" style={{ color: "var(--motehalo-accent-text)" }}>
                {appearance.uiScale}%
              </span>
            </div>
          </div>
          <input
            type="range"
            aria-label={t("settings:appearance.uiScaleTitle")}
            min={90}
            max={125}
            step={5}
            value={appearance.uiScale}
            onChange={(e) =>
              onScheduleSaveSettings({
                ...settings,
                appearance: { ...appearance, uiScale: Number(e.target.value) },
              })
            }
            className="mt-3 w-full cursor-pointer"
            style={{ accentColor: "var(--motehalo-accent)" }}
          />
          <div className="relative mt-1.5 h-4 text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span className="absolute left-0 top-0">90%</span>
            <span
              data-testid="appearance-scale-standard-tick"
              className="absolute top-0 -translate-x-1/2 whitespace-nowrap"
              style={{ left: `${((100 - 90) / (125 - 90)) * 100}%` }}
            >
              {t("settings:appearance.scaleStandard")}
            </span>
            <span className="absolute right-0 top-0">125%</span>
          </div>
        </div>

        {/* 轻量实时预览卡 */}
        <div
          className="mt-auto flex flex-col gap-2.5 rounded-[12px] p-4"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("settings:appearance.previewTitle")}
            </span>
            <MoteHaloBadge tone="accent" dot>
              {t("settings:appearance.previewBadge")}
            </MoteHaloBadge>
          </div>
          <div className="text-xs leading-5" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("settings:appearance.previewDesc")}
          </div>
          <div className="flex items-center gap-2 pt-0.5">
            <span
              className="inline-flex h-7 items-center rounded-[8px] px-3 text-xs font-medium"
              style={{ backgroundColor: "var(--motehalo-accent)", color: "var(--motehalo-on-accent)" }}
            >
              {t("settings:appearance.previewPrimary")}
            </span>
            <span
              className="inline-flex h-7 items-center rounded-[8px] px-3 text-xs font-medium"
              style={{
                backgroundColor: "var(--motehalo-accent-soft)",
                color: "var(--motehalo-accent-text)",
              }}
            >
              {t("settings:appearance.previewSecondary")}
            </span>
          </div>
        </div>
      </MoteHaloCard>
    </div>
  );
};
