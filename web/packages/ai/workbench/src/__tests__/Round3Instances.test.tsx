import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { OperationTraceManager } from "@motehalo/core-persistence";
import "../locales/zh-CN";
import {
  AIStoreContext,
  AITraceKeys,
  DefaultGlobalAISettings,
  createAIStore,
  type ManagedInstance,
  type PlatformDescriptor,
  type PlatformSnapshot,
  type ProxyProfileView,
  type DeviceFingerprintProfile,
} from "@motehalo/ai-sdk";
import { InstancesPanel } from "../panels/instances/InstancesPanel";
import { InstanceEditorDialog } from "../dialogs/infra/InstanceEditorDialog";
import { ProxyPoolDialog } from "../dialogs/infra/ProxyPoolDialog";
import { FingerprintVaultDialog } from "../dialogs/infra/FingerprintVaultDialog";

const PROXY: ProxyProfileView = {
  id: "px1",
  name: "US Residential",
  scheme: "socks5h",
  host: "10.0.0.1",
  port: 1080,
  displayEndpoint: "socks5h://10.0.0.1:1080",
  hasPassword: false,
  createdAt: 1,
  updatedAt: 1,
};

const FP: DeviceFingerprintProfile = {
  id: "fp1",
  name: "Main FP",
  source: "generated",
  machineId: "a".repeat(64),
  macMachineId: "b".repeat(64),
  devDeviceId: "11111111-1111-4111-8111-111111111111",
  sqmId: "{11111111-1111-4111-8111-111111111111}",
  serviceMachineId: "22222222-2222-4222-8222-222222222222",
  cliMachineId: "",
  createdAt: 1,
  updatedAt: 1,
};

const INST_1: ManagedInstance = {
  id: "inst1",
  platform: "nova",
  name: "Work Instance",
  bindAccountId: "acc1",
  launchMode: "app",
  extensionsMode: "shared",
  syncEditorPrefs: false,
  profileDir: "C:\\MoteHalo\\Profiles\\VeryLongIsolatedDirectoryName\\nova\\inst1",
  fingerprintMode: "bound_profile",
  fingerprintId: "fp1",
  disableTelemetry: true,
  proxy: { mode: "profile", profileId: "px1", failClosed: true, webrtcLeakGuard: true, strictDnsGuard: false },
  running: false,
  isDefault: false,
  localStateReady: true,
  createdAt: 1,
};

const INST_2: ManagedInstance = {
  ...INST_1,
  id: "inst2",
  name: "Backup Instance",
  fingerprintMode: "auto_isolated",
  fingerprintId: "",
  proxy: { mode: "profile", profileId: "px1", failClosed: false, webrtcLeakGuard: true, strictDnsGuard: false },
};

const DEMO_DESC: PlatformDescriptor = {
  id: "nova",
  displayName: "Nova",
  shortName: "Nova",
  microCode: "NV",
  brandColorLight: "#2563eb",
  brandColorDark: "#60a5fa",
  glyphKind: "nova",
  subtitle: "",
  order: 1,
  defaultPinned: true,
  supportsOAuth: false,
  supportsCheckin: false,
  supportsUsage: false,
  supportsLive: false,
  supportsMulti: true,
  supportsWakeup: false,
};

const SNAP: PlatformSnapshot = {
  platform: "nova",
  revision: 1,
  descriptor: DEMO_DESC,
  globalSettings: DefaultGlobalAISettings,
  platformSettings: {},
  summary: {
    platform: "nova",
    total: 1,
    healthy: 1,
    abnormal: 0,
  },
  accounts: [
    {
      id: "acc1",
      platform: "nova",
      identity: "owner@example.com",
      priority: 1,
      requiresReauth: false,
      hasCredentials: true,
      projection: {
        id: "acc1",
        platform: "nova",
        title: "owner@example.com",
        planLabel: "PRO",
        tierKey: "pro",
        health: "healthy",
        score: 100,
        primaryMetric: "100%",
        searchHaystack: "owner@example.com",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      createdAt: 1,
      lastUsedAt: 1,
      lastRefreshedAt: 1,
    },
  ],
  groups: [],
  tags: [],
  instances: [INST_1, INST_2],
  proxyProfiles: [PROXY],
  fingerprintProfiles: [FP],
  accountProxies: {},
  accountFingerprints: {},
  platformProxy: { mode: "profile", profileId: "px1" },
  wakeupTasks: [],
  client: {
    platform: "nova",
    displayName: "Nova",
    detected: true,
    running: false,
    clientExeExists: true,
    diskMatched: true,
  },
  updatedAtMs: 1,
};

function makeEnv(callSpy: ReturnType<typeof vi.fn>): AppEnvironment {
  const backend = { call: callSpy, subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
  return { backend, traceManager: new OperationTraceManager({ backend }) };
}

beforeEach(() => {
  const store = new Map<string, string>();
  Object.defineProperty(window, "localStorage", {
    configurable: true,
    value: {
      get length() { return store.size; },
      clear: () => store.clear(),
      getItem: (k: string) => store.get(k) ?? null,
      key: (i: number) => Array.from(store.keys())[i] ?? null,
      removeItem: (k: string) => { store.delete(k); },
      setItem: (k: string, v: string) => { store.set(k, String(v)); },
    },
  });
});

afterEach(() => {
  cleanup();
});

describe("Round 3 instances, proxy pool, fingerprint vault, and editor", () => {
  it("confirms managed instance deletion with full path, cancels on Esc, and blocks double-click confirm", async () => {
    let resolveDel: ((v: unknown) => void) | undefined;
    const callSpy = vi.fn((method: string) => {
      if (method === "ai.deleteInstance") {
        return new Promise((resolve) => { resolveDel = resolve; });
      }
      if (method === "ai.platformSnapshot") return Promise.resolve(SNAP);
      return Promise.resolve({});
    });
    const env = makeEnv(callSpy);
    const aiStore = createAIStore(env.backend);

    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={aiStore}>
            <InstancesPanel platform="nova" snapshot={SNAP} />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    const delBtns = screen.getAllByRole("button", { name: "删除实例" });
    fireEvent.click(delBtns[0]);
    const dlg = await screen.findByRole("dialog");
    expect(dlg.textContent).toContain("Work Instance");
    expect(dlg.textContent).toContain("owner@example.com");
    expect(dlg.textContent).toContain(INST_1.profileDir);

    // Esc 仅关闭确认框，不删实例
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(callSpy.mock.calls.filter((c) => c[0] === "ai.deleteInstance")).toHaveLength(0);

    // 双击确认仅发 1 次 RPC
    fireEvent.click(delBtns[0]);
    const confirmBtn = await screen.findByRole("button", { name: "确认删除" });
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    expect(callSpy.mock.calls.filter((c) => c[0] === "ai.deleteInstance")).toHaveLength(1);
    await act(async () => { resolveDel?.({}); });
  });

  it("shows bound counts and default proxy reset warning, preserves form drafts on error, and blocks double-click delete", async () => {
    let resolveProxyDel: ((v: unknown) => void) | undefined;
    let resolveSave: ((v: null) => void) | undefined;
    let resolveProbe: ((v: null) => void) | undefined;
    let resolveProbeAll: ((v: null) => void) | undefined;
    const onDeleteProxy = vi.fn(() => new Promise<boolean>((resolve) => { resolveProxyDel = () => resolve(true); }));
    const onUpsertProxy = vi.fn(() => new Promise<null>((resolve) => { resolveSave = resolve; }));
    const onProbeProxy = vi.fn(() => new Promise<null>((resolve) => { resolveProbe = resolve; }));
    const onProbeAllProxies = vi.fn(() => new Promise<null>((resolve) => { resolveProbeAll = resolve; }));

    render(
      <MoteHaloOverlayProvider>
        <ProxyPoolDialog
          open
          platform="nova"
          proxyProfiles={[PROXY]}
          platformDefaultProxy={{ mode: "profile", profileId: "px1" }}
          proxyInstanceCounts={{ px1: 2 }}
          proxyAccountCounts={{ px1: 3 }}
          onClose={vi.fn()}
          onUpsertProxy={onUpsertProxy}
          onDeleteProxy={onDeleteProxy}
          onProbeProxy={onProbeProxy}
          onProbeAllProxies={onProbeAllProxies}
          onSetPlatformDefaultProxy={vi.fn(async () => false)}
        />
      </MoteHaloOverlayProvider>,
    );

    // 失败时绝不清空代理草稿表单，且同一 tick 三连点仅发 1 次保存
    const nameInput = await screen.findByPlaceholderText("如：US 静态家宽 #1");
    fireEvent.change(nameInput, { target: { value: "Draft Proxy" } });
    fireEvent.change(screen.getByPlaceholderText("socks5h://user:pass@1.2.3.4:1080"), { target: { value: "socks5h://1.2.3.4:1080" } });
    const saveBtn = screen.getByRole("button", { name: "添加到代理池" });
    fireEvent.click(saveBtn);
    fireEvent.click(saveBtn);
    fireEvent.click(saveBtn);
    expect(onUpsertProxy).toHaveBeenCalledTimes(1);
    await act(async () => { resolveSave?.(null); });
    expect((nameInput as HTMLInputElement).value).toBe("Draft Proxy");

    // 单节点探活与全部探活互斥锁 + 同 tick 三连点防抖
    const probeBtn = screen.getByRole("button", { name: "测试代理 US Residential" });
    const probeAllBtn = screen.getByRole("button", { name: "全部实测出口 IP" });
    fireEvent.click(probeBtn);
    fireEvent.click(probeBtn);
    fireEvent.click(probeBtn);
    fireEvent.click(probeAllBtn);
    expect(onProbeProxy).toHaveBeenCalledTimes(1);
    expect(onProbeAllProxies).toHaveBeenCalledTimes(0);
    await act(async () => { resolveProbe?.(null); });

    fireEvent.click(probeAllBtn);
    fireEvent.click(probeAllBtn);
    fireEvent.click(probeAllBtn);
    expect(onProbeAllProxies).toHaveBeenCalledTimes(1);
    await act(async () => { resolveProbeAll?.(null); });

    // 删代理展示实例数 2、账号数 3 及平台默认重置说明，连点只触发 1 次
    fireEvent.click(screen.getByRole("button", { name: "删除代理 US Residential" }));
    const dlg = await screen.findByRole("dialog", { name: "确认删除代理节点？" });
    expect(dlg.textContent).toContain("2");
    expect(dlg.textContent).toContain("3 个账号");
    expect(dlg.textContent).toContain("默认代理");
    const confirmBtn = screen.getByRole("button", { name: "确认删除" });
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    expect(onDeleteProxy).toHaveBeenCalledTimes(1);
    await act(async () => { resolveProxyDel?.(true); });

    cleanup();
    let resolveGen: ((v: null) => void) | undefined;
    let resolveCap: ((v: null) => void) | undefined;
    let resolveFpSave: ((v: null) => void) | undefined;
    const onDeleteFp = vi.fn(async () => true);
    const onGenerateFp = vi.fn(() => new Promise<null>((resolve) => { resolveGen = resolve; }));
    const onCaptureFp = vi.fn(() => new Promise<null>((resolve) => { resolveCap = resolve; }));
    const onUpsertFp = vi.fn(() => new Promise<null>((resolve) => { resolveFpSave = resolve; }));
    render(
      <MoteHaloOverlayProvider>
        <FingerprintVaultDialog
          open
          platform="nova"
          profiles={[FP]}
          fingerprintInstanceCounts={{ fp1: 1 }}
          onClose={vi.fn()}
          onGenerate={onGenerateFp}
          onCaptureHost={onCaptureFp}
          onUpsert={onUpsertFp}
          onDelete={onDeleteFp}
        />
      </MoteHaloOverlayProvider>,
    );
    const genBtn = screen.getByTestId("fingerprint-generate-btn");
    fireEvent.click(genBtn);
    fireEvent.click(genBtn);
    fireEvent.click(genBtn);
    expect(onGenerateFp).toHaveBeenCalledTimes(1);
    await act(async () => { resolveGen?.(null); });

    const capBtn = screen.getByRole("button", { name: "只读采集 nova 宿主指纹" });
    fireEvent.click(capBtn);
    fireEvent.click(capBtn);
    fireEvent.click(capBtn);
    expect(onCaptureFp).toHaveBeenCalledTimes(1);
    await act(async () => { resolveCap?.(null); });

    fireEvent.change(screen.getByPlaceholderText("如：主力美区工作机"), { target: { value: "Draft FP" } });
    const fpSaveBtn = screen.getByRole("button", { name: "保存档案" });
    fireEvent.click(fpSaveBtn);
    fireEvent.click(fpSaveBtn);
    fireEvent.click(fpSaveBtn);
    expect(onUpsertFp).toHaveBeenCalledTimes(1);
    await act(async () => { resolveFpSave?.(null); });
    expect((screen.getByPlaceholderText("如：主力美区工作机") as HTMLInputElement).value).toBe("Draft FP");

    fireEvent.click(screen.getByRole("button", { name: "删除指纹 Main FP" }));
    const fpDlg = await screen.findByRole("dialog", { name: "确认删除设备指纹档案？" });
    expect(fpDlg.textContent).toContain("Main FP");
    expect(fpDlg.textContent).toContain("1");
    fireEvent.click(screen.getByRole("button", { name: "确认删除" }));
    await waitFor(() => expect(onDeleteFp).toHaveBeenCalledWith("fp1"));
  });

  it("keeps instance delete confirm dialog open and emits error toast when deletion fails", async () => {
    const callSpy = vi.fn((method: string) => {
      if (method === "ai.deleteInstance") {
        return Promise.reject(new Error("instance delete denied"));
      }
      if (method === "ai.platformSnapshot") return Promise.resolve(SNAP);
      return Promise.resolve({});
    });
    const env = makeEnv(callSpy);
    const aiStore = createAIStore(env.backend);

    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <AIStoreContext.Provider store={aiStore}>
            <InstancesPanel platform="nova" snapshot={SNAP} />
          </AIStoreContext.Provider>
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    fireEvent.click(screen.getAllByRole("button", { name: "删除实例" })[0]);
    fireEvent.click(await screen.findByRole("button", { name: "确认删除" }));
    const toastMsg = await screen.findByText(/instance delete denied/);
    const toastEl = toastMsg.closest("[data-sonner-toast]");
    expect(toastEl?.getAttribute("data-type")).toBe("error");
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  it("persists InstanceEditorDialog tab via traceManager and shows probe errors in-place", async () => {
    const callSpy = vi.fn(async () => ({}));
    const env = makeEnv(callSpy);
    const onProbe = vi.fn(async () => ({
      reachable: false,
      latencyMs: 0,
      countryMatched: false,
      error: "SOCKS5 handshake refused",
      checkedAt: 1,
    }));

    const { rerender } = render(
      <MoteHaloOverlayProvider>
        <InstanceEditorDialog
          open
          platform="nova"
          traceManager={env.traceManager}
          editingInstance={null}
          defaultName="Test Inst"
          accountOptions={[{ id: "acc1", label: "owner@example.com" }]}
          proxyProfiles={[PROXY]}
          fingerprintProfiles={[FP]}
          onClose={vi.fn()}
          onSave={vi.fn(async () => null)}
          onPickDirectory={vi.fn(async () => null)}
          onProbeProxyBinding={onProbe}
          onOpenProxyPool={vi.fn()}
          onOpenFingerprintVault={vi.fn()}
        />
      </MoteHaloOverlayProvider>,
    );

    fireEvent.click(screen.getByTestId("inst-tab-proxy"));
    expect(env.traceManager.get(AITraceKeys.aiInstanceEditorActiveTab)).toBe("proxy");

    // 探测失败就地显示错误原因
    fireEvent.click(screen.getByTestId("instance-probe-proxy-btn"));
    await waitFor(() => {
      expect(screen.getByText(/SOCKS5 handshake refused/)).toBeTruthy();
    });

    // 关闭重开后仍恢复 proxy 页签
    rerender(
      <MoteHaloOverlayProvider>
        <InstanceEditorDialog
          open={false}
          platform="nova"
          traceManager={env.traceManager}
          editingInstance={null}
          defaultName="Test Inst"
          accountOptions={[{ id: "acc1", label: "owner@example.com" }]}
          proxyProfiles={[PROXY]}
          fingerprintProfiles={[FP]}
          onClose={vi.fn()}
          onSave={vi.fn(async () => null)}
          onPickDirectory={vi.fn(async () => null)}
          onProbeProxyBinding={onProbe}
          onOpenProxyPool={vi.fn()}
          onOpenFingerprintVault={vi.fn()}
        />
      </MoteHaloOverlayProvider>,
    );
    rerender(
      <MoteHaloOverlayProvider>
        <InstanceEditorDialog
          open
          platform="nova"
          traceManager={env.traceManager}
          editingInstance={null}
          defaultName="Test Inst"
          accountOptions={[{ id: "acc1", label: "owner@example.com" }]}
          proxyProfiles={[PROXY]}
          fingerprintProfiles={[FP]}
          onClose={vi.fn()}
          onSave={vi.fn(async () => null)}
          onPickDirectory={vi.fn(async () => null)}
          onProbeProxyBinding={onProbe}
          onOpenProxyPool={vi.fn()}
          onOpenFingerprintVault={vi.fn()}
        />
      </MoteHaloOverlayProvider>,
    );
    expect(screen.getByTestId("instance-probe-proxy-btn")).toBeTruthy();
  });
});
