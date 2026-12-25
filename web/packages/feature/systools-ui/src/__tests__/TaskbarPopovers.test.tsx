import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { setAppLocale } from "@motehalo/core-i18n";
import { OperationTraceManager } from "@motehalo/core-persistence";
import { systoolsFeatureManifest } from "../manifest";
import { NetRadarTabsCard } from "../popover/NetRadarTabsCard";
import { TaskbarNetPopover } from "../popover/TaskbarNetPopover";
import { TaskbarPerfPopover } from "../popover/TaskbarPerfPopover";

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

describe("taskbar net & perf popovers", () => {
  beforeEach(() => {
    installMemoryLocalStorage();
  });
  it("registers both taskbar-net-popover and taskbar-perf-popover extraViews", () => {
    expect(systoolsFeatureManifest.extraViews?.["taskbar-net-popover"]).toBeDefined();
    expect(systoolsFeatureManifest.extraViews?.["taskbar-perf-popover"]).toBeDefined();
  });

  it("renders TaskbarNetPopover, probes latency, filters & kills port process inline", async () => {
    const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "systools.netRadar") {
        return {
          latest: {
            uploadBps: 12 * 1024,
            downloadBps: 256 * 1024,
            cpuPercent: 10,
            memPercent: 50,
            memUsedMb: 8192,
            memTotalMb: 16384,
            adapterName: "Intel(R) Wi-Fi 6E AX211 160MHz",
            timestampMs: Date.now(),
          },
          history: [
            { uploadBps: 4096, downloadBps: 102400, cpuPercent: 8, memPercent: 49, memUsedMb: 8000, memTotalMb: 16384, adapterName: "Intel(R) Wi-Fi 6E AX211 160MHz", timestampMs: Date.now() - 1000 },
            { uploadBps: 12288, downloadBps: 262144, cpuPercent: 10, memPercent: 50, memUsedMb: 8192, memTotalMb: 16384, adapterName: "Intel(R) Wi-Fi 6E AX211 160MHz", timestampMs: Date.now() },
          ],
          unit: "bytes",
          adapterName: "Intel(R) Wi-Fi 6E AX211 160MHz",
          adapters: [{ name: "Intel(R) Wi-Fi 6E AX211 160MHz", description: "Wi-Fi 6E", up: true, physical: true, speedMbps: 2402 }],
          activeAdapter: {
            name: "Intel(R) Wi-Fi 6E AX211 160MHz",
            description: "Wi-Fi 6E",
            ipv4: "192.168.1.42",
            gateway: "192.168.1.1",
            speedMbps: 2402,
            physical: true,
            isWireless: true,
          },
          proxy: {
            enabled: true,
            server: "127.0.0.1:7897",
            bypass: "",
            canToggle: true,
            activeTunName: "",
          },
          sessionRxBytes: 50 * 1024 * 1024,
          sessionTxBytes: 8 * 1024 * 1024,
          peakUpBps: 12288,
          peakDownBps: 262144,
          activeConns: [{ processName: "chrome.exe", count: 14, samplePid: 4321, remoteHint: "1.1.1.1:443" }],
          listeningPorts: [
            { protocol: "TCP", localAddr: "127.0.0.1:3000", port: 3000, state: "LISTENING", pid: 8888, processName: "node.exe" },
          ],
          hostsProfiles: [{ id: "h1", name: "本地开发", enabled: true, entryCount: 3 }],
          updatedAtMs: Date.now(),
        };
      }
      if (method === "systools.taskbarStatus") {
        return { state: { config: { enabled: true, unit: "bytes", adapterName: "" } } };
      }
      if (method === "systools.probeLatency") {
        return {
          items: [
            { id: "gateway", label: "网关", target: "192.168.1.1:53", latencyMs: 2, ok: true },
            { id: "cn", label: "国内", target: "223.5.5.5:53", latencyMs: 18, ok: true },
            { id: "global", label: "国际", target: "1.1.1.1:443", latencyMs: 92, ok: true },
          ],
          checkedAt: Date.now(),
        };
      }
      if (method === "systools.killProcess") {
        expect(params).toEqual({ pid: 8888 });
        return { ok: true };
      }
      if (method === "host.writeClipboard") {
        return { ok: true };
      }
      return { ok: true };
    });

    const env = createMockEnv(callSpy);
    render(
      <AppEnvironmentProvider value={env}>
        <TaskbarNetPopover />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByText("192.168.1.42")).toBeTruthy());
    expect(screen.getByText("chrome.exe")).toBeTruthy();
    const adapterSelect = screen.getByTestId("net-adapter-select");
    expect(adapterSelect.getAttribute("role")).toBe("combobox");
    expect(adapterSelect.getAttribute("title")).toBe("Intel(R) Wi-Fi 6E AX211 160MHz (2402 Mbps)");
    expect(document.querySelectorAll("select").length).toBe(0);

    fireEvent.click(screen.getByTestId("net-action-probe-latency"));
    await waitFor(() => expect(screen.getByTestId("net-latency-strip")).toBeTruthy());
    expect(screen.getByText("18ms")).toBeTruthy();

    fireEvent.click(screen.getByTestId("net-tab-ports"));
    await waitFor(() => expect(screen.getByTestId("net-port-row-3000")).toBeTruthy());
    fireEvent.click(screen.getByTestId("net-port-kill-8888"));
    fireEvent.click(screen.getByTestId("net-port-confirm-kill-8888"));
    await waitFor(() =>
      expect(callSpy).toHaveBeenCalledWith("systools.killProcess", { pid: 8888 }),
    );
  });

  it("renders TaskbarPerfPopover, switches sort, trims memory, and protects system processes", async () => {
    const uaSpy = vi
      .spyOn(window.navigator, "userAgent", "get")
      .mockReturnValue("Mozilla/5.0 (Windows NT 10.0; Win64; x64)");
    try {
      const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
        if (method === "systools.perfRadar") {
          return {
            latest: {
              uploadBps: 0,
              downloadBps: 0,
              cpuPercent: 18,
              memPercent: 54,
              memUsedMb: 17408,
              memTotalMb: 32768,
              commitUsedMb: 20480,
              commitTotalMb: 40960,
              uptimeSec: 7200,
              adapterName: "WLAN",
              timestampMs: Date.now(),
            },
            history: [
              { uploadBps: 0, downloadBps: 0, cpuPercent: 12, memPercent: 53, memUsedMb: 17000, memTotalMb: 32768, adapterName: "WLAN", timestampMs: Date.now() - 1000 },
              { uploadBps: 0, downloadBps: 0, cpuPercent: 18, memPercent: 54, memUsedMb: 17408, memTotalMb: 32768, adapterName: "WLAN", timestampMs: Date.now() },
            ],
            logicalCores: 8,
            totalProcesses: 140,
            uptimeSec: 7200,
            perCoreCpu: [10, 22, 8, 40, 15, 72, 12, 9],
            sortBy: params?.sortBy === "cpu" ? "cpu" : "mem",
            processGroups: [
              {
                name: "chrome.exe",
                displayName: "chrome",
                count: 6,
                cpuPercent: 4.5,
                memoryMb: 1840,
                exePath: "C:\\Program Files\\Google\\Chrome\\chrome.exe",
                protected: false,
                primaryPid: 5501,
                pids: [
                  { pid: 5501, cpuPercent: 3.0, memoryMb: 1200 },
                  { pid: 5502, cpuPercent: 1.5, memoryMb: 640 },
                ],
              },
              {
                name: "explorer.exe",
                displayName: "explorer",
                count: 1,
                cpuPercent: 1.1,
                memoryMb: 120,
                protected: true,
                primaryPid: 1020,
                pids: [{ pid: 1020, cpuPercent: 1.1, memoryMb: 120 }],
              },
            ],
            disks: [
              { drive: "C:", label: "Windows", usedGb: 180, freeGb: 60, totalGb: 240, usedPercent: 75 },
            ],
            updatedAtMs: Date.now(),
          };
        }
        if (method === "systools.trimMemory") {
          return { trimmedCount: 38, freedMb: 640, beforeAvailMb: 15000, afterAvailMb: 15640 };
        }
        return { ok: true };
      });

      const env = createMockEnv(callSpy);
      render(
        <AppEnvironmentProvider value={env}>
          <TaskbarPerfPopover />
        </AppEnvironmentProvider>,
      );

      await waitFor(() => expect(screen.getByTestId("perf-per-core-bars")).toBeTruthy());
      expect(screen.getByTestId("perf-proc-chrome")).toBeTruthy();
      expect(screen.queryByTestId("perf-kill-1020")).toBeNull();
      expect(document.title).toBe("MoteHalo · 性能与进程");
      expect(screen.getByTestId("taskbar-perf-popover").textContent).toContain(" / ");
      const protectedRow = screen.getByTestId("perf-proc-explorer");
      expect(protectedRow.querySelectorAll('[aria-hidden="true"]').length).toBeGreaterThanOrEqual(1);

      fireEvent.click(screen.getByTestId("perf-sort-cpu"));
      await waitFor(() =>
        expect(callSpy).toHaveBeenCalledWith("systools.perfRadar", { sortBy: "cpu" }),
      );

      fireEvent.click(screen.getByTestId("perf-action-trim-memory"));
      await waitFor(() => {
        const noticeEl = screen.getByTestId("perf-popover-notice");
        expect(noticeEl.textContent).toContain("38");
        expect(noticeEl.parentElement?.className).toContain("absolute");
      });

      fireEvent.click(screen.getByTestId("perf-disk-C"));
      expect(callSpy).toHaveBeenCalledWith("systools.openDrive", { drive: "C:" });
    } finally {
      uaSpy.mockRestore();
    }
  });

  it("uses singular '1 rule' for hosts profile with single entry in en-US locale", async () => {
    await setAppLocale("en-US");
    try {
      render(
        <NetRadarTabsCard
          activeTab="hosts"
          onChangeTab={vi.fn()}
          activeConns={[]}
          totalListeningPorts={0}
          filteredPorts={[]}
          portQuery=""
          onPortQueryChange={vi.fn()}
          confirmKillPid={null}
          killingPid={null}
          onRequestKillPid={vi.fn()}
          onConfirmKillPid={vi.fn()}
          hostsProfiles={[{ id: "h-one", name: "Single Rule", enabled: true, entryCount: 1 }]}
          hostsBusyId={null}
          onToggleHosts={vi.fn()}
        />,
      );
      expect(screen.getByText("1 rule")).toBeTruthy();
      expect(screen.queryByText("1 rules")).toBeNull();
    } finally {
      await setAppLocale("zh-CN");
    }
  });
});
