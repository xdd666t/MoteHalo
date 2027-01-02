// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import { setAppLocale } from "@motehalo/core-i18n";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import {
  clearAIPlatformPlugins,
  registerAIPlatformPlugin,
  type PlatformSnapshot,
} from "@motehalo/ai-sdk";
import { AIStoreBoundary, StandardPlatformWorkbench } from "@motehalo/ai-workbench";
import { CodexDegradeHost } from "../degrade/CodexDegradeHost";
import { CodexWakeupToolbarExtra } from "../wakeup/CodexWakeupToolbarExtra";
import { gradeDegradeReply } from "../degrade/engine/scoring";
import { analyzeModelTraceOutputs, loadModelTraceBank } from "../degrade/engine/modeltraceCore";
import {
  buildDegradeSandboxDocument,
  DEGRADE_PREVIEW_CONTROL_MSG,
  DEGRADE_PREVIEW_SETTLED_MSG,
} from "../degrade/engine/previewSandbox";
import { resetPreviewMountQueueForTest } from "../degrade/tabs/CodexDegradeHtmlPreview";
import { openDegradeFromToolbar, resetCodexDegradeStoreForTest } from "../degrade/useCodexDegradeStore";
import { codexAIPlugin } from "../plugin";
import type { CodexDegradeBatch, CodexPayload, CodexQuota, CodexSettings } from "../types";

afterEach(() => {
  cleanup();
  clearAIPlatformPlugins();
  resetCodexDegradeStoreForTest();
  resetPreviewMountQueueForTest();
});

function createTestEnv(customHandler?: (method: string, params: unknown) => unknown) {
  const traceState = new Map<string, string>();
  const listeners = new Set<() => void>();
  const traceManager = {
    get: (k: string) => traceState.get(k) ?? "",
    set: (k: string, v: string) => {
      traceState.set(k, v);
      listeners.forEach((notify) => notify());
    },
    subscribe: (notify: () => void) => {
      listeners.add(notify);
      return () => listeners.delete(notify);
    },
  } as unknown as OperationTraceManager;

  const callMock = vi.fn(async (method: string, params: unknown) => {
    if (customHandler) {
      const custom = customHandler(method, params);
      if (custom !== undefined) return custom;
    }
    switch (method) {
      case "codex.wakeupCliStatus":
        return { available: true, compatible: true, version: "0.172.0", source: "motehalo_managed" };
      case "codex.listModels":
        return {
          models: [
            { id: "gpt-6.3-astra", displayName: "GPT-6.3 Astra（推荐）", defaultEffort: "medium", supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"], isDefault: true },
            { id: "gpt-6.2-sol", displayName: "GPT-6.2 Sol", defaultEffort: "low", supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"] },
          ],
          defaultModel: "gpt-6.3-astra",
          source: "live",
        };
      case "codex.degradeActive":
        return { batch: null };
      case "codex.degradeCleanupExpired":
        return { deletedCount: 0 };
      case "codex.degradeRetentionGet":
        return { days: 7 };
      case "codex.degradeHistory":
        return { items: [], hasMore: false, total: 0 };
      case "ai.getOverview":
        return {
          globalSettings: {
            privacyMode: false,
            autoRefreshEnabled: true,
            autoRefreshIntervalMin: 5,
            wakeupRiskAccepted: false,
            customClientPaths: {},
          },
          platforms: [],
          recycledCount: 0,
        };
      case "ai.getPlatformSnapshot":
        return makeTestSnapshot();
      default:
        return {};
    }
  });

  const backend = {
    call: callMock,
    subscribe: () => () => {},
    getState: () => ({ connected: true }),
  } as unknown as BackendClient;

  return { backend, traceManager, callMock };
}

function makeTestSnapshot(): PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings> {
  const nowMs = Date.now();
  const acc = {
    id: "acc-deg-1",
    platform: "codex",
    identity: "tester@example.com",
    displayName: "测试空间",
    status: "active",
    priority: 0,
    requiresReauth: false,
    hasCredentials: true,
    projection: {
      id: "acc-deg-1",
      platform: "codex",
      title: "tester@example.com",
      subtitle: "测试空间",
      planLabel: "TEAM",
      tierKey: "ENTERPRISE",
      health: "healthy" as const,
      score: 100,
      primaryMetric: "5h 100%",
      searchHaystack: "tester@example.com",
      canRefresh: true,
      canSwitch: true,
      canCheckin: false,
      eligibleForAuto: true,
    },
    payload: { authMode: "oauth" as const, planType: "team", accountName: "测试空间" },
    quota: {
      hourlyPercentage: 100,
      hourlyPresent: true,
      hourlyResetAt: nowMs + 3_600_000,
      weeklyPercentage: 95,
      weeklyPresent: true,
      weeklyResetAt: nowMs + 3 * 86_400_000,
      updatedAt: nowMs,
    },
    createdAt: nowMs,
    lastUsedAt: nowMs,
    lastRefreshedAt: nowMs,
  };

  return {
    platform: "codex",
    descriptor: {
      id: "codex",
      displayName: "Codex",
      shortName: "Codex",
      microCode: "CX",
      brandColorLight: "#10A37F",
      brandColorDark: "#34D399",
      brandSoftBg: "rgba(16,163,127,0.12)",
      glyphKind: "codex",
      subtitle: "Codex",
      order: 10,
      defaultPinned: true,
      supportsOAuth: true,
      supportsCheckin: false,
      supportsUsage: true,
      supportsLive: true,
      supportsWakeup: true,
      supportsMulti: true,
    },
    accounts: [acc],
    groups: [],
    tags: [],
    instances: [],
    wakeupTasks: [],
    proxyProfiles: [],
    fingerprintProfiles: [],
    accountProxies: {},
    accountFingerprints: {},
    platformSettings: {},
    globalSettings: {
      privacyMode: false,
      autoRefreshEnabled: true,
      autoRefreshIntervalMin: 5,
      wakeupRiskAccepted: false,
      customClientPaths: {},
    },
    summary: { total: 1, healthy: 1, abnormal: 0 },
    client: {
      platform: "codex",
      displayName: "Codex",
      detected: true,
      running: false,
      clientExeExists: true,
      diskMatched: false,
    },
  } as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>;
}

describe("Codex 降智检测与浮窗交互", () => {
  it("places degrade check button right between wakeup and filter Config button on toolbar", async () => {
    const snap = makeTestSnapshot();
    const { backend, traceManager } = createTestEnv((method) => {
      if (method === "ai.getOverview") return { globalSettings: snap.globalSettings, platforms: [], recycledCount: 0 };
      if (method === "ai.getPlatformSnapshot") return snap;
      return undefined;
    });

    registerAIPlatformPlugin(codexAIPlugin);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <StandardPlatformWorkbench platform="codex" />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const degradeBtn = await waitFor(() => screen.getByTestId("codex-degrade-toolbar-btn"));
    const wakeupBtn = screen.getByTestId("codex-wakeup-toolbar-btn");
    const filterBtn = screen.getByTestId("filter-popover-trigger");

    expect(Boolean(wakeupBtn.compareDocumentPosition(degradeBtn) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    expect(Boolean(degradeBtn.compareDocumentPosition(filterBtn) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
  });

  it.each([
    { scenario: "首次检测", savedEffort: "", model: "gpt-6.3-astra", effort: "high" },
    { scenario: "已有手动选择", savedEffort: "medium", model: "gpt-6.2-sol", effort: "medium" },
    { scenario: "所选模型不再支持高强度", savedEffort: "high", model: "gpt-6.2-sol", effort: "low" },
  ])("$scenario 时模型和思考强度与提交参数一致", async ({ savedEffort, model, effort }) => {
    const { backend, traceManager, callMock } = createTestEnv((method) => {
      if (method === "codex.listModels") {
        return {
          defaultModel: "gpt-6.2-sol",
          models: [
            { id: "gpt-6.3-astra", displayName: "GPT-6.3-Astra", supportedEfforts: ["medium", "high"], defaultEffort: "medium" },
            { id: "gpt-6.2-sol", displayName: "GPT-6.2-Sol", supportedEfforts: ["low", "medium"], defaultEffort: "low" },
          ],
        };
      }
      if (method === "codex.degradeStart") {
        return { id: "test-batch", status: "completed", items: [], model, effort, createdAt: Date.now() };
      }
      return undefined;
    });
    if (savedEffort) {
      traceManager.set("codex.degrade_model", model);
      traceManager.set("codex.degrade_reasoning_effort", savedEffort);
    }
    openDegradeFromToolbar(["acc-deg-1"]);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexDegradeHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    await screen.findByTestId("codex-degrade-cli-ready");
    const modelTrigger = screen.getByTestId("codex-degrade-model-select");
    const expectedModelLabel = model === "gpt-6.3-astra" ? "GPT-6.3-Astra" : "GPT-6.2-Sol";
    const expectedEffortLabel = ({ low: "低 (low)", medium: "中 (medium)", high: "高 (high)" } as Record<string, string>)[effort] ?? effort;
    await waitFor(() => {
      expect(modelTrigger.textContent).toContain(expectedModelLabel);
    });
    expect(screen.getByTestId("codex-degrade-effort-select").textContent).toContain(expectedEffortLabel);
    fireEvent.click(screen.getByTestId("codex-degrade-start-btn"));
    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("codex.degradeStart", expect.objectContaining({ model, reasoningEffort: effort }));
    });
  });

  it("opens modal, starts CLI-sandbox check, docks to bottom-left floating pill on close, restores and dismisses cleanly", async () => {
    const snap = makeTestSnapshot();
    let activeBatch: CodexDegradeBatch | null = null;
    const { backend, traceManager, callMock } = createTestEnv((method, params) => {
      if (method === "codex.degradeActive") return { batch: activeBatch };
      if (method === "codex.degradeStart") {
        const req = params as { accountIds: string[]; benchmarkId: string; model: string; reasoningEffort: string; concurrency: number };
        activeBatch = {
          id: "11111111-1111-4111-8111-111111111111",
          revision: 1,
          createdAt: Date.now(),
          status: "completed",
          finishedAt: Date.now(),
          benchmarkId: req.benchmarkId,
          prompt: "milk",
          model: req.model,
          effort: req.reasoningEffort,
          concurrency: req.concurrency,
          refreshAfter: false,
          transport: "cli-sandbox",
          items: [
            {
              id: "22222222-2222-4222-8222-222222222222",
              accountId: req.accountIds[0]!,
              accountEmail: "tester@example.com",
              planType: "team",
              status: "completed",
              hasHtml: false,
              replyPreview: "The final height is **46.24 inches**.",
              startedAt: Date.now() - 1200,
              finishedAt: Date.now(),
            },
          ],
        };
        return activeBatch;
      }
      if (method === "codex.degradeArtifact") {
        return { rawReply: "The final height is **46.24 inches**." };
      }
      if (method === "codex.degradeDismiss") {
        activeBatch = null;
        return { ok: true };
      }
      return undefined;
    });

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <div className="relative h-full w-full">
            <CodexWakeupToolbarExtra
              ctx={{
                snapshot: snap,
                visibleAccounts: snap.accounts,
                partitionKey: "all",
                refresh: vi.fn(async () => {}),
              }}
            />
            <CodexDegradeHost />
          </div>
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    // 1. 点击工具栏按钮打开弹窗
    fireEvent.click(screen.getByTestId("codex-degrade-toolbar-btn"));
    await waitFor(() => {
      expect(screen.getByTestId("codex-degrade-dialog")).toBeTruthy();
      expect(screen.getByTestId("codex-degrade-cli-ready")).toBeTruthy();
    });

    // 2. 选择「牛奶遗传推理」并勾选账号，点击开始检测
    const modelSelect = screen.getByTestId("codex-degrade-model-select");
    await waitFor(() => {
      expect(modelSelect.textContent).toContain("GPT-6.3 Astra");
    });
    fireEvent.click(modelSelect);
    fireEvent.click(await screen.findByRole("option", { name: "GPT-6.2 Sol" }));
    expect(modelSelect.textContent).toContain("GPT-6.2 Sol");
    const concurrency = screen.getByRole("combobox", { name: "同时检测账号数" });
    expect(concurrency.textContent).toContain("每次检测 1 个账号（推荐）");
    fireEvent.click(concurrency);
    expect((await screen.findAllByRole("option")).map((option) => option.textContent)).toEqual([
      "每次检测 1 个账号（推荐）",
      "最多同时检测 2 个账号",
      "最多同时检测 3 个账号",
      "最多同时检测 5 个账号",
    ]);
    fireEvent.click(screen.getByRole("option", { name: "最多同时检测 5 个账号" }));
    expect(concurrency.textContent).toContain("最多同时检测 5 个账号");
    expect(traceManager.get("codex.degrade_concurrency")).toBe("5");
    fireEvent.click(screen.getByTestId("codex-degrade-bench-milk"));
    fireEvent.click(screen.getByTestId("codex-degrade-acc-acc-deg-1"));
    fireEvent.click(screen.getByTestId("codex-degrade-start-btn"));

    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith(
        "codex.degradeStart",
        expect.objectContaining({
          accountIds: ["acc-deg-1"],
          benchmarkId: "milk",
          model: "gpt-6.2-sol",
          reasoningEffort: "high",
          concurrency: 5,
        }),
      );
      expect(screen.getByTestId("codex-degrade-card-acc-deg-1")).toBeTruthy();
    });

    // 3. 点击关闭（×）后弹窗消失，左下角出现小浮窗
    fireEvent.click(screen.getByTestId("codex-degrade-close-btn"));
    await waitFor(() => {
      expect(screen.queryByTestId("codex-degrade-dialog")).toBeNull();
      expect(screen.getByTestId("codex-degrade-floating-pill")).toBeTruthy();
    });
    expect(screen.getByTestId("codex-degrade-floating-pill").textContent).toContain("1/1");

    // 4. 点击左下角浮窗恢复结果弹窗
    fireEvent.click(screen.getByTestId("codex-degrade-floating-pill"));
    await waitFor(() => {
      expect(screen.getByTestId("codex-degrade-dialog")).toBeTruthy();
      expect(screen.getByTestId("codex-degrade-card-acc-deg-1")).toBeTruthy();
    });

    // 5. 最小化后再点浮窗右侧 × 彻底收起浮窗
    fireEvent.click(screen.getByTestId("codex-degrade-minimize-btn"));
    await waitFor(() => {
      expect(screen.getByTestId("codex-degrade-floating-dismiss")).toBeTruthy();
    });
    fireEvent.click(screen.getByTestId("codex-degrade-floating-dismiss"));
    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("codex.degradeDismiss", {
        batchId: "11111111-1111-4111-8111-111111111111",
      });
      expect(screen.queryByTestId("codex-degrade-floating-pill")).toBeNull();
    });
  });

  it("grades Magpie milk/repeat and Cockpit exact JSON benchmarks, computes ModelTrace, and locks iframe sandbox", async () => {
    const milkPass = gradeDegradeReply("milk", "", "Final result: **46.24 inches**");
    expect(milkPass?.status).toBe("passed");
    const milkFail = gradeDegradeReply("milk", "", "48 inches");
    expect(milkFail?.status).toBe("failed");

    const codeOk = gradeDegradeReply(
      "cockpitCodeTraceV1",
      "",
      JSON.stringify({
        source: [2, 3, 0, null],
        copy: [2, null, 0, 5],
        mapped: [2, 4, 2, null],
        keys: ["0", "1", "2"],
        calls: 3,
        closures: [0, 1, 2],
        settled: 11,
      }),
    );
    expect(codeOk?.status).toBe("passed");

    const repeatPartial = gradeDegradeReply("repeat", "", ".DataGridViewColumnHeadersHeightSizeMode\nintFragmentation");
    expect(repeatPartial?.passed).toBe(2);
    expect(repeatPartial?.total).toBe(15);

    const sandboxDoc = buildDegradeSandboxDocument("<html><body>ok</body></html>");
    expect(sandboxDoc).toContain("connect-src 'none'");
    expect(sandboxDoc).toContain("RTCPeerConnection");
    expect(sandboxDoc).not.toContain("transform-origin");

    const fitSandboxDoc = buildDegradeSandboxDocument("<html><body>ok</body></html>", { fitToViewport: true });
    expect(fitSandboxDoc).toContain("connect-src 'none'");
    expect(fitSandboxDoc).toContain("transform-origin");
    expect(fitSandboxDoc).toContain("window.innerHeight");
    expect(fitSandboxDoc).toContain("* 0.96");

    // 回归：注入内容严禁出现在 <!doctype ...> 之前，避免触发 Quirks Mode
    const doctypeHtml = "<!doctype html><html><head><style>body{margin:0}</style></head><body>ok</body></html>";
    const doctypeInjected = buildDegradeSandboxDocument(doctypeHtml, { fitToViewport: true });
    expect(doctypeInjected.startsWith("<!doctype html><html><head><meta http-equiv=\"Content-Security-Policy\"")).toBe(true);
    const bomDoctype = "\uFEFF  <!DOCTYPE HTML><html><body>ok</body></html>";
    const bomInjected = buildDegradeSandboxDocument(bomDoctype);
    expect(bomInjected.startsWith("\uFEFF  <!DOCTYPE HTML><html><meta http-equiv=\"Content-Security-Policy\"")).toBe(true);
    const bareFragment = "<!doctype html><div>bare</div>";
    const bareInjected = buildDegradeSandboxDocument(bareFragment);
    expect(bareInjected.startsWith("<!doctype html><meta http-equiv=\"Content-Security-Policy\"")).toBe(true);
    const commentHead = "<!doctype html><!-- <head> --><style>.a{}</style><body>ok</body>";
    const commentInjected = buildDegradeSandboxDocument(commentHead);
    expect(commentInjected.startsWith("<!doctype html><meta http-equiv=\"Content-Security-Policy\"")).toBe(true);

    const bank = await loadModelTraceBank();
    const seq = Array.from({ length: 300 }, (_, i) => ((i * 73 + 17) % 355) + 1).join(", ");
    const report = analyzeModelTraceOutputs(
      [
        { text: seq, expectedCount: 300 },
        { text: seq, expectedCount: 300 },
        { text: seq, expectedCount: 300 },
      ],
      bank,
    );
    expect(report.usedOutputs).toBe(3);
    expect(report.results.length).toBe(18);
  });

  it("renders sandboxed HTML preview iframe on completed animation card and opens detail modal", async () => {
    const snap = makeTestSnapshot();
    const activeBatch: CodexDegradeBatch = {
      id: "33333333-3333-4333-8333-333333333333",
      revision: 2,
      createdAt: Date.now() - 3000,
      status: "completed",
      finishedAt: Date.now(),
      benchmarkId: "animation",
      prompt: "Pelican test",
      model: "gpt-5.6-luna",
      effort: "medium",
      concurrency: 1,
      refreshAfter: false,
      transport: "cli-sandbox",
      items: [
        {
          id: "44444444-4444-4444-8444-444444444444",
          accountId: "acc-deg-1",
          accountEmail: "tester@example.com",
          planType: "team",
          status: "completed",
          hasHtml: true,
          replyPreview: "<html><body><svg></svg></body></html>",
          startedAt: Date.now() - 2500,
          finishedAt: Date.now(),
        },
      ],
    };
    const { backend, traceManager } = createTestEnv((method) => {
      if (method === "codex.degradeActive") return { batch: activeBatch };
      if (method === "codex.degradeArtifact") {
        return {
          rawReply: "<html><body><svg id='pelican'></svg></body></html>",
          html: "<!doctype html><html><body><svg id='pelican'></svg></body></html>",
        };
      }
      return undefined;
    });

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <div className="relative h-full w-full">
            <CodexWakeupToolbarExtra
              ctx={{
                snapshot: snap,
                visibleAccounts: snap.accounts,
                partitionKey: "all",
                refresh: vi.fn(async () => {}),
              }}
            />
            <CodexDegradeHost />
          </div>
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const pill = await waitFor(() => screen.getByTestId("codex-degrade-floating-pill"));
    fireEvent.click(pill);

    const card = await waitFor(() => screen.getByTestId("codex-degrade-card-acc-deg-1"));
    const iframe = await waitFor(() => {
      const el = card.querySelector("iframe");
      expect(el).toBeTruthy();
      return el!;
    });
    expect(iframe.getAttribute("sandbox")).toBe("allow-scripts");
    expect(iframe.getAttribute("srcdoc") ?? "").toContain("connect-src 'none'");
    expect(iframe.getAttribute("srcdoc") ?? "").toContain("transform-origin");

    fireEvent.click(iframe.parentElement!);
    const detailModal = await waitFor(() => screen.getByTestId("codex-degrade-detail-modal"));
    expect(detailModal).toBeTruthy();
    expect(detailModal.style.maxWidth).toBe("min(1040px, 90vw)");
    expect(detailModal.style.height).toBe("min(680px, 86vh)");
    expect(detailModal.style.maxHeight).toBe("86vh");

    // 验证 Tab 已移入弹窗顶栏中央，预览 iframe 启用一屏自适应且保留不透明沙盒
    const headerTabs = screen.getByTestId("codex-degrade-detail-tabs");
    expect(detailModal.contains(headerTabs)).toBe(true);
    const modalBody = detailModal.querySelector('[data-modal-body="true"]');
    expect(modalBody?.contains(headerTabs)).toBe(false);
    const detailIframe = modalBody?.querySelector("iframe");
    expect(detailIframe).toBeTruthy();
    expect(detailIframe?.getAttribute("sandbox")).toBe("allow-scripts");
    expect(detailIframe?.getAttribute("aria-label")).toBeTruthy();
    expect(detailIframe?.hasAttribute("title")).toBe(false);
    expect(detailIframe?.getAttribute("srcdoc") ?? "").toContain("connect-src 'none'");
    expect(detailIframe?.getAttribute("srcdoc") ?? "").toContain("transform-origin");
    // 底部已移除冗余「关闭」主按钮，仅保留顶栏 × 关闭
    expect(detailModal.querySelectorAll('button[aria-label="关闭"]').length).toBe(1);
    expect(detailModal.textContent).not.toMatch(/关闭$/);

    // 验证切到「HTML 源码」页签正常工作且不报错
    fireEvent.click(screen.getByTestId("codex-degrade-detail-tab-html"));
    expect(modalBody?.querySelector("pre")?.textContent).toContain("id='pelican'");
    fireEvent.click(screen.getByTestId("codex-degrade-detail-tab-preview"));
    expect(modalBody?.querySelector("iframe")).toBeTruthy();

    // 验证结果页支持标准(3×2) / 紧凑(4×2)密度切换且持久化到 OperationTrace
    fireEvent.click(detailModal.querySelector('button[aria-label="关闭"]')!);
    const resultsDialog = await waitFor(() => screen.getByTestId("codex-degrade-dialog"));
    expect(resultsDialog.style.maxWidth).toBe("min(1040px, 90vw)");
    expect(resultsDialog.style.height).toBe("min(680px, 86vh)");
    const grid = screen.getByTestId("codex-degrade-results-grid");
    expect(grid.getAttribute("data-density")).toBe("standard");
    expect(grid.style.gridTemplateColumns).toContain("300px");
    fireEvent.click(screen.getByTestId("codex-degrade-density-compact"));
    expect(traceManager.get("codex.degrade_result_density")).toBe("compact");
    expect(grid.getAttribute("data-density")).toBe("compact");
    expect(grid.style.gridTemplateColumns).toContain("225px");
  });

  it("tags degraded accounts with 降智 in one click, clears tags, and excludes 降智 in Config popover", async () => {
    const baseSnap = makeTestSnapshot();
    const accOk = {
      ...baseSnap.accounts[0]!,
      id: "acc-ok",
      identity: "ok@example.com",
      tags: [] as string[],
      projection: {
        ...baseSnap.accounts[0]!.projection,
        id: "acc-ok",
        title: "ok@example.com",
        tags: [] as string[],
        searchHaystack: "ok@example.com",
      },
    };
    const accBad = {
      ...baseSnap.accounts[0]!,
      id: "acc-bad",
      identity: "bad@example.com",
      tags: [] as string[],
      projection: {
        ...baseSnap.accounts[0]!.projection,
        id: "acc-bad",
        title: "bad@example.com",
        tags: [] as string[],
        searchHaystack: "bad@example.com",
      },
    };
    let liveSnap = {
      ...baseSnap,
      accounts: [accOk, accBad],
      tags: [] as { id: string; platform: string; name: string; order: number; createdAt: number }[],
      summary: { ...baseSnap.summary, total: 2, healthy: 2, abnormal: 0 },
    } as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>;

    const activeBatch: CodexDegradeBatch = {
      id: "55555555-5555-4555-8555-555555555555",
      revision: 3,
      createdAt: Date.now() - 4000,
      status: "completed",
      finishedAt: Date.now(),
      benchmarkId: "milk",
      prompt: "milk",
      model: "gpt-5.6-luna",
      effort: "medium",
      concurrency: 1,
      refreshAfter: false,
      transport: "cli-sandbox",
      items: [
        {
          id: "66666666-6666-4666-8666-666666666601",
          accountId: "acc-ok",
          accountEmail: "ok@example.com",
          planType: "team",
          status: "completed",
          hasHtml: false,
          replyPreview: "46.24 inches",
          startedAt: Date.now() - 3000,
          finishedAt: Date.now() - 1500,
        },
        {
          id: "66666666-6666-4666-8666-666666666602",
          accountId: "acc-bad",
          accountEmail: "bad@example.com",
          planType: "team",
          status: "completed",
          hasHtml: false,
          replyPreview: "99.9 inches",
          startedAt: Date.now() - 1400,
          finishedAt: Date.now(),
        },
      ],
    };

    const { backend, traceManager, callMock } = createTestEnv((method, params) => {
      if (method === "ai.getPlatformSnapshot") return liveSnap;
      if (method === "codex.degradeActive") return { batch: activeBatch };
      if (method === "codex.degradeArtifact") {
        const req = params as { itemId: string };
        return {
          rawReply: req.itemId.endsWith("01") ? "46.24 inches" : "99.9 inches",
        };
      }
      if (method === "ai.batchUpdateTags") {
        const req = params as { ids: string[]; tags: string[]; mode: "add" | "remove" };
        const idSet = new Set(req.ids);
        const nextAccounts = liveSnap.accounts.map((acc) => {
          if (!idSet.has(acc.id)) return acc;
          const prevTags = acc.tags ?? [];
          const nextTags =
            req.mode === "add"
              ? Array.from(new Set([...prevTags, ...req.tags]))
              : prevTags.filter((t) => !req.tags.includes(t));
          return {
            ...acc,
            tags: nextTags,
            projection: { ...acc.projection, tags: nextTags },
          };
        });
        const tagSet = new Set<string>();
        nextAccounts.forEach((a) => (a.tags ?? []).forEach((t) => tagSet.add(t)));
        liveSnap = {
          ...liveSnap,
          accounts: nextAccounts,
          tags: Array.from(tagSet).map((name, idx) => ({
            id: `tag-${idx}`,
            platform: "codex",
            name,
            order: idx,
            createdAt: 1,
          })),
        } as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>;
        return liveSnap;
      }
      return undefined;
    });

    registerAIPlatformPlugin(codexAIPlugin);
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <div className="relative h-full w-full">
            <StandardPlatformWorkbench platform="codex" />
            <CodexDegradeHost />
          </div>
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const pill = await waitFor(() => screen.getByTestId("codex-degrade-floating-pill"));
    fireEvent.click(pill);

    // 1. 客观判题失败的 acc-bad 会出现在「异常项打『降智』」快捷按钮中，一键打标
    const suspectBtn = await waitFor(() => screen.getByTestId("codex-degrade-tag-suspicious-btn"));
    const tagSummaryRow = screen.getByTestId("codex-degrade-summary-row");
    expect(tagSummaryRow.contains(suspectBtn)).toBe(true);
    expect(tagSummaryRow.contains(screen.getByTestId("codex-degrade-tag-all-btn"))).toBe(true);
    expect(tagSummaryRow.contains(screen.getByTestId("codex-degrade-density-standard"))).toBe(true);
    expect(screen.queryByTestId("codex-degrade-dismiss-active-btn")).toBeNull();
    expect(suspectBtn.textContent).toContain("1");
    fireEvent.click(suspectBtn);

    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("ai.batchUpdateTags", {
        platform: "codex",
        ids: ["acc-bad"],
        tags: ["降智"],
        mode: "add",
      });
      expect(screen.getByTestId("codex-degrade-tag-btn-acc-bad").textContent).toContain("清除降智");
    });

    // 2. 最小化降智弹窗，在工作台工具栏「配置」中点击加号打开标签弹窗，切换到「排除」模式并排除 #降智
    fireEvent.click(screen.getByTestId("codex-degrade-minimize-btn"));
    fireEvent.click(screen.getByTestId("filter-popover-trigger"));
    fireEvent.click(screen.getByTestId("filter-tag-add-btn"));
    fireEvent.click(screen.getByTestId("filter-tag-mode-exclude"));
    fireEvent.click(await waitFor(() => screen.getByTestId("filter-tag-降智")));

    await waitFor(() => {
      expect(screen.queryByTestId("codex-card-acc-bad")).toBeNull();
      expect(screen.getByTestId("codex-card-acc-ok")).toBeTruthy();
    });

    // 3. 再次展开结果弹窗，点击卡片的「清除降智」一键消除标签，确认被过滤隐藏的账号恢复展示
    fireEvent.click(screen.getByTestId("codex-degrade-floating-pill"));
    fireEvent.click(await waitFor(() => screen.getByTestId("codex-degrade-tag-btn-acc-bad")));
    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("ai.batchUpdateTags", {
        platform: "codex",
        ids: ["acc-bad"],
        tags: ["降智"],
        mode: "remove",
      });
    });
    fireEvent.click(screen.getByTestId("codex-degrade-minimize-btn"));
    await waitFor(() => {
      expect(screen.getByTestId("codex-card-acc-bad")).toBeTruthy();
    });
  });

  it("shows live streaming stage, preview, and rerouted badge on degrade cards and prompts upgrade for incompatible CLI", async () => {
    const snap = makeTestSnapshot();
    const runningBatch: CodexDegradeBatch = {
      id: "77777777-7777-4777-8777-777777777777",
      revision: 1,
      createdAt: Date.now() - 2000,
      status: "running",
      benchmarkId: "animation",
      prompt: "pelican",
      model: "gpt-6.3-astra",
      effort: "medium",
      concurrency: 1,
      refreshAfter: false,
      transport: "app-server",
      items: [
        {
          id: "88888888-8888-4888-8888-888888888888",
          accountId: "acc-deg-1",
          accountEmail: "tester@example.com",
          planType: "team",
          status: "running",
          stage: "streaming",
          streamChars: 128,
          replyPreview: "<!doctype html><html><svg>",
          responseModel: "gpt-6.2-sol",
          reroutedFrom: "gpt-6.3-astra",
          hasHtml: false,
          startedAt: Date.now() - 1500,
        },
      ],
    };
    const { backend, traceManager } = createTestEnv((method) => {
      if (method === "codex.wakeupCliStatus") {
        return {
          available: true,
          compatible: false,
          version: "0.140.0",
          compatReason: "当前 CLI 版本 0.140.0 过低，需 >= 0.160.0",
        };
      }
      if (method === "codex.degradeActive") return { batch: runningBatch };
      return undefined;
    });

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <div className="relative h-full w-full">
            <CodexWakeupToolbarExtra
              ctx={{
                snapshot: snap,
                visibleAccounts: snap.accounts,
                partitionKey: "all",
                refresh: vi.fn(async () => {}),
              }}
            />
            <CodexDegradeHost />
          </div>
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const pill = await waitFor(() => screen.getByTestId("codex-degrade-floating-pill"));
    fireEvent.click(pill);

    const card = await waitFor(() => screen.getByTestId("codex-degrade-card-acc-deg-1"));
    expect(card.textContent).toContain("生成中");
    expect(card.textContent).toContain("128");
    expect(card.textContent).toContain("重路由 gpt-6.3-astra→gpt-6.2-sol");
    expect(card.textContent).toContain("<!doctype html>");
  });

  it("locks dialog dimensions across setup/history/results and keeps History tab active with back button when viewing records", async () => {
    const historyBatch: CodexDegradeBatch = {
      id: "99999999-9999-4999-8999-999999999901",
      revision: 1,
      createdAt: Date.now() - 60_000,
      status: "completed",
      finishedAt: Date.now() - 50_000,
      benchmarkId: "milk",
      prompt: "milk",
      model: "gpt-6.2-astra",
      effort: "high",
      concurrency: 1,
      refreshAfter: false,
      transport: "cli-sandbox",
      items: [
        {
          id: "99999999-9999-4999-8999-999999999911",
          accountId: "acc-hist-1",
          accountEmail: "hist@example.com",
          planType: "team",
          status: "completed",
          hasHtml: false,
          replyPreview: "46.24 inches",
          startedAt: Date.now() - 59_000,
          finishedAt: Date.now() - 55_000,
        },
        {
          id: "99999999-9999-4999-8999-999999999912",
          accountId: "acc-hist-2",
          accountEmail: "hist2@example.com",
          planType: "free",
          status: "cancelled",
          hasHtml: false,
          startedAt: Date.now() - 54_000,
          finishedAt: Date.now() - 50_000,
        },
      ],
    };
    const activeBatch: CodexDegradeBatch = {
      id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
      revision: 1,
      createdAt: Date.now() - 10_000,
      status: "completed",
      finishedAt: Date.now() - 5_000,
      benchmarkId: "animation",
      prompt: "pelican",
      model: "gpt-6.3-astra",
      effort: "medium",
      concurrency: 1,
      refreshAfter: false,
      transport: "cli-sandbox",
      items: [
        {
          id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
          accountId: "acc-deg-1",
          accountEmail: "tester@example.com",
          planType: "team",
          status: "completed",
          hasHtml: false,
          replyPreview: "ok",
          startedAt: Date.now() - 9_000,
          finishedAt: Date.now() - 5_000,
        },
      ],
    };
    let activeResp: CodexDegradeBatch | null = null;
    const { backend, traceManager } = createTestEnv((method) => {
      if (method === "codex.degradeActive") return { batch: activeResp };
      if (method === "codex.degradeHistory") {
        return {
          items: [
            {
              id: historyBatch.id,
              createdAt: historyBatch.createdAt,
              finishedAt: historyBatch.finishedAt,
              status: historyBatch.status,
              benchmarkId: historyBatch.benchmarkId,
              model: historyBatch.model,
              effort: historyBatch.effort,
              total: 2,
              completed: 1,
              failed: 0,
            },
          ],
          hasMore: false,
          total: 1,
        };
      }
      if (method === "codex.degradeGetBatch") return historyBatch;
      if (method === "codex.degradeArtifact") return { rawReply: "46.24 inches" };
      return undefined;
    });

    openDegradeFromToolbar();
    const { unmount } = render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexDegradeHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const dialog = await waitFor(() => screen.getByTestId("codex-degrade-dialog"));
    const expectLockedFrame = () => {
      expect(dialog.style.maxWidth).toBe("min(1040px, 90vw)");
      expect(dialog.style.height).toBe("min(680px, 86vh)");
      expect(dialog.style.maxHeight).toBe("86vh");
    };
    expectLockedFrame();

    // 1. 切到检测记录并点击查看（active 为空时）：保持检测记录高亮、不增删 Tab、不出现重复「新建检测」
    fireEvent.click(screen.getByTestId("codex-degrade-tab-history"));
    expectLockedFrame();
    const historyRow = await waitFor(() => screen.getByTestId(`codex-degrade-history-${historyBatch.id}`));
    fireEvent.click(historyRow);

    const backBtn = await waitFor(() => screen.getByTestId("codex-degrade-back-history-btn"));
    expectLockedFrame();
    expect(screen.getByTestId("codex-degrade-tab-history").getAttribute("aria-selected")).toBe("true");
    expect(screen.getByTestId("codex-degrade-tab-setup").getAttribute("aria-selected")).toBe("false");
    expect(screen.queryByTestId("codex-degrade-tab-results")).toBeNull();
    expect(screen.queryAllByRole("button", { name: "新建检测" }).length).toBe(0);
    expect(screen.getAllByRole("tab", { name: "新建检测" }).length).toBe(1);
    const summaryRow = screen.getByTestId("codex-degrade-summary-row");
    expect(summaryRow.contains(screen.getByTestId("codex-degrade-density-standard"))).toBe(true);
    expect(summaryRow.contains(screen.getByRole("button", { name: /全部/ }))).toBe(true);
    expect(summaryRow.contains(screen.getByRole("button", { name: /已完成/ }))).toBe(true);

    // 2. 点击「返回记录」回到列表
    fireEvent.click(backBtn);
    await waitFor(() => screen.getByTestId(`codex-degrade-history-${historyBatch.id}`));
    expect(screen.queryByTestId("codex-degrade-back-history-btn")).toBeNull();

    // 3. 再次钻取历史后，直接点顶栏「检测记录」同样回到列表
    fireEvent.click(screen.getByTestId(`codex-degrade-history-${historyBatch.id}`));
    await waitFor(() => screen.getByTestId("codex-degrade-back-history-btn"));
    fireEvent.click(screen.getByTestId("codex-degrade-tab-history"));
    await waitFor(() => screen.getByTestId(`codex-degrade-history-${historyBatch.id}`));

    unmount();

    // 4. 存在 active 批次时查看另一条历史记录：「当前结果」保留自身标签与计数，「检测记录」保持高亮
    resetCodexDegradeStoreForTest();
    activeResp = activeBatch;
    openDegradeFromToolbar();
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexDegradeHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    await waitFor(() => screen.getByTestId("codex-degrade-tab-results"));
    fireEvent.click(screen.getByTestId("codex-degrade-tab-history"));
    fireEvent.click(await waitFor(() => screen.getByTestId(`codex-degrade-history-${historyBatch.id}`)));
    await waitFor(() => screen.getByTestId("codex-degrade-back-history-btn"));
    const resultsTab = screen.getByTestId("codex-degrade-tab-results");
    expect(resultsTab.textContent).toContain("当前结果");
    expect(resultsTab.textContent).toContain("1");
    expect(resultsTab.getAttribute("aria-selected")).toBe("false");
    expect(screen.getByTestId("codex-degrade-tab-history").getAttribute("aria-selected")).toBe("true");
    fireEvent.click(resultsTab);
    await waitFor(() => screen.getByTestId("codex-degrade-card-acc-deg-1"));
    expect(resultsTab.getAttribute("aria-selected")).toBe("true");
    expect(screen.queryByTestId("codex-degrade-back-history-btn")).toBeNull();
  });

  it("isolates animation/custom prompts, hides minimize without active batch, supports detail prev/next with tab persistence, and guards history reuse while running", async () => {
    const batchTwo: CodexDegradeBatch = {
      id: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
      revision: 1,
      createdAt: Date.now() - 20_000,
      status: "completed",
      finishedAt: Date.now() - 10_000,
      benchmarkId: "animation",
      prompt: "Pelican",
      model: "gpt-6.2-sol",
      effort: "high",
      concurrency: 1,
      refreshAfter: false,
      transport: "cli-sandbox",
      items: [
        {
          id: "it-a",
          accountId: "acc-a",
          accountEmail: "a@example.com",
          planType: "team",
          status: "completed",
          hasHtml: true,
          replyPreview: "<html><body>A</body></html>",
          startedAt: Date.now() - 19_000,
          finishedAt: Date.now() - 15_000,
        },
        {
          id: "it-b",
          accountId: "acc-b",
          accountEmail: "b@example.com",
          planType: "team",
          status: "completed",
          hasHtml: true,
          replyPreview: "<html><body>B</body></html>",
          startedAt: Date.now() - 14_000,
          finishedAt: Date.now() - 10_000,
        },
      ],
    };
    const { backend, traceManager, callMock } = createTestEnv((method, params) => {
      if (method === "codex.degradeActive") return { batch: null };
      if (method === "codex.degradeHistory") {
        return {
          items: [
            {
              id: batchTwo.id,
              createdAt: batchTwo.createdAt,
              finishedAt: batchTwo.finishedAt,
              status: batchTwo.status,
              benchmarkId: batchTwo.benchmarkId,
              model: batchTwo.model,
              effort: batchTwo.effort,
              total: 2,
              completed: 2,
              failed: 0,
            },
          ],
          hasMore: false,
          total: 1,
        };
      }
      if (method === "codex.degradeGetBatch") return batchTwo;
      if (method === "codex.degradeArtifact") {
        const req = params as { itemId: string };
        return req.itemId === "it-a"
          ? { rawReply: "A", html: "<html><body>ITEM_A_HTML</body></html>" }
          : { rawReply: "B", html: "<html><body>ITEM_B_HTML</body></html>" };
      }
      if (method === "codex.degradeRetentionSet") {
        const req = params as { days: number };
        return { days: req.days };
      }
      return undefined;
    });

    openDegradeFromToolbar();
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexDegradeHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    // 1. 无 active 批次时隐藏「最小化到浮窗」按钮
    await waitFor(() => screen.getByTestId("codex-degrade-dialog"));
    expect(screen.queryByTestId("codex-degrade-minimize-btn")).toBeNull();

    // 2. 编辑动画题提示词不会覆盖自定义题提示词，且支持一键恢复默认
    const promptInput = screen.getByTestId("codex-degrade-prompt-input") as HTMLTextAreaElement;
    const defaultAnimPrompt = promptInput.value;
    fireEvent.change(promptInput, { target: { value: "My edited pelican" } });
    expect(screen.getByTestId("codex-degrade-reset-prompt")).toBeTruthy();

    fireEvent.click(screen.getByTestId("codex-degrade-bench-custom"));
    expect((screen.getByTestId("codex-degrade-prompt-input") as HTMLTextAreaElement).value).toBe("");
    fireEvent.change(screen.getByTestId("codex-degrade-prompt-input"), { target: { value: "My custom prompt" } });

    fireEvent.click(screen.getByTestId("codex-degrade-bench-animation"));
    expect((screen.getByTestId("codex-degrade-prompt-input") as HTMLTextAreaElement).value).toBe("My edited pelican");
    fireEvent.click(screen.getByTestId("codex-degrade-reset-prompt"));
    expect((screen.getByTestId("codex-degrade-prompt-input") as HTMLTextAreaElement).value).toBe(defaultAnimPrompt);

    // 3. 检测记录页保留天数输入框支持 Enter 保存
    fireEvent.click(screen.getByTestId("codex-degrade-tab-history"));
    const daysInput = await waitFor(() => screen.getByLabelText("历史保留天数"));
    fireEvent.change(daysInput, { target: { value: "14" } });
    fireEvent.keyDown(daysInput, { key: "Enter" });
    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("codex.degradeRetentionSet", { days: 14 });
    });

    // 4. 详情灯箱支持 Prev/Next 与键盘 ← / → 切换，且保留当前「HTML 源码」页签
    fireEvent.click(await waitFor(() => screen.getByTestId(`codex-degrade-history-${batchTwo.id}`)));
    const cardA = await waitFor(() => screen.getByTestId("codex-degrade-card-acc-a"));
    await waitFor(() => expect(cardA.querySelector("iframe")).toBeTruthy());
    fireEvent.click(cardA.querySelector("iframe")!.parentElement!);
    const modal = await waitFor(() => screen.getByTestId("codex-degrade-detail-modal"));
    fireEvent.click(screen.getByTestId("codex-degrade-detail-tab-html"));
    await waitFor(() => expect(modal.querySelector("pre")?.textContent).toContain("ITEM_A_HTML"));

    fireEvent.click(screen.getByTestId("codex-degrade-detail-next"));
    await waitFor(() => expect(modal.querySelector("pre")?.textContent).toContain("ITEM_B_HTML"));
    expect(screen.getByTestId("codex-degrade-detail-tab-html").getAttribute("aria-selected")).toBe("true");

    // 验证在内部页签/正文聚焦时按 ← / → 可穿越 Portal 隔离稳定切换且保留当前页签
    const htmlTab = screen.getByTestId("codex-degrade-detail-tab-html");
    htmlTab.focus();
    fireEvent.keyDown(htmlTab, { key: "ArrowLeft" });
    await waitFor(() => expect(modal.querySelector("pre")?.textContent).toContain("ITEM_A_HTML"));
    expect(screen.getByTestId("codex-degrade-detail-tab-html").getAttribute("aria-selected")).toBe("true");

    const rawPre = modal.querySelector("pre")!;
    fireEvent.keyDown(rawPre, { key: "ArrowRight" });
    await waitFor(() => expect(modal.querySelector("pre")?.textContent).toContain("ITEM_B_HTML"));
    expect(screen.getByTestId("codex-degrade-detail-tab-html").getAttribute("aria-selected")).toBe("true");
  });

  it("contains sr-only checkboxes inside each row and selects all 23 accounts including non-full-quota rows", async () => {
    const base = makeTestSnapshot();
    const accounts = Array.from({ length: 23 }, (_, idx) => {
      const id = `acc-23-${String(idx + 1).padStart(2, "0")}`;
      const isFull = idx < 21;
      const hourlyPct = isFull ? 100 : idx === 21 ? 81 : 80;
      const weeklyPct = isFull ? 99 : idx === 21 ? 53 : 78;
      return {
        ...base.accounts[0]!,
        id,
        identity: `user${idx + 1}@example.com`,
        displayName: `Workspace ${idx + 1}`,
        projection: {
          ...base.accounts[0]!.projection,
          id,
          title: `user${idx + 1}@example.com`,
          subtitle: `Workspace ${idx + 1}`,
          primaryMetric: `5h ${hourlyPct}%`,
          searchHaystack: `user${idx + 1}@example.com`,
        },
        quota: {
          ...base.accounts[0]!.quota!,
          hourlyPercentage: hourlyPct,
          weeklyPercentage: weeklyPct,
        },
      };
    });
    const snap = {
      ...base,
      accounts,
      summary: { total: 23, healthy: 23, abnormal: 0 },
    } as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>;

    const { backend, traceManager } = createTestEnv((method) => {
      if (method === "ai.getPlatformSnapshot") return snap;
      return undefined;
    });

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <div className="relative h-full w-full">
            <CodexWakeupToolbarExtra
              ctx={{
                snapshot: snap,
                visibleAccounts: snap.accounts,
                partitionKey: "all",
                refresh: vi.fn(async () => {}),
              }}
            />
            <CodexDegradeHost />
          </div>
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    fireEvent.click(screen.getByTestId("codex-degrade-toolbar-btn"));
    const dialog = await waitFor(() => screen.getByTestId("codex-degrade-dialog"));
    expect(dialog.textContent).toContain("待测账号 (0/23)");

    // 每个 sr-only 复选框都必须被所在行（label.relative）包裹，严禁逃逸到 overflow-hidden 弹窗外壳触发 focus 滚屏白屏
    const row22 = screen.getByTestId("codex-degrade-acc-acc-23-22");
    const row23 = screen.getByTestId("codex-degrade-acc-acc-23-23");
    const input22 = row22.querySelector('input[type="checkbox"]') as HTMLInputElement;
    const input23 = row23.querySelector('input[type="checkbox"]') as HTMLInputElement;
    expect(input22.classList.contains("sr-only")).toBe(true);
    expect(row22.classList.contains("relative")).toBe(true);
    expect(row23.classList.contains("relative")).toBe(true);

    // 点击「满额 (21)」仅选中 5h 100% 的 21 个账号，继续手动勾选第 22、23 个后应变为 23/23
    fireEvent.click(screen.getByRole("button", { name: "满额 (21)" }));
    expect(dialog.textContent).toContain("待测账号 (21/23)");
    expect(input22.checked).toBe(false);
    expect(input23.checked).toBe(false);

    fireEvent.click(row22);
    expect(input22.checked).toBe(true);
    expect(dialog.textContent).toContain("待测账号 (22/23)");

    fireEvent.click(row23);
    expect(input23.checked).toBe(true);
    expect(dialog.textContent).toContain("待测账号 (23/23)");
    expect(screen.getByTestId("codex-degrade-start-btn").textContent).toContain("开始检测 (23)");

    // 验证取消全选与全选能正确覆盖全部 23 个账号
    fireEvent.click(screen.getByTestId("codex-degrade-toggle-all"));
    expect(dialog.textContent).toContain("待测账号 (0/23)");
    fireEvent.click(screen.getByTestId("codex-degrade-toggle-all"));
    expect(dialog.textContent).toContain("待测账号 (23/23)");
  });

  it("hot-switches recommended model label across zh-CN/en-US and renders no duplicate sr-only dialog title", async () => {
    const snap = makeTestSnapshot();
    const { backend, traceManager } = createTestEnv((method) => {
      if (method === "ai.getPlatformSnapshot") return snap;
      return undefined;
    });

    try {
      await setAppLocale("zh-CN");
      render(
        <AppEnvironmentProvider value={{ backend, traceManager }}>
          <AIStoreBoundary>
            <div className="relative h-full w-full">
              <CodexWakeupToolbarExtra
                ctx={{
                  snapshot: snap,
                  visibleAccounts: snap.accounts,
                  partitionKey: "all",
                  refresh: vi.fn(async () => {}),
                }}
              />
              <CodexDegradeHost />
            </div>
          </AIStoreBoundary>
        </AppEnvironmentProvider>,
      );

      fireEvent.click(screen.getByTestId("codex-degrade-toolbar-btn"));
      const dialog = await waitFor(() => screen.getByTestId("codex-degrade-dialog"));
      const modelSelect = await screen.findByTestId("codex-degrade-model-select");
      await waitFor(() => expect(modelSelect.textContent).toContain("GPT-6.3 Astra（推荐）"));

      // customHeader 已使用 MoteHaloDialogTitle 包裹可见 h2，Portal 不应重复生成 sr-only 标题
      const layer = dialog.closest("[data-motehalo-overlay-layer='true']")!;
      expect(layer.querySelectorAll("h2.sr-only, span.sr-only")).toHaveLength(0);

      await setAppLocale("en-US");
      await waitFor(() => expect(modelSelect.textContent).toContain("GPT-6.3 Astra (Recommended)"));

      await setAppLocale("zh-CN");
      await waitFor(() => expect(modelSelect.textContent).toContain("GPT-6.3 Astra（推荐）"));
    } finally {
      await setAppLocale("zh-CN");
    }
  });

  it("persists expand/restore toggle state via OperationTrace across remounts and locales", async () => {
    const { backend, traceManager } = createTestEnv();

    try {
      await setAppLocale("zh-CN");
      openDegradeFromToolbar();
      const firstMount = render(
        <AppEnvironmentProvider value={{ backend, traceManager }}>
          <AIStoreBoundary>
            <CodexDegradeHost />
          </AIStoreBoundary>
        </AppEnvironmentProvider>,
      );

      const dialog = await waitFor(() => screen.getByTestId("codex-degrade-dialog"));
      const expandBtn = screen.getByTestId("codex-degrade-expand-btn");
      expect(dialog.classList.contains("motehalo-dialog-resizable")).toBe(true);
      expect(dialog.querySelector(".motehalo-animate-stage")).toBeTruthy();
      expect(expandBtn.querySelector(".motehalo-animate-icon-pop")).toBeTruthy();
      expect(expandBtn.getAttribute("aria-pressed")).toBe("false");
      expect(expandBtn.getAttribute("aria-label")).toBe("放大降智检测弹窗");
      expect(dialog.style.maxWidth).toBe("min(1040px, 90vw)");
      expect(dialog.style.height).toBe("min(680px, 86vh)");
      expect(dialog.style.maxHeight).toBe("86vh");

      // 点击放大并确认写入持久化 trace 键
      fireEvent.click(expandBtn);
      await waitFor(() => {
        expect(expandBtn.getAttribute("aria-pressed")).toBe("true");
        expect(expandBtn.getAttribute("aria-label")).toBe("还原降智检测弹窗");
      });
      expect(dialog.style.maxWidth).toBe("calc(100vw - 32px)");
      expect(dialog.style.height).toBe("calc(100vh - 32px)");
      expect(dialog.style.maxHeight).toBe("calc(100vh - 32px)");
      expect(traceManager.get("codex.degrade_dialog_expanded")).toBe("true");

      // 模拟重开/重启：卸载后使用同一 traceManager 重新挂载，应直接恢复放大态
      firstMount.unmount();
      openDegradeFromToolbar();
      render(
        <AppEnvironmentProvider value={{ backend, traceManager }}>
          <AIStoreBoundary>
            <CodexDegradeHost />
          </AIStoreBoundary>
        </AppEnvironmentProvider>,
      );

      const reopenedDialog = await waitFor(() => screen.getByTestId("codex-degrade-dialog"));
      const reopenedBtn = screen.getByTestId("codex-degrade-expand-btn");
      expect(reopenedBtn.getAttribute("aria-pressed")).toBe("true");
      expect(reopenedDialog.style.maxWidth).toBe("calc(100vw - 32px)");
      expect(reopenedDialog.style.height).toBe("calc(100vh - 32px)");

      // 切换英文文案并还原
      await setAppLocale("en-US");
      await waitFor(() => expect(reopenedBtn.getAttribute("aria-label")).toBe("Restore quality check dialog"));
      fireEvent.click(reopenedBtn);
      await waitFor(() => {
        expect(reopenedBtn.getAttribute("aria-pressed")).toBe("false");
        expect(reopenedBtn.getAttribute("aria-label")).toBe("Expand quality check dialog");
      });
      expect(reopenedDialog.style.maxWidth).toBe("min(1040px, 90vw)");
      expect(traceManager.get("codex.degrade_dialog_expanded")).toBe("false");

      // 参考面板折叠应使用平滑 collapse 容器而非生硬卸载，且切换状态更新 data-open/aria-hidden
      const refPanel = screen.getByTestId("codex-degrade-ref-panel");
      expect(refPanel.classList.contains("motehalo-collapse")).toBe(true);
      expect(refPanel.getAttribute("data-open")).toBe("false");
      expect(refPanel.getAttribute("aria-hidden")).toBe("true");
      fireEvent.click(screen.getByRole("button", { name: "Reference" }));
      expect(refPanel.getAttribute("data-open")).toBe("true");
      expect(refPanel.getAttribute("aria-hidden")).toBe("false");
    } finally {
      await setAppLocale("zh-CN");
    }
  });

  it("renders waiting and reconnecting running stage labels and badges accurately", async () => {
    const runningBatch = {
      id: "99999999-9999-4999-8999-999999999999",
      revision: 1,
      createdAt: Date.now() - 2000,
      status: "running",
      benchmarkId: "animation",
      prompt: "pelican",
      model: "gpt-6.2-sol",
      effort: "max",
      concurrency: 1,
      refreshAfter: false,
      transport: "app-server",
      items: [
        {
          id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
          accountId: "acc-wait-1",
          accountEmail: "wait@example.com",
          planType: "team",
          status: "running",
          stage: "waiting",
          hasHtml: false,
          startedAt: Date.now() - 1500,
        },
        {
          id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
          accountId: "acc-reconn-1",
          accountEmail: "reconn@example.com",
          planType: "team",
          status: "running",
          stage: "reconnecting",
          hasHtml: false,
          startedAt: Date.now() - 1500,
        },
      ],
    };
    const { backend, traceManager } = createTestEnv((method) => {
      if (method === "codex.degradeActive") return { batch: runningBatch };
      return undefined;
    });

    await setAppLocale("zh-CN");
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexDegradeHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const pill = await waitFor(() => screen.getByTestId("codex-degrade-floating-pill"));
    fireEvent.click(pill);

    await waitFor(() => {
      expect(screen.getByText("等待模型响应...")).toBeTruthy();
      expect(screen.getByText("等待响应")).toBeTruthy();
      expect(screen.getByText("重连重试中...")).toBeTruthy();
      expect(screen.getByText("重连中")).toBeTruthy();
    });
  });

  it("auto-pauses grid thumbnail previews with staggered mount queue, plays only one hovered card, and pauses grid while detail modal is open", async () => {
    const thumbDoc = buildDegradeSandboxDocument("<!doctype html><html><body><svg></svg></body></html>", {
      fitToViewport: true,
      thumbnailMode: true,
    });
    expect(thumbDoc).toContain("data-mh-paused");
    expect(thumbDoc).toContain("animation-play-state:paused");
    expect(thumbDoc).toContain(DEGRADE_PREVIEW_CONTROL_MSG);
    expect(thumbDoc).toContain(DEGRADE_PREVIEW_SETTLED_MSG);

    const liveDoc = buildDegradeSandboxDocument("<!doctype html><html><body><svg></svg></body></html>", {
      fitToViewport: true,
    });
    expect(liveDoc).not.toContain(DEGRADE_PREVIEW_CONTROL_MSG);

    const items = Array.from({ length: 6 }, (_, idx) => ({
      id: `item-anim-${idx + 1}`,
      accountId: `acc-anim-${idx + 1}`,
      accountEmail: `pelican${idx + 1}@example.com`,
      planType: "team",
      status: "completed" as const,
      hasHtml: true,
      replyPreview: `<html><body><svg id="p-${idx + 1}"></svg></body></html>`,
      startedAt: Date.now() - 3000,
      finishedAt: Date.now() - 1000,
    }));
    const animBatch: CodexDegradeBatch = {
      id: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
      revision: 1,
      createdAt: Date.now() - 4000,
      status: "completed",
      finishedAt: Date.now() - 1000,
      benchmarkId: "animation",
      prompt: "Pelican test",
      model: "gpt-6.3-astra",
      effort: "high",
      concurrency: 1,
      refreshAfter: false,
      transport: "app-server",
      items,
    };

    const { backend, traceManager } = createTestEnv((method, params) => {
      if (method === "codex.degradeActive") return { batch: animBatch };
      if (method === "codex.degradeArtifact") {
        const req = params as { itemId: string };
        return {
          rawReply: `<html><body><svg id="${req.itemId}"></svg></body></html>`,
          html: `<!doctype html><html><body><svg id="${req.itemId}"></svg></body></html>`,
        };
      }
      return undefined;
    });

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexDegradeHost />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const pill = await waitFor(() => screen.getByTestId("codex-degrade-floating-pill"));
    fireEvent.click(pill);

    // 1. 首批至多并发挂载 4 个缩略 iframe，避免多卡同时初始化冲爆主线程/GPU；随后全部稳定挂载
    await waitFor(() => {
      const grid = screen.getByTestId("codex-degrade-results-grid");
      expect(grid.querySelectorAll("iframe").length).toBeGreaterThanOrEqual(4);
    });
    const grid = screen.getByTestId("codex-degrade-results-grid");
    await waitFor(
      () => {
        expect(grid.querySelectorAll("iframe").length).toBe(6);
      },
      { timeout: 2500 },
    );

    const card1 = screen.getByTestId("codex-degrade-card-acc-anim-1");
    const card2 = screen.getByTestId("codex-degrade-card-acc-anim-2");
    const preview1 = card1.querySelector<HTMLButtonElement>("[data-preview-playing]")!;
    const preview2 = card2.querySelector<HTMLButtonElement>("[data-preview-playing]")!;
    expect(preview1.getAttribute("data-preview-playing")).toBe("false");
    expect(preview2.getAttribute("data-preview-playing")).toBe("false");
    expect(card1.querySelector("iframe")?.getAttribute("srcdoc") ?? "").toContain(DEGRADE_PREVIEW_CONTROL_MSG);

    // 2. 悬停卡片 1 仅激活卡片 1 播放；切到卡片 2 时卡片 1 自动暂停
    fireEvent.mouseEnter(preview1);
    await waitFor(() => {
      expect(preview1.getAttribute("data-preview-playing")).toBe("true");
      expect(preview2.getAttribute("data-preview-playing")).toBe("false");
    });

    fireEvent.mouseLeave(preview1);
    fireEvent.mouseEnter(preview2);
    await waitFor(() => {
      expect(preview1.getAttribute("data-preview-playing")).toBe("false");
      expect(preview2.getAttribute("data-preview-playing")).toBe("true");
    });

    // 3. 点击打开详情灯箱时，网格预览立即全部暂停，灯箱内单独全速播放（不注入缩略暂停控制）
    fireEvent.click(preview2);
    const detailModal = await waitFor(() => screen.getByTestId("codex-degrade-detail-modal"));
    expect(preview2.getAttribute("data-preview-playing")).toBe("false");
    const detailIframe = detailModal.querySelector("iframe");
    expect(detailIframe).toBeTruthy();
    expect(detailIframe?.getAttribute("srcdoc") ?? "").not.toContain(DEGRADE_PREVIEW_CONTROL_MSG);
  });
});
