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

function bindAIStoreSubscriptions(
  backend: BackendClient,
  store: AIStoreApi,
  timers: { progress: ReturnType<typeof setTimeout> | null; checkin: ReturnType<typeof setTimeout> | null },
): Array<() => void> {
  return [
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
      const finished = ev.status === "completed" || ev.status === "failed" || ev.status === "cancelled";
      const canAutoClear = finished && ev.status !== "failed" && (ev.failed ?? 0) === 0;
      if (ev.kind === "batch_checkin") {
        if (timers.checkin) {
          clearTimeout(timers.checkin);
          timers.checkin = null;
        }
        store.setState({ checkinProgress: ev });
        if (canAutoClear) {
          timers.checkin = setTimeout(() => {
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
      if (timers.progress) {
        clearTimeout(timers.progress);
        timers.progress = null;
      }
      store.setState((s) => ({
        progress: ev,
        refreshingAll: ev.kind === "refresh_all" ? ev.status === "running" : s.refreshingAll,
        batchBusy: ev.kind === "batch_refresh" ? ev.status === "running" : s.batchBusy,
      }));
      if (canAutoClear) {
        timers.progress = setTimeout(() => {
          const cur = store.getState().progress;
          if (cur && cur.taskId === ev.taskId) {
            store.setState({ progress: null });
          }
        }, 4000);
      }
    }),
  ];
}

export function createAIStore(
  backend: BackendClient,
  opts?: { readonly deferEffects?: boolean },
): AIStoreApi {
  let active = false;
  let unsubs: Array<() => void> = [];
  const timers: { progress: ReturnType<typeof setTimeout> | null; checkin: ReturnType<typeof setTimeout> | null } = {
    progress: null,
    checkin: null,
  };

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
    cliUpdateCount: 0,
    lastError: null,
    ...createAccountActionsSlice(backend, set, get),
    ...createSettingsAndUiSlice(backend, set, get),
  })) as AIStoreApi;

  const deactivate = (): void => {
    active = false;
    if (timers.progress) {
      clearTimeout(timers.progress);
      timers.progress = null;
    }
    if (timers.checkin) {
      clearTimeout(timers.checkin);
      timers.checkin = null;
    }
    const toClear = unsubs;
    unsubs = [];
    for (const fn of toClear) {
      fn();
    }
  };

  const activate = (): (() => void) => {
    if (active) return deactivate;
    active = true;
    unsubs = bindAIStoreSubscriptions(backend, store, timers);
    return deactivate;
  };

  if (!opts?.deferEffects) {
    activate();
  }

  return Object.assign(store, {
    activate,
    dispose: deactivate,
  });
}

export const AIStoreContext = createScopedStoreContext<AIStoreState, AIStoreApi>("AIStore");
