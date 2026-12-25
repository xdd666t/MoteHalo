import React from "react";
import { Languages } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { setAppLocale, t, useAppLocale, type AppLocale } from "@motehalo/core-i18n";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import type { AppSettings } from "@motehalo/domain";
import { MoteHaloCard, showMoteHaloToast } from "@motehalo/core-design-system";
import "../locales/zh-CN";

export interface LanguageSettingsCardProps {
  readonly settings: AppSettings;
  readonly onSaveSettings: (next: AppSettings, toastMsg?: string) => Promise<void> | void;
}

const LOCALE_OPTIONS: readonly { readonly id: AppLocale; readonly labelKey: string }[] = [
  { id: "zh-CN", labelKey: "settings:language.zhCN" },
  { id: "en-US", labelKey: "settings:language.enUS" },
];

export const LanguageSettingsCard: React.FC<LanguageSettingsCardProps> = ({
  settings,
  onSaveSettings,
}) => {
  const env = useAppEnvironment();
  const activeLocale = useAppLocale();
  const currentLocale: AppLocale = settings.locale === "en-US" ? "en-US" : activeLocale;

  const handleSelect = async (nextLocale: AppLocale) => {
    if (nextLocale === currentLocale) return;
    env.traceManager.set(OperationTraceKeys.settingsLocale, nextLocale);
    await setAppLocale(nextLocale);
    await onSaveSettings({ ...settings, locale: nextLocale });
    showMoteHaloToast(t("settings:toasts.languageSwitched"));
  };

  return (
    <MoteHaloCard className="flex flex-wrap items-center justify-between gap-4 p-5" data-testid="settings-language-card">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <Languages size={15} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="text-[14px] font-semibold">{t("settings:language.sectionTitle")}</span>
        </div>
        <div className="mt-1 text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("settings:language.desc")}
        </div>
      </div>

      <div
        role="radiogroup"
        aria-label={t("settings:language.ariaLabel")}
        className="inline-flex shrink-0 items-center gap-1.5 rounded-[11px] p-1"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        {LOCALE_OPTIONS.map((opt) => {
          const active = currentLocale === opt.id;
          return (
            <button
              key={opt.id}
              type="button"
              role="radio"
              aria-checked={active}
              data-testid={`settings-locale-${opt.id}`}
              onClick={() => void handleSelect(opt.id)}
              className="motehalo-focus-ring inline-flex h-8 min-w-[84px] items-center justify-center rounded-[8px] px-3 text-xs font-medium cursor-pointer transition-all"
              style={{
                backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
                color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
                boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
              }}
            >
              {t(opt.labelKey)}
            </button>
          );
        })}
      </div>
    </MoteHaloCard>
  );
};
