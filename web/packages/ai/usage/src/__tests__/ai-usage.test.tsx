import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, act } from "@testing-library/react";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { setAppLocale } from "@motehalo/core-i18n";
import {
  PlatformUsageStrip,
  PlatformUsageView,
  PlatformUsageWindowApp,
  UsageEventsTab,
  UsageOverviewTab,
  UsageQuotaPricingTab,
  UsageWeeklyHistoryTab,
  buildPlatformUsageWindowURL,
  usePlatformUsage,
} from "../index";
import { PlatformUsageHeader } from "../components/PlatformUsageHeader";
import { UsageHeatmapCard } from "../components/UsageCharts";

afterEach(() => {
  cleanup();
});

describe("@motehalo/ai-usage", () => {
  it("builds usage window URLs cleanly for arbitrary platforms", () => {
    expect(buildPlatformUsageWindowURL("alpha", "user@alpha.dev", "requests")).toBe(
      "/?view=platform-usage&platform=alpha&account=user%40alpha.dev&tab=requests",
    );
  });

  it("renders credits_ledger and usd_budget usage strips generically", () => {
    const { rerender } = render(
      <PlatformUsageStrip
        platform="alpha"
        accountId="a1"
        summary={{
          accountId: "a1",
          accountKey: "a1",
          email: "a@example.com",
          tier: "PRO",
          windowStatus: "active",
          windowStartMs: 0,
          requestCount: 0,
          successCount: 0,
          errorCount: 0,
          totalTokens: 0,
          inputTokens: 0,
          cacheReadTokens: 0,
          outputTokens: 0,
          costUsd: 0,
          cacheSavingsUsd: 0,
          predictedWeeklyUsd: 0,
          remainingWeeklyUsd: 0,
          predicted5hUsd: 0,
          predictionSource: "official",
          predictionConfidence: "high",
          metricMode: "credits_ledger",
          creditsUsed: 120,
          creditsTotal: 500,
          dailyBurnCredits: 25,
          estDaysLeft: 15,
        }}
      />,
    );
    expect(screen.getByTestId("alpha-usage-strip-a1").textContent).toContain("120 Cr");
    expect(screen.getByTestId("alpha-usage-strip-a1").textContent).toContain("/ 500");

    rerender(
      <PlatformUsageStrip
        platform="beta"
        accountId="b1"
        summary={{
          accountId: "b1",
          accountKey: "b1",
          email: "b@example.com",
          tier: "PRO",
          windowStatus: "active",
          windowStartMs: 0,
          requestCount: 12,
          successCount: 12,
          errorCount: 0,
          totalTokens: 125_000,
          inputTokens: 80_000,
          cacheReadTokens: 30_000,
          outputTokens: 15_000,
          cacheHitPercent: 75,
          costUsd: 4.5,
          cacheSavingsUsd: 1.2,
          predictedWeeklyUsd: 120,
          remainingWeeklyUsd: 115.5,
          predicted5hUsd: 20,
          predictionSource: "official",
          predictionConfidence: "high",
          metricMode: "usd_budget",
        }}
      />,
    );
    expect(screen.getByTestId("beta-usage-strip-b1").textContent).toContain("$4.50");
    expect(screen.getByTestId("beta-usage-strip-b1").textContent).toContain("75.0%");
  });

  it("hides header source badge, expands body width, and supports dragging on empty header zones", async () => {
    const startWindowDrag = vi.fn();
    const onMaximize = vi.fn();
    const call = vi.fn(async () => ({
      platform: "alpha",
      capabilities: {
        platform: "alpha",
        mode: "token_full",
        sourceKind: "local",
        sourceLabel: "Local DB (.db)",
        hasCacheMetrics: true,
        hasLatencyMetrics: true,
        hasErrorEvents: true,
        hasBucketPrediction: true,
        hasPricingTable: true,
        hasSmartRefresh: false,
        canManualSync: true,
        dataSourceHint: "",
      },
      updatedAtMs: 1796518500000,
      preset: "weeklyQuota",
      rangeStartMs: 1796000000000,
      rangeEndMs: 1796518500000,
      rangeStatus: "active",
      selectedAccount: "all",
      availableAccounts: [],
      hasUnattributed: false,
      totalRequests: 12,
      successCount: 12,
      errorCount: 0,
      recordedCount: 0,
      retryErrorCount: 0,
      totalTokens: 1000,
      inputTokens: 800,
      cacheReadTokens: 0,
      outputTokens: 200,
      thinkingTokens: 0,
      pricedCount: 12,
      cacheSavingsUsd: 0,
      currency: "USD",
      fxRate: 1,
      pricingMode: "standard",
      series: [],
      heatmap: [],
      models: [],
    }));
    const env = {
      backend: {
        call,
        subscribe: vi.fn(() => () => {}),
        close: vi.fn(),
        startWindowDrag,
      },
    } as unknown as AppEnvironment;

    render(
      <PlatformUsageView
        platform="alpha"
        env={env}
        standaloneWindow
        onClose={vi.fn()}
        onMaximize={onMaximize}
      />,
    );

    await waitFor(() => {
      expect(call).toHaveBeenCalled();
    });

    const header = screen.getByTestId("platform-usage-header");
    expect(header.textContent).not.toContain("Local DB (.db)");
    expect(screen.getByTestId("platform-usage-content-wrap").className).toContain("max-w-[1280px]");

    fireEvent.mouseDown(screen.getByTestId("platform-usage-header-left-spacer"), { button: 0 });
    fireEvent.mouseDown(screen.getByTestId("platform-usage-header-right-spacer"), { button: 0 });
    expect(startWindowDrag).toHaveBeenCalledTimes(2);

    fireEvent.mouseDown(screen.getByTestId("platform-usage-tab-overview"), { button: 0 });
    fireEvent.mouseDown(screen.getByTestId("platform-usage-toggle-currency"), { button: 0 });
    expect(startWindowDrag).toHaveBeenCalledTimes(2);

    fireEvent.doubleClick(screen.getByTestId("platform-usage-header-right-spacer"), { button: 0 });
    expect(onMaximize).toHaveBeenCalledTimes(1);
  });

  it("renders per-account custom range prefix and weekly remote gap estimate on PlatformUsageStrip", () => {
    const baseSummary = {
      accountId: "u1",
      accountKey: "u1@example.com",
      email: "u1@example.com",
      tier: "PRO",
      windowStatus: "custom_range",
      windowStartMs: 1796400000000,
      windowEndMs: 1796486400000,
      activePreset: "24h",
      activeRangeLabel: "24h",
      requestCount: 6,
      successCount: 6,
      errorCount: 0,
      totalTokens: 50_000,
      inputTokens: 30_000,
      cacheReadTokens: 15_000,
      outputTokens: 5_000,
      costUsd: 12.5,
      observedCostUsd: 12.5,
      cacheSavingsUsd: 0.8,
      predictedWeeklyUsd: 120,
      remainingWeeklyUsd: 100,
      predicted5hUsd: 30,
      predictionSource: "tier_pool",
      predictionConfidence: "medium",
      metricMode: "usd_budget",
      periodLabel: "周额",
    };
    const { rerender } = render(
      <PlatformUsageStrip platform="alpha" accountId="u1" summary={baseSummary} />,
    );
    const stripText = screen.getByTestId("alpha-usage-strip-u1").textContent ?? "";
    expect(stripText).toContain("24h $12.50");
    expect(stripText).toContain("周额 ~$120");

    rerender(
      <PlatformUsageStrip
        platform="alpha"
        accountId="u1"
        summary={{
          ...baseSummary,
          windowStatus: "active",
          activePreset: "weeklyQuota",
          activeRangeLabel: "本轮",
          costUsd: 24,
          observedCostUsd: 24,
          estimatedGapCostUsd: 300,
          estimatedTotalCostUsd: 324,
          hasRemoteGap: true,
          gapRatioPct: 92.6,
          predictedWeeklyUsd: 600,
          remainingWeeklyUsd: 276,
          budgetScopeLabel: "Alpha 周额",
          calibrationNote: "3 段实测 · Δ$28.01 / Δ5.9%",
        }}
      />,
    );
    const stripEl = screen.getByTestId("alpha-usage-strip-u1");
    const gapText = stripEl.textContent ?? "";
    expect(gapText).toContain("$324.00");
    expect(gapText).not.toContain("≈$324.00");
    expect(gapText).toContain("/ ~$600.00");

    // 实测校准与双窗比例推导均显示 ≈ 前缀
    rerender(
      <PlatformUsageStrip
        platform="alpha"
        accountId="u1"
        summary={{
          ...baseSummary,
          windowStatus: "active",
          activePreset: "weeklyQuota",
          activeRangeLabel: "本轮",
          costUsd: 48,
          observedCostUsd: 48,
          predictedWeeklyUsd: 481,
          remainingWeeklyUsd: 433,
          predictionSource: "calibrated",
          predictionConfidence: "high",
          budgetScopeLabel: "Alpha 周额",
          calibrationNote: "3 段实测 · Δ$28.01 / Δ5.9%",
        }}
      />,
    );
    expect(screen.getByTestId("alpha-usage-strip-u1").textContent ?? "").toContain("≈$481");
  });

  it("persists per-account preset/tab independently and keeps top tab when switching dropdown account", async () => {
    window.localStorage?.clear?.();
    const prefsStore = new Map<string, Record<string, unknown>>([
      [
        "alpha:b@example.com",
        {
          platform: "alpha",
          accountKey: "b@example.com",
          preset: "30d",
          activeTab: "quota",
          heatmapMetric: "cost",
          updatedAt: 100,
        },
      ],
    ]);
    const traceStore = new Map<string, string>();
    const call = vi.fn(async (method: string, params: Record<string, unknown>) => {
      if (method === "ai.getAccountUsagePref") {
        const k = `${params.platform}:${params.accountKey}`;
        return (
          prefsStore.get(k) ?? {
            platform: params.platform,
            accountKey: params.accountKey,
            preset: "weeklyQuota",
            activeTab: "overview",
            heatmapMetric: "tokens",
            updatedAt: 0,
          }
        );
      }
      if (method === "ai.setAccountUsagePref") {
        const k = `${params.platform}:${params.accountKey}`;
        const next = { ...(prefsStore.get(k) ?? {}), ...params, updatedAt: Date.now() };
        prefsStore.set(k, next);
        return next;
      }
      if (method === "ai.getUsageEvents") {
        return {
          platform: "alpha",
          capabilities: {
            platform: "alpha",
            mode: "token_full",
            sourceKind: "local",
            sourceLabel: "DB",
            hasCacheMetrics: true,
            hasLatencyMetrics: false,
            hasErrorEvents: true,
            hasBucketPrediction: true,
            hasPricingTable: true,
            hasSmartRefresh: false,
            canManualSync: true,
            dataSourceHint: "",
          },
          updatedAtMs: 1,
          total: 0,
          offset: 0,
          limit: 50,
          hasMore: false,
          currency: "USD",
          fxRate: 1,
          pricingMode: "standard",
          availableAccounts: ["a@example.com", "b@example.com"],
          availableModels: [],
          hasUnattributed: false,
          anomalyCount: 0,
          items: [],
        };
      }
      return {
        platform: "alpha",
        capabilities: {
          platform: "alpha",
          mode: "token_full",
          sourceKind: "local",
          sourceLabel: "DB",
          hasCacheMetrics: true,
          hasLatencyMetrics: false,
          hasErrorEvents: true,
          hasBucketPrediction: true,
          hasPricingTable: true,
          hasSmartRefresh: false,
          canManualSync: true,
          dataSourceHint: "",
        },
        updatedAtMs: 1,
        preset: String(params.preset ?? "weeklyQuota"),
        rangeStartMs: 1,
        rangeEndMs: 2,
        rangeStatus: "active",
        selectedAccount: String(params.accountKey ?? "all"),
        availableAccounts: ["a@example.com", "b@example.com"],
        hasUnattributed: false,
        totalRequests: 0,
        successCount: 0,
        errorCount: 0,
        recordedCount: 0,
        retryErrorCount: 0,
        totalTokens: 0,
        inputTokens: 0,
        cacheReadTokens: 0,
        outputTokens: 0,
        thinkingTokens: 0,
        pricedCount: 0,
        cacheSavingsUsd: 0,
        currency: "USD",
        fxRate: 1,
        pricingMode: "standard",
        series: [],
        heatmap: [],
        models: [],
      };
    });
    const env = {
      backend: { call, subscribe: vi.fn(() => () => {}), close: vi.fn() },
      traceManager: {
        get: (k: string) => traceStore.get(k) ?? "",
        set: (k: string, v: string) => {
          traceStore.set(k, v);
        },
      },
    } as unknown as AppEnvironment;

    const { unmount } = render(
      <PlatformUsageView
        platform="alpha"
        env={env}
        initialAccountKey="a@example.com"
        onClose={vi.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId("usage-preset-select")).toBeTruthy();
    });

    // 切换账号 A 的时间范围为 24h，并切换 Tab 至请求事件
    fireEvent.click(screen.getByTestId("usage-preset-select"));
    fireEvent.click(screen.getByText("近 24 小时"));
    fireEvent.click(screen.getByTestId("platform-usage-tab-requests"));

    await waitFor(() => {
      expect(call).toHaveBeenCalledWith(
        "ai.setAccountUsagePref",
        expect.objectContaining({ platform: "alpha", accountKey: "a@example.com", preset: "24h" }),
      );
      expect(call).toHaveBeenCalledWith(
        "ai.setAccountUsagePref",
        expect.objectContaining({ platform: "alpha", accountKey: "a@example.com", activeTab: "requests" }),
      );
    });

    // 关闭并重新以账号 A 打开（不传 initialTab），应自动还原上次停留的 requests Tab
    unmount();
    render(
      <PlatformUsageView
        platform="alpha"
        env={env}
        initialAccountKey="a@example.com"
        onClose={vi.fn()}
      />,
    );
    await waitFor(() => {
      expect(screen.getByTestId("platform-usage-tab-requests").getAttribute("aria-selected")).toBe("true");
    });

    // 切回概览并验证账号 A 仍保持 24h，再在窗内下拉切换至账号 B，确认 B 还原为独立配置 30d 且顶栏保持在概览
    fireEvent.click(screen.getByTestId("platform-usage-tab-overview"));
    await waitFor(() => {
      expect(screen.getByTestId("usage-preset-select").textContent).toContain("近 24 小时");
    });
    fireEvent.click(screen.getByTestId("usage-account-select"));
    fireEvent.click(screen.getByText("b@example.com"));
    await waitFor(() => {
      expect(screen.getByTestId("usage-preset-select").textContent).toContain("近 30 天");
      expect(screen.getByTestId("platform-usage-tab-overview").getAttribute("aria-selected")).toBe("true");
    });
  });

  it("loads lightweight ai.getGlobalSettings instead of ai.getOverview on standalone window mount", async () => {
    window.history.replaceState({}, "", "/?view=platform-usage&platform=alpha");
    const call = vi.fn(async (method: string) => {
      if (method === "ai.getGlobalSettings") {
        return { displayCurrency: "CNY", pricingMode: "standard", privacyMode: false };
      }
      if (method === "ai.getAccountUsagePref") {
        return { platform: "alpha", accountKey: "all", preset: "weeklyQuota", activeTab: "overview", heatmapMetric: "tokens", updatedAt: 1 };
      }
      if (method === "ai.getUsageDashboard") {
        return {
          platform: "alpha",
          capabilities: {
            platform: "alpha", mode: "token_full", sourceKind: "local", sourceLabel: "DB",
            hasCacheMetrics: true, hasLatencyMetrics: false, hasErrorEvents: true, hasBucketPrediction: true,
            hasPricingTable: true, hasSmartRefresh: false, canManualSync: true, dataSourceHint: "",
          },
          updatedAtMs: 1, preset: "weeklyQuota", rangeStartMs: 1, rangeEndMs: 2, rangeStatus: "active",
          selectedAccount: "all", availableAccounts: [], hasUnattributed: false,
          totalRequests: 1, successCount: 1, errorCount: 0, recordedCount: 0, retryErrorCount: 0,
          totalTokens: 100, inputTokens: 80, cacheReadTokens: 0, outputTokens: 20, thinkingTokens: 0,
          pricedCount: 1, cacheSavingsUsd: 0, currency: "CNY", fxRate: 7.2, pricingMode: "standard",
          series: [], heatmap: [], models: [],
        };
      }
      return {};
    });
    const env = {
      backend: { call, subscribe: vi.fn(() => () => {}), close: vi.fn() },
    } as unknown as AppEnvironment;

    render(
      <AppEnvironmentProvider value={env}>
        <PlatformUsageWindowApp />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(call).toHaveBeenCalledWith("ai.getGlobalSettings", {});
      expect(call).toHaveBeenCalledWith("ai.getUsageDashboard", expect.objectContaining({ platform: "alpha" }));
    });
    const calledMethods = call.mock.calls.map((c) => c[0]);
    expect(calledMethods).not.toContain("ai.getOverview");
    expect(calledMethods.filter((m) => m === "ai.getUsageDashboard").length).toBe(1);
  });

  it("toggles per-platform currency via ai.updatePlatformQuotaStrategy without touching global settings", async () => {
    window.history.replaceState({}, "", "/?view=platform-usage&platform=alpha");
    let currentCurrency = "USD";
    const call = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.getGlobalSettings") {
        return { displayCurrency: "USD", pricingMode: "standard", privacyMode: false, platformStrategies: {} };
      }
      if (method === "ai.updatePlatformQuotaStrategy") {
        currentCurrency = String(params?.displayCurrency || "USD");
        return {
          displayCurrency: "USD",
          pricingMode: "standard",
          privacyMode: false,
          platformStrategies: {
            alpha: { pricingMode: "standard", displayCurrency: currentCurrency },
          },
        };
      }
      if (method === "ai.getAccountUsagePref") {
        return { platform: "alpha", accountKey: "all", preset: "weeklyQuota", activeTab: "overview", heatmapMetric: "tokens", updatedAt: 1 };
      }
      if (method === "ai.getUsageDashboard") {
        return {
          platform: "alpha",
          capabilities: {
            platform: "alpha", mode: "token_full", sourceKind: "local", sourceLabel: "DB",
            hasCacheMetrics: true, hasLatencyMetrics: false, hasErrorEvents: true, hasBucketPrediction: true,
            hasPricingTable: true, hasSmartRefresh: false, canManualSync: true, dataSourceHint: "",
          },
          updatedAtMs: 1, preset: "weeklyQuota", rangeStartMs: 1, rangeEndMs: 2, rangeStatus: "active",
          selectedAccount: "all", availableAccounts: [], hasUnattributed: false,
          totalRequests: 1, successCount: 1, errorCount: 0, recordedCount: 0, retryErrorCount: 0,
          totalTokens: 100, inputTokens: 80, cacheReadTokens: 0, outputTokens: 20, thinkingTokens: 0,
          pricedCount: 1, cacheSavingsUsd: 0, currency: currentCurrency, fxRate: currentCurrency === "CNY" ? 7.2 : 1,
          pricingMode: "standard", series: [], heatmap: [], models: [],
        };
      }
      return {};
    });
    const env = {
      backend: { call, subscribe: vi.fn(() => () => {}), close: vi.fn() },
    } as unknown as AppEnvironment;

    render(
      <AppEnvironmentProvider value={env}>
        <PlatformUsageWindowApp />
      </AppEnvironmentProvider>,
    );

    const toggleBtn = await screen.findByTestId("platform-usage-toggle-currency");
    await waitFor(() => expect(toggleBtn.textContent).toBe("USD $"));
    fireEvent.click(toggleBtn);
    await waitFor(() => {
      expect(call).toHaveBeenCalledWith("ai.updatePlatformQuotaStrategy", {
        platform: "alpha",
        displayCurrency: "CNY",
      });
      expect(toggleBtn.textContent).toBe("CNY ¥");
    });
    expect(call.mock.calls.map((c) => c[0])).not.toContain("ai.updateGlobalSettings");
  });

  it("renders weekly history trend chart, official shift alerts, and per-cycle table", () => {
    const now = Date.now();
    const weekMs = 7 * 24 * 3600 * 1000;
    const onChangeAccount = vi.fn();
    render(
      <UsageWeeklyHistoryTab
        entries={[
          {
            id: "h2",
            platform: "alpha",
            accountKey: "alice@example.com",
            bucketKey: "7d",
            label: "7 天窗口",
            tier: "TEAM",
            pricingMode: "standard",
            cycleStartMs: now - weekMs,
            resetTimeMs: now,
            impliedBudgetUsd: 100,
            finalBudgetUsd: 108,
            baselineBeforeUsd: 200,
            shiftKind: "shrink",
            shiftPct: -50,
            cleanCostUsd: 25,
            cleanDeltaFraction: 0.25,
            cleanRequests: 25,
            cleanSegments: 4,
            observedLocalUsd: 15,
            syncedOtherUsd: 10,
            estimatedGapUsd: 0,
            confidence: "high",
            updatedAt: now,
          },
          {
            id: "h1",
            platform: "alpha",
            accountKey: "alice@example.com",
            bucketKey: "7d",
            label: "7 天窗口",
            tier: "TEAM",
            pricingMode: "standard",
            cycleStartMs: now - 2 * weekMs,
            resetTimeMs: now - weekMs,
            impliedBudgetUsd: 200,
            finalBudgetUsd: 200,
            cleanCostUsd: 80,
            cleanDeltaFraction: 0.4,
            cleanRequests: 30,
            cleanSegments: 6,
            observedLocalUsd: 80,
            confidence: "high",
            updatedAt: now - weekMs,
          },
        ]}
        officialShifts={[
          {
            id: "shift|h2",
            platform: "alpha",
            accountKey: "alice@example.com",
            bucketKey: "7d",
            tier: "TEAM",
            pricingMode: "standard",
            cycleStartMs: now - weekMs,
            resetTimeMs: now,
            detectedAtMs: now,
            kind: "shrink",
            baselineBeforeUsd: 200,
            newBudgetUsd: 100,
            shiftPct: -50,
            cleanDeltaFraction: 0.25,
            cleanRequests: 25,
            evidence: "同套餐实测疑似缩水（纯净覆盖 25.0% · 25 次请求）",
          },
        ]}
        availableAccounts={["alice@example.com"]}
        accountEmail="alice@example.com"
        currency="USD"
        fxRate={1}
        privacyMode={false}
        onChangeAccount={onChangeAccount}
      />,
    );

    expect(screen.getByTestId("usage-weekly-history-tab")).toBeTruthy();
    expect(screen.getByTestId("weekly-history-trend-chart")).toBeTruthy();
    expect(screen.getByTestId("weekly-history-shifts").textContent).toContain("疑似官方缩水");
    expect(screen.getByTestId("official-shift-item-shrink").textContent).toContain("-50.0%");
    expect(screen.getByTestId("weekly-history-table").textContent).toContain("缩水 -50.0%");
  });

  it("renders three-part spend breakdown and two-step calibration reset in quota tab", () => {
    const onReset = vi.fn();
    render(
      <UsageQuotaPricingTab
        buckets={[
          {
            bucketKey: "7d",
            poolKey: "main",
            period: "weekly",
            label: "7 天窗口",
            remainingFraction: 0.45,
            cycleStartMs: Date.now() - 3600_000,
            resetTimeMs: Date.now() + 86400_000,
            predictedTotalUsd: 200,
            remainingUsd: 90,
            observedCostUsd: 30,
            syncedOtherCostUsd: 50,
            syncedDeviceCount: 1,
            estimatedGapCostUsd: 30,
            estimatedTotalCostUsd: 110,
            observedTokens: 500_000,
            observedRequests: 12,
            cleanDeltaFraction: 0.15,
            cleanSegmentCount: 3,
            cleanObservedCostUsd: 30,
            cleanRequests: 12,
            totalCleanDeltaFraction: 1.4,
            calibratedCycleCount: 3,
            confidence: "high",
            source: "calibrated",
            hasRemoteGap: true,
          },
        ]}
        smartRefresh={null}
        pricing={null}
        refreshingPricing={false}
        currency="USD"
        fxRate={1}
        pricingMode="standard"
        privacyMode={false}
        canResetCalibration
        onResetCalibration={onReset}
        onRefreshPricing={vi.fn()}
        onChangePricingMode={vi.fn()}
      />,
    );

    const gapBar = screen.getByTestId("usage-estimate-gap-7d").textContent ?? "";
    expect(gapBar).toContain("本机实测 $30.00");
    expect(gapBar).toContain("他机同步 $50.00 (1台)");
    expect(gapBar).toContain("断档弥补 $30.00");

    const resetBtn = screen.getByTestId("usage-reset-calibration-btn");
    fireEvent.click(resetBtn);
    expect(onReset).not.toHaveBeenCalled();
    expect(resetBtn.textContent).toContain("确认重置记忆");
    fireEvent.click(resetBtn);
    expect(onReset).toHaveBeenCalledTimes(1);
  });

  it("switches to weekly_history tab in PlatformUsageView and persists activeTab", async () => {
    window.localStorage?.clear?.();
    const call = vi.fn(async (method: string, params: Record<string, unknown>) => {
      if (method === "ai.getAccountUsagePref") {
        return {
          platform: "alpha",
          accountKey: String(params.accountKey ?? "all"),
          preset: "weeklyQuota",
          activeTab: "overview",
          heatmapMetric: "tokens",
          updatedAt: 1,
        };
      }
      if (method === "ai.setAccountUsagePref") {
        return { ...params, preset: "weeklyQuota", heatmapMetric: "tokens", updatedAt: Date.now() };
      }
      if (method === "ai.getUsageDashboard") {
        return {
          platform: "alpha",
          capabilities: {
            platform: "alpha",
            mode: "token_full",
            sourceKind: "local",
            sourceLabel: "DB",
            hasCacheMetrics: true,
            hasLatencyMetrics: false,
            hasErrorEvents: true,
            hasBucketPrediction: true,
            hasPricingTable: true,
            hasSmartRefresh: false,
            canManualSync: true,
            dataSourceHint: "",
          },
          updatedAtMs: 1,
          preset: "weeklyQuota",
          rangeStartMs: 1,
          rangeEndMs: 2,
          rangeStatus: "active",
          selectedAccount: "alice@example.com",
          availableAccounts: ["alice@example.com"],
          hasUnattributed: false,
          totalRequests: 5,
          successCount: 5,
          errorCount: 0,
          recordedCount: 0,
          retryErrorCount: 0,
          totalTokens: 1000,
          inputTokens: 800,
          cacheReadTokens: 0,
          outputTokens: 200,
          thinkingTokens: 0,
          pricedCount: 5,
          cacheSavingsUsd: 0,
          currency: "USD",
          fxRate: 1,
          pricingMode: "standard",
          series: [],
          heatmap: [],
          models: [],
          weeklyHistory: [],
          officialShifts: [],
        };
      }
      return {};
    });
    const env = {
      backend: { call, subscribe: vi.fn(() => () => {}), close: vi.fn() },
    } as unknown as AppEnvironment;

    render(
      <PlatformUsageView platform="alpha" env={env} initialAccountKey="alice@example.com" onClose={vi.fn()} />,
    );
    await waitFor(() => {
      expect(screen.getByTestId("platform-usage-tab-weekly_history")).toBeTruthy();
    });
    fireEvent.click(screen.getByTestId("platform-usage-tab-weekly_history"));
    await waitFor(() => {
      expect(screen.getByTestId("usage-weekly-history-tab")).toBeTruthy();
      expect(call).toHaveBeenCalledWith(
        "ai.setAccountUsagePref",
        expect.objectContaining({ platform: "alpha", accountKey: "alice@example.com", activeTab: "weekly_history" }),
      );
    });
  });

  it("renders credit burn & per-100-credits conversion in overview, quota ledger, and weekly history while keeping non-credit platforms untouched", () => {
    const baseDashboard = {
      platform: "alpha",
      capabilities: {
        platform: "alpha",
        mode: "token_full",
        sourceKind: "local",
        sourceLabel: "Local JSONL",
        hasCacheMetrics: true,
        hasLatencyMetrics: true,
        hasErrorEvents: true,
        hasBucketPrediction: true,
        hasPricingTable: true,
        hasSmartRefresh: false,
        canManualSync: true,
        dataSourceHint: "",
      },
      updatedAtMs: 1796518500000,
      preset: "weeklyQuota",
      rangeStartMs: 1796000000000,
      rangeEndMs: 1796518500000,
      rangeStatus: "active",
      selectedAccount: "alice",
      availableAccounts: ["alice"],
      hasUnattributed: false,
      totalRequests: 524,
      successCount: 524,
      errorCount: 0,
      recordedCount: 0,
      retryErrorCount: 0,
      totalTokens: 122_000_000,
      inputTokens: 1_000_000,
      cacheReadTokens: 120_000_000,
      outputTokens: 1_000_000,
      thinkingTokens: 0,
      cacheHitPercent: 99.2,
      costUsd: 4.06,
      observedCostUsd: 4.06,
      pricedCount: 524,
      avgCostUsd: 0.0078,
      cacheSavingsUsd: 27.15,
      currency: "USD",
      fxRate: 1,
      pricingMode: "standard",
      series: [],
      heatmap: [],
      models: [],
    };

    // 1. 无积分平台：不渲染任何积分行
    const { rerender } = render(
      <UsageOverviewTab
        dashboard={baseDashboard}
        loading={false}
        preset="weeklyQuota"
        accountEmail="alice"
        modelFilter=""
        privacyMode={false}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onDrillDown={vi.fn()}
      />,
    );
    expect(screen.queryByTestId("usage-kpi-credits-line")).toBeNull();

    // 2. 积分平台（本周期）：在参考费用卡内显示已耗/总积分与 100 积分折算价（支持币种切换）
    rerender(
      <UsageOverviewTab
        dashboard={{
          ...baseDashboard,
          creditsUsed: 352.3,
          creditsTotal: 3500,
          usdPer100Credits: 1.1524,
          creditRateSource: "calibrated",
          currency: "CNY",
          fxRate: 6.7,
        }}
        loading={false}
        preset="weeklyQuota"
        accountEmail="alice"
        modelFilter=""
        privacyMode={false}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onDrillDown={vi.fn()}
      />,
    );
    const creditLine = screen.getByTestId("usage-kpi-credits-line").textContent ?? "";
    expect(creditLine).toContain("已耗 352.3 / 3,500 积分");
    expect(creditLine).toContain("100 积分 ≈ ¥7.72");

    // 3. 积分平台（非周期筛选今日）：展示真实流水扣减量
    rerender(
      <UsageOverviewTab
        dashboard={{
          ...baseDashboard,
          preset: "today",
          creditsUsed: 352.3,
          creditsTotal: 3500,
          rangeCreditsUsed: 60,
          usdPer100Credits: 1.1524,
        }}
        loading={false}
        preset="today"
        accountEmail="alice"
        modelFilter=""
        privacyMode={false}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onDrillDown={vi.fn()}
      />,
    );
    expect(screen.getByTestId("usage-kpi-credits-line").textContent).toContain("本期实扣 60 积分");

    // 4. 额度与价格页：单桶右侧渲染积分消耗与扣减流水卡，且桶内展示积分进度与单价
    cleanup();
    render(
      <UsageQuotaPricingTab
        buckets={[
          {
            bucketKey: "alpha:cycle",
            poolKey: "alpha",
            period: "monthly",
            label: "积分包折算",
            remainingFraction: 0.899,
            cycleStartMs: Date.now() - 3600_000,
            resetTimeMs: Date.now() + 86400_000,
            predictedTotalUsd: 40.3,
            remainingUsd: 36.2,
            observedCostUsd: 4.06,
            observedTokens: 122_000_000,
            observedRequests: 524,
            cleanDeltaFraction: 0.101,
            cleanDeltaCredits: 352.3,
            cleanSegmentCount: 1,
            cleanObservedCostUsd: 4.06,
            cleanRequests: 524,
            creditsUsed: 352.3,
            creditsTotal: 3500,
            usdPer100Credits: 1.15,
            creditRateSource: "calibrated",
            confidence: "medium",
            source: "calibrated",
          },
        ]}
        smartRefresh={null}
        pricing={null}
        refreshingPricing={false}
        currency="USD"
        fxRate={1}
        pricingMode="standard"
        privacyMode={false}
        creditsUsed={352.3}
        creditsTotal={3500}
        usdPer100Credits={1.15}
        dailyBurnCredits={60}
        estDaysLeft={52}
        creditsLedger={[
          {
            id: "l1",
            accountId: "a1",
            accountKey: "alice",
            accountLabel: "Alice",
            timestampMs: Date.now() - 60_000,
            creditsUsed: 352.3,
            deltaCredits: 45.5,
            creditsTotal: 3500,
            remainingPercent: 90,
          },
        ]}
        onRefreshPricing={vi.fn()}
        onChangePricingMode={vi.fn()}
      />,
    );
    expect(screen.getByTestId("usage-bucket-credits-bar").textContent).toContain("100 积分 ≈ $1.15");
    expect(screen.getByTestId("usage-credits-ledger-card").textContent).toContain("-45.5 积分");
    expect(screen.getByTestId("usage-credits-ledger-card").textContent).toContain("60/天");

    // 5. 周额走势页：带积分单价历史时展示每 100 积分折算价与实耗积分列
    cleanup();
    render(
      <UsageWeeklyHistoryTab
        entries={[
          {
            id: "c1",
            platform: "alpha",
            accountKey: "alice",
            bucketKey: "alpha:cycle",
            label: "积分包折算",
            tier: "FREE",
            pricingMode: "standard",
            cycleStartMs: Date.now() - 86400_000 * 14,
            resetTimeMs: Date.now(),
            impliedBudgetUsd: 40.3,
            finalBudgetUsd: 40.3,
            cleanCostUsd: 4.06,
            cleanDeltaFraction: 0.101,
            cleanDeltaCredits: 352.3,
            creditsUsed: 352.3,
            creditsTotal: 3500,
            usdPer100Credits: 1.15,
            cleanRequests: 524,
            cleanSegments: 1,
            observedLocalUsd: 4.06,
            confidence: "medium",
            updatedAt: Date.now(),
          },
        ]}
        officialShifts={[]}
        availableAccounts={["alice"]}
        accountEmail="alice"
        currency="USD"
        fxRate={1}
        privacyMode={false}
        onChangeAccount={vi.fn()}
      />,
    );
    expect(screen.getByTestId("weekly-history-latest-budget").textContent).toContain("≈$1.15");
    expect(screen.getByTestId("weekly-history-table").textContent).toContain("100 积分折算价");
    expect(screen.getByTestId("weekly-history-table").textContent).toContain("352.3");
  });

  it("isolates currencyByPlatform in usePlatformUsage and immediately refreshes on ai.usageUpdated", async () => {
    const listeners: Record<string, Array<(payload: unknown) => void>> = {};
    const currencies: Record<string, { currency: string; fxRate: number }> = {
      overseas: { currency: "USD", fxRate: 1 },
      domestic: { currency: "CNY", fxRate: 6.7 },
    };
    const call = vi.fn(async (method: string, params?: { platform?: string }) => {
      if (method === "ai.getUsageSummaries") {
        const p = params?.platform ?? "";
        const meta = currencies[p] ?? { currency: "USD", fxRate: 1 };
        return {
          platform: p,
          updatedAtMs: Date.now(),
          currency: meta.currency,
          fxRate: meta.fxRate,
          pricingMode: "standard",
          summaries: {},
        };
      }
      return {};
    });
    const env = {
      backend: {
        call,
        subscribe: vi.fn((topic: string, fn: (payload: unknown) => void) => {
          (listeners[topic] ??= []).push(fn);
          return () => {
            listeners[topic] = (listeners[topic] ?? []).filter((f) => f !== fn);
          };
        }),
        close: vi.fn(),
      },
    } as unknown as AppEnvironment;

    const Probe = () => {
      const u = usePlatformUsage(env, ["overseas", "domestic"]);
      return (
        <div>
          <span data-testid="probe-overseas">{`${u.currencyByPlatform.overseas ?? ""}:${u.fxRateByPlatform.overseas ?? ""}`}</span>
          <span data-testid="probe-domestic">{`${u.currencyByPlatform.domestic ?? ""}:${u.fxRateByPlatform.domestic ?? ""}`}</span>
        </div>
      );
    };

    render(
      <AppEnvironmentProvider value={env}>
        <Probe />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("probe-overseas").textContent).toBe("USD:1");
      expect(screen.getByTestId("probe-domestic").textContent).toBe("CNY:6.7");
    });

    currencies.overseas = { currency: "CNY", fxRate: 7.2 };
    act(() => {
      for (const fn of listeners["ai.usageUpdated"] ?? []) {
        fn({ platform: "overseas", updatedAtMs: Date.now() });
      }
    });

    await waitFor(() => {
      expect(screen.getByTestId("probe-overseas").textContent).toBe("CNY:7.2");
      expect(screen.getByTestId("probe-domestic").textContent).toBe("CNY:6.7");
    });
  });

  it("adapts speed and latency columns by capability and displays whole-step duration fallback cleanly", () => {
    const baseEvent = {
      id: "ev-1",
      conversationId: "c1",
      stepIndex: 1,
      timestampMs: 1797328800000,
      model: "model-x",
      inputTokens: 1000,
      cacheReadTokens: 9000,
      outputTokens: 250,
      thinkingTokens: 0,
      responseTokens: 250,
      cacheHitPercent: 90,
      costUsd: 0.02,
      status: "success" as const,
    };

    // 1. Platform without latency metrics and no event latency -> hides "速度 / 延迟" column
    const { rerender } = render(
      <UsageEventsTab
        errorsOnly={false}
        page={null}
        items={[baseEvent]}
        loading={false}
        query=""
        accountEmail="all"
        model=""
        modelGroup=""
        status="all"
        privacyMode={false}
        hasLatencyMetrics={false}
        onChangeQuery={vi.fn()}
        onChangeAccount={vi.fn()}
        onChangeModel={vi.fn()}
        onClearModelGroup={vi.fn()}
        onChangeStatus={vi.fn()}
        onLoadMore={vi.fn()}
        onResetFilters={vi.fn()}
      />,
    );
    expect(screen.queryByText("速度 / 延迟")).toBeNull();

    // 2. Whole-step estimated event (durationMs without ttftMs) -> shows tok/s and "总 5.0s"
    rerender(
      <UsageEventsTab
        errorsOnly={false}
        page={null}
        items={[{ ...baseEvent, durationMs: 5000, tps: 50.0, wholeTps: 50.0, tpsMode: "whole" }]}
        loading={false}
        query=""
        accountEmail="all"
        model=""
        modelGroup=""
        status="all"
        privacyMode={false}
        hasLatencyMetrics={true}
        onChangeQuery={vi.fn()}
        onChangeAccount={vi.fn()}
        onChangeModel={vi.fn()}
        onClearModelGroup={vi.fn()}
        onChangeStatus={vi.fn()}
        onLoadMore={vi.fn()}
        onResetFilters={vi.fn()}
      />,
    );
    expect(screen.getByText("速度 / 延迟")).toBeTruthy();
    expect(screen.getByText("50.0 tok/s")).toBeTruthy();
    expect(screen.getByText("总 5.0s")).toBeTruthy();

    // 3. Overview model detail table: hides latency columns when unsupported, hides empty TTFT when only whole-step TPS exists
    const makeDash = (hasLatency: boolean, models: Array<{ id: string; avgTtftMs?: number; avgTps?: number; peakTps?: number }>) => ({
      platform: "alpha",
      capabilities: {
        platform: "alpha",
        mode: "token_full",
        sourceKind: "local",
        sourceLabel: "Local",
        hasCacheMetrics: true,
        hasLatencyMetrics: hasLatency,
        hasErrorEvents: true,
        hasBucketPrediction: true,
        hasPricingTable: true,
        hasSmartRefresh: false,
        canManualSync: true,
        dataSourceHint: "",
      },
      updatedAtMs: 1797328800000,
      preset: "weeklyQuota",
      rangeStartMs: 1797000000000,
      rangeEndMs: 1797328800000,
      rangeStatus: "active",
      selectedAccount: "all",
      availableAccounts: [],
      hasUnattributed: false,
      totalRequests: 10,
      successCount: 10,
      errorCount: 0,
      recordedCount: 0,
      retryErrorCount: 0,
      totalTokens: 10000,
      inputTokens: 1000,
      cacheReadTokens: 8000,
      outputTokens: 1000,
      thinkingTokens: 0,
      cacheHitPercent: 88.9,
      costUsd: 0.2,
      pricedCount: 10,
      cacheSavingsUsd: 0.1,
      currency: "USD",
      fxRate: 1,
      pricingMode: "standard",
      series: [],
      heatmap: [],
      models: models.map((m) => ({
        id: m.id,
        requests: 10,
        success: 10,
        errors: 0,
        recorded: 0,
        tokens: 10000,
        inputTokens: 1000,
        cacheReadTokens: 8000,
        outputTokens: 1000,
        cacheHitPercent: 88.9,
        costUsd: 0.2,
        priced: 10,
        retryErrorCount: 0,
        thinkingTokens: 0,
        healthBuckets: [],
        avgTtftMs: m.avgTtftMs,
        avgTps: m.avgTps,
        peakTps: m.peakTps,
      })),
    });

    const ov = render(
      <UsageOverviewTab
        dashboard={makeDash(false, [{ id: "model-x" }])}
        loading={false}
        preset="weeklyQuota"
        accountEmail="all"
        modelFilter=""
        privacyMode={false}
        hasLatencyMetrics={false}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onDrillDown={vi.fn()}
      />,
    );
    expect(ov.queryByText("平均首字")).toBeNull();
    expect(ov.queryByText("平均速度")).toBeNull();
    expect(ov.queryByText("峰值速度")).toBeNull();

    ov.rerender(
      <UsageOverviewTab
        dashboard={makeDash(true, [{ id: "model-x", avgTps: 62.5, peakTps: 98.4 }])}
        loading={false}
        preset="weeklyQuota"
        accountEmail="all"
        modelFilter=""
        privacyMode={false}
        hasLatencyMetrics={true}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onDrillDown={vi.fn()}
      />,
    );
    expect(ov.queryByText("平均首字")).toBeNull();
    expect(ov.getByText("平均速度")).toBeTruthy();
    expect(ov.getByText("62.5 tok/s")).toBeTruthy();
    expect(ov.getByText("98.4 tok/s")).toBeTruthy();
  });

  it("renders UsageHeatmapCard empty state and right-aligns partial data with matching column count", () => {
    const { rerender } = render(<UsageHeatmapCard cells={[]} currency="USD" fxRate={7.2} />);
    expect(screen.getByTestId("usage-heatmap-empty")).toBeTruthy();
    expect(screen.queryByTestId("usage-heatmap")).toBeNull();

    const baseMs = Date.UTC(2026, 11, 1);
    const cells = Array.from({ length: 14 }, (_, i) => ({
      startMs: baseMs + i * 86_400_000,
      endMs: baseMs + (i + 1) * 86_400_000,
      requests: i === 13 ? 3 : 0,
      tokens: i === 13 ? 1200 : 0,
      costUsd: i === 13 ? 0.12 : 0,
    }));
    rerender(<UsageHeatmapCard cells={cells} currency="USD" fxRate={7.2} />);
    expect(screen.queryByTestId("usage-heatmap-empty")).toBeNull();
    const grid = screen.getByTestId("usage-heatmap");
    expect(grid.getAttribute("data-cols")).toBe("2");
    expect(grid.getAttribute("data-lead-spacers")).toBe("0");
    expect(screen.getByTestId("usage-heatmap-ticks").textContent).toContain("12/01");
    expect(screen.getByTestId("usage-heatmap-ticks").textContent).toContain("12/14");
  });

  it("keeps PlatformUsageHeader currency toggle single-line and header flex below lg", () => {
    render(
      <PlatformUsageHeader
        platformLabel="Codex"
        visibleTabs={[{ id: "overview", label: "Overview" }]}
        activeTab="overview"
        officialShiftCount={0}
        isSnapshotOnlyMode={false}
        currency="USD"
        scanTitle="Scan"
        scanning={false}
        standaloneWindow
        isScrolled={false}
        onSelectTab={vi.fn()}
        onToggleCurrency={vi.fn()}
        onManualScan={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    const header = screen.getByTestId("platform-usage-header");
    expect(header.className).toContain("flex");
    expect(header.className).toContain("lg:grid");
    const currencyBtn = screen.getByTestId("platform-usage-toggle-currency");
    expect(currencyBtn.className).toContain("whitespace-nowrap");
    expect(currencyBtn.className).toContain("shrink-0");
  });

  it("aligns UsageQuotaPricingTab bucket cards with justify-start and renders grammatical en-US plurals", async () => {
    await setAppLocale("en-US");
    try {
      render(
        <UsageQuotaPricingTab
          buckets={[
            {
              bucketKey: "weekly",
              poolKey: "weekly",
              period: "weekly",
              cycleStartMs: 1796000000000,
              label: "Weekly Quota",
              remainingFraction: 0.72,
              predictedTotalUsd: 100,
              remainingUsd: 72,
              observedCostUsd: 28,
              observedRequests: 10,
              observedTokens: 50_000,
              confidence: "high",
              source: "calibrated",
              hasRemoteGap: true,
              estimatedGapCostUsd: 12,
              syncedDeviceCount: 1,
            },
            {
              bucketKey: "short",
              poolKey: "short",
              period: "5h",
              cycleStartMs: 1796500000000,
              label: "5h Window",
              remainingFraction: 0.9,
              predictedTotalUsd: 20,
              remainingUsd: 18,
              observedCostUsd: 2,
              observedRequests: 2,
              observedTokens: 8_000,
              confidence: "low",
              source: "default",
            },
          ]}
          smartRefresh={null}
          pricing={null}
          refreshingPricing={false}
          currency="USD"
          fxRate={1}
          pricingMode="standard"
          privacyMode={false}
          onRefreshPricing={vi.fn()}
          onChangePricingMode={vi.fn()}
        />,
      );
      const weeklyCard = screen.getByTestId("usage-estimate-bucket-weekly");
      const shortCard = screen.getByTestId("usage-estimate-bucket-short");
      expect(weeklyCard.className).toContain("justify-start");
      expect(weeklyCard.className).not.toContain("justify-between");
      expect(shortCard.className).toContain("justify-start");
      expect(weeklyCard.innerHTML).toContain("md:min-h-[48px]");
      expect(shortCard.innerHTML).toContain("md:min-h-[48px]");
      expect(weeklyCard.innerHTML).toContain("mt-auto");

      const { unmount } = render(
        <UsageWeeklyHistoryTab
          entries={[]}
          officialShifts={[
            {
              id: "s1",
              platform: "alpha",
              accountKey: "u@example.com",
              bucketKey: "weekly",
              tier: "PRO",
              kind: "shrink",
              cycleStartMs: 1796000000000,
              resetTimeMs: 1796600000000,
              detectedAtMs: 1796600000000,
              baselineBeforeUsd: 100,
              newBudgetUsd: 80,
              shiftPct: -20,
              cleanDeltaFraction: 0.2,
              cleanRequests: 12,
            },
          ]}
          availableAccounts={["u@example.com"]}
          accountEmail="all"
          currency="USD"
          fxRate={1}
          privacyMode={false}
          loading={false}
          onChangeAccount={vi.fn()}
        />,
      );
      expect(screen.getByText("1 change")).toBeTruthy();
      expect(screen.getByText("Detected 1 suspected quota change")).toBeTruthy();
      expect(screen.queryByText(/change\(s\)/)).toBeNull();
      unmount();

      const { unmount: unmountEvents } = render(
        <UsageEventsTab
          errorsOnly={false}
          page={{
            platform: "alpha",
            capabilities: {
              platform: "alpha",
              mode: "token_full",
              sourceKind: "local",
              sourceLabel: "DB",
              hasCacheMetrics: true,
              hasLatencyMetrics: false,
              hasErrorEvents: true,
              hasBucketPrediction: true,
              hasPricingTable: true,
              hasSmartRefresh: false,
              canManualSync: true,
              dataSourceHint: "",
            },
            updatedAtMs: 1,
            total: 3,
            offset: 0,
            limit: 50,
            hasMore: false,
            currency: "USD",
            fxRate: 1,
            pricingMode: "standard",
            availableAccounts: [],
            availableModels: [],
            hasUnattributed: false,
            anomalyCount: 0,
            items: [],
          }}
          items={[]}
          loading={false}
          query=""
          accountEmail="all"
          model=""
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
        />,
      );
      expect(screen.getByText("Showing 0 / 3 records")).toBeTruthy();
      expect(screen.queryByText(/record\(s\)/)).toBeNull();
      unmountEvents();
    } finally {
      await setAppLocale("zh-CN");
    }
  });

  it("updates PlatformUsageWindowApp document title and visible tabs reactively on locale hot-switch", async () => {
    window.history.replaceState({}, "", "/?view=platform-usage&platform=alpha");
    const call = vi.fn(async (method: string) => {
      if (method === "ai.getGlobalSettings") {
        return { displayCurrency: "USD", pricingMode: "standard", privacyMode: false, platformStrategies: {} };
      }
      if (method === "ai.getAccountUsagePref") {
        return { platform: "alpha", accountKey: "all", preset: "weeklyQuota", activeTab: "overview", heatmapMetric: "tokens", updatedAt: 1 };
      }
      if (method === "ai.getUsageDashboard") {
        return {
          platform: "alpha",
          capabilities: {
            platform: "alpha", mode: "token_full", sourceKind: "local", sourceLabel: "DB",
            hasCacheMetrics: true, hasLatencyMetrics: false, hasErrorEvents: true, hasBucketPrediction: true,
            hasPricingTable: true, hasSmartRefresh: false, canManualSync: true, dataSourceHint: "",
          },
          updatedAtMs: 1, preset: "weeklyQuota", rangeStartMs: 1, rangeEndMs: 2, rangeStatus: "active",
          selectedAccount: "all", availableAccounts: [], hasUnattributed: false,
          totalRequests: 0, successCount: 0, errorCount: 0, recordedCount: 0, retryErrorCount: 0,
          totalTokens: 0, inputTokens: 0, cacheReadTokens: 0, outputTokens: 0, thinkingTokens: 0,
          pricedCount: 0, cacheSavingsUsd: 0, currency: "USD", fxRate: 1, pricingMode: "standard",
          series: [], heatmap: [], models: [],
        };
      }
      return {};
    });
    const env = {
      backend: { call, subscribe: vi.fn(() => () => {}), close: vi.fn() },
    } as unknown as AppEnvironment;

    try {
      await setAppLocale("zh-CN");
      render(
        <AppEnvironmentProvider value={env}>
          <PlatformUsageWindowApp />
        </AppEnvironmentProvider>,
      );

      await waitFor(() => {
        expect(screen.getByTestId("platform-usage-tab-overview").textContent).toBe("概览");
      });
      expect(document.title).toContain("alpha");
      expect(document.title).toContain("用量");

      await act(async () => {
        await setAppLocale("en-US");
      });
      await waitFor(() => {
        expect(screen.getByTestId("platform-usage-tab-overview").textContent).toBe("Overview");
        expect(screen.getByTestId("platform-usage-tab-requests").textContent).toBe("Requests");
      });
      expect(document.title).toContain("Usage");
    } finally {
      await setAppLocale("zh-CN");
    }
  });

  it("wraps PlatformUsageHeader tabs onto row 2 below lg so title, refresh, and window controls stay visible", () => {
    render(
      <PlatformUsageHeader
        platformLabel="Codex"
        visibleTabs={[
          { id: "overview", label: "Overview" },
          { id: "requests", label: "Requests" },
          { id: "errors", label: "Errors" },
          { id: "pricing", label: "Pricing" },
          { id: "weekly_history", label: "History" },
        ]}
        activeTab="overview"
        officialShiftCount={0}
        isSnapshotOnlyMode={false}
        currency="USD"
        scanTitle="Refresh"
        scanning={false}
        standaloneWindow
        isScrolled={false}
        onSelectTab={vi.fn()}
        onToggleCurrency={vi.fn()}
        onManualScan={vi.fn()}
        onMinimize={vi.fn()}
        onMaximize={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    const header = screen.getByTestId("platform-usage-header");
    expect(header.className).toContain("flex-wrap");
    expect(header.className).toContain("lg:grid");
    expect(screen.getByTestId("platform-usage-header-left-spacer").className).toContain("order-1");
    expect(screen.getByTestId("platform-usage-header-right-spacer").className).toContain("order-2");
    const tabsWrap = screen.getByTestId("platform-usage-header-tabs-wrap");
    expect(tabsWrap.className).toContain("order-3");
    expect(tabsWrap.className).toContain("w-full");
    expect(screen.getByRole("tablist").className).toContain("max-w-full");
    expect(screen.getByRole("tablist").className).toContain("overflow-x-auto");
    expect(screen.getByTestId("platform-usage-rescan")).toBeTruthy();
    expect(screen.getByTestId("platform-usage-minimize")).toBeTruthy();
    expect(screen.getByTestId("platform-usage-maximize")).toBeTruthy();
    expect(screen.getByTestId("platform-usage-close")).toBeTruthy();
  });

  it("uses high-contrast warning-text token on unattributed rebuild pill in UsageOverviewTab", () => {
    render(
      <UsageOverviewTab
        dashboard={{
          platform: "alpha",
          capabilities: {
            platform: "alpha",
            mode: "token_full",
            sourceKind: "local",
            sourceLabel: "DB",
            hasCacheMetrics: true,
            hasLatencyMetrics: false,
            hasErrorEvents: true,
            hasBucketPrediction: false,
            hasPricingTable: false,
            hasSmartRefresh: false,
            canManualSync: true,
            dataSourceHint: "",
          },
          updatedAtMs: 1,
          preset: "30d",
          rangeStartMs: 1,
          rangeEndMs: 2,
          rangeStatus: "active",
          selectedAccount: "all",
          availableAccounts: [],
          hasUnattributed: true,
          unattributedCount: 3,
          totalRequests: 0,
          successCount: 0,
          errorCount: 0,
          recordedCount: 0,
          retryErrorCount: 0,
          totalTokens: 0,
          inputTokens: 0,
          cacheReadTokens: 0,
          outputTokens: 0,
          thinkingTokens: 0,
          pricedCount: 0,
          cacheSavingsUsd: 0,
          currency: "USD",
          fxRate: 1,
          pricingMode: "standard",
          series: [],
          heatmap: [],
          models: [],
        }}
        loading={false}
        preset="30d"
        accountEmail="all"
        modelFilter=""
        heatmapMetric="tokens"
        privacyMode={false}
        platformLabel="Alpha"
        periodPresetLabel="7d"
        hasErrorEvents
        hasLatencyMetrics={false}
        recoveryScanning={false}
        onChangePreset={vi.fn()}
        onChangeAccount={vi.fn()}
        onChangeHeatmapMetric={vi.fn()}
        onToggleModelFilter={vi.fn()}
        onTriggerRecoveryScan={vi.fn()}
        onCancelRecoveryScan={vi.fn()}
        onDrillDown={vi.fn()}
      />,
    );
    const recoveryBtn = screen.getByTestId("usage-overview-recovery-btn");
    expect(recoveryBtn.style.color).toBe("var(--motehalo-warning-text)");
    expect(recoveryBtn.className).toContain("shrink-0");
    expect(recoveryBtn.className).toContain("whitespace-nowrap");
    const metaGroup = screen.getByTestId("usage-overview-meta-group");
    expect(metaGroup.contains(recoveryBtn)).toBe(true);
    const rangeSpan = metaGroup.querySelector("span[title]") as HTMLElement;
    expect(rangeSpan).toBeTruthy();
    expect(rangeSpan.className).toContain("truncate");
  });
});
