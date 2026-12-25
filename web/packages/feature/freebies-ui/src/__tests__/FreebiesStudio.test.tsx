import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { NavigationProvider, type NavigationContextValue } from "@motehalo/core-navigation";
import { OperationTraceManager } from "@motehalo/core-persistence";
import { FreebiesPage } from "../FreebiesPage";
import { freebiesFeatureManifest } from "../manifest";
import { RadarOfferCard } from "../studios/RadarStudioParts";
import type { FreebiesSnapshot } from "../types";

const MOCK_SNAPSHOT: FreebiesSnapshot = {
  overview: {
    date: "2026-12-07",
    aiPlatforms: [
      {
        platformId: "plat-a",
        displayName: "测试平台 A",
        shortName: "A",
        totalAccounts: 2,
        checkedInTodayCount: 1,
        pendingCount: 1,
        lastMessage: "成功 1 · 已签 0 · 失败 0",
      },
    ],
    totalAllAccounts: 2,
    doneAllToday: 1,
    pendingAllToday: 1,
    activeOffersCount: 2,
    newOffersCount: 1,
    expiringOffersCount: 0,
    totalCnyValue: 10.5,
    vaultKeysCount: 1,
    vaultHealthyCount: 1,
    vaultExpiringCount: 0,
  },
  policy: {
    autoRefreshFeedHours: 6,
  },
  feeds: [
    {
      id: "aihot-free-tokens",
      name: "AIHOT · Token 羊毛清单",
      kind: "aihot_md",
      url: "https://aihot.news/free-tokens.md",
      enabled: true,
      builtIn: true,
      cooldownMin: 60,
      attributionUrl: "https://aihot.news/free-tokens",
      itemCount: 2,
      updatedAt: Date.now(),
    },
  ],
  offers: [
    {
      id: "off_1",
      feedId: "aihot-free-tokens",
      category: "daily",
      title: "测试公益每日签到领 100 积分",
      provider: "TestProvider",
      valueText: "≈¥0.5",
      cnyValue: 0.5,
      howToClaim: "每日手动前往官网领取",
      usableModels: "DeepSeek V4",
      thresholds: ["限产品内使用"],
      validityText: "长期有效",
      claimUrl: "https://example.com/checkin",
      diffStatus: "new",
      expiringSoon: false,
      firstSeenAt: Date.now(),
      lastSeenAt: Date.now(),
      trackStatus: "none",
      starred: false,
    },
    {
      id: "off_2",
      feedId: "aihot-free-tokens",
      category: "monthly",
      title: "每月 10 元免费 API 抵扣券",
      provider: "CloudB",
      valueText: "¥10",
      cnyValue: 10,
      howToClaim: "每月 1 日自动发放",
      usableModels: "Qwen4",
      thresholds: ["要实名"],
      validityText: "当月有效",
      claimUrl: "https://example.com/coupon",
      diffStatus: "",
      expiringSoon: false,
      firstSeenAt: Date.now(),
      lastSeenAt: Date.now(),
      trackStatus: "none",
      starred: false,
    },
  ],
  vaultKeys: [
    {
      id: "vkey_1",
      name: "OpenRouter 免费档",
      provider: "OpenRouter",
      apiStyle: "openai",
      baseUrl: "https://openrouter.ai/api/v1",
      keyMask: "sk-or-••••abcd",
      hasKey: true,
      freeModels: ["deepseek/deepseek-v4:free"],
      expiringSoon: false,
      status: "healthy",
      lastLatencyMs: 88,
      lastModelsCount: 15,
      createdAt: Date.now(),
      updatedAt: Date.now(),
    },
  ],
  proxies: [],
  updatedAtMs: Date.now(),
};

function createMockEnv(callSpy: ReturnType<typeof vi.fn>): AppEnvironment {
  const backend = {
    call: callSpy,
    subscribe: vi.fn(() => () => {}),
    close: vi.fn(),
  } as unknown as AppEnvironment["backend"];
  const traceManager = new OperationTraceManager({ backend });
  return { backend, traceManager };
}

function createMockNav(): NavigationContextValue {
  return {
    activeRoute: "freebies",
    navigate: vi.fn(),
    highlightEngineId: null,
    clearHighlightEngine: vi.fn(),
    openCommandPalette: vi.fn(),
    pendingRelay: null,
    relayToWorkshop: vi.fn(),
    consumeRelay: vi.fn(() => null),
  };
}

function installMemoryLocalStorage() {
  const store = new Map<string, string>();
  const mockStorage: Storage = {
    get length() {
      return store.size;
    },
    clear: () => store.clear(),
    getItem: (key: string) => store.get(key) ?? null,
    key: (index: number) => Array.from(store.keys())[index] ?? null,
    removeItem: (key: string) => {
      store.delete(key);
    },
    setItem: (key: string, value: string) => {
      store.set(key, String(value));
    },
  };
  Object.defineProperty(window, "localStorage", { value: mockStorage, configurable: true });
}

describe("freebies-ui", () => {
  beforeEach(() => {
    installMemoryLocalStorage();
  });
  it("registers standalone freebies manifest pinned in bottom system tools group", () => {
    expect(freebiesFeatureManifest.id).toBe("freebies");
    expect(freebiesFeatureManifest.route.label).toBe("羊毛雷达");
    expect(freebiesFeatureManifest.route.pinPlacement).toBe("bottom");
    expect(freebiesFeatureManifest.defaultPinned).toBe(true);
    expect(freebiesFeatureManifest.commandEntries?.length).toBe(4);
  });

  it("renders all 4 studios cleanly and supports switching tabs and triggering AI platform checkins", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "freebies.snapshot") return MOCK_SNAPSHOT;
      if (method === "freebies.runAllDueCheckins") {
        return { triggeredPlatforms: 1, totalAccounts: 2, doneToday: 2, pendingToday: 0 };
      }
      if (method === "freebies.triggerAICheckinAll") {
        return MOCK_SNAPSHOT.overview.aiPlatforms[0];
      }
      if (method === "freebies.probeVaultKey") return MOCK_SNAPSHOT.vaultKeys[0];
      return { ok: true };
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider value={createMockNav()}>
          <MoteHaloOverlayProvider>
            <FreebiesPage />
          </MoteHaloOverlayProvider>
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("freebies-overview-studio")).toBeTruthy();
      expect(screen.getByText("测试平台 A")).toBeTruthy();
    });

    // 切换到全网羊毛雷达
    fireEvent.click(screen.getByTestId("freebies-item-radar"));
    await waitFor(() => {
      expect(screen.getByTestId("freebies-radar-studio")).toBeTruthy();
      expect(screen.getByText("测试公益每日签到领 100 积分")).toBeTruthy();
    });
    const radarAllPill = screen.getByRole("button", { name: /^全部/ });
    expect(radarAllPill.parentElement?.className).toContain("rounded-[14px]");
    expect(radarAllPill.parentElement?.className).toContain("flex-wrap");
    expect(radarAllPill.parentElement?.className).not.toContain("flex-nowrap");
    expect(radarAllPill.parentElement?.className).not.toContain("overflow-x-auto");

    // 切换到免费 Key 保险箱
    fireEvent.click(screen.getByTestId("freebies-item-vault"));
    await waitFor(() => {
      expect(screen.getByTestId("freebies-vault-studio")).toBeTruthy();
      expect(screen.getByText("OpenRouter 免费档")).toBeTruthy();
      expect(screen.getByText("sk-or-••••abcd")).toBeTruthy();
    });

    // 切换到同步与代理池
    fireEvent.click(screen.getByTestId("freebies-item-policy"));
    await waitFor(() => {
      expect(screen.getByTestId("freebies-policy-studio")).toBeTruthy();
      expect(screen.getByText("全网羊毛情报自动同步")).toBeTruthy();
    });
  });

  it("supports inline vault key provider picking and offer-to-vault handoff", async () => {
    const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "freebies.snapshot") return MOCK_SNAPSHOT;
      if (method === "freebies.smartImportVaultKey") {
        if (!params?.overrideBaseUrl) {
          return {
            status: "needs_base_url",
            detectedKeyMask: "sk-ge••••ef",
            message: "请点选所属平台",
            suggestedProviders: [
              { id: "siliconflow", name: "硅基流动", baseUrl: "https://api.siliconflow.cn/v1", apiStyle: "openai" },
            ],
          };
        }
        return {
          status: "saved",
          key: MOCK_SNAPSHOT.vaultKeys[0],
          message: "已收纳硅基流动",
        };
      }
      return { ok: true };
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider value={createMockNav()}>
          <MoteHaloOverlayProvider>
            <FreebiesPage />
          </MoteHaloOverlayProvider>
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByTestId("freebies-overview-studio")).toBeTruthy());

    // 免费 Key 保险箱：贴通用 sk- 不弹大表单，就地展开一步平台选择条
    fireEvent.click(screen.getByTestId("freebies-item-vault"));
    await waitFor(() => expect(screen.getByTestId("freebies-smart-key-input")).toBeTruthy());
    fireEvent.change(screen.getByTestId("freebies-smart-key-input"), {
      target: { value: "sk-generic1234567890abcdef" },
    });
    fireEvent.click(screen.getByTestId("freebies-smart-key-submit"));
    await waitFor(() => {
      expect(screen.getByTestId("freebies-provider-pick-strip")).toBeTruthy();
      expect(screen.getByText("硅基流动")).toBeTruthy();
    });
    fireEvent.click(screen.getByText("硅基流动"));
    await waitFor(() => {
      expect(screen.queryByTestId("freebies-provider-pick-strip")).toBeNull();
    });
  });

  it("gracefully falls back from legacy persisted tasks tab and renders cleanly while snapshot is null", async () => {
    const pendingSnapshot = new Promise<FreebiesSnapshot>(() => {});
    const callSpy = vi.fn(async (method: string) => {
      if (method === "freebies.snapshot") return pendingSnapshot;
      return { ok: true };
    });

    const env = createMockEnv(callSpy);
    env.traceManager.set("freebies.active_tool", "tasks");

    render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider value={createMockNav()}>
          <MoteHaloOverlayProvider>
            <FreebiesPage />
          </MoteHaloOverlayProvider>
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    // 历史遗留 freebies.active_tool=tasks 平滑回落至 overview，不白屏、不触发 ErrorBoundary
    expect(screen.queryByTestId("motehalo-error-boundary-fallback")).toBeNull();
    fireEvent.click(screen.getByTestId("freebies-item-radar"));
    expect(screen.getByTestId("freebies-radar-studio")).toBeTruthy();
    fireEvent.click(screen.getByTestId("freebies-item-vault"));
    expect(screen.getByTestId("freebies-vault-studio")).toBeTruthy();
    fireEvent.click(screen.getByTestId("freebies-item-policy"));
    expect(screen.getByTestId("freebies-policy-studio")).toBeTruthy();
    fireEvent.click(screen.getByTestId("freebies-item-overview"));
    expect(screen.queryByTestId("motehalo-error-boundary-fallback")).toBeNull();
  });

  it("handles sparse/null fields in snapshot without crashing any studio", async () => {
    const sparseSnapshot = {
      ...MOCK_SNAPSHOT,
      feeds: null,
      proxies: null,
      offers: [
        {
          ...MOCK_SNAPSHOT.offers[0],
          category: "unknown_cat",
          thresholds: null,
        },
      ],
      vaultKeys: [
        {
          ...MOCK_SNAPSHOT.vaultKeys[0],
          status: "unexpected_status",
          freeModels: null,
        },
      ],
    } as unknown as FreebiesSnapshot;

    const callSpy = vi.fn(async (method: string) => {
      if (method === "freebies.snapshot") return sparseSnapshot;
      return { ok: true };
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider value={createMockNav()}>
          <MoteHaloOverlayProvider>
            <FreebiesPage />
          </MoteHaloOverlayProvider>
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByTestId("freebies-overview-studio")).toBeTruthy());
    fireEvent.click(screen.getByTestId("freebies-item-radar"));
    await waitFor(() => expect(screen.getByTestId("freebies-radar-studio")).toBeTruthy());
    fireEvent.click(screen.getByTestId("freebies-item-vault"));
    await waitFor(() => expect(screen.getByTestId("freebies-vault-studio")).toBeTruthy());
    fireEvent.click(screen.getByTestId("freebies-item-policy"));
    await waitFor(() => expect(screen.getByTestId("freebies-policy-studio")).toBeTruthy());
    expect(screen.queryByTestId("motehalo-error-boundary-fallback")).toBeNull();
  });

  it("allows clearing and typing multi-digit sync hours in PolicyProxyStudio before saving", async () => {
    const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "freebies.snapshot") return MOCK_SNAPSHOT;
      if (method === "freebies.updatePolicy") {
        return { ...MOCK_SNAPSHOT, policy: params };
      }
      return { ok: true };
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider value={createMockNav()}>
          <MoteHaloOverlayProvider>
            <FreebiesPage />
          </MoteHaloOverlayProvider>
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByTestId("freebies-overview-studio")).toBeTruthy());
    fireEvent.click(screen.getByTestId("freebies-item-policy"));
    const input = (await screen.findByLabelText("同步周期（小时）")) as HTMLInputElement;
    expect(input.value).toBe("6");

    // 清空不应被强行重置为 6，允许连续输入 12
    fireEvent.change(input, { target: { value: "" } });
    expect(input.value).toBe("");
    fireEvent.change(input, { target: { value: "12" } });
    expect(input.value).toBe("12");

    fireEvent.click(screen.getByRole("button", { name: "保存" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("freebies.updatePolicy", { autoRefreshFeedHours: 12 });
    });
  });

  it("renders proxy lastError separately and displays disabled badge with opacity-65 and edit action", async () => {
    const longError = "dial tcp 127.0.0.1:7890: connectex: No connection could be made because the target machine actively refused it.";
    const proxySnapshot: FreebiesSnapshot = {
      ...MOCK_SNAPSHOT,
      proxies: [
        {
          id: "px_err",
          name: "超长代理节点名称用于验证单行截断不穿模不覆盖右侧操作按钮",
          scheme: "socks5h",
          host: "very-long-proxy-hostname.internal.example.com",
          port: 10808,
          hasPassword: true,
          enabled: false,
          lastError: longError,
          createdAt: Date.now(),
          updatedAt: Date.now(),
        },
      ],
    };
    const callSpy = vi.fn(async (method: string) => {
      if (method === "freebies.snapshot") return proxySnapshot;
      return { ok: true };
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider value={createMockNav()}>
          <MoteHaloOverlayProvider>
            <FreebiesPage />
          </MoteHaloOverlayProvider>
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByTestId("freebies-overview-studio")).toBeTruthy());
    fireEvent.click(screen.getByTestId("freebies-item-policy"));

    const row = await screen.findByTestId("freebies-proxy-row-px_err");
    expect(row.getAttribute("data-disabled")).toBe("true");
    expect(row.className).toContain("opacity-65");

    expect(within(row).getByText("已停用")).toBeTruthy();

    const errBlock = screen.getByTestId("freebies-proxy-error-px_err");
    expect(errBlock.textContent).toBe(longError);
    expect(errBlock.className).toContain("w-full");
    expect(errBlock.className).toContain("line-clamp-2");
    expect(errBlock.getAttribute("title")).toBe(longError);

    expect(screen.getByRole("button", { name: /编辑代理/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /删除代理/ })).toBeTruthy();
  });

  it("unifies all 5 RadarOfferCard action buttons to h-6", () => {
    const { container } = render(
      <RadarOfferCard
        offer={{
          ...MOCK_SNAPSHOT.offers[0],
          id: "off_manual_1",
          feedId: "manual",
          title: "SuperLongOfferTitleWithoutAnySpacesToVerifyWrapBehavior1234567890",
        }}
        onToggleStar={vi.fn()}
        onCycleTrack={vi.fn()}
        onDeleteCustom={vi.fn()}
        onCreateVaultKey={vi.fn()}
        onOpenExternal={vi.fn()}
      />,
    );
    const footer = container.querySelector(".border-t");
    expect(footer).not.toBeNull();
    const buttons = Array.from(footer!.querySelectorAll("button"));
    expect(buttons.length).toBe(5);
    for (const btn of buttons) {
      expect(btn.className).toContain("h-6");
      expect(btn.className).not.toContain("h-7");
    }
    const heading = container.querySelector("h3");
    expect(heading?.className).toContain("break-words");
    for (const btn of buttons) {
      if (btn.textContent?.includes("忽略") || btn.textContent?.includes("领并存 Key")) {
        expect(btn.getAttribute("style")).toContain("var(--motehalo-border)");
      }
    }
  });

  it("renders mobileNav tabs, formats thousand-separated CNY values, and avoids xl:col-span-2 stretching on odd platform cards", async () => {
    const richSnap: FreebiesSnapshot = {
      ...MOCK_SNAPSHOT,
      overview: {
        ...MOCK_SNAPSHOT.overview,
        totalCnyValue: 1107.8,
        aiPlatforms: [
          ...MOCK_SNAPSHOT.overview.aiPlatforms,
          { platformId: "plat-b", displayName: "平台 B", shortName: "B", totalAccounts: 1, checkedInTodayCount: 1, pendingCount: 0 },
          { platformId: "plat-c", displayName: "平台 C", shortName: "C", totalAccounts: 1, checkedInTodayCount: 0, pendingCount: 1 },
        ],
      },
    };
    const callSpy = vi.fn(async (method: string) => (method === "freebies.snapshot" ? richSnap : { ok: true }));
    const env = createMockEnv(callSpy);
    const { container } = render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider value={createMockNav()}>
          <MoteHaloOverlayProvider>
            <FreebiesPage />
          </MoteHaloOverlayProvider>
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByTestId("freebies-overview-studio")).toBeTruthy());
    expect(screen.getByTestId("split-workbench-mobile-nav")).toBeTruthy();
    expect(screen.getByText("≈¥1,107.8")).toBeTruthy();
    expect(container.innerHTML).not.toContain("xl:col-span-2");
    expect(freebiesFeatureManifest.route.shortLabel).toBe("羊毛雷达");

    fireEvent.click(screen.getByTestId("freebies-mobile-item-radar"));
    await waitFor(() => expect(screen.getByTestId("freebies-radar-studio")).toBeTruthy());
    expect(screen.getByTestId("freebies-radar-studio").innerHTML).not.toContain("overflow-x-auto");
  });
});
