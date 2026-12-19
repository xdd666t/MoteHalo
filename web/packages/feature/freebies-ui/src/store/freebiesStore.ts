import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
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
          showMoteHaloToast("已终止刷新情报源");
          await loadSnapshot(true);
          return;
        }
        showMoteHaloToast(res.results?.[0]?.message || "情报源同步完成", { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "刷新情报源失败"), { tone: "error" });
      } finally {
        if (!isDisposed()) set({ refreshingFeeds: false });
      }
    },

    upsertFeed: async (feed: Partial<FeedSource> & { name: string; url: string }) => {
      try {
        await env.backend.call("freebies.upsertFeed", feed as Record<string, unknown>);
        showMoteHaloToast("订阅源已保存", { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "保存订阅源失败"), { tone: "error" });
      }
    },

    deleteFeed: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteFeed", { id });
        showMoteHaloToast("已删除自定义订阅源");
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "删除订阅源失败"), { tone: "error" });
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
        showMoteHaloToast(errMsg(err, "更新追踪状态失败"), { tone: "error" });
      }
    },

    upsertCustomOffer: async (offer: Partial<OfferItem> & { title: string }) => {
      try {
        await env.backend.call("freebies.upsertCustomOffer", offer as Record<string, unknown>);
        showMoteHaloToast("自定义羊毛已保存", { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "保存自定义羊毛失败"), { tone: "error" });
      }
    },

    deleteCustomOffer: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteCustomOffer", { id });
        showMoteHaloToast("已移除自定义条目");
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "删除失败"), { tone: "error" });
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
          showMoteHaloToast("已终止一键补签");
          await loadSnapshot(true);
          return;
        }
        const triggered = sum.triggeredPlatforms ?? 0;
        if (triggered === 0) {
          showMoteHaloToast("所有已接入的 AI 平台今日均已完成签到", { tone: "success" });
        } else {
          showMoteHaloToast(
            `已补签 ${triggered} 个平台 · 今日完成 ${sum.doneToday ?? 0}/${sum.totalAccounts ?? 0}`,
            { tone: (sum.pendingToday ?? 0) > 0 ? "warning" : "success" },
          );
        }
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "一键补签失败"), { tone: "error" });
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
          showMoteHaloToast("已终止签到");
          await loadSnapshot(true);
          return;
        }
        showMoteHaloToast(`${res.displayName ?? platformId}：${res.lastMessage ?? "签到已触发"}`, {
          tone: "success",
        });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "触发 AI 平台签到失败"), { tone: "error" });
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
        showMoteHaloToast("同步策略已保存", { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "保存策略失败"), { tone: "error" });
      }
    },

    upsertProxy: async (payload: ProxyUpsertPayload) => {
      try {
        await env.backend.call("freebies.upsertProxy", payload);
        showMoteHaloToast("代理配置已保存", { tone: "success" });
        await loadSnapshot(true);
        return true;
      } catch (err) {
        showMoteHaloToast(errMsg(err, "保存代理失败"), { tone: "error" });
        return false;
      }
    },

    deleteProxy: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteProxy", { id });
        showMoteHaloToast("已删除代理");
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "删除代理失败"), { tone: "error" });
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
          showMoteHaloToast(`代理异常：${view.lastError}`, { tone: "error" });
        } else {
          showMoteHaloToast(`代理连通正常 (${view.lastLatencyMs ?? 0}ms)`, { tone: "success" });
        }
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "测试代理失败"), { tone: "error" });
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
        showMoteHaloToast("API Key 已加密存入保险箱", { tone: "success" });
        await loadSnapshot(true);
        return true;
      } catch (err) {
        showMoteHaloToast(errMsg(err, "保存 API Key 失败"), { tone: "error" });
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
        showMoteHaloToast(errMsg(err, "智能收纳 API Key 失败"), { tone: "error" });
        return null;
      } finally {
        if (!isDisposed()) set({ importingKey: false });
      }
    },

    deleteVaultKey: async (id: string) => {
      try {
        await env.backend.call("freebies.deleteVaultKey", { id });
        showMoteHaloToast("已删除保险箱条目");
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "删除失败"), { tone: "error" });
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
          showMoteHaloToast(`探活正常 (${view.lastLatencyMs ?? 0}ms)`, { tone: "success" });
        } else {
          showMoteHaloToast(view.lastError || "探活异常", { tone: "warning" });
        }
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "探活失败"), { tone: "error" });
      } finally {
        if (!isDisposed()) setKeyBusy(id, false);
      }
    },

    probeAllVaultKeys: async () => {
      set({ runningBatch: true });
      try {
        const res = await env.backend.call("freebies.probeAllVaultKeys", {});
        if (cancelRequested.delete("probe_all_vault_keys")) {
          showMoteHaloToast("已终止批量探活");
          await loadSnapshot(true);
          return;
        }
        showMoteHaloToast(`批量探活完成：可用 ${res.healthy} / ${res.total}`, { tone: "success" });
        await loadSnapshot(true);
      } catch (err) {
        showMoteHaloToast(errMsg(err, "批量探活失败"), { tone: "error" });
      } finally {
        if (!isDisposed()) set({ runningBatch: false });
      }
    },

    copyVaultSnippet: async (id: string, format: string) => {
      try {
        const res = await env.backend.call("freebies.copyVaultSnippet", { id, format });
        await env.backend.call("host.writeClipboard", { text: res.snippet });
        showMoteHaloToast("已复制到剪贴板", { tone: "success" });
      } catch (err) {
        showMoteHaloToast(errMsg(err, "复制接入配置失败"), { tone: "error" });
      }
    },
  };
}

export function createFreebiesStore(env: AppEnvironment): FreebiesStore {
  let disposed = false;
  let seq = 0;
  const cancelRequested = new Set<FreebiesTaskId>();
  const unsubs: Array<() => void> = [];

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
        if (!silent) showMoteHaloToast(errMsg(err, "加载羊毛雷达数据失败"), { tone: "error" });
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

  unsubs.push(
    env.backend.subscribe("freebies.updated", () => {
      if (!disposed) void store.getState().loadSnapshot(true);
    }),
  );

  void store.getState().loadSnapshot(false);

  return Object.assign(store, {
    dispose: () => {
      if (disposed) return;
      disposed = true;
      for (const fn of unsubs) fn();
    },
  });
}

export const FreebiesStoreContext = createScopedStoreContext<FreebiesStoreState, FreebiesStore>(
  "FreebiesStore",
);
