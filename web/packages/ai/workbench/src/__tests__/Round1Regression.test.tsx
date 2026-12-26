import React, { Suspense } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import {
  clearAIPlatformPlugins,
  DefaultGlobalAISettings,
  registerAIPlatformPlugin,
  type OverviewSnapshot,
  type PlatformDescriptor,
} from "@motehalo/ai-sdk";
import { AIRuntimeProvider } from "../AIRuntimeProvider";
import { ProgressBanner } from "../components/ProgressBanner";
import { RecycleBinDialog } from "../dialogs/account/RecycleBinDialog";
import { SwitchHistoryDialog } from "../dialogs/account/SwitchHistoryDialog";
import { ImportWizardDialog } from "../dialogs/import-export/ImportWizardDialog";
import { ImportWizardFileTab } from "../dialogs/import-export/ImportWizardFileAndLocalTabs";
import { TokenImportResultCard } from "../dialogs/import-export/ImportWizardTokenResultCard";

vi.mock("@motehalo/core-design-system", async () => {
  const actual = await vi.importActual<typeof import("@motehalo/core-design-system")>("@motehalo/core-design-system");
  return {
    ...actual,
    showMoteHaloToast: vi.fn(),
  };
});

import { showMoteHaloToast } from "@motehalo/core-design-system";

const DEMO_DESC: PlatformDescriptor = {
  id: "demo",
  displayName: "Demo AI",
  shortName: "Demo",
  microCode: "DM",
  brandColorLight: "#2563EB",
  brandColorDark: "#60A5FA",
  glyphKind: "demo",
  subtitle: "",
  order: 1,
  defaultPinned: true,
  supportsOAuth: true,
  supportsCheckin: false,
  supportsUsage: false,
  supportsLive: false,
  supportsMulti: true,
  supportsWakeup: false,
};

function makeTrace(): OperationTraceManager {
  const mem = new Map<string, string>();
  return {
    get: (k: string) => mem.get(k) ?? "",
    set: (k: string, v: string) => {
      mem.set(k, v);
    },
    subscribe: () => () => {},
    subscribePrefix: () => () => {},
    hydrateFromBackend: async () => {},
    applyRemoteUpdates: () => {},
  } as unknown as OperationTraceManager;
}

const MOCK_OVERVIEW: OverviewSnapshot = {
  revision: 1,
  catalog: [DEMO_DESC],
  globalSettings: DefaultGlobalAISettings,
  platforms: [],
  totalAccounts: 0,
  healthyAccounts: 0,
  abnormalAccounts: 0,
  detectedClients: 0,
  recycledCount: 0,
  updatedAtMs: 1700000000000,
};

function renderWithEnv(node: React.ReactNode, callImpl: BackendClient["call"]) {
  const wrappedCall = (async (method: string, params?: Record<string, unknown>) => {
    if (method === "ai.getOverview") return MOCK_OVERVIEW;
    return callImpl(method as never, params as never);
  }) as BackendClient["call"];
  const backend: BackendClient = {
    call: wrappedCall,
    subscribe: () => () => {},
    onStatusChange: () => () => {},
    getStatus: () => "connected",
  } as unknown as BackendClient;
  const env = {
    backend,
    traceManager: makeTrace(),
  } as unknown as Parameters<typeof AppEnvironmentProvider>[0]["value"];
  return render(
    <AppEnvironmentProvider value={env}>
      <AIRuntimeProvider>{node}</AIRuntimeProvider>
    </AppEnvironmentProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  clearAIPlatformPlugins();
  registerAIPlatformPlugin({
    id: "demo",
    displayName: "Demo AI",
    shortName: "Demo",
    brandColorLight: "#2563EB",
    brandColorDark: "#60A5FA",
    brandSoftBg: "rgba(37,99,235,0.12)",
    descriptor: DEMO_DESC,
    renderIcon: () => null,
  } as never);
});

afterEach(() => {
  cleanup();
});

describe("Round 1 regression guards", () => {
  it("RecycleBinDialog enforces two-step inline purge, error+retry, toast on failure, and busy lock", async () => {
    let failList = true;
    const purgeDeferred: { resolve?: () => void } = {};
    const calls: string[] = [];
    const entry = {
      recycleId: "rc_1",
      platform: "demo",
      accountId: "a1",
      label: "alice@demo.test",
      planLabel: "PRO",
      deletedAt: 1700000000000,
    };

    renderWithEnv(
      <RecycleBinDialog open privacyMode={false} onClose={() => {}} />,
      (async (method: string) => {
        calls.push(method);
        if (method === "ai.listRecycled") {
          if (failList) throw new Error("sqlite read error");
          return [entry];
        }
        if (method === "ai.restoreRecycled") {
          throw new Error("live id conflict");
        }
        if (method === "ai.purgeRecycled") {
          return await new Promise((resolve) => {
            purgeDeferred.resolve = () => resolve([]);
          });
        }
        return {};
      }) as BackendClient["call"],
    );

    // 1. 查询失败展示错误态 + 重试，绝不伪装为空态
    await waitFor(() => expect(screen.getByTestId("recycle-bin-error")).toBeTruthy());
    expect(screen.queryByTestId("recycle-bin-empty")).toBeNull();

    failList = false;
    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    await waitFor(() => expect(screen.getByTestId("recycle-item-a1")).toBeTruthy());

    // 2. 恢复失败弹错误 Toast 且解锁按钮
    fireEvent.click(screen.getByRole("button", { name: "恢复" }));
    await waitFor(() => {
      expect(showMoteHaloToast).toHaveBeenCalledWith("live id conflict", { tone: "error" });
    });

    // 3. 单条永删必须两步确认，取消不触发 RPC，确认执行中禁用按钮防连点
    fireEvent.click(screen.getByRole("button", { name: "永久销毁" }));
    expect(screen.getByTestId("recycle-confirm-purge-a1")).toBeTruthy();
    expect(calls.includes("ai.purgeRecycled")).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(screen.queryByTestId("recycle-confirm-purge-a1")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "永久销毁" }));
    const confirmBtn = screen.getByTestId("recycle-confirm-purge-a1") as HTMLButtonElement;
    // BUG-2: 同一 tick 内同步连点 3 次，RPC 严格只允许发出 1 次
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    await waitFor(() => expect(confirmBtn.disabled).toBe(true));
    purgeDeferred.resolve?.();
    await waitFor(() => expect(calls.filter((m) => m === "ai.purgeRecycled")).toHaveLength(1));
  });

  it("BUG-5: RecycleBinDialog and SwitchHistoryDialog dismiss inline confirms on first Escape and close on second", async () => {
    const onCloseRecycle = vi.fn();
    renderWithEnv(
      <RecycleBinDialog open privacyMode={false} onClose={onCloseRecycle} />,
      (async (method: string) => {
        if (method === "ai.listRecycled") {
          return [{ recycleId: "rc_1", platform: "demo", accountId: "a1", label: "alice@demo.test", deletedAt: 1700000000000 }];
        }
        return {};
      }) as BackendClient["call"],
    );
    await waitFor(() => expect(screen.getByTestId("recycle-item-a1")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "永久销毁" }));
    expect(screen.getByTestId("recycle-confirm-purge-a1")).toBeTruthy();

    fireEvent.keyDown(screen.getByTestId("recycle-confirm-purge-a1"), { key: "Escape" });
    expect(screen.queryByTestId("recycle-confirm-purge-a1")).toBeNull();
    expect(onCloseRecycle).not.toHaveBeenCalled();

    fireEvent.keyDown(screen.getByTestId("recycle-item-a1"), { key: "Escape" });
    expect(onCloseRecycle).toHaveBeenCalledTimes(1);
    cleanup();

    const onCloseHistory = vi.fn();
    renderWithEnv(
      <SwitchHistoryDialog open privacyMode={false} onClose={onCloseHistory} />,
      (async (method: string) => {
        if (method === "ai.listSwitchHistory") {
          return [{ id: "h1", platform: "demo", accountId: "a1", accountLabel: "alice@demo.test", trigger: "manual", snapshotId: "s1", canRollback: true, createdAt: 1700000000000 }];
        }
        return {};
      }) as BackendClient["call"],
    );
    await waitFor(() => expect(screen.getByTestId("switch-history-item-h1")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "回滚切前状态" }));
    const confirmRollback = screen.getByRole("button", { name: "确认回滚本机凭据" });
    fireEvent.keyDown(confirmRollback, { key: "Escape" });
    expect(screen.queryByRole("button", { name: "确认回滚本机凭据" })).toBeNull();
    expect(onCloseHistory).not.toHaveBeenCalled();

    fireEvent.keyDown(screen.getByTestId("switch-history-item-h1"), { key: "Escape" });
    expect(onCloseHistory).toHaveBeenCalledTimes(1);
  });

  it("SwitchHistoryDialog handles error+retry, expired snapshot hint, tone grading, and cross-row busy lock", async () => {
    let failList = true;
    let rollbackCalls = 0;
    const rollbackDeferred: { resolve?: () => void } = {};
    const rows = [
      { id: "h1", platform: "demo", accountId: "a1", accountLabel: "alice@demo.test", trigger: "manual", snapshotId: "snap_ok_1", canRollback: true, createdAt: 1700000003000 },
      { id: "h2", platform: "demo", accountId: "a2", accountLabel: "bob@demo.test", trigger: "auto", snapshotId: "snap_ok_2", canRollback: true, createdAt: 1700000002000 },
      { id: "h3", platform: "demo", accountId: "a3", accountLabel: "carol@demo.test", trigger: "manual", outcome: "写入失败", snapshotId: "snap_gone", canRollback: false, createdAt: 1700000001000 },
    ];

    renderWithEnv(
      <SwitchHistoryDialog open privacyMode={false} onClose={() => {}} />,
      (async (method: string) => {
        if (method === "ai.listSwitchHistory") {
          if (failList) throw new Error("history query failed");
          return rows;
        }
        if (method === "ai.rollbackSwitch") {
          rollbackCalls += 1;
          return await new Promise((resolve) => {
            rollbackDeferred.resolve = () => resolve({});
          });
        }
        return {};
      }) as BackendClient["call"],
    );

    await waitFor(() => expect(screen.getByTestId("switch-history-error")).toBeTruthy());
    expect(screen.queryByTestId("switch-history-empty")).toBeNull();

    failList = false;
    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    await waitFor(() => expect(screen.getByTestId("switch-history-item-h3")).toBeTruthy());

    expect(screen.getByTestId("switch-history-item-h3").getAttribute("data-tone")).toBe("danger");
    expect(screen.getByTestId("switch-history-snapshot-expired").textContent).toContain("快照已过期");

    // 触发 h1 回滚进行中，h2 的回滚按钮也必须被禁用
    const rollbackBtns = screen.getAllByRole("button", { name: "回滚切前状态" });
    fireEvent.click(rollbackBtns[0]);
    const confirmRollback = screen.getByRole("button", { name: "确认回滚本机凭据" });
    // BUG-2: 同步三连点回滚仅允许发起 1 次真实 RPC
    fireEvent.click(confirmRollback);
    fireEvent.click(confirmRollback);
    fireEvent.click(confirmRollback);
    await waitFor(() => {
      const otherBtn = screen.getByRole("button", { name: "回滚切前状态" }) as HTMLButtonElement;
      expect(otherBtn.disabled).toBe(true);
    });
    expect(rollbackCalls).toBe(1);
    rollbackDeferred.resolve?.();
  });

  it("ProgressBanner displays masked failure details expanded on all-failed and toggles cleanly", () => {
    render(
      <ProgressBanner
        privacyMode
        progress={{
          taskId: "rf_fail_1",
          kind: "refresh_all",
          status: "failed",
          done: 2,
          completed: 2,
          total: 2,
          succeeded: 0,
          failed: 2,
          failures: [{ label: "secretuser@demo.test", reason: "HTTP 503" }],
        }}
        onDismiss={() => {}}
      />,
    );

    const list = screen.getByTestId("aihub-progress-failures");
    expect(list.textContent).not.toContain("secretuser@demo.test");
    expect(list.textContent).toContain("HTTP 503");
    // BUG-8: 全失败不渲染混淆的绿色 "0成功"
    const banner = screen.getByTestId("aihub-progress-banner");
    expect(banner.textContent).not.toContain("0成功");
    expect(banner.textContent).toContain("2失败");

    const toggle = screen.getByTestId("aihub-progress-failures-toggle");
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
  });

  it("BUG-6 & BUG-8: masks privacy emails in samples/title/reasons and disables consumed previewId after all-skipped commit", async () => {
    const { container } = render(
      <TokenImportResultCard
        privacyMode
        importResult={{
          importedCount: 1,
          updatedCount: 0,
          groupCount: 0,
          skippedCount: 1,
          skippedReasons: [{ platform: "demo", label: "alice@demo.test", reason: "dup bob@demo.test in db" }],
          platforms: ["demo"],
        }}
        resultSummaries={[{ platform: "demo", label: "Demo AI", count: 1, newCount: 1, mergeCount: 0, samples: ["carol@demo.test"] }]}
        resultTotal={1}
        onResetForNext={() => {}}
        onClose={() => {}}
      />,
    );
    expect(container.textContent).not.toContain("alice@demo.test");
    expect(container.textContent).not.toContain("bob@demo.test");
    expect(container.textContent).not.toContain("carol@demo.test");
    cleanup();

    const { container: fileContainer } = render(
      <ImportWizardFileTab
        registeredNames="Demo AI"
        privacyMode
        preview={{
          previewId: "pv_priv",
          detectedFormat: "auto",
          sourceLabel: "a.json",
          encrypted: false,
          needsPassphrase: false,
          totalAccounts: 1,
          groupCount: 0,
          platforms: [{ platform: "demo", label: "Demo AI", count: 1, newCount: 1, mergeCount: 0, samples: ["secret@demo.test"] }],
          warnings: ["skip warn@demo.test"],
        }}
        passphrase=""
        previewError="fail err@demo.test"
        selectedPlatforms={{ demo: true }}
        importGroups={false}
        refreshAfter={false}
        parsing={false}
        committing={false}
        chosenCount={1}
        onChangePassphrase={() => {}}
        onTogglePlatform={() => {}}
        onChangeImportGroups={() => {}}
        onChangeRefreshAfter={() => {}}
        onPickFiles={() => {}}
        onBrowserFiles={() => {}}
        onDecryptPreview={() => {}}
        onCommit={() => {}}
      />,
    );
    expect(fileContainer.innerHTML).not.toContain("secret@demo.test");
    expect(fileContainer.innerHTML).not.toContain("warn@demo.test");
    expect(fileContainer.innerHTML).not.toContain("err@demo.test");
    cleanup();

    renderWithEnv(
      <ImportWizardDialog open platform="demo" initialTab="file" onClose={() => {}} />,
      (async (method: string) => {
        if (method === "ai.previewImport") {
          return {
            previewId: "pv_all_skip",
            detectedFormat: "auto",
            sourceLabel: "skip.json",
            encrypted: false,
            needsPassphrase: false,
            totalAccounts: 1,
            groupCount: 0,
            platforms: [{ platform: "demo", label: "Demo AI", count: 1, newCount: 1, mergeCount: 0 }],
          };
        }
        if (method === "ai.commitImport") {
          return {
            importedCount: 0,
            updatedCount: 0,
            groupCount: 0,
            skippedCount: 1,
            skippedReasons: [{ platform: "demo", label: "x", reason: "write denied" }],
            platforms: [],
          };
        }
        return {};
      }) as BackendClient["call"],
    );
    const f = new File(['{"a":1}'], "skip.json", { type: "application/json" });
    Object.defineProperty(f, "arrayBuffer", { value: async () => new TextEncoder().encode('{"a":1}').buffer });
    fireEvent.drop(screen.getByTestId("import-dropzone"), { dataTransfer: { files: [f] } });
    await waitFor(() => expect(screen.getByTestId("import-commit-btn")).toBeTruthy());
    fireEvent.click(screen.getByTestId("import-commit-btn"));
    await waitFor(() => {
      const btn = screen.getByTestId("import-commit-btn") as HTMLButtonElement;
      expect(btn.disabled).toBe(true);
    });
    expect(screen.getByTestId("import-preview-error").textContent).toContain("重新选择文件");
  });

  it("TokenImportResultCard warns on skipped entries and masks labels; ImportWizard sends all dropped/selected files", async () => {
    render(
      <TokenImportResultCard
        privacyMode
        importResult={{
          importedCount: 0,
          updatedCount: 0,
          groupCount: 0,
          skippedCount: 2,
          skippedReasons: [{ platform: "demo", label: "alice@demo.test", reason: "db conflict" }],
          platforms: [],
        }}
        resultSummaries={[]}
        resultTotal={0}
        onResetForNext={() => {}}
        onClose={() => {}}
      />,
    );
    const card = screen.getByTestId("token-import-result-card");
    expect(card.getAttribute("data-status")).toBe("danger");
    expect(screen.getByTestId("token-import-skipped-reasons").textContent).toContain("db conflict");
    expect(screen.getByTestId("token-import-skipped-reasons").textContent).not.toContain("alice@demo.test");
    cleanup();

    const previewCalls: Array<Record<string, unknown>> = [];
    renderWithEnv(
      <ImportWizardDialog open platform="demo" initialTab="file" onClose={() => {}} />,
      (async (method: string, params?: Record<string, unknown>) => {
        if (method === "ai.previewImport") {
          previewCalls.push(params ?? {});
          return {
            previewId: "pv_multi",
            detectedFormat: "auto",
            sourceLabel: "a.json, b.json",
            encrypted: false,
            needsPassphrase: false,
            totalAccounts: 2,
            groupCount: 0,
            platforms: [{ platform: "demo", label: "Demo AI", count: 2, newCount: 2, mergeCount: 0 }],
          };
        }
        return {};
      }) as BackendClient["call"],
    );

    const input = screen.getByTestId("import-file-input") as HTMLInputElement;
    expect(input.multiple).toBe(true);
    const f1 = new File(['{"a":1}'], "a.json", { type: "application/json" });
    const f2 = new File(['{"b":2}'], "b.json", { type: "application/json" });
    Object.defineProperty(f1, "arrayBuffer", { value: async () => new TextEncoder().encode('{"a":1}').buffer });
    Object.defineProperty(f2, "arrayBuffer", { value: async () => new TextEncoder().encode('{"b":2}').buffer });

    fireEvent.drop(screen.getByTestId("import-dropzone"), {
      dataTransfer: { files: [f1, f2] },
    });
    await waitFor(() => expect(previewCalls).toHaveLength(1));
    const filesArg = previewCalls[0].files as Array<{ fileName: string }>;
    expect(filesArg.map((f) => f.fileName)).toEqual(["a.json", "b.json"]);

    Object.defineProperty(input, "files", {
      value: [f1, f2],
      configurable: true,
    });
    fireEvent.change(input);
    await waitFor(() => expect(previewCalls).toHaveLength(2));
    const filesArg2 = previewCalls[1].files as Array<{ fileName: string }>;
    expect(filesArg2.map((f) => f.fileName)).toEqual(["a.json", "b.json"]);
  });

  it("BUG-1B: AIRuntimeProvider defers AIStore subscriptions under Suspense/StrictMode and keeps exactly 1 active listener", async () => {
    const topicListeners = new Map<string, Set<(payload: unknown) => void>>();
    const backend: BackendClient = {
      call: (async (method: string) => {
        if (method === "ai.getOverview") return MOCK_OVERVIEW;
        return {};
      }) as BackendClient["call"],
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
      onStatusChange: () => () => {},
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const env = { backend, traceManager: makeTrace() } as unknown as Parameters<typeof AppEnvironmentProvider>[0]["value"];

    let shouldSuspend = true;
    let resolveSuspend: (() => void) | undefined;
    const suspensePromise = new Promise<void>((resolve) => {
      resolveSuspend = () => {
        shouldSuspend = false;
        resolve();
      };
    });
    const Suspender: React.FC = () => {
      if (shouldSuspend) throw suspensePromise;
      return <span data-testid="ai-ready">ready</span>;
    };

    const { unmount } = render(
      <AppEnvironmentProvider value={env}>
        <React.StrictMode>
          <Suspense fallback={<span data-testid="ai-loading">loading</span>}>
            <AIRuntimeProvider>
              <Suspender />
            </AIRuntimeProvider>
          </Suspense>
        </React.StrictMode>
      </AppEnvironmentProvider>,
    );

    // 挂起/丢弃渲染阶段必须零订阅
    expect(topicListeners.get("ai.progress")?.size ?? 0).toBe(0);
    expect(topicListeners.get("ai.overview.updated")?.size ?? 0).toBe(0);
    expect(topicListeners.get("ai.platform.updated")?.size ?? 0).toBe(0);

    await act(async () => {
      resolveSuspend?.();
      await suspensePromise;
    });
    await waitFor(() => expect(screen.getByTestId("ai-ready")).toBeTruthy());

    expect(topicListeners.get("ai.progress")?.size).toBe(1);
    expect(topicListeners.get("ai.overview.updated")?.size).toBe(1);
    expect(topicListeners.get("ai.platform.updated")?.size).toBe(1);

    unmount();
    expect(topicListeners.get("ai.progress")?.size ?? 0).toBe(0);
    expect(topicListeners.get("ai.overview.updated")?.size ?? 0).toBe(0);
    expect(topicListeners.get("ai.platform.updated")?.size ?? 0).toBe(0);
  });
});
