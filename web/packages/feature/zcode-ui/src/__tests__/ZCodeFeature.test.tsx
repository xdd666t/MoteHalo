import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { zcodeAIPlugin, zcodeFeatureManifest } from "../index";
import { ZCodeAccountCard } from "../ZCodeAccountCard";
import { ZCodeDetailBody } from "../ZCodeDetailBody";
import type { ZCodePayload, ZCodeQuota } from "../types";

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
});
