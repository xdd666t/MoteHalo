import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AITraceKeys, type CLIStatusItem } from "@motehalo/ai-sdk";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { OperationTraceManager } from "@motehalo/core-persistence";
import "../../../locales/zh-CN";
import { CLIManagerDialog } from "../CLIManagerDialog";

const ITEMS: CLIStatusItem[] = [
  {
    id: "alpha.cli",
    platform: "alpha",
    displayName: "Alpha CLI",
    packageName: "@example/alpha",
    description: "Official Alpha CLI",
    available: true,
    compatible: true,
    state: "ready",
    version: "0.14.0",
    latestVersion: "0.15.0",
    updateAvailable: true,
    binaryPath: "C:/tools/alpha.exe",
    source: "npm",
    upgradeStrategy: "package_manager",
    upgradeCommand: "npm install -g @example/alpha@latest",
    installCommand: "npm install -g @example/alpha@latest",
    releaseUrl: "https://example.com/releases",
    customPathKey: "alpha_cli",
    usesConfiguredPath: false,
    canUpgrade: true,
    installPhase: "installed",
    checkedAtMs: Date.now(),
  },
  {
    id: "beta.cli",
    platform: "beta",
    displayName: "Beta CLI",
    packageName: "beta",
    description: "Official Beta CLI",
    available: true,
    compatible: true,
    state: "ready",
    version: "2.0.0",
    latestVersion: "2.0.0",
    updateAvailable: false,
    binaryPath: "C:/tools/beta.exe",
    configuredPath: "C:/tools/beta.exe",
    usesConfiguredPath: true,
    source: "override",
    upgradeStrategy: "managed_direct",
    installCommand: "curl -fsSL https://example.com/install.sh | bash",
    customPathKey: "beta_cli",
    canUpgrade: true,
    installPhase: "installed",
    checkedAtMs: Date.now(),
  },
];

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

function makeTestEnv(callSpy: ReturnType<typeof vi.fn>) {
  const backend = { call: callSpy, subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
  const traceManager = new OperationTraceManager({ backend });
  return { env: { backend, traceManager } as AppEnvironment, traceManager };
}

describe("CLIManagerDialog", () => {
  it("loads CLI statuses, displays version transition, expands details with trace persistence, and triggers actions", async () => {
    const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.listManagedCLIs") return { items: ITEMS };
      if (method === "ai.startCLIUpgrade") {
        const id = String(params?.id);
        const found = ITEMS.find((x) => x.id === id) ?? ITEMS[0]!;
        return { ...found, installing: true, installPhase: "downloading", targetVersion: "0.15.0", receivedBytes: 512, totalBytes: 1024 };
      }
      if (method === "ai.setCLICustomPath") {
        const id = String(params?.id);
        const found = ITEMS.find((x) => x.id === id) ?? ITEMS[0]!;
        return { ...found, configuredPath: String(params?.path || ""), usesConfiguredPath: Boolean(params?.path) };
      }
      if (method === "ai.openCLIDirectory") return { ok: true, dir: "C:/tools" };
      return {};
    });

    const onUpdateCountChange = vi.fn();
    const onPickClientExe = vi.fn(async () => "C:/custom/alpha.exe");
    const onCopyText = vi.fn();
    const onOpenExternal = vi.fn();
    const { env, traceManager } = makeTestEnv(callSpy);

    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <CLIManagerDialog
            open
            onClose={vi.fn()}
            onUpdateCountChange={onUpdateCountChange}
            onCopyText={onCopyText}
            onOpenExternal={onOpenExternal}
            onPickClientExe={onPickClientExe}
          />
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("cli-card-alpha.cli")).toBeTruthy();
      expect(screen.getByTestId("cli-card-beta.cli")).toBeTruthy();
    });

    expect(callSpy).toHaveBeenCalledWith("ai.listManagedCLIs", { checkRemote: true, forceRemote: false });
    expect(onUpdateCountChange).toHaveBeenCalledWith(1);
    expect(screen.getByTestId("cli-upgrade-all-btn")).toBeTruthy();
    expect(screen.getByText("v0.14.0")).toBeTruthy();
    expect(screen.getByText("v0.15.0")).toBeTruthy();

    fireEvent.click(screen.getByTestId("cli-expand-alpha.cli"));
    await waitFor(() => {
      expect(traceManager.get(AITraceKeys.aiCliManagerExpandedIds)).toBe('["alpha.cli"]');
    });

    fireEvent.click(screen.getByTestId("cli-open-dir-alpha.cli"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("ai.openCLIDirectory", { path: "C:/tools/alpha.exe" });
    });

    fireEvent.click(screen.getByTestId("cli-pick-path-alpha.cli"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("ai.setCLICustomPath", { id: "alpha.cli", path: "C:/custom/alpha.exe" });
    });

    fireEvent.click(screen.getByTestId("cli-check-all-btn"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("ai.listManagedCLIs", { checkRemote: true, forceRemote: true });
    });

    fireEvent.click(screen.getByTestId("cli-upgrade-alpha.cli"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("ai.startCLIUpgrade", { id: "alpha.cli", preferManaged: false });
      expect(screen.getByTestId("cli-progress-alpha.cli")).toBeTruthy();
    });
  });

  it("offers managed fallback upgrade when package manager upgrade fails", async () => {
    const failedItem: CLIStatusItem = {
      ...ITEMS[0]!,
      installPhase: "failed",
      installMethod: "package_manager",
      canFallbackManaged: true,
      installError: "npm EACCES permission denied",
    };
    const callSpy = vi.fn(async (method: string) => {
      if (method === "ai.listManagedCLIs") return { items: [failedItem] };
      if (method === "ai.startCLIUpgrade") return { ...failedItem, installing: true, installPhase: "checking", installError: "" };
      return {};
    });
    const { env } = makeTestEnv(callSpy);

    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <CLIManagerDialog
            open
            onClose={vi.fn()}
            onUpdateCountChange={vi.fn()}
            onCopyText={vi.fn()}
            onOpenExternal={vi.fn()}
            onPickClientExe={vi.fn(async () => null)}
          />
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("cli-error-alpha.cli")).toBeTruthy();
    });
    expect(screen.getByText("npm EACCES permission denied")).toBeTruthy();
    fireEvent.click(screen.getByTestId("cli-fallback-alpha.cli"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("ai.startCLIUpgrade", { id: "alpha.cli", preferManaged: true });
    });
  });
});
