import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { OperationTraceManager } from "@motehalo/core-persistence";
import { setAppLocale } from "@motehalo/core-i18n";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { t3codeAIPlugin, t3codeFeatureManifest } from "../index";
import { T3CodeAccountCard } from "../T3CodeAccountCard";
import { T3CodeDetailBody } from "../T3CodeDetailBody";
import { T3CodeProviderBindingsModal } from "../T3CodeProviderBindingsPanel";
import type { T3CodePayload, T3CodeQuota } from "../types";

afterEach(cleanup);

function makeT3Ctx(
  overrides: Partial<PlatformCardRenderContext<T3CodePayload, T3CodeQuota>> = {},
): PlatformCardRenderContext<T3CodePayload, T3CodeQuota> {
  return {
    account: {
      id: "t3-1",
      platform: "t3code",
      identity: "alice@t3.dev",
      displayName: "Alice T3",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        email: "alice@t3.dev",
        name: "Alice T3",
        userId: "user_2abc",
        sessionId: "sess_9xyz",
        planType: "CLERK",
        expiresAt: 1_700_200_000_000,
        stateDir: "C:\\Users\\demo\\.t3",
      },
      quota: {
        plan: "CLERK",
        hasUsage: true,
        boundProviders: 2,
        totalProviders: 3,
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "t3-1",
        platform: "t3code",
        title: "Alice T3",
        planLabel: "CLERK",
        tierKey: "CLERK",
        health: "healthy",
        score: 100,
        remainingPct: 100,
        primaryMetric: "2/3",
        searchHaystack: "alice@t3.dev user_2abc",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: false,
      },
      createdAt: 1_700_000_000_000,
      lastUsedAt: 1_700_000_000_000,
      lastRefreshedAt: 1_700_000_000_000,
    },
    isActive: true,
    isSelected: false,
    isRecommended: false,
    isBusy: false,
    privacyMode: false,
    nowMs: 1_700_000_000_000,
    onToggleSelect: vi.fn(),
    onSwitch: vi.fn(),
    onRefresh: vi.fn(),
    onDelete: vi.fn(),
    onOpenMeta: vi.fn(),
    onOpenDetail: vi.fn(),
    onOpenLaunch: vi.fn(),
    onCopyIdentity: vi.fn(),
    ...overrides,
  };
}

describe("@motehalo/feature-t3code-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(t3codeFeatureManifest.id).toBe("t3code");
    expect(t3codeAIPlugin.id).toBe("t3code");
    expect(typeof t3codeAIPlugin.renderAccountCard).toBe("function");
    expect(typeof t3codeAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders T3CodeAccountCard provider binding count, JWT expiry, alert banner, and footer actions", () => {
    const onSwitch = vi.fn();
    const onRefresh = vi.fn();
    const base = makeT3Ctx({ onSwitch, onRefresh });
    const ctx: PlatformCardRenderContext<T3CodePayload, T3CodeQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "Clerk 会话已失效",
      },
    };

    render(<T3CodeAccountCard ctx={ctx} />);

    const card = screen.getByTestId("t3code-card-t3-1");
    expect(card.textContent).toContain("Alice T3");
    expect(card.textContent).toContain("CLERK");
    expect(card.textContent).toContain("当前");
    expect(card.textContent).toContain("2 / 3 已绑定");
    expect(card.textContent).toContain("JWT 到期");
    expect(card.textContent).toContain("Clerk 会话已失效");

    fireEvent.click(screen.getByRole("button", { name: "重写" }));
    expect(onSwitch).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "刷新配额" }));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it("masks email in privacy mode and renders Clerk metadata in T3CodeDetailBody", () => {
    render(<T3CodeAccountCard ctx={makeT3Ctx({ privacyMode: true })} />);
    expect(screen.getByTestId("t3code-card-t3-1").textContent).not.toContain("alice@t3.dev");
    cleanup();

    const detailCtx: PlatformDetailRenderContext<T3CodePayload, T3CodeQuota> = {
      account: makeT3Ctx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<T3CodeDetailBody ctx={detailCtx} />);
    expect(screen.getByText("user_2abc")).toBeTruthy();
    expect(screen.getByText("sess_9xyz")).toBeTruthy();
    expect(screen.getByText("2 / 3")).toBeTruthy();
    expect(screen.getByText("C:\\Users\\demo\\.t3")).toBeTruthy();
  });

  it("renders MoteHaloSelect combobox instead of native select in provider bindings modal", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "t3code.listProviders") {
        return {
          stateDir: "C:\\Users\\demo\\.t3",
          providers: [{ instanceId: "p1", driver: "demo", displayName: "Demo Provider", boundAccountId: "" }],
          bindableAccounts: [{ accountId: "a1", platform: "demo", title: "Demo Acc", planLabel: "PRO", remainingPct: 80 }],
        };
      }
      if (method === "t3code.usageSummary") {
        return { fromCache: false, summary: { providerCount: 1, totalModels: 2, providers: [] } };
      }
      return {};
    });
    const backend = { call: callSpy, subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
    const env: AppEnvironment = { backend, traceManager: new OperationTraceManager({ backend }) };
    render(
      <AppEnvironmentProvider value={env}>
        <T3CodeProviderBindingsModal open onClose={vi.fn()} />
      </AppEnvironmentProvider>,
    );
    const combo = await screen.findByRole("combobox");
    expect(combo).toBeTruthy();
    expect(document.querySelectorAll("select").length).toBe(0);
  });

  it("localizes no_local_usage_snapshot errorCode in en-US even if backend error string is Chinese", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "t3code.listProviders") {
        return { stateDir: "C:\\Users\\demo\\.t3", providers: [], bindableAccounts: [] };
      }
      if (method === "t3code.usageSummary") {
        return {
          fromCache: false,
          errorCode: "no_local_usage_snapshot",
          error: "尚未检测到 T3 Code 本地用量快照，请先启动 T3 Code 并绑定 Provider",
        };
      }
      return {};
    });
    const backend = { call: callSpy, subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
    const env: AppEnvironment = { backend, traceManager: new OperationTraceManager({ backend }) };
    await setAppLocale("en-US");
    try {
      render(
        <AppEnvironmentProvider value={env}>
          <T3CodeProviderBindingsModal open onClose={vi.fn()} />
        </AppEnvironmentProvider>,
      );
      const hint = await screen.findByTestId("t3code-usage-empty-hint");
      expect(hint.textContent).toContain("No local T3 Code usage snapshot detected yet");
      expect(hint.textContent).not.toContain("尚未检测到");
    } finally {
      await setAppLocale("zh-CN");
    }
  });

  it("wraps dialog subtitle with title attribute and formats driver IDs to formal brand names", async () => {
    const callSpy = vi.fn(async (method: string) => {
      if (method === "t3code.listProviders") {
        return {
          stateDir: "C:\\Users\\demo\\.t3",
          providers: [{ instanceId: "p-ag", driver: "antigravity", displayName: "AG Pool", boundAccountId: "" }],
          bindableAccounts: [],
        };
      }
      if (method === "t3code.usageSummary") {
        return { fromCache: false, summary: { providerCount: 0, totalModels: 0, providers: [] } };
      }
      return {};
    });
    const backend = { call: callSpy, subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
    const env: AppEnvironment = { backend, traceManager: new OperationTraceManager({ backend }) };
    render(
      <AppEnvironmentProvider value={env}>
        <T3CodeProviderBindingsModal open onClose={vi.fn()} />
      </AppEnvironmentProvider>,
    );

    const subtitleText = "将 MoteHalo 中的 Codex / Antigravity 账号一键落盘绑定到 T3 Code 的 settings.json 与独立 shadow/acp 目录。";
    const subtitleEl = await screen.findByText(subtitleText);
    expect(subtitleEl.className).not.toContain("truncate");
    expect(subtitleEl.className).toContain("break-words");
    expect(subtitleEl.getAttribute("title")).toBe(subtitleText);

    expect(await screen.findByText("Antigravity")).toBeTruthy();
    expect(screen.getByRole("combobox").textContent).toContain("请先在 Antigravity 页面添加账号");
    expect(screen.getByRole("combobox").textContent).not.toContain("请先在 antigravity 页面添加账号");
  });
});
