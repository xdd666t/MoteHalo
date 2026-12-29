import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import { OperationTraceManager } from "@motehalo/core-persistence";
import type { PlatformSnapshot } from "@motehalo/ai-sdk";
import { AIStoreBoundary } from "@motehalo/ai-workbench";
import { CodexAccountCard } from "../components/CodexAccountCard";
import { CodexRevProxyCard } from "../revproxy/CodexRevProxyCard";
import { CodexRevProxyHost, CodexRevProxyPopoverEntry, CodexRevProxyMoreMenuItem } from "../revproxy/CodexRevProxyHost";
import { RequestRow } from "../revproxy/tabs/RequestRow";
import type { CodexRevProxySnapshot } from "../revproxy/types";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";

const createdTraceManagers: OperationTraceManager[] = [];

afterEach(() => {
  cleanup();
  while (createdTraceManagers.length > 0) {
    createdTraceManagers.pop()?.dispose();
  }
  window.localStorage?.clear();
});

function makeMockRevProxySnapshot(overrides: Partial<CodexRevProxySnapshot> = {}): CodexRevProxySnapshot {
  return {
    running: false,
    activeMode: false,
    uptimeSec: 0,
    listenAddr: "127.0.0.1:8317",
    baseUrl: "http://127.0.0.1:8317/v1",
    active: [],
    watchdog: { crashCount: 0, restartCount: 0, reloadCount: 0, circuitOpen: false },
    config: {
      clients: [{ id: "default", name: "Codex · 默认", enabled: true }],
      advanced: true,
      independent: false,
      options: {
        affinity: false,
        minutes: 60,
        inherit: true,
        retries: 3,
        wait: 20,
        sse: 0,
        keepAlive: 0,
        tls: 0,
        weights: {},
        priorities: {},
        quotaAware: true,
        lowQuotaThreshold: 10,
        hardProtectLowQuota: false,
        upstreamWebSockets: false,
        modelAliases: {},
      },
      poolPolicy: { mode: "manual", autoIsolateAbnormal: true },
      port: 8317,
      routingStrategy: "fill-first",
      whitelistAccountIds: ["acc-1"],
      boundOAuthAccountId: "acc-1",
      autoRestartCodex: true,
      syncWsl: false,
      apiKeyMasked: "sk-motehalo-••••9999",
      baseUrl: "http://127.0.0.1:8317/v1",
    },
    boundOAuth: {
      accountId: "acc-1",
      email: "alice@example.com",
      workspaceName: "Alice Workspace",
      planType: "PLUS",
      status: "healthy",
      inPool: true,
    },
    engine: {
      installed: true,
      binaryPath: "D:\\motehalo\\engine\\cli-proxy-api.exe",
      source: "managed",
      version: "v8.1.28",
      latestVersion: "v8.1.28",
      updateAvailable: false,
      downloading: false,
      downloadPercent: 100,
    },
    poolQuota: {
      totalCount: 1,
      healthyCount: 1,
      cooldownCount: 0,
      abnormalCount: 0,
      unknownCount: 0,
      protectedCount: 0,
      hasHourly: true,
      hourlyTotalPct: 86,
      hourlySamples: 1,
      weeklySamples: 1,
      hourlyAvailable: 86,
      weeklyAvailable: 92,
      hasWeekly: true,
      weeklyTotalPct: 92,
    },
    stats: {
      totalRequests: 24,
      successRequests: 23,
      errorRequests: 1,
      canceledRequests: 0,
      successRatePct: 95.8,
      totalTokens: 145_000,
      inputTokens: 110_000,
      outputTokens: 35_000,
      cachedTokens: 66_000,
      cacheHitRatePct: 60,
      estimatedCostUsd: 1.42,
      avgLatencyMs: 620,
      todayRequests: 12,
      todayTokens: 80_000,
      todayCostUsd: 0.78,
    },
    poolAccounts: [
      {
        accountId: "acc-1",
        email: "alice@example.com",
        workspaceName: "Alice Workspace",
        planType: "PLUS",
        whitelisted: true,
        eligible: true,
        health: "healthy",
        hasHourly: true,
        hourlyPct: 86,
        hasWeekly: true,
        weeklyPct: 92,
        requests: 24,
        errors: 1,
        totalTokens: 145_000,
        inputTokens: 110_000,
        outputTokens: 35_000,
        cachedTokens: 66_000,
        estimatedCostUsd: 1.42,
      },
    ],
    modelStats: [
      {
        model: "gpt-5.4",
        requests: 24,
        errors: 1,
        totalTokens: 145_000,
        inputTokens: 110_000,
        outputTokens: 35_000,
        cachedTokens: 66_000,
        estimatedCostUsd: 1.42,
        avgLatencyMs: 620,
      },
    ],
    recentProcessLogs: ["CLIProxyAPI listening on 127.0.0.1:18317"],
    updatedAtMs: Date.now(),
    ...overrides,
  };
}

function makeEnv(snap: CodexRevProxySnapshot) {
  const callSpy = vi.fn(async (method: string): Promise<unknown> => {
    if (method === "ai.getOverview" || method === "ai.overview") {
      return {
        revision: 1,
        catalog: [],
        globalSettings: { privacyMode: false },
        platforms: [],
        totalAccounts: 0,
        healthyAccounts: 0,
        abnormalAccounts: 0,
        detectedClients: 0,
        recycledCount: 0,
        updatedAtMs: Date.now(),
      };
    }
    if (method === "codex.revproxyStatus") return snap;
    if (method === "codex.revproxySwitchAndStart") return { ...snap, running: true, activeMode: true };
    if (method === "codex.revproxyLogs") {
      return {
        items: [
          {
            id: "req-1",
            timestampMs: Date.now(),
            method: "POST",
            path: "/v1/responses",
            model: "gpt-5.4",
            accountId: "acc-1",
            accountLabel: "alice@example.com",
            statusCode: 200,
            outcome: "ok",
            latencyMs: 540,
            inputTokens: 1000,
            outputTokens: 200,
            cachedTokens: 500,
            totalTokens: 1200,
            estimatedCostUsd: 0.02,
            stream: true,
          },
        ],
        total: 1,
        hasMore: false,
      };
    }
    return { ok: true };
  });

  const listeners = new Set<() => void>();
  const backend = {
    call: callSpy,
    subscribe: vi.fn((topic: string, callback: () => void) => {
      if (topic === "codex.revproxy.updated") listeners.add(callback);
      return () => listeners.delete(callback);
    }),
  } as unknown as BackendClient;

  const traceManager = new OperationTraceManager({
    backend: { call: vi.fn().mockResolvedValue({}) },
  });
  createdTraceManagers.push(traceManager);

  return {
    callSpy,
    notifyProxy: () => listeners.forEach((fn) => fn()),
    traceManager,
    env: {
      backend,
      traceManager,
      isDesktop: true,
      openExternal: vi.fn(),
    },
  };
}

const dummySnapshot = {
  platform: "codex",
  revision: 1,
  activeAccountId: "",
  accounts: [],
  groups: [],
  tags: [],
  instances: [],
  wakeupTasks: [],
  platformSettings: {},
  globalSettings: { privacyMode: false },
  proxyProfiles: [],
  fingerprintProfiles: [],
  accountProxies: {},
  accountFingerprints: {},
  updatedAtMs: Date.now(),
  descriptor: { id: "codex", displayName: "Codex", shortName: "Codex" },
  summary: { total: 0, healthy: 0, abnormal: 0 },
  client: { platform: "codex", displayName: "Codex", detected: true, running: false },
} as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>;

describe("CodexRevProxy UI", () => {
  it("shows the combined pool quotas in the taskbar shortcut and opens the service window", async () => {
    const snap = makeMockRevProxySnapshot({ activeMode: true, running: true });
    const { env, callSpy } = makeEnv({
      ...snap,
      poolQuota: {
        ...snap.poolQuota, totalCount: 2, cooldownCount: 1, hourlyTotalPct: 195, weeklyTotalPct: 140,
        hourlySamples: 2, weeklySamples: 2, hourlyAvailable: 100, weeklyAvailable: 50,
      },
    });
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyPopoverEntry
            ctx={{ platform: "codex", privacyMode: true, nowMs: Date.now(), onSwitched: async () => {} }}
          />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    expect(await screen.findByText("5h 195% · 7d 140%")).toBeTruthy();
    const topRow = screen.getByTestId("codex-popover-revproxy-row-top");
    const bottomRow = screen.getByTestId("codex-popover-revproxy-row-bottom");
    expect(topRow.textContent).toContain("Codex 反代池");
    expect(topRow.textContent).toContain("1/2 号");
    const stopBtn = screen.getByRole("button", { name: "停用" });
    expect(topRow.contains(stopBtn)).toBe(true);
    expect(stopBtn.className).toContain("shrink-0");
    expect(stopBtn.className).toContain("whitespace-nowrap");

    const consoleBtn = screen.getByRole("button", { name: "控制台" });
    expect(bottomRow.contains(consoleBtn)).toBe(true);
    expect(bottomRow.textContent).toContain("5h 195% · 7d 140%");
    expect(consoleBtn.className).toContain("shrink-0");
    expect(consoleBtn.className).toContain("whitespace-nowrap");

    fireEvent.click(consoleBtn);
    expect(callSpy).toHaveBeenCalledWith("host.serviceWindow", { action: "open" });
  });

  it("supports hiding leading card with × and restoring from three-dots menu", async () => {
    const { env, traceManager } = makeEnv(makeMockRevProxySnapshot());
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyMoreMenuItem
            ctx={{
              snapshot: dummySnapshot,
              refresh: async () => {},
              closeMenu: () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const card = await screen.findByTestId("codex-revproxy-leading-card");
    expect(card.textContent).toContain("Codex 反代池");
    expect(card.hasAttribute("aria-current")).toBe(false);
    await waitFor(() => {
      expect(card.textContent).toContain("86%");
    });

    // 点右上角 × 隐藏卡片
    fireEvent.click(screen.getByTestId("codex-revproxy-hide-btn"));
    await waitFor(() => {
      expect(screen.queryByTestId("codex-revproxy-leading-card")).toBeNull();
    });
    expect(traceManager.get("codex.revproxy_card_hidden")).toBe("true");

    // 在右上角 ⋯ 菜单重新开启，且已移除控制台与修复历史对话菜单项
    const toggleMenuItem = screen.getByTestId("codex-menu-toggle-revproxy-card");
    expect(screen.queryByTestId("codex-menu-open-revproxy-console")).toBeNull();
    expect(screen.queryByTestId("codex-menu-repair-sessions")).toBeNull();
    expect(toggleMenuItem.textContent).toContain("开启反代卡片");
    fireEvent.click(toggleMenuItem);
    await waitFor(() => {
      expect(screen.getByTestId("codex-revproxy-leading-card")).toBeTruthy();
    });
    expect(traceManager.get("codex.revproxy_card_hidden")).toBe("false");
  });

  it("refreshes only whitelisted accounts and reads the new pool balance", async () => {
    const snap = makeMockRevProxySnapshot();
    const { env, callSpy } = makeEnv(snap);
    const original = callSpy.getMockImplementation()!;
    callSpy.mockImplementation(async (method) => {
      if (method === "ai.refreshAccount") {
        Object.assign(snap.poolQuota, { hourlyTotalPct: 0, hourlyAvailable: 0 });
        return dummySnapshot;
      }
      return original(method);
    });
    const refreshPlatform = vi.fn();
    render(
      <AppEnvironmentProvider value={env}><AIStoreBoundary>
        <CodexRevProxyCard ctx={{ variant: "grid", snapshot: dummySnapshot, nowMs: Date.now(), privacyMode: false, onRefreshPlatform: refreshPlatform }} />
      </AIStoreBoundary></AppEnvironmentProvider>,
    );
    await screen.findByText("86%");
    fireEvent.click(screen.getByRole("button", { name: "刷新号池额度" }));
    await screen.findByText("0%");
    expect(callSpy.mock.calls.filter(([name]) => name === "ai.refreshAccount")).toEqual([
      ["ai.refreshAccount", { platform: "codex", id: "acc-1", force: true }],
    ]);
    expect(refreshPlatform).not.toHaveBeenCalled();
  });
  it("shows live daily totals even at zero and keeps stop off the card footer", async () => {
    const snap = makeMockRevProxySnapshot({ running: true, activeMode: true });
    const { env, notifyProxy } = makeEnv(snap);
    const stats = snap.stats;
    Object.assign(snap, { stats: { ...stats, totalRequests: 0, todayRequests: 0, todayTokens: 0, todayCostUsd: 0 } });
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    const card = await screen.findByTestId("codex-revproxy-leading-card");
    await waitFor(() => expect(card.textContent).toContain("今日 0 次"));
    expect(card.getAttribute("aria-current")).toBe("true");
    expect(card.classList.contains("motehalo-account-card-active")).toBe(true);
    expect(screen.queryByTestId("codex-revproxy-card-stop")).toBeNull();
    Object.assign(snap, { stats, poolQuota: { ...snap.poolQuota, hourlyTotalPct: 81 } });
    notifyProxy();
    await waitFor(() => expect(card.textContent).toContain("今日 12 次"));
    expect(card.textContent).toContain("80.0K");
    expect(card.textContent).toContain("$0.78");
    expect(card.textContent).toContain("81%");
    fireEvent.click(screen.getByTestId("codex-revproxy-card-dropdown"));
    expect(await screen.findByText("停止并恢复官方直连")).toBeTruthy();
  });

  it("shows the native restore action when the standalone console is maximized", async () => {
    let maximized = true;
    vi.stubGlobal("mygo", { call: vi.fn(async () => maximized) });
    try {
      const { env, callSpy } = makeEnv(makeMockRevProxySnapshot({ running: true, activeMode: true }));
      render(
        <AppEnvironmentProvider value={env}>
          <AIStoreBoundary><CodexRevProxyHost standalone /></AIStoreBoundary>
        </AppEnvironmentProvider>,
      );
      await screen.findByRole("button", { name: "恢复直连" });
      expect(screen.queryByRole("button", { name: "停止服务" })).toBeNull();
      const restore = await screen.findByRole("button", { name: "还原窗口" });
      maximized = false;
      fireEvent.click(restore);
      expect(callSpy).toHaveBeenCalledWith("host.serviceWindow", { action: "maximize" });
      await screen.findByRole("button", { name: "最大化窗口" });
      maximized = true;
      fireEvent(window, new Event("resize"));
      expect((await screen.findByRole("button", { name: "还原窗口" })).getAttribute("aria-pressed")).toBe("true");
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("opens Cockpit-style console modal on card click and gates start behind risk acknowledgment", async () => {
    const { env, callSpy } = makeEnv(makeMockRevProxySnapshot());
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    // 点击卡片打开详情控制台弹窗
    const card = await screen.findByTestId("codex-revproxy-leading-card");
    fireEvent.click(card);
    const consoleModal = await screen.findByTestId("codex-revproxy-console-modal");
    expect(consoleModal.textContent).toContain("Codex 反代控制台");
    expect(consoleModal.textContent).toContain("145.0K");
    expect(consoleModal.textContent).toContain("$1.42");

    // 切换到实时请求日志页签
    fireEvent.click(screen.getByTestId("codex-revproxy-nav-logs"));
    await waitFor(() => {
      expect(screen.getByTestId("codex-revproxy-tab-logs").textContent).toContain("gpt-5.4");
    });

    // 点启动必须先弹风险告知弹窗（后果自负），未勾选前确认钮禁用
    fireEvent.click(screen.getByTestId("codex-revproxy-console-start"));
    const riskModal = await screen.findByTestId("codex-revproxy-risk-modal");
    expect(riskModal.textContent).toContain("后果自负");
    const confirmBtn = screen.getByTestId("codex-revproxy-risk-confirm") as HTMLButtonElement;
    expect(confirmBtn.disabled).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "暂不开启" }));
    expect(callSpy).not.toHaveBeenCalledWith("codex.revproxySwitchAndStart", expect.anything());
    fireEvent.click(screen.getByTestId("codex-revproxy-console-start"));
    await screen.findByTestId("codex-revproxy-risk-modal");

    // 勾选确认后可启动
    fireEvent.click(screen.getByTestId("codex-revproxy-risk-checkbox"));
    fireEvent.click(screen.getByTestId("codex-revproxy-risk-confirm"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxySwitchAndStart", expect.objectContaining({ launchCodex: true }));
    });

    cleanup();
    const reopened = makeEnv(makeMockRevProxySnapshot());
    render(
      <AppEnvironmentProvider value={{ ...reopened.env, traceManager: env.traceManager }}>
        <AIStoreBoundary>
          <CodexRevProxyPopoverEntry ctx={{ platform: "codex", privacyMode: true, nowMs: Date.now(), onSwitched: async () => {} }} />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    const start = await screen.findByRole("button", { name: "切入" });
    await waitFor(() => expect(start.hasAttribute("disabled")).toBe(false));
    fireEvent.click(start);
    await waitFor(() => expect(reopened.callSpy).toHaveBeenCalledWith("codex.revproxySwitchAndStart", expect.objectContaining({ launchCodex: true })));
    expect(screen.queryByTestId("codex-revproxy-risk-modal")).toBeNull();
  });

  it("shows top one-click install button and pops install confirm modal on start when engine is missing", async () => {
    let installed = false;
    const baseSnap = makeMockRevProxySnapshot({
      engine: {
        installed: false,
        source: "missing",
        updateAvailable: false,
        downloading: false,
        downloadPercent: 0,
      },
    });
    const callSpy = vi.fn(async (method: string): Promise<unknown> => {
      if (method === "ai.getOverview" || method === "ai.overview") {
        return {
          revision: 1,
          catalog: [],
          globalSettings: { privacyMode: false },
          platforms: [],
          totalAccounts: 0,
          healthyAccounts: 0,
          abnormalAccounts: 0,
          detectedClients: 0,
          recycledCount: 0,
          updatedAtMs: Date.now(),
        };
      }
      if (method === "codex.revproxyStatus") {
        return {
          ...baseSnap,
          engine: installed
            ? {
                installed: true,
                binaryPath: "D:\\motehalo\\engine\\cli-proxy-api.exe",
                source: "managed",
                version: "v8.1.28",
                updateAvailable: false,
                downloading: false,
                downloadPercent: 100,
              }
            : baseSnap.engine,
        };
      }
      if (method === "codex.revproxyDownloadEngine") {
        installed = true;
        return {
          installed: true,
          binaryPath: "D:\\motehalo\\engine\\cli-proxy-api.exe",
          source: "managed",
          version: "v8.1.28",
          updateAvailable: false,
          downloading: false,
          downloadPercent: 100,
        };
      }
      return { ok: true };
    });

    const backend = {
      call: callSpy,
      subscribe: vi.fn(() => () => {}),
    } as unknown as BackendClient;
    const traceManager = new OperationTraceManager({
      backend: { call: vi.fn().mockResolvedValue({}) },
    });
    createdTraceManagers.push(traceManager);

    const env = { backend, traceManager, openExternal: vi.fn() };
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    // 顶部展示一键安装引擎按钮
    const quickInstallBtn = await screen.findByTestId("codex-revproxy-quick-install");
    expect(quickInstallBtn.textContent).toContain("一键安装引擎");
    expect(quickInstallBtn.style.color).toBe("var(--motehalo-warning-text)");

    // 点击启动时弹出确认安装引擎弹窗，不直接崩也不直接切控制台
    fireEvent.click(screen.getByTestId("codex-revproxy-card-primary"));
    const installModal = await screen.findByTestId("codex-revproxy-install-modal");
    expect(installModal.textContent).toContain("确认安装反代引擎");

    // 确认安装后调用下载引擎并自动衔接风险告知弹窗
    fireEvent.click(screen.getByTestId("codex-revproxy-install-confirm"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyDownloadEngine", {});
    });
    const riskModal = await screen.findByTestId("codex-revproxy-risk-modal");
    expect(riskModal.textContent).toContain("后果自负");
  });

  it("triggers engine download directly when clicking top quick-install button without opening console", async () => {
    const missingSnap = makeMockRevProxySnapshot({
      engine: {
        installed: false,
        source: "missing",
        updateAvailable: false,
        downloading: false,
        downloadPercent: 0,
      },
    });
    const { env, callSpy } = makeEnv(missingSnap);
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const quickInstallBtn = await screen.findByTestId("codex-revproxy-quick-install");
    fireEvent.click(quickInstallBtn);
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyDownloadEngine", {});
    });
    expect(screen.queryByTestId("codex-revproxy-console-modal")).toBeNull();
  });

  it("handles null slice fields from Go JSON without crashing on settings/pool/overview tabs", async () => {
    const nullSliceSnap = {
      ...makeMockRevProxySnapshot(),
      config: {
        ...makeMockRevProxySnapshot().config,
        whitelistAccountIds: null,
      },
      poolAccounts: null,
      modelStats: null,
      recentProcessLogs: null,
    } as unknown as CodexRevProxySnapshot;
    const { env } = makeEnv(nullSliceSnap);

    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const card = await screen.findByTestId("codex-revproxy-leading-card");
    fireEvent.click(card);
    await screen.findByTestId("codex-revproxy-console-modal");

    fireEvent.click(screen.getByTestId("codex-revproxy-nav-settings"));
    const settingsTab = await screen.findByTestId("codex-revproxy-tab-settings");
    expect(settingsTab.textContent).toContain("引擎尚未启动或暂无控制台输出");

    fireEvent.click(screen.getByTestId("codex-revproxy-nav-pool"));
    expect(await screen.findByTestId("codex-revproxy-tab-pool")).toBeTruthy();

    fireEvent.click(screen.getByTestId("codex-revproxy-nav-overview"));
    expect(await screen.findByTestId("codex-revproxy-tab-overview")).toBeTruthy();
  });

  it("renders three footer icon buttons with the rightmost opening the revproxy console", async () => {
    const { env } = makeEnv(makeMockRevProxySnapshot());
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const card = await screen.findByTestId("codex-revproxy-leading-card");
    expect(card.textContent).not.toContain("最早查额");
    expect(card.textContent).not.toContain("部分账号尚无查额记录");
    expect(screen.queryByLabelText("管理白名单号池")).toBeNull();
    const refreshBtn = screen.getByLabelText("刷新号池额度");
    const copyBtn = screen.getByLabelText("复制本地反代端点");
    const consoleBtn = screen.getByTestId("codex-revproxy-card-console");
    expect(refreshBtn.parentElement).toBe(copyBtn.parentElement);
    expect(copyBtn.parentElement).toBe(consoleBtn.parentElement);
    expect(Array.from(consoleBtn.parentElement?.children ?? [])).toEqual([refreshBtn, copyBtn, consoleBtn]);
    expect(consoleBtn.getAttribute("title")).toBe("反代控制台");
    expect(consoleBtn.getAttribute("aria-label")).toBe("反代控制台");

    fireEvent.click(consoleBtn);
    expect(await screen.findByTestId("codex-revproxy-console-modal")).toBeTruthy();
  });

  it("supports uninstalling installed engine with confirmation modal and hides button when missing", async () => {
    let installed = true;
    const baseSnap = makeMockRevProxySnapshot({ running: true, activeMode: true, uptimeSec: 4020, pid: 25964 });
    const callSpy = vi.fn(async (method: string): Promise<unknown> => {
      if (method === "ai.getOverview" || method === "ai.overview") {
        return {
          revision: 1,
          catalog: [],
          globalSettings: { privacyMode: false },
          platforms: [],
          totalAccounts: 0,
          healthyAccounts: 0,
          abnormalAccounts: 0,
          detectedClients: 0,
          recycledCount: 0,
          updatedAtMs: Date.now(),
        };
      }
      if (method === "codex.revproxyStatus") {
        return installed
          ? baseSnap
          : {
              ...baseSnap,
              running: false,
              activeMode: false,
              engine: {
                installed: false,
                source: "missing",
                updateAvailable: false,
                downloading: false,
                downloadPercent: 0,
              },
            };
      }
      if (method === "codex.revproxyUninstallEngine") {
        installed = false;
        return {
          installed: false,
          source: "missing",
          updateAvailable: false,
          downloading: false,
          downloadPercent: 0,
        };
      }
      return { ok: true };
    });

    const backend = {
      call: callSpy,
      subscribe: vi.fn(() => () => {}),
    } as unknown as BackendClient;
    const traceManager = new OperationTraceManager({
      backend: { call: vi.fn().mockResolvedValue({}) },
    });
    createdTraceManagers.push(traceManager);

    const env = { backend, traceManager, openExternal: vi.fn() };
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const card = await screen.findByTestId("codex-revproxy-leading-card");
    fireEvent.click(card);
    const modal = await screen.findByTestId("codex-revproxy-console-modal");
    const overview = await screen.findByTestId("codex-revproxy-tab-overview");
    expect(screen.queryByTitle("打开 Codex")).toBeNull();
    const stop = screen.getByTitle("恢复直连");
    expect(stop.compareDocumentPosition(screen.getByLabelText("复制反代端点")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(overview.textContent).toContain("已运行 1h 7m · PID 25964");
    expect(overview.textContent).toContain("CLIProxyAPI（MIT）本地托管");

    fireEvent.click(screen.getByTestId("codex-revproxy-nav-settings"));
    await screen.findByTestId("codex-revproxy-tab-settings");
    expect(modal.textContent).not.toContain("PID 25964");
    expect(modal.textContent).not.toContain("白名单聚合与实时监控");

    const uninstallBtn = await screen.findByTestId("codex-revproxy-uninstall-engine");
    expect(uninstallBtn.textContent).toContain("卸载引擎");
    fireEvent.click(uninstallBtn);

    const confirmModal = await screen.findByTestId("codex-revproxy-uninstall-modal");
    expect(confirmModal.textContent).toContain("自动停止反代并恢复官方直连配置");
    fireEvent.click(screen.getByTestId("codex-revproxy-uninstall-confirm"));

    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyUninstallEngine", {});
    });
    await waitFor(() => {
      expect(screen.queryByTestId("codex-revproxy-uninstall-engine")).toBeNull();
    });
  });

  it("guides OAuth binding before starting unbound revproxy and renders SwitchProgressDialog on start", async () => {
    let boundId = "";
    const oauthAccount = {
      id: "acc-oauth-1",
      platform: "codex",
      identity: "shixna1993@gmail.com",
      displayName: "shixna1993@gmail.com",
      groupId: "",
      tags: [],
      notes: "",
      createdAt: 1,
      updatedAt: 1,
      sortOrder: 0,
      payload: { authMode: "oauth" as const, planType: "plus", accountName: "Personal" },
      quota: { hourlyPercentage: 100, hourlyPresent: true, weeklyPercentage: 90, weeklyPresent: true, updatedAt: 1 },
      projection: {
        id: "acc-oauth-1",
        platform: "codex",
        title: "shixna1993@gmail.com",
        planLabel: "PLUS",
        tierKey: "PRO",
        health: "healthy" as const,
        primaryMetric: "5h 100%",
        quotaChips: [],
        canRefresh: true,
        eligibleForAuto: true,
      },
    };
    const buildSnap = () =>
      makeMockRevProxySnapshot({
        config: {
          ...makeMockRevProxySnapshot().config,
          port: 8317,
          routingStrategy: "fill-first",
          whitelistAccountIds: ["acc-oauth-1"],
          boundOAuthAccountId: boundId || undefined,
          autoRestartCodex: true,
          syncWsl: false,
          apiKeyMasked: "sk-motehalo-••••9999",
          baseUrl: "http://127.0.0.1:8317/v1",
        },
        boundOAuth: boundId
          ? {
              accountId: boundId,
              email: "shixna1993@gmail.com",
              planType: "PLUS",
              status: "healthy",
              inPool: true,
            }
          : undefined,
      });

    const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.getOverview") {
        return {
          revision: 1,
          catalog: [],
          globalSettings: { privacyMode: false },
          platforms: [],
          totalAccounts: 1,
          healthyAccounts: 1,
          abnormalAccounts: 0,
          detectedClients: 1,
          recycledCount: 0,
          updatedAtMs: Date.now(),
        };
      }
      if (method === "ai.getPlatformSnapshot") {
        return {
          ...dummySnapshot,
          accounts: [oauthAccount],
          client: { ...dummySnapshot.client, activeAccountId: "acc-oauth-1" },
        };
      }
      if (method === "codex.revproxyStatus") return buildSnap();
      if (method === "codex.revproxyBindOAuth") {
        boundId = String(params?.accountId ?? "");
        return buildSnap();
      }
      if (method === "codex.revproxySwitchAndStart") {
        return { ...buildSnap(), running: true, activeMode: true };
      }
      return { ok: true };
    });

    const backend = { call: callSpy, subscribe: vi.fn(() => () => {}) } as unknown as BackendClient;
    const traceManager = new OperationTraceManager({ backend: { call: vi.fn().mockResolvedValue({}) } });
    createdTraceManagers.push(traceManager);

    const env = { backend, traceManager, openExternal: vi.fn() };
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const oauthRow = await screen.findByTestId("codex-revproxy-oauth-row");
    expect(oauthRow.textContent).toContain("OAuth 绑定");
    expect(oauthRow.textContent).toContain("未绑定");

    // 点击启动 -> 未绑定 OAuth 时先弹出 OAuth 绑定选择器，并自动预选健康号
    fireEvent.click(screen.getByTestId("codex-revproxy-card-primary"));
    const picker = await screen.findByTestId("codex-oauth-binding-picker-modal");
    expect(picker.textContent).toContain("启动反代前先绑定 OAuth 身份");
    expect(picker.textContent).toContain("在号池中");

    // 确认绑定 -> 自动进入风险确认弹窗 -> 确认启动 -> 展示自定义 SwitchProgressDialog 弹窗
    fireEvent.click(screen.getByTestId("codex-oauth-bind-confirm"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyBindOAuth", expect.objectContaining({ accountId: "acc-oauth-1" }));
    });

    const riskModal = await screen.findByTestId("codex-revproxy-risk-modal");
    expect(riskModal.textContent).toContain("shixna1993@gmail.com");
    fireEvent.click(screen.getByTestId("codex-revproxy-risk-checkbox"));
    fireEvent.click(screen.getByTestId("codex-revproxy-risk-confirm"));

    const progressDialog = await screen.findByTestId("aihub-switch-progress-dialog");
    expect(progressDialog.textContent).toContain("Codex 反代池");
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxySwitchAndStart", expect.objectContaining({ launchCodex: true }));
    });
  });

  it("shows OAuth binding row on custom relay API Key card and calls codex.bindApiKeyOAuth", async () => {
    const oauthAccount = {
      id: "acc-oauth-2",
      platform: "codex",
      identity: "bound-relay@example.com",
      displayName: "bound-relay@example.com",
      groupId: "",
      tags: [],
      notes: "",
      createdAt: 1,
      updatedAt: 1,
      sortOrder: 0,
      payload: { authMode: "oauth" as const, planType: "team" },
      quota: { hourlyPercentage: 88, hourlyPresent: true, weeklyPercentage: 95, weeklyPresent: true, updatedAt: 1 },
      projection: {
        id: "acc-oauth-2",
        platform: "codex",
        title: "bound-relay@example.com",
        planLabel: "TEAM",
        tierKey: "ENTERPRISE",
        health: "healthy" as const,
        primaryMetric: "5h 88%",
        quotaChips: [],
        canRefresh: true,
        eligibleForAuto: true,
      },
    };
    const relayAccount = {
      id: "acc-relay-1",
      platform: "codex",
      identity: "中转站 A",
      displayName: "中转站 A",
      groupId: "",
      tags: [],
      notes: "",
      createdAt: 1,
      updatedAt: 1,
      sortOrder: 1,
      priority: 0,
      requiresReauth: false,
      hasCredentials: true,
      lastUsedAt: 0,
      lastRefreshedAt: 0,
      payload: {
        authMode: "apikey" as const,
        planType: "API_KEY",
        apiKeyMasked: "sk-rel••••9999",
        apiBaseUrl: "https://relay.example.com/v1",
      },
      projection: {
        id: "acc-relay-1",
        platform: "codex",
        title: "中转站 A",
        planLabel: "API_KEY",
        tierKey: "API_KEY",
        health: "healthy" as const,
        primaryMetric: "API Key",
        quotaChips: [],
        score: 0,
        searchHaystack: "中转站 A",
        canSwitch: true,
        canRefresh: false,
        canCheckin: false,
        eligibleForAuto: false,
      },
    };

    const callSpy = vi.fn(async (method: string): Promise<unknown> => {
      if (method === "ai.getOverview") {
        return {
          revision: 1,
          catalog: [],
          globalSettings: { privacyMode: false },
          platforms: [],
          totalAccounts: 2,
          healthyAccounts: 2,
          abnormalAccounts: 0,
          detectedClients: 1,
          recycledCount: 0,
          updatedAtMs: Date.now(),
        };
      }
      if (method === "ai.getPlatformSnapshot") {
        return { ...dummySnapshot, accounts: [oauthAccount, relayAccount] };
      }
      if (method === "codex.bindApiKeyOAuth") {
        return { ok: true, hotApplied: false };
      }
      return { ok: true };
    });

    const backend = { call: callSpy, subscribe: vi.fn(() => () => {}) } as unknown as BackendClient;
    const traceManager = new OperationTraceManager({ backend: { call: vi.fn().mockResolvedValue({}) } });
    createdTraceManagers.push(traceManager);

    const env = { backend, traceManager, openExternal: vi.fn() };
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexAccountCard
            ctx={{
              account: relayAccount,
              isActive: false,
              isSelected: false,
              isRecommended: false,
              isBusy: false,
              privacyMode: false,
              onToggleSelect: vi.fn(),
              onSwitch: vi.fn(),
              onRefresh: vi.fn(),
              onOpenDetail: vi.fn(),
              onOpenMeta: vi.fn(),
              onOpenLaunch: vi.fn(),
              onDelete: vi.fn(),
            }}
          />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const row = await screen.findByTestId("codex-apikey-oauth-row-acc-relay-1");
    expect(row.textContent).toContain("OAuth 绑定");

    fireEvent.click(screen.getByTestId("codex-apikey-oauth-bind-btn-acc-relay-1"));
    await screen.findByTestId("codex-oauth-binding-picker-modal");

    // 加载平台快照后即可选中并确认绑定
    await waitFor(() => {
      const confirmBtn = screen.getByTestId("codex-oauth-bind-confirm") as HTMLButtonElement;
      expect(confirmBtn.disabled).toBe(false);
    });
    fireEvent.click(screen.getByTestId("codex-oauth-bind-confirm"));

    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "codex.bindApiKeyOAuth",
        expect.objectContaining({ accountId: "acc-relay-1", oauthAccountId: "acc-oauth-2" }),
      );
    });
  });

  it("supports collapsible B-type sidebar rail, flat routing tab with Claude preset, pool probe, and doctor check", async () => {
    const snap = makeMockRevProxySnapshot({ running: true, activeMode: true });
    const { env, callSpy, traceManager } = makeEnv(snap);
    const origImpl = callSpy.getMockImplementation()!;
    callSpy.mockImplementation(async (method: string) => {
      if (method === "codex.revproxyProbeAccount") {
        return { results: [{ accountId: "acc-1", ok: true, statusCode: 200, latencyMs: 68, detail: "连通正常", checkedAtMs: Date.now() }] };
      }
      if (method === "codex.revproxyDoctor") {
        return {
          checkedAtMs: Date.now(),
          overall: "ok",
          score: 100,
          items: [{ key: "engine", title: "CLIProxyAPI 引擎", status: "ok", summary: "托管引擎已就绪" }],
        };
      }
      if (method === "codex.revproxyUpdateConfig") return snap;
      return origImpl(method);
    });

    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyHost standalone />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    await screen.findByTestId("codex-revproxy-console-window");

    // 侧轨折叠态持久化到 OperationTrace
    fireEvent.click(await screen.findByRole("button", { name: "收起侧栏" }));
    expect(traceManager.get("codex.revproxy_sidebar_collapsed")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: "展开侧栏" }));
    expect(traceManager.get("codex.revproxy_sidebar_collapsed")).toBe("false");

    // 进入扁平「调度」页，一键填入 Claude -> Codex 映射并提交
    fireEvent.click(screen.getByTestId("codex-revproxy-nav-routing"));
    const routingTab = await screen.findByTestId("codex-revproxy-tab-routing");
    expect(routingTab.textContent).toContain("配额感知智能调度");
    fireEvent.click(screen.getByRole("button", { name: "一键预设 Claude → Codex" }));
    expect(routingTab.textContent).toContain("claude-sonnet-*");
    fireEvent.click(screen.getByRole("button", { name: "应用调度配置" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyUpdateConfig", expect.anything());
    });

    // 进入「号池」页触发全池拨测
    fireEvent.click(screen.getByTestId("codex-revproxy-nav-pool"));
    await screen.findByTestId("codex-revproxy-tab-pool");
    fireEvent.click(screen.getByRole("button", { name: "全池拨测" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyProbeAccount", { accountId: undefined });
    });

    // 进入「接入」页切换配方工具并执行全链路体检
    fireEvent.click(screen.getByTestId("codex-revproxy-nav-settings"));
    const accessTab = await screen.findByTestId("codex-revproxy-tab-access");
    expect(accessTab.textContent).toContain("主流工具一键接入配方");
    fireEvent.click(screen.getByRole("button", { name: "Claude Code" }));
    expect(accessTab.textContent).toContain("ANTHROPIC_BASE_URL");
    fireEvent.click(screen.getByRole("button", { name: "一键全链路体检" }));
    await waitFor(() => {
      expect(accessTab.textContent).toContain("健康评分 100");
    });
  });

  it("aligns revproxy list banner actions to the right with ml-auto shrink-0", async () => {
    const snap = makeMockRevProxySnapshot();
    const { env } = makeEnv(snap);
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <table>
            <tbody>
              <CodexRevProxyCard
                ctx={{
                  variant: "list",
                  snapshot: dummySnapshot,
                  privacyMode: false,
                  nowMs: Date.now(),
                  onRefreshPlatform: async () => {},
                }}
              />
            </tbody>
          </table>
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    const actions = await screen.findByTestId("codex-revproxy-list-actions");
    expect(actions.className).toContain("ml-auto");
    expect(actions.className).toContain("shrink-0");
  });

  it("uses -text semantic tokens in RequestRow, avoids dangling PID when pid is 0, shows 配额感知已开启, and renders structured card subtitle", async () => {
    const snap = makeMockRevProxySnapshot({
      running: true,
      activeMode: true,
      uptimeSec: 120,
      pid: 0,
      active: [
        {
          id: "live-1",
          timestampMs: Date.now() - 500,
          method: "POST",
          path: "/v1/responses",
          stream: true,
          clientId: "default",
          model: "gpt-5",
          outcome: "active",
          statusCode: 0,
          latencyMs: 0,
          ttftMs: 0,
          inputTokens: 0,
          cachedTokens: 0,
          outputTokens: 0,
          totalTokens: 0,
          estimatedCostUsd: 0,
        },
      ],
    });
    const { env } = makeEnv(snap);
    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyCard
            ctx={{
              variant: "grid",
              snapshot: dummySnapshot,
              privacyMode: false,
              nowMs: Date.now(),
              onRefreshPlatform: async () => {},
            }}
          />
          <CodexRevProxyHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const subtitle = await screen.findByTestId("codex-revproxy-card-subtitle");
    await waitFor(() => {
      expect(subtitle.textContent).toContain("127.0.0.1:8317");
      expect(subtitle.textContent).toContain("配额感知");
      expect(subtitle.textContent).not.toContain(" · ");
    });

    fireEvent.click(screen.getByTestId("codex-revproxy-leading-card"));
    const modal = await screen.findByTestId("codex-revproxy-console-modal");
    const overview = await screen.findByTestId("codex-revproxy-tab-overview");
    expect(overview.textContent).toContain("已运行 2m");
    expect(overview.textContent).not.toContain("PID");
    expect(modal.textContent).toContain("配额感知已开启");

    cleanup();
    render(
      <RequestRow
        s={snap}
        privacy={false}
        onClick={vi.fn()}
        row={{
          id: "req-ok",
          timestampMs: Date.now(),
          method: "POST",
          path: "/v1/responses",
          stream: true,
          clientId: "default",
          model: "gpt-5",
          outcome: "ok",
          statusCode: 200,
          latencyMs: 800,
          ttftMs: 120,
          inputTokens: 100,
          cachedTokens: 50,
          outputTokens: 50,
          totalTokens: 150,
          estimatedCostUsd: 0.01,
        }}
      />,
    );
    expect(screen.getByText("成功").parentElement?.style.color).toBe("var(--motehalo-success-text)");
    expect(screen.getByText("50%").style.color).toBe("var(--motehalo-success-text)");
  });

  it("shows degrade tags in pool tab, filters degraded accounts, skips them on selectHealthy, and deselects them in one click", async () => {
    const basePool = [
      {
        accountId: "acc-clean",
        email: "clean@example.com",
        planType: "TEAM",
        whitelisted: true,
        eligible: true,
        health: "healthy",
        hasHourly: true,
        hourlyPct: 95,
        hasWeekly: true,
        weeklyPct: 90,
        requests: 0,
        errors: 0,
        totalTokens: 0,
        inputTokens: 0,
        outputTokens: 0,
        cachedTokens: 0,
        estimatedCostUsd: 0,
      },
      {
        accountId: "acc-deg-1",
        email: "deg1@example.com",
        planType: "TEAM",
        tags: ["降智"],
        whitelisted: true,
        eligible: true,
        health: "healthy",
        hasHourly: true,
        hourlyPct: 100,
        hasWeekly: true,
        weeklyPct: 99,
        requests: 0,
        errors: 0,
        totalTokens: 0,
        inputTokens: 0,
        outputTokens: 0,
        cachedTokens: 0,
        estimatedCostUsd: 0,
      },
      {
        accountId: "acc-deg-2",
        email: "deg2@example.com",
        planType: "PLUS",
        tags: ["主力", "降智"],
        whitelisted: false,
        eligible: true,
        health: "healthy",
        hasHourly: true,
        hourlyPct: 100,
        hasWeekly: true,
        weeklyPct: 100,
        requests: 0,
        errors: 0,
        totalTokens: 0,
        inputTokens: 0,
        outputTokens: 0,
        cachedTokens: 0,
        estimatedCostUsd: 0,
      },
    ];
    let snap = makeMockRevProxySnapshot({
      config: {
        ...makeMockRevProxySnapshot().config,
        whitelistAccountIds: ["acc-clean", "acc-deg-1"],
      },
      poolQuota: {
        ...makeMockRevProxySnapshot().poolQuota,
        totalCount: 2,
        healthyCount: 2,
      },
      poolAccounts: basePool,
    });
    const { env, callSpy } = makeEnv(snap);
    const origImpl = callSpy.getMockImplementation()!;
    callSpy.mockImplementation(async (method: string, params?: Record<string, unknown>) => {
      if (method === "codex.revproxyStatus") return snap;
      if (method === "codex.revproxyUpdateWhitelist") {
        const ids = (params?.accountIds as string[]) ?? [];
        const idSet = new Set(ids);
        snap = {
          ...snap,
          updatedAtMs: Date.now() + 10,
          config: { ...snap.config, whitelistAccountIds: ids },
          poolAccounts: snap.poolAccounts.map((a) => ({ ...a, whitelisted: idSet.has(a.accountId) })),
        };
        return snap;
      }
      if (method === "codex.revproxyUpdateConfig") {
        const poolPolicy = params?.poolPolicy as CodexRevProxySnapshot["config"]["poolPolicy"];
        snap = {
          ...snap,
          updatedAtMs: Date.now() + 20,
          config: { ...snap.config, poolPolicy },
        };
        return snap;
      }
      return origImpl(method);
    });

    render(
      <AppEnvironmentProvider value={env}>
        <AIStoreBoundary>
          <CodexRevProxyHost standalone />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    fireEvent.click(await screen.findByTestId("codex-revproxy-nav-pool"));
    const poolTab = await screen.findByTestId("codex-revproxy-tab-pool");

    expect(poolTab.textContent).toContain("降智 1");
    expect(screen.getByTestId("codex-revproxy-pool-item-acc-deg-1").textContent).toContain("#降智");
    expect(screen.getByTestId("codex-revproxy-pool-item-acc-deg-2").textContent).toContain("#降智");
    expect(screen.getByTestId("codex-revproxy-pool-item-acc-clean").textContent).not.toContain("#降智");

    // 点击「全选健康号」不应把未入池的 #降智 账号拉进白名单
    fireEvent.click(screen.getByRole("button", { name: "全选健康号" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyUpdateWhitelist", { accountIds: ["acc-clean", "acc-deg-1"] });
    });

    // 一键取消降智号：仅移除已入池的 #降智 账号，保留正常账号
    const deselectBtn = screen.getByTestId("codex-revproxy-deselect-degraded");
    expect(deselectBtn.textContent).toContain("取消降智号 (1)");
    fireEvent.click(deselectBtn);
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxyUpdateWhitelist", { accountIds: ["acc-clean"] });
    });
    await waitFor(() => {
      expect((screen.getByTestId("codex-revproxy-deselect-degraded") as HTMLButtonElement).disabled).toBe(true);
    });

    // 「降智」筛选包含已移出的降智账号，便于复核
    fireEvent.click(screen.getByRole("button", { name: "降智" }));
    expect(screen.queryByTestId("codex-revproxy-pool-item-acc-clean")).toBeNull();
    expect(screen.getByTestId("codex-revproxy-pool-item-acc-deg-1")).toBeTruthy();
    expect(screen.getByTestId("codex-revproxy-pool-item-acc-deg-2")).toBeTruthy();

    // 搜索关键词「降智」同样命中
    fireEvent.click(screen.getByRole("button", { name: "全部" }));
    fireEvent.change(screen.getByPlaceholderText("搜索账号邮箱、工作区或套餐..."), { target: { value: "降智" } });
    expect(screen.queryByTestId("codex-revproxy-pool-item-acc-clean")).toBeNull();
    expect(screen.getByTestId("codex-revproxy-pool-item-acc-deg-1")).toBeTruthy();

    // 自动号池模式下也支持一键将入池的 #降智 账号加入排除列表
    snap = {
      ...snap,
      updatedAtMs: Date.now() + 30,
      config: { ...snap.config, poolPolicy: { mode: "auto", autoIsolateAbnormal: true, excludeAccountIds: ["acc-old"] } },
      poolAccounts: basePool.map((a) => ({ ...a, whitelisted: a.accountId !== "acc-deg-2" })),
    };
    cleanup();

    const autoEnv = makeEnv(snap);
    const autoOrig = autoEnv.callSpy.getMockImplementation()!;
    autoEnv.callSpy.mockImplementation(async (method: string, params?: Record<string, unknown>) => {
      if (method === "codex.revproxyStatus") return snap;
      if (method === "codex.revproxyUpdateConfig") {
        const poolPolicy = params?.poolPolicy as CodexRevProxySnapshot["config"]["poolPolicy"];
        snap = {
          ...snap,
          updatedAtMs: Date.now() + 40,
          config: { ...snap.config, poolPolicy },
        };
        return snap;
      }
      return autoOrig(method);
    });
    render(
      <AppEnvironmentProvider value={autoEnv.env}>
        <AIStoreBoundary>
          <CodexRevProxyHost standalone />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    fireEvent.click(await screen.findByTestId("codex-revproxy-nav-pool"));
    await screen.findByTestId("codex-revproxy-tab-pool");
    fireEvent.click(await screen.findByTestId("codex-revproxy-deselect-degraded"));
    await waitFor(() => {
      expect(autoEnv.callSpy).toHaveBeenCalledWith("codex.revproxyUpdateConfig", {
        poolPolicy: {
          mode: "auto",
          autoIsolateAbnormal: true,
          excludeAccountIds: ["acc-old", "acc-deg-1"],
        },
      });
    });
  });
});
