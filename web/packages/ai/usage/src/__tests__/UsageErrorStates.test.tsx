import { act, cleanup, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import type { UsageDashboardResult } from "@motehalo/ai-sdk";
import { FALLBACK_USAGE_CAPABILITIES, useUsageDataState, useUsageDataSync } from "../hooks/useUsageDataLoader";
import { UsageOverviewTab } from "../tabs/UsageOverviewTab";
import { UsageEventsTab } from "../tabs/UsageEventsTab";

const DASH: UsageDashboardResult = {
  platform: "nova",
  capabilities: FALLBACK_USAGE_CAPABILITIES,
  updatedAtMs: 2000,
  preset: "today",
  rangeStartMs: 1000,
  rangeEndMs: 2000,
  rangeStatus: "active",
  selectedAccount: "all",
  availableAccounts: ["a@example.com"],
  hasUnattributed: false,
  totalRequests: 10,
  successCount: 10,
  errorCount: 0,
  recordedCount: 0,
  retryErrorCount: 0,
  totalTokens: 1000,
  inputTokens: 800,
  outputTokens: 200,
  cacheReadTokens: 0,
  thinkingTokens: 0,
  pricedCount: 10,
  cacheSavingsUsd: 0,
  currency: "USD",
  fxRate: 1,
  pricingMode: "standard",
  models: [],
  series: [],
  heatmap: [],
};

afterEach(() => {
  cleanup();
});

describe("Round 3 usage error states and stale-seq protection", () => {
  it("renders error card + retry instead of empty state and warns when showing stale data", () => {
    const onRetry = vi.fn();
    const { rerender } = render(
      <UsageOverviewTab
        dashboard={null}
        loading={false}
        error="backend timeout"
        preset="today"
        accountEmail="all"
        modelFilter=""
        privacyMode={false}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onDrillDown={vi.fn()}
        onRetry={onRetry}
      />,
    );
    expect(screen.getByTestId("usage-overview-error").textContent).toContain("backend timeout");
    expect(screen.queryByText(/尚未加载到/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    expect(onRetry).toHaveBeenCalledTimes(1);

    rerender(
      <UsageOverviewTab
        dashboard={DASH}
        loading={false}
        error="switch failed"
        preset="today"
        accountEmail="all"
        modelFilter=""
        privacyMode={false}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onDrillDown={vi.fn()}
        onRetry={onRetry}
      />,
    );
    expect(screen.getByTestId("usage-overview-stale-error").textContent).toContain("当前展示为上次结果");
    expect(screen.getByTestId("usage-kpi-requests")).toBeTruthy();

    cleanup();
    const onRetryEv = vi.fn();
    const { rerender: rerenderEv } = render(
      <UsageEventsTab
        errorsOnly={false}
        page={null}
        items={[]}
        loading={false}
        error="events boom"
        query=""
        accountEmail="all"
        model="all"
        modelGroup=""
        status="all"
        privacyMode={false}
        onChangeQuery={vi.fn()}
        onChangeAccount={vi.fn()}
        onChangeModel={vi.fn()}
        onClearModelGroup={vi.fn()}
        onChangeStatus={vi.fn()}
        onLoadMore={vi.fn()}
        onResetFilters={vi.fn()}
        onRetry={onRetryEv}
      />,
    );
    expect(screen.getByTestId("usage-events-error").textContent).toContain("events boom");
    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    expect(onRetryEv).toHaveBeenCalledTimes(1);

    rerenderEv(
      <UsageEventsTab
        errorsOnly={false}
        page={{
          platform: "nova",
          capabilities: FALLBACK_USAGE_CAPABILITIES,
          updatedAtMs: 2000,
          items: [],
          total: 1,
          hasMore: false,
          offset: 0,
          limit: 50,
          currency: "USD",
          fxRate: 1,
          pricingMode: "standard",
          hasUnattributed: false,
          anomalyCount: 0,
          availableAccounts: [],
          availableModels: [],
        }}
        items={[{ id: "e1", conversationId: "c1", stepIndex: 0, timestampMs: 1000, model: "m1", status: "success", inputTokens: 10, outputTokens: 5, cacheReadTokens: 0 }]}
        loading={false}
        error="events switch fail"
        query=""
        accountEmail="all"
        model="all"
        modelGroup=""
        status="all"
        privacyMode={false}
        onChangeQuery={vi.fn()}
        onChangeAccount={vi.fn()}
        onChangeModel={vi.fn()}
        onClearModelGroup={vi.fn()}
        onChangeStatus={vi.fn()}
        onLoadMore={vi.fn()}
        onResetFilters={vi.fn()}
        onRetry={onRetryEv}
      />,
    );
    expect(screen.getByTestId("usage-events-stale-error").textContent).toContain("当前展示为上次结果");
  });

  it("ignores stale dashboard rejection after newer request succeeds", async () => {
    let rejectFirst: ((e: Error) => void) | undefined;
    let resolveSecond: ((v: UsageDashboardResult) => void) | undefined;
    let callIdx = 0;
    const callSpy = vi.fn(() => {
      callIdx += 1;
      if (callIdx === 1) {
        return new Promise<UsageDashboardResult>((_, reject) => { rejectFirst = reject; });
      }
      return new Promise<UsageDashboardResult>((resolve) => { resolveSecond = resolve; });
    });
    const env = { backend: { call: callSpy, subscribe: vi.fn(() => () => {}) } } as unknown as AppEnvironment;

    const { result } = renderHook(() =>
      useUsageDataState({
        env,
        cleanPlatform: "nova",
        preset: "today",
        accountKey: "all",
        modelFilter: "",
        eventModel: "all",
        eventModelGroup: "",
        eventStatus: "all",
        query: "",
        isSnapshotOnlyMode: false,
      }),
    );

    let p1: Promise<void>;
    let p2: Promise<void>;
    act(() => {
      p1 = result.current.loadDashboard(false);
      p2 = result.current.loadDashboard(false);
    });
    await act(async () => {
      resolveSecond?.(DASH);
      await p2!;
    });
    await act(async () => {
      rejectFirst?.(new Error("stale failure"));
      await p1!;
    });
    expect(result.current.dashError).toBe("");
    expect(result.current.dashboard?.totalRequests).toBe(10);
  });

  it("deduplicates in-flight dashboard request when preset switches to 30d and still bypasses for forceScan", async () => {
    let resolveDash: (() => void) | undefined;
    const loadDashboard = vi.fn<(forceScan?: boolean) => Promise<void>>(
      () => new Promise<void>((resolve) => { resolveDash = resolve; }),
    );
    const env = { backend: { call: vi.fn(), subscribe: vi.fn(() => () => {}) } } as unknown as AppEnvironment;
    const skipPropReloadRef = { current: false };

    const { rerender } = renderHook(
      (props: { preset: "today" | "30d"; propCurrencyInput?: string }) =>
        useUsageDataSync({
          env,
          cleanPlatform: "nova",
          tab: "overview",
          preset: props.preset,
          accountKey: "all",
          modelFilter: "",
          eventModel: "all",
          eventModelGroup: "",
          eventStatus: "all",
          query: "",
          targetVersion: 1,
          propCurrencyInput: props.propCurrencyInput,
          isSnapshotOnlyMode: false,
          isDashTab: true,
          dashboard: DASH,
          skipPropReloadRef,
          loadDashboard,
          loadEvents: vi.fn(async () => {}),
          loadPricing: vi.fn(async () => {}),
        }),
      { initialProps: { preset: "today" as "today" | "30d", propCurrencyInput: undefined as string | undefined } },
    );

    expect(loadDashboard).toHaveBeenCalledTimes(1);
    await act(async () => { resolveDash?.(); });

    // 切换 30d 并在首请求飞行期间触发额外属性更新 -> 仅发起 1 次请求
    rerender({ preset: "30d", propCurrencyInput: undefined });
    rerender({ preset: "30d", propCurrencyInput: "USD" });
    rerender({ preset: "30d", propCurrencyInput: "USD" });
    expect(loadDashboard).toHaveBeenCalledTimes(2);
    await act(async () => { resolveDash?.(); });

    // 显式 forceScan 仍直接调用 loadDashboard(true) 不被拦截
    await act(async () => {
      const p = loadDashboard(true);
      resolveDash?.();
      await p;
    });
    expect(loadDashboard).toHaveBeenCalledTimes(3);
  });

  it("does not reload dashboard on ai.usagePrefsUpdated but still refreshes on real ai.usageUpdated", async () => {
    vi.useFakeTimers();
    try {
      const listeners: Record<string, Array<(payload: unknown) => void>> = {};
      const subscribe = vi.fn((topic: string, fn: (payload: unknown) => void) => {
        listeners[topic] = [...(listeners[topic] ?? []), fn];
        return () => {
          listeners[topic] = (listeners[topic] ?? []).filter((f) => f !== fn);
        };
      });
      const loadDashboard = vi.fn<(forceScan?: boolean) => Promise<void>>(async () => {});
      const env = { backend: { call: vi.fn(), subscribe } } as unknown as AppEnvironment;
      const skipPropReloadRef = { current: false };

      renderHook(
        (props: { preset: "today" | "30d" }) =>
          useUsageDataSync({
            env,
            cleanPlatform: "nova",
            tab: "overview",
            preset: props.preset,
            accountKey: "all",
            modelFilter: "",
            eventModel: "all",
            eventModelGroup: "",
            eventStatus: "all",
            query: "",
            targetVersion: 1,
            isSnapshotOnlyMode: false,
            isDashTab: true,
            dashboard: DASH,
            skipPropReloadRef,
            loadDashboard,
            loadEvents: vi.fn(async () => {}),
            loadPricing: vi.fn(async () => {}),
          }),
        { initialProps: { preset: "30d" as "today" | "30d" } },
      );

      expect(loadDashboard).toHaveBeenCalledTimes(1);

      // 偏好更新事件不应导致副窗二次重拉
      act(() => {
        for (const fn of listeners["ai.usagePrefsUpdated"] ?? []) {
          fn({ platform: "nova", accountKey: "all", preset: "30d" });
        }
        vi.advanceTimersByTime(500);
      });
      expect(loadDashboard).toHaveBeenCalledTimes(1);

      // 底层用量数据真实变化时，ai.usageUpdated 仍应正常触发刷新
      act(() => {
        for (const fn of listeners["ai.usageUpdated"] ?? []) {
          fn({ platform: "nova", updatedAtMs: 2 });
        }
        vi.advanceTimersByTime(300);
      });
      expect(loadDashboard).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });
});
