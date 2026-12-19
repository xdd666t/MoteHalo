import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { minimaxcodeAIPlugin, minimaxcodeFeatureManifest } from "../index";
import { MinimaxCodeAccountCard } from "../MinimaxCodeAccountCard";
import { MinimaxCodeDetailBody } from "../MinimaxCodeDetailBody";
import type { MinimaxCodePayload, MinimaxCodeQuota } from "../types";

afterEach(cleanup);

function makeMinimaxCtx(
  overrides: Partial<PlatformCardRenderContext<MinimaxCodePayload, MinimaxCodeQuota>> = {},
): PlatformCardRenderContext<MinimaxCodePayload, MinimaxCodeQuota> {
  return {
    account: {
      id: "mm-1",
      platform: "minimaxcode",
      identity: "dev@minimax.cn",
      displayName: "MiniMaxDev",
      partitionKey: "cn",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        region: "cn",
        email: "dev@minimax.cn",
        nickname: "MiniMaxDev",
        planType: "PRO",
        checkin: { checkedInToday: false, active: true, streakDays: 2, lastMessage: "可签到" },
      },
      quota: {
        plan: "PRO",
        hasUsage: true,
        totalCredits: 1000,
        remainingCredits: 750,
        usedCredits: 250,
        remainingPercent: 75,
        resetAtMs: 1_700_086_400_000,
        buckets: [
          { name: "Coding Plan 赠送包", granted: 500, remaining: 400, expireAt: 1_700_200_000_000 },
        ],
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "mm-1",
        platform: "minimaxcode",
        title: "MiniMaxDev",
        planLabel: "PRO",
        tierKey: "PRO",
        partitionKey: "cn",
        health: "healthy",
        score: 75,
        remainingPct: 75,
        primaryMetric: "75%",
        searchHaystack: "dev@minimax.cn",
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
    onCheckin: vi.fn(),
    onDelete: vi.fn(),
    onOpenMeta: vi.fn(),
    onOpenDetail: vi.fn(),
    onOpenLaunch: vi.fn(),
    onCopyIdentity: vi.fn(),
    ...overrides,
  };
}

describe("@motehalo/feature-minimaxcode-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(minimaxcodeFeatureManifest.id).toBe("minimaxcode");
    expect(minimaxcodeAIPlugin.id).toBe("minimaxcode");
    expect(typeof minimaxcodeAIPlugin.renderAccountCard).toBe("function");
    expect(typeof minimaxcodeAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders MinimaxCodeAccountCard credits, checkin overflow action, reauth banner, and switch/refresh", () => {
    const onCheckin = vi.fn();
    const onReauth = vi.fn();
    const onSwitch = vi.fn();
    const onRefresh = vi.fn();
    const base = makeMinimaxCtx({ onCheckin, onReauth, onSwitch, onRefresh });
    const ctx: PlatformCardRenderContext<MinimaxCodePayload, MinimaxCodeQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "MiniMax Token 已过期",
      },
    };

    render(<MinimaxCodeAccountCard ctx={ctx} />);

    const card = screen.getByTestId("minimaxcode-card-mm-1");
    expect(card.textContent).toContain("CN");
    expect(card.textContent).toContain("PRO");
    expect(card.textContent).toContain("750 / 1000 (75%)");
    expect(card.textContent).toContain("今日未签");
    expect(card.textContent).toContain("MiniMax Token 已过期");

    fireEvent.click(screen.getByTestId("minimaxcode-more-mm-1"));
    fireEvent.click(screen.getByTestId("minimaxcode-checkin-mm-1"));
    expect(onCheckin).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "切号" }));
    expect(onSwitch).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "刷新配额" }));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it("masks identity in privacy mode and renders EN partition buckets in MinimaxCodeDetailBody", () => {
    const ctx = makeMinimaxCtx({ privacyMode: true });
    render(<MinimaxCodeAccountCard ctx={ctx} />);
    expect(screen.getByTestId("minimaxcode-card-mm-1").textContent).not.toContain("dev@minimax.cn");
    cleanup();

    const enAccount = {
      ...makeMinimaxCtx().account,
      partitionKey: "en",
      payload: {
        region: "en",
        email: "global@minimax.io",
        planType: "PRO",
        checkin: { checkedInToday: true, active: true, streakDays: 5 },
      },
    };
    const detailCtx: PlatformDetailRenderContext<MinimaxCodePayload, MinimaxCodeQuota> = {
      account: enAccount,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<MinimaxCodeDetailBody ctx={detailCtx} />);
    expect(screen.getByText("国际区 (EN)")).toBeTruthy();
    expect(screen.getByText("已签到 · 连签 5 天")).toBeTruthy();
    expect(screen.getByText("积分包明细")).toBeTruthy();
    expect(screen.getByText("Coding Plan 赠送包")).toBeTruthy();
    expect(screen.getByText("剩余 400 / 总额 500")).toBeTruthy();
  });
});
