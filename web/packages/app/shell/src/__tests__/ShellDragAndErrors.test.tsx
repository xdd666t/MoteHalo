import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider, MoteHaloThemeProvider } from "@motehalo/core-design-system";
import { OperationTraceKeys, OperationTraceManager } from "@motehalo/core-persistence";
import { ShellPage } from "../ShellPage";
import { CommandPaletteDialog } from "../CommandPaletteDialog";

function createEnv(callSpy: ReturnType<typeof vi.fn>): AppEnvironment {
  const backend = {
    call: callSpy,
    subscribe: vi.fn(() => () => {}),
    close: vi.fn(),
    isLegacyMoteHost: () => false,
    subscribeLegacyHost: () => () => {},
  } as unknown as AppEnvironment["backend"];
  return { backend, traceManager: new OperationTraceManager({ backend }) };
}

afterEach(() => {
  cleanup();
});

describe("Shell drag overlay recovery and quick action error toasts", () => {
  it("resets drag overlay on blur, dragend, visibilitychange and never drifts negative on extra dragleave", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "host.windowStatus") return { appVersion: "0.2.0", platformKey: "windows/amd64", maximized: false };
      if (method === "trace.snapshot") return { values: {} };
      if (method === "settings.snapshot") return { settings: { locale: "zh-CN", appearance: { themeMode: "light" }, behavior: {} } };
      if (method === "settings.update") throw new Error("theme disk full");
      return {};
    });

    const env = createEnv(callSpy);
    env.traceManager.set("settings.theme_mode", "light");
    const wasDarkBefore = document.documentElement.classList.contains("dark");

    const { container } = render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloThemeProvider>
          <MoteHaloOverlayProvider>
            <ShellPage routeRenderers={{}} />
          </MoteHaloOverlayProvider>
        </MoteHaloThemeProvider>
      </AppEnvironmentProvider>,
    );
    const root = container.firstElementChild as HTMLElement;
    const filesTransfer = { types: ["Files"], files: [] };

    // 连续 dragleave 不得导致计数为负
    fireEvent.dragLeave(root, { dataTransfer: filesTransfer });
    fireEvent.dragLeave(root, { dataTransfer: filesTransfer });
    fireEvent.dragEnter(root, { dataTransfer: filesTransfer });
    expect(await screen.findByLabelText("拖拽投递文件")).toBeTruthy();

    // blur 立即复位
    act(() => { window.dispatchEvent(new Event("blur")); });
    await waitFor(() => expect(screen.queryByLabelText("拖拽投递文件")).toBeNull());

    // dragend 立即复位
    fireEvent.dragEnter(root, { dataTransfer: filesTransfer });
    expect(await screen.findByLabelText("拖拽投递文件")).toBeTruthy();
    act(() => { window.dispatchEvent(new Event("dragend")); });
    await waitFor(() => expect(screen.queryByLabelText("拖拽投递文件")).toBeNull());

    // visibilitychange hidden 立即复位
    fireEvent.dragEnter(root, { dataTransfer: filesTransfer });
    expect(await screen.findByLabelText("拖拽投递文件")).toBeTruthy();
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
    act(() => { document.dispatchEvent(new Event("visibilitychange")); });
    await waitFor(() => expect(screen.queryByLabelText("拖拽投递文件")).toBeNull());
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });

    // 快捷切主题保存失败必须弹错误 Toast，且主题与 Trace 均保持原值
    fireEvent.click(screen.getByRole("button", { name: "切换明暗主题" }));
    const themeToast = await screen.findByText(/theme disk full/);
    expect(themeToast.closest("[data-sonner-toast]")?.getAttribute("data-type")).toBe("error");
    expect(env.traceManager.get("settings.theme_mode")).toBe("light");
    expect(document.documentElement.classList.contains("dark")).toBe(wasDarkBefore);
  });

  it("shows error toast and keeps locale and trace unchanged when CommandPalette locale switch fails to persist", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "settings.snapshot") return { settings: { locale: "zh-CN", appearance: { themeMode: "light" }, behavior: {} } };
      if (method === "settings.update") throw new Error("locale save denied");
      return {};
    });
    const env = createEnv(callSpy);
    env.traceManager.set(OperationTraceKeys.settingsLocale, "zh-CN");

    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <CommandPaletteDialog open onClose={vi.fn()} onNavigate={vi.fn()} />
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    fireEvent.click(await screen.findByText("切换界面语言为 English"));
    const localeToast = await screen.findByText(/locale save denied/);
    expect(localeToast.closest("[data-sonner-toast]")?.getAttribute("data-type")).toBe("error");
    expect(env.traceManager.get(OperationTraceKeys.settingsLocale)).toBe("zh-CN");
  });
});
