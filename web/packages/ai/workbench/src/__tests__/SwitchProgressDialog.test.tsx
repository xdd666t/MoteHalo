import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AIStoreContext, createAIStore, type ProgressEvent, type SwitchResult } from "@motehalo/ai-sdk";
import { SwitchProgressDialog } from "../dialogs/account/SwitchProgressDialog";
import { AIProgressBannerHost } from "../AIProgressBannerHost";

function createMockBackend() {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  let resolveSwitch: ((res: SwitchResult) => void) | null = null;
  let rejectSwitch: ((err: Error) => void) | null = null;
  let switchCalls = 0;

  const backend = {
    call: vi.fn((method: string) => {
      if (method === "ai.switchAccount") {
        switchCalls += 1;
        return new Promise<SwitchResult>((resolve, reject) => {
          resolveSwitch = resolve;
          rejectSwitch = reject;
        });
      }
      return Promise.resolve(null);
    }),
    subscribe: vi.fn((topic: string, cb: (payload: unknown) => void) => {
      const set = listeners.get(topic) ?? new Set();
      set.add(cb);
      listeners.set(topic, set);
      return () => {
        set.delete(cb);
      };
    }),
    onStatusChange: () => () => {},
    getStatus: () => "connected",
  } as never;

  return {
    backend,
    emitProgress(ev: ProgressEvent) {
      for (const cb of listeners.get("ai.progress") ?? []) {
        cb(ev);
      }
    },
    resolveSwitch(res: SwitchResult) {
      resolveSwitch?.(res);
    },
    rejectSwitch(err: Error) {
      rejectSwitch?.(err);
    },
    getSwitchCalls: () => switchCalls,
  };
}

describe("SwitchProgressDialog", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  it("streams 6-step switch progress, supports minimize/restore, and closes immediately on clean success", async () => {
    const mock = createMockBackend();
    const store = createAIStore(mock.backend);

    render(
      <AIStoreContext.Provider store={store}>
        <SwitchProgressDialog />
        <AIProgressBannerHost />
      </AIStoreContext.Provider>,
    );

    let pendingPromise: Promise<SwitchResult> | null = null;
    act(() => {
      pendingPromise = store.getState().switchAccount({ platform: "demo", id: "acc_1" });
    });

    expect(screen.getByTestId("aihub-switch-progress-dialog")).toBeTruthy();
    expect(screen.getByTestId("switch-step-prepare").getAttribute("data-status")).toBe("running");

    act(() => {
      mock.emitProgress({
        taskId: "sw_demo_1",
        kind: "switch_account",
        platform: "demo",
        accountId: "acc_1",
        trigger: "manual",
        phase: "cooldown",
        detail: "贴近人工操作节奏，约 3.4s 后模拟桌面启动",
        cooldownMs: 4000,
        done: 3,
        completed: 3,
        total: 6,
        succeeded: 0,
        failed: 0,
        label: "alice@example.com",
        status: "running",
        steps: [
          { key: "prepare", title: "校验与切前快照", status: "done", elapsedMs: 120 },
          { key: "stop_client", title: "优雅退出客户端", status: "done", elapsedMs: 2400 },
          { key: "write_creds", title: "同步账号凭据", status: "done", elapsedMs: 80 },
          { key: "cooldown", title: "自然冷却等待", status: "running", detail: "贴近人工操作节奏，约 3.4s 后模拟桌面启动" },
          { key: "launch_client", title: "模拟桌面启动", status: "pending" },
          { key: "verify", title: "核验状态就绪", status: "pending" },
        ],
      });
    });

    expect(screen.getByTestId("switch-step-cooldown").getAttribute("data-status")).toBe("running");
    expect(screen.getAllByText("贴近人工操作节奏，约 3.4s 后模拟桌面启动").length).toBeGreaterThan(0);

    // 转入后台收起为右下角胶囊，再点击恢复弹窗
    fireEvent.click(screen.getByTestId("switch-progress-minimize"));
    expect(screen.getByTestId("aihub-switch-minimized-pill")).toBeTruthy();
    fireEvent.click(screen.getByLabelText("展开切号进度弹窗"));
    expect(screen.getByTestId("aihub-switch-progress-dialog")).toBeTruthy();

    // 切号完成 -> 无告警时立即关闭弹窗（无需等待倒计时）
    await act(async () => {
      mock.resolveSwitch({
        platform: "demo",
        accountId: "acc_1",
        accountLabel: "alice@example.com",
        operationId: "sw_demo_1",
        restarted: true,
        credentialsVerified: true,
        clientReady: true,
        message: "已核对目标凭据，客户端已重新启动",
      });
      await pendingPromise;
    });

    expect(store.getState().switchSession).toBeNull();
    store.dispose?.();
  });

  it("stays open when switch completes with a restart warning", async () => {
    const mock = createMockBackend();
    const store = createAIStore(mock.backend);

    render(
      <AIStoreContext.Provider store={store}>
        <SwitchProgressDialog />
        <AIProgressBannerHost />
      </AIStoreContext.Provider>,
    );

    let pendingPromise: Promise<SwitchResult> | null = null;
    act(() => {
      pendingPromise = store.getState().switchAccount({ platform: "demo", id: "acc_warn" });
    });

    await act(async () => {
      mock.resolveSwitch({
        platform: "demo",
        accountId: "acc_warn",
        accountLabel: "warn@example.com",
        operationId: "sw_warn_1",
        restarted: false,
        restartWarn: "凭据已切换，但客户端未自动启动，请手动打开",
        credentialsVerified: true,
        clientReady: false,
        message: "凭据已切换",
      });
      await pendingPromise;
    });

    expect(store.getState().switchSession).not.toBeNull();
    expect(screen.getByText("切号已完成（有提示）")).toBeTruthy();
    expect(screen.getByTestId("switch-progress-diagnostic").textContent).toContain("请手动打开");
    store.dispose?.();
  });

  it("stays open on failure with exact diagnostic and retry button, while ignoring auto-switch popups", async () => {
    const mock = createMockBackend();
    const store = createAIStore(mock.backend);

    render(
      <AIStoreContext.Provider store={store}>
        <SwitchProgressDialog />
        <AIProgressBannerHost />
      </AIStoreContext.Provider>,
    );

    // 后台自动切号事件绝不弹出前端模态框
    act(() => {
      mock.emitProgress({
        taskId: "sw_auto_1",
        kind: "switch_account",
        platform: "demo",
        accountId: "acc_2",
        trigger: "auto",
        phase: "stop_client",
        done: 1,
        completed: 1,
        total: 6,
        succeeded: 0,
        failed: 0,
        label: "bob@example.com",
        status: "running",
      });
    });
    expect(screen.queryByTestId("aihub-switch-progress-dialog")).toBeNull();

    // 手动切号失败：保持展开并支持点击重试
    let failedReq: Promise<SwitchResult> | null = null;
    act(() => {
      failedReq = store.getState().switchAccount({ platform: "demo", id: "acc_2" });
    });
    await act(async () => {
      mock.rejectSwitch(new Error("未找到客户端路径，请在 AI 中心设置中指定"));
      await failedReq?.catch(() => {});
    });

    expect(screen.getByText("切号未完成")).toBeTruthy();
    expect(screen.getByTestId("switch-progress-diagnostic").textContent).toContain("未找到客户端路径");
    expect(screen.getByText("去指定路径")).toBeTruthy();

    fireEvent.click(screen.getByTestId("switch-progress-retry"));
    expect(mock.getSwitchCalls()).toBe(2);
    store.dispose?.();
  });
});
