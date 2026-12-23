// @vitest-environment node
import { describe, expect, it } from "vitest";
import { createAIStore, DefaultGlobalAISettings, type GlobalAISettings, type PlatformSnapshot } from "../index";

function makePlatformSnapshot(platform: string, revision: number, globalSettings: GlobalAISettings = DefaultGlobalAISettings): PlatformSnapshot {
  return {
    platform,
    descriptor: {
      id: platform,
      displayName: platform.toUpperCase(),
      shortName: platform.toUpperCase(),
      microCode: "DM",
      brandColorLight: "#111111",
      brandColorDark: "#eeeeee",
      glyphKind: platform,
      subtitle: "",
      order: 1,
      defaultPinned: true,
      supportsOAuth: true,
      supportsCheckin: false,
      supportsUsage: false,
      supportsLive: false,
      supportsMulti: false,
      supportsWakeup: false,
    },
    revision,
    updatedAtMs: revision * 1000,
    activeAccountId: "",
    accounts: [],
    groups: [],
    tags: [],
    summary: {
      platform,
      total: 0,
      healthy: 0,
      warning: 0,
      abnormal: 0,
      expired: 0,
      activeId: "",
      avgScore: 0,
    },
    client: {
      installed: false,
      running: false,
      detected: false,
    },
    platformSettings: {},
    globalSettings,
  } as unknown as PlatformSnapshot;
}

describe("createAIStore safety regression guardrails", () => {
  it("rejects out-of-order stale platform snapshots by revision", async () => {
    const handlers = new Map<string, (raw: unknown) => void>();
    const store = createAIStore({
      call: async (method: string) => {
        if (method === "ai.getPlatformSnapshot") return makePlatformSnapshot("demo", 5);
        return {};
      },
      subscribe: (topic: string, fn: (raw: unknown) => void) => {
        handlers.set(topic, fn);
        return () => {};
      },
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);

    await store.getState().loadPlatform("demo");
    expect(store.getState().platforms.demo?.revision).toBe(5);

    // Stale event (revision 3 < 5) must be ignored
    handlers.get("ai.platform.updated")?.(makePlatformSnapshot("demo", 3));
    expect(store.getState().platforms.demo?.revision).toBe(5);

    // Newer event (revision 6 > 5) must apply
    handlers.get("ai.platform.updated")?.(makePlatformSnapshot("demo", 6));
    expect(store.getState().platforms.demo?.revision).toBe(6);
    store.dispose?.();
  });

  it("fans out updateGlobalSettings across overview and all loaded platforms", async () => {
    const updatedSettings: GlobalAISettings = {
      ...DefaultGlobalAISettings,
      privacyMode: true,
    };
    const store = createAIStore({
      call: async (method: string, params?: Record<string, unknown>) => {
        if (method === "ai.getPlatformSnapshot") {
          return makePlatformSnapshot(String(params?.platform ?? "demo"), 1);
        }
        if (method === "ai.updateGlobalSettings") {
          return updatedSettings;
        }
        return {};
      },
      subscribe: () => () => {},
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);

    await store.getState().loadPlatform("alpha");
    await store.getState().loadPlatform("beta");
    await store.getState().updateGlobalSettings(updatedSettings);

    expect(store.getState().platforms.alpha?.globalSettings.privacyMode).toBe(true);
    expect(store.getState().platforms.beta?.globalSettings.privacyMode).toBe(true);
    store.dispose?.();
  });

  it("isolates multi-selection per platform and manages dialog routing", () => {
    const store = createAIStore({
      call: async () => ({}),
      subscribe: () => () => {},
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);

    store.getState().toggleSelectAccount("alpha", "a1");
    store.getState().toggleSelectAccount("alpha", "a2");
    store.getState().selectAllAccounts("beta", ["b1", "b2", "b3"]);
    expect(store.getState().selectedIds.alpha).toEqual(["a1", "a2"]);
    expect(store.getState().selectedIds.beta).toEqual(["b1", "b2", "b3"]);

    store.getState().toggleSelectAccount("alpha", "a1");
    expect(store.getState().selectedIds.alpha).toEqual(["a2"]);

    store.getState().clearSelection("alpha");
    expect(store.getState().selectedIds.alpha).toEqual([]);
    expect(store.getState().selectedIds.beta).toEqual(["b1", "b2", "b3"]);

    store.getState().openDialog({ kind: "settings", platform: "alpha", initialTab: "general" });
    expect(store.getState().activeDialog).toEqual({ kind: "settings", platform: "alpha", initialTab: "general" });
    store.getState().closeDialog();
    expect(store.getState().activeDialog).toBeNull();
    store.dispose?.();
  });

  it("clears loading/busy flags and records lastError when RPC fails", async () => {
    const store = createAIStore({
      call: async () => {
        throw new Error("rpc timeout");
      },
      subscribe: () => () => {},
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);

    const res = await store.getState().loadPlatform("alpha");
    expect(res).toBeNull();
    expect(store.getState().loadingPlatforms.alpha).toBe(false);
    expect(store.getState().platformErrors.alpha).toBe("rpc timeout");
    expect(store.getState().lastError).toBe("rpc timeout");

    await expect(store.getState().refreshAccount("alpha", "acc_1", true)).rejects.toThrow("rpc timeout");
    expect(store.getState().busyAccountIds.acc_1).toBeUndefined();
    expect(store.getState().busyRefreshKey).toBeNull();
    store.dispose?.();
  });
});
