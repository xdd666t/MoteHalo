import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { OperationTraceManager } from "@motehalo/core-persistence";
import "../locales/zh-CN";
import {
  AIStoreContext,
  DefaultGlobalAISettings,
  createAIStore,
  type PlatformDescriptor,
  type PlatformSnapshot,
  type ProxyProfileView,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import { AutomationPanel } from "../panels/automation/AutomationPanel";
import { WakeupPanel } from "../panels/WakeupPanel";
import { ProxyPoolDialog } from "../dialogs/infra/ProxyPoolDialog";
import { computeInfraBindingCounts } from "../dialogs/infra/useInfraVaultHandlers";
import { AIInfraDialogsBridge } from "../dialogs/AIInfraDialogsBridge";
import { AccountDetailDialog } from "../dialogs/account/AccountDetailDialog";
import { AIHubSettingsDialog } from "../dialogs/settings/AIHubSettingsDialog";

const PROXY: ProxyProfileView = {
  id: "px1",
  name: "Edge Node",
  scheme: "socks5h",
  host: "10.0.0.9",
  port: 1080,
  displayEndpoint: "socks5h://10.0.0.9:1080",
  hasPassword: false,
  createdAt: 1,
  updatedAt: 1,
};

function makeDesc(id: string, name: string, supportsCheckin = false): PlatformDescriptor {
  return {
    id,
    displayName: name,
    shortName: name,
    microCode: id.slice(0, 2).toUpperCase(),
    brandColorLight: "#2563eb",
    brandColorDark: "#60a5fa",
    glyphKind: id,
    subtitle: "",
    order: 1,
    defaultPinned: true,
    supportsOAuth: false,
    supportsCheckin,
    supportsUsage: false,
    supportsLive: false,
    supportsMulti: true,
    supportsWakeup: true,
  };
}

function makeAccount(platform: string, id: string): PublicAccountEnvelope {
  return {
    id,
    platform,
    identity: `${id}@example.com`,
    priority: 1,
    requiresReauth: false,
    hasCredentials: true,
    projection: {
      id,
      platform,
      title: `${id}@example.com`,
      planLabel: "PRO",
      tierKey: "pro",
      health: "healthy",
      score: 100,
      primaryMetric: "100%",
      searchHaystack: `${id}@example.com`,
      canRefresh: true,
      canSwitch: true,
      canCheckin: false,
      eligibleForAuto: true,
    },
    createdAt: 1,
    lastUsedAt: 1,
    lastRefreshedAt: 1,
  };
}

function makeSnap(platform: string, threshold: number, overrides?: Partial<PlatformSnapshot>): PlatformSnapshot {
  return {
    platform,
    revision: 1,
    descriptor: makeDesc(platform, platform.toUpperCase()),
    globalSettings: { ...DefaultGlobalAISettings, wakeupRiskAccepted: false },
    platformSettings: { autoSwitch: { autoSwitchEnabled: true, threshold, scopeMode: "all" } },
    summary: { platform, total: 1, healthy: 1, abnormal: 0 },
    accounts: [makeAccount(platform, "acc1")],
    groups: [],
    tags: [],
    instances: [],
    proxyProfiles: [PROXY],
    fingerprintProfiles: [],
    accountProxies: { acc1: { mode: "profile", profileId: "px1" } },
    accountFingerprints: {},
    platformProxy: { mode: "profile", profileId: "px1", failClosed: true },
    wakeupTasks: [
      {
        id: "wk1",
        platform,
        name: "Morning Warmup",
        enabled: false,
        mode: "schedule",
        times: ["08:00"],
        accountIds: [],
        createdAt: 1,
      },
    ],
    client: { platform, displayName: platform, detected: true, running: false, clientExeExists: true, diskMatched: true },
    updatedAtMs: 1,
    ...overrides,
  };
}

function makeEnv(callSpy: ReturnType<typeof vi.fn>): AppEnvironment {
  const backend = { call: callSpy, subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
  return { backend, traceManager: new OperationTraceManager({ backend }) };
}

beforeEach(() => {
  const mem = new Map<string, string>();
  Object.defineProperty(window, "localStorage", {
    configurable: true,
    value: {
      get length() { return mem.size; },
      clear: () => mem.clear(),
      getItem: (k: string) => mem.get(k) ?? null,
      key: (i: number) => Array.from(mem.keys())[i] ?? null,
      removeItem: (k: string) => { mem.delete(k); },
      setItem: (k: string, v: string) => { mem.set(k, String(v)); },
    },
  });
});

afterEach(() => {
  cleanup();
});

describe("Round 4 regression checks", () => {
  it("flushes AutomationPanel debounced draft for original platform on switch/unmount and recovers on error", async () => {
    let failNext = false;
    const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.updatePlatformSettings") {
        if (failNext) throw new Error("guard save failed");
        const plat = String(params?.platform ?? "alpha");
        return makeSnap(plat, 25);
      }
      if (method === "ai.platformSnapshot") return makeSnap(String(params?.platform ?? "alpha"), 25);
      return {};
    });
    const env = makeEnv(callSpy);
    const aiStore = createAIStore(env.backend);

    const { rerender } = render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={aiStore}>
            <AutomationPanel platform="alpha" snapshot={makeSnap("alpha", 10)} />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    // 400ms 防抖内从 alpha 切换到 beta，立即按原平台 alpha flush，不串台
    const alphaInput = screen.getByDisplayValue("10");
    fireEvent.change(alphaInput, { target: { value: "25" } });
    rerender(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={aiStore}>
            <AutomationPanel platform="beta" snapshot={makeSnap("beta", 30)} />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      const writes = callSpy.mock.calls.filter((c) => c[0] === "ai.updatePlatformSettings");
      expect(writes).toHaveLength(1);
      const firstParams = writes[0]?.[1] as { platform?: string; settings?: { autoSwitch?: { threshold?: number } } } | undefined;
      expect(firstParams?.platform).toBe("alpha");
      expect(firstParams?.settings?.autoSwitch?.threshold).toBe(25);
    });

    // 保存失败时弹 error toast 并解除 dirty 冻结，保持 OverlayProvider 存活验证卸载 flush
    failNext = true;
    const betaInput = screen.getByDisplayValue("30");
    fireEvent.change(betaInput, { target: { value: "55" } });
    rerender(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={aiStore}>
            <div data-testid="unmounted" />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );
    const errToast = await screen.findByText(/guard save failed/);
    expect(errToast.closest("[data-sonner-toast]")?.getAttribute("data-type")).toBe("error");
    expect(
      callSpy.mock.calls.filter(
        (c) => c[0] === "ai.updatePlatformSettings" && (c[1] as { platform?: string } | undefined)?.platform === "beta",
      ),
    ).toHaveLength(1);

    // 重新挂载测试在位失败后恢复快照同步
    const env2 = makeEnv(callSpy);
    const store2 = createAIStore(env2.backend);
    const view2 = render(
      <AppEnvironmentProvider value={env2}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={store2}>
            <AutomationPanel platform="gamma" snapshot={makeSnap("gamma", 15)} />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );
    fireEvent.change(screen.getByDisplayValue("15"), { target: { value: "66" } });
    await waitFor(() => expect(screen.getAllByText(/guard save failed/).length).toBeGreaterThan(0), { timeout: 1500 });
    view2.rerender(
      <AppEnvironmentProvider value={env2}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={store2}>
            <AutomationPanel platform="gamma" snapshot={makeSnap("gamma", 42)} />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );
    await waitFor(() => expect((screen.getByDisplayValue("42") as HTMLInputElement).value).toBe("42"));
  });

  it("shows Fail-Closed wording on ProxyPoolDialog default delete and routes errors + counts via AIInfraDialogsBridge", async () => {
    const counts = computeInfraBindingCounts(undefined, {
      nova: makeSnap("nova", 10, {
        instances: [
          {
            id: "i1", platform: "nova", name: "I1", launchMode: "app", extensionsMode: "shared",
            syncEditorPrefs: false, profileDir: "C:\\p", fingerprintMode: "bound_profile", fingerprintId: "fp1",
            disableTelemetry: true, proxy: { mode: "profile", profileId: "px1", failClosed: true, webrtcLeakGuard: true, strictDnsGuard: false },
            running: false, isDefault: false, localStateReady: true, createdAt: 1,
          },
        ],
        accountProxies: { a1: { mode: "profile", profileId: "px1" }, a2: { mode: "profile", profileId: "px1" } },
        accountFingerprints: { a1: "fp1" },
      }),
    });
    expect(counts.proxyInstanceCounts.px1).toBe(1);
    expect(counts.proxyAccountCounts.px1).toBe(2);
    expect(counts.fingerprintInstanceCounts.fp1).toBe(1);
    expect(counts.fingerprintAccountCounts.fp1).toBe(1);

    const { unmount } = render(
      <MoteHaloOverlayProvider>
        <ProxyPoolDialog
          open
          platform="nova"
          proxyProfiles={[PROXY]}
          platformDefaultProxy={{ mode: "profile", profileId: "px1", failClosed: true }}
          proxyInstanceCounts={{ px1: 1 }}
          proxyAccountCounts={{ px1: 2 }}
          onClose={vi.fn()}
          onUpsertProxy={vi.fn(async () => null)}
          onDeleteProxy={vi.fn(async () => false)}
          onProbeProxy={vi.fn(async () => null)}
          onProbeAllProxies={vi.fn(async () => null)}
          onSetPlatformDefaultProxy={vi.fn(async () => false)}
        />
      </MoteHaloOverlayProvider>,
    );
    fireEvent.click(screen.getByRole("button", { name: "删除代理 Edge Node" }));
    const dlg = await screen.findByRole("dialog", { name: "确认删除代理节点？" });
    expect(dlg.textContent).toContain("Fail-Closed");
    expect(dlg.textContent).toContain("保持阻断直连");
    expect(dlg.textContent).not.toContain("重置为继承系统代理");
    unmount();

    const callSpy = vi.fn(async (method: string) => {
      if (method === "ai.upsertProxyProfile") throw new Error("bridge proxy save error");
      return {};
    });
    const env = makeEnv(callSpy);
    const aiStore = createAIStore(env.backend);
    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={aiStore}>
            <AIInfraDialogsBridge
              env={env}
              open
              activeDialog={{ kind: "proxies", platform: "nova" }}
              platforms={{ nova: makeSnap("nova", 10) }}
              globalSettings={DefaultGlobalAISettings}
              privacy={false}
              catalog={[makeDesc("nova", "Nova")]}
              allClients={[]}
              platformSettingsByPlatform={{}}
              proxyProfiles={[PROXY]}
              fpProfiles={[]}
              onRefreshProxies={vi.fn(async () => {})}
              onRefreshFingerprints={vi.fn(async () => {})}
              copyText={vi.fn()}
              openExternal={vi.fn()}
              openPath={vi.fn()}
              pickClientExe={vi.fn(async () => null)}
              pickDirectory={vi.fn(async () => null)}
            />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );
    fireEvent.change(await screen.findByPlaceholderText("如：US 静态家宽 #1"), { target: { value: "Bad Node" } });
    fireEvent.change(screen.getByPlaceholderText("socks5h://user:pass@1.2.3.4:1080"), { target: { value: "socks5h://1.2.3.4:1080" } });
    fireEvent.click(screen.getByRole("button", { name: "添加到代理池" }));
    const toast = await screen.findByText(/bridge proxy save error/);
    expect(toast.closest("[data-sonner-toast]")?.getAttribute("data-type")).toBe("error");
  });

  it("shows AccountDetailDialog error states instead of healthy green empty shield", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "ai.getAccountDetail") throw new Error("detail store offline");
      return {};
    });
    const env = makeEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AccountDetailDialog
            open
            account={makeAccount("nova", "acc1")}
            initialTab="risk"
            privacyMode={false}
            nowMs={1_700_000_000_000}
            onClose={vi.fn()}
            onCopyText={vi.fn()}
            onOpenExternal={vi.fn()}
            onOpenEdit={vi.fn()}
          />
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByTestId("risk-timeline-error")).toBeTruthy());
    expect(screen.queryByTestId("risk-timeline-empty")).toBeNull();
    expect(screen.getByTestId("risk-timeline-error").textContent).toContain("detail store offline");
    expect(screen.getByRole("button", { name: "重试" })).toBeTruthy();

    fireEvent.click(screen.getByTestId("account-detail-tab-local"));
    await waitFor(() => expect(screen.getByTestId("local-activity-error")).toBeTruthy());
    expect(screen.getByTestId("local-activity-error").textContent).toContain("detail store offline");
  });

  it("guards WakeupPanel risk confirmation errors and confirms deletion with triple-click lock", async () => {
    let resolveDel: ((v: unknown) => void) | undefined;
    const callSpy = vi.fn((method: string) => {
      if (method === "ai.updateGlobalSettings") return Promise.reject(new Error("risk persist failed"));
      if (method === "ai.deleteWakeupTask") return new Promise((resolve) => { resolveDel = resolve; });
      if (method === "ai.platformSnapshot") return Promise.resolve(makeSnap("nova", 10));
      return Promise.resolve({});
    });
    const env = makeEnv(callSpy);
    const aiStore = createAIStore(env.backend);

    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={aiStore}>
            <WakeupPanel platform="nova" snapshot={makeSnap("nova", 10)} />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    // 风险确认保存失败弹 error Toast 且不启动任务
    fireEvent.click(screen.getByRole("switch", { name: "启用 Morning Warmup" }));
    fireEvent.click(await screen.findByRole("button", { name: "已知晓风险并启用" }));
    const errToast = await screen.findByText(/risk persist failed/);
    expect(errToast.closest("[data-sonner-toast]")?.getAttribute("data-type")).toBe("error");
    expect(callSpy.mock.calls.filter((c) => c[0] === "ai.upsertWakeupTask")).toHaveLength(0);

    // 关掉风险弹窗，测试删除任务确认框 + 取消 + 同步三连点单次 RPC
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    fireEvent.click(screen.getByRole("button", { name: "删除任务" }));
    const delDlg = await screen.findByRole("dialog", { name: "确认删除唤醒任务？" });
    expect(delDlg.textContent).toContain("Morning Warmup");
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(callSpy.mock.calls.filter((c) => c[0] === "ai.deleteWakeupTask")).toHaveLength(0);

    fireEvent.click(screen.getByRole("button", { name: "删除任务" }));
    const confirmBtn = await screen.findByRole("button", { name: "确认删除" });
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    expect(callSpy.mock.calls.filter((c) => c[0] === "ai.deleteWakeupTask")).toHaveLength(1);
    await act(async () => { resolveDel?.({}); });
  });

  it("clears succeeded platform dirty state when AIHubSettingsDialog fails on second platform", async () => {
    const savedCalls: string[] = [];
    let failSecond = true;
    const onSavePlatformSettings = vi.fn(async (pid: string) => {
      savedCalls.push(pid);
      if (pid === "platB" && failSecond) throw new Error("platB save denied");
    });

    render(
      <StrictMode>
        <MoteHaloOverlayProvider>
          <AIHubSettingsDialog
            open
            initialTab="checkin"
            settings={DefaultGlobalAISettings}
            catalog={[makeDesc("platA", "Plat A", true), makeDesc("platB", "Plat B", true)]}
            clients={[]}
            platformSettingsByPlatform={{
              platA: { autoCheckin: { enabled: false, startTime: "08:30", endTime: "10:30" } },
              platB: { autoCheckin: { enabled: false, startTime: "08:30", endTime: "10:30" } },
            }}
            onClose={vi.fn()}
            onSaveGlobal={vi.fn(async () => {})}
            onSavePlatformSettings={onSavePlatformSettings}
            onPickClientExe={vi.fn(async () => null)}
            onPickDirectory={vi.fn(async () => null)}
            onCheckinAllPlatform={vi.fn(async () => {})}
            onListCheckinLogs={vi.fn(async () => [])}
            onClearCheckinLogs={vi.fn(async () => true)}
          />
        </MoteHaloOverlayProvider>
      </StrictMode>,
    );

    // 修改 platA
    fireEvent.click(screen.getByRole("switch", { name: "开启 Plat A 错峰自动签到" }));
    // 切换并修改 platB
    fireEvent.click(screen.getByRole("button", { name: "Plat B" }));
    fireEvent.click(await screen.findByRole("switch", { name: "开启 Plat B 错峰自动签到" }));

    // 首次保存：platA 成功、platB 失败 -> error toast 且弹窗不关闭
    fireEvent.click(screen.getByTestId("aihub-settings-save"));
    const toast = await screen.findByText(/platB save denied/);
    expect(toast.closest("[data-sonner-toast]")?.getAttribute("data-type")).toBe("error");
    expect(savedCalls).toEqual(["platA", "platB"]);

    // 第二次重试保存：platA 已被移出脏集合，仅重传 platB
    failSecond = false;
    savedCalls.length = 0;
    fireEvent.click(screen.getByTestId("aihub-settings-save"));
    await waitFor(() => expect(savedCalls).toEqual(["platB"]));
  });
});
