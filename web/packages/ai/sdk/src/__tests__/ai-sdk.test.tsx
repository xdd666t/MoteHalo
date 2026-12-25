import React from "react";
import { describe, expect, it, beforeEach } from "vitest";
import {
  applyAITraceUpdates,
  clearAIPlatformPlugins,
  createAIStore,
  currentFirstTraceKey,
  DefaultGlobalAISettings,
  filterAccountProjections,
  formatCompactTokens,
  formatCurrencyAmount,
  formatUsageMoney,
  getAllAIPlatformPlugins,
  getAIPlatformPlugin,
  hydrateAITraceState,
  normalizeTierKey,
  parsePinnedPlatforms,
  persistAICurrentFirst,
  persistAIViewMode,
  registerAIPlatformPlugin,
  resolveAccountAuthAlert,
  resolveEffectiveWindow,
  resolvePlatformDisplayCurrency,
  resolvePlatformQuickView,
  serializePinnedPlatforms,
  viewModeTraceKey,
  DefaultAccountTabFilterState,
  parseAccountTabFilter,
  type AccountProjection,
  type OverviewPlatformCard,
  type PlatformDescriptor,
} from "../index";

describe("@motehalo/ai-sdk", () => {
  beforeEach(() => {
    clearAIPlatformPlugins();
  });

  it("registers and sorts platform plugins deterministically by order", () => {
    registerAIPlatformPlugin({
      id: "beta",
      displayName: "Beta",
      shortName: "BT",
      route: "beta",
      brandColorLight: "#000",
      brandColorDark: "#fff",
      order: 20,
      renderIcon: () => React.createElement("span", null, "B"),
      renderAccountCard: () => null,
    });
    registerAIPlatformPlugin({
      id: "alpha",
      displayName: "Alpha",
      shortName: "AL",
      route: "alpha",
      brandColorLight: "#111",
      brandColorDark: "#eee",
      order: 10,
      renderIcon: () => React.createElement("span", null, "A"),
      renderAccountCard: () => null,
    });

    const all = getAllAIPlatformPlugins();
    expect(all.map((p) => p.id)).toEqual(["alpha", "beta"]);
    expect(getAIPlatformPlugin("ALPHA")?.displayName).toBe("Alpha");
  });

  it("filters generic AccountProjection by partition, tier, health, checkin, and query", () => {
    const items: AccountProjection[] = [
      {
        id: "1",
        platform: "demo",
        title: "Alice",
        planLabel: "PRO",
        tierKey: "PRO",
        partitionKey: "cn",
        health: "healthy",
        score: 90,
        primaryMetric: "90%",
        searchHaystack: "alice@demo.cn pro",
        canRefresh: true,
        canSwitch: true,
        canCheckin: true,
        checkedInToday: true,
        eligibleForAuto: true,
      },
      {
        id: "2",
        platform: "demo",
        title: "Bob",
        planLabel: "FREE",
        tierKey: "FREE",
        partitionKey: "global",
        health: "abnormal",
        score: 10,
        primaryMetric: "10%",
        searchHaystack: "bob@demo.com free",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
    ];

    expect(
      filterAccountProjections(items, {
        ...DefaultAccountTabFilterState,
        partitionKey: "cn",
        tierFilters: ["PRO"],
        checkinFilter: "checked",
      }).map((x) => x.id),
    ).toEqual(["1"]);

    expect(
      filterAccountProjections(items, {
        ...DefaultAccountTabFilterState,
        healthFilters: ["abnormal"],
      }).map((x) => x.id),
    ).toEqual(["2"]);
  });

  it("parses and serializes pinned platforms generically from catalog", () => {
    const catalog: PlatformDescriptor[] = [
      {
        id: "p1",
        displayName: "P1",
        shortName: "P1",
        microCode: "P1",
        brandColorLight: "#000",
        brandColorDark: "#fff",
        glyphKind: "p1",
        subtitle: "",
        order: 10,
        defaultPinned: true,
        supportsOAuth: true,
        supportsCheckin: false,
        supportsUsage: false,
        supportsLive: false,
        supportsMulti: false,
        supportsWakeup: false,
      },
      {
        id: "p2",
        displayName: "P2",
        shortName: "P2",
        microCode: "P2",
        brandColorLight: "#000",
        brandColorDark: "#fff",
        glyphKind: "p2",
        subtitle: "",
        order: 20,
        defaultPinned: false,
        supportsOAuth: false,
        supportsCheckin: false,
        supportsUsage: false,
        supportsLive: false,
        supportsMulti: false,
        supportsWakeup: false,
      },
    ];
    expect(parsePinnedPlatforms("", catalog)).toEqual(["p1"]);
    expect(parsePinnedPlatforms(serializePinnedPlatforms([]), catalog)).toEqual([]);
    expect(parsePinnedPlatforms("p2,unknown,p1", catalog)).toEqual(["p2", "p1"]);
  });

  it("formats compact tokens and currency amounts", () => {
    expect(formatCompactTokens(1_520_000)).toBe("1.52M");
    expect(formatCurrencyAmount(10, "CNY", 7.2)).toBe("¥72.00");
  });

  it("matches tagFilters with any-of semantics and sorts by recent lastUsedAt", () => {
    const items: AccountProjection[] = [
      {
        id: "old-exp",
        platform: "demo",
        title: "Old",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy",
        tags: ["vip"],
        score: 70,
        lastUsedAt: 1000,
        primaryMetric: "70%",
        searchHaystack: "old",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      {
        id: "new-exp",
        platform: "demo",
        title: "New",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy",
        tags: ["trial"],
        score: 60,
        lastUsedAt: 5000,
        primaryMetric: "60%",
        searchHaystack: "new",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      {
        id: "normal",
        platform: "demo",
        title: "Normal",
        planLabel: "FREE",
        tierKey: "FREE",
        health: "healthy",
        tags: ["other"],
        score: 99,
        lastUsedAt: 9000,
        primaryMetric: "99%",
        searchHaystack: "normal",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
    ];
    const filtered = filterAccountProjections(items, {
      ...DefaultAccountTabFilterState,
      tagFilters: ["vip", "trial"],
      sortBy: "recent",
    });
    expect(filtered.map((x) => x.id)).toEqual(["new-exp", "old-exp"]);

    const excluded = filterAccountProjections(items, {
      ...DefaultAccountTabFilterState,
      excludeTagFilters: ["trial"],
      sortBy: "recent",
    });
    expect(excluded.map((x) => x.id)).toEqual(["normal", "old-exp"]);

    const parsedExclude = parseAccountTabFilter(
      JSON.stringify({
        tagFilters: ["vip", "trial"],
        excludeTagFilters: ["trial"],
        presets: [
          {
            id: "p1",
            name: "NoTrial",
            groupFilters: [],
            tierFilters: [],
            healthFilters: [],
            tagFilters: ["vip"],
            excludeTagFilters: ["trial"],
            sortBy: "manual",
          },
        ],
      }),
    );
    expect(parsedExclude.tagFilters).toEqual(["vip"]);
    expect(parsedExclude.excludeTagFilters).toEqual(["trial"]);
    expect(parsedExclude.presets[0]?.excludeTagFilters).toEqual(["trial"]);
  });

  it("hydrates, persists, and live-syncs per-platform viewModes and currentFirst via OperationTrace", () => {
    const store = createAIStore({
      call: async () => ({}),
      subscribe: () => () => {},
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);
    const bag: Record<string, string> = {
      [viewModeTraceKey("demo")]: "list",
      [currentFirstTraceKey("demo")]: "false",
      [viewModeTraceKey("other")]: "compact",
      "ai.sub_tab_demo": "automation",
    };
    const tm = {
      get: (k: string) => bag[k] ?? "",
      set: (k: string, v: string) => {
        bag[k] = v;
      },
    } as never;

    hydrateAITraceState(store, tm, ["demo", "other"]);
    expect(store.getState().viewModes.demo).toBe("list");
    expect(store.getState().viewModes.other).toBe("compact");
    expect(store.getState().currentFirstByPlatform.demo).toBe(false);
    expect(store.getState().currentFirstByPlatform.other ?? true).toBe(true);
    expect(store.getState().platformSubTabs.demo).toBe("automation");

    persistAIViewMode(tm, "demo", "compact");
    persistAICurrentFirst(tm, "demo", true);
    expect(bag[viewModeTraceKey("demo")]).toBe("compact");
    expect(bag[currentFirstTraceKey("demo")]).toBe("true");
    expect(bag[viewModeTraceKey("other")]).toBe("compact");

    applyAITraceUpdates(store, {
      [viewModeTraceKey("demo")]: "compact",
      [currentFirstTraceKey("demo")]: "true",
      "ai.sub_tab_demo": "instances",
    });
    expect(store.getState().viewModes.demo).toBe("compact");
    expect(store.getState().currentFirstByPlatform.demo).toBe(true);
    expect(store.getState().platformSubTabs.demo).toBe("instances");

    applyAITraceUpdates(store, { "ai.tab_filter_demo": '{"query":"alice"}' });
    expect(store.getState().tabFilters.demo?.query).toBe("alice");

    applyAITraceUpdates(store, {}, { replace: true });
    expect(store.getState().viewModes.demo).toBe("grid");
    expect(store.getState().platformSubTabs.demo).toBe("accounts");
    expect(store.getState().tabFilters.demo?.query).toBe("");
  });

  it("resolves per-platform display currency independently with domestic/overseas defaults", () => {
    const overseas = { id: "overseas" };
    const domestic = { id: "domestic", defaultCurrency: "CNY" };
    const legacy = { ...DefaultGlobalAISettings, displayCurrency: "CNY" };
    expect(resolvePlatformDisplayCurrency(legacy, overseas)).toBe("USD");
    expect(resolvePlatformDisplayCurrency(legacy, domestic)).toBe("CNY");

    const custom = {
      ...legacy,
      platformStrategies: {
        overseas: {
          strategy: DefaultGlobalAISettings.refreshStrategy,
          pricingMode: "standard" as const,
          displayCurrency: "CNY",
        },
      },
    };
    expect(resolvePlatformDisplayCurrency(custom, overseas)).toBe("CNY");
    expect(resolvePlatformDisplayCurrency(custom, domestic)).toBe("CNY");
  });

  it("re-evaluates expired resetAtMs so expired low-quota accounts recover to healthy in filters and sorting", () => {
    const nowMs = 1_800_000_000_000;
    const items: AccountProjection[] = [
      {
        id: "expired-low",
        platform: "demo",
        title: "Expired",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy",
        score: 5,
        remainingPct: 5,
        resetAtMs: nowMs - 60_000,
        primaryMetric: "5%",
        quotaChips: [{ key: "5h", label: "5h", percentage: 5, resetAtMs: nowMs - 60_000 }],
        searchHaystack: "expired",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      {
        id: "still-mid",
        platform: "demo",
        title: "Mid",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy",
        score: 60,
        remainingPct: 60,
        resetAtMs: nowMs + 60_000,
        primaryMetric: "60%",
        quotaChips: [{ key: "5h", label: "5h", percentage: 60, resetAtMs: nowMs + 60_000 }],
        searchHaystack: "mid",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
    ];

    expect(
      filterAccountProjections(
        items,
        { ...DefaultAccountTabFilterState, healthFilters: ["abnormal"] },
        { nowMs },
      ),
    ).toEqual([]);

    const sorted = filterAccountProjections(
      items,
      { ...DefaultAccountTabFilterState, healthFilters: ["healthy"], sortBy: "quota_desc" },
      { nowMs },
    );
    expect(sorted.map((x) => x.id)).toEqual(["expired-low", "still-mid"]);
  });

  it("migrates persisted legacy health filters to healthy/abnormal", () => {
    const parsed = parseAccountTabFilter(
      JSON.stringify({ healthFilters: ["reauth", "abnormal", "low", "expiring", "healthy"] }),
    );
    expect(parsed.healthFilters).toEqual(["abnormal", "healthy"]);
  });

  it("matches tierKey case-insensitively when filtering accounts", () => {
    const items = [
      {
        id: "lower-pro",
        platform: "demo",
        title: "Lower",
        planLabel: "Pro",
        tierKey: "pro",
        health: "healthy" as const,
        score: 80,
        remainingPct: 80,
        primaryMetric: "80%",
        searchHaystack: "lower",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      {
        id: "upper-pro",
        platform: "demo",
        title: "Upper",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy" as const,
        score: 60,
        remainingPct: 60,
        primaryMetric: "60%",
        searchHaystack: "upper",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
    ];
    const matched = filterAccountProjections(items, {
      ...DefaultAccountTabFilterState,
      tierFilters: ["PRO"],
    });
    expect(matched.map((x) => x.id)).toEqual(["lower-pro", "upper-pro"]);
  });

  it("deduplicates concurrent loadOverview and loadPlatform in-flight RPC calls", async () => {
    let overviewCalls = 0;
    let platformCalls = 0;
    const store = createAIStore({
      call: async (method: string) => {
        await new Promise((r) => setTimeout(r, 15));
        if (method === "ai.getOverview") {
          overviewCalls++;
          return { revision: 1, catalog: [], platforms: [], globalSettings: {}, updatedAtMs: 1 };
        }
        if (method === "ai.getPlatformSnapshot") {
          platformCalls++;
          return { platform: "demo", revision: 1, accounts: [], updatedAtMs: 1 };
        }
        return {};
      },
      subscribe: () => () => {},
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);

    const [o1, o2, p1, p2] = await Promise.all([
      store.getState().loadOverview(),
      store.getState().loadOverview(),
      store.getState().loadPlatform("demo"),
      store.getState().loadPlatform("DEMO"),
    ]);
    expect(overviewCalls).toBe(1);
    expect(platformCalls).toBe(1);
    expect(o1?.revision).toBe(1);
    expect(o2?.revision).toBe(1);
    expect(p1?.platform).toBe("demo");
    expect(p2?.platform).toBe("demo");

    // force=true must bypass stale in-flight dedup so post-mutation refresh always fetches fresh state.
    let seq = 10;
    const store2 = createAIStore({
      call: async () => {
        const cur = ++seq;
        await new Promise((r) => setTimeout(r, cur === 11 ? 30 : 5));
        return { platform: "demo", revision: cur, accounts: [], updatedAtMs: cur };
      },
      subscribe: () => () => {},
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);
    const staleReq = store2.getState().loadPlatform("demo");
    const forcedReq = store2.getState().loadPlatform("demo", true);
    const [r1, r2] = await Promise.all([staleReq, forcedReq]);
    expect(r1?.revision).toBe(11);
    expect(r2?.revision).toBe(12);
    expect(store2.getState().platforms.demo?.revision).toBe(12);
    store2.dispose?.();
    store.dispose?.();
  });

  it("keeps batch_checkin progress in its own lane so it never evicts refresh progress", () => {
    const handlers = new Map<string, (raw: unknown) => void>();
    const store = createAIStore({
      call: async () => ({}),
      subscribe: (name: string, fn: (raw: unknown) => void) => {
        handlers.set(name, fn);
        return () => {};
      },
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as never);
    const emit = (ev: Record<string, unknown>) => handlers.get("ai.progress")?.(ev);

    emit({ taskId: "rf_1", kind: "batch_refresh", status: "running", total: 27, succeeded: 3, failed: 0 });
    emit({ taskId: "chk_1", kind: "batch_checkin", status: "running", total: 8, succeeded: 1, failed: 0 });
    expect(store.getState().progress?.taskId).toBe("rf_1");
    expect(store.getState().checkinProgress?.taskId).toBe("chk_1");
    expect(store.getState().batchBusy).toBe(true);

    emit({ taskId: "rf_1", kind: "batch_refresh", status: "running", total: 27, succeeded: 4, failed: 0 });
    expect(store.getState().checkinProgress?.taskId).toBe("chk_1");

    store.getState().clearCheckinProgress();
    expect(store.getState().checkinProgress).toBeNull();
    expect(store.getState().progress?.taskId).toBe("rf_1");
    store.dispose?.();
  });

  it("displays locally computed countdown or normal status instead of 新周期估算 · 待同步 after reset", () => {
    const nowMs = 1_800_000_000_000;
    const baseLive = {
      projected: true,
      anchorPercentage: 100,
      anchorFraction: 1,
      anchorAtMs: nowMs - 3_600_000,
      anchorFromReset: true,
      estimatedDropPct: 37,
      deltaCostUsd: 14.8,
      deltaRequests: 120,
      budgetUsd: 40,
      budgetSource: "prior",
      budgetConfidence: "medium",
    };

    const withEstReset = resolveEffectiveWindow(63, nowMs - 7_200_000, nowMs, false, {
      ...baseLive,
      estimatedResetAtMs: nowMs + 3 * 3_600_000 + 15 * 60_000,
    });
    expect(withEstReset.percentage).toBe(63);
    expect(withEstReset.expiredReset).toBe(false);
    expect(withEstReset.resetLabel).toBe("3小时15分后重置");

    const untouched = resolveEffectiveWindow(100, nowMs - 7_200_000, nowMs, false, {
      ...baseLive,
      estimatedDropPct: 0,
      deltaCostUsd: 0,
      deltaRequests: 0,
    });
    expect(untouched.percentage).toBe(100);
    expect(untouched.expiredReset).toBe(false);
    expect(untouched.resetLabel).toBe("正常");

    // 远端满额占位 resetAt 尚未过期但本地已开启真实滚动窗口时，优先展示 estimatedResetAtMs
    const rollingStarted = resolveEffectiveWindow(97, nowMs + 15 * 60_000, nowMs, false, {
      ...baseLive,
      anchorFromReset: false,
      estimatedDropPct: 3,
      deltaCostUsd: 0.6,
      deltaRequests: 5,
      estimatedResetAtMs: nowMs + 4 * 3_600_000 + 59 * 60_000,
    });
    expect(rollingStarted.percentage).toBe(97);
    expect(rollingStarted.resetLabel).toBe("4小时59分后重置");

    // 远端满额占位 resetAt 尚未产生本地消费时，展示正常而非虚假的即将重置倒计时
    const rollingIdle = resolveEffectiveWindow(100, nowMs + 16 * 60_000, nowMs, false, {
      ...baseLive,
      projected: false,
      anchorFromReset: false,
      resetUnstarted: true,
      estimatedDropPct: 0,
      deltaCostUsd: 0,
      deltaRequests: 0,
    });
    expect(rollingIdle.percentage).toBe(100);
    expect(rollingIdle.resetLabel).toBe("正常");
  });

  it("classifies explicit token expiration and revocation into readable alerts while ignoring transient noise", () => {
    const rawExpired = `failed to fetch usage: GET https://example.com/usage failed: 401 Unauthorized; body={"error":{"message":"Provided authentication token is expired. Please try signing in again.","code":"token_expired"}}`;
    const expired = resolveAccountAuthAlert({ quotaError: rawExpired, platformLabel: "Demo" });
    expect(expired).not.toBeNull();
    expect(expired?.kind).toBe("expired");
    expect(expired?.badgeLabel).toBe("已过期");
    expect(expired?.errorCode).toBe("token_expired");
    expect(expired?.summary).toBe("Demo 授权已过期（token_expired），请重新授权");
    expect(expired?.rawDetail).toBe(rawExpired);

    const revoked = resolveAccountAuthAlert({
      tokenRevoked: true,
      reauthReason: "授权已被服务端撤销或失效（token_invalidated），请重新 OAuth 登录",
    });
    expect(revoked?.kind).toBe("revoked");
    expect(revoked?.badgeLabel).toBe("已撤销");
    expect(revoked?.summary).toBe("授权已被服务端撤销或失效（token_invalidated），请重新 OAuth 登录");

    expect(resolveAccountAuthAlert({ quotaError: "HTTP 401 refresh_token_reused" })).toBeNull();
    expect(resolveAccountAuthAlert({ quotaError: "unsupported_country_region_territory" })).toBeNull();
    expect(resolveAccountAuthAlert({ quotaError: "context deadline exceeded" })).toBeNull();
  });

  it("normalizes tier aliases and matches canonical tier filters without collapsing explicit aliases", () => {
    expect(normalizeTierKey("plus")).toBe("PRO");
    expect(normalizeTierKey("TEAM")).toBe("ENTERPRISE");
    expect(normalizeTierKey("api")).toBe("API_KEY");
    const makeProj = (id: string, tierKey: string): AccountProjection => ({
      id,
      platform: "demo",
      title: id,
      planLabel: tierKey,
      tierKey,
      health: "healthy",
      score: 80,
      remainingPct: 80,
      primaryMetric: "80%",
      searchHaystack: id,
      canRefresh: true,
      canSwitch: true,
      canCheckin: false,
      eligibleForAuto: true,
    });
    const list = [makeProj("p1", "PRO"), makeProj("p2", "PLUS"), makeProj("t1", "TEAM"), makeProj("e1", "ENTERPRISE")];
    expect(
      filterAccountProjections(list, { ...DefaultAccountTabFilterState, tierFilters: ["PRO"] }).map((x) => x.id),
    ).toEqual(["p1", "p2"]);
    expect(
      filterAccountProjections(list, { ...DefaultAccountTabFilterState, tierFilters: ["ENTERPRISE"] }).map((x) => x.id),
    ).toEqual(["t1", "e1"]);
    expect(
      filterAccountProjections(list, { ...DefaultAccountTabFilterState, tierFilters: ["PLUS"] }).map((x) => x.id),
    ).toEqual(["p2"]);
  });

  it("formats large USD and compact budget amounts with thousand separators", () => {
    expect(formatUsageMoney(1631.19, "USD", 1)).toBe("$1,631.19");
    expect(formatUsageMoney(1250.4, "USD", 1, true)).toBe("$1,250");
  });

  it("skips ineligible API key accounts when resolving quick-view recommendation", () => {
    const desc: PlatformDescriptor = {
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
    };
    const makeAcc = (id: string, planLabel: string, score: number, eligibleForAuto: boolean): AccountProjection => ({
      id,
      platform: "demo",
      title: `${id}@example.com`,
      planLabel,
      tierKey: planLabel,
      health: "healthy",
      score,
      primaryMetric: `${score}%`,
      searchHaystack: id,
      canRefresh: true,
      canSwitch: true,
      canCheckin: false,
      eligibleForAuto,
    });
    const active = makeAcc("active", "FREE", 30, true);
    const apiKey = makeAcc("apikey-high", "API KEY", 99, false);
    const pro = makeAcc("pro-eligible", "PRO", 75, true);

    const card: OverviewPlatformCard = {
      descriptor: desc,
      revision: 1,
      activeAccountId: active.id,
      client: {
        platform: "demo",
        displayName: "Demo",
        detected: true,
        running: false,
        clientExeExists: true,
        diskMatched: true,
      },
      summary: {
        platform: "demo",
        total: 3,
        healthy: 3,
        abnormal: 0,
        activeAccount: active,
        recommended: apiKey, // 模拟陈旧/错误的摘要也绝不应被采纳
      },
      accounts: [active, apiKey, pro],
    };
    const vm = resolvePlatformQuickView(card, { privacyMode: false });
    expect(vm.recommended?.id).toBe("pro-eligible");
    expect(vm.recommended?.tier).toBe("PRO");

    const bestActiveCard: OverviewPlatformCard = {
      ...card,
      accounts: [{ ...active, score: 90 }, apiKey, pro],
      summary: { ...card.summary, recommended: apiKey },
    };
    expect(resolvePlatformQuickView(bestActiveCard, { privacyMode: false }).recommended).toBeNull();
  });
});
