import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@mote/app-desktop-ipc";
import { OperationTraceManager } from "@mote/core-persistence";
import type { PlatformSnapshot } from "@mote/ai-sdk";
import { AIStoreBoundary } from "@mote/ai-workbench";
import { CodexRevProxyCard } from "../revproxy/CodexRevProxyCard";
import { CodexRevProxyHost, CodexRevProxyMoreMenuItem } from "../revproxy/CodexRevProxyHost";
import type { CodexRevProxySnapshot } from "../revproxy/types";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";

const createdTraceManagers: OperationTraceManager[] = [];

afterEach(() => {
  cleanup();
  while (createdTraceManagers.length > 0) {
    createdTraceManagers.pop()?.dispose();
  }
});

function makeMockRevProxySnapshot(overrides: Partial<CodexRevProxySnapshot> = {}): CodexRevProxySnapshot {
  return {
    running: false,
    activeMode: false,
    uptimeSec: 0,
    listenAddr: "127.0.0.1:8317",
    baseUrl: "http://127.0.0.1:8317/v1",
    config: {
      port: 8317,
      routingStrategy: "fill-first",
      whitelistAccountIds: ["acc-1"],
      autoRestartCodex: true,
      syncWsl: false,
      apiKeyMasked: "sk-mote-••••9999",
      baseUrl: "http://127.0.0.1:8317/v1",
    },
    engine: {
      installed: true,
      binaryPath: "D:\\mote\\engine\\cli-proxy-api.exe",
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
      hasHourly: true,
      hourlyAvgPct: 86,
      hasWeekly: true,
      weeklyAvgPct: 92,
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
  const callSpy = vi.fn(async (method: string) => {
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

  const backend = {
    call: callSpy,
    subscribe: vi.fn(() => () => {}),
  } as unknown as BackendClient;

  const traceManager = new OperationTraceManager({
    backend: { call: vi.fn().mockResolvedValue({}) },
  });
  createdTraceManagers.push(traceManager);

  return {
    callSpy,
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
    await waitFor(() => {
      expect(card.textContent).toContain("86%");
    });

    // 点右上角 × 隐藏卡片
    fireEvent.click(screen.getByTestId("codex-revproxy-hide-btn"));
    await waitFor(() => {
      expect(screen.queryByTestId("codex-revproxy-leading-card")).toBeNull();
    });
    expect(traceManager.get("codex.revproxy_card_hidden")).toBe("true");

    // 在右上角 ⋯ 菜单重新开启
    const toggleMenuItem = screen.getByTestId("codex-menu-toggle-revproxy-card");
    expect(toggleMenuItem.textContent).toContain("开启反代卡片");
    fireEvent.click(toggleMenuItem);
    await waitFor(() => {
      expect(screen.getByTestId("codex-revproxy-leading-card")).toBeTruthy();
    });
    expect(traceManager.get("codex.revproxy_card_hidden")).toBe("false");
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
    expect(consoleModal.textContent).toContain("Codex 本地反代控制台");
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

    // 勾选确认后可启动
    fireEvent.click(screen.getByTestId("codex-revproxy-risk-checkbox"));
    expect(confirmBtn.disabled).toBe(false);
    fireEvent.click(confirmBtn);
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("codex.revproxySwitchAndStart", { launchCodex: true });
    });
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
    const callSpy = vi.fn(async (method: string) => {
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
                binaryPath: "D:\\mote\\engine\\cli-proxy-api.exe",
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
          binaryPath: "D:\\mote\\engine\\cli-proxy-api.exe",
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

    await screen.findByTestId("codex-revproxy-leading-card");
    expect(screen.queryByLabelText("管理白名单号池")).toBeNull();
    expect(screen.getByLabelText("复制本地反代端点")).toBeTruthy();
    expect(screen.getByLabelText("刷新反代状态")).toBeTruthy();

    const consoleBtn = screen.getByTestId("codex-revproxy-card-console");
    expect(consoleBtn.getAttribute("title")).toBe("反代控制台");
    expect(consoleBtn.getAttribute("aria-label")).toBe("反代控制台");

    fireEvent.click(consoleBtn);
    expect(await screen.findByTestId("codex-revproxy-console-modal")).toBeTruthy();
  });

  it("supports uninstalling installed engine with confirmation modal and hides button when missing", async () => {
    let installed = true;
    const baseSnap = makeMockRevProxySnapshot({ running: true, activeMode: true });
    const callSpy = vi.fn(async (method: string) => {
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
    await screen.findByTestId("codex-revproxy-console-modal");

    fireEvent.click(screen.getByTestId("codex-revproxy-nav-settings"));
    await screen.findByTestId("codex-revproxy-tab-settings");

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
});
