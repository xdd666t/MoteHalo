import React from "react";
import { Copy, FileText, FolderOpen } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSwitch } from "@motehalo/core-design-system";
import type { PlatformDescriptor, QuotaRefreshStrategySettings } from "@motehalo/ai-sdk";

function parentDirOf(filePath: string): string {
  const trimmed = filePath.trim();
  const idx = Math.max(trimmed.lastIndexOf("\\"), trimmed.lastIndexOf("/"));
  return idx > 0 ? trimmed.slice(0, idx) : trimmed;
}

interface LocalCalcStrategySectionProps {
  readonly descriptor: PlatformDescriptor;
  readonly strategy: QuotaRefreshStrategySettings;
  readonly pricingMode: "standard" | "promo";
  readonly liveQuotaLogPath?: string;
  readonly onChangePricingMode: (v: "standard" | "promo") => void;
  readonly onPatchStrategy: (patch: Partial<QuotaRefreshStrategySettings>) => void;
  readonly onOpenPath?: (path: string) => void;
  readonly onCopyText?: (text: string, label?: string) => void;
}

export const LocalCalcStrategySection: React.FC<LocalCalcStrategySectionProps> = ({
  descriptor,
  strategy,
  pricingMode,
  liveQuotaLogPath,
  onChangePricingMode,
  onPatchStrategy,
  onOpenPath,
  onCopyText,
}) => {
  useAppLocale();
  const logDir = liveQuotaLogPath ? parentDirOf(liveQuotaLogPath) : "";
  const pricing = (
    <PillRow<"standard" | "promo">
      title={t("aiWorkbench:localCalc.pricingTitle")}
      desc={t("aiWorkbench:localCalc.pricingDesc")}
      ariaLabel={t("aiWorkbench:localCalc.pricingTitle")}
      options={[
        { val: "standard", label: t("aiWorkbench:localCalc.pricingStandard") },
        { val: "promo", label: t("aiWorkbench:localCalc.pricingPromo") },
      ]}
      value={pricingMode}
      testIdPrefix="qrs-pricing"
      onChange={onChangePricingMode}
    />
  );

  if (!descriptor.supportsLive) {
    return (
      <div className="flex flex-col gap-3" data-testid="qrs-tab-local">
        <div
          className="rounded-[12px] border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] p-3.5 text-xs"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {descriptor.supportsUsage
            ? t("aiWorkbench:localCalc.noLiveWithUsage", { name: descriptor.displayName })
            : t("aiWorkbench:localCalc.noLiveWithoutUsage", { name: descriptor.displayName })}
        </div>
        {descriptor.supportsUsage && (
          <div className="rounded-[12px] border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] p-3.5">
            {pricing}
          </div>
        )}
      </div>
    );
  }

  const liveOn = strategy.mode !== "manual_only" && (strategy.platformLiveProjection?.[descriptor.id] ?? true);
  const dimWhenLiveOff = liveOn ? "" : "opacity-60 transition-opacity";

  return (
    <div className="flex flex-col gap-3" data-testid="qrs-tab-local">
      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <ToggleRow
          title={t("aiWorkbench:localCalc.liveToggleTitle", { name: descriptor.displayName })}
          desc={
            liveOn
              ? t("aiWorkbench:localCalc.liveToggleDescOn")
              : t("aiWorkbench:localCalc.liveToggleDescOff")
          }
          checked={liveOn}
          onChange={(enabled) => onPatchStrategy({ platformLiveProjection: { [descriptor.id]: enabled } })}
          ariaLabel={t("aiWorkbench:localCalc.liveToggleAria", { name: descriptor.displayName })}
        />

        <div className={`flex flex-col gap-3 ${dimWhenLiveOff}`} data-testid="qrs-live-projection-dependents">
          <PillRow
            title={t("aiWorkbench:localCalc.pollTitle")}
            desc={t("aiWorkbench:localCalc.pollDesc")}
            ariaLabel={t("aiWorkbench:localCalc.pollTitle")}
            options={[
              { val: 10, label: "10s" },
              { val: 20, label: t("aiWorkbench:localCalc.pollRecommended20") },
              { val: 30, label: "30s" },
              { val: 60, label: "60s" },
            ]}
            value={strategy.localPollSeconds}
            testIdPrefix="qrs-poll"
            onChange={(v) => onPatchStrategy({ localPollSeconds: v })}
          />

          <PillRow<QuotaRefreshStrategySettings["budgetSourceMode"]>
            title={t("aiWorkbench:localCalc.budgetTitle")}
            desc={t("aiWorkbench:localCalc.budgetDesc")}
            ariaLabel={t("aiWorkbench:localCalc.budgetAria")}
            options={[
              { val: "auto", label: t("aiWorkbench:localCalc.budgetAuto") },
              { val: "ewma_prior", label: t("aiWorkbench:localCalc.budgetEwma") },
              { val: "prior_only", label: t("aiWorkbench:localCalc.budgetPriorOnly") },
            ]}
            value={strategy.budgetSourceMode}
            testIdPrefix="qrs-budget"
            onChange={(v) => onPatchStrategy({ budgetSourceMode: v })}
          />

          <PillRow
            title={t("aiWorkbench:localCalc.floorTitle")}
            desc={t("aiWorkbench:localCalc.floorDesc")}
            ariaLabel={t("aiWorkbench:localCalc.floorTitle")}
            options={[
              { val: 0, label: t("aiWorkbench:localCalc.floorNone") },
              { val: 1, label: t("aiWorkbench:localCalc.floorRec1") },
              { val: 2, label: "2%" },
              { val: 5, label: "5%" },
            ]}
            value={strategy.floorClampPct}
            testIdPrefix="qrs-floor"
            onChange={(v) => onPatchStrategy({ floorClampPct: v })}
          />
        </div>

        {pricing}

        <div className={`flex flex-col gap-3 ${dimWhenLiveOff}`}>
          <ToggleRow
            borderTop
            title={t("aiWorkbench:localCalc.crossResetTitle")}
            desc={t("aiWorkbench:localCalc.crossResetDesc")}
            checked={strategy.crossResetVirtualAnchor}
            onChange={(v) => onPatchStrategy({ crossResetVirtualAnchor: v })}
            ariaLabel={t("aiWorkbench:localCalc.crossResetTitle")}
          />

          <ToggleRow
            borderTop
            title={t("aiWorkbench:localCalc.antiPollutionTitle")}
            desc={t("aiWorkbench:localCalc.antiPollutionDesc")}
            checked={strategy.remoteGapAntiPollution}
            onChange={(v) => onPatchStrategy({ remoteGapAntiPollution: v })}
            ariaLabel={t("aiWorkbench:localCalc.antiPollutionTitle")}
          />

          {!descriptor.autoSwitchUnsupported && (
            <ToggleRow
              borderTop
              title={t("aiWorkbench:localCalc.preGuardTitle")}
              desc={t("aiWorkbench:localCalc.preGuardDesc")}
              checked={strategy.lowQuotaPreGuardVerify}
              onChange={(v) => onPatchStrategy({ lowQuotaPreGuardVerify: v })}
              ariaLabel={t("aiWorkbench:localCalc.preGuardAria")}
            />
          )}
        </div>
      </div>

      {/* 本地计算调试日志卡片（默认关闭） */}
      <div
        className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
        data-testid="qrs-debug-log-card"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-start gap-2">
            <FileText size={14} className="mt-0.5 shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
            <div>
              <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                <span>{t("aiWorkbench:localCalc.debugLogTitle")}</span>
                <MoteHaloBadge tone={strategy.localCalcDebugLog ? "accent" : "neutral"}>
                  {strategy.localCalcDebugLog ? t("aiWorkbench:localCalc.debugLogOn") : t("aiWorkbench:localCalc.debugLogOff")}
                </MoteHaloBadge>
              </div>
              <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:localCalc.debugLogDesc")}
              </div>
            </div>
          </div>
          <MoteHaloSwitch
            checked={strategy.localCalcDebugLog}
              onChange={(v) => onPatchStrategy({ localCalcDebugLog: v })}
            ariaLabel={t("aiWorkbench:localCalc.debugLogAria")}
          />
        </div>

        {liveQuotaLogPath && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-2.5 py-2"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
          >
            <span
              className="min-w-0 flex-1 truncate font-mono text-[10px]"
              title={liveQuotaLogPath}
              style={{ color: "var(--motehalo-text-secondary)" }}
            >
              {liveQuotaLogPath}
            </span>
            <div className="flex shrink-0 items-center gap-1">
              {onCopyText && (
                <MoteHaloButton
                  size="sm"
                  variant="ghost"
                  data-testid="qrs-copy-log-path"
                  icon={<Copy size={11} />}
                  onClick={() => onCopyText(liveQuotaLogPath, t("aiWorkbench:localCalc.debugLogCopyLabel"))}
                >
                  {t("aiWorkbench:localCalc.copyPathBtn")}
                </MoteHaloButton>
              )}
              {onOpenPath && logDir && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  data-testid="qrs-open-log-dir"
                  icon={<FolderOpen size={11} />}
                  onClick={() => onOpenPath(logDir)}
                >
                  {t("aiWorkbench:localCalc.openLogDirBtn")}
                </MoteHaloButton>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

export const ToggleRow: React.FC<{
  readonly title: string;
  readonly desc: string;
  readonly checked: boolean;
  readonly disabled?: boolean;
  readonly onChange: (checked: boolean) => void;
  readonly ariaLabel: string;
  readonly borderTop?: boolean;
}> = ({ title, desc, checked, disabled, onChange, ariaLabel, borderTop }) => (
  <div
    className={`flex items-center justify-between gap-3 ${borderTop ? "pt-2" : ""}`}
    style={borderTop ? { borderTop: "1px solid var(--motehalo-border)" } : undefined}
  >
    <div>
      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {title}
      </div>
      <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {desc}
      </div>
    </div>
    <MoteHaloSwitch checked={checked} disabled={disabled} onChange={onChange} ariaLabel={ariaLabel} />
  </div>
);

export function PillRow<T extends string | number>({
  title,
  desc,
  ariaLabel,
  options,
  value,
  disabled = false,
  testIdPrefix,
  onChange,
}: {
  readonly title: string;
  readonly desc: string;
  readonly ariaLabel: string;
  readonly options: readonly { readonly val: T; readonly label: string }[];
  readonly value: T;
  readonly disabled?: boolean;
  readonly testIdPrefix: string;
  readonly onChange: (val: T) => void;
}) {
  return (
    <div
      className="flex flex-wrap items-center justify-between gap-2 pt-2"
      style={{ borderTop: "1px solid var(--motehalo-border)" }}
    >
      <div className="min-w-0 flex-1">
        <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {title}
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {desc}
        </div>
      </div>
      <div
        role="radiogroup"
        aria-label={ariaLabel}
        className="inline-flex max-w-full flex-wrap items-center gap-0.5 rounded-xl p-0.5"
        style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
      >
        {options.map((opt) => (
          <button
            key={String(opt.val)}
            type="button"
            role="radio"
            disabled={disabled}
            aria-checked={value === opt.val}
            data-testid={`${testIdPrefix}-${String(opt.val)}`}
            onClick={() => onChange(opt.val)}
            className={`motehalo-focus-ring h-6 rounded-full px-2.5 font-mono text-[11px] font-medium transition-colors ${disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer"}`}
            style={{
              backgroundColor: value === opt.val ? "var(--motehalo-accent-soft)" : "transparent",
              color: value === opt.val ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            }}
          >
            {opt.label}
          </button>
        ))}
      </div>
    </div>
  );
}

export const NumberFieldCard: React.FC<{
  readonly label: string;
  readonly suffix: string;
  readonly min: number;
  readonly max: number;
  readonly step: number;
  readonly disabled?: boolean;
  readonly testId: string;
  readonly value: number;
  readonly onChange: (v: number) => void;
}> = ({ label, suffix, min, max, step, disabled = false, testId, value, onChange }) => (
  <div
    className="flex flex-col justify-between gap-1.5 rounded-[9px] px-2.5 py-2"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
  >
    <span className="font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
      {label}
    </span>
    <div className="flex items-center gap-1.5 font-mono text-[11px]">
      <input
        type="number"
        min={min}
        max={max}
        step={step}
        disabled={disabled}
        data-testid={testId}
        value={value}
        onChange={(e) => {
          const parsed = Number(e.target.value);
          if (Number.isFinite(parsed)) onChange(parsed);
        }}
        className="h-6 w-20 rounded-[6px] px-2 outline-none disabled:cursor-not-allowed disabled:opacity-60"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          color: "var(--motehalo-text-primary)",
          border: "1px solid var(--motehalo-border)",
        }}
      />
      <span style={{ color: "var(--motehalo-text-tertiary)" }}>{suffix}</span>
    </div>
  </div>
);
