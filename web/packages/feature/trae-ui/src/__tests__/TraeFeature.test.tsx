import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@mote/ai-sdk";
import { traeAIPlugin, traeFeatureManifest } from "../index";
import { TraeAccountCard } from "../TraeAccountCard";
import { TraeDetailBody } from "../TraeDetailBody";
import type { TraePayload, TraeQuota } from "../types";

afterEach(() => {
  cleanup();
});

function makeTraeCtx(
  overrides: Partial<PlatformCardRenderContext<TraePayload, TraeQuota>> = {},
): PlatformCardRenderContext<TraePayload, TraeQuota> {
  return {
    account: {
      id: "tr-1",
      platform: "trae",
      identity: "dev@trae.cn",
      displayName: "TraeDev",
      partitionKey: "trae_cn",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        variant: "trae_cn",
        userId: "u_tr_1",
        nickname: "TraeDev",
        region: "cn",
        planType: "PRO",
        checkin: {
          checkedInToday: false,
          active: true,
          totalCredits: 120,
          lastMessage: "今日可签到",
        },
      },
      quota: {
        planLabel: "PRO",
        usageModel: "credits",
        creditsLimit: 1000,
        creditsUsed: 250,
        creditsRemaining: 750,
        usedPercent: 25,
        remainingPercent: 75,
        hasUsage: true,
        resetAt: 2_000_000_000_000,
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "tr-1",
        platform: "trae",
        title: "TraeDev",
        planLabel: "PRO",
        tierKey: "PRO",
        partitionKey: "trae_cn",
        health: "healthy",
        score: 75,
        remainingPct: 75,
        primaryMetric: "75%",
        searchHaystack: "dev@trae.cn",
        canRefresh: true,
        canSwitch: true,
        canCheckin: true,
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

describe("@mote/feature-trae-ui", () => {
  it("exports autonomous manifest and AI platform plugin with CN/Global/SOLO client path entries", () => {
    expect(traeFeatureManifest.id).toBe("trae");
    expect(traeAIPlugin.id).toBe("trae");
    expect(typeof traeAIPlugin.renderAccountCard).toBe("function");
    expect(typeof traeAIPlugin.renderDetailBody).toBe("function");
    const keys = (traeAIPlugin.clientPathEntries ?? []).map((e) => e.key);
    expect(keys).toEqual(["trae_cn", "trae", "trae_solo_cn", "trae_solo"]);
  });

  it("renders TraeAccountCard CN credits, variant badge, and fires switch & reauth handlers", () => {
    const onSwitch = vi.fn();
    const onReauth = vi.fn();
    const base = makeTraeCtx({ onSwitch, onReauth });
    const ctx: PlatformCardRenderContext<TraePayload, TraeQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "Trae 登录态已失效",
      },
    };
    render(<TraeAccountCard ctx={ctx} />);

    const card = screen.getByTestId("trae-card-tr-1");
    expect(card.textContent).toContain("TraeDev");
    expect(card.textContent).toContain("可用积分");
    expect(card.textContent).toContain("75%");
    expect(card.textContent).toContain("Trae 登录态已失效");

    fireEvent.click(screen.getByRole("button", { name: "重新登录" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTitle(/切到此账号/));
    expect(onSwitch).toHaveBeenCalledTimes(1);
  });

  it("renders TraeDetailBody USD mode and Trae CN checkin status cleanly", () => {
    const detailCtx: PlatformDetailRenderContext<TraePayload, TraeQuota> = {
      account: makeTraeCtx().account,
      section: "all",
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<TraeDetailBody ctx={detailCtx} />);
    expect(screen.getByText("Trae CN 每日签到")).toBeTruthy();
    expect(screen.getByText("待签到")).toBeTruthy();
    expect(screen.getByText("u_tr_1")).toBeTruthy();
    cleanup();

    // Also verify Global USD billing model renders USD breakdown
    const usdAcc = {
      ...makeTraeCtx().account,
      payload: { variant: "trae" as const, region: "sg", planType: "PRO" },
      quota: {
        planLabel: "PRO",
        usageModel: "usd" as const,
        spentUsd: 4.5,
        totalUsd: 10,
        payAsYouGoOpen: true,
        payAsYouGoUsd: 1.25,
        usedPercent: 45,
        remainingPercent: 55,
        hasUsage: true,
        updatedAt: 1_700_000_000_000,
      },
    };
    render(<TraeDetailBody ctx={{ account: usdAcc, section: "all", privacyMode: false, nowMs: 1_700_000_000_000 }} />);
    expect(screen.getByText("USD 总额度")).toBeTruthy();
    expect(screen.getByText("按量付费")).toBeTruthy();
  });
});
