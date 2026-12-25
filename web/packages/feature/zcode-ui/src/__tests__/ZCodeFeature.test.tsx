import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { OperationTraceManager } from "@motehalo/core-persistence";
import { setAppLocale } from "@motehalo/core-i18n";
import { DefaultGlobalAISettings, type PlatformCardRenderContext, type PlatformDetailRenderContext, type PlatformToolbarRenderContext } from "@motehalo/ai-sdk";
import { AIStoreBoundary } from "@motehalo/ai-workbench";
import { zcodeAIPlugin, zcodeFeatureManifest } from "../index";
import { ZCodeAccountCard } from "../ZCodeAccountCard";
import { ZCodeDetailBody } from "../ZCodeDetailBody";
import { ZCodeProviderFilterExtra } from "../ZCodeOverviewAndFloating";
import type { ZCodePayload, ZCodeQuota, ZCodeSettings } from "../types";

afterEach(() => {
  cleanup();
});

function makeZCodeCtx(
  overrides: Partial<PlatformCardRenderContext<ZCodePayload, ZCodeQuota>> = {},
): PlatformCardRenderContext<ZCodePayload, ZCodeQuota> {
  return {
    account: {
      id: "zc-1",
      platform: "zcode",
      identity: "zai@example.com",
      displayName: "Zai User",
      partitionKey: "zai",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        provider: "zai",
        authMode: "oauth",
        email: "zai@example.com",
        displayName: "Zai User",
        planType: "Pro Plan",
        teamPlan: { organizationId: "org-1", projectId: "proj-1" },
      },
      quota: {
        plan: "Pro Plan",
        hasUsage: true,
        isTeam: true,
        total: 1000,
        used: 250,
        remaining: 750,
        remainingPercent: 75,
        resetAt: 2_000_000_000,
        items: [
          { id: "b1", name: "Monthly Pool", total: 1000, used: 250, remaining: 750, remainingPercent: 75, resetAt: 2_000_000_000 },
        ],
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "zc-1",
        platform: "zcode",
        title: "Zai User",
        planLabel: "PRO",
        tierKey: "PRO",
        partitionKey: "zai",
        health: "healthy",
        score: 75,
        remainingPct: 75,
        primaryMetric: "75%",
        searchHaystack: "zai@example.com",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      createdAt: 1_700_000_000_000,
      lastUsedAt: 1_700_000_000_000,
      lastRefreshedAt: 1_700_000_000_000,
    },
    isActive: false,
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

describe("@motehalo/feature-zcode-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(zcodeFeatureManifest.id).toBe("zcode");
    expect(zcodeAIPlugin.id).toBe("zcode");
    expect(typeof zcodeAIPlugin.renderAccountCard).toBe("function");
    expect(typeof zcodeAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders ZCodeAccountCard OAuth team quota, AES badge, and handles switch & reauth clicks", () => {
    const onSwitch = vi.fn();
    const onReauth = vi.fn();
    const base = makeZCodeCtx({ onSwitch, onReauth });
    const ctx: PlatformCardRenderContext<ZCodePayload, ZCodeQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "ZCode 会话已过期",
      },
    };
    render(<ZCodeAccountCard ctx={ctx} />);

    const card = screen.getByTestId("zcode-card-zc-1");
    expect(card.textContent).toContain("Zai User");
    expect(card.textContent).toContain("团队周期额度");
    expect(card.textContent).toContain("750 / 1000 (75%)");
    expect(card.textContent).toContain("AES-256-GCM");
    expect(card.textContent).toContain("ZCode 会话已过期");

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTitle(/切到此/));
    expect(onSwitch).toHaveBeenCalledTimes(1);
  });

  it("renders API Key mode card and ZCodeDetailBody team/item breakdown cleanly", () => {
    const baseApi = makeZCodeCtx();
    const apiCtx: PlatformCardRenderContext<ZCodePayload, ZCodeQuota> = {
      ...baseApi,
      account: {
        ...baseApi.account,
        id: "zc-api",
        payload: { provider: "bigmodel", authMode: "api_key", apiKeyHint: "sk-zp...9876", displayName: "My Key" },
        quota: undefined,
      },
    };
    render(<ZCodeAccountCard ctx={apiCtx} />);
    const card = screen.getByTestId("zcode-card-zc-api");
    expect(card.textContent).toContain("API KEY");
    expect(card.textContent).toContain("sk-zp...9876");
    cleanup();

    const detailCtx: PlatformDetailRenderContext<ZCodePayload, ZCodeQuota> = {
      account: makeZCodeCtx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<ZCodeDetailBody ctx={detailCtx} />);
    expect(screen.getByText("org-1 / proj-1")).toBeTruthy();
    expect(screen.getByText("Monthly Pool")).toBeTruthy();
  });

  it("renders ZCodeProviderFilterExtra matching RegionFilterPill format and height in zh-CN and en-US", async () => {
    const zaiAcc = makeZCodeCtx().account;
    const bmAcc = {
      ...zaiAcc,
      id: "zc-bm",
      partitionKey: "bigmodel",
      payload: { ...zaiAcc.payload, provider: "bigmodel" },
    };
    const onChangePartitionKey = vi.fn();
    const toolbarCtx: PlatformToolbarRenderContext<ZCodePayload, ZCodeQuota, ZCodeSettings> = {
      snapshot: {
        platform: "zcode",
        revision: 1,
        descriptor: {
          id: "zcode",
          displayName: "ZCode",
          shortName: "ZCode",
          microCode: "ZC",
          brandColorLight: "#2563EB",
          brandColorDark: "#60A5FA",
          glyphKind: "zcode",
          subtitle: "",
          order: 1,
          defaultPinned: false,
          supportsOAuth: true,
          supportsCheckin: false,
          supportsUsage: false,
          supportsLive: false,
          supportsMulti: true,
          supportsWakeup: false,
        },
        accounts: [zaiAcc, bmAcc],
        summary: {
          platform: "zcode",
          total: 2,
          healthy: 2,
          abnormal: 0,
        },
        client: {
          platform: "zcode",
          displayName: "ZCode",
          detected: false,
          running: false,
          clientExeExists: false,
          diskMatched: false,
        },
        groups: [],
        tags: [],
        instances: [],
        wakeupTasks: [],
        platformSettings: {},
        globalSettings: DefaultGlobalAISettings,
        proxyProfiles: [],
        fingerprintProfiles: [],
        accountProxies: {},
        accountFingerprints: {},
        updatedAtMs: 1,
      },
      partitionKey: "all",
      onChangePartitionKey,
      refresh: async () => {},
    };
    const backend = { call: vi.fn().mockResolvedValue({}), subscribe: vi.fn(() => () => {}), close: vi.fn() } as unknown as AppEnvironment["backend"];
    const traceManager = new OperationTraceManager({ backend });
    const env: AppEnvironment = { backend, traceManager };
    await setAppLocale("zh-CN");
    try {
      const { rerender } = render(
        <AppEnvironmentProvider value={env}>
          <AIStoreBoundary>
            <ZCodeProviderFilterExtra ctx={toolbarCtx} />
          </AIStoreBoundary>
        </AppEnvironmentProvider>,
      );
      expect(screen.getByTestId("zcode-region-filter-all").textContent).toBe("全部");
      expect(screen.getByTestId("zcode-region-filter-bigmodel").textContent).toBe("BigModel 1");
      expect(screen.getByTestId("zcode-region-filter-zai").textContent).toBe("Z.ai 1");
      expect(screen.getByTestId("zcode-region-filter-all").className).toContain("h-[26px]");
      expect(screen.getByTestId("zcode-region-filter-all").style.color).toBe("var(--motehalo-accent-text)");

      fireEvent.click(screen.getByTestId("zcode-region-filter-zai"));
      expect(onChangePartitionKey).toHaveBeenCalledWith("zai");

      await setAppLocale("en-US");
      rerender(
        <AppEnvironmentProvider value={env}>
          <AIStoreBoundary>
            <ZCodeProviderFilterExtra ctx={toolbarCtx} />
          </AIStoreBoundary>
        </AppEnvironmentProvider>,
      );
      expect(screen.getByTestId("zcode-region-filter-all").textContent).toBe("All");
    } finally {
      traceManager.dispose();
      await setAppLocale("zh-CN");
    }
  });
});
