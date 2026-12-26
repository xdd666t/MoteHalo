import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { OperationTraceManager } from "@motehalo/core-persistence";
import { EnvVaultPanel, HostsPanel } from "../studios/PortsHostsEnvPanels";

function createMockEnv(callSpy: ReturnType<typeof vi.fn>): AppEnvironment {
  const backend = {
    call: callSpy,
    subscribe: vi.fn(() => () => {}),
    close: vi.fn(),
  } as unknown as AppEnvironment["backend"];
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

describe("SysTools Round 2 safety guards", () => {
  it("confirms PATH entry removal with full path, supports Esc cancel, blocks double-click, and supports Undo", async () => {
    const longPath = "C:\\VeryLongToolDirectory\\NestedFolder\\Binaries\\Version2026\\CustomTools";
    let entries = [longPath, "C:\\Keep\\Bin"];
    let resolveRemove: ((v: unknown) => void) | undefined;
    const callSpy = vi.fn((method: string, params?: Record<string, unknown>) => {
      if (method === "systools.inspectEnv") {
        return Promise.resolve({
          userPathEntries: entries.map((path) => ({ path, exists: true, scope: "user" })),
          systemPathEntries: [],
          userVariables: [],
          systemVariables: [],
          userDeadCount: 0,
          systemDeadCount: 0,
          variables: [],
        });
      }
      if (method === "systools.saveUserPath") {
        entries = [...((params?.entries as string[]) ?? [])];
        if (!resolveRemove) {
          return new Promise((resolve) => {
            resolveRemove = resolve;
          });
        }
        return Promise.resolve({});
      }
      return Promise.resolve({});
    });

    render(
      <AppEnvironmentProvider value={createMockEnv(callSpy)}>
        <MoteHaloOverlayProvider>
          <EnvVaultPanel />
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTitle(`移除 PATH 项 ${longPath}`)).toBeTruthy();
    });
    // 取消确认不删
    fireEvent.click(screen.getByTitle(`移除 PATH 项 ${longPath}`));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(new RegExp(longPath.replace(/\\/g, "\\\\")))).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("button", { name: "取消" }));
    expect(callSpy.mock.calls.filter((c) => c[0] === "systools.saveUserPath")).toHaveLength(0);

    // 再次打开确认并同步连点，只调用 1 次 saveUserPath
    fireEvent.click(screen.getByTitle(`移除 PATH 项 ${longPath}`));
    const confirmBtn = await screen.findByRole("button", { name: "移除目录" });
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    expect(callSpy.mock.calls.filter((c) => c[0] === "systools.saveUserPath")).toHaveLength(1);
    expect(callSpy).toHaveBeenCalledWith("systools.saveUserPath", { entries: ["C:\\Keep\\Bin"] });

    resolveRemove?.({});
    const undoBtn = await screen.findByRole("button", { name: "撤销" });
    fireEvent.click(undoBtn);
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("systools.saveUserPath", { entries: [longPath, "C:\\Keep\\Bin"] });
    });
  });

  it("switches Hosts profiles directly when clean and prompts confirm + badge when dirty", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "systools.hostsSnapshot") {
        return {
          systemPath: "C:\\Windows\\System32\\drivers\\etc\\hosts",
          systemContent: "127.0.0.1 system.local",
          profiles: [
            { id: "p1", name: "方案A", content: "127.0.0.1 alpha.local", enabled: true, updatedAt: 1 },
            { id: "p2", name: "方案B", content: "127.0.0.1 beta.local", enabled: false, updatedAt: 2 },
          ],
        };
      }
      if (method === "systools.composeHosts") {
        return { content: "127.0.0.1 composed.local" };
      }
      return {};
    });

    render(
      <AppEnvironmentProvider value={createMockEnv(callSpy)}>
        <MoteHaloOverlayProvider>
          <HostsPanel />
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    const getEditor = () => document.querySelector("textarea") as HTMLTextAreaElement;
    await waitFor(() => {
      expect(getEditor()?.value).toBe("127.0.0.1 system.local");
    });
    expect(screen.queryByTestId("hosts-dirty-badge")).toBeNull();

    // 无修改直切不弹窗
    fireEvent.click(screen.getByRole("button", { name: "方案A" }));
    expect(getEditor().value).toBe("127.0.0.1 alpha.local");
    expect(screen.queryByText("放弃未应用的 Hosts 草稿？")).toBeNull();

    // 修改后显示「未应用」徽标，切方案B或合成启用项弹出二次确认
    fireEvent.change(getEditor(), { target: { value: "127.0.0.1 draft.local" } });
    expect(screen.getByTestId("hosts-dirty-badge").textContent).toBe("未应用");

    fireEvent.click(screen.getByRole("button", { name: "方案B" }));
    expect(await screen.findByText("放弃未应用的 Hosts 草稿？")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(getEditor().value).toBe("127.0.0.1 draft.local");

    fireEvent.click(screen.getByRole("button", { name: "方案B" }));
    fireEvent.click(await screen.findByRole("button", { name: "覆盖草稿" }));
    await waitFor(() => {
      expect(getEditor().value).toBe("127.0.0.1 beta.local");
    });
    expect(screen.queryByTestId("hosts-dirty-badge")).toBeNull();
  });
});
