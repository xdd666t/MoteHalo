import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import type { OverviewSnapshot } from "@motehalo/ai-sdk";
import { AIRuntimeProvider } from "@motehalo/ai-workbench";
import { AIOverviewPage } from "../AIOverviewPage";
import { buildOverviewSearchRows } from "../overviewSearchRows";

afterEach(cleanup);

const MOCK_OVERVIEW: OverviewSnapshot = {
  revision: 1,
  catalog: [
    {
      id: "alpha",
      displayName: "Alpha AI",
      shortName: "Alpha",
      microCode: "AL",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      glyphKind: "alpha",
      subtitle: "测试平台 Alpha",
      order: 1,
      defaultPinned: true,
      supportsOAuth: true,
      supportsCheckin: true,
      supportsUsage: true,
      supportsLive: false,
      supportsMulti: true,
      supportsWakeup: false,
    },
  ],
  globalSettings: {
    privacyMode: false,
    displayCurrency: "USD",
    pricingMode: "standard",
    wakeupRiskAccepted: false,
    autoBackup: { enabled: false, intervalHours: 24, retentionDays: 7, maxCount: 10, format: "vault" },
    refreshStrategy: {
      mode: "hybrid",
      activeRefreshMinutes: 10,
      autoRefreshMinutes: 30,
      foregroundRefreshEnabled: true,
      quietHoursEnabled: false,
      quietHoursStart: "23:00",
      quietHoursEnd: "07:00",
      resetDueAutoVerify: true,
      localPollSeconds: 30,
      budgetSourceMode: "auto",
      floorClampPct: 0,
      crossResetVirtualAnchor: true,
      remoteGapAntiPollution: true,
      lowQuotaPreGuardVerify: true,
      localCalcDebugLog: false,
    },
  },
  platforms: [
    {
      descriptor: {
        id: "alpha",
        displayName: "Alpha AI",
        shortName: "Alpha",
        microCode: "AL",
        brandColorLight: "#2563EB",
        brandColorDark: "#60A5FA",
        glyphKind: "alpha",
        subtitle: "测试平台 Alpha",
        order: 1,
        defaultPinned: true,
        supportsOAuth: true,
        supportsCheckin: true,
        supportsUsage: true,
        supportsLive: false,
        supportsMulti: true,
        supportsWakeup: false,
      },
      revision: 1,
      activeAccountId: "a-1",
      summary: {
        platform: "alpha",
        total: 1,
        healthy: 1,
        abnormal: 0,
        activeAccount: {
          id: "a-1",
          platform: "alpha",
          title: "alice@alpha.dev",
          planLabel: "Pro",
          tierKey: "pro",
          health: "healthy",
          score: 92,
          remainingPct: 92,
          primaryMetric: "92%",
          searchHaystack: "alice@alpha.dev pro",
          canRefresh: true,
          canSwitch: true,
          canCheckin: true,
          eligibleForAuto: true,
          quotaChips: [{ label: "5h", percentage: 92, valueText: "92%" }],
        },
      },
      client: {
        platform: "alpha",
        displayName: "Alpha AI",
        detected: true,
        running: true,
        clientExeExists: true,
        diskMatched: true,
      },
      accounts: [
        {
          id: "a-1",
          platform: "alpha",
          title: "alice@alpha.dev",
          planLabel: "Pro",
          tierKey: "pro",
          health: "healthy",
          score: 92,
          remainingPct: 92,
          primaryMetric: "92%",
          searchHaystack: "alice@alpha.dev pro",
          canRefresh: true,
          canSwitch: true,
          canCheckin: true,
          eligibleForAuto: true,
        },
      ],
    },
  ],
  totalAccounts: 1,
  healthyAccounts: 1,
  abnormalAccounts: 0,
  recycledCount: 0,
  detectedClients: 1,
  updatedAtMs: 1700000000000,
};

function createBackend(overview: OverviewSnapshot = MOCK_OVERVIEW): {
  readonly backend: BackendClient;
  readonly callMock: ReturnType<typeof vi.fn>;
} {
  const callMock = vi.fn(async (method: string) => {
    if (method === "ai.getOverview") return overview;
    if (method === "ai.performCheckinAll") {
      return { successCount: 1, alreadyCheckedCount: 0, failedCount: 0 };
    }
    return {};
  });
  return {
    callMock,
    backend: {
      call: callMock,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient,
  };
}

function createStatefulTraceManager(): OperationTraceManager {
  const state = new Map<string, string>();
  const listeners = new Set<() => void>();
  return {
    get: (key: string) => state.get(key) ?? "",
    set: (key: string, value: string) => {
      state.set(key, value);
      for (const fn of listeners) fn();
    },
    subscribe: (fn: () => void) => {
      listeners.add(fn);
      return () => {
        listeners.delete(fn);
      };
    },
  } as unknown as OperationTraceManager;
}

const MULTI_PLATFORM_OVERVIEW: OverviewSnapshot = {
  ...MOCK_OVERVIEW,
  catalog: [
    ...MOCK_OVERVIEW.catalog,
    {
      id: "beta",
      displayName: "Beta Code",
      shortName: "Beta",
      microCode: "BT",
      brandColorLight: "#7C3AED",
      brandColorDark: "#A78BFA",
      glyphKind: "beta",
      subtitle: "测试平台 Beta",
      order: 2,
      defaultPinned: false,
      supportsOAuth: true,
      supportsCheckin: false,
      supportsUsage: true,
      supportsLive: false,
      supportsMulti: false,
      supportsWakeup: false,
    },
  ],
  platforms: [
    ...MOCK_OVERVIEW.platforms,
    {
      descriptor: {
        id: "beta",
        displayName: "Beta Code",
        shortName: "Beta",
        microCode: "BT",
        brandColorLight: "#7C3AED",
        brandColorDark: "#A78BFA",
        glyphKind: "beta",
        subtitle: "测试平台 Beta",
        order: 2,
        defaultPinned: false,
        supportsOAuth: true,
        supportsCheckin: false,
        supportsUsage: true,
        supportsLive: false,
        supportsMulti: false,
        supportsWakeup: false,
      },
      revision: 1,
      activeAccountId: "b-1",
      summary: {
        platform: "beta",
        total: 2,
        healthy: 0,
        abnormal: 2,
        activeAccount: {
          id: "b-1",
          platform: "beta",
          title: "beta-low@beta.dev",
          planLabel: "Free",
          tierKey: "free",
          health: "abnormal",
          score: 8,
          remainingPct: 8,
          primaryMetric: "8%",
          searchHaystack: "beta-low@beta.dev free low",
          canRefresh: true,
          canSwitch: true,
          canCheckin: false,
          eligibleForAuto: false,
        },
      },
      client: {
        platform: "beta",
        displayName: "Beta Code",
        detected: false,
        running: false,
        clientExeExists: false,
        diskMatched: false,
      },
      accounts: [
        {
          id: "b-1",
          platform: "beta",
          title: "beta-low@beta.dev",
          planLabel: "Free",
          tierKey: "free",
          health: "abnormal",
          score: 8,
          remainingPct: 8,
          primaryMetric: "8%",
          searchHaystack: "beta-low@beta.dev free low",
          canRefresh: true,
          canSwitch: true,
          canCheckin: false,
          eligibleForAuto: false,
        },
        {
          id: "b-2",
          platform: "beta",
          title: "beta-expired@beta.dev",
          planLabel: "Team",
          tierKey: "team",
          health: "abnormal",
          score: 0,
          remainingPct: 50,
          primaryMetric: "50%",
          searchHaystack: "beta-expired@beta.dev team",
          canRefresh: true,
          canSwitch: true,
          canCheckin: false,
          eligibleForAuto: false,
        },
      ],
    },
  ],
  totalAccounts: 3,
  healthyAccounts: 1,
  abnormalAccounts: 2,
};

describe("AIOverviewPage (data-driven zero platform hardcode)", () => {
  it("renders dynamic platform card from OverviewSnapshot", async () => {
    const { backend } = createBackend();
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("ai-overview-toolbar")).toBeTruthy();
      expect(screen.getByTestId("overview-card-alpha")).toBeTruthy();
    });
    expect(screen.getByText("Alpha AI")).toBeTruthy();
    expect(screen.getByText("alice@alpha.dev")).toBeTruthy();
  });

  it("renders multi-platform health summary and triggers refresh-all and checkin-all RPCs", async () => {
    const { backend, callMock } = createBackend(MULTI_PLATFORM_OVERVIEW);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("overview-card-alpha")).toBeTruthy();
      expect(screen.getByTestId("overview-card-beta")).toBeTruthy();
    });

    const pills = screen.getByTestId("ai-overview-summary-pills").textContent ?? "";
    expect(pills).toContain("纳管账号");
    expect(pills).toContain("3");
    expect(pills).toContain("异常");

    fireEvent.click(screen.getByTestId("ai-refresh-all"));
    await waitFor(() => {
      expect(callMock.mock.calls.some(([m]) => m === "ai.refreshAll")).toBe(true);
    });

    expect(screen.getByTestId("ai-overview-checkin-menu").textContent).toContain("签到 0/1");
    fireEvent.click(screen.getByTestId("ai-overview-checkin-menu"));
    fireEvent.click(screen.getByTestId("ai-checkin-all-alpha"));
    await waitFor(() => {
      expect(callMock.mock.calls.some(([m]) => m === "ai.performCheckinAll")).toBe(true);
    });
  });

  it("filters cross-platform accounts via inline search input on the left and shows empty-state reset on miss", async () => {
    const { backend } = createBackend(MULTI_PLATFORM_OVERVIEW);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("overview-card-beta")).toBeTruthy();
    });

    expect(screen.queryByTestId("ai-search-trigger")).toBeNull();
    expect(screen.queryByTestId("ai-search-popover")).toBeNull();
    const leftToolbar = screen.getByTestId("ai-overview-toolbar-left");
    const input = screen.getByTestId("ai-search-input");
    expect(leftToolbar.contains(input)).toBe(true);

    fireEvent.change(input, { target: { value: "beta-low" } });
    await waitFor(() => {
      expect(screen.queryByTestId("overview-card-alpha")).toBeNull();
      expect(screen.getByText("beta-low@beta.dev")).toBeTruthy();
    });

    fireEvent.change(input, { target: { value: "does-not-exist-xyz" } });
    await waitFor(() => {
      expect(screen.queryByText("beta-low@beta.dev")).toBeNull();
      expect(screen.getByRole("button", { name: "重置筛选条件" })).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("button", { name: "重置筛选条件" }));
    await waitFor(() => {
      expect(screen.getByTestId("overview-card-alpha")).toBeTruthy();
    });
  });

  it("masks raw account identities when global privacyMode is enabled", async () => {
    const privateOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      globalSettings: { ...MOCK_OVERVIEW.globalSettings, privacyMode: true },
    };
    const { backend } = createBackend(privateOverview);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("overview-card-alpha")).toBeTruthy();
    });
    expect(screen.getByTestId("overview-card-alpha").textContent).not.toContain("alice@alpha.dev");
  });

  it("shows 多策略 badge on overview toolbar when platforms use different refresh modes", async () => {
    const mixedOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      catalog: [
        MOCK_OVERVIEW.catalog[0]!,
        {
          ...MOCK_OVERVIEW.catalog[0]!,
          id: "beta",
          displayName: "Beta AI",
          shortName: "Beta",
        },
      ],
      globalSettings: {
        ...MOCK_OVERVIEW.globalSettings,
        platformStrategiesMigratedV1: true,
        platformStrategies: {
          alpha: { strategy: MOCK_OVERVIEW.globalSettings.refreshStrategy, pricingMode: "standard" },
          beta: {
            strategy: { ...MOCK_OVERVIEW.globalSettings.refreshStrategy, mode: "manual_only" },
            pricingMode: "standard",
          },
        },
      },
    };
    const { backend } = createBackend(mixedOverview);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("ai-more-menu")).toBeTruthy();
    });
    fireEvent.click(screen.getByTestId("ai-more-menu"));
    expect(screen.getByTestId("ai-open-refresh-strategy").textContent).toContain("多策略");
  });

  it("requires confirmation before restarting client from overview card", async () => {
    const { backend, callMock } = createBackend();
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("overview-restart-alpha")).toBeTruthy();
    });
    fireEvent.click(screen.getByTestId("overview-restart-alpha"));
    expect(callMock).not.toHaveBeenCalledWith("ai.restartClient", expect.anything());
    expect(screen.getByText("重启 Alpha AI 客户端")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "确认重启" }));
    await waitFor(() => {
      expect(callMock.mock.calls.some(([m, p]) => m === "ai.restartClient" && (p as { platform?: string })?.platform === "alpha")).toBe(true);
    });
  });

  it("prioritizes quota valueText over resetHint and deduplicates resetHint in overview search rows", () => {
    const richOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      platforms: [
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          accounts: [
            {
              ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!,
              resetHint: "5h 92% · 7d 68%",
              quotaChips: [
                { label: "5h", percentage: 92, valueText: "92%", resetHint: "4h32m" },
                { label: "7d", percentage: 68, valueText: "68%", resetHint: "2d" },
              ],
            },
          ],
        },
      ],
    };
    const rows = buildOverviewSearchRows(richOverview, "alice", new Map(), false, true);
    expect(rows).toHaveLength(1);
    expect(rows[0]!.quotaSummary).toBe("5h 92% · 7d 68%");
    expect(rows[0]!.resetHint).toBeUndefined();
  });

  it("renders concise card footer text on dashboard overview cards", async () => {
    const { backend } = createBackend();
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );
    const enterBtn = await screen.findByTestId("overview-enter-alpha");
    expect(enterBtn.textContent).toBe("进入工作台");
  });

  it("shows a single primary add entry and neutral not-added badge on empty platform cards", async () => {
    const emptyOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      totalAccounts: 0,
      healthyAccounts: 0,
      abnormalAccounts: 0,
      platforms: [
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          activeAccountId: "",
          summary: { platform: "alpha", total: 0, healthy: 0, abnormal: 0 },
          client: {
            platform: "alpha",
            displayName: "Alpha AI",
            detected: true,
            running: false,
            clientExeExists: true,
            diskMatched: true,
          },
          accounts: [],
        },
      ],
    };
    const { backend } = createBackend(emptyOverview);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: createStatefulTraceManager() }}>
        <AIRuntimeProvider>
          <AIOverviewPage />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    const card = await screen.findByTestId("overview-card-alpha");
    expect(card.getAttribute("data-empty")).toBe("true");
    expect(card.textContent).toContain("未添加");
    expect(card.textContent).not.toContain("已对账");
    expect(card.textContent).not.toContain("推荐切换");
    expect(within(card).queryByTestId("overview-restart-alpha")).toBeNull();
    expect(within(card).getByRole("button", { name: "添加" })).toBeTruthy();

    // 验证宽屏弹性搜索框（无 max-w-[440px] 封顶）与 800×680 双列网格约束
    const searchBox = screen.getByTestId("ai-search-box");
    expect(searchBox.className).toContain("flex-1");
    expect(searchBox.className).toContain("max-w-none");
    expect(searchBox.className).not.toContain("max-w-[440px]");
    expect(searchBox.className).not.toContain("sm:flex-none");
    expect(searchBox.className).not.toContain("xl:w-[216px]");
    const addBtn = within(card).getByRole("button", { name: "添加" });
    expect(addBtn.getAttribute("style")).toContain("var(--motehalo-border)");
    expect(card.className).toContain("min-h-[176px]");
    const grid = screen.getByTestId("aihub-dashboard-grid");
    expect(grid.style.gridTemplateColumns).toBe("repeat(auto-fit, minmax(264px, 1fr))");
  });
});
