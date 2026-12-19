import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { zedAIPlugin, zedFeatureManifest } from "../index";
import { ZedAccountCard } from "../ZedAccountCard";
import { ZedDetailBody } from "../ZedDetailBody";
import type { ZedPayload, ZedQuota } from "../types";

afterEach(() => {
  cleanup();
});

function makeZedCtx(
  overrides: Partial<PlatformCardRenderContext<ZedPayload, ZedQuota>> = {},
): PlatformCardRenderContext<ZedPayload, ZedQuota> {
  return {
    account: {
      id: "zed-1",
      platform: "zed",
      identity: "octo-zed",
      displayName: "Octo Zed",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        userId: "42",
        githubLogin: "octo-zed",
        displayName: "Octo Zed",
        planRaw: "zed_pro",
        hasOverdueInvoices: true,
      },
      quota: {
        plan: "PRO",
        hasUsage: true,
        remainingPercent: 75,
        hasTokenSpend: true,
        tokenSpendUsedCents: 400,
        tokenSpendLimitCents: 2000,
        tokenSpendRemainingCents: 1600,
        tokenSpendPercent: 80,
        hasEditPredictions: true,
        editPredictionsUsed: 250,
        editPredictionsLimitRaw: "1000",
        editPredictionsPercent: 75,
        billingPeriodEndMs: 2_000_000_000_000,
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "zed-1",
        platform: "zed",
        title: "octo-zed",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy",
        score: 75,
        remainingPct: 75,
        primaryMetric: "75%",
        searchHaystack: "octo-zed",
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

describe("@motehalo/feature-zed-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(zedFeatureManifest.id).toBe("zed");
    expect(zedAIPlugin.id).toBe("zed");
    expect(typeof zedAIPlugin.renderAccountCard).toBe("function");
    expect(typeof zedAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders ZedAccountCard token spend, edit predictions, overdue warning, and interactive actions", () => {
    const onSwitch = vi.fn();
    const onReauth = vi.fn();
    const base = makeZedCtx({ onSwitch, onReauth });
    const ctx: PlatformCardRenderContext<ZedPayload, ZedQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "Zed 登录态已过期",
      },
    };
    render(<ZedAccountCard ctx={ctx} />);

    const card = screen.getByTestId("zed-card-zed-1");
    expect(card.textContent).toContain("octo-zed");
    expect(card.textContent).toContain("存在逾期账单");
    expect(card.textContent).toContain("$4.00 / $20.00 (80%)");
    expect(card.textContent).toContain("250 / 1000 (75%)");
    expect(card.textContent).toContain("Zed 登录态已过期");

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTitle(/切到此账号/));
    expect(onSwitch).toHaveBeenCalledTimes(1);
  });

  it("renders ZedDetailBody overdue badge and formatted usage breakdowns", () => {
    const detailCtx: PlatformDetailRenderContext<ZedPayload, ZedQuota> = {
      account: makeZedCtx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<ZedDetailBody ctx={detailCtx} />);
    expect(screen.getByText("逾期")).toBeTruthy();
    expect(screen.getByText(/已用 \$4\.00 \/ 上限 \$20\.00/)).toBeTruthy();
    expect(screen.getByText("Zed User ID：42")).toBeTruthy();
  });
});
