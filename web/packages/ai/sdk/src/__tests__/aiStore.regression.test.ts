// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  createAIStore,
  DefaultAccountTabFilterState,
  DefaultGlobalAISettings,
  filterAccountProjections,
  maskEmailsInText,
  normalizeHealthFilters,
  resolvePlatformQuickView,
  type AccountProjection,
  type GlobalAISettings,
  type OverviewPlatformCard,
  type PlatformSnapshot,
} from "../index";

afterEach(() => {
  vi.useRealTimers();
});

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

  it("keeps failed/partial progress banners resident and cancels stale timers on new tasks", () => {
    vi.useFakeTimers();
    const handlers = new Map<string, (raw: unknown) => void>();
    const store = createAIStore({
      call: async () => ({}),
      subscribe: (topic: string, fn: (raw: unknown) => void) => {
        handlers.set(topic, fn);
        return () => {};
      },
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);
    const emit = (ev: unknown) => handlers.get("ai.progress")?.(ev);

    // 1. 全失败任务驻留不自毁
    emit({ taskId: "t_fail", kind: "refresh_all", status: "failed", done: 2, completed: 2, total: 2, succeeded: 0, failed: 2 });
    vi.advanceTimersByTime(10_000);
    expect(store.getState().progress?.taskId).toBe("t_fail");

    // 2. 部分失败任务同样驻留不自毁
    emit({ taskId: "t_partial", kind: "batch_refresh", status: "completed", done: 3, completed: 3, total: 3, succeeded: 2, failed: 1 });
    vi.advanceTimersByTime(10_000);
    expect(store.getState().progress?.taskId).toBe("t_partial");

    // 3. 零失败正常完成 4s 自动清空，但若 2s 时被新任务接管则清理旧定时器
    emit({ taskId: "t_ok_1", kind: "refresh_all", status: "completed", done: 2, completed: 2, total: 2, succeeded: 2, failed: 0 });
    vi.advanceTimersByTime(2_000);
    emit({ taskId: "t_ok_2", kind: "refresh_all", status: "running", done: 0, completed: 0, total: 2, succeeded: 0, failed: 0 });
    vi.advanceTimersByTime(5_000);
    expect(store.getState().progress?.taskId).toBe("t_ok_2");

    // 4. 零失败终态正常 4s 清空
    emit({ taskId: "t_ok_2", kind: "refresh_all", status: "completed", done: 2, completed: 2, total: 2, succeeded: 2, failed: 0 });
    vi.advanceTimersByTime(4_001);
    expect(store.getState().progress).toBeNull();

    // 5. 批量签到同样遵循含失败驻留、零失败 4s 清空
    emit({ taskId: "ck_fail", kind: "batch_checkin", status: "completed", done: 2, completed: 2, total: 2, succeeded: 1, failed: 1 });
    vi.advanceTimersByTime(10_000);
    expect(store.getState().checkinProgress?.taskId).toBe("ck_fail");

    emit({ taskId: "ck_ok", kind: "batch_checkin", status: "completed", done: 2, completed: 2, total: 2, succeeded: 2, failed: 0 });
    vi.advanceTimersByTime(4_001);
    expect(store.getState().checkinProgress).toBeNull();

    store.dispose?.();
  });

  it("BUG-3 & BUG-6: parity for effective reset projections, legacy health filters, alpha sort, tie-breaks, and email masking", () => {
    const nowMs = 1700000000000;
    const base = (over: Partial<AccountProjection>): AccountProjection => ({
      id: "x",
      platform: "demo",
      title: "X",
      planLabel: "PRO",
      tierKey: "PRO",
      health: "healthy",
      score: 10,
      primaryMetric: "10%",
      searchHaystack: "",
      canRefresh: true,
      canSwitch: true,
      canCheckin: false,
      eligibleForAuto: true,
      ...over,
    });

    // Legacy health filters drop deprecated low/expiring and map reauth -> abnormal
    expect(normalizeHealthFilters(["low", "expiring"])).toEqual([]);
    expect(normalizeHealthFilters(["low", "reauth", "healthy"])).toEqual(["abnormal", "healthy"]);

    // filterAccountProjections returns effective 100%-recovered projection and case-insensitive alpha sort
    const filtered = filterAccountProjections(
      [
        base({ id: "b", title: "beta", score: 15, resetAtMs: nowMs - 1000 }),
        base({ id: "A", title: "Alpha", score: 60 }),
      ],
      { ...DefaultAccountTabFilterState, sortBy: "alpha" },
      { nowMs },
    );
    expect(filtered.map((x) => x.id)).toEqual(["A", "b"]);
    expect(filtered[1].score).toBe(100);
    expect(filtered[1].remainingPct).toBe(100);

    // resolvePlatformQuickView uses effective activeProj (expired reset -> 100, so no spurious rec)
    const card: OverviewPlatformCard = {
      descriptor: {
        id: "demo",
        displayName: "Demo",
        shortName: "DM",
        microCode: "DM",
        brandColorLight: "#000",
        brandColorDark: "#fff",
        glyphKind: "demo",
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
      revision: 1,
      activeAccountId: "active",
      summary: { platform: "demo", total: 3, healthy: 3, abnormal: 0 },
      client: {
        platform: "demo",
        displayName: "Demo",
        detected: false,
        running: false,
        clientExeExists: false,
        diskMatched: false,
      },
      accounts: [
        base({ id: "active", title: "Active", score: 20, resetAtMs: nowMs - 1000 }),
        base({ id: "cand_low_sec", title: "LowSec", score: 80, secondaryScore: 20, priority: 0 }),
        base({ id: "cand_high_sec", title: "HighSec", score: 80, secondaryScore: 90, priority: 5 }),
      ],
    };
    const vmDue = resolvePlatformQuickView(card, { privacyMode: false, nowMs });
    expect(vmDue.recommended).toBeNull();
    expect(vmDue.accountRows[0].pct).toBe(100);

    // When active is low and not due, tie-break uses score -> secondaryScore -> tierRank -> priority
    const cardRec: OverviewPlatformCard = {
      ...card,
      accounts: [
        base({ id: "active", title: "Active", score: 20 }),
        base({ id: "cand_low_sec", title: "LowSec", score: 80, secondaryScore: 20, priority: 0 }),
        base({ id: "cand_high_sec", title: "HighSec", score: 80, secondaryScore: 90, priority: 5 }),
        base({ id: "cand_ineligible", title: "Inelig", score: 99, eligibleForAuto: false }),
      ],
    };
    const vmRec = resolvePlatformQuickView(cardRec, { privacyMode: false, nowMs });
    expect(vmRec.recommended?.id).toBe("cand_high_sec");

    // maskEmailsInText masks inline emails when privacyMode=true and preserves when false
    expect(maskEmailsInText("conflict for alice@example.com in db", true)).not.toContain("alice@example.com");
    expect(maskEmailsInText("conflict for alice@example.com in db", false)).toContain("alice@example.com");
  });
});
