import "../locales/zh-CN";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t } from "@motehalo/core-i18n";
import {
  createScopedStoreContext,
  createStore,
  type DisposableStoreApi,
} from "@motehalo/core-foundation";
import type {
  FeedSource,
  FreebiesSnapshot,
  OfferItem,
  PolicyConfig,
  ProxyUpsertPayload,
  SmartVaultImportPayload,
  SmartVaultImportResult,
  TrackStatus,
  VaultKeyUpsertPayload,
} from "./freebiesStorePayloads";

type FreebiesTaskId = "refresh_feeds" | "run_all_due_checkins" | "probe_all_vault_keys";

export interface FreebiesStoreState {
  readonly snapshot: FreebiesSnapshot | null;
  readonly loading: boolean;
  readonly refreshingFeeds: boolean;
  readonly runningBatch: boolean;
  readonly importingKey: boolean;
  readonly busyKeyIds: Readonly<Record<string, boolean>>;
  readonly busyProxyIds: Readonly<Record<string, boolean>>;

  readonly loadSnapshot: (silent?: boolean) => Promise<void>;
  readonly refreshFeeds: (feedId?: string, force?: boolean) => Promise<void>;
  /** 终止正在执行的批量任务（refresh_feeds / run_all_due_checkins / probe_all_vault_keys）。 */
  readonly cancelTask: (taskId: FreebiesTaskId) => Promise<void>;
  readonly upsertFeed: (feed: Partial<FeedSource> & { name: string; url: string }) => Promise<void>;
  readonly deleteFeed: (id: string) => Promise<void>;
  readonly setOfferState: (
    offerId: string,
    patch: { trackStatus: TrackStatus; starred?: boolean; note?: string },
  ) => Promise<void>;
  readonly upsertCustomOffer: (offer: Partial<OfferItem> & { title: string }) => Promise<void>;
  readonly deleteCustomOffer: (id: string) => Promise<void>;

  readonly runAllDueCheckins: () => Promise<void>;
  readonly triggerAICheckinAll: (platformId: string) => Promise<void>;

  readonly upsertVaultKey: (payload: VaultKeyUpsertPayload) => Promise<boolean>;
  readonly smartImportVaultKey: (payload: SmartVaultImportPayload) => Promise<SmartVaultImportResult | null>;
  readonly deleteVaultKey: (id: string) => Promise<void>;
  readonly probeVaultKey: (id: string) => Promise<void>;
  readonly probeAllVaultKeys: () => Promise<void>;
  readonly copyVaultSnippet: (id: string, format: string) => Promise<void>;

  readonly updatePolicy: (policy: PolicyConfig) => Promise<void>;
  readonly upsertProxy: (payload: ProxyUpsertPayload) => Promise<boolean>;
  readonly deleteProxy: (id: string) => Promise<void>;
  readonly testProxy: (id: string) => Promise<void>;
}

export type FreebiesStore = DisposableStoreApi<FreebiesStoreState>;

function errMsg(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback;
}

type FreebiesSet = (
  partial:
    | Partial<FreebiesStoreState>
    | ((prev: FreebiesStoreState) => Partial<FreebiesStoreState>),
) => void;

interface FreebiesActionContext {
  readonly env: AppEnvironment;
  readonly set: FreebiesSet;
  readonly get: () => FreebiesStoreState;
  readonly isDisposed: () => boolean;
  readonly cancelRequested: Set<FreebiesTaskId>;
  readonly loadSnapshot: (silent?: boolean) => Promise<void>;
}

function buildFreebiesFeedAndCheckinActions(ctx: FreebiesActionContext) {
  const { env, set, get, isDisposed, cancelRequested, loadSnapshot } = ctx;
  return {
    cancelTask: async (taskId: FreebiesTaskId) => {
      const running = taskId === "refresh_feeds" ? get().refreshingFeeds : get().runningBatch;
      if (!running) return;
      cancelRequested.add(taskId);
      try {
        await env.backend.call("freebies.cancelTask", { taskId });
      } catch {
        cancelRequested.delete(taskId);
      }
    },

    refreshFeeds: async (feedId = "", force = true) => {
      set({ refreshingFeeds: true });
      try {
        const res = (await env.backend.call("freebies.refreshFeeds", {
          feedId,
          force,
        })) as { results?: Array<{ message?: string; status?: string }> };
        if (cancelRequested.delete("refresh_feeds")) {
          showMoteHaloToast(t("freebies:store.feedsCancelled"));
          await loadSnapshot(true);
          return;
        }
        showMoteHaloToast(res.results?.[0]?.message || t("freebies:store.feedsRefreshed"), { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.feedsRefreshFailed")), { tone: "error" });
      } finally {
        if (!isDisposed()) set({ refreshingFeeds: false });
      }
    },

    upsertFeed: async (feed: Partial<FeedSource> & { name: string; url: string }) => {
      try {
        await env.backend.call("freebies.upsertFeed", feed as Record<string, unknown>);
        showMoteHaloToast(t("freebies:store.feedSaved"), { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.feedSaveFailed")), { tone: "error" });
      }
    },

    deleteFeed: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteFeed", { id });
        showMoteHaloToast(t("freebies:store.feedDeleted"));
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.feedDeleteFailed")), { tone: "error" });
      }
    },

    setOfferState: async (
      offerId: string,
      patch: { trackStatus: TrackStatus; starred?: boolean; note?: string },
    ) => {
      try {
        await env.backend.call("freebies.setOfferState", { offerId, ...patch });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.offerStateFailed")), { tone: "error" });
      }
    },

    upsertCustomOffer: async (offer: Partial<OfferItem> & { title: string }) => {
      try {
        await env.backend.call("freebies.upsertCustomOffer", offer as Record<string, unknown>);
        showMoteHaloToast(t("freebies:store.customOfferSaved"), { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.customOfferSaveFailed")), { tone: "error" });
      }
    },

    deleteCustomOffer: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteCustomOffer", { id });
        showMoteHaloToast(t("freebies:store.customOfferDeleted"));
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.deleteFailed")), { tone: "error" });
      }
    },

    runAllDueCheckins: async () => {
      set({ runningBatch: true });
      try {
        const sum = (await env.backend.call("freebies.runAllDueCheckins", {})) as {
          triggeredPlatforms?: number;
          totalAccounts?: number;
          doneToday?: number;
          pendingToday?: number;
        };
        if (cancelRequested.delete("run_all_due_checkins")) {
          showMoteHaloToast(t("freebies:store.batchCancelled"));
          await loadSnapshot(true);
          return;
        }
        const triggered = sum.triggeredPlatforms ?? 0;
        if (triggered === 0) {
          showMoteHaloToast(t("freebies:store.allCheckedIn"), { tone: "success" });
        } else {
          showMoteHaloToast(
            t("freebies:store.batchDone", {
              triggered,
              done: sum.doneToday ?? 0,
              total: sum.totalAccounts ?? 0,
            }),
            { tone: (sum.pendingToday ?? 0) > 0 ? "warning" : "success" },
          );
        }
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.batchFailed")), { tone: "error" });
      } finally {
        if (!isDisposed()) set({ runningBatch: false });
      }
    },

    triggerAICheckinAll: async (platformId: string) => {
      set({ runningBatch: true });
      try {
        const res = (await env.backend.call("freebies.triggerAICheckinAll", { platformId })) as {
          displayName?: string;
          lastMessage?: string;
          cancelled?: boolean;
        };
        if (res.cancelled || cancelRequested.delete("run_all_due_checkins")) {
          showMoteHaloToast(t("freebies:store.checkinCancelled"));
          await loadSnapshot(true);
          return;
        }
        showMoteHaloToast(`${res.displayName ?? platformId}: ${res.lastMessage ?? t("freebies:store.checkinTriggered")}`, {
          tone: "success",
        });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.checkinFailed")), { tone: "error" });
      } finally {
        if (!isDisposed()) set({ runningBatch: false });
      }
    },
  };
}

function buildFreebiesProxyActions(ctx: FreebiesActionContext) {
  const { env, set, isDisposed, loadSnapshot } = ctx;
  const setProxyBusy = (id: string, busy: boolean) =>
    set((prev) => {
      const next = { ...prev.busyProxyIds };
      if (busy) next[id] = true;
      else delete next[id];
      return { busyProxyIds: next };
    });

  return {
    updatePolicy: async (policy: PolicyConfig) => {
      try {
        await env.backend.call("freebies.updatePolicy", policy);
        showMoteHaloToast(t("freebies:store.policySaved"), { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.policySaveFailed")), { tone: "error" });
      }
    },

    upsertProxy: async (payload: ProxyUpsertPayload) => {
      try {
        await env.backend.call("freebies.upsertProxy", payload);
        showMoteHaloToast(t("freebies:store.proxySaved"), { tone: "success" });
        await loadSnapshot(true);
        return true;
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.proxySaveFailed")), { tone: "error" });
        return false;
      }
    },

    deleteProxy: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteProxy", { id });
        showMoteHaloToast(t("freebies:store.proxyDeleted"));
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.proxyDeleteFailed")), { tone: "error" });
      }
    },

    testProxy: async (id: string) => {
      setProxyBusy(id, true);
      try {
        const view = (await env.backend.call("freebies.testProxy", { id })) as {
          lastLatencyMs?: number;
          lastError?: string;
        };
        if (view.lastError) {
          showMoteHaloToast(t("freebies:store.proxyError", { error: view.lastError }), { tone: "error" });
        } else {
          showMoteHaloToast(t("freebies:store.proxyOk", { ms: view.lastLatencyMs ?? 0 }), { tone: "success" });
        }
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.proxyTestFailed")), { tone: "error" });
      } finally {
        if (!isDisposed()) setProxyBusy(id, false);
      }
    },
  };
}

function buildFreebiesVaultActions(ctx: FreebiesActionContext) {
  const { env, set, isDisposed, cancelRequested, loadSnapshot } = ctx;
  const setKeyBusy = (id: string, busy: boolean) =>
    set((prev) => {
      const next = { ...prev.busyKeyIds };
      if (busy) next[id] = true;
      else delete next[id];
      return { busyKeyIds: next };
    });

  return {
    upsertVaultKey: async (payload: VaultKeyUpsertPayload) => {
      try {
        await env.backend.call("freebies.upsertVaultKey", payload);
        showMoteHaloToast(t("freebies:store.keySaved"), { tone: "success" });
        await loadSnapshot(true);
        return true;
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.keySaveFailed")), { tone: "error" });
        return false;
      }
    },

    smartImportVaultKey: async (payload: SmartVaultImportPayload) => {
      set({ importingKey: true });
      try {
        const res = await env.backend.call("freebies.smartImportVaultKey", payload);
        if (res.status === "saved") {
          showMoteHaloToast(res.message, { tone: "success" });
          await loadSnapshot(true);
        }
        return res;
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.smartImportFailed")), { tone: "error" });
        return null;
      } finally {
        if (!isDisposed()) set({ importingKey: false });
      }
    },

    deleteVaultKey: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteVaultKey", { id });
        showMoteHaloToast(t("freebies:store.keyDeleted"));
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.deleteFailed")), { tone: "error" });
      }
    },

    probeVaultKey: async (id: string) => {
      setKeyBusy(id, true);
      try {
        const view = (await env.backend.call("freebies.probeVaultKey", { id })) as {
          status?: string;
          lastLatencyMs?: number;
          lastError?: string;
        };
        if (view.status === "healthy" || view.status === "expiring") {
          showMoteHaloToast(t("freebies:store.probeOk", { ms: view.lastLatencyMs ?? 0 }), { tone: "success" });
        } else {
          showMoteHaloToast(view.lastError || t("freebies:store.probeWarn"), { tone: "warning" });
        }
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.probeFailed")), { tone: "error" });
      } finally {
        if (!isDisposed()) setKeyBusy(id, false);
      }
    },

    probeAllVaultKeys: async () => {
      set({ runningBatch: true });
      try {
        const res = await env.backend.call("freebies.probeAllVaultKeys", {});
        if (cancelRequested.delete("probe_all_vault_keys")) {
          showMoteHaloToast(t("freebies:store.probeAllCancelled"));
          await loadSnapshot(true);
          return;
        }
        showMoteHaloToast(t("freebies:store.probeAllDone", { healthy: res.healthy, total: res.total }), { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.probeAllFailed")), { tone: "error" });
      } finally {
        if (!isDisposed()) set({ runningBatch: false });
      }
    },

    copyVaultSnippet: async (id: string, format: string) => {
      try {
        const res = await env.backend.call("freebies.copyVaultSnippet", { id, format });
        await env.backend.call("host.writeClipboard", { text: res.snippet });
        showMoteHaloToast(t("freebies:store.copied"), { tone: "success" });
      } catch (err) {
        showMoteHaloToast(errMsg(err, t("freebies:store.copyFailed")), { tone: "error" });
      }
    },
  };
}

export function createFreebiesStore(
  env: AppEnvironment,
  opts?: { readonly deferEffects?: boolean },
): FreebiesStore {
  let disposed = false;
  let active = false;
  let seq = 0;
  const cancelRequested = new Set<FreebiesTaskId>();
  let unsubs: Array<() => void> = [];

  const store = createStore<FreebiesStoreState>()((set, get) => {
    const loadSnapshot = async (silent = false) => {
      const reqId = ++seq;
      if (!silent && !get().snapshot) set({ loading: true });
      try {
        const raw = await env.backend.call("freebies.snapshot", {});
        if (disposed || reqId !== seq) return;
        set({ snapshot: raw, loading: false });
      } catch (err) {
        if (disposed) return;
        set({ loading: false });
        if (!silent) showMoteHaloToast(errMsg(err, t("freebies:store.loadFailed")), { tone: "error" });
      }
    };

    const ctx: FreebiesActionContext = {
      env,
      set,
      get,
      isDisposed: () => disposed,
      cancelRequested,
      loadSnapshot,
    };

    return {
      snapshot: null,
      loading: true,
      refreshingFeeds: false,
      runningBatch: false,
      importingKey: false,
      busyKeyIds: {},
      busyProxyIds: {},
      loadSnapshot,
      ...buildFreebiesFeedAndCheckinActions(ctx),
      ...buildFreebiesVaultActions(ctx),
      ...buildFreebiesProxyActions(ctx),
    };
  });

  const deactivate = (): void => {
    if (!active && disposed) return;
    active = false;
    disposed = true;
    seq += 1;
    const toClear = unsubs;
    unsubs = [];
    for (const fn of toClear) fn();
  };

  const activate = (): (() => void) => {
    if (active) return deactivate;
    active = true;
    disposed = false;
    unsubs = [
      env.backend.subscribe("freebies.updated", () => {
        if (!disposed) void store.getState().loadSnapshot(true);
      }),
    ];
    void store.getState().loadSnapshot(false);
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

export const FreebiesStoreContext = createScopedStoreContext<FreebiesStoreState, FreebiesStore>(
  "FreebiesStore",
);
