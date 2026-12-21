import type { BackendClient } from "@motehalo/app-desktop-ipc";
import { t } from "@motehalo/core-i18n";
import type { OverviewSnapshot, PlatformSnapshot } from "../types";
import type { AIStoreState } from "./aiStoreTypes";
import { applyPlatformSnapshot, setAccountBusy, type AIGetState, type AISetState } from "./aiStoreHelpers";
import {
  createInitialSwitchSession,
  finalizeSwitchSessionFailure,
  finalizeSwitchSessionSuccess,
  isManualSwitchModalTrigger,
} from "./switchSessionHelpers";

type AccountActionsKeys =
  | "loadOverview"
  | "loadPlatform"
  | "reconcileAll"
  | "reconcilePlatform"
  | "importLocal"
  | "importAllLocal"
  | "importTokens"
  | "switchAccount"
  | "refreshAccount"
  | "refreshAll"
  | "cancelTask"
  | "refreshActiveOnForeground"
  | "recomputeLiveQuota"
  | "batchRefresh"
  | "deleteAccounts"
  | "reorderAccounts"
  | "updateAccountMeta"
  | "batchUpdateTags"
  | "batchAssignGroup"
  | "stopClient"
  | "launchClient"
  | "restartClient"
  | "startOAuth"
  | "submitOAuthCallback"
  | "cancelOAuth"
  | "getCheckinStatus"
  | "performCheckin"
  | "performCheckinAll"
  | "upsertGroup"
  | "deleteGroup"
  | "upsertTag"
  | "deleteTag";

function createSnapshotSyncActions(backend: BackendClient, set: AISetState, get: AIGetState) {
  let overviewInFlight: Promise<OverviewSnapshot | null> | null = null;
  const platformInFlight = new Map<string, Promise<PlatformSnapshot | null>>();

  return {
    async loadOverview() {
      if (overviewInFlight) return overviewInFlight;
      set({ loadingOverview: true });
      overviewInFlight = (async () => {
        try {
          const res = await backend.call("ai.getOverview", {});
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

    async loadPlatform(platform: string, force = false) {
      const key = platform.trim().toLowerCase();
      const existing = platformInFlight.get(key);
      if (existing && !force) return existing;
      set((s) => ({
        loadingPlatforms: { ...s.loadingPlatforms, [key]: true },
        platformErrors: { ...s.platformErrors, [key]: null },
      }));
      let req: Promise<PlatformSnapshot | null> | undefined;
      req = (async () => {
        try {
          const res = await backend.call("ai.getPlatformSnapshot", { platform: key });
          applyPlatformSnapshot(set, res);
          set((s) => ({
            loadingPlatforms: { ...s.loadingPlatforms, [key]: false },
            platformErrors: { ...s.platformErrors, [key]: null },
          }));
          return res;
        } catch (err) {
          const msg = err instanceof Error ? err.message : String(err);
          set((s) => ({
            loadingPlatforms: { ...s.loadingPlatforms, [key]: false },
            platformErrors: { ...s.platformErrors, [key]: msg },
            lastError: msg,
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
        const res = await backend.call("ai.reconcileAll", {});
        set({ overview: res, lastError: null });
        return res;
      } finally {
        set({ reconciling: false });
      }
    },

    async reconcilePlatform(platform: string) {
      const key = platform.trim().toLowerCase();
      set({ reconciling: true });
      try {
        const res = await backend.call("ai.reconcilePlatform", { platform: key });
        return applyPlatformSnapshot(set, res);
      } finally {
        set({ reconciling: false });
      }
    },

    async importLocal(platform: string, target?: string) {
      const key = platform.trim().toLowerCase();
      set({ importingPlatform: key });
      try {
        const res = await backend.call("ai.importLocal", { platform: key, target });
        return applyPlatformSnapshot(set, res);
      } finally {
        set({ importingPlatform: null });
      }
    },

    async importAllLocal() {
      set({ importingPlatform: "all" });
      try {
        const res = await backend.call("ai.importAllLocal", {});
        if (res.overview) {
          set({ overview: res.overview, lastError: null });
        }
        return res;
      } finally {
        set({ importingPlatform: null });
      }
    },

    importTokens: (async (platform, rawText, opts) => {
      const key = platform.trim().toLowerCase();
      set({ importingPlatform: key || "auto" });
      try {
        const res = await backend.call("ai.importTokens", {
          platform: key || undefined,
          rawText,
          partitionKey: opts?.partitionKey,
          passphrase: opts?.passphrase,
          forcePlatform: opts?.forcePlatform,
          refreshAfter: opts?.refreshAfter,
        });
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
    }) satisfies AIStoreState["importTokens"],
  };
}

function createAccountLifecycleActions(backend: BackendClient, set: AISetState, get: AIGetState) {
  return {
    switchAccount: (async (opts) => {
      const key = `${opts.platform.trim().toLowerCase()}:${opts.id}`;
      const showModal = isManualSwitchModalTrigger(opts.trigger);
      setAccountBusy(set, opts.id, true);
      set((s) => ({
        busySwitchKey: key,
        switchSession: showModal ? createInitialSwitchSession(s, opts) : s.switchSession,
      }));
      try {
        const res = await backend.call("ai.switchAccount", opts);
        if (showModal) {
          set((s) => ({ switchSession: finalizeSwitchSessionSuccess(s.switchSession, res) }));
        }
        void get().loadPlatform(opts.platform);
        void get().loadOverview();
        return res;
      } catch (err) {
        if (showModal) {
          const msg = err instanceof Error ? err.message : t("aiSdk:switchSession.switchFailed");
          set((s) => ({ switchSession: finalizeSwitchSessionFailure(s.switchSession, msg) }));
        }
        throw err;
      } finally {
        setAccountBusy(set, opts.id, false);
        set((s) => (s.busySwitchKey === key ? { busySwitchKey: null } : {}));
      }
    }) satisfies AIStoreState["switchAccount"],

    refreshAccount: (async (platform, id, force = true) => {
      const plat = platform.trim().toLowerCase();
      const key = `${plat}:${id}`;
      setAccountBusy(set, id, true);
      set({ busyRefreshKey: key });
      try {
        const res = await backend.call("ai.refreshAccount", { platform: plat, id, force });
        return applyPlatformSnapshot(set, res);
      } finally {
        setAccountBusy(set, id, false);
        set((s) => (s.busyRefreshKey === key ? { busyRefreshKey: null } : {}));
      }
    }) satisfies AIStoreState["refreshAccount"],

    refreshAll: (async (scope, visibleKeys, force = true) => {
      set({ refreshingAll: true });
      try {
        return await backend.call("ai.refreshAll", {
          scope,
          force,
          visibleKeys: visibleKeys !== undefined ? [...visibleKeys] : undefined,
        });
      } catch (err) {
        set({ refreshingAll: false });
        throw err;
      }
    }) satisfies AIStoreState["refreshAll"],

    cancelTask: (async (taskId) => {
      if (taskId) await backend.call("ai.cancelTask", { taskId });
    }) satisfies AIStoreState["cancelTask"],

    refreshActiveOnForeground: (async (scope) => {
      return await backend.call("ai.refreshActiveOnForeground", { scope });
    }) satisfies AIStoreState["refreshActiveOnForeground"],

    recomputeLiveQuota: (async (platform) => {
      return await backend.call("ai.recomputeLiveQuota", { platform });
    }) satisfies AIStoreState["recomputeLiveQuota"],

    batchRefresh: (async (platform, ids, force = true) => {
      set({ batchBusy: true });
      try {
        return await backend.call("ai.batchRefresh", {
          platform: platform.trim().toLowerCase(),
          ids: [...ids],
          force,
        });
      } catch (err) {
        set({ batchBusy: false });
        throw err;
      }
    }) satisfies AIStoreState["batchRefresh"],

    deleteAccounts: (async (platform, ids) => {
      const key = platform.trim().toLowerCase();
      const res = await backend.call("ai.deleteAccounts", { platform: key, ids: [...ids] });
      get().clearSelection(key);
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["deleteAccounts"],

    reorderAccounts: (async (platform, orderedIds) => {
      const res = await backend.call("ai.reorderAccounts", {
        platform: platform.trim().toLowerCase(),
        orderedIds: [...orderedIds],
      });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["reorderAccounts"],

    updateAccountMeta: (async (platform, id, patch) => {
      const res = await backend.call("ai.updateAccountMeta", {
        platform: platform.trim().toLowerCase(),
        id,
        groupId: patch.groupId,
        tags: patch.tags ? [...patch.tags] : undefined,
        notes: patch.notes,
      });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["updateAccountMeta"],

    batchUpdateTags: (async (platform, ids, tags, mode) => {
      const res = await backend.call("ai.batchUpdateTags", {
        platform: platform.trim().toLowerCase(),
        ids: [...ids],
        tags: [...tags],
        mode,
      });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["batchUpdateTags"],

    batchAssignGroup: (async (platform, ids, groupId) => {
      const res = await backend.call("ai.batchAssignGroup", {
        platform: platform.trim().toLowerCase(),
        ids: [...ids],
        groupId,
      });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["batchAssignGroup"],
  };
}

function createClientOAuthAndTaxonActions(backend: BackendClient, set: AISetState) {
  return {
    stopClient: (async (platform, target) => {
      const res = await backend.call("ai.stopClient", { platform: platform.trim().toLowerCase(), target });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["stopClient"],

    launchClient: (async (platform, target) => {
      const res = await backend.call("ai.launchClient", { platform: platform.trim().toLowerCase(), target });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["launchClient"],

    restartClient: (async (platform, target) => {
      const res = await backend.call("ai.restartClient", { platform: platform.trim().toLowerCase(), target });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["restartClient"],

    startOAuth: (async (platform, opts) => {
      const key = platform.trim().toLowerCase();
      const res = await backend.call("ai.startOAuth", {
        platform: key,
        mode: opts?.mode,
        reauthAccountId: opts?.reauthAccountId,
        extra: opts?.extra,
      });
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
    }) satisfies AIStoreState["startOAuth"],

    submitOAuthCallback: (async (platform, loginId, callbackUrl) => {
      await backend.call("ai.submitOAuthCallback", {
        platform: platform.trim().toLowerCase(),
        loginId,
        callbackUrl,
      });
    }) satisfies AIStoreState["submitOAuthCallback"],

    cancelOAuth: (async (loginId) => {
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
    }) satisfies AIStoreState["cancelOAuth"],

    getCheckinStatus: (async (platform, id) => {
      return await backend.call("ai.getCheckinStatus", { platform: platform.trim().toLowerCase(), id });
    }) satisfies AIStoreState["getCheckinStatus"],

    performCheckin: (async (platform, id) => {
      const plat = platform.trim().toLowerCase();
      const key = `${plat}:${id}`;
      setAccountBusy(set, id, true);
      set({ busyCheckinId: key });
      try {
        const res = await backend.call("ai.performCheckin", { platform: plat, id });
        if (res.snapshot) applyPlatformSnapshot(set, res.snapshot);
        return res.state;
      } finally {
        setAccountBusy(set, id, false);
        set((s) => (s.busyCheckinId === key ? { busyCheckinId: null } : {}));
      }
    }) satisfies AIStoreState["performCheckin"],

    performCheckinAll: (async (platform, trigger = "manual") => {
      set({ batchBusy: true });
      try {
        const res = await backend.call("ai.performCheckinAll", {
          platform: platform.trim().toLowerCase(),
          trigger,
        });
        if (res.snapshot) applyPlatformSnapshot(set, res.snapshot);
        return res.log;
      } finally {
        set({ batchBusy: false });
      }
    }) satisfies AIStoreState["performCheckinAll"],

    upsertGroup: (async (platform, name, id) => {
      const res = await backend.call("ai.upsertGroup", { platform: platform.trim().toLowerCase(), id, name });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["upsertGroup"],

    deleteGroup: (async (platform, id) => {
      const res = await backend.call("ai.deleteGroup", { platform: platform.trim().toLowerCase(), id });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["deleteGroup"],

    upsertTag: (async (platform, name, id) => {
      const res = await backend.call("ai.upsertTag", { platform: platform.trim().toLowerCase(), id, name });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["upsertTag"],

    deleteTag: (async (platform, id) => {
      const res = await backend.call("ai.deleteTag", { platform: platform.trim().toLowerCase(), id });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["deleteTag"],
  };
}

export function createAccountActionsSlice(
  backend: BackendClient,
  set: AISetState,
  get: AIGetState,
): Pick<AIStoreState, AccountActionsKeys> {
  return {
    ...createSnapshotSyncActions(backend, set, get),
    ...createAccountLifecycleActions(backend, set, get),
    ...createClientOAuthAndTaxonActions(backend, set),
  };
}
