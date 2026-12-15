import {
  currentFirstTraceKey,
  parseAccountTabFilter,
  subTabTraceKey,
  tabFilterTraceKey,
  viewModeTraceKey,
} from "../filters";
import { getAllAIPlatformPlugins } from "../pluginRegistry";
import type { AIStoreApi, AIViewMode, PlatformSubTab } from "./aiStore";

export const AI_VIEW_MODE_TRACE_PREFIX = "ai.view_mode_";
export const AI_CURRENT_FIRST_TRACE_PREFIX = "ai.current_first_";
export const AI_TAB_FILTER_TRACE_PREFIX = "ai.tab_filter_";
export const AI_SUB_TAB_TRACE_PREFIX = "ai.sub_tab_";

export interface AITraceLike {
  get(key: never): string;
  set(key: never, value: string): void;
  subscribe?(listener: () => void): () => void;
}

export function parseAIViewMode(raw: string | null | undefined): AIViewMode {
  switch ((raw ?? "").trim().toLowerCase()) {
    case "compact":
      return "compact";
    case "list":
      return "list";
    default:
      return "grid";
  }
}

export function parseAICurrentFirst(raw: string | null | undefined): boolean {
  const clean = (raw ?? "").trim().toLowerCase();
  if (clean === "false" || clean === "0") return false;
  return true;
}

export function parsePlatformSubTab(raw: string | null | undefined): PlatformSubTab {
  switch ((raw ?? "").trim().toLowerCase()) {
    case "instances":
      return "instances";
    case "automation":
      return "automation";
    case "wakeup":
      return "wakeup";
    default:
      return "accounts";
  }
}

export function persistPlatformSubTab(
  traceManager: AITraceLike,
  platform: string,
  tab: PlatformSubTab,
): void {
  const clean = platform.trim().toLowerCase();
  if (!clean) return;
  traceManager.set(subTabTraceKey(clean) as never, tab);
}

export function persistAIViewMode(
  traceManager: AITraceLike,
  platform: string,
  mode: AIViewMode,
): void {
  const clean = platform.trim().toLowerCase();
  if (!clean) return;
  traceManager.set(viewModeTraceKey(clean) as never, mode);
}

export function persistAICurrentFirst(
  traceManager: AITraceLike,
  platform: string,
  enabled: boolean,
): void {
  const clean = platform.trim().toLowerCase();
  if (!clean) return;
  traceManager.set(currentFirstTraceKey(clean) as never, enabled ? "true" : "false");
}

/**
 * 从 OperationTraceManager 批量水合各平台独立的视图模式、当前账号置顶、筛选状态与子标签。
 */
export function hydrateAITraceState(
  storeApi: AIStoreApi,
  traceManager: AITraceLike,
  extraPlatformIds?: readonly string[],
): void {
  const st = storeApi.getState();
  const ids = new Set<string>();
  for (const plug of getAllAIPlatformPlugins()) {
    ids.add(plug.id.trim().toLowerCase());
  }
  for (const desc of st.overview?.catalog ?? []) {
    ids.add(desc.id.trim().toLowerCase());
  }
  for (const pid of extraPlatformIds ?? []) {
    const clean = pid.trim().toLowerCase();
    if (clean) ids.add(clean);
  }

  for (const pid of ids) {
    const rawView = traceManager.get(viewModeTraceKey(pid) as never);
    if (rawView) {
      const nextView = parseAIViewMode(rawView);
      if ((storeApi.getState().viewModes[pid] ?? "grid") !== nextView) {
        storeApi.getState().setViewMode(pid, nextView);
      }
    }
    const rawCurrentFirst = traceManager.get(currentFirstTraceKey(pid) as never);
    if (rawCurrentFirst) {
      const nextCF = parseAICurrentFirst(rawCurrentFirst);
      if ((storeApi.getState().currentFirstByPlatform[pid] ?? true) !== nextCF) {
        storeApi.getState().setCurrentFirst(pid, nextCF);
      }
    }
    const rawFilter = traceManager.get(tabFilterTraceKey(pid) as never);
    if (rawFilter) {
      const parsed = parseAccountTabFilter(rawFilter);
      const cur = storeApi.getState().tabFilters[pid];
      if (!cur || JSON.stringify(cur) !== JSON.stringify(parsed)) {
        storeApi.getState().setTabFilter(pid, parsed);
      }
    }
    const rawSubTab = traceManager.get(subTabTraceKey(pid) as never);
    if (rawSubTab) {
      const nextSub = parsePlatformSubTab(rawSubTab);
      if (storeApi.getState().platformSubTabs[pid] !== nextSub) {
        storeApi.getState().setPlatformSubTab(pid, nextSub);
      }
    }
  }
}

/**
 * 同步跨窗口增量更新或覆盖恢复后的完整快照。
 */
export function applyAITraceUpdates(
  storeApi: AIStoreApi,
  updates: Readonly<Record<string, string>>,
  options?: { readonly replace?: boolean },
): void {
  if (!updates || typeof updates !== "object") return;
  const values: Record<string, string> = {};
  if (options?.replace) {
    const state = storeApi.getState();
    for (const platform of Object.keys(state.viewModes)) {
      values[viewModeTraceKey(platform)] = "";
    }
    for (const platform of Object.keys(state.currentFirstByPlatform)) {
      values[currentFirstTraceKey(platform)] = "";
    }
    for (const platform of Object.keys(state.tabFilters)) {
      values[tabFilterTraceKey(platform)] = "";
    }
    for (const platform of Object.keys(state.platformSubTabs)) {
      values[subTabTraceKey(platform)] = "";
    }
  }
  for (const [key, val] of Object.entries(Object.assign(values, updates))) {
    if (typeof val !== "string") continue;
    if (key.startsWith(AI_VIEW_MODE_TRACE_PREFIX)) {
      const pid = key.slice(AI_VIEW_MODE_TRACE_PREFIX.length).trim().toLowerCase();
      if (pid) {
        const next = parseAIViewMode(val);
        if ((storeApi.getState().viewModes[pid] ?? "grid") !== next) {
          storeApi.getState().setViewMode(pid, next);
        }
      }
    } else if (key.startsWith(AI_CURRENT_FIRST_TRACE_PREFIX)) {
      const pid = key.slice(AI_CURRENT_FIRST_TRACE_PREFIX.length).trim().toLowerCase();
      if (pid) {
        const next = parseAICurrentFirst(val);
        if ((storeApi.getState().currentFirstByPlatform[pid] ?? true) !== next) {
          storeApi.getState().setCurrentFirst(pid, next);
        }
      }
    } else if (key.startsWith(AI_TAB_FILTER_TRACE_PREFIX)) {
      const pid = key.slice(AI_TAB_FILTER_TRACE_PREFIX.length).trim().toLowerCase();
      if (pid) {
        const parsed = parseAccountTabFilter(val);
        const cur = storeApi.getState().tabFilters[pid];
        if (!cur || JSON.stringify(cur) !== JSON.stringify(parsed)) {
          storeApi.getState().setTabFilter(pid, parsed);
        }
      }
    } else if (key.startsWith(AI_SUB_TAB_TRACE_PREFIX)) {
      const pid = key.slice(AI_SUB_TAB_TRACE_PREFIX.length).trim().toLowerCase();
      if (pid) {
        const nextSub = parsePlatformSubTab(val);
        if (storeApi.getState().platformSubTabs[pid] !== nextSub) {
          storeApi.getState().setPlatformSubTab(pid, nextSub);
        }
      }
    }
  }
}
