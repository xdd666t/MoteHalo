import React, { useMemo, useRef, useState } from "react";
import {
  Activity,
  Check,
  FolderKanban,
  Layers,
  ListFilter,
  Pin,
  RotateCcw,
  SlidersHorizontal,
  X,
} from "lucide-react";
import { MoteHaloPopover } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  getAIPlatformPlugin,
  normalizeSortBy,
  normalizeTierKey,
  type AIConfigPreset,
  type AISortBy,
  type AccountGroup,
  type AccountHealth,
} from "@motehalo/ai-sdk";
import { ConfigPresetBar } from "./ConfigPresetBar";
import { FilterTagSection } from "./FilterTagSection";

const SortOptions: readonly { readonly value: AISortBy; readonly labelKey: string }[] = [
  { value: "manual", labelKey: "aiWorkbench:filter.sortManual" },
  { value: "quota_desc", labelKey: "aiWorkbench:filter.sortQuotaDesc" },
  { value: "quota_asc", labelKey: "aiWorkbench:filter.sortQuotaAsc" },
  { value: "reset_asc", labelKey: "aiWorkbench:filter.sortResetAsc" },
  { value: "recent", labelKey: "aiWorkbench:filter.sortRecent" },
];

const HealthOptionList: readonly { readonly id: AccountHealth; readonly labelKey: string }[] = [
  { id: "healthy", labelKey: "aiWorkbench:filter.healthHealthy" },
  { id: "abnormal", labelKey: "aiWorkbench:filter.healthAbnormal" },
];

function getDefaultAllTierOptions(): readonly { readonly value: string; readonly label: string }[] {
  return [
    { value: "ULTRA", label: "ULTRA 20X" },
    { value: "ULTRA_LITE", label: "ULTRA 5X" },
    { value: "PRO", label: "PRO / PLUS" },
    { value: "ENTERPRISE", label: t("aiWorkbench:filter.tierEnterprise") },
    { value: "FREE", label: "FREE" },
    { value: "TRIAL", label: "TRIAL" },
    { value: "API_KEY", label: "API Key" },
  ];
}

function getFallbackTierLabel(tier: string): string {
  if (tier === "ENTERPRISE") return t("aiWorkbench:filter.tierEnterprise");
  const staticMap: Readonly<Record<string, string>> = {
    ULTRA: "ULTRA 20X",
    ULTRA_LITE: "ULTRA 5X",
    PRO: "PRO / PLUS",
    FREE: "FREE",
    TRIAL: "TRIAL",
    API_KEY: "API Key",
  };
  return staticMap[tier] ?? tier;
}

function sameUnordered(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  const setA = new Set(a);
  return b.every((v) => setA.has(v));
}

function sumCounts(map: Readonly<Record<string, number>> | undefined): number | undefined {
  if (!map) return undefined;
  let total = 0;
  for (const v of Object.values(map)) total += v;
  return total;
}

function buildScopedTierOptions(
  scope: string,
  availableTiers: readonly string[] | undefined,
  selectedTiers: readonly string[],
): readonly { readonly value: string; readonly label: string }[] {
  const plugin = scope && scope !== "all" ? getAIPlatformPlugin(scope) : undefined;
  const base = plugin?.tierFilterOptions ?? getDefaultAllTierOptions();
  const exactSeen = new Set<string>();
  const canonSeen = new Set<string>();
  for (const opt of base) {
    const norm = opt.value.trim().toUpperCase();
    exactSeen.add(norm);
    canonSeen.add(normalizeTierKey(norm));
  }
  const extras: { readonly value: string; readonly label: string }[] = [];
  for (const tier of [...(availableTiers ?? []), ...selectedTiers]) {
    const norm = tier.trim().toUpperCase();
    if (!norm || exactSeen.has(norm)) continue;
    const canon = normalizeTierKey(norm);
    if (canonSeen.has(canon)) continue;
    exactSeen.add(norm);
    canonSeen.add(canon);
    extras.push({ value: norm, label: getFallbackTierLabel(norm) });
  }
  return extras.length > 0 ? [...base, ...extras] : base;
}

function resolveOptionTierCount(
  tierCounts: Readonly<Record<string, number>> | undefined,
  optValue: string,
  exactOptionValues: ReadonlySet<string>,
): number | undefined {
  if (!tierCounts) return undefined;
  const normOpt = optValue.trim().toUpperCase();
  const canonOpt = normalizeTierKey(normOpt);
  let sum = 0;
  for (const [k, v] of Object.entries(tierCounts)) {
    const normKey = k.trim().toUpperCase();
    if (normKey === normOpt) {
      sum += v;
    } else if (normOpt === canonOpt && !exactOptionValues.has(normKey) && normalizeTierKey(normKey) === canonOpt) {
      sum += v;
    }
  }
  return sum;
}

export interface AccountFilterPopoverProps {
  readonly activePlatform: string;
  readonly groups: readonly AccountGroup[];
  readonly allTags: readonly string[];
  readonly availableTiers?: readonly string[];
  readonly healthCounts?: Readonly<Record<string, number>>;
  readonly tierCounts?: Readonly<Record<string, number>>;
  readonly groupCounts?: Readonly<Record<string, number>>;
  readonly tagCounts?: Readonly<Record<string, number>>;
  readonly groupFilters: readonly string[];
  readonly tierFilters: readonly string[];
  readonly healthFilters: readonly AccountHealth[];
  readonly tagFilters: readonly string[];
  readonly excludeTagFilters?: readonly string[];
  readonly sortBy?: AISortBy;
  readonly currentFirst?: boolean;
  readonly presets?: readonly AIConfigPreset[];
  readonly activePresetId?: string;
  readonly onToggleGroup: (gid: string) => void;
  readonly onToggleTier: (tier: string) => void;
  readonly onToggleHealth: (h: AccountHealth) => void;
  readonly onToggleTag: (tag: string) => void;
  readonly onToggleExcludeTag?: (tag: string) => void;
  readonly onClearGroups?: () => void;
  readonly onClearTiers?: () => void;
  readonly onClearHealth?: () => void;
  readonly onClearTags?: () => void;
  readonly onSortChange?: (sort: AISortBy) => void;
  readonly onToggleCurrentFirst?: () => void;
  readonly onSelectPreset?: (presetId: string) => void;
  readonly onSavePreset?: (name: string, overwriteId?: string) => void;
  readonly onDeletePreset?: (presetId: string) => void;
  readonly onResetFilters: () => void;
  readonly onOpenGroupManager: () => void;
  readonly onOpenTagManager?: () => void;
}

export const AccountFilterPopover: React.FC<AccountFilterPopoverProps> = ({
  activePlatform,
  groups,
  allTags,
  availableTiers,
  healthCounts,
  tierCounts,
  groupCounts,
  tagCounts,
  groupFilters,
  tierFilters,
  healthFilters,
  tagFilters,
  excludeTagFilters = [],
  sortBy,
  currentFirst = true,
  presets = [],
  activePresetId = "",
  onToggleGroup,
  onToggleTier,
  onToggleHealth,
  onToggleTag,
  onToggleExcludeTag,
  onClearGroups,
  onClearTiers,
  onClearHealth,
  onSortChange,
  onToggleCurrentFirst,
  onSelectPreset,
  onSavePreset,
  onDeletePreset,
  onResetFilters,
  onOpenGroupManager,
  onOpenTagManager,
}) => {
  const locale = useAppLocale();
  const anchorWrapRef = useRef<HTMLDivElement | null>(null);
  const [open, setOpen] = useState(false);
  const boundaryEl = open
    ? (anchorWrapRef.current?.closest("main, [data-testid^='ai-platform-page-']") ?? undefined)
    : undefined;
  const normalizedSort = normalizeSortBy(sortBy);

  const scopedGroups = useMemo(
    () => (activePlatform === "all" ? groups : groups.filter((g) => g.platform === activePlatform)),
    [activePlatform, groups],
  );
  const tierOptions = useMemo(
    () => buildScopedTierOptions(activePlatform, availableTiers, tierFilters),
    [activePlatform, availableTiers, tierFilters, locale],
  );
  const exactTierOptionSet = useMemo(
    () => new Set(tierOptions.map((opt) => opt.value.trim().toUpperCase())),
    [tierOptions],
  );
  const validTagLowerSet = useMemo(() => new Set(allTags.map((t) => t.toLowerCase())), [allTags]);
  const effectiveTagFilters = useMemo(
    () => tagFilters.filter((t) => validTagLowerSet.has(t.trim().toLowerCase())),
    [tagFilters, validTagLowerSet],
  );
  const effectiveExcludeTagFilters = useMemo(
    () => excludeTagFilters.filter((t) => validTagLowerSet.has(t.trim().toLowerCase())),
    [excludeTagFilters, validTagLowerSet],
  );
  const activeCount =
    healthFilters.length +
    tierFilters.length +
    groupFilters.length +
    effectiveTagFilters.length +
    effectiveExcludeTagFilters.length;
  const sortChanged = Boolean(sortBy && normalizedSort !== "manual" && normalizedSort !== "priority");
  const totalHealthCount = useMemo(() => sumCounts(healthCounts), [healthCounts]);
  const totalTierCount = useMemo(() => sumCounts(tierCounts), [tierCounts]);
  const totalGroupCount = useMemo(() => sumCounts(groupCounts), [groupCounts]);
  const activePreset = useMemo(
    () => (activePresetId ? presets.find((p) => p.id === activePresetId) : undefined),
    [activePresetId, presets],
  );
  const isPresetDirty = useMemo(() => {
    if (!activePreset) return false;
    const presetValidTags = activePreset.tagFilters.filter((t) => validTagLowerSet.has(t.trim().toLowerCase()));
    const presetValidExcludes = (activePreset.excludeTagFilters ?? []).filter((t) =>
      validTagLowerSet.has(t.trim().toLowerCase()),
    );
    return (
      normalizeSortBy(activePreset.sortBy) !== normalizedSort ||
      (activePreset.currentFirst !== undefined && activePreset.currentFirst !== currentFirst) ||
      !sameUnordered(activePreset.groupFilters, groupFilters) ||
      !sameUnordered(activePreset.tierFilters, tierFilters) ||
      !sameUnordered(activePreset.healthFilters, healthFilters) ||
      !sameUnordered(presetValidTags, effectiveTagFilters) ||
      !sameUnordered(presetValidExcludes, effectiveExcludeTagFilters)
    );
  }, [
    activePreset,
    normalizedSort,
    currentFirst,
    groupFilters,
    tierFilters,
    healthFilters,
    effectiveTagFilters,
    effectiveExcludeTagFilters,
    validTagLowerSet,
  ]);

  const handleClearHealth = () => {
    if (healthFilters.length === 0) return;
    if (onClearHealth) onClearHealth();
    else for (const h of healthFilters) onToggleHealth(h);
  };
  const handleClearTiers = () => {
    if (tierFilters.length === 0) return;
    if (onClearTiers) onClearTiers();
    else for (const t of tierFilters) onToggleTier(t);
  };
  const handleClearGroups = () => {
    if (groupFilters.length === 0) return;
    if (onClearGroups) onClearGroups();
    else for (const g of groupFilters) onToggleGroup(g);
  };

  return (
    <div ref={anchorWrapRef} className="relative flex shrink-0 items-center gap-1.5">
      <MoteHaloPopover
        open={open}
        onOpenChange={setOpen}
        side="bottom"
        align="end"
        sideOffset={8}
        collisionPadding={12}
        collisionBoundary={boundaryEl}
        role="dialog"
        ariaLabel={t("aiWorkbench:filter.panelAria")}
        testId="filter-popover-panel"
        contentClassName="flex w-[min(448px,calc(100vw-24px))] flex-col overflow-hidden rounded-[16px] p-0"
        contentStyle={{
          maxWidth: "min(448px, var(--radix-popover-content-available-width, calc(100vw - 24px)))",
          maxHeight: "min(560px, var(--radix-popover-content-available-height, calc(100vh - 140px)))",
          backgroundColor: "var(--motehalo-surface)",
          border: "1px solid var(--motehalo-border)",
          boxShadow: "var(--motehalo-shadow-float)",
        }}
        trigger={
          <button
            type="button"
            data-testid="filter-popover-trigger"
            aria-expanded={open}
            aria-haspopup="dialog"
            title={activeCount > 0 ? t("aiWorkbench:filter.triggerTitleActive", { count: activeCount }) : t("aiWorkbench:filter.triggerTitleIdle")}
            className="motehalo-focus-ring inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[9px] px-2.5 text-xs font-medium whitespace-nowrap cursor-pointer transition-colors"
            style={{
              backgroundColor: open || activeCount > 0 ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: open || activeCount > 0 ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: open || activeCount > 0 ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            <SlidersHorizontal size={13} />
            <span>{t("aiWorkbench:filter.configBtn")}</span>
          </button>
        }
      >
        {/* 顶部固定标题栏 */}
        <div
          className="flex shrink-0 items-center justify-between gap-2 px-4 py-2.5"
          style={{ borderBottom: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center gap-2">
            <SlidersHorizontal size={13} style={{ color: "var(--motehalo-accent-text)" }} />
            <span className="text-[12.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {t("aiWorkbench:filter.panelTitle")}
            </span>
            {activeCount > 0 && (
              <span
                className="rounded-full px-1.5 py-0.5 font-mono text-[10px] font-semibold leading-none tabular-nums"
                style={{
                  backgroundColor: "var(--motehalo-accent-soft)",
                  color: "var(--motehalo-accent-text)",
                }}
              >
                {t("aiWorkbench:filter.activeCountBadge", { count: activeCount })}
              </span>
            )}
          </div>
          <div className="flex items-center gap-1.5">
            {(activeCount > 0 || sortChanged) && (
              <button
                type="button"
                onClick={onResetFilters}
                className="motehalo-focus-ring inline-flex h-6 items-center gap-1 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
              >
                <RotateCcw size={10} />
                <span>{t("aiWorkbench:filter.reset")}</span>
              </button>
            )}
            <button
              type="button"
              aria-label={t("aiWorkbench:filter.closeAria")}
              onClick={() => setOpen(false)}
              className="motehalo-focus-ring inline-flex h-6 w-6 items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <X size={13} />
            </button>
          </div>
        </div>

        {/* 中部舒适滚动内容区 */}
        <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-3.5 pt-2 pb-3">
          {(Boolean(onSelectPreset && onSavePreset) || Boolean(sortBy && onSortChange)) && (
            <div
              className="flex flex-col gap-2 rounded-[12px] p-2.5"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                border: "1px solid var(--motehalo-border)",
              }}
            >
              {onSelectPreset && onSavePreset && (
                <>
                  <ConfigPresetBar
                    presets={presets}
                    activePresetId={activePresetId}
                    isDirty={isPresetDirty}
                    onSelectPreset={onSelectPreset}
                    onSavePreset={onSavePreset}
                    onDeletePreset={onDeletePreset}
                  />
                  {sortBy && onSortChange && (
                    <div style={{ borderTop: "1px solid var(--motehalo-border)" }} />
                  )}
                </>
              )}

              {sortBy && onSortChange && (
                <FilterSection
                  title={t("aiWorkbench:filter.sortSectionTitle")}
                  icon={<ListFilter size={12} />}
                  action={
                    onToggleCurrentFirst ? (
                      <button
                        type="button"
                        role="switch"
                        aria-checked={currentFirst}
                        data-testid="filter-current-first"
                        onClick={onToggleCurrentFirst}
                        className="motehalo-focus-ring inline-flex h-5 items-center gap-1 rounded-full px-2 text-[10px] font-medium cursor-pointer transition-colors"
                        style={{
                          backgroundColor: currentFirst ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                          color: currentFirst ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)",
                          border: currentFirst ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                        }}
                      >
                        <Pin size={10} />
                        <span>{t("aiWorkbench:filter.currentFirst")}</span>
                      </button>
                    ) : undefined
                  }
                >
                  {SortOptions.map((opt) => (
                    <MultiChip
                      key={opt.value}
                      testId={`sort-option-${opt.value}`}
                      active={normalizedSort === opt.value}
                      label={t(opt.labelKey)}
                      idleBg="var(--motehalo-surface)"
                      onClick={() => onSortChange(opt.value)}
                    />
                  ))}
                </FilterSection>
              )}
            </div>
          )}

          <div className="flex flex-col gap-3">
            <FilterSection title={t("aiWorkbench:filter.healthSectionTitle")} icon={<Activity size={12} />}>
              <MultiChip
                testId="filter-health-all"
                active={healthFilters.length === 0}
                label={t("aiWorkbench:filter.all")}
                count={totalHealthCount}
                onClick={handleClearHealth}
              />
              {HealthOptionList.map((opt) => (
                <MultiChip
                  key={opt.id}
                  testId={`filter-health-${opt.id}`}
                  active={healthFilters.includes(opt.id)}
                  label={t(opt.labelKey)}
                  count={healthCounts ? (healthCounts[opt.id] ?? 0) : undefined}
                  onClick={() => onToggleHealth(opt.id)}
                />
              ))}
            </FilterSection>

            <div style={{ borderTop: "1px solid var(--motehalo-border)" }} />

            <FilterSection title={t("aiWorkbench:filter.tierSectionTitle")} icon={<Layers size={12} />}>
              <MultiChip
                testId="filter-tier-all"
                active={tierFilters.length === 0}
                label={t("aiWorkbench:filter.all")}
                count={totalTierCount}
                onClick={handleClearTiers}
              />
              {tierOptions.map((opt) => {
                const normVal = opt.value.trim().toUpperCase();
                const isActive = tierFilters.some((tf) => {
                  const normTf = tf.trim().toUpperCase();
                  return normTf === normVal || (!exactTierOptionSet.has(normTf) && normalizeTierKey(normTf) === normVal);
                });
                return (
                  <MultiChip
                    key={opt.value}
                    testId={`filter-tier-${opt.value}`}
                    active={isActive}
                    label={opt.label}
                    count={resolveOptionTierCount(tierCounts, opt.value, exactTierOptionSet)}
                    onClick={() => onToggleTier(opt.value)}
                  />
                );
              })}
            </FilterSection>

            {scopedGroups.length > 0 && (
              <>
                <div style={{ borderTop: "1px solid var(--motehalo-border)" }} />
                <FilterSection
                  title={t("aiWorkbench:filter.groupSectionTitle")}
                  icon={<FolderKanban size={12} />}
                  action={
                    <button
                      type="button"
                      data-testid="popover-open-group-manager"
                      onClick={() => {
                        setOpen(false);
                        onOpenGroupManager();
                      }}
                      className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer hover:underline"
                      style={{ color: "var(--motehalo-accent-text)" }}
                    >
                      {t("aiWorkbench:filter.manageGroups")}
                    </button>
                  }
                >
                  <MultiChip
                    testId="filter-group-all"
                    active={groupFilters.length === 0}
                    label={t("aiWorkbench:filter.all")}
                    count={totalGroupCount}
                    onClick={handleClearGroups}
                  />
                  {scopedGroups.map((g) => (
                    <MultiChip
                      key={g.id}
                      testId={`filter-group-${g.id}`}
                      active={groupFilters.includes(g.id)}
                      label={g.name}
                      count={groupCounts ? (groupCounts[g.id] ?? 0) : undefined}
                      onClick={() => onToggleGroup(g.id)}
                    />
                  ))}
                  <MultiChip
                    testId="filter-group-__ungrouped__"
                    active={groupFilters.includes("__ungrouped__")}
                    label={t("aiWorkbench:filter.ungrouped")}
                    count={groupCounts ? (groupCounts.__ungrouped__ ?? 0) : undefined}
                    onClick={() => onToggleGroup("__ungrouped__")}
                  />
                </FilterSection>
              </>
            )}

            {(allTags.length > 0 || Boolean(onOpenTagManager)) && (
              <>
                <div style={{ borderTop: "1px solid var(--motehalo-border)" }} />
                <FilterTagSection
                  allTags={allTags}
                  tagCounts={tagCounts}
                  includeTags={effectiveTagFilters}
                  excludeTags={effectiveExcludeTagFilters}
                  onToggleIncludeTag={onToggleTag}
                  onToggleExcludeTag={onToggleExcludeTag}
                  onOpenTagManager={onOpenTagManager}
                  onClosePopover={() => setOpen(false)}
                />
              </>
            )}
          </div>
        </div>
      </MoteHaloPopover>
    </div>
  );
};

const FilterSection: React.FC<{
  readonly title: string;
  readonly icon?: React.ReactNode;
  readonly action?: React.ReactNode;
  readonly children: React.ReactNode;
}> = ({ title, icon, action, children }) => (
  <div className="flex flex-col gap-1.5">
    <div className="flex items-center justify-between gap-2">
      <div className="flex items-center gap-1.5">
        {icon && <span style={{ color: "var(--motehalo-text-tertiary)" }}>{icon}</span>}
        <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
          {title}
        </span>
      </div>
      {action}
    </div>
    <div className="flex flex-wrap gap-1.5">{children}</div>
  </div>
);

const MultiChip: React.FC<{
  readonly active: boolean;
  readonly label: string;
  readonly count?: number;
  readonly idleBg?: string;
  readonly testId?: string;
  readonly onClick: () => void;
}> = ({ active, label, count, idleBg = "var(--motehalo-surface-subtle)", testId, onClick }) => (
  <button
    type="button"
    data-testid={testId}
    aria-pressed={active}
    title={label}
    onClick={onClick}
    className={`motehalo-focus-ring inline-flex h-7 min-w-0 max-w-full items-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors ${
      count !== undefined ? "pl-2.5 pr-1.5" : "px-2.5"
    }`}
    style={{
      backgroundColor: active ? "var(--motehalo-accent-soft)" : idleBg,
      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
      border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
    }}
  >
    {active && <Check size={11} className="shrink-0" />}
    <span className="min-w-0 truncate">{label}</span>
    {count !== undefined && (
      <span
        data-testid={testId ? `${testId}-count` : undefined}
        className="ml-0.5 inline-flex h-[16px] min-w-[16px] shrink-0 items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold leading-none tabular-nums"
        style={{
          backgroundColor: active ? "var(--motehalo-accent)" : "var(--motehalo-surface)",
          color: active ? "#fff" : count > 0 ? "var(--motehalo-text-secondary)" : "var(--motehalo-text-tertiary)",
          border: active ? "1px solid transparent" : "1px solid var(--motehalo-border)",
        }}
      >
        {count}
      </span>
    )}
  </button>
);
