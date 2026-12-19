import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  OperationTraceKeys,
  OperationTraceManager,
  registerTraceMigration,
  registerTraceNamespace,
  type OperationTraceKey,
  type TraceBackendTransport,
} from "../index";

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

describe("OperationTraceManager", () => {
  beforeEach(() => {
    installMemoryLocalStorage();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("persists single and batch trace updates to localStorage and flushes to backend", () => {
    const call = vi.fn(async () => ({}));
    const backend = { call } as unknown as TraceBackendTransport;
    const mgr = new OperationTraceManager({ backend });

    mgr.set(OperationTraceKeys.settingsActiveTab, "backup");
    mgr.setBatch({
      [OperationTraceKeys.shellActiveRoute]: "systools",
      [OperationTraceKeys.settingsThemeMode]: "dark",
      [OperationTraceKeys.toolboxSearchQuery]: "pdf",
    });

    // 同步恢复（模拟新窗口/页面重建）
    const restored = new OperationTraceManager({ backend });
    expect(restored.get(OperationTraceKeys.settingsActiveTab)).toBe("backup");
    expect(restored.get(OperationTraceKeys.shellActiveRoute)).toBe("systools");
    expect(restored.get(OperationTraceKeys.settingsThemeMode)).toBe("dark");
    expect(restored.get(OperationTraceKeys.toolboxSearchQuery)).toBe("pdf");

    // 立即 flush 应一次性写入 SQLite 批量 RPC
    mgr.flush();
    expect(call).toHaveBeenCalledWith("trace.writeBatch", {
      updates: {
        [OperationTraceKeys.settingsActiveTab]: "backup",
        [OperationTraceKeys.shellActiveRoute]: "systools",
        [OperationTraceKeys.settingsThemeMode]: "dark",
        [OperationTraceKeys.toolboxSearchQuery]: "pdf",
      },
    });

    mgr.dispose();
    restored.dispose();
  });

  it("hydrates missing local values from backend SQLite snapshot and preserves lazy-loaded feature keys", async () => {
    const call = vi.fn(async (method: string) => {
      if (method === "trace.snapshot") {
        return {
          [OperationTraceKeys.settingsActiveTab]: "backup",
          "demo.lazy_key": "from_sqlite",
        };
      }
      return {};
    });
    const backend = { call } as unknown as TraceBackendTransport;
    const mgr = new OperationTraceManager({ backend });
    const listener = vi.fn();
    mgr.subscribe(listener);

    await mgr.hydrateFromBackend();
    expect(mgr.get(OperationTraceKeys.settingsActiveTab)).toBe("backup");
    expect(mgr.get("demo.lazy_key" as OperationTraceKey)).toBe("from_sqlite");
    expect(listener).toHaveBeenCalledTimes(1);

    mgr.dispose();
  });

  it("supports decentralized namespace registration and legacy migration hooks", () => {
    window.localStorage.setItem(
      "motehalo.operation_trace.v1",
      JSON.stringify({
        "demo_ns.legacy_flag": "enabled",
      }),
    );
    const call = vi.fn(async () => ({}));
    const backend = { call } as unknown as TraceBackendTransport;
    const mgr = new OperationTraceManager({ backend });

    registerTraceNamespace({
      prefix: "demo_ns",
      defaults: {
        "demo_ns.v2_flag": "off",
      },
    });
    registerTraceMigration("demo_ns", (raw, values) => {
      if (raw["demo_ns.legacy_flag"] === "enabled" && values["demo_ns.v2_flag"] === "off") {
        values["demo_ns.v2_flag"] = "migrated_on";
      }
    });

    expect(mgr.get("demo_ns.v2_flag" as OperationTraceKey)).toBe("migrated_on");
    mgr.dispose();
  });

  it("clears stale dynamic keys on replace-mode remote update and passes keepalive on lifecycle flush", () => {
    const call = vi.fn(async () => ({}));
    const backend = { call } as unknown as TraceBackendTransport;
    const mgr = new OperationTraceManager({ backend });

    mgr.set("ai.tab_filter_stale" as OperationTraceKey, '{"sortBy":"quota_desc"}');
    mgr.flush({ keepalive: true });
    expect(call).toHaveBeenCalledWith(
      "trace.writeBatch",
      { updates: { "ai.tab_filter_stale": '{"sortBy":"quota_desc"}' } },
      { keepalive: true },
    );

    const changed = mgr.applyRemoteUpdates(
      {
        [OperationTraceKeys.shellActiveRoute]: "ai-overview",
        "ai.tab_filter_fresh": '{"sortBy":"recent"}',
      },
      { replace: true },
    );
    expect(changed).toBe(true);
    expect(mgr.get("ai.tab_filter_stale" as OperationTraceKey)).toBe("");
    expect(mgr.get("ai.tab_filter_fresh" as OperationTraceKey)).toBe('{"sortBy":"recent"}');

    // 重新构造模拟重启，确认 localStorage 中已无幽灵动态键
    const reopened = new OperationTraceManager({ backend });
    expect(reopened.get("ai.tab_filter_stale" as OperationTraceKey)).toBe("");
    expect(reopened.get("ai.tab_filter_fresh" as OperationTraceKey)).toBe('{"sortBy":"recent"}');

    mgr.dispose();
    reopened.dispose();
  });

  it("applies remote trace updates live without echoing back to backend", () => {
    const call = vi.fn(async () => ({}));
    const backend = { call } as unknown as TraceBackendTransport;
    const mgr = new OperationTraceManager({ backend });
    const listener = vi.fn();
    mgr.subscribe(listener);

    const changed = mgr.applyRemoteUpdates({
      [OperationTraceKeys.shellActiveRoute]: "systools",
      [OperationTraceKeys.settingsBackupSubTab]: "local",
      "ai.sub_tab_demo": "instances",
    });
    expect(changed).toBe(true);
    expect(listener).toHaveBeenCalledTimes(1);
    expect(mgr.get(OperationTraceKeys.shellActiveRoute)).toBe("systools");
    expect(mgr.get(OperationTraceKeys.settingsBackupSubTab)).toBe("local");
    expect(mgr.get("ai.sub_tab_demo" as OperationTraceKey)).toBe("instances");

    mgr.flush();
    expect(call).not.toHaveBeenCalled();
    mgr.dispose();
  });
});
