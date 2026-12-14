import { createScopedStoreContext, createStore } from "@mote/core-foundation";
import type { BackendClient } from "@mote/app-desktop-ipc";
import type {
  CheckinLogRecord,
  CheckinState,
  GlobalAISettings,
  ImportCommitResult,
  OAuthSessionView,
  OverviewSnapshot,
  PlatformSnapshot,
  ProgressEvent,
  SwitchResult,
} from "../types";
import {
  DefaultAccountTabFilterState,
  applyConfigPresetSelection,
  buildDeletedConfigPreset,
  buildSavedConfigPreset,
} from "../filters";

export type {
  AIDialogRequest,
  AIStoreApi,
  AIStoreState,
  AIViewMode,
  PlatformSubTab,
} from "./aiStoreTypes";
import type { AIStoreApi, AIStoreState, AIViewMode } from "./aiStoreTypes";

export function createAIStore(backend: BackendClient): AIStoreApi {
  const unsubs: Array<() => void> = [];
  let clearProgressTimer: ReturnType<typeof setTimeout> | null = null;
  let clearCheckinTimer: ReturnType<typeof setTimeout> | null = null;
  let overviewInFlight: Promise<OverviewSnapshot | null> | null = null;
  const platformInFlight = new Map<string, Promise<PlatformSnapshot | null>>();

  const setBusy = (
    set: (fn: (s: AIStoreState) => Partial<AIStoreState>) => void,
    accountId: string,
    busy: boolean,
  ) => {
    set((s) => {
      const next = { ...s.busyAccountIds };
      if (busy) next[accountId] = true;
      else delete next[accountId];
      return { busyAccountIds: next };
    });
  };

  const applyPlatformSnap = (
    set: (fn: (s: AIStoreState) => Partial<AIStoreState>) => void,
    snap: PlatformSnapshot,
  ): PlatformSnapshot => {
    const key = snap.platform.toLowerCase();
    set((s) => {
      const cur = s.platforms[key];
      if (cur && cur.revision > snap.revision) return {};
      return { platforms: { ...s.platforms, [key]: snap }, lastError: null };
    });
    return snap;
  };

  const applyGlobalSettings = (saved: GlobalAISettings): void => {
    store.setState((state) => ({
      overview: state.overview && { ...state.overview, globalSettings: saved },
      platforms: Object.fromEntries(
        Object.entries(state.platforms).map(([key, snapshot]) => [key, { ...snapshot, globalSettings: saved }]),
      ),
    }));
  };

  const store = createStore<AIStoreState>((set, get) => ({
    overview: null,
    platforms: {},
    loadingOverview: false,
    loadingPlatforms: {},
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
    viewMode: "grid",
    currentFirst: true,
    platformSubTabs: {},
    tabFilters: {},
    selectedIds: {},
    activeDialog: null,
    lastError: null,

    async loadOverview() {
      if (overviewInFlight) return overviewInFlight;
      set({ loadingOverview: true });
      overviewInFlight = (async () => {
        try {
          const res = (await backend.call("ai.getOverview", {})) as unknown as OverviewSnapshot;
          set({ overview: res, loadingOverview: false, lastError: null });
          return res;
        } catch (err) {
          set({ loadingOverview: false, lastError: err instanceof Error ? err.message : String(err) });
          return null;
        } finally {
          overviewInFlight = null;
        }
      })();
      return overviewInFlight;
    },

    async loadPlatform(platform, force = false) {
      const key = platform.trim().toLowerCase();
      const existing = platformInFlight.get(key);
      if (existing && !force) return existing;
      set((s) => ({ loadingPlatforms: { ...s.loadingPlatforms, [key]: true } }));
      let req: Promise<PlatformSnapshot | null> | undefined;
      req = (async () => {
        try {
          const res = (await backend.call("ai.getPlatformSnapshot", { platform: key })) as unknown as PlatformSnapshot;
          applyPlatformSnap(set, res);
          set((s) => ({ loadingPlatforms: { ...s.loadingPlatforms, [key]: false } }));
          return res;
        } catch (err) {
          set((s) => ({
            loadingPlatforms: { ...s.loadingPlatforms, [key]: false },
            lastError: err instanceof Error ? err.message : String(err),
          }));
          return null;
        } finally {
          if (platformInFlight.get(key) === req) {
            platformInFlight.delete(key);
          }
        }
      })();
      platformInFlight.set(key, req);
      return req;
    },

    async reconcileAll() {
      set({ reconciling: true });
      try {
        const res = (await backend.call("ai.reconcileAll", {})) as unknown as OverviewSnapshot;
        set({ overview: res, lastError: null });
        return res;
      } finally {
        set({ reconciling: false });
      }
    },

    async reconcilePlatform(platform) {
      const key = platform.trim().toLowerCase();
      set({ reconciling: true });
      try {
        const res = (await backend.call("ai.reconcilePlatform", {
          platform: key,
        })) as unknown as PlatformSnapshot;
        return applyPlatformSnap(set, res);
      } finally {
        set({ reconciling: false });
      }
    },

    async importLocal(platform, target) {
      const key = platform.trim().toLowerCase();
      set({ importingPlatform: key });
      try {
        const res = (await backend.call("ai.importLocal", {
          platform: key,
          target,
        })) as unknown as PlatformSnapshot;
        return applyPlatformSnap(set, res);
      } finally {
        set({ importingPlatform: null });
      }
    },

    async importAllLocal() {
      set({ importingPlatform: "all" });
      try {
        const res = (await backend.call("ai.importAllLocal", {})) as unknown as {
          importedCount: number;
          overview: OverviewSnapshot;
        };
        if (res.overview) {
          set({ overview: res.overview, lastError: null });
        }
        return res;
      } finally {
        set({ importingPlatform: null });
      }
    },

    async importTokens(platform, rawText, opts) {
      const key = platform.trim().toLowerCase();
      set({ importingPlatform: key || "auto" });
      try {
        const res = (await backend.call("ai.importTokens", {
          platform: key || undefined,
          rawText,
          partitionKey: opts?.partitionKey,
          passphrase: opts?.passphrase,
          forcePlatform: opts?.forcePlatform,
          refreshAfter: opts?.refreshAfter,
        })) as unknown as ImportCommitResult;
        if (!res.needsPassphrase) {
          const touched = new Set<string>(res.platforms ?? []);
          if (key) touched.add(key);
          for (const pid of touched) {
            if (pid) void get().loadPlatform(pid);
          }
          void get().loadOverview();
        }
        return res;
      } finally {
        set({ importingPlatform: null });
      }
    },

    async switchAccount(opts) {
      const key = `${opts.platform.trim().toLowerCase()}:${opts.id}`;
      setBusy(set, opts.id, true);
      set({ busySwitchKey: key });
      try {
        const res = (await backend.call("ai.switchAccount", opts)) as unknown as SwitchResult;
        void get().loadPlatform(opts.platform);
        void get().loadOverview();
        return res;
      } finally {
        setBusy(set, opts.id, false);
        set((s) => (s.busySwitchKey === key ? { busySwitchKey: null } : {}));
      }
    },

    async refreshAccount(platform, id, force = true) {
      const plat = platform.trim().toLowerCase();
      const key = `${plat}:${id}`;
      setBusy(set, id, true);
      set({ busyRefreshKey: key });
      try {
        const res = (await backend.call("ai.refreshAccount", {
          platform: plat,
          id,
          force,
        })) as unknown as PlatformSnapshot;
        return applyPlatformSnap(set, res);
      } finally {
        setBusy(set, id, false);
        set((s) => (s.busyRefreshKey === key ? { busyRefreshKey: null } : {}));
      }
    },

    async refreshAll(scope, visibleKeys, force = true) {
      set({ refreshingAll: true });
      try {
        return (await backend.call("ai.refreshAll", {
          scope,
          force,
          visibleKeys: visibleKeys !== undefined ? [...visibleKeys] : undefined,
        })) as unknown as { taskId: string };
      } catch (err) {
        set({ refreshingAll: false });
        throw err;
      }
    },

    cancelTask: async (taskId) => {
      if (taskId) await backend.call("ai.cancelTask", { taskId });
    },

    async refreshActiveOnForeground(scope) {
      return (await backend.call("ai.refreshActiveOnForeground", {
        scope,
      })) as unknown as { refreshed: number };
    },

    async recomputeLiveQuota(platform) {
      return (await backend.call("ai.recomputeLiveQuota", { platform })) as unknown as {
        changedPlatforms: string[];
      };
    },

    async batchRefresh(platform, ids, force = true) {
      set({ batchBusy: true });
      try {
        return (await backend.call("ai.batchRefresh", {
          platform: platform.trim().toLowerCase(),
          ids: [...ids],
          force,
        })) as unknown as { taskId: string };
      } catch (err) {
        set({ batchBusy: false });
        throw err;
      }
    },

    async deleteAccounts(platform, ids) {
      const key = platform.trim().toLowerCase();
      const res = (await backend.call("ai.deleteAccounts", {
        platform: key,
        ids: [...ids],
      })) as unknown as PlatformSnapshot;
      get().clearSelection(key);
      return applyPlatformSnap(set, res);
    },

    async reorderAccounts(platform, orderedIds) {
      const res = (await backend.call("ai.reorderAccounts", {
        platform: platform.trim().toLowerCase(),
        orderedIds: [...orderedIds],
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async updateAccountMeta(platform, id, patch) {
      const res = (await backend.call("ai.updateAccountMeta", {
        platform: platform.trim().toLowerCase(),
        id,
        groupId: patch.groupId,
        tags: patch.tags ? [...patch.tags] : undefined,
        notes: patch.notes,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async batchUpdateTags(platform, ids, tags, mode) {
      const res = (await backend.call("ai.batchUpdateTags", {
        platform: platform.trim().toLowerCase(),
        ids: [...ids],
        tags: [...tags],
        mode,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async batchAssignGroup(platform, ids, groupId) {
      const res = (await backend.call("ai.batchAssignGroup", {
        platform: platform.trim().toLowerCase(),
        ids: [...ids],
        groupId,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async stopClient(platform, target) {
      const res = (await backend.call("ai.stopClient", {
        platform: platform.trim().toLowerCase(),
        target,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async launchClient(platform, target) {
      const res = (await backend.call("ai.launchClient", {
        platform: platform.trim().toLowerCase(),
        target,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async restartClient(platform, target) {
      const res = (await backend.call("ai.restartClient", {
        platform: platform.trim().toLowerCase(),
        target,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async startOAuth(platform, opts) {
      const key = platform.trim().toLowerCase();
      const res = (await backend.call("ai.startOAuth", {
        platform: key,
        mode: opts?.mode,
        reauthAccountId: opts?.reauthAccountId,
        extra: opts?.extra,
      })) as unknown as OAuthSessionView;
      if (res && typeof res === "object" && res.loginId) {
        set((s) => {
          const curPlat = s.platforms[key];
          return {
            overview: s.overview ? { ...s.overview, oauthSession: res } : s.overview,
            platforms: curPlat
              ? { ...s.platforms, [key]: { ...curPlat, oauthSession: res } }
              : s.platforms,
          };
        });
      }
      return res;
    },

    async submitOAuthCallback(platform, loginId, callbackUrl) {
      await backend.call("ai.submitOAuthCallback", {
        platform: platform.trim().toLowerCase(),
        loginId,
        callbackUrl,
      });
    },

    async cancelOAuth(loginId) {
      await backend.call("ai.cancelOAuth", { loginId });
      set((s) => {
        const nextPlatforms = { ...s.platforms };
        let touched = false;
        for (const [k, snap] of Object.entries(nextPlatforms)) {
          if (snap?.oauthSession?.loginId === loginId) {
            nextPlatforms[k] = { ...snap, oauthSession: undefined };
            touched = true;
          }
        }
        const nextOverview =
          s.overview && s.overview.oauthSession?.loginId === loginId
            ? { ...s.overview, oauthSession: undefined }
            : s.overview;
        return {
          overview: nextOverview,
          platforms: touched ? nextPlatforms : s.platforms,
        };
      });
    },

    async getCheckinStatus(platform, id) {
      return (await backend.call("ai.getCheckinStatus", {
        platform: platform.trim().toLowerCase(),
        id,
      })) as unknown as CheckinState;
    },

    async performCheckin(platform, id) {
      const plat = platform.trim().toLowerCase();
      const key = `${plat}:${id}`;
      setBusy(set, id, true);
      set({ busyCheckinId: key });
      try {
        const res = (await backend.call("ai.performCheckin", {
          platform: plat,
          id,
        })) as unknown as { state: CheckinState; snapshot: PlatformSnapshot };
        if (res.snapshot) applyPlatformSnap(set, res.snapshot);
        return res.state;
      } finally {
        setBusy(set, id, false);
        set((s) => (s.busyCheckinId === key ? { busyCheckinId: null } : {}));
      }
    },

    async performCheckinAll(platform, trigger = "manual") {
      set({ batchBusy: true });
      try {
        const res = (await backend.call("ai.performCheckinAll", {
          platform: platform.trim().toLowerCase(),
          trigger,
        })) as unknown as { log: CheckinLogRecord; snapshot: PlatformSnapshot };
        if (res.snapshot) applyPlatformSnap(set, res.snapshot);
        return res.log;
      } finally {
        set({ batchBusy: false });
      }
    },

    async upsertGroup(platform, name, id) {
      const res = (await backend.call("ai.upsertGroup", {
        platform: platform.trim().toLowerCase(),
        id,
        name,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async deleteGroup(platform, id) {
      const res = (await backend.call("ai.deleteGroup", {
        platform: platform.trim().toLowerCase(),
        id,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async upsertTag(platform, name, id) {
      const res = (await backend.call("ai.upsertTag", {
        platform: platform.trim().toLowerCase(),
        id,
        name,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async deleteTag(platform, id) {
      const res = (await backend.call("ai.deleteTag", {
        platform: platform.trim().toLowerCase(),
        id,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async updateGlobalSettings(next) {
      const saved = (await backend.call(
        "ai.updateGlobalSettings",
        next as unknown as Record<string, unknown>,
      )) as unknown as GlobalAISettings;
      applyGlobalSettings(saved);
      void get().loadOverview();
      return saved;
    },

    async updatePlatformQuotaStrategy(platform, update) {
      const saved = (await backend.call("ai.updatePlatformQuotaStrategy", {
        platform,
        ...("entry" in update
          ? { entry: update.entry as unknown as Record<string, unknown> }
          : update),
      })) as unknown as GlobalAISettings;
      applyGlobalSettings(saved);
      return saved;
    },

    async togglePrivacyMode() {
      const st = get();
      const current =
        st.overview?.globalSettings ??
        Object.values(st.platforms)[0]?.globalSettings;
      if (!current) return false;
      const nextVal = !current.privacyMode;
      await st.updateGlobalSettings({ ...current, privacyMode: nextVal });
      return nextVal;
    },

    async updatePlatformSettings(platform, settings) {
      const res = (await backend.call("ai.updatePlatformSettings", {
        platform: platform.trim().toLowerCase(),
        settings,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async dryRunAutoSwitch(platform) {
      return (await backend.call("ai.dryRunAutoSwitch", {
        platform: platform.trim().toLowerCase(),
      })) as unknown as import("../types").AutoSwitchDryRunResult;
    },

    async setAccountProxy(platform, accountId, binding) {
      const res = (await backend.call("ai.setAccountProxy", {
        platform: platform.trim().toLowerCase(),
        accountId,
        binding: binding as unknown as Record<string, unknown>,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    async setAccountFingerprint(platform, accountId, profileId) {
      const res = (await backend.call("ai.setAccountFingerprint", {
        platform: platform.trim().toLowerCase(),
        accountId,
        profileId,
      })) as unknown as PlatformSnapshot;
      return applyPlatformSnap(set, res);
    },

    setViewMode(mode) {
      set({ viewMode: mode });
    },

    cycleViewMode() {
      const cur = get().viewMode;
      const next: AIViewMode = cur === "grid" ? "compact" : cur === "compact" ? "list" : "grid";
      set({ viewMode: next });
      return next;
    },

    setCurrentFirst(enabled) {
      set({ currentFirst: enabled });
    },

    setPlatformSubTab(platform, tab) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ platformSubTabs: { ...s.platformSubTabs, [key]: tab } }));
    },

    setTabFilter(platform, filter) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: filter } }));
    },

    resetTabFilter(platform) {
      const key = platform.trim().toLowerCase();
      set((s) => {
        const cur = s.tabFilters[key] ?? DefaultAccountTabFilterState;
        return {
          tabFilters: {
            ...s.tabFilters,
            [key]: { ...DefaultAccountTabFilterState, presets: cur.presets },
          },
        };
      });
    },

    selectConfigPreset(platform, presetId) {
      const key = platform.trim().toLowerCase();
      const st = get();
      const cur = st.tabFilters[key] ?? DefaultAccountTabFilterState;
      const { nextFilter, nextCurrentFirst } = applyConfigPresetSelection(cur, presetId, st.currentFirst);
      set((s) => ({
        currentFirst: nextCurrentFirst,
        tabFilters: { ...s.tabFilters, [key]: nextFilter },
      }));
      return nextFilter;
    },

    saveConfigPreset(platform, name, overwriteId) {
      const key = platform.trim().toLowerCase();
      const st = get();
      const cur = st.tabFilters[key] ?? DefaultAccountTabFilterState;
      const next = buildSavedConfigPreset(cur, st.currentFirst, name, overwriteId);
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: next } }));
      return next;
    },

    deleteConfigPreset(platform, presetId) {
      const key = platform.trim().toLowerCase();
      const cur = get().tabFilters[key] ?? DefaultAccountTabFilterState;
      const next = buildDeletedConfigPreset(cur, presetId);
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: next } }));
      return next;
    },

    toggleSelectAccount(platform, id) {
      const key = platform.trim().toLowerCase();
      set((s) => {
        const cur = s.selectedIds[key] ?? [];
        const next = cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id];
        return { selectedIds: { ...s.selectedIds, [key]: next } };
      });
    },

    selectAllAccounts(platform, ids) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ selectedIds: { ...s.selectedIds, [key]: [...ids] } }));
    },

    clearSelection(platform) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ selectedIds: { ...s.selectedIds, [key]: [] } }));
    },

    openDialog(dialog) {
      set({ activeDialog: dialog });
    },

    closeDialog() {
      set({ activeDialog: null });
    },

    clearProgress() {
      set({ progress: null });
    },

    clearCheckinProgress() {
      set({ checkinProgress: null });
    },
  })) as AIStoreApi;

  unsubs.push(
    backend.subscribe("ai.overview.updated", (raw) => {
      const ov = raw as unknown as OverviewSnapshot;
      if (!ov || typeof ov !== "object") return;
      const cur = store.getState().overview;
      if (cur && cur.revision > ov.revision) return;
      store.setState({ overview: ov });
    }),
    backend.subscribe("ai.platform.updated", (raw) => {
      const snap = raw as unknown as PlatformSnapshot;
      if (!snap || typeof snap !== "object" || !snap.platform) return;
      const key = snap.platform.toLowerCase();
      const cur = store.getState().platforms[key];
      if (cur && cur.revision > snap.revision) return;
      store.setState((s) => ({ platforms: { ...s.platforms, [key]: snap } }));
    }),
    backend.subscribe("ai.progress", (raw) => {
      const ev = raw as unknown as ProgressEvent;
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
