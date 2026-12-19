import React from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  AppEnvironmentProvider,
  useBackendEventInvalidation,
  useRpcMutation,
  useRpcQuery,
  type AppEnvironment,
} from "../index";

afterEach(() => {
  cleanup();
});

function createMockEnv(
  callImpl: (method: string, params?: unknown) => Promise<unknown>,
) {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const callSpy = vi.fn(callImpl);
  const backend = {
    call: callSpy,
    subscribe: vi.fn((topic: string, fn: (payload: unknown) => void) => {
      if (!listeners.has(topic)) listeners.set(topic, new Set());
      listeners.get(topic)!.add(fn);
      return () => {
        listeners.get(topic)?.delete(fn);
      };
    }),
  };
  const env = {
    backend,
    traceManager: {
      get: () => "",
      set: () => {},
    },
  } as unknown as AppEnvironment;

  const emit = (topic: string, payload: unknown) => {
    listeners.get(topic)?.forEach((fn) => fn(payload));
  };

  return { env, callSpy, emit };
}

describe("TanStack Query RPC bridge in @motehalo/app-desktop-ipc", () => {
  it("loads typed RPC data via useRpcQuery and reuses cache across sibling consumers", async () => {
    const { env, callSpy } = createMockEnv(async (method) => {
      if (method === "diagnostics.queryLogs") {
        return { entries: [{ id: "1", level: "INFO", scope: "core", message: "boot ok", timestamp: 1 }] };
      }
      return {};
    });

    const Consumer: React.FC<{ id: string }> = ({ id }) => {
      const q = useRpcQuery("diagnostics.queryLogs", { limit: 50 });
      return <div data-testid={id}>{(q.data?.entries?.length ?? 0).toString()}</div>;
    };

    render(
      <AppEnvironmentProvider value={env}>
        <Consumer id="c1" />
        <Consumer id="c2" />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("c1").textContent).toBe("1");
      expect(screen.getByTestId("c2").textContent).toBe("1");
    });
    expect(callSpy).toHaveBeenCalledTimes(1);
  });

  it("invalidates query caches via useRpcMutation and useBackendEventInvalidation", async () => {
    let version = 1;
    const { env, emit } = createMockEnv(async (method) => {
      if (method === "diagnostics.queryLogs") {
        return { entries: [{ id: String(version), level: "INFO", scope: "core", message: `v${version}`, timestamp: version }] };
      }
      if (method === "diagnostics.clearLogs") {
        version += 1;
        return { ok: true };
      }
      return {};
    });

    const Panel: React.FC = () => {
      const q = useRpcQuery("diagnostics.queryLogs", { limit: 10 });
      const clearMut = useRpcMutation("diagnostics.clearLogs", {
        invalidateMethods: ["diagnostics.queryLogs"],
      });
      useBackendEventInvalidation("host.appForeground", ["diagnostics.queryLogs"]);
      return (
        <div>
          <span data-testid="ver">{String((q.data?.entries?.[0] as { message?: string } | undefined)?.message ?? "")}</span>
          <button type="button" onClick={() => clearMut.mutate({})}>
            clear
          </button>
        </div>
      );
    };

    render(
      <AppEnvironmentProvider value={env}>
        <Panel />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => expect(screen.getByTestId("ver").textContent).toBe("v1"));

    fireEvent.click(screen.getByRole("button", { name: "clear" }));
    await waitFor(() => expect(screen.getByTestId("ver").textContent).toBe("v2"));

    version = 3;
    emit("host.appForeground", { reason: "focus" });
    await waitFor(() => expect(screen.getByTestId("ver").textContent).toBe("v3"));
  });
});
