import React, { Suspense } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render } from "@testing-library/react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { useScopedStore } from "@motehalo/core-foundation";
import { createShellStore } from "../store/shellStore";

vi.mock("@motehalo/core-design-system", async () => {
  const actual = await vi.importActual<typeof import("@motehalo/core-design-system")>(
    "@motehalo/core-design-system",
  );
  return {
    ...actual,
    showMoteHaloToast: vi.fn(),
  };
});

import { showMoteHaloToast } from "@motehalo/core-design-system";

beforeEach(() => {
  vi.clearAllMocks();
});

afterEach(() => {
  cleanup();
});

describe("BUG-1: createShellStore deferEffects prevents Suspense/StrictMode subscription leaks", () => {
  it("delivers each host.toast exactly once under Suspense retry + StrictMode and cleans up on unmount", async () => {
    const topicListeners = new Map<string, Set<(payload: unknown) => void>>();
    const call = vi.fn(async () => ({}));
    const env = {
      backend: {
        call,
        setHttpBaseUrl: () => {},
        setSessionToken: () => {},
        subscribe: (topic: string, fn: (payload: unknown) => void) => {
          let set = topicListeners.get(topic);
          if (!set) {
            set = new Set();
            topicListeners.set(topic, set);
          }
          set.add(fn);
          return () => {
            set?.delete(fn);
          };
        },
      },
      traceManager: {
        get: () => "",
        set: () => {},
        hydrateFromBackend: async () => {},
        applyRemoteUpdates: () => {},
      },
    } as unknown as AppEnvironment;

    let shouldSuspend = true;
    let resolveSuspend: (() => void) | undefined;
    const suspensePromise = new Promise<void>((resolve) => {
      resolveSuspend = () => {
        shouldSuspend = false;
        resolve();
      };
    });

    const SuspendedShellHarness: React.FC = () => {
      useScopedStore(() => createShellStore(env, { deferEffects: true }));
      if (shouldSuspend) {
        throw suspensePromise;
      }
      return <div data-testid="mounted-shell" />;
    };

    const { unmount } = render(
      <React.StrictMode>
        <Suspense fallback={<div data-testid="fallback" />}>
          <SuspendedShellHarness />
        </Suspense>
      </React.StrictMode>,
    );

    // Discarded render under Suspense must register ZERO topic listeners and send ZERO RPCs
    expect(topicListeners.get("host.toast")?.size ?? 0).toBe(0);
    expect(call).not.toHaveBeenCalled();

    await act(async () => {
      resolveSuspend?.();
      await suspensePromise;
    });

    expect(topicListeners.get("host.toast")?.size).toBe(1);

    act(() => {
      for (const fn of topicListeners.get("host.toast") ?? []) {
        fn({ message: "tray switch failed", tone: "error" });
      }
    });
    expect(showMoteHaloToast).toHaveBeenCalledTimes(1);
    expect(showMoteHaloToast).toHaveBeenCalledWith("tray switch failed", { tone: "error" });

    unmount();
    expect(topicListeners.get("host.toast")?.size ?? 0).toBe(0);

    vi.clearAllMocks();
    act(() => {
      for (const fn of topicListeners.get("host.toast") ?? []) {
        fn({ message: "after unmount", tone: "error" });
      }
    });
    expect(showMoteHaloToast).not.toHaveBeenCalled();
  });
});
