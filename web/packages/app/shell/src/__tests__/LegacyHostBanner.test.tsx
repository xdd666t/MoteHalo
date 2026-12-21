import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloI18nProvider } from "@motehalo/core-i18n";
import { LegacyHostBanner } from "../LegacyHostBanner";

function makeEnv(opts: {
  legacy: boolean;
  onCall?: (method: string, params?: unknown) => Promise<unknown>;
}) {
  let legacy = opts.legacy;
  const listeners = new Set<() => void>();
  const call = vi.fn(opts.onCall ?? (async () => ({})));
  const env = {
    backend: {
      isLegacyMoteHost: () => legacy,
      subscribeLegacyHost: (fn: () => void) => {
        listeners.add(fn);
        return () => listeners.delete(fn);
      },
      call,
    },
    traceManager: { get: () => "", set: () => {} },
  } as unknown as AppEnvironment;
  return {
    env,
    call,
    triggerLegacy: () => {
      legacy = true;
      for (const fn of listeners) fn();
    },
  };
}

describe("LegacyHostBanner", () => {
  it("stays hidden for MoteHalo hosts and appears once legacy Mote host is detected", () => {
    const { env, triggerLegacy } = makeEnv({ legacy: false });
    render(
      <MoteHaloI18nProvider>
        <AppEnvironmentProvider value={env}>
          <LegacyHostBanner />
        </AppEnvironmentProvider>
      </MoteHaloI18nProvider>,
    );
    expect(screen.queryByTestId("shell-legacy-host-banner")).toBeNull();
    act(() => triggerLegacy());
    expect(screen.getByTestId("shell-legacy-host-banner")).toBeTruthy();
  });

  it("launches sibling MoteHalo.exe and opens install folder on button clicks", async () => {
    const { env, call } = makeEnv({
      legacy: true,
      onCall: async (method) => {
        if (method === "host.automationInfo") {
          return {
            cliPath: "D:\\MySoftware\\Tool\\Mote\\mote-cli.exe",
            cliDetected: true,
            dataDir: "C:\\Users\\demo\\AppData\\Local\\Mote",
          };
        }
        return { ok: true };
      },
    });
    render(
      <MoteHaloI18nProvider>
        <AppEnvironmentProvider value={env}>
          <LegacyHostBanner />
        </AppEnvironmentProvider>
      </MoteHaloI18nProvider>,
    );

    fireEvent.click(screen.getByText("重启至 MoteHalo"));
    await waitFor(() => {
      expect(call).toHaveBeenCalledWith("host.openPath", {
        path: "D:\\MySoftware\\Tool\\Mote\\MoteHalo.exe",
      });
    });

    fireEvent.click(screen.getByText("打开安装目录"));
    await waitFor(() => {
      expect(call).toHaveBeenCalledWith("host.showInFolder", {
        path: "D:\\MySoftware\\Tool\\Mote\\mote-cli.exe",
      });
    });
  });
});
