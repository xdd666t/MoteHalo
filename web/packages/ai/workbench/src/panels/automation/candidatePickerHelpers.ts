import { t } from "@motehalo/core-i18n";
import type {
  AccountGroup,
  AccountTag,
  AutoSwitchCandidateView,
  AutoSwitchSkippedAccount,
  PublicAccountEnvelope,
  QuotaChip,
} from "@motehalo/ai-sdk";

export type CandidatePickerFilterTab = "all" | "healthy" | "selected" | "skipped";

const TIER_RANK_ORDER: Readonly<Record<string, number>> = {
  ULTRA: 0,
  ULTRA_LITE: 1,
  ENTERPRISE: 2,
  PRO: 3,
  API_KEY: 4,
  TRIAL: 5,
  FREE: 7,
};

const TIER_FALLBACK_LABELS: Readonly<Record<string, string>> = {
  ULTRA: "ULTRA 20X",
  ULTRA_LITE: "ULTRA 5X",
  get ENTERPRISE() { return t("aiWorkbench:candidatePicker.tierEnterprise"); },
  PRO: "PRO",
  API_KEY: "API Key",
  TRIAL: "TRIAL",
  FREE: "FREE",
};

/** 归一化账号套餐键（兼容 tierKey 与 planLabel 展示文本） */
function resolveAccountTierKey(acc: PublicAccountEnvelope): string {
  const raw = (acc.projection.tierKey || acc.projection.planLabel || "").trim().toUpperCase();
  if (!raw) return "FREE";
  if ((raw.includes("ULTRA") && raw.includes("LITE")) || raw.includes("5X")) return "ULTRA_LITE";
  // @i18n-ignore: 匹配后端套餐标签关键字
  if (raw.includes("ULTRA") || raw.includes("FLAGSHIP") || raw.includes("旗舰")) return "ULTRA";
  if (
    raw.includes("ENTERPRISE") ||
    raw.includes("TEAM") ||
    raw.includes("BUSINESS") ||
    raw.includes("POWER") ||
    // @i18n-ignore: 匹配后端套餐标签关键字
    raw.includes("企业")
  ) {
    return "ENTERPRISE";
  }
  // @i18n-ignore: 匹配后端套餐标签关键字
  if (raw.includes("PRO") || raw.includes("PLUS") || raw.includes("专业")) return "PRO";
  if (raw.includes("API")) return "API_KEY";
  // @i18n-ignore: 匹配后端套餐标签关键字
  if (raw.includes("TRIAL") || raw.includes("试用")) return "TRIAL";
  // @i18n-ignore: 匹配后端套餐标签关键字
  if (raw.includes("FREE") || raw.includes("免费")) return "FREE";
  return raw;
}

function getTierSortRank(tierKey: string): number {
  return TIER_RANK_ORDER[tierKey] ?? 6;
}

export function isFreeTierAccount(acc: PublicAccountEnvelope): boolean {
  return resolveAccountTierKey(acc) === "FREE";
}

export function isHealthyCandidateAccount(acc: PublicAccountEnvelope): boolean {
  return (
    acc.projection.canSwitch &&
    acc.projection.eligibleForAuto &&
    acc.projection.health !== "abnormal"
  );
}

export function getAccountGroupId(acc: PublicAccountEnvelope): string {
  return (acc.groupId || acc.projection.groupId || "").trim();
}

export function getAccountTags(acc: PublicAccountEnvelope): readonly string[] {
  if (acc.tags && acc.tags.length > 0) return acc.tags;
  return acc.projection.tags ?? [];
}

export function toggleStringFilter(list: readonly string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

export function quotaChipToneColor(tone?: QuotaChip["tone"]): { bg: string; fg: string; border: string } {
  switch (tone) {
    case "danger":
      return {
        bg: "rgba(239, 68, 68, 0.10)",
        fg: "var(--motehalo-danger, #EF4444)",
        border: "rgba(239, 68, 68, 0.25)",
      };
    case "warning":
      return {
        bg: "rgba(245, 158, 11, 0.12)",
        fg: "var(--motehalo-warning, #D97706)",
        border: "rgba(245, 158, 11, 0.28)",
      };
    case "success":
      return {
        bg: "rgba(16, 185, 129, 0.10)",
        fg: "var(--motehalo-success, #10B981)",
        border: "rgba(16, 185, 129, 0.25)",
      };
    case "accent":
      return {
        bg: "var(--motehalo-accent-soft)",
        fg: "var(--motehalo-accent)",
        border: "var(--motehalo-accent)",
      };
    default:
      return {
        bg: "var(--motehalo-surface-subtle)",
        fg: "var(--motehalo-text-secondary)",
        border: "var(--motehalo-border)",
      };
  }
}

/** 构造候选池弹窗打开时的初始勾选列表（非 selected 模式下自动排除 FREE 账号） */
export function buildInitialDraftSelection(
  accounts: readonly PublicAccountEnvelope[],
  scopeMode: "all" | "group" | "selected",
  candidateGroupId: string,
  selectedAccountIds: readonly string[],
): string[] {
  const switchableSet = new Set(accounts.filter((a) => a.projection.canSwitch).map((a) => a.id));
  if (scopeMode === "selected") {
    return selectedAccountIds.filter((id) => switchableSet.has(id));
  }
  const cleanGroupId = candidateGroupId.trim();
  if (scopeMode === "group" && cleanGroupId) {
    return accounts
      .filter(
        (a) =>
          a.projection.canSwitch &&
          getAccountGroupId(a) === cleanGroupId &&
          !isFreeTierAccount(a),
      )
      .map((a) => a.id);
  }
  return accounts
    .filter((a) => isHealthyCandidateAccount(a) && !isFreeTierAccount(a))
    .map((a) => a.id);
}

/** 按 ULTRA -> PRO -> FREE 档位优先排序，同档位内再按值守/接力顺位/健康度/余量排序 */
export function sortCandidateAccounts(
  accounts: readonly PublicAccountEnvelope[],
  activeAccountId: string | undefined,
  rankIndexById: ReadonlyMap<string, { idx: number; item: AutoSwitchCandidateView }>,
): PublicAccountEnvelope[] {
  const list = [...accounts];
  list.sort((a, b) => {
    const aTierRank = getTierSortRank(resolveAccountTierKey(a));
    const bTierRank = getTierSortRank(resolveAccountTierKey(b));
    if (aTierRank !== bTierRank) return aTierRank - bTierRank;

    const aActive = a.id === activeAccountId ? 0 : 1;
    const bActive = b.id === activeAccountId ? 0 : 1;
    if (aActive !== bActive) return aActive - bActive;

    const aRank = rankIndexById.get(a.id)?.idx;
    const bRank = rankIndexById.get(b.id)?.idx;
    if (aRank !== undefined && bRank !== undefined) return aRank - bRank;
    if (aRank !== undefined) return -1;
    if (bRank !== undefined) return 1;

    const aHealthy = isHealthyCandidateAccount(a) ? 0 : 1;
    const bHealthy = isHealthyCandidateAccount(b) ? 0 : 1;
    if (aHealthy !== bHealthy) return aHealthy - bHealthy;

    if (a.projection.score !== b.projection.score) return b.projection.score - a.projection.score;
    return a.priority - b.priority;
  });
  return list;
}

export interface CandidateCounts {
  readonly total: number;
  readonly healthy: number;
  readonly switchable: number;
  readonly skipped: number;
  readonly tierCounts: Readonly<Record<string, number>>;
  readonly groupCounts: Readonly<Record<string, number>>;
  readonly tagCounts: Readonly<Record<string, number>>;
}

export function computeCandidateCounts(
  accounts: readonly PublicAccountEnvelope[],
  skippedById: ReadonlyMap<string, AutoSwitchSkippedAccount>,
): CandidateCounts {
  let healthy = 0;
  let switchable = 0;
  let skipped = 0;
  const tierCounts: Record<string, number> = {};
  const groupCounts: Record<string, number> = {};
  const tagCounts: Record<string, number> = {};
  for (const a of accounts) {
    if (a.projection.canSwitch) switchable++;
    const healthyAcc = isHealthyCandidateAccount(a);
    if (healthyAcc) healthy++;
    if (!healthyAcc || skippedById.has(a.id)) skipped++;

    const tk = resolveAccountTierKey(a);
    tierCounts[tk] = (tierCounts[tk] ?? 0) + 1;

    const gk = getAccountGroupId(a) || "__ungrouped__";
    groupCounts[gk] = (groupCounts[gk] ?? 0) + 1;

    for (const tg of getAccountTags(a)) {
      const clean = tg.trim();
      if (!clean) continue;
      const lower = clean.toLowerCase();
      tagCounts[lower] = (tagCounts[lower] ?? 0) + 1;
    }
  }
  return { total: accounts.length, healthy, switchable, skipped, tierCounts, groupCounts, tagCounts };
}

export function buildTierFilterOptions(
  tierFilterOptions: readonly { readonly value: string; readonly label: string }[] | undefined,
  tierCounts: Readonly<Record<string, number>>,
  selectedTiers: readonly string[],
): readonly { readonly value: string; readonly label: string; readonly count: number }[] {
  const labelByKey = new Map<string, string>();
  for (const opt of tierFilterOptions ?? []) {
    labelByKey.set(opt.value.toUpperCase(), opt.label);
  }
  const keys = new Set<string>(Object.keys(tierCounts));
  for (const opt of tierFilterOptions ?? []) {
    keys.add(opt.value.toUpperCase());
  }
  for (const selected of selectedTiers) {
    keys.add(selected);
  }
  return Array.from(keys)
    .filter(Boolean)
    .sort((a, b) => getTierSortRank(a) - getTierSortRank(b) || a.localeCompare(b))
    .map((value) => ({
      value,
      label: labelByKey.get(value) ?? TIER_FALLBACK_LABELS[value] ?? value,
      count: tierCounts[value] ?? 0,
    }));
}

export function buildGroupFilterOptions(
  groups: readonly AccountGroup[],
  groupCounts: Readonly<Record<string, number>>,
): readonly { readonly id: string; readonly name: string; readonly count: number }[] {
  const out: { readonly id: string; readonly name: string; readonly count: number }[] = [];
  const seen = new Set<string>();
  const sortedGroups = [...groups].sort((a, b) => a.order - b.order || a.createdAt - b.createdAt);
  for (const g of sortedGroups) {
    const id = g.id.trim();
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push({ id, name: g.name, count: groupCounts[id] ?? 0 });
  }
  for (const gid of Object.keys(groupCounts)) {
    if (gid === "__ungrouped__" || seen.has(gid)) continue;
    seen.add(gid);
    out.push({ id: gid, name: gid, count: groupCounts[gid] ?? 0 });
  }
  return out;
}

export function buildTagFilterOptions(
  tags: readonly AccountTag[],
  accounts: readonly PublicAccountEnvelope[],
  tagCounts: Readonly<Record<string, number>>,
): readonly { readonly name: string; readonly lower: string; readonly count: number }[] {
  const ordered: { readonly name: string; readonly lower: string; readonly count: number }[] = [];
  const seen = new Set<string>();
  const sortedRegistered = [...tags].sort((a, b) => a.order - b.order || a.createdAt - b.createdAt);
  for (const t of sortedRegistered) {
    const clean = t.name.trim();
    if (!clean) continue;
    const lower = clean.toLowerCase();
    if (seen.has(lower)) continue;
    seen.add(lower);
    ordered.push({ name: clean, lower, count: tagCounts[lower] ?? 0 });
  }
  for (const a of accounts) {
    for (const tg of getAccountTags(a)) {
      const clean = tg.trim();
      if (!clean) continue;
      const lower = clean.toLowerCase();
      if (seen.has(lower)) continue;
      seen.add(lower);
      ordered.push({ name: clean, lower, count: tagCounts[lower] ?? 0 });
    }
  }
  return ordered;
}

export function filterCandidateAccounts(params: {
  readonly sortedAccounts: readonly PublicAccountEnvelope[];
  readonly searchText: string;
  readonly groupFilters: readonly string[];
  readonly tierFilters: readonly string[];
  readonly tagFilters: readonly string[];
  readonly filterTab: CandidatePickerFilterTab;
  readonly draftSet: ReadonlySet<string>;
  readonly skippedById: ReadonlyMap<string, AutoSwitchSkippedAccount>;
  readonly groupNameById: ReadonlyMap<string, string>;
}): PublicAccountEnvelope[] {
  const {
    sortedAccounts,
    searchText,
    groupFilters,
    tierFilters,
    tagFilters,
    filterTab,
    draftSet,
    skippedById,
    groupNameById,
  } = params;
  const q = searchText.trim().toLowerCase();
  const wantTagSet = new Set(tagFilters.map((t) => t.toLowerCase()));
  return sortedAccounts.filter((acc) => {
    const accGroupId = getAccountGroupId(acc);
    if (groupFilters.length > 0) {
      const matchedGroup = groupFilters.some((gf) =>
        gf === "__ungrouped__" ? accGroupId === "" : accGroupId === gf,
      );
      if (!matchedGroup) return false;
    }
    if (tierFilters.length > 0 && !tierFilters.includes(resolveAccountTierKey(acc))) {
      return false;
    }
    if (wantTagSet.size > 0) {
      const accTags = getAccountTags(acc);
      const hasTag = accTags.some((tg) => wantTagSet.has(tg.trim().toLowerCase()));
      if (!hasTag) return false;
    }
    const isHealthy = isHealthyCandidateAccount(acc);
    if (filterTab === "healthy" && !isHealthy) return false;
    if (filterTab === "selected" && !draftSet.has(acc.id)) return false;
    if (filterTab === "skipped" && isHealthy && !skippedById.has(acc.id)) return false;
    if (!q) return true;
    const gName = accGroupId ? groupNameById.get(accGroupId) ?? "" : "";
    const haystack = [
      acc.projection.title,
      acc.projection.subtitle,
      acc.identity,
      acc.displayName,
      acc.projection.planLabel,
      resolveAccountTierKey(acc),
      acc.projection.partitionLabel,
      acc.notes,
      gName,
      ...getAccountTags(acc),
      skippedById.get(acc.id)?.detail,
    ]
      .filter(Boolean)
      .join(" ")
      .toLowerCase();
    return haystack.includes(q);
  });
}
