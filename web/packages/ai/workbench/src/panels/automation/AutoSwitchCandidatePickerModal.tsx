import React, { useEffect, useMemo, useRef, useState } from "react";
import { RotateCcw, UserCheck, Users } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import { MoteHaloButton, MoteHaloDialogFrame } from "@motehalo/core-design-system";
import type {
  AccountGroup,
  AccountTag,
  AutoSwitchCandidateView,
  AutoSwitchRuntimeView,
  AutoSwitchSkippedAccount,
  PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import {
  buildGroupFilterOptions,
  buildInitialDraftSelection,
  buildTagFilterOptions,
  buildTierFilterOptions,
  computeCandidateCounts,
  filterCandidateAccounts,
  getAccountGroupId,
  isFreeTierAccount,
  isHealthyCandidateAccount,
  sortCandidateAccounts,
  type CandidatePickerFilterTab,
} from "./candidatePickerHelpers";
import { CandidatePickerFilterBar, CandidatePickerRow } from "./CandidatePickerParts";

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
  useAppLocale();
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
    for (const g of groups) map.set(g.id.trim(), g.name);
    return map;
  }, [groups]);
  const rankIndexById = useMemo(() => {
    const map = new Map<string, { idx: number; item: AutoSwitchCandidateView }>();
    (runtimeView?.candidates ?? []).forEach((item, idx) => map.set(item.id, { idx, item }));
    return map;
  }, [runtimeView?.candidates]);
  const skippedById = useMemo(() => {
    const map = new Map<string, AutoSwitchSkippedAccount>();
    for (const sk of runtimeView?.skipped ?? []) map.set(sk.id, sk);
    return map;
  }, [runtimeView?.skipped]);

  const sortedAccounts = useMemo(
    () => sortCandidateAccounts(accounts, activeAccountId, rankIndexById),
    [accounts, activeAccountId, rankIndexById],
  );
  const counts = useMemo(() => computeCandidateCounts(accounts, skippedById), [accounts, skippedById]);
  const tierOptions = useMemo(
    () => buildTierFilterOptions(tierFilterOptions, counts.tierCounts, tierFilters),
    [tierFilterOptions, counts.tierCounts, tierFilters],
  );
  const groupOptions = useMemo(() => buildGroupFilterOptions(groups, counts.groupCounts), [groups, counts.groupCounts]);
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
    [sortedAccounts, searchText, groupFilters, tierFilters, tagFilters, filterTab, draftSet, skippedById, groupNameById],
  );

  const toggleAccount = (id: string) =>
    setDraftIds((prev) => (prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id]));

  const selectAllFiltered = () => {
    const next = new Set(draftIds);
    for (const acc of filteredAccounts) if (acc.projection.canSwitch) next.add(acc.id);
    setDraftIds(Array.from(next));
  };
  const selectOnlyHealthy = () =>
    setDraftIds(accounts.filter((a) => isHealthyCandidateAccount(a) && !isFreeTierAccount(a)).map((a) => a.id));
  const invertFiltered = () => {
    const next = new Set(draftIds);
    for (const acc of filteredAccounts) {
      if (!acc.projection.canSwitch) continue;
      if (next.has(acc.id)) next.delete(acc.id);
      else next.add(acc.id);
    }
    setDraftIds(Array.from(next));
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

  const filterTabs: readonly { readonly id: CandidatePickerFilterTab; readonly label: string }[] = [
    { id: "all", label: t("aiWorkbench:candidatePicker.tabAll", { count: counts.total }) },
    { id: "healthy", label: t("aiWorkbench:candidatePicker.tabHealthy", { count: counts.healthy }) },
    { id: "selected", label: t("aiWorkbench:candidatePicker.tabSelected", { count: draftIds.length }) },
    { id: "skipped", label: t("aiWorkbench:candidatePicker.tabSkipped", { count: counts.skipped }) },
  ];

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:candidatePicker.dialogTitle", { name: displayName })}
      subtitle={t("aiWorkbench:candidatePicker.dialogSubtitle")}
      icon={<UserCheck size={16} />}
      size="lg"
      fixedHeight="min(640px, 82vh)"
      scrollable={false}
      bodyClassName="flex min-h-0 flex-1 flex-col overflow-hidden px-5 py-4"
      testId="autoswitch-candidate-picker-modal"
      footer={
        <div className="flex w-full flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("aiWorkbench:candidatePicker.selectedSummaryPrefix")}{" "}
              <strong className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                {draftIds.length}
              </strong>{" "}
              {t("aiWorkbench:candidatePicker.selectedSummarySuffix", { total: counts.switchable })}
            </span>
            {scopeMode !== "all" && (
              <MoteHaloButton
                size="sm"
                variant="ghost"
                data-testid="candidate-picker-reset-all"
                icon={<RotateCcw size={12} />}
                onClick={() => {
                  onResetAll();
                  onClose();
                }}
              >
                {t("aiWorkbench:candidatePicker.resetAllBtn")}
              </MoteHaloButton>
            )}
          </div>
          <div className="flex items-center gap-2">
            <MoteHaloButton size="sm" variant="secondary" onClick={onClose}>
              {t("aiWorkbench:candidatePicker.cancel")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              disabled={draftIds.length === 0}
              data-testid="candidate-picker-confirm"
              onClick={() => {
                onApplySelected(draftIds);
                onClose();
              }}
            >
              {t("aiWorkbench:candidatePicker.applyBtn", { count: draftIds.length })}
            </MoteHaloButton>
          </div>
        </div>
      }
    >
      <div className="flex min-h-0 flex-1 flex-col gap-3">
        <CandidatePickerFilterBar
          searchText={searchText}
          filterTab={filterTab}
          filterTabs={filterTabs}
          tierFilters={tierFilters}
          groupFilters={groupFilters}
          tagFilters={tagFilters}
          tierOptions={tierOptions}
          groupOptions={groupOptions}
          tagOptions={tagOptions}
          totalCount={counts.total}
          ungroupedCount={counts.groupCounts.__ungrouped__ ?? 0}
          hasActiveFilter={hasActiveFilter}
          onSearchChange={setSearchText}
          onFilterTabChange={setFilterTab}
          onSetTierFilters={setTierFilters}
          onSetGroupFilters={setGroupFilters}
          onSetTagFilters={setTagFilters}
          onResetFilters={resetFilters}
          onSelectAllFiltered={selectAllFiltered}
          onSelectOnlyHealthy={selectOnlyHealthy}
          onInvertFiltered={invertFiltered}
          onClearSelection={() => setDraftIds([])}
        />

        <div className="motehalo-scroll-stable min-h-0 flex-1 overflow-y-auto pr-0.5">
          {filteredAccounts.length === 0 ? (
            <div
              className="flex h-full flex-col items-center justify-center gap-1.5 rounded-[12px] px-4 py-10 text-center text-xs"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                border: "1px dashed var(--motehalo-border)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              <Users size={18} />
              <span>{t("aiWorkbench:candidatePicker.emptyMatch")}</span>
            </div>
          ) : (
            <div className="flex flex-col gap-1.5" data-testid="candidate-picker-list">
              {filteredAccounts.map((acc) => (
                <CandidatePickerRow
                  key={acc.id}
                  acc={acc}
                  checked={draftSet.has(acc.id)}
                  isActive={acc.id === activeAccountId}
                  rankMeta={rankIndexById.get(acc.id)}
                  skippedMeta={skippedById.get(acc.id)}
                  groupNameById={groupNameById}
                  privacyMode={privacyMode}
                  onToggle={toggleAccount}
                />
              ))}
            </div>
          )}
        </div>
      </div>
    </MoteHaloDialogFrame>
  );
};
