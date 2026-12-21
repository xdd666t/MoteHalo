import { createScopedStoreContext, createStore } from "@motehalo/core-foundation";
import type { BackendClient } from "@motehalo/app-desktop-ipc";
import type { AIStoreApi, AIStoreState } from "./aiStoreTypes";
import { createAccountActionsSlice } from "./accountActionsSlice";
import { createSettingsAndUiSlice } from "./settingsAndUiSlice";
import { mergeSwitchProgressEvent } from "./switchSessionHelpers";

export type {
  AIDialogRequest,
  AIStoreApi,
  AIStoreState,
  AIViewMode,
  PlatformSubTab,
} from "./aiStoreTypes";

export function createAIStore(backend: BackendClient): AIStoreApi {
  const unsubs: Array<() => void> = [];
  let clearProgressTimer: ReturnType<typeof setTimeout> | null = null;
  let clearCheckinTimer: ReturnType<typeof setTimeout> | null = null;

  const store = createStore<AIStoreState>((set, get) => ({
    overview: null,
    platforms: {},
    loadingOverview: false,
    loadingPlatforms: {},
    platformErrors: {},
    reconciling: false,
    refreshingAll: false,
    batchBusy: false,
    importingPlatform: null,
    busyAccountIds: {},
    busySwitchKey: null,
    busyRefreshKey: null,
    busyCheckinId: null,
    progress: null,
    checkinProgress: null,
    switchSession: null,
    externalDrifts: {},
    viewModes: {},
    currentFirstByPlatform: {},
    platformSubTabs: {},
    tabFilters: {},
    selectedIds: {},
    activeDialog: null,
    lastError: null,
    ...createAccountActionsSlice(backend, set, get),
    ...createSettingsAndUiSlice(backend, set, get),
  })) as AIStoreApi;

  unsubs.push(
    backend.subscribe("ai.overview.updated", (ov) => {
      if (!ov || typeof ov !== "object") return;
      const cur = store.getState().overview;
      if (cur && cur.revision > ov.revision) return;
      store.setState({ overview: ov });
    }),
    backend.subscribe("ai.platform.updated", (snap) => {
      if (!snap || typeof snap !== "object" || !snap.platform) return;
      const key = snap.platform.toLowerCase();
      const cur = store.getState().platforms[key];
      if (cur && cur.revision > snap.revision) return;
      store.setState((s) => ({ platforms: { ...s.platforms, [key]: snap } }));
    }),
    backend.subscribe("ai.externalDrift", (ev) => {
      if (!ev || typeof ev !== "object" || !ev.platform) return;
      const key = ev.platform.toLowerCase();
      store.setState((s) => ({ externalDrifts: { ...s.externalDrifts, [key]: ev } }));
    }),
    backend.subscribe("ai.progress", (ev) => {
      if (!ev || typeof ev !== "object") return;
      const finished = ["completed", "failed", "cancelled"].includes(ev.status);
      if (ev.kind === "batch_checkin") {
        if (clearCheckinTimer) {
          clearTimeout(clearCheckinTimer);
          clearCheckinTimer = null;
        }
        store.setState({ checkinProgress: ev });
        if (finished) {
          clearCheckinTimer = setTimeout(() => {
            const cur = store.getState().checkinProgress;
            if (cur && cur.taskId === ev.taskId) {
              store.setState({ checkinProgress: null });
            }
          }, 4000);
        }
        return;
      }
      if (ev.kind === "switch_account") {
        const merged = mergeSwitchProgressEvent(store.getState().switchSession, ev);
        if (merged) {
          store.setState({ switchSession: merged });
          return;
        }
      }
      if (clearProgressTimer) {
        clearTimeout(clearProgressTimer);
        clearProgressTimer = null;
      }
      store.setState((s) => ({
        progress: ev,
        refreshingAll: ev.kind === "refresh_all" ? ev.status === "running" : s.refreshingAll,
        batchBusy: ev.kind === "batch_refresh" ? ev.status === "running" : s.batchBusy,
      }));
      if (finished) {
        clearProgressTimer = setTimeout(() => {
          const cur = store.getState().progress;
          if (cur && cur.taskId === ev.taskId) {
            store.setState({ progress: null });
          }
        }, 4000);
      }
    }),
  );

  return Object.assign(store, {
    dispose() {
      if (clearProgressTimer) {
        clearTimeout(clearProgressTimer);
        clearProgressTimer = null;
      }
      if (clearCheckinTimer) {
        clearTimeout(clearCheckinTimer);
        clearCheckinTimer = null;
      }
      for (const fn of unsubs) {
        fn();
      }
      unsubs.length = 0;
    },
  });
}

export const AIStoreContext = createScopedStoreContext<AIStoreState, AIStoreApi>("AIStore");
