import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import {
  AITraceKeys,
  currentFirstTraceKey,
  registerAIPlatformPlugin,
  tabFilterTraceKey,
  unregisterAIPlatformPlugin,
  type OverviewSnapshot,
} from "@motehalo/ai-sdk";
import { TaskbarQuickSwitcherPopover } from "../popover/TaskbarQuickSwitcherPopover";
import { PopoverPlatformHeader } from "../popover/PopoverPlatformHeader";
import type { PlatformDescriptor } from "@motehalo/ai-sdk";

afterEach(() => {
  cleanup();
  unregisterAIPlatformPlugin("beta");
});

const MOCK_OVERVIEW: OverviewSnapshot = {
  revision: 1,
  catalog: [
    {
      id: "beta",
      displayName: "Beta AI",
      shortName: "Beta",
      microCode: "BT",
      brandColorLight: "#059669",
      brandColorDark: "#34D399",
      glyphKind: "beta",
      subtitle: "测试平台 Beta",
      order: 1,
      defaultPinned: true,
      supportsOAuth: true,
      supportsCheckin: false,
      supportsUsage: false,
      supportsLive: false,
      supportsMulti: false,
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
        id: "beta",
        displayName: "Beta AI",
        shortName: "Beta",
        microCode: "BT",
        brandColorLight: "#059669",
        brandColorDark: "#34D399",
        glyphKind: "beta",
        subtitle: "测试平台 Beta",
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
      activeAccountId: "b-1",
      summary: { platform: "beta", total: 1, healthy: 1, abnormal: 0 },
      client: {
        platform: "beta",
        displayName: "Beta AI",
        detected: true,
        running: false,
        clientExeExists: true,
        diskMatched: true,
      },
      accounts: [
        {
          id: "b-1",
          platform: "beta",
          title: "bob@beta.dev",
          planLabel: "Max",
          tierKey: "max",
          health: "healthy",
          score: 80,
          remainingPct: 80,
          primaryMetric: "80%",
          searchHaystack: "bob@beta.dev",
          canRefresh: true,
          canSwitch: true,
          canCheckin: false,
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

describe("TaskbarQuickSwitcherPopover", () => {
  it("renders dynamic platform switcher and accounts", async () => {
    const backend = {
      call: vi.fn(async (method: string) => (method === "ai.getOverview" ? MOCK_OVERVIEW : {})),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const traceManager = { get: () => "", set: () => {}, subscribe: () => () => {} } as unknown as OperationTraceManager;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <TaskbarQuickSwitcherPopover />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("taskbar-quick-switcher-popover")).toBeTruthy();
      expect(screen.getByTestId("popover-tab-beta")).toBeTruthy();
      expect(screen.getByTestId("popover-account-b-1")).toBeTruthy();
    });
  });

  it("syncs ai.current_first=false from OperationTrace so higher-quota account orders before active", async () => {
    const multiOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      platforms: [
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          activeAccountId: "b-1",
          accounts: [
            {
              ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!,
              id: "b-1",
              title: "active-low@beta.dev",
              score: 30,
              remainingPct: 30,
              primaryMetric: "30%",
            },
            {
              ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!,
              id: "b-2",
              title: "standby-high@beta.dev",
              score: 95,
              remainingPct: 95,
              primaryMetric: "95%",
            },
          ],
        },
      ],
    };
    const backend = {
      call: vi.fn(async (method: string) => (method === "ai.getOverview" ? multiOverview : {})),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const traces: Record<string, string> = {
      [currentFirstTraceKey("beta")]: "false",
      [tabFilterTraceKey("beta")]: JSON.stringify({ sortBy: "quota_desc" }),
    };
    const traceManager = {
      get: (k: string) => traces[k] ?? "",
      set: () => {},
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <TaskbarQuickSwitcherPopover />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("popover-account-b-2")).toBeTruthy();
    });
    const buttons = screen.getAllByTestId(/^popover-account-/);
    expect(buttons.map((b) => b.getAttribute("data-testid"))).toEqual([
      "popover-account-b-2",
      "popover-account-b-1",
    ]);
  });

  it("shows per-account refresh loading on active card and matching rows and clears when finished", async () => {
    const multiOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      platforms: [
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          activeAccountId: "b-1",
          accounts: [
            {
              ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!,
              id: "b-1",
              title: "first@beta.dev",
              planLabel: "PRO",
            },
            {
              ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!,
              id: "b-2",
              title: "second@beta.dev",
              planLabel: "ULTRA",
            },
            {
              ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!,
              id: "b-3",
              title: "third@beta.dev",
              planLabel: "PRO",
            },
          ],
        },
      ],
    };

    const listeners = new Map<string, Set<(payload: unknown) => void>>();
    const emit = (event: string, payload: unknown) => {
      for (const fn of listeners.get(event) ?? []) {
        fn(payload);
      }
    };
    const callMock = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return multiOverview;
      if (method === "ai.refreshAll") return { taskId: "rf_test_1" };
      return {};
    });
    const backend = {
      call: callMock,
      subscribe: vi.fn((event: string, cb: (payload: unknown) => void) => {
        if (!listeners.has(event)) listeners.set(event, new Set());
        listeners.get(event)!.add(cb);
        return () => listeners.get(event)?.delete(cb);
      }),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const traceManager = {
      get: () => "",
      set: () => {},
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <TaskbarQuickSwitcherPopover />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("popover-account-b-3")).toBeTruthy();
    });

    expect(screen.queryByTestId("popover-active-refresh-spinner")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-1")).toBeNull();

    const refreshBtn = screen.getByTestId("popover-refresh-btn");
    fireEvent.click(refreshBtn);

    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("ai.refreshAll", {
        scope: "beta",
        force: true,
        visibleKeys: ["beta:b-1", "beta:b-2", "beta:b-3"],
      });
    });

    act(() => {
      emit("ai.progress", {
        taskId: "rf_test_1",
        kind: "refresh_all",
        status: "running",
        done: 0,
        total: 3,
        currentKey: "beta:b-1",
      });
    });

    expect(screen.getByTestId("popover-active-refresh-spinner")).toBeTruthy();
    expect(screen.getByTestId("popover-account-refreshing-b-1")).toBeTruthy();
    expect(screen.queryByTestId("popover-account-refreshing-b-2")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-3")).toBeNull();

    act(() => {
      emit("ai.progress", {
        taskId: "rf_test_1",
        kind: "refresh_all",
        status: "running",
        done: 1,
        total: 3,
        currentKey: "beta:b-2",
      });
    });

    expect(screen.queryByTestId("popover-active-refresh-spinner")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-1")).toBeNull();
    expect(screen.getByTestId("popover-account-refreshing-b-2")).toBeTruthy();
    expect(screen.queryByTestId("popover-account-refreshing-b-3")).toBeNull();

    act(() => {
      emit("ai.progress", {
        taskId: "rf_test_1",
        kind: "refresh_all",
        status: "completed",
        done: 3,
        total: 3,
        currentKey: "",
      });
    });

    expect(screen.queryByTestId("popover-active-refresh-spinner")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-1")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-2")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-3")).toBeNull();
    expect((screen.getByTestId("popover-refresh-btn") as HTMLButtonElement).disabled).toBe(false);
  });

  it("passes refreshing flag to plugin renderTaskbarFloatingBody and ignores non-refresh progress", async () => {
    registerAIPlatformPlugin({
      id: "beta",
      displayName: "Beta AI",
      shortName: "Beta",
      route: "beta",
      brandColorLight: "#059669",
      brandColorDark: "#34D399",
      order: 1,
      renderIcon: () => <span>B</span>,
      renderAccountCard: () => null,
      renderTaskbarFloatingBody: ({ account, refreshing }) => (
        <div data-testid="custom-floating-body">
          <span>{account.identity}</span>
          {refreshing && <span data-testid="popover-active-refresh-spinner">loading</span>}
        </div>
      ),
    });

    const envelopeOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      platforms: [
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          activeAccountId: "b-1",
          activeEnvelope: {
            id: "b-1",
            platform: "beta",
            identity: "bob@beta.dev",
            displayName: "Bob",
            priority: 1,
            status: "active",
            requiresReauth: false,
            hasCredentials: true,
            tags: [],
            projection: MOCK_OVERVIEW.platforms[0]!.accounts[0]!,
            createdAt: 1700000000000,
            lastUsedAt: 1700000000000,
            lastRefreshedAt: 1700000000000,
          },
        },
      ],
    };

    const listeners = new Map<string, Set<(payload: unknown) => void>>();
    const emit = (event: string, payload: unknown) => {
      for (const fn of listeners.get(event) ?? []) {
        fn(payload);
      }
    };
    const backend = {
      call: vi.fn(async (method: string) => (method === "ai.getOverview" ? envelopeOverview : {})),
      subscribe: vi.fn((event: string, cb: (payload: unknown) => void) => {
        if (!listeners.has(event)) listeners.set(event, new Set());
        listeners.get(event)!.add(cb);
        return () => listeners.get(event)?.delete(cb);
      }),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const traceManager = {
      get: () => "",
      set: () => {},
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <TaskbarQuickSwitcherPopover />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("custom-floating-body")).toBeTruthy();
    });

    act(() => {
      emit("ai.progress", {
        taskId: "chk_1",
        kind: "batch_checkin",
        status: "running",
        done: 0,
        total: 1,
        currentKey: "beta:b-1",
      });
    });
    expect(screen.queryByTestId("popover-active-refresh-spinner")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-1")).toBeNull();

    act(() => {
      emit("ai.progress", {
        taskId: "rf_2",
        kind: "refresh_all",
        status: "running",
        done: 0,
        total: 1,
        currentKey: "beta:b-1",
      });
    });
    expect(screen.getByTestId("popover-active-refresh-spinner")).toBeTruthy();
    expect(screen.getByTestId("popover-account-refreshing-b-1")).toBeTruthy();

    act(() => {
      emit("ai.progress", {
        taskId: "rf_2",
        kind: "refresh_all",
        status: "completed",
        done: 1,
        total: 1,
        currentKey: "",
      });
    });
    expect(screen.queryByTestId("popover-active-refresh-spinner")).toBeNull();
    expect(screen.queryByTestId("popover-account-refreshing-b-1")).toBeNull();
  });
});

function makeCatalog(ids: readonly string[]): PlatformDescriptor[] {
  return ids.map((id, idx) => ({
    id,
    displayName: id.toUpperCase(),
    shortName: id.toUpperCase(),
    microCode: id.slice(0, 2).toUpperCase(),
    brandColorLight: "#059669",
    brandColorDark: "#34D399",
    glyphKind: id,
    subtitle: "",
    order: idx + 1,
    defaultPinned: true,
    supportsOAuth: false,
    supportsCheckin: false,
    supportsUsage: false,
    supportsLive: false,
    supportsMulti: false,
    supportsWakeup: false,
  }));
}

describe("PopoverPlatformHeader", () => {
  it("auto-centers the active tab and reveals hidden tabs via scroll arrows and mouse wheel", () => {
    const ids = ["ag", "codex", "wb", "trae", "qoder", "kiro", "cursor"] as const;
    const catalog = makeCatalog(ids);
    const counts = Object.fromEntries(ids.map((id) => [id, 1]));

    const { rerender } = render(
      <PopoverPlatformHeader
        catalog={catalog}
        activePlatform="trae"
        pinnedPlatforms={ids}
        platformCounts={counts}
        refreshing={false}
        onSelectPlatform={() => {}}
        onTogglePlatformPinned={() => {}}
        onPinAllPlatforms={() => {}}
        onRefresh={() => {}}
        onOpenMainWindow={() => {}}
        onClose={() => {}}
      />,
    );

    const tablist = screen.getByRole("tablist", { name: "快捷切号平台切换" }) as HTMLDivElement;
    let currentScrollLeft = 0;
    Object.defineProperty(tablist, "clientWidth", { configurable: true, value: 180 });
    Object.defineProperty(tablist, "scrollWidth", { configurable: true, value: 420 });
    Object.defineProperty(tablist, "scrollLeft", {
      configurable: true,
      get: () => currentScrollLeft,
      set: (v: number) => {
        currentScrollLeft = v;
      },
    });
    const scrollToSpy = vi.fn((opts?: ScrollToOptions | number) => {
      if (typeof opts === "object" && opts !== null && typeof opts.left === "number") {
        currentScrollLeft = opts.left;
      }
    });
    tablist.scrollTo = scrollToSpy as unknown as typeof tablist.scrollTo;

    ids.forEach((id, idx) => {
      const btn = screen.getByTestId(`popover-tab-${id}`);
      Object.defineProperty(btn, "offsetLeft", { configurable: true, value: idx * 60 });
      Object.defineProperty(btn, "offsetWidth", { configurable: true, value: 56 });
    });

    // Switch to trae (offsetLeft=180, width=56 -> center=208 -> scrollLeft = 208 - 90 = 118)
    rerender(
      <PopoverPlatformHeader
        catalog={catalog}
        activePlatform="qoder"
        pinnedPlatforms={ids}
        platformCounts={counts}
        refreshing={false}
        onSelectPlatform={() => {}}
        onTogglePlatformPinned={() => {}}
        onPinAllPlatforms={() => {}}
        onRefresh={() => {}}
        onOpenMainWindow={() => {}}
        onClose={() => {}}
      />,
    );

    // qoder: offsetLeft=240, width=56 -> center=268 -> targetLeft = 268 - 90 = 178
    expect(scrollToSpy).toHaveBeenCalled();
    expect(currentScrollLeft).toBe(178);
    expect(screen.getByTestId("popover-tabs-scroll-left")).toBeTruthy();
    expect(screen.getByTestId("popover-tabs-scroll-right")).toBeTruthy();

    // Clicking left arrow scrolls backward
    fireEvent.click(screen.getByTestId("popover-tabs-scroll-left"));
    expect(currentScrollLeft).toBeLessThan(178);

    // Clicking right arrow scrolls forward
    const afterLeft = currentScrollLeft;
    fireEvent.click(screen.getByTestId("popover-tabs-scroll-right"));
    expect(currentScrollLeft).toBeGreaterThan(afterLeft);

    // Vertical mouse wheel scrolls tablist horizontally
    const beforeWheel = currentScrollLeft;
    fireEvent.wheel(tablist, { deltaY: -40 });
    expect(currentScrollLeft).toBe(beforeWheel - 40);
  });

  it("restores last selected platform tab from OperationTrace and persists tab switches", async () => {
    const alphaDesc: PlatformDescriptor = {
      ...MOCK_OVERVIEW.catalog[0]!,
      id: "alpha",
      displayName: "Alpha AI",
      shortName: "Alpha",
      microCode: "AL",
      order: 1,
    };
    const betaDesc: PlatformDescriptor = {
      ...MOCK_OVERVIEW.catalog[0]!,
      id: "beta",
      displayName: "Beta AI",
      shortName: "Beta",
      microCode: "BT",
      order: 2,
    };
    const twoPlatOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      catalog: [alphaDesc, betaDesc],
      platforms: [
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          descriptor: alphaDesc,
          summary: { ...MOCK_OVERVIEW.platforms[0]!.summary, platform: "alpha" },
          accounts: [
            { ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!, id: "a-1", platform: "alpha", title: "alpha@dev" },
          ],
        },
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          descriptor: betaDesc,
          summary: { ...MOCK_OVERVIEW.platforms[0]!.summary, platform: "beta" },
          accounts: [
            { ...MOCK_OVERVIEW.platforms[0]!.accounts[0]!, id: "b-1", platform: "beta", title: "beta@dev" },
          ],
        },
      ],
    };

    const call = vi.fn(async (method: string) => (method === "ai.getOverview" ? twoPlatOverview : { ok: true }));
    const backend = {
      call,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    const traces: Record<string, string> = {
      [AITraceKeys.aiTaskbarActivePlatform]: "beta",
      "shell.pinned_routes": "alpha,beta",
    };
    const setSpy = vi.fn((k: string, v: string) => {
      traces[k] = v;
    });
    const flushSpy = vi.fn();
    const traceManager = {
      get: (k: string) => traces[k] ?? "",
      set: setSpy,
      flush: flushSpy,
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <TaskbarQuickSwitcherPopover />
      </AppEnvironmentProvider>,
    );

    // 应直接恢复为持久化的 beta，而不是默认第一个 alpha
    await waitFor(() => {
      expect(screen.getByTestId("popover-account-b-1")).toBeTruthy();
    });

    // 切换到 alpha 后应同步写入 traceManager + flush + RPC
    fireEvent.click(screen.getByTestId("popover-tab-alpha"));
    expect(setSpy).toHaveBeenCalledWith(AITraceKeys.aiTaskbarActivePlatform, "alpha");
    expect(flushSpy).toHaveBeenCalledWith({ keepalive: true });
    expect(call).toHaveBeenCalledWith("ai.setTaskbarPopoverPlatform", { platform: "alpha" });
    expect(document.title).toBe("MoteHalo · 快捷切号");
  });

  it("renders unified zero-account card without misleading click-to-switch header and focuses main window", async () => {
    const emptyOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      totalAccounts: 0,
      healthyAccounts: 0,
      platforms: [
        {
          ...MOCK_OVERVIEW.platforms[0]!,
          activeAccountId: "",
          summary: { platform: "beta", total: 0, healthy: 0, abnormal: 0 },
          accounts: [],
        },
      ],
    };
    const call = vi.fn(async (method: string) => (method === "ai.getOverview" ? emptyOverview : { ok: true }));
    const backend = {
      call,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const traceManager = {
      get: () => "",
      set: vi.fn(),
      flush: vi.fn(),
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <TaskbarQuickSwitcherPopover />
      </AppEnvironmentProvider>,
    );

    const zeroCard = await screen.findByTestId("popover-zero-account-card");
    expect(zeroCard).toBeTruthy();
    expect(screen.queryByText("点击账号立即切换")).toBeNull();
    const hint = screen.getByText("前往主窗口导入或登录后，即可在此切号并查看余量。");
    expect(hint.className).toContain("text-pretty");
    fireEvent.click(screen.getByTestId("popover-open-main-add"));
    expect(call).toHaveBeenCalledWith("ai.focusMainWindow", { platform: "beta" });
  });
});
