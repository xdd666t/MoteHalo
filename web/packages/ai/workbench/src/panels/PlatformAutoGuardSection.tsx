import React from "react";
import { Check, ChevronDown, ChevronRight, ListOrdered, ShieldAlert, Sliders, Zap } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloInput, MoteHaloSelect, MoteHaloSwitch } from "@motehalo/core-design-system";
import {
  maskIdentity,
  type AccountGroup,
  type AutoSwitchExecutionMode,
  type AutoSwitchGuardTunables,
  type AutoSwitchSelectionStrategy,
  type PercentAutoSwitchConfig,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";

export const DefaultPercentAutoSwitchConfig: PercentAutoSwitchConfig = {
  alertEnabled: false,
  autoSwitchEnabled: false,
  threshold: 15,
  scopeMode: "all",
  candidateGroupId: "",
  candidateAccountIds: [],
  selectionStrategy: "fefo",
  executionMode: "turn_boundary",
  cooldownSeconds: 30,
  urgentBypassCooldown: true,
  minCandidateRemaining: 0,
  failQuarantineMinutes: 5,
  autoResumeEnabled: false,
  debugLogEnabled: false,
};

export interface AutoCheckinBrief {
  readonly enabled: boolean;
  readonly startTime: string;
  readonly endTime: string;
}

export const AutoGuardSettingCard: React.FC<{
  readonly title?: string;
  readonly icon?: React.ReactNode;
  readonly extra?: React.ReactNode;
  readonly className?: string;
  readonly children: React.ReactNode;
}> = ({ title, icon, extra, className = "", children }) => (
  <section
    className={`flex min-w-0 flex-col gap-3.5 rounded-[14px] p-4 ${className}`.trim()}
    style={{
      backgroundColor: "var(--motehalo-surface)",
      border: "1px solid var(--motehalo-border)",
      boxShadow: "var(--motehalo-shadow-card)",
    }}
  >
    {title && (
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          className="flex min-w-0 items-center gap-2 text-[13px] font-semibold tracking-tight"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {icon}
          <span>{title}</span>
        </div>
        {extra}
      </div>
    )}
    {children}
  </section>
);

export const AutoGuardToggleRow: React.FC<{
  readonly title: string;
  readonly desc: string;
  readonly checked: boolean;
  readonly onChange: (v: boolean) => void;
}> = ({ title, desc, checked, onChange }) => (
  <div
    className="flex w-full items-center justify-between gap-3 rounded-[10px] px-3 py-2.5"
    style={{
      backgroundColor: "var(--motehalo-surface-subtle)",
      border: "1px solid var(--motehalo-border)",
    }}
  >
    <div className="min-w-0">
      <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
        {title}
      </div>
      <div className="mt-0.5 text-[11px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {desc}
      </div>
    </div>
    <MoteHaloSwitch checked={checked} onChange={onChange} ariaLabel={title} />
  </div>
);

function splitPercentLabel(label: string): { readonly text: string; readonly isPercent: boolean } {
  const match = label.match(/^(.*?)\s*[（(]\s*%\s*[）)]$/);
  if (!match) return { text: label, isPercent: false };
  return { text: match[1].trim(), isPercent: true };
}

export const AutoGuardNumberField: React.FC<{
  readonly label: string;
  readonly value: number;
  readonly min: number;
  readonly max: number;
  readonly onChange: (v: number) => void;
}> = ({ label, value, min, max, onChange }) => {
  const parsedLabel = splitPercentLabel(label);
  return (
    <label className="flex min-w-0 flex-col gap-1.5 text-xs">
      <span
        className="flex h-5 items-center truncate font-medium"
        title={label}
        style={{ color: "var(--motehalo-text-secondary)" }}
      >
        {parsedLabel.text}
      </span>
      <div className="relative flex min-w-0 items-center">
        <MoteHaloInput
          type="number"
          min={min}
          max={max}
          aria-label={label}
          value={String(value)}
          className={`min-w-0 font-mono text-[13px] font-medium tabular-nums [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none ${parsedLabel.isPercent ? "pr-8" : ""}`}
          onChange={(e) => {
            const parsed = Number(e.target.value);
            if (Number.isFinite(parsed)) {
              onChange(Math.max(min, Math.min(max, parsed)));
            }
          }}
        />
        {parsedLabel.isPercent && (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute right-3 select-none font-mono text-xs font-medium"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            %
          </span>
        )}
      </div>
    </label>
  );
};

export const AutoGuardScopeSelector: React.FC<{
  readonly scopeMode: "all" | "group" | "selected";
  readonly groupId: string;
  readonly selectedAccountIds?: readonly string[];
  readonly groups: readonly AccountGroup[];
  readonly accounts?: readonly PublicAccountEnvelope[];
  readonly privacyMode?: boolean;
  readonly onOpenCandidatePicker?: () => void;
  readonly onChange: (
    mode: "all" | "group" | "selected",
    groupId: string,
    selectedIds?: readonly string[],
  ) => void;
}> = ({
  scopeMode,
  groupId,
  selectedAccountIds = [],
  groups,
  accounts = [],
  privacyMode = false,
  onOpenCandidatePicker,
  onChange,
}) => {
  useAppLocale();
  const candidateAccounts = accounts.filter((a) => a.projection.canSwitch);
  const selectedAccounts = candidateAccounts.filter((a) => selectedAccountIds.includes(a.id));
  return (
    <div className="flex min-w-0 flex-col gap-1.5 text-xs">
      <div className="flex h-5 min-w-0 items-center justify-between gap-2">
        <span
          className="inline-flex min-w-0 items-center gap-1.5 font-medium"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <ShieldAlert size={12} className="shrink-0" />
          <span className="truncate">{t("aiWorkbench:autoGuard.candidateScopeTitle")}</span>
        </span>
        {onOpenCandidatePicker && candidateAccounts.length > 0 && (
          <button
            type="button"
            data-testid="guard-open-candidate-picker"
            onClick={onOpenCandidatePicker}
            className="motehalo-focus-ring shrink-0 whitespace-nowrap rounded text-[11px] font-medium cursor-pointer hover:underline"
            style={{ color: "var(--motehalo-accent-text)" }}
          >
            {scopeMode === "selected" ? t("aiWorkbench:autoGuard.customAccountsBtn", { count: selectedAccounts.length }) : t("aiWorkbench:autoGuard.pickAccountsBtn")}
          </button>
        )}
      </div>
      <div className="flex min-w-0 items-center gap-2">
        <MoteHaloSelect
          data-testid="guard-scope-select"
          aria-label={t("aiWorkbench:autoGuard.scopeSelectAria")}
          value={scopeMode}
          className="min-w-0 flex-1"
          onValueChange={(v) => {
            if (v === "group" || v === "selected" || v === "all") {
              onChange(v, groupId, selectedAccountIds);
            }
          }}
          options={[
            { value: "all", label: t("aiWorkbench:autoGuard.scopeAll") },
            { value: "group", label: t("aiWorkbench:autoGuard.scopeGroup"), disabled: groups.length === 0 },
            { value: "selected", label: t("aiWorkbench:autoGuard.scopeSelected"), disabled: candidateAccounts.length === 0 },
          ]}
        />
        {scopeMode === "group" && groups.length > 0 && (
          <MoteHaloSelect
            aria-label={t("aiWorkbench:autoGuard.selectGroupAria")}
            value={groupId}
            placeholder={t("aiWorkbench:autoGuard.selectGroupPlaceholder")}
            className="min-w-0 flex-1"
            onValueChange={(nextGroup) => onChange("group", nextGroup, selectedAccountIds)}
            options={[
              { value: "", label: t("aiWorkbench:autoGuard.selectGroupPlaceholder") },
              ...groups.map((g) => ({ value: g.id, label: g.name })),
            ]}
          />
        )}
      </div>

      {scopeMode === "selected" && candidateAccounts.length > 0 && (
        onOpenCandidatePicker ? (
          <button
            type="button"
            onClick={onOpenCandidatePicker}
            data-testid="guard-selected-summary-btn"
            className="motehalo-focus-ring mt-0.5 flex w-full flex-wrap items-center gap-1.5 rounded-[10px] px-2.5 py-2 text-left cursor-pointer transition-colors hover:border-[var(--motehalo-border-strong)]"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {selectedAccounts.length === 0 ? (
              <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:autoGuard.selectedEmptyPrompt")}
              </span>
            ) : (
              <>
                {selectedAccounts.slice(0, 5).map((acc) => (
                  <span
                    key={acc.id}
                    className="inline-flex h-5 max-w-[150px] items-center rounded-full px-2 text-[10px] font-medium"
                    style={{
                      backgroundColor: "var(--motehalo-accent-soft)",
                      color: "var(--motehalo-accent-text)",
                    }}
                  >
                    <span className="truncate">
                      {maskIdentity(acc.projection.title || acc.identity, privacyMode)}
                    </span>
                  </span>
                ))}
                {selectedAccounts.length > 5 && (
                  <span className="text-[10px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    +{selectedAccounts.length - 5}
                  </span>
                )}
              </>
            )}
          </button>
        ) : (
          <div
            className="mt-0.5 flex max-h-[116px] flex-wrap gap-1.5 overflow-y-auto rounded-[10px] p-2"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {candidateAccounts.map((acc) => {
              const checked = selectedAccountIds.includes(acc.id);
              return (
                <button
                  key={acc.id}
                  type="button"
                  aria-pressed={checked}
                  onClick={() => {
                    const next = checked
                      ? selectedAccountIds.filter((id) => id !== acc.id)
                      : [...selectedAccountIds, acc.id];
                    onChange("selected", groupId, next);
                  }}
                  className="inline-flex h-6 max-w-full items-center gap-1 rounded-full px-2 text-[11px] font-medium cursor-pointer transition-colors"
                  style={{
                    backgroundColor: checked ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                    color: checked ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    border: checked ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                  }}
                >
                  <span className="max-w-[140px] truncate">
                    {maskIdentity(acc.projection.title || acc.identity, privacyMode)}
                  </span>
                </button>
              );
            })}
          </div>
        )
      )}
    </div>
  );
};

const STRATEGY_OPTIONS: readonly {
  readonly id: AutoSwitchSelectionStrategy;
  readonly label: string;
  readonly badge?: string;
  readonly desc: string;
}[] = [
  {
    id: "fefo",
    get label() { return t("aiWorkbench:autoGuard.strategyFefoLabel"); },
    get badge() { return t("aiWorkbench:autoGuard.badgeRecommended"); },
    get desc() { return t("aiWorkbench:autoGuard.strategyFefoDesc"); },
  },
  {
    id: "max_quota",
    get label() { return t("aiWorkbench:autoGuard.strategyMaxQuotaLabel"); },
    get desc() { return t("aiWorkbench:autoGuard.strategyMaxQuotaDesc"); },
  },
  {
    id: "priority",
    get label() { return t("aiWorkbench:autoGuard.strategyPriorityLabel"); },
    get desc() { return t("aiWorkbench:autoGuard.strategyPriorityDesc"); },
  },
];

export const AutoGuardStrategySelector: React.FC<{
  readonly value?: AutoSwitchSelectionStrategy;
  readonly onChange: (strategy: AutoSwitchSelectionStrategy) => void;
}> = ({ value = "fefo", onChange }) => {
  useAppLocale();
  const normalized: AutoSwitchSelectionStrategy =
    value === "max_quota" || value === "priority" ? value : "fefo";
  return (
    <div
      className="flex min-w-0 flex-col gap-2 text-xs"
      data-testid="guard-strategy-select"
      role="radiogroup"
      aria-label={t("aiWorkbench:autoGuard.strategyGroupAria")}
    >
      <span className="inline-flex items-center gap-1.5 font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        <ListOrdered size={12} />
        {t("aiWorkbench:autoGuard.strategyTitle")}
      </span>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
        {STRATEGY_OPTIONS.map((opt) => {
          const active = normalized === opt.id;
          return (
            <button
              key={opt.id}
              type="button"
              role="radio"
              aria-checked={active}
              data-testid={`guard-strategy-${opt.id}`}
              onClick={() => onChange(opt.id)}
              className="motehalo-focus-ring flex min-w-0 flex-col items-start gap-1 rounded-[10px] px-3 py-2.5 text-left cursor-pointer transition-colors hover:border-[var(--motehalo-border-strong)]"
              style={{
                backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
              }}
            >
              <div className="flex w-full items-center justify-between gap-1.5">
                <div className="flex min-w-0 items-center gap-1.5">
                  <span
                    className="truncate text-xs font-semibold"
                    style={{ color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)" }}
                  >
                    {opt.label}
                  </span>
                  {opt.badge && (
                    <span
                      className="shrink-0 whitespace-nowrap rounded px-1.5 py-0.5 text-[9px] font-semibold leading-none"
                      style={{
                        backgroundColor: active ? "var(--motehalo-accent)" : "var(--motehalo-surface)",
                        color: active ? "var(--motehalo-on-accent)" : "var(--motehalo-text-tertiary)",
                        border: active ? "1px solid transparent" : "1px solid var(--motehalo-border)",
                      }}
                    >
                      {opt.badge}
                    </span>
                  )}
                </div>
                <span
                  aria-hidden="true"
                  className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full transition-colors"
                  style={{
                    backgroundColor: active ? "var(--motehalo-accent)" : "transparent",
                    border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border-strong)",
                    color: "var(--motehalo-on-accent)",
                  }}
                >
                  {active && <Check size={10} strokeWidth={2.5} />}
                </span>
              </div>
              <span className="text-[11px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {opt.desc}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
};

const EXECUTION_MODE_OPTIONS: readonly {
  readonly id: AutoSwitchExecutionMode;
  readonly label: string;
  readonly badge?: string;
  readonly desc: string;
}[] = [
  {
    id: "turn_boundary",
    get label() { return t("aiWorkbench:autoGuard.execTurnLabel"); },
    get badge() { return t("aiWorkbench:autoGuard.badgeRecommended"); },
    get desc() { return t("aiWorkbench:autoGuard.execTurnDesc"); },
  },
  {
    id: "immediate_restart",
    get label() { return t("aiWorkbench:autoGuard.execImmediateLabel"); },
    get desc() { return t("aiWorkbench:autoGuard.execImmediateDesc"); },
  },
];

export const AutoGuardExecutionModeSelector: React.FC<{
  readonly value: AutoSwitchExecutionMode;
  readonly onChange: (mode: AutoSwitchExecutionMode) => void;
}> = ({ value, onChange }) => {
  useAppLocale();
  return (
  <div
    className="flex min-w-0 flex-col gap-2 text-xs"
    data-testid="guard-exec-mode-select"
    role="radiogroup"
    aria-label={t("aiWorkbench:autoGuard.execGroupAria")}
  >
    <span className="inline-flex items-center gap-1.5 font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
      <Zap size={12} />
      {t("aiWorkbench:autoGuard.execTitle")}
    </span>
    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
      {EXECUTION_MODE_OPTIONS.map((opt) => {
        const active = value === opt.id;
        return (
          <button
            key={opt.id}
            type="button"
            role="radio"
            aria-checked={active}
            data-testid={`guard-exec-${opt.id}`}
            onClick={() => onChange(opt.id)}
            className="motehalo-focus-ring flex min-w-0 flex-col items-start gap-1 rounded-[10px] px-3 py-2.5 text-left cursor-pointer transition-colors hover:border-[var(--motehalo-border-strong)]"
            style={{
              backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            <div className="flex w-full items-center justify-between gap-1.5">
              <div className="flex min-w-0 items-center gap-1.5">
                <span
                  className="truncate text-xs font-semibold"
                  style={{ color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)" }}
                >
                  {opt.label}
                </span>
                {opt.badge && (
                  <span
                    className="shrink-0 whitespace-nowrap rounded px-1.5 py-0.5 text-[9px] font-semibold leading-none"
                    style={{
                      backgroundColor: active ? "var(--motehalo-accent)" : "var(--motehalo-surface)",
                      color: active ? "var(--motehalo-on-accent)" : "var(--motehalo-text-tertiary)",
                      border: active ? "1px solid transparent" : "1px solid var(--motehalo-border)",
                    }}
                  >
                    {opt.badge}
                  </span>
                )}
              </div>
              <span
                aria-hidden="true"
                className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full transition-colors"
                style={{
                  backgroundColor: active ? "var(--motehalo-accent)" : "transparent",
                  border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border-strong)",
                  color: "var(--motehalo-on-accent)",
                }}
              >
                {active && <Check size={10} strokeWidth={2.5} />}
              </span>
            </div>
            <span className="text-[11px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {opt.desc}
            </span>
          </button>
        );
      })}
    </div>
  </div>
  );
};

interface PillOption<T extends number> {
  readonly value: T;
  readonly label: string;
}

const COOLDOWN_PRESETS: readonly PillOption<number>[] = [
  { value: 15, label: "15s" },
  { value: 30, label: "30s" },
  { value: 60, label: "60s" },
  { value: 180, label: "180s" },
];

const MIN_CANDIDATE_PRESETS: readonly PillOption<number>[] = [
  { value: 0, get label() { return t("aiWorkbench:autoGuard.minCandAboveThreshold"); } },
  { value: 30, label: "≥ 30%" },
  { value: 50, label: "≥ 50%" },
  { value: 70, label: "≥ 70%" },
];

const QUARANTINE_PRESETS: readonly PillOption<number>[] = [
  { value: 2, label: "2m" },
  { value: 5, label: "5m" },
  { value: 15, label: "15m" },
  { value: 30, label: "30m" },
];

const CompactPillGroup: React.FC<{
  readonly title: string;
  readonly desc: string;
  readonly value: number;
  readonly options: readonly PillOption<number>[];
  readonly testIdPrefix: string;
  readonly onChange: (val: number) => void;
}> = ({ title, desc, value, options, testIdPrefix, onChange }) => (
  <div className="flex min-w-0 flex-col gap-2">
    <div>
      <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
        {title}
      </div>
      <div className="mt-0.5 text-[11px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {desc}
      </div>
    </div>
    <div className="flex flex-wrap gap-1.5">
      {options.map((opt) => {
        const active = value === opt.value;
        return (
          <button
            key={opt.value}
            type="button"
            data-testid={`${testIdPrefix}-${opt.value}`}
            aria-pressed={active}
            onClick={() => onChange(opt.value)}
            className="motehalo-focus-ring inline-flex h-8 items-center rounded-[8px] px-2.5 text-xs font-medium cursor-pointer transition-colors hover:border-[var(--motehalo-border-strong)]"
            style={{
              backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            {opt.label}
          </button>
        );
      })}
    </div>
  </div>
);

export const AutoGuardAdvancedSection: React.FC<{
  readonly tunables: AutoSwitchGuardTunables;
  readonly open: boolean;
  readonly onToggle: (nextOpen: boolean) => void;
  readonly onPatch: (patch: Partial<AutoSwitchGuardTunables>) => void;
}> = ({ tunables, open, onToggle, onPatch }) => {
  useAppLocale();
  const cooldown = tunables.cooldownSeconds && tunables.cooldownSeconds > 0 ? tunables.cooldownSeconds : 30;
  const minCand = tunables.minCandidateRemaining && tunables.minCandidateRemaining > 0 ? tunables.minCandidateRemaining : 0;
  const quarantine = tunables.failQuarantineMinutes && tunables.failQuarantineMinutes > 0 ? tunables.failQuarantineMinutes : 5;
  const urgentBypass = tunables.urgentBypassCooldown !== false;

  const summaryText = t("aiWorkbench:autoGuard.summaryText", {
    cooldown,
    minCand: minCand > 0 ? `≥${minCand}%` : t("aiWorkbench:autoGuard.summaryMinCandDefault"),
    quarantine,
    urgent: urgentBypass ? t("aiWorkbench:autoGuard.summaryUrgentBypass") : t("aiWorkbench:autoGuard.summaryUrgentFollow"),
  });

  return (
    <section
      data-testid="guard-advanced-section"
      className="rounded-[14px]"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      <button
        type="button"
        data-testid="guard-advanced-toggle"
        aria-expanded={open}
        onClick={() => onToggle(!open)}
        className="motehalo-focus-ring flex w-full items-center justify-between gap-3 rounded-[14px] px-4 py-3 text-left cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
      >
        <div className="flex min-w-0 items-center gap-2 text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {open ? (
            <ChevronDown size={14} style={{ color: "var(--motehalo-text-tertiary)" }} />
          ) : (
            <ChevronRight size={14} style={{ color: "var(--motehalo-text-tertiary)" }} />
          )}
          <Sliders size={13} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="shrink-0">{t("aiWorkbench:autoGuard.advancedTitle")}</span>
        </div>
        {!open && (
          <span className="min-w-0 truncate font-mono text-[11px] font-normal tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {summaryText}
          </span>
        )}
      </button>

      {open && (
        <div
          data-testid="guard-advanced-body"
          className="grid grid-cols-1 gap-4 px-4 pb-4 pt-3.5 md:grid-cols-2"
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          <CompactPillGroup
            title={t("aiWorkbench:autoGuard.cooldownTitle")}
            desc={t("aiWorkbench:autoGuard.cooldownDesc")}
            value={cooldown}
            options={COOLDOWN_PRESETS}
            testIdPrefix="guard-cooldown"
            onChange={(cooldownSeconds) => onPatch({ cooldownSeconds })}
          />
          <CompactPillGroup
            title={t("aiWorkbench:autoGuard.minCandTitle")}
            desc={t("aiWorkbench:autoGuard.minCandDesc")}
            value={minCand}
            options={MIN_CANDIDATE_PRESETS}
            testIdPrefix="guard-min-cand"
            onChange={(minCandidateRemaining) => onPatch({ minCandidateRemaining })}
          />
          <CompactPillGroup
            title={t("aiWorkbench:autoGuard.quarantineTitle")}
            desc={t("aiWorkbench:autoGuard.quarantineDesc")}
            value={quarantine}
            options={QUARANTINE_PRESETS}
            testIdPrefix="guard-quarantine"
            onChange={(failQuarantineMinutes) => onPatch({ failQuarantineMinutes })}
          />
          <div className="flex items-end">
            <AutoGuardToggleRow
              title={t("aiWorkbench:autoGuard.urgentBypassTitle")}
              desc={t("aiWorkbench:autoGuard.urgentBypassDesc")}
              checked={urgentBypass}
              onChange={(urgentBypassCooldown) => onPatch({ urgentBypassCooldown })}
            />
          </div>
        </div>
      )}
    </section>
  );
};
