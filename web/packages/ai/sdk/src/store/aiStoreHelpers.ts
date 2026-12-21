import type { GlobalAISettings, PlatformSnapshot } from "../types";
import type { AIStoreState } from "./aiStoreTypes";

export type AISetState = (
  partial: Partial<AIStoreState> | ((state: AIStoreState) => Partial<AIStoreState>),
) => void;
export type AIGetState = () => AIStoreState;

export function setAccountBusy(set: AISetState, accountId: string, busy: boolean): void {
  set((s) => {
    const next = { ...s.busyAccountIds };
    if (busy) next[accountId] = true;
    else delete next[accountId];
    return { busyAccountIds: next };
  });
}

export function applyPlatformSnapshot(set: AISetState, snap: PlatformSnapshot): PlatformSnapshot {
  const key = snap.platform.toLowerCase();
  set((s) => {
    const cur = s.platforms[key];
    if (cur && cur.revision > snap.revision) return {};
    return {
      platforms: { ...s.platforms, [key]: snap },
      platformErrors: { ...s.platformErrors, [key]: null },
      lastError: null,
    };
  });
  return snap;
}

export function applyGlobalSettingsToState(set: AISetState, saved: GlobalAISettings): void {
  set((state) => ({
    overview: state.overview && { ...state.overview, globalSettings: saved },
    platforms: Object.fromEntries(
      Object.entries(state.platforms).map(([key, snapshot]) => [key, { ...snapshot, globalSettings: saved }]),
    ),
  }));
}
