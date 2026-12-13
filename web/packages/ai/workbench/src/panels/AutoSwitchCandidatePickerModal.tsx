import React, { useEffect, useMemo, useRef, useState } from "react";
import { Check, RotateCcw, Search, UserCheck, Users } from "lucide-react";
import { MoteBadge, MoteButton, MoteDialogFrame, MoteInput } from "@mote/core-design-system";
import {
  maskIdentity,
  type AccountGroup,
  type AccountTag,
  type AutoSwitchCandidateView,
  type AutoSwitchRuntimeView,
  type AutoSwitchSkippedAccount,
  type PublicAccountEnvelope,
} from "@mote/ai-sdk";
import {
  buildGroupFilterOptions,
  buildInitialDraftSelection,
  buildTagFilterOptions,
  buildTierFilterOptions,
  computeCandidateCounts,
  filterCandidateAccounts,
  getAccountGroupId,
  getAccountTags,
  isFreeTierAccount,
  isHealthyCandidateAccount,
  quotaChipToneColor,
  sortCandidateAccounts,
  toggleStringFilter,
  type CandidatePickerFilterTab,
} from "./candidatePickerHelpers";

export interface AutoSwitchCandidatePickerModalProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly displayName: string;
  readonly accounts: readonly PublicAccountEnvelope[];
  readonly groups: readonly AccountGroup[];
  readonly tags?: readonly AccountTag[];
  readonly tierFilterOptions?: readonly { readonly value: string; readonly label: string }[];
  readonly activeAccountId?: string;
  readonly runtimeView?: AutoSwitchRuntimeView;
  readonly scopeMode: "all" | "group" | "selected";
  readonly candidateGroupId: string;
  readonly selectedAccountIds: readonly string[];
  readonly privacyMode: boolean;
  readonly onApplySelected: (ids: readonly string[]) => void;
  readonly onResetAll: () => void;
}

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
    className="mote-focus-ring inline-flex h-6 items-center gap-1 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors"
    style={{
      backgroundColor: active ? "var(--mote-accent-soft)" : "var(--mote-surface)",
      color: active ? "var(--mote-accent)" : "var(--mote-text-secondary)",
      border: active ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
    }}
  >
    <span className="max-w-[140px] truncate">{label}</span>
    {count !== undefined && (
      <span className="font-mono text-[10px] tabular-nums opacity-75">{count}</span>
    )}
  </button>
);

export const AutoSwitchCandidatePickerModal: React.FC<AutoSwitchCandidatePickerModalProps> = ({
  open,
  onClose,
  displayName,
  accounts,
  groups,
  tags = [],
  tierFilterOptions,
  activeAccountId,
  runtimeView,
  scopeMode,
  candidateGroupId,
  selectedAccountIds,
  privacyMode,
  onApplySelected,
  onResetAll,
}) => {
  // @ephemeral-state: 弹窗打开期间的候选账号勾选草稿，点击确认后写入平台设置
  const [draftIds, setDraftIds] = useState<string[]>([]);
  // @ephemeral-state: 弹窗内临时搜索词，关闭弹窗即释放
  const [searchText, setSearchText] = useState("");
  // @ephemeral-state: 弹窗内临时状态筛选标签，关闭弹窗即释放
  const [filterTab, setFilterTab] = useState<CandidatePickerFilterTab>("all");
  // @ephemeral-state: 弹窗内临时套餐筛选，关闭弹窗即释放
  const [tierFilters, setTierFilters] = useState<string[]>([]);
  // @ephemeral-state: 弹窗内临时分组筛选，关闭弹窗即释放
  const [groupFilters, setGroupFilters] = useState<string[]>([]);
  // @ephemeral-state: 弹窗内临时标签筛选，关闭弹窗即释放
  const [tagFilters, setTagFilters] = useState<string[]>([]);

  const wasOpenRef = useRef(false);
  useEffect(() => {
    if (open && !wasOpenRef.current) {
      setDraftIds(buildInitialDraftSelection(accounts, scopeMode, candidateGroupId, selectedAccountIds));
      setSearchText("");
      setFilterTab("all");
      setTierFilters([]);
      const cleanGid = candidateGroupId.trim();
      const hasTargetGroup =
        Boolean(cleanGid) &&
        (groups.some((g) => g.id.trim() === cleanGid) ||
          accounts.some((a) => getAccountGroupId(a) === cleanGid));
      setGroupFilters(scopeMode === "group" && hasTargetGroup ? [cleanGid] : []);
      setTagFilters([]);
    }
    wasOpenRef.current = open;
  }, [open, accounts, groups, scopeMode, candidateGroupId, selectedAccountIds]);

  const draftSet = useMemo(() => new Set(draftIds), [draftIds]);

  const groupNameById = useMemo(() => {
    const map = new Map<string, string>();
    for (const g of groups) {
      map.set(g.id.trim(), g.name);
    }
    return map;
  }, [groups]);

  const rankIndexById = useMemo(() => {
    const map = new Map<string, { idx: number; item: AutoSwitchCandidateView }>();
    const list = runtimeView?.candidates ?? [];
    list.forEach((item, idx) => {
      map.set(item.id, { idx, item });
    });
    return map;
  }, [runtimeView?.candidates]);

  const skippedById = useMemo(() => {
    const map = new Map<string, AutoSwitchSkippedAccount>();
    for (const sk of runtimeView?.skipped ?? []) {
      map.set(sk.id, sk);
    }
    return map;
  }, [runtimeView?.skipped]);

  const sortedAccounts = useMemo(
    () => sortCandidateAccounts(accounts, activeAccountId, rankIndexById),
    [accounts, activeAccountId, rankIndexById],
  );

  const counts = useMemo(
    () => computeCandidateCounts(accounts, skippedById),
    [accounts, skippedById],
  );

  const tierOptions = useMemo(
    () => buildTierFilterOptions(tierFilterOptions, counts.tierCounts, tierFilters),
    [tierFilterOptions, counts.tierCounts, tierFilters],
  );

  const groupOptions = useMemo(
    () => buildGroupFilterOptions(groups, counts.groupCounts),
    [groups, counts.groupCounts],
  );

  const tagOptions = useMemo(
    () => buildTagFilterOptions(tags, accounts, counts.tagCounts),
    [tags, accounts, counts.tagCounts],
  );

  const filteredAccounts = useMemo(
    () =>
      filterCandidateAccounts({
        sortedAccounts,
        searchText,
        groupFilters,
        tierFilters,
        tagFilters,
        filterTab,
        draftSet,
        skippedById,
        groupNameById,
      }),
    [
      sortedAccounts,
      searchText,
      groupFilters,
      tierFilters,
      tagFilters,
      filterTab,
      draftSet,
      skippedById,
      groupNameById,
    ],
  );

  const toggleAccount = (id: string) => {
    setDraftIds((prev) => (prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id]));
  };

  const selectAllFiltered = () => {
    const next = new Set(draftIds);
    for (const acc of filteredAccounts) {
      if (acc.projection.canSwitch) next.add(acc.id);
    }
    setDraftIds(Array.from(next));
  };

  const selectOnlyHealthy = () => {
    setDraftIds(
      accounts
        .filter((a) => isHealthyCandidateAccount(a) && !isFreeTierAccount(a))
        .map((a) => a.id),
    );
  };

  const invertFiltered = () => {
    const next = new Set(draftIds);
    for (const acc of filteredAccounts) {
      if (!acc.projection.canSwitch) continue;
      if (next.has(acc.id)) next.delete(acc.id);
      else next.add(acc.id);
    }
    setDraftIds(Array.from(next));
  };

  const clearSelection = () => {
    setDraftIds([]);
  };

  const resetFilters = () => {
    setSearchText("");
    setFilterTab("all");
    setTierFilters([]);
    setGroupFilters([]);
    setTagFilters([]);
  };

  const hasActiveFilter =
    searchText.trim() !== "" ||
    filterTab !== "all" ||
    tierFilters.length > 0 ||
    groupFilters.length > 0 ||
    tagFilters.length > 0;

  const handleConfirm = () => {
    onApplySelected(draftIds);
    onClose();
  };

  const handleResetAll = () => {
    onResetAll();
    onClose();
  };

  const filterTabs: readonly { readonly id: CandidatePickerFilterTab; readonly label: string }[] = [
    { id: "all", label: `全部 ${counts.total}` },
    { id: "healthy", label: `健康 ${counts.healthy}` },
    { id: "selected", label: `已选 ${draftIds.length}` },
    { id: "skipped", label: `受限/跳过 ${counts.skipped}` },
  ];

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      title={`自定义 ${displayName} 候选账号池`}
      subtitle="按 ULTRA → PRO → FREE 排序（FREE 默认不自动选中），支持按套餐、分组、标签组合筛选"
      icon={<UserCheck size={16} />}
      size="lg"
      fixedHeight="min(640px, 82vh)"
      scrollable={false}
      bodyClassName="flex min-h-0 flex-1 flex-col overflow-hidden px-5 py-4"
      testId="autoswitch-candidate-picker-modal"
      footer={
        <div className="flex w-full flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span style={{ color: "var(--mote-text-secondary)" }}>
              已选{" "}
              <strong className="font-mono tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
                {draftIds.length}
              </strong>{" "}
              / {counts.switchable} 个可切换账号
            </span>
            {scopeMode !== "all" && (
              <MoteButton
                size="sm"
                variant="ghost"
                data-testid="candidate-picker-reset-all"
                icon={<RotateCcw size={12} />}
                onClick={handleResetAll}
              >
                恢复全部健康账号
              </MoteButton>
            )}
          </div>
          <div className="flex items-center gap-2">
            <MoteButton size="sm" variant="secondary" onClick={onClose}>
              取消
            </MoteButton>
            <MoteButton
              size="sm"
              variant="primary"
              disabled={draftIds.length === 0}
              data-testid="candidate-picker-confirm"
              onClick={handleConfirm}
            >
              应用所选 ({draftIds.length})
            </MoteButton>
          </div>
        </div>
      }
    >
      <div className="flex min-h-0 flex-1 flex-col gap-3">
        {/* 搜索 + 状态标签 + 详细多维筛选（套餐 / 分组 / 标签）+ 快捷操作栏 */}
        <div className="flex shrink-0 flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative min-w-[200px] flex-1">
              <Search
                size={13}
                className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2"
                style={{ color: "var(--mote-text-tertiary)" }}
              />
              <MoteInput
                data-testid="candidate-picker-search"
                value={searchText}
                placeholder="搜索邮箱、名称、套餐、分组、标签或备注..."
                onChange={(e) => setSearchText(e.target.value)}
                className="pl-8"
              />
            </div>

            {hasActiveFilter && (
              <button
                type="button"
                data-testid="candidate-picker-reset-filters"
                onClick={resetFilters}
                className="mote-focus-ring inline-flex h-8 shrink-0 items-center gap-1 rounded-[8px] px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
                style={{
                  backgroundColor: "var(--mote-surface-subtle)",
                  color: "var(--mote-text-secondary)",
                  border: "1px solid var(--mote-border)",
                }}
              >
                <RotateCcw size={11} />
                重置筛选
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
                    onClick={() => setFilterTab(tab.id)}
                    className="mote-focus-ring inline-flex h-7 items-center rounded-[8px] px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
                    style={{
                      backgroundColor: active ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                      color: active ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                      border: active ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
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
                onClick={selectAllFiltered}
                className="mote-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
                style={{ color: "var(--mote-accent)" }}
              >
                全选当前
              </button>
              <button
                type="button"
                data-testid="candidate-picker-select-healthy"
                title="仅勾选健康且非 FREE 的可切换账号"
                onClick={selectOnlyHealthy}
                className="mote-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
                style={{ color: "var(--mote-text-secondary)" }}
              >
                仅选付费健康
              </button>
              <button
                type="button"
                data-testid="candidate-picker-invert"
                onClick={invertFiltered}
                className="mote-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
                style={{ color: "var(--mote-text-secondary)" }}
              >
                反选
              </button>
              <button
                type="button"
                data-testid="candidate-picker-clear"
                onClick={clearSelection}
                className="mote-focus-ring rounded-[6px] px-2 py-1 font-medium cursor-pointer transition-colors hover:underline"
                style={{ color: "var(--mote-text-tertiary)" }}
              >
                清空
              </button>
            </div>
          </div>

          {(tierOptions.length > 0 || groupOptions.length > 0 || tagOptions.length > 0) && (
            <div
              data-testid="candidate-picker-detail-filters"
              className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2"
              style={{
                backgroundColor: "var(--mote-surface-subtle)",
                border: "1px solid var(--mote-border)",
              }}
            >
              {tierOptions.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5" data-testid="candidate-picker-tier-filters">
                  <span className="w-8 shrink-0 text-[11px] font-medium" style={{ color: "var(--mote-text-tertiary)" }}>
                    套餐
                  </span>
                  <PickerFilterChip
                    testId="candidate-picker-tier-all"
                    active={tierFilters.length === 0}
                    label="全部"
                    count={counts.total}
                    onClick={() => setTierFilters([])}
                  />
                  {tierOptions.map((opt) => (
                    <PickerFilterChip
                      key={opt.value}
                      testId={`candidate-picker-tier-${opt.value}`}
                      active={tierFilters.includes(opt.value)}
                      label={opt.label}
                      count={opt.count}
                      onClick={() => setTierFilters((prev) => toggleStringFilter(prev, opt.value))}
                    />
                  ))}
                </div>
              )}

              {groupOptions.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5" data-testid="candidate-picker-group-filters">
                  <span className="w-8 shrink-0 text-[11px] font-medium" style={{ color: "var(--mote-text-tertiary)" }}>
                    分组
                  </span>
                  <PickerFilterChip
                    testId="candidate-picker-group-all"
                    active={groupFilters.length === 0}
                    label="全部"
                    count={counts.total}
                    onClick={() => setGroupFilters([])}
                  />
                  {groupOptions.map((g) => (
                    <PickerFilterChip
                      key={g.id}
                      testId={`candidate-picker-group-${g.id}`}
                      active={groupFilters.includes(g.id)}
                      label={g.name}
                      count={g.count}
                      onClick={() => setGroupFilters((prev) => toggleStringFilter(prev, g.id))}
                    />
                  ))}
                  {(counts.groupCounts.__ungrouped__ ?? 0) > 0 && (
                    <PickerFilterChip
                      testId="candidate-picker-group-__ungrouped__"
                      active={groupFilters.includes("__ungrouped__")}
                      label="未分组"
                      count={counts.groupCounts.__ungrouped__ ?? 0}
                      onClick={() => setGroupFilters((prev) => toggleStringFilter(prev, "__ungrouped__"))}
                    />
                  )}
                </div>
              )}

              {tagOptions.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5" data-testid="candidate-picker-tag-filters">
                  <span className="w-8 shrink-0 text-[11px] font-medium" style={{ color: "var(--mote-text-tertiary)" }}>
                    标签
                  </span>
                  <PickerFilterChip
                    testId="candidate-picker-tag-all"
                    active={tagFilters.length === 0}
                    label="全部"
                    onClick={() => setTagFilters([])}
                  />
                  {tagOptions.map((tg) => (
                    <PickerFilterChip
                      key={tg.lower}
                      testId={`candidate-picker-tag-${tg.name}`}
                      active={tagFilters.includes(tg.name)}
                      label={`#${tg.name}`}
                      count={tg.count}
                      onClick={() => setTagFilters((prev) => toggleStringFilter(prev, tg.name))}
                    />
                  ))}
                </div>
              )}
            </div>
          )}
        </div>

        {/* 详细账号列表（内部滚动，筛选时弹窗外框与顶部筛选栏零跳动） */}
        <div className="mote-scroll-stable min-h-0 flex-1 overflow-y-auto pr-0.5">
        {filteredAccounts.length === 0 ? (
          <div
            className="flex h-full flex-col items-center justify-center gap-1.5 rounded-[12px] px-4 py-10 text-center text-xs"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px dashed var(--mote-border)",
              color: "var(--mote-text-tertiary)",
            }}
          >
            <Users size={18} />
            <span>当前筛选条件下没有匹配的账号</span>
          </div>
        ) : (
          <div className="flex flex-col gap-1.5" data-testid="candidate-picker-list">
            {filteredAccounts.map((acc) => {
              const checked = draftSet.has(acc.id);
              const disabled = !acc.projection.canSwitch;
              const isActive = acc.id === activeAccountId;
              const rankMeta = rankIndexById.get(acc.id);
              const skippedMeta = skippedById.get(acc.id);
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
                  key={acc.id}
                  type="button"
                  role="checkbox"
                  aria-checked={checked}
                  disabled={disabled}
                  data-testid={`candidate-picker-item-${acc.id}`}
                  onClick={() => {
                    if (!disabled) toggleAccount(acc.id);
                  }}
                  className="mote-focus-ring flex w-full items-start gap-3 rounded-[10px] px-3 py-2.5 text-left transition-colors"
                  style={{
                    cursor: disabled ? "not-allowed" : "pointer",
                    opacity: disabled ? 0.55 : 1,
                    backgroundColor: checked ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                    border: checked ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
                  }}
                >
                  {/* 勾选框 */}
                  <span
                    className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-[4px] transition-colors"
                    style={{
                      backgroundColor: checked ? "var(--mote-accent)" : "var(--mote-surface)",
                      border: checked ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border-strong, var(--mote-border))",
                      color: "#FFFFFF",
                    }}
                  >
                    {checked && <Check size={11} strokeWidth={3} />}
                  </span>

                  {/* 账号详细主信息 */}
                  <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                        <span
                          className="max-w-[260px] truncate text-xs font-semibold"
                          style={{ color: "var(--mote-text-primary)" }}
                        >
                          {displayTitle}
                        </span>
                        {isActive && <MoteBadge tone="accent">当前值守</MoteBadge>}
                        {rankMeta && (
                          <MoteBadge tone="success">
                            {rankMeta.idx === 0 ? "下一棒 #1" : `顺位 #${rankMeta.idx + 1}`}
                          </MoteBadge>
                        )}
                        {acc.projection.planLabel && (
                          <MoteBadge tone="neutral">{acc.projection.planLabel}</MoteBadge>
                        )}
                        {acc.projection.partitionLabel && (
                          <MoteBadge tone="neutral">{acc.projection.partitionLabel}</MoteBadge>
                        )}
                        {groupName && <MoteBadge tone="neutral">{groupName}</MoteBadge>}
                        {accTags.slice(0, 3).map((tag) => (
                          <span
                            key={tag}
                            className="rounded px-1.5 py-0.5 text-[10px]"
                            style={{
                              backgroundColor: "var(--mote-surface)",
                              color: "var(--mote-text-tertiary)",
                              border: "1px solid var(--mote-border)",
                            }}
                          >
                            #{tag}
                          </span>
                        ))}
                      </div>

                      <div className="flex shrink-0 items-center gap-1.5 text-[11px] font-mono tabular-nums">
                        <span
                          className="font-semibold"
                          style={{ color: "var(--mote-text-primary)" }}
                        >
                          {acc.projection.primaryMetric || "--"}
                        </span>
                        {acc.projection.resetHint && (
                          <span style={{ color: "var(--mote-text-tertiary)" }}>
                            {acc.projection.resetHint}
                          </span>
                        )}
                      </div>
                    </div>

                    {/* 分桶配额芯片明细（展示每个模型族/时间窗余量，便于精准剔除边缘残血号） */}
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
                              {chip.resetHint && (
                                <span className="opacity-75">· {chip.resetHint}</span>
                              )}
                            </span>
                          );
                        })}
                      </div>
                    )}

                    {/* 状态说明 / 跳过原因 / 副标题 / 备注 */}
                    {(skippedMeta ||
                      acc.projection.statusWarning ||
                      rankMeta?.item.reasonTag ||
                      showSubtitle ||
                      acc.notes) && (
                      <div
                        className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px]"
                        style={{ color: "var(--mote-text-tertiary)" }}
                      >
                        {skippedMeta && (
                          <span
                            style={{
                              color:
                                skippedMeta.reason === "abnormal"
                                  ? "var(--mote-danger, #EF4444)"
                                  : "var(--mote-warning, #D97706)",
                            }}
                          >
                            当前跳过：{skippedMeta.detail || skippedMeta.reason}
                          </span>
                        )}
                        {!skippedMeta && acc.projection.statusWarning && (
                          <span style={{ color: "var(--mote-danger, #EF4444)" }}>
                            {acc.projection.statusWarning}
                          </span>
                        )}
                        {rankMeta?.item.reasonTag && <span>策略理由：{rankMeta.item.reasonTag}</span>}
                        {showSubtitle && (
                          <span>{maskIdentity(acc.projection.subtitle || "", privacyMode)}</span>
                        )}
                        {acc.notes && <span className="truncate">备注：{acc.notes}</span>}
                      </div>
                    )}
                  </div>
                </button>
              );
            })}
          </div>
        )}
        </div>
      </div>
    </MoteDialogFrame>
  );
};
