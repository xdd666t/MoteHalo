// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import type { BackendClient } from "@motehalo/app-desktop-ipc";
import {
  clearSnoozedUpdaterVersions,
  createUpdaterPromptSession,
  registerUpdaterPromptPresenter,
  snoozeUpdaterVersion,
  type UpdaterPromptInfo,
} from "../index";

function createFakeBackend() {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const calls: Array<{ method: string; params: unknown }> = [];
  let checkResponse: Record<string, unknown> = {
    currentVersion: "0.1.0",
    latestVersion: "0.1.0",
    hasUpdate: false,
    phase: "Idle",
  };

  const backend = {
    call: vi.fn(async (method: string, params?: unknown) => {
      calls.push({ method, params });
      if (method === "updater.check") return checkResponse;
      return { ok: true };
    }),
    subscribe: vi.fn((topic: string, fn: (payload: unknown) => void) => {
      let set = listeners.get(topic);
      if (!set) {
        set = new Set();
        listeners.set(topic, set);
      }
      set.add(fn);
      return () => set?.delete(fn);
    }),
  } as unknown as BackendClient;

  return {
    backend,
    calls,
    setCheckResponse(resp: Record<string, unknown>) {
      checkResponse = resp;
    },
    emit(topic: string, payload: unknown) {
      listeners.get(topic)?.forEach((fn) => fn(payload));
    },
  };
}

describe("UpdaterController", () => {
  afterEach(() => {
    registerUpdaterPromptPresenter(null);
    clearSnoozedUpdaterVersions();
  });

  it("opens prompt on startup when a new version is available and respects snooze", async () => {
    const fake = createFakeBackend();
    const presented: UpdaterPromptInfo[] = [];
    registerUpdaterPromptPresenter((info) => {
      presented.push(info);
    });

    fake.setCheckResponse({
      currentVersion: "0.1.0",
      latestVersion: "0.1.1",
      hasUpdate: true,
      readyToInstall: true,
      forceUpdate: false,
      phase: "Ready",
      progressPercent: 100,
      releaseNotes: "- 新增自动更新",
      message: "已完成本地热更新，重启应用即可生效",
    });

    const session = createUpdaterPromptSession({
      backend: fake.backend,
      onInstall: vi.fn(),
    });
    await session.checkOnStartup();
    expect(presented).toHaveLength(1);
    expect(presented[0]?.latestVersion).toBe("0.1.1");
    session.dispose();

    // Snoozed non-force version should not re-open automatically
    snoozeUpdaterVersion("0.1.1");
    const session2 = createUpdaterPromptSession({
      backend: fake.backend,
      onInstall: vi.fn(),
    });
    await session2.checkOnStartup();
    expect(presented).toHaveLength(1);
    session2.dispose();
  });

  it("bypasses snooze when forceUpdate is enabled and streams live progress", () => {
    const fake = createFakeBackend();
    const presented: UpdaterPromptInfo[] = [];
    registerUpdaterPromptPresenter((info) => {
      presented.push(info);
    });

    snoozeUpdaterVersion("0.1.2");
    const session = createUpdaterPromptSession({
      backend: fake.backend,
      onInstall: vi.fn(),
    });

    fake.emit("updater.progress", {
      currentVersion: "0.1.0",
      latestVersion: "0.1.2",
      hasUpdate: true,
      forceUpdate: true,
      phase: "Downloading",
      progressPercent: 42,
      message: "正在下载...",
    });
    fake.emit("updater.progress", {
      currentVersion: "0.1.0",
      latestVersion: "0.1.2",
      hasUpdate: true,
      forceUpdate: true,
      readyToInstall: true,
      phase: "Ready",
      progressPercent: 100,
      message: "请立即重启",
    });

    expect(presented).toHaveLength(2);
    expect(presented[0]?.progressPercent).toBe(42);
    expect(presented[1]?.phase).toBe("Ready");
    expect(presented[1]?.forceUpdate).toBe(true);
    session.dispose();
  });
});
