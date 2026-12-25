import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { motehaloToast } from "@motehalo/core-design-system";
import { setAppLocale } from "@motehalo/core-i18n";
import { OperationTraceManager } from "@motehalo/core-persistence";
import { FileUnlockerCore } from "../studios/FileUnlockerCore";
import { FileUnlockerStudio } from "../studios/FileUnlockerStudio";
import { HostsPanel, PortsPanel } from "../studios/PortsHostsEnvPanels";
import { TaskbarMonitorStudio } from "../studios/TaskbarMonitorStudio";
import { TaskbarPreviewStage } from "../studios/TaskbarPreviewStage";
import { systoolsFeatureManifest } from "../manifest";

function createMockEnv(callSpy: ReturnType<typeof vi.fn>): AppEnvironment {
  const backend = {
    call: callSpy,
    subscribe: vi.fn(() => () => {}),
    close: vi.fn(),
  } as unknown as AppEnvironment["backend"];
  const traceManager = new OperationTraceManager({ backend });
  return { backend, traceManager };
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

describe("systools-ui", () => {
  beforeEach(() => {
    installMemoryLocalStorage();
  });
  it("registers standalone systools route and file-unlocker extra view", () => {
    expect(systoolsFeatureManifest.id).toBe("systools");
    expect(systoolsFeatureManifest.route.label).toBe("系统工具");
    expect(systoolsFeatureManifest.route.pinPlacement).toBe("bottom");
    expect(systoolsFeatureManifest.extraViews?.["file-unlocker"]).toBeDefined();
  });

  it("renders TaskbarMonitorStudio trio capsule preview and persists style switch", async () => {
    const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "systools.taskbarStatus") {
        return {
          state: {
            config: {
              enabled: true,
              style: "trio",
              dock: "left",
              theme: "auto",
              unit: "bytes",
              adapterName: "",
              offsetX: 10,
              floatX: 0,
              floatY: 0,
              locked: false,
              clickThrough: false,
              hideOnFullscreen: true,
              autoStart: true,
            },
            visible: true,
            supported: true,
            systemLightTheme: true,
            hiddenByFullscreen: false,
          },
          latest: {
            uploadBps: 128 * 1024,
            downloadBps: 3.4 * 1024 * 1024,
            cpuPercent: 22,
            memPercent: 58,
            memUsedMb: 9216,
            memTotalMb: 16384,
            adapterName: "WLAN",
            timestampMs: Date.now(),
          },
          history: [],
          adapters: [{ name: "WLAN", description: "Wi-Fi 6", up: true, physical: true, speedMbps: 866 }],
        };
      }
      if (method === "systools.setTaskbarConfig") {
        return {
          config: params,
          visible: Boolean(params?.enabled),
          supported: true,
          systemLightTheme: true,
          hiddenByFullscreen: false,
        };
      }
      return {};
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <TaskbarMonitorStudio />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("taskbar-capsule-preview")).toBeTruthy();
      expect(screen.getAllByText("3.4 MB/s").length).toBeGreaterThanOrEqual(1);
    });

    // 预览底色切换栏：冷浅栏排最左且默认选中
    const coolBtn = screen.getByRole("button", { name: "冷浅栏" });
    const warmBtn = screen.getByRole("button", { name: "暖米栏" });
    const darkBtn = screen.getByRole("button", { name: "深色栏" });
    const backdropGroup = coolBtn.parentElement!;
    expect(Array.from(backdropGroup.querySelectorAll("button")).map((b) => b.textContent)).toEqual([
      "冷浅栏",
      "暖米栏",
      "深色栏",
    ]);
    expect(["rgb(255, 255, 255)", "#FFFFFF", "#ffffff"]).toContain(coolBtn.style.backgroundColor);
    expect(warmBtn.style.backgroundColor).toBe("transparent");
    expect(darkBtn.style.backgroundColor).toBe("transparent");

    // AI 额度仪表样式：超紧凑微点排在左侧且默认选中
    const compactBtn = screen.getByRole("button", { name: "超紧凑微点" });
    const ringBtn = screen.getByRole("button", { name: "微圆环仪表" });
    const modeGroup = compactBtn.parentElement!;
    expect(Array.from(modeGroup.querySelectorAll("button")).map((b) => b.textContent)).toEqual([
      "超紧凑微点",
      "微圆环仪表",
    ]);
    expect(compactBtn.style.backgroundColor).toBe("var(--motehalo-surface)");
    expect(ringBtn.style.backgroundColor).toBe("transparent");

    // 与真实任务栏一致：悬停外框不整体高亮，仅各自独立分区高亮
    const outer = screen.getByTestId("taskbar-capsule-preview");
    const netZone = screen.getByTestId("taskbar-preview-zone-net");
    const perfZone = screen.getByTestId("taskbar-preview-zone-perf");
    const aiZone = screen.getByTestId("taskbar-preview-zone-ai-0");

    fireEvent.mouseEnter(outer);
    expect(outer.style.background).toBe("transparent");
    expect(netZone.style.background).toBe("transparent");
    expect(perfZone.style.background).toBe("transparent");
    expect(aiZone.style.background).toBe("transparent");

    fireEvent.mouseEnter(netZone);
    expect(outer.style.background).toBe("transparent");
    expect(netZone.style.background).toContain("linear-gradient");
    expect(perfZone.style.background).toBe("transparent");
    expect(aiZone.style.background).toBe("transparent");

    fireEvent.mouseLeave(netZone);
    fireEvent.mouseEnter(perfZone);
    expect(outer.style.background).toBe("transparent");
    expect(netZone.style.background).toBe("transparent");
    expect(perfZone.style.background).toContain("linear-gradient");
    expect(aiZone.style.background).toBe("transparent");

    fireEvent.mouseLeave(perfZone);
    fireEvent.mouseEnter(aiZone);
    expect(outer.style.background).toBe("transparent");
    expect(perfZone.style.background).toBe("transparent");
    expect(aiZone.style.background).toContain("linear-gradient");

    fireEvent.click(screen.getByTestId("taskbar-style-minimal"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "systools.setTaskbarConfig",
        expect.objectContaining({ style: "minimal" }),
      );
    });
  });

  it("renders FileUnlockerStudio with HKCU context menu status and locking process unlock action", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "systools.contextMenuStatus") {
        return {
          supported: true,
          registered: true,
          pathMatches: true,
          currentExePath: "C:\\MoteHalo\\MoteHalo.exe",
          registeredExePath: "C:\\MoteHalo\\MoteHalo.exe",
          scope: "HKCU",
          win11Hint: "零管理员写入当前用户注册表",
        };
      }
      if (method === "host.pickPath") {
        return { path: "D:\\demo\\picked-folder" };
      }
      if (method === "systools.unlockerScan") {
        return {
          targetPath: "D:\\demo\\locked.txt",
          exists: true,
          isDir: false,
          isReadOnly: false,
          sizeBytes: 2048,
          isElevated: false,
          hasProtectedLocks: false,
          scanDurationMs: 42,
          processes: [
            {
              pid: 13208,
              name: "explorer.exe",
              exePath: "C:\\Windows\\explorer.exe",
              appType: "explorer",
              handles: [{ handleValue: 96, objectPath: "D:\\demo\\locked.txt", accessMask: 0x12019f, canCloseDirectly: true }],
              handleCount: 1,
              canUnlockWithoutAdmin: true,
              requiresAdmin: false,
              isCriticalSystem: false,
              isExplorer: true,
              source: "nt",
            },
            {
              pid: 4321,
              name: "node.exe",
              exePath: "C:\\Program Files\\nodejs\\node.exe",
              appType: "console",
              handles: [{ handleValue: 128, objectPath: "D:\\demo\\locked.txt", accessMask: 0x12019f, canCloseDirectly: true }],
              handleCount: 1,
              canUnlockWithoutAdmin: true,
              requiresAdmin: false,
              isCriticalSystem: false,
              isExplorer: false,
              source: "nt+rm",
            },
          ],
        };
      }
      if (method === "systools.unlockerAction") {
        return {
          success: true,
          message: "已温和释放 1 个占用句柄",
          closedHandles: 1,
          needsAdminForResidual: false,
          usedElevation: false,
          deleted: false,
          scheduledRebootDelete: false,
        };
      }
      return {};
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <FileUnlockerStudio initialPath="D:\demo\locked.txt" />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("已注册 · 零管理员 HKCU")).toBeTruthy();
      expect(screen.getByText("explorer.exe")).toBeTruthy();
      expect(screen.getByText("桌面外壳 · 禁杀")).toBeTruthy();
      expect(screen.getByText("node.exe")).toBeTruthy();
    });

    // 选文件与选文件夹已合并为单个「浏览」按钮，点击走 host.pickPath
    expect(screen.queryByRole("button", { name: "选文件" })).toBeNull();
    expect(screen.queryByRole("button", { name: "选文件夹" })).toBeNull();
    expect(screen.getByRole("button", { name: "浏览" })).toBeTruthy();

    // explorer.exe 允许释放句柄，但严禁显示「结束进程」按钮（仅普通进程 node.exe 有 1 个结束进程按钮）
    expect(screen.getAllByRole("button", { name: "释放句柄" })).toHaveLength(2);
    expect(screen.getAllByRole("button", { name: "结束进程" })).toHaveLength(1);

    fireEvent.click(screen.getByText("解除占用"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "systools.unlockerAction",
        expect.objectContaining({
          targetPath: "D:\\demo\\locked.txt",
          action: "unlock",
        }),
      );
    });

    // 点击合并后的「浏览」按钮触发统一文件/文件夹选择并重新扫描
    fireEvent.click(screen.getByRole("button", { name: "浏览" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "host.pickPath",
        expect.objectContaining({ title: expect.stringContaining("选定文件夹") }),
      );
      expect(callSpy).toHaveBeenCalledWith(
        "systools.unlockerScan",
        expect.objectContaining({ targetPath: "D:\\demo\\picked-folder" }),
      );
    });

    // 修改输入框但未重新扫描时，禁止误删或解锁旧扫描结果
    const pathInput = screen.getByPlaceholderText(/拖入文件/) as HTMLInputElement;
    fireEvent.change(pathInput, { target: { value: "D:\\demo\\other-unscanned.txt" } });
    await waitFor(() => {
      expect(screen.getByText("路径已修改，尚未扫描")).toBeTruthy();
      expect((screen.getByText("移至回收站").closest("button") as HTMLButtonElement).disabled).toBe(true);
      expect((screen.getByText("解除占用").closest("button") as HTMLButtonElement).disabled).toBe(true);
    });
  });

  it("hides Windows-only file-unlocker tab and uses menu bar label on macOS capabilities", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "host.windowStatus") {
        return {
          attached: true,
          nativeReady: true,
          appVersion: "0.2.0",
          platformKey: "darwin/arm64",
          os: "darwin",
          arch: "arm64",
          capabilities: {
            fileUnlocker: false,
            contextMenu: false,
            registryEnvWrite: false,
            taskbarMonitor: true,
            nativeTrafficLights: true,
          },
          httpBaseUrl: "http://127.0.0.1:18180",
        };
      }
      if (method === "systools.taskbarState") {
        return { config: { enabled: false }, visible: false, supported: true, adapters: [] };
      }
      return {};
    });

    const env = createMockEnv(callSpy);
    const { NavigationProvider } = await import("@motehalo/core-navigation");
    const { SysToolsPage } = await import("../SysToolsPage");
    render(
      <AppEnvironmentProvider value={env}>
        <NavigationProvider
          value={{
            activeRoute: "systools",
            navigate: vi.fn(),
            highlightEngineId: null,
            clearHighlightEngine: vi.fn(),
            openCommandPalette: vi.fn(),
            pendingRelay: null,
            relayToWorkshop: vi.fn(),
            consumeRelay: () => null,
          }}
        >
          <SysToolsPage />
        </NavigationProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("systools-item-taskbar-monitor").textContent).toContain("菜单栏监控");
      expect(screen.getByTestId("systools-mobile-item-taskbar-monitor").textContent).toContain("菜单栏监控");
      expect(screen.queryByTestId("systools-item-file-unlocker")).toBeNull();
      expect(screen.queryByTestId("systools-mobile-item-file-unlocker")).toBeNull();
      expect(screen.getByTestId("split-workbench-mobile-nav").className).toContain("px-3");
      const portsMobile = screen.getByTestId("systools-mobile-item-ports");
      expect(portsMobile.textContent).toContain("端口透视");
      expect(portsMobile.getAttribute("title")).toBe("端口与进程透视");
      expect(portsMobile.className).toContain("px-2");
      expect(portsMobile.className).toContain("gap-1");
      expect(portsMobile.className).toContain("text-[11.5px]");
      expect(screen.getByTestId("systools-mobile-item-hosts").textContent).toContain("Hosts 方案");
      expect(screen.getByTestId("systools-mobile-item-env").textContent).toContain("PATH 环境");
    });
  });

  it("renders PortsPanel error state instead of empty state when RPC fails and recovers on retry", async () => {
    let shouldFail = true;
    const callSpy = vi.fn(async (method: string) => {
      if (method === "systools.listPorts") {
        if (shouldFail) {
          throw new Error("netstat unavailable");
        }
        return {
          ports: [
            { protocol: "TCP", localAddr: "127.0.0.1:8080", port: 8080, state: "LISTENING", pid: 4242, processName: "demo.exe" },
          ],
        };
      }
      return {};
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <PortsPanel />
      </AppEnvironmentProvider>,
    );

    const errState = await screen.findByTestId("ports-error-state");
    expect(errState.textContent).toContain("netstat unavailable");
    expect(screen.queryByText("当前未检测到监听中的端口")).toBeNull();

    shouldFail = false;
    fireEvent.click(screen.getByTestId("ports-retry-btn"));
    await waitFor(() => {
      expect(screen.getByText("demo.exe")).toBeTruthy();
      expect(screen.getByText("4242")).toBeTruthy();
    });
  });

  it("applies compact spacing in FileUnlockerCore so first locking row actions stay accessible", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "systools.unlockerScan") {
        return {
          targetPath: "D:\\demo\\locked.txt",
          exists: true,
          isDir: false,
          isReadOnly: false,
          sizeBytes: 1024,
          isElevated: false,
          hasProtectedLocks: true,
          scanDurationMs: 12,
          processes: [
            {
              pid: 9001,
              name: "app.exe",
              exePath: "C:\\app.exe",
              appType: "console",
              handles: [{ handleValue: 1, objectPath: "D:\\demo\\locked.txt", accessMask: 1, canCloseDirectly: true }],
              handleCount: 1,
              canUnlockWithoutAdmin: true,
              requiresAdmin: false,
              isCriticalSystem: false,
              isExplorer: false,
              source: "nt",
            },
          ],
        };
      }
      return {};
    });

    const env = createMockEnv(callSpy);
    const { container } = render(
      <AppEnvironmentProvider value={env}>
        <FileUnlockerCore targetPath="D:\demo\locked.txt" onTargetPathChange={vi.fn()} compact autoScanOnMount />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("app.exe")).toBeTruthy();
      expect(screen.getByRole("button", { name: "释放句柄" })).toBeTruthy();
      expect(screen.getByRole("button", { name: "结束进程" })).toBeTruthy();
    });
    expect(container.firstElementChild?.className).toContain("gap-2");
    expect(container.firstElementChild?.className).toContain("p-2.5");
  });

  it("uses singular '1 handle' in en-US, shares load-error toast id across panels, keeps Hosts path min-width, hides PID below lg, and avoids taskbar preview collisions", async () => {
    const errSpy = vi.spyOn(motehaloToast, "error");
    const callSpy = vi.fn(async (method: string) => {
      if (method === "systools.listPorts") throw new Error("IPC 0x80070005 denied");
      if (method === "systools.hostsSnapshot") throw new Error("IPC 0x80070005 denied");
      if (method === "systools.unlockerScan") {
        return {
          targetPath: "D:\\demo\\one.txt",
          exists: true,
          isDir: false,
          isReadOnly: false,
          sizeBytes: 512,
          isElevated: false,
          hasProtectedLocks: false,
          scanDurationMs: 5,
          processes: [
            {
              pid: 7001,
              name: "single.exe",
              exePath: "C:\\single.exe",
              appType: "console",
              handles: [{ handleValue: 1, objectPath: "D:\\demo\\one.txt", accessMask: 1, canCloseDirectly: true }],
              handleCount: 1,
              canUnlockWithoutAdmin: true,
              requiresAdmin: false,
              isCriticalSystem: false,
              isExplorer: false,
              source: "nt",
            },
          ],
        };
      }
      return {};
    });

    const env = createMockEnv(callSpy);
    await setAppLocale("en-US");
    try {
      const { unmount: unmountPorts } = render(
        <AppEnvironmentProvider value={env}>
          <PortsPanel />
        </AppEnvironmentProvider>,
      );
      const errState = await screen.findByTestId("ports-error-state");
      expect(errState.innerHTML).toContain("break-words");
      expect(errState.innerHTML).not.toContain("break-all");
      expect(screen.getByRole("columnheader", { name: "PID" }).className).toContain("hidden");
      expect(screen.getByRole("columnheader", { name: "PID" }).className).toContain("md:table-cell");
      unmountPorts();

      const { unmount: unmountHosts } = render(
        <AppEnvironmentProvider value={env}>
          <HostsPanel />
        </AppEnvironmentProvider>,
      );
      await waitFor(() => {
        const loadCalls = errSpy.mock.calls.filter(([msg]) => msg === "IPC 0x80070005 denied");
        expect(loadCalls.length).toBeGreaterThanOrEqual(2);
        const ids = loadCalls.map(([, opts]) => opts?.id);
        expect(new Set(ids).size).toBe(1);
        expect(ids[0]).toBe("systools-load-error:IPC 0x80070005 denied");
      });
      expect(document.body.innerHTML).toContain("sm:min-w-[160px]");
      unmountHosts();

      const { unmount: unmountUnlocker } = render(
        <AppEnvironmentProvider value={env}>
          <FileUnlockerCore targetPath="D:\demo\one.txt" onTargetPathChange={vi.fn()} compact autoScanOnMount />
        </AppEnvironmentProvider>,
      );
      await waitFor(() => expect(screen.getByText("1 handle")).toBeTruthy());
      expect(screen.queryByText("1 handles")).toBeNull();
      unmountUnlocker();

      const { unmount: unmountPreview } = render(
        <TaskbarPreviewStage
          config={{
            enabled: true,
            style: "trio",
            dock: "tray-left",
            theme: "auto",
            unit: "bytes",
            adapterName: "",
            offsetX: 10,
            floatX: 0,
            floatY: 0,
            locked: false,
            clickThrough: false,
            hideOnFullscreen: true,
            autoStart: true,
          }}
          sample={{ uploadBps: 1024, downloadBps: 2048, cpuPercent: 12, memPercent: 45, memUsedMb: 4096, memTotalMb: 8192, adapterName: "WLAN", timestampMs: 1 }}
          aiQuota={{ platforms: [], updatedAt: 0 }}
          backdrop="cool"
          onChangeBackdrop={vi.fn()}
        />,
      );
      const bar = screen.getByTestId("taskbar-preview-bar");
      expect(bar.className).not.toContain("justify-between");
      const icons = screen.getByTestId("taskbar-preview-icons");
      expect(icons.className).toContain("hidden");
      expect(icons.className).toContain("lg:flex");
      const iconChildren = Array.from(icons.children);
      expect(iconChildren.length).toBe(4);
      expect(iconChildren[2].className).toContain("2xl:flex");
      expect(iconChildren[3].className).toContain("2xl:flex");
      const capsule = screen.getByTestId("taskbar-capsule-preview");
      expect(capsule.className).toContain("shrink-0");
      unmountPreview();
    } finally {
      errSpy.mockRestore();
      await setAppLocale("zh-CN");
    }
  });

  it("hides kill button and shows protected shield badge for protected system processes in PortsPanel", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "systools.listPorts") {
        return {
          ports: [
            { protocol: "TCP", localAddr: "0.0.0.0:135", port: 135, state: "LISTENING", pid: 888, processName: "svchost.exe", protected: true },
            { protocol: "TCP", localAddr: "127.0.0.1:5173", port: 5173, state: "LISTENING", pid: 2222, processName: "node.exe", protected: false },
          ],
        };
      }
      return {};
    });
    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <PortsPanel />
      </AppEnvironmentProvider>,
    );

    const badge = await screen.findByTestId("port-protected-888");
    expect(badge.textContent).toContain("系统保护");
    expect(screen.getAllByRole("button", { name: "结束" })).toHaveLength(1);
    expect(screen.getByTestId("ports-toolbar")).toBeTruthy();

    const addrHeader = screen.getByRole("columnheader", { name: "监听地址" });
    const procHeader = screen.getByRole("columnheader", { name: "进程名" });
    expect(addrHeader.className).toContain("max-w-[130px]");
    expect(addrHeader.className).toContain("xl:max-w-[180px]");
    expect(addrHeader.className).toContain("truncate");
    expect(procHeader.className).toContain("max-w-[120px]");
    expect(procHeader.className).toContain("xl:max-w-[180px]");
    expect(procHeader.className).toContain("truncate");

    const addrCell = screen.getByTitle("0.0.0.0:135");
    expect(addrCell.className).toContain("max-w-[130px]");
    expect(addrCell.className).toContain("truncate");
    const procCell = screen.getByTitle("svchost.exe");
    expect(procCell.className).toContain("max-w-[120px]");
    expect(procCell.className).toContain("truncate");
  });
});
