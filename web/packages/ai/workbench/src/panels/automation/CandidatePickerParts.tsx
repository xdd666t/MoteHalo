import React from "react";
import { Check, RotateCcw, Search } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloBadge, MoteHaloInput } from "@motehalo/core-design-system";
import {
  maskIdentity,
  type AutoSwitchCandidateView,
  type AutoSwitchSkippedAccount,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import {
  getAccountGroupId,
  getAccountTags,
  quotaChipToneColor,
  toggleStringFilter,
  type CandidatePickerFilterTab,
} from "./candidatePickerHelpers";

const PickerFilterChip: React.FC<{
  readonly active: boolean;
  readonly label: string;
  readonly count?: number;
  readonly testId?: string;
  readonly onClick: () => void;
}> = ({ active, label, count, testId, onClick }) => (
  <button
    type="button"
    data-testid={testId}
    aria-pressed={active}
    onClick={onClick}
    className="motehalo-focus-ring inline-flex h-6 items-center gap-1 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors"
    style={{
      backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
      border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
    }}
  >
    <span className="max-w-[140px] truncate">{label}</span>
    {count !== undefined && (
      <span className="font-mono text-[10px] tabular-nums opacity-75">{count}</span>
    )}
  </button>
);

export interface CandidatePickerFilterBarProps {
  readonly searchText: string;
  readonly filterTab: CandidatePickerFilterTab;
  readonly filterTabs: readonly { readonly id: CandidatePickerFilterTab; readonly label: string }[];
  readonly tierFilters: readonly string[];
  readonly groupFilters: readonly string[];
  readonly tagFilters: readonly string[];
  readonly tierOptions: readonly { readonly value: string; readonly label: string; readonly count: number }[];
  readonly groupOptions: readonly { readonly id: string; readonly name: string; readonly count: number }[];
  readonly tagOptions: readonly { readonly name: string; readonly lower: string; readonly count: number }[];
  readonly totalCount: number;
  readonly ungroupedCount: number;
  readonly hasActiveFilter: boolean;
  readonly onSearchChange: (value: string) => void;
  readonly onFilterTabChange: (tab: CandidatePickerFilterTab) => void;
  readonly onSetTierFilters: React.Dispatch<React.SetStateAction<string[]>>;
  readonly onSetGroupFilters: React.Dispatch<React.SetStateAction<string[]>>;
  readonly onSetTagFilters: React.Dispatch<React.SetStateAction<string[]>>;
  readonly onResetFilters: () => void;
  readonly onSelectAllFiltered: () => void;
  readonly onSelectOnlyHealthy: () => void;
  readonly onInvertFiltered: () => void;
  readonly onClearSelection: () => void;
}

export const CandidatePickerFilterBar: React.FC<CandidatePickerFilterBarProps> = ({
  searchText,
  filterTab,
  filterTabs,
  tierFilters,
  groupFilters,
  tagFilters,
  tierOptions,
  groupOptions,
  tagOptions,
  totalCount,
  ungroupedCount,
  hasActiveFilter,
  onSearchChange,
  onFilterTabChange,
  onSetTierFilters,
  onSetGroupFilters,
  onSetTagFilters,
  onResetFilters,
  onSelectAllFiltered,
  onSelectOnlyHealthy,
  onInvertFiltered,
  onClearSelection,
}) => {
  useAppLocale();
  return (
  <div className="flex shrink-0 flex-col gap-2">
    <div className="flex flex-wrap items-center gap-2">
      <div className="relative min-w-[200px] flex-1">
        <Search
          size={13}
          className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        />
        <MoteHaloInput
          data-testid="candidate-picker-search"
          value={searchText}
          placeholder={t("aiWorkbench:candidatePicker.searchPlaceholder")}
          onChange={(e) => onSearchChange(e.target.value)}
          className="pl-8"
        />
      </div>

      {hasActiveFilter && (
        <button
          type="button"
          data-testid="candidate-picker-reset-filters"
          onClick={onResetFilters}
          className="motehalo-focus-ring inline-flex h-8 shrink-0 items-center gap-1 rounded-[8px] px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-secondary)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <RotateCcw size={11} />
          {t("aiWorkbench:candidatePicker.resetFilters")}
        </button>
      )}
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex flex-wrap items-center gap-1">
        {filterTabs.map((tab) => {
          const active = filterTab === tab.id;
          return (
            <button
              key={tab.id}
              type="button"
              data-testid={`candidate-picker-tab-${tab.id}`}
              aria-pressed={active}
              onClick={() => onFilterTabChange(tab.id)}
              className="motehalo-focus-ring inline-flex h-7 items-center rounded-[8px] px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
              style={{
                backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
              }}
            >
              {tab.label}
            </button>
          );
        })}
      </div>

      <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
        <button
          type="button"
          data-testid="candidate-picker-select-filtered"
          onClick={onSelectAllFiltered}
          className="motehalo-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
          style={{ color: "var(--motehalo-accent-text)" }}
        >
          {t("aiWorkbench:candidatePicker.selectFiltered")}
        </button>
        <button
          type="button"
          data-testid="candidate-picker-select-healthy"
          title={t("aiWorkbench:candidatePicker.selectHealthyTitle")}
          onClick={onSelectOnlyHealthy}
          className="motehalo-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {t("aiWorkbench:candidatePicker.selectHealthy")}
        </button>
        <button
          type="button"
          data-testid="candidate-picker-invert"
          onClick={onInvertFiltered}
          className="motehalo-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {t("aiWorkbench:candidatePicker.invert")}
        </button>
        <button
          type="button"
          data-testid="candidate-picker-clear"
          onClick={onClearSelection}
          className="motehalo-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          {t("aiWorkbench:candidatePicker.clear")}
        </button>
      </div>
    </div>

    {(tierOptions.length > 0 || groupOptions.length > 0 || tagOptions.length > 0) && (
      <div
        data-testid="candidate-picker-detail-filters"
        className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        {tierOptions.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5" data-testid="candidate-picker-tier-filters">
            <span className="w-8 shrink-0 text-[11px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:candidatePicker.labelTier")}
            </span>
            <PickerFilterChip
              testId="candidate-picker-tier-all"
              active={tierFilters.length === 0}
              label={t("aiWorkbench:candidatePicker.all")}
              count={totalCount}
              onClick={() => onSetTierFilters([])}
            />
            {tierOptions.map((opt) => (
              <PickerFilterChip
                key={opt.value}
                testId={`candidate-picker-tier-${opt.value}`}
                active={tierFilters.includes(opt.value)}
                label={opt.label}
                count={opt.count}
                onClick={() => onSetTierFilters((prev) => toggleStringFilter(prev, opt.value))}
              />
            ))}
          </div>
        )}

        {groupOptions.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5" data-testid="candidate-picker-group-filters">
            <span className="w-8 shrink-0 text-[11px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:candidatePicker.labelGroup")}
            </span>
            <PickerFilterChip
              testId="candidate-picker-group-all"
              active={groupFilters.length === 0}
              label={t("aiWorkbench:candidatePicker.all")}
              count={totalCount}
              onClick={() => onSetGroupFilters([])}
            />
            {groupOptions.map((g) => (
              <PickerFilterChip
                key={g.id}
                testId={`candidate-picker-group-${g.id}`}
                active={groupFilters.includes(g.id)}
                label={g.name}
                count={g.count}
                onClick={() => onSetGroupFilters((prev) => toggleStringFilter(prev, g.id))}
              />
            ))}
            {ungroupedCount > 0 && (
              <PickerFilterChip
                testId="candidate-picker-group-__ungrouped__"
                active={groupFilters.includes("__ungrouped__")}
                label={t("aiWorkbench:candidatePicker.ungrouped")}
                count={ungroupedCount}
                onClick={() => onSetGroupFilters((prev) => toggleStringFilter(prev, "__ungrouped__"))}
              />
            )}
          </div>
        )}

        {tagOptions.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5" data-testid="candidate-picker-tag-filters">
            <span className="w-8 shrink-0 text-[11px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:candidatePicker.labelTag")}
            </span>
            <PickerFilterChip
              testId="candidate-picker-tag-all"
              active={tagFilters.length === 0}
              label={t("aiWorkbench:candidatePicker.all")}
              onClick={() => onSetTagFilters([])}
            />
            {tagOptions.map((tg) => (
              <PickerFilterChip
                key={tg.lower}
                testId={`candidate-picker-tag-${tg.name}`}
                active={tagFilters.includes(tg.name)}
                label={`#${tg.name}`}
                count={tg.count}
                onClick={() => onSetTagFilters((prev) => toggleStringFilter(prev, tg.name))}
              />
            ))}
          </div>
        )}
      </div>
    )}
  </div>
  );
};

export interface CandidatePickerRowProps {
  readonly acc: PublicAccountEnvelope;
  readonly checked: boolean;
  readonly isActive: boolean;
  readonly rankMeta?: { idx: number; item: AutoSwitchCandidateView };
  readonly skippedMeta?: AutoSwitchSkippedAccount;
  readonly groupNameById: ReadonlyMap<string, string>;
  readonly privacyMode: boolean;
  readonly onToggle: (id: string) => void;
}

export const CandidatePickerRow: React.FC<CandidatePickerRowProps> = ({
  acc,
  checked,
  isActive,
  rankMeta,
  skippedMeta,
  groupNameById,
  privacyMode,
  onToggle,
}) => {
  useAppLocale();
  const disabled = !acc.projection.canSwitch;
  const accGroupId = getAccountGroupId(acc);
  const accTags = getAccountTags(acc);
  const groupName = accGroupId ? groupNameById.get(accGroupId) : undefined;
  const displayTitle = maskIdentity(acc.projection.title || acc.identity, privacyMode);
  const showSubtitle =
    acc.projection.subtitle &&
    acc.projection.subtitle !== acc.projection.title &&
    acc.projection.subtitle !== acc.identity;
  const chips = acc.projection.quotaChips ?? [];

  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      disabled={disabled}
      data-testid={`candidate-picker-item-${acc.id}`}
      onClick={() => {
        if (!disabled) onToggle(acc.id);
      }}
      className="motehalo-focus-ring flex w-full items-start gap-3 rounded-[10px] px-3 py-2.5 text-left transition-colors"
      style={{
        cursor: disabled ? "not-allowed" : "pointer",
        opacity: disabled ? 0.55 : 1,
        backgroundColor: checked ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
        border: checked ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
      }}
    >
      <span
        className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-[4px] transition-colors"
        style={{
          backgroundColor: checked ? "var(--motehalo-accent)" : "var(--motehalo-surface)",
          border: checked ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border-strong, var(--motehalo-border))",
          color: "#FFFFFF",
        }}
      >
        {checked && <Check size={11} strokeWidth={3} />}
      </span>

      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <span className="max-w-[260px] truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {displayTitle}
            </span>
            {isActive && <MoteHaloBadge tone="accent">{t("aiWorkbench:candidatePicker.activeBadge")}</MoteHaloBadge>}
            {rankMeta && (
              <MoteHaloBadge tone="success">
                {rankMeta.idx === 0 ? t("aiWorkbench:candidatePicker.rankFirst") : t("aiWorkbench:candidatePicker.rankNth", { rank: rankMeta.idx + 1 })}
              </MoteHaloBadge>
            )}
            {acc.projection.planLabel && <MoteHaloBadge tone="neutral">{acc.projection.planLabel}</MoteHaloBadge>}
            {acc.projection.partitionLabel && <MoteHaloBadge tone="neutral">{acc.projection.partitionLabel}</MoteHaloBadge>}
            {groupName && <MoteHaloBadge tone="neutral">{groupName}</MoteHaloBadge>}
            {accTags.slice(0, 3).map((tag) => (
              <span
                key={tag}
                className="rounded px-1.5 py-0.5 text-[10px]"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  color: "var(--motehalo-text-tertiary)",
                  border: "1px solid var(--motehalo-border)",
                }}
              >
                #{tag}
              </span>
            ))}
          </div>

          <div className="flex shrink-0 items-center gap-1.5 text-[11px] font-mono tabular-nums">
            <span className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {acc.projection.primaryMetric || "--"}
            </span>
            {acc.projection.resetHint && (
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{acc.projection.resetHint}</span>
            )}
          </div>
        </div>

        {chips.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5">
            {chips.map((chip, idx) => {
              const colors = quotaChipToneColor(chip.tone);
              const valText = chip.valueText || `${chip.percentage}%`;
              return (
                <span
                  key={chip.key || `${chip.label}-${idx}`}
                  title={chip.tooltip || chip.resetHint}
                  className="inline-flex items-center gap-1 rounded-[6px] px-1.5 py-0.5 font-mono text-[10px] tabular-nums"
                  style={{
                    backgroundColor: colors.bg,
                    color: colors.fg,
                    border: `1px solid ${colors.border}`,
                  }}
                >
                  <span className="font-sans">{chip.label}</span>
                  <span className="font-semibold">{valText}</span>
                  {chip.resetHint && <span className="opacity-75">· {chip.resetHint}</span>}
                </span>
              );
            })}
          </div>
        )}

        {(skippedMeta || acc.projection.statusWarning || rankMeta?.item.reasonTag || showSubtitle || acc.notes) && (
          <div
            className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            {skippedMeta && (
              <span
                style={{
                  color:
                    skippedMeta.reason === "abnormal"
                      ? "var(--motehalo-danger, #EF4444)"
                      : "var(--motehalo-warning, #D97706)",
                }}
              >
                {t("aiWorkbench:candidatePicker.skippedPrefix", { detail: skippedMeta.detail || skippedMeta.reason })}
              </span>
            )}
            {!skippedMeta && acc.projection.statusWarning && (
              <span style={{ color: "var(--motehalo-danger, #EF4444)" }}>{acc.projection.statusWarning}</span>
            )}
            {rankMeta?.item.reasonTag && <span>{t("aiWorkbench:candidatePicker.reasonPrefix", { reason: rankMeta.item.reasonTag })}</span>}
            {showSubtitle && <span>{maskIdentity(acc.projection.subtitle || "", privacyMode)}</span>}
            {acc.notes && <span className="truncate">{t("aiWorkbench:candidatePicker.notesPrefix", { notes: acc.notes })}</span>}
          </div>
        )}
      </div>
    </button>
  );
};
