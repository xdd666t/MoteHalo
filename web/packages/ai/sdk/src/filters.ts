import { t } from "@motehalo/core-i18n";
import type { AccountHealth, AccountProjection, PublicAccountEnvelope } from "./types";

export type AISortBy =
  | "manual"
  | "priority"
  | "quota_desc"
  | "score_desc"
  | "quota_asc"
  | "score_asc"
  | "reset_asc"
  | "recent"
  | "alpha"
  | "title";

export interface AIConfigPreset {
  readonly id: string;
  readonly name: string;
  readonly groupFilters: readonly string[];
  readonly tierFilters: readonly string[];
  readonly healthFilters: readonly AccountHealth[];
  readonly tagFilters: readonly string[];
  readonly excludeTagFilters?: readonly string[];
  readonly partitionKey?: string;
  readonly sortBy: AISortBy;
  readonly currentFirst?: boolean;
}

export interface AccountTabFilterState {
  readonly query: string;
  readonly groupId: string; // "" = all, "__ungrouped__" = ungrouped (legacy single-select compat)
  readonly groupFilters: readonly string[]; // multi-select groups ("__ungrouped__" or group id)
  readonly partitionKey: string; // "" = all, else Descriptor.partitions[i].key
  readonly tierFilters: readonly string[];
  readonly healthFilters: readonly AccountHealth[];
  readonly tagFilters: readonly string[];
  readonly excludeTagFilters: readonly string[];
  readonly checkinFilter: "all" | "checked" | "unchecked";
  readonly sortBy: AISortBy;
  readonly presets: readonly AIConfigPreset[];
  readonly activePresetId: string;
}

export const DefaultAccountTabFilterState: AccountTabFilterState = {
  query: "",
  groupId: "",
  groupFilters: [],
  partitionKey: "",
  tierFilters: [],
  healthFilters: [],
  tagFilters: [],
  excludeTagFilters: [],
  checkinFilter: "all",
  sortBy: "manual",
  presets: [],
  activePresetId: "",
};

export function normalizeSortBy(raw: unknown): AISortBy {
  switch (String(raw ?? "").trim()) {
    case "score_desc":
    case "quota_desc":
      return "quota_desc";
    case "score_asc":
    case "quota_asc":
      return "quota_asc";
    case "reset_asc":
      return "reset_asc";
    case "recent":
      return "recent";
    case "title":
    case "alpha":
      return "alpha";
    default:
      return "manual";
  }
}

export function tabFilterTraceKey(platform: string): string {
  return `ai.tab_filter_${platform.trim().toLowerCase()}`;
}

export function subTabTraceKey(platform: string): string {
  return `ai.sub_tab_${platform.trim().toLowerCase()}`;
}

export function refreshStrategyTabTraceKey(platform: string): string {
  return `ai.refresh_strategy_tab_${platform.trim().toLowerCase()}`;
}

export function viewModeTraceKey(platform: string): string {
  return `ai.view_mode_${platform.trim().toLowerCase()}`;
}

export function currentFirstTraceKey(platform: string): string {
  return `ai.current_first_${platform.trim().toLowerCase()}`;
}

export function launchDialogModeTraceKey(platform: string): string {
  return `ai.launch_dialog_mode_${platform.trim().toLowerCase()}`;
}

export function launchDialogWorkdirTraceKey(platform: string): string {
  return `ai.launch_dialog_workdir_${platform.trim().toLowerCase()}`;
}

export function automationShowHistoryTraceKey(platform: string): string {
  return `ai.automation_show_history_${platform.trim().toLowerCase()}`;
}

export function automationAdvancedOpenTraceKey(platform: string): string {
  return `ai.automation_advanced_open_${platform.trim().toLowerCase()}`;
}

export function normalizeTierKey(raw: string): string {
  const u = raw.trim().toUpperCase();
  if (!u) return "FREE";
  if (u.includes("API")) return "API_KEY";
  if ((u.includes("ULTRA") && u.includes("LITE")) || u.includes("5X")) return "ULTRA_LITE";
  // @i18n-ignore: 匹配上游中文套餐关键字
  if (u.includes("ULTRA") || u.includes("FLAGSHIP") || u.includes("旗舰")) return "ULTRA";
  // @i18n-ignore: 匹配上游中文套餐关键字
  if (u.includes("ENTERPRISE") || u.includes("TEAM") || u.includes("BUSINESS") || u.includes("POWER") || u.includes("企业")) {
    return "ENTERPRISE";
  }
  // @i18n-ignore: 匹配上游中文套餐关键字
  if (u.includes("PRO") || u.includes("PLUS") || u.includes("专业")) return "PRO";
  // @i18n-ignore: 匹配上游中文套餐关键字
  if (u.includes("TRIAL") || u.includes("试用")) return "TRIAL";
  // @i18n-ignore: 匹配上游中文套餐关键字
  if (u.includes("FREE") || u.includes("免费")) return "FREE";
  return u;
}

export function normalizeHealthFilters(raw: readonly unknown[]): AccountHealth[] {
  const out: AccountHealth[] = [];
  for (const v of raw) {
    const h = String(v);
    // 已落盘的旧筛选值（待处理 reauth）向前迁移为异常；低额/临期已不再是状态，直接丢弃。
    const next: AccountHealth | null = h === "healthy" ? "healthy" : h === "abnormal" || h === "reauth" ? "abnormal" : null;
    if (next && !out.includes(next)) out.push(next);
  }
  return out;
}

function normalizeTagList(raw: unknown): string[] {
  if (!Array.isArray(raw)) return [];
  const out: string[] = [];
  const seen = new Set<string>();
  for (const v of raw) {
    const clean = String(v ?? "").trim();
    const low = clean.toLowerCase();
    if (!low || seen.has(low)) continue;
    seen.add(low);
    out.push(clean);
  }
  return out;
}

function reconcileTagLists(
  includeRaw: unknown,
  excludeRaw: unknown,
): { readonly tagFilters: string[]; readonly excludeTagFilters: string[] } {
  const excludeTagFilters = normalizeTagList(excludeRaw);
  const excludeSet = new Set(excludeTagFilters.map((t) => t.toLowerCase()));
  const tagFilters = normalizeTagList(includeRaw).filter((t) => !excludeSet.has(t.toLowerCase()));
  return { tagFilters, excludeTagFilters };
}

export function toggleIncludeTagFilter(
  state: Pick<AccountTabFilterState, "tagFilters" | "excludeTagFilters">,
  tag: string,
): Pick<AccountTabFilterState, "tagFilters" | "excludeTagFilters"> {
  const clean = tag.trim();
  const low = clean.toLowerCase();
  if (!low) return { tagFilters: [...state.tagFilters], excludeTagFilters: [...state.excludeTagFilters] };
  const existsInInclude = state.tagFilters.some((t) => t.trim().toLowerCase() === low);
  const nextExclude = state.excludeTagFilters.filter((t) => t.trim().toLowerCase() !== low);
  const nextInclude = existsInInclude
    ? state.tagFilters.filter((t) => t.trim().toLowerCase() !== low)
    : [...state.tagFilters, clean];
  return { tagFilters: nextInclude, excludeTagFilters: nextExclude };
}

export function toggleExcludeTagFilter(
  state: Pick<AccountTabFilterState, "tagFilters" | "excludeTagFilters">,
  tag: string,
): Pick<AccountTabFilterState, "tagFilters" | "excludeTagFilters"> {
  const clean = tag.trim();
  const low = clean.toLowerCase();
  if (!low) return { tagFilters: [...state.tagFilters], excludeTagFilters: [...state.excludeTagFilters] };
  const existsInExclude = state.excludeTagFilters.some((t) => t.trim().toLowerCase() === low);
  const nextInclude = state.tagFilters.filter((t) => t.trim().toLowerCase() !== low);
  const nextExclude = existsInExclude
    ? state.excludeTagFilters.filter((t) => t.trim().toLowerCase() !== low)
    : [...state.excludeTagFilters, clean];
  return { tagFilters: nextInclude, excludeTagFilters: nextExclude };
}

export function parseAccountTabFilter(raw: string | null | undefined): AccountTabFilterState {
  if (!raw || !raw.trim()) return DefaultAccountTabFilterState;
  try {
    const obj = JSON.parse(raw) as Partial<AccountTabFilterState & { searchQuery?: string }>;
    if (!obj || typeof obj !== "object") return DefaultAccountTabFilterState;
    const legacyGroupId = typeof obj.groupId === "string" ? obj.groupId : "";
    const parsedGroupFilters = Array.isArray(obj.groupFilters)
      ? obj.groupFilters.map(String).filter(Boolean)
      : legacyGroupId
        ? [legacyGroupId]
        : [];
    const parsedPresets: AIConfigPreset[] = Array.isArray(obj.presets)
      ? obj.presets
          .filter((p): p is AIConfigPreset => Boolean(p && typeof p === "object" && typeof p.id === "string" && typeof p.name === "string"))
          .map((p) => {
            const reconciledPreset = reconcileTagLists(p.tagFilters, p.excludeTagFilters);
            return {
              id: p.id,
              name: p.name,
              groupFilters: Array.isArray(p.groupFilters) ? p.groupFilters.map(String) : [],
              tierFilters: Array.isArray(p.tierFilters) ? p.tierFilters.map(String) : [],
              healthFilters: Array.isArray(p.healthFilters) ? normalizeHealthFilters(p.healthFilters) : [],
              tagFilters: reconciledPreset.tagFilters,
              excludeTagFilters: reconciledPreset.excludeTagFilters,
              partitionKey: typeof p.partitionKey === "string" ? p.partitionKey : "",
              sortBy: normalizeSortBy(p.sortBy),
              currentFirst: typeof p.currentFirst === "boolean" ? p.currentFirst : undefined,
            };
          })
      : [];
    const reconciled = reconcileTagLists(obj.tagFilters, obj.excludeTagFilters);
    return {
      query: typeof obj.query === "string" ? obj.query : typeof obj.searchQuery === "string" ? obj.searchQuery : "",
      groupId: legacyGroupId,
      groupFilters: parsedGroupFilters,
      partitionKey: typeof obj.partitionKey === "string" ? obj.partitionKey : "",
      tierFilters: Array.isArray(obj.tierFilters) ? obj.tierFilters.map(String) : [],
      healthFilters: Array.isArray(obj.healthFilters) ? normalizeHealthFilters(obj.healthFilters) : [],
      tagFilters: reconciled.tagFilters,
      excludeTagFilters: reconciled.excludeTagFilters,
      checkinFilter:
        obj.checkinFilter === "checked" || obj.checkinFilter === "unchecked"
          ? obj.checkinFilter
          : "all",
      sortBy: normalizeSortBy(obj.sortBy),
      presets: parsedPresets,
      activePresetId: typeof obj.activePresetId === "string" ? obj.activePresetId : "",
    };
  } catch {
    return DefaultAccountTabFilterState;
  }
}

export function serializeAccountTabFilter(state: AccountTabFilterState): string {
  const isDefaultSort = state.sortBy === "manual" || state.sortBy === "priority";
  if (!hasActiveAccountFilter(state) && isDefaultSort && state.presets.length === 0 && !state.activePresetId) {
    return "";
  }
  return JSON.stringify(state);
}

export function effectiveGroupFilters(state: AccountTabFilterState): readonly string[] {
  if (state.groupFilters.length > 0) return state.groupFilters;
  return state.groupId ? [state.groupId] : [];
}

export function hasActiveAccountFilter(state: AccountTabFilterState): boolean {
  return (
    state.query.trim() !== "" ||
    effectiveGroupFilters(state).length > 0 ||
    state.partitionKey !== "" ||
    state.tierFilters.length > 0 ||
    state.healthFilters.length > 0 ||
    state.tagFilters.length > 0 ||
    (state.excludeTagFilters?.length ?? 0) > 0 ||
    state.checkinFilter !== "all"
  );
}

export function countActiveAccountFilters(state: AccountTabFilterState): number {
  let n = 0;
  n += effectiveGroupFilters(state).length;
  if (state.partitionKey) n += 1;
  n += state.tierFilters.length;
  n += state.healthFilters.length;
  n += state.tagFilters.length;
  n += state.excludeTagFilters?.length ?? 0;
  if (state.checkinFilter !== "all") n += 1;
  return n;
}

export function isPresetDirty(
  state: AccountTabFilterState,
  currentFirst: boolean,
): boolean {
  if (!state.activePresetId) return false;
  const preset = state.presets.find((p) => p.id === state.activePresetId);
  if (!preset) return false;
  const sameSet = (a: readonly string[], b: readonly string[]) => {
    if (a.length !== b.length) return false;
    const s = new Set(a);
    return b.every((x) => s.has(x));
  };
  return (
    !sameSet(effectiveGroupFilters(state), preset.groupFilters) ||
    !sameSet(state.tierFilters, preset.tierFilters) ||
    !sameSet(state.healthFilters, preset.healthFilters) ||
    !sameSet(state.tagFilters, preset.tagFilters) ||
    !sameSet(state.excludeTagFilters ?? [], preset.excludeTagFilters ?? []) ||
    normalizeSortBy(state.sortBy) !== normalizeSortBy(preset.sortBy) ||
    (preset.partitionKey ?? "") !== state.partitionKey ||
    (preset.currentFirst !== undefined && preset.currentFirst !== currentFirst)
  );
}

function matchesProjection(
  proj: AccountProjection,
  filter: AccountTabFilterState,
  meta?: { readonly groupId?: string; readonly tags?: readonly string[] },
): boolean {
  const q = filter.query.trim().toLowerCase();
  if (q && !proj.searchHaystack.toLowerCase().includes(q) && !proj.title.toLowerCase().includes(q)) {
    return false;
  }
  if (filter.partitionKey) {
    const pk = (proj.partitionKey ?? "").toLowerCase();
    if (filter.partitionKey === "cn") {
      if (pk !== "cn" && !pk.endsWith("_cn")) return false;
    } else if (filter.partitionKey === "global") {
      if (pk === "cn" || pk.endsWith("_cn")) return false;
    } else if (proj.partitionKey !== filter.partitionKey) {
      return false;
    }
  }
  if (filter.tierFilters.length > 0) {
    const projTier = proj.tierKey.trim().toUpperCase();
    const projCanon = normalizeTierKey(projTier);
    if (!filter.tierFilters.some((tf) => {
      const normTf = tf.trim().toUpperCase();
      return normTf === projTier || normTf === projCanon;
    })) {
      return false;
    }
  }
  if (filter.healthFilters.length > 0) {
    if (!filter.healthFilters.includes(proj.health)) return false;
  }
  if (filter.checkinFilter === "checked" && !proj.checkedInToday) {
    return false;
  }
  if (filter.checkinFilter === "unchecked" && (!proj.canCheckin || proj.checkedInToday)) {
    return false;
  }
  const grpId = meta ? meta.groupId : proj.groupId;
  const tags = meta ? meta.tags : proj.tags;
  const groupFilters = effectiveGroupFilters(filter);
  if (groupFilters.length > 0) {
    const matched = groupFilters.some((gf) =>
      gf === "__ungrouped__" ? !grpId : grpId === gf,
    );
    if (!matched) return false;
  }
  const excludeTags = filter.excludeTagFilters ?? [];
  if (filter.tagFilters.length > 0 || excludeTags.length > 0) {
    const tagSet = new Set((tags ?? []).map((t) => t.trim().toLowerCase()).filter(Boolean));
    if (excludeTags.some((excl) => tagSet.has(excl.trim().toLowerCase()))) {
      return false;
    }
    if (
      filter.tagFilters.length > 0 &&
      !filter.tagFilters.some((want) => tagSet.has(want.trim().toLowerCase()))
    ) {
      return false;
    }
  }
  return true;
}

export function resolveEffectiveProjection(
  proj: AccountProjection,
  nowMs: number,
): AccountProjection {
  if (proj.health === "abnormal" || nowMs <= 0) {
    return proj;
  }
  const chips = proj.quotaChips;
  if (chips && chips.length > 0) {
    let anyExpired = false;
    let minPct = 100;
    let hasNumeric = false;
    let nextReset = 0;
    for (const c of chips) {
      if (c.percentage < 0) continue;
      hasNumeric = true;
      const expired =
        Boolean(c.resetAtMs && c.resetAtMs > 0 && nowMs >= c.resetAtMs) &&
        !c.live?.anchorFromReset;
      const pct = expired ? 100 : c.percentage;
      if (expired) anyExpired = true;
      if (pct < minPct) minPct = pct;
      if (c.resetAtMs && c.resetAtMs > nowMs && (nextReset === 0 || c.resetAtMs < nextReset)) {
        nextReset = c.resetAtMs;
      }
    }
    if (!anyExpired || !hasNumeric) return proj;
    return {
      ...proj,
      score: Math.max(proj.score, minPct),
      remainingPct: minPct,
      resetAtMs: nextReset,
    };
  }
  if (proj.resetAtMs && proj.resetAtMs > 0 && nowMs >= proj.resetAtMs) {
    return {
      ...proj,
      score: Math.max(proj.score, 100),
      remainingPct: 100,
      resetAtMs: 0,
    };
  }
  return proj;
}

export function filterAccountProjections(
  list: readonly AccountProjection[],
  filter: AccountTabFilterState,
  opts?: {
    readonly activeAccountId?: string;
    readonly currentFirst?: boolean;
    readonly nowMs?: number;
  },
): AccountProjection[] {
  const nowMs = opts?.nowMs ?? Date.now();
  const effective = new Map<string, AccountProjection>();
  for (const p of list) {
    effective.set(p.id, resolveEffectiveProjection(p, nowMs));
  }
  const out = list
    .map((p) => effective.get(p.id) ?? p)
    .filter((p) => matchesProjection(p, filter));
  const sortKey = normalizeSortBy(filter.sortBy);
  const sorted = [...out].sort((a, b) => {
    if (opts?.currentFirst && opts.activeAccountId) {
      const aAct = a.id === opts.activeAccountId ? 1 : 0;
      const bAct = b.id === opts.activeAccountId ? 1 : 0;
      if (aAct !== bAct) return bAct - aAct;
    }
    if (sortKey === "quota_desc") return b.score - a.score;
    if (sortKey === "quota_asc") return a.score - b.score;
    if (sortKey === "reset_asc") {
      const aR = a.resetAtMs && a.resetAtMs > 0 ? a.resetAtMs : Number.MAX_SAFE_INTEGER;
      const bR = b.resetAtMs && b.resetAtMs > 0 ? b.resetAtMs : Number.MAX_SAFE_INTEGER;
      return aR - bR;
    }
    if (sortKey === "recent") return (b.lastUsedAt || 0) - (a.lastUsedAt || 0);
    if (sortKey === "alpha") {
      const ai = a.title.toLowerCase();
      const bi = b.title.toLowerCase();
      return ai < bi ? -1 : ai > bi ? 1 : 0;
    }
    return 0;
  });
  return sorted;
}

export function filterAccountEnvelopes<TPayload, TQuota>(
  list: readonly PublicAccountEnvelope<TPayload, TQuota>[],
  filter: AccountTabFilterState,
  opts?: {
    readonly activeAccountId?: string;
    readonly currentFirst?: boolean;
    readonly nowMs?: number;
  },
): PublicAccountEnvelope<TPayload, TQuota>[] {
  const nowMs = opts?.nowMs ?? Date.now();
  const effective = new Map<string, AccountProjection>();
  for (const acc of list) {
    effective.set(acc.id, resolveEffectiveProjection(acc.projection, nowMs));
  }
  const out = list.filter((acc) =>
    matchesProjection(effective.get(acc.id) ?? acc.projection, filter, {
      groupId: acc.groupId,
      tags: acc.tags,
    }),
  );
  const sortKey = normalizeSortBy(filter.sortBy);
  return [...out].sort((a, b) => {
    if (opts?.currentFirst && opts.activeAccountId) {
      const aAct = a.id === opts.activeAccountId ? 1 : 0;
      const bAct = b.id === opts.activeAccountId ? 1 : 0;
      if (aAct !== bAct) return bAct - aAct;
    }
    const ea = effective.get(a.id) ?? a.projection;
    const eb = effective.get(b.id) ?? b.projection;
    switch (sortKey) {
      case "quota_desc":
        return eb.score - ea.score;
      case "quota_asc":
        return ea.score - eb.score;
      case "reset_asc": {
        const aR = ea.resetAtMs && ea.resetAtMs > 0 ? ea.resetAtMs : Number.MAX_SAFE_INTEGER;
        const bR = eb.resetAtMs && eb.resetAtMs > 0 ? eb.resetAtMs : Number.MAX_SAFE_INTEGER;
        return aR - bR;
      }
      case "recent":
        return (b.lastUsedAt || 0) - (a.lastUsedAt || 0);
      case "alpha": {
        const ai = a.projection.title.toLowerCase();
        const bi = b.projection.title.toLowerCase();
        return ai < bi ? -1 : ai > bi ? 1 : 0;
      }
      default:
        return a.priority - b.priority;
    }
  });
}

export function applyConfigPresetSelection(
  cur: AccountTabFilterState,
  presetId: string,
  curCurrentFirst: boolean,
): { readonly nextFilter: AccountTabFilterState; readonly nextCurrentFirst: boolean } {
  if (!presetId) {
    return {
      nextFilter: {
        ...DefaultAccountTabFilterState,
        query: cur.query,
        presets: cur.presets,
        activePresetId: "",
      },
      nextCurrentFirst: curCurrentFirst,
    };
  }
  const preset = cur.presets.find((p) => p.id === presetId);
  if (!preset) {
    return { nextFilter: cur, nextCurrentFirst: curCurrentFirst };
  }
  return {
    nextFilter: {
      ...cur,
      groupId: "",
      groupFilters: [...preset.groupFilters],
      tierFilters: [...preset.tierFilters],
      healthFilters: [...preset.healthFilters],
      tagFilters: [...preset.tagFilters],
      excludeTagFilters: [...(preset.excludeTagFilters ?? [])],
      partitionKey: preset.partitionKey ?? "",
      sortBy: normalizeSortBy(preset.sortBy),
      activePresetId: preset.id,
    },
    nextCurrentFirst: preset.currentFirst ?? curCurrentFirst,
  };
}

export function buildSavedConfigPreset(
  cur: AccountTabFilterState,
  currentFirst: boolean,
  name: string,
  overwriteId?: string,
): AccountTabFilterState {
  const id = overwriteId || `preset_${Date.now().toString(36)}`;
  const entry: AIConfigPreset = {
    id,
    name: name.trim() || t("aiSdk:filters.untitledPreset"),
    groupFilters: [...effectiveGroupFilters(cur)],
    tierFilters: [...cur.tierFilters],
    healthFilters: [...cur.healthFilters],
    tagFilters: [...cur.tagFilters],
    excludeTagFilters: [...(cur.excludeTagFilters ?? [])],
    partitionKey: cur.partitionKey,
    sortBy: normalizeSortBy(cur.sortBy),
    currentFirst,
  };
  const exists = cur.presets.some((p) => p.id === id);
  const nextPresets = exists
    ? cur.presets.map((p) => (p.id === id ? entry : p))
    : [...cur.presets, entry];
  return {
    ...cur,
    presets: nextPresets,
    activePresetId: id,
  };
}

export function buildDeletedConfigPreset(
  cur: AccountTabFilterState,
  presetId: string,
): AccountTabFilterState {
  return {
    ...cur,
    presets: cur.presets.filter((p) => p.id !== presetId),
    activePresetId: cur.activePresetId === presetId ? "" : cur.activePresetId,
  };
}
