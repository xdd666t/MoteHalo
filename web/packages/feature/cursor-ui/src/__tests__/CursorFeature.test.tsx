import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { cursorAIPlugin, cursorFeatureManifest } from "../index";
import { CursorAccountCard } from "../CursorAccountCard";
import { CursorDetailBody } from "../CursorDetailBody";
import type { CursorPayload, CursorQuota } from "../types";

afterEach(() => {
  cleanup();
});

function makeCursorCtx(
  overrides: Partial<PlatformCardRenderContext<CursorPayload, CursorQuota>> = {},
): PlatformCardRenderContext<CursorPayload, CursorQuota> {
  return {
    account: {
      id: "cur-1",
      platform: "cursor",
      identity: "dev@cursor.sh",
      displayName: "Cursor Dev",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        authId: "auth0|user_1",
        membershipType: "unified_ultra",
        subscriptionStatus: "active",
        signUpType: "Auth_0",
        isTeamMember: true,
      },
      quota: {
        planLabel: "X Ultra",
        planBadge: "ULTRA",
        unifiedBilling: true,
        allowancePeriod: "weekly",
        usedPercent: 30,
        remainingPercent: 70,
        hasUsage: true,
        autoPercentUsed: 15,
        apiPercentUsed: 40,
        planUsedCents: 600,
        planLimitCents: 2000,
        credits: { balanceCents: 2500, monthlyUsedCents: 400 },
        allowanceResetAt: 2_000_000_000_000,
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "cur-1",
        platform: "cursor",
        title: "dev@cursor.sh",
        planLabel: "X Ultra",
        tierKey: "ULTRA",
        health: "healthy",
        score: 70,
        remainingPct: 70,
        primaryMetric: "70%",
        searchHaystack: "dev@cursor.sh",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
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

describe("@motehalo/feature-cursor-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(cursorFeatureManifest.id).toBe("cursor");
    expect(cursorAIPlugin.id).toBe("cursor");
    expect(typeof cursorAIPlugin.renderAccountCard).toBe("function");
    expect(typeof cursorAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders CursorAccountCard unified billing, wallet balance, metrics and wires switch/refresh interactions", () => {
    const onSwitch = vi.fn();
    const onRefresh = vi.fn();
    const ctx = makeCursorCtx({ onSwitch, onRefresh });
    render(<CursorAccountCard ctx={ctx} />);

    const card = screen.getByTestId("cursor-card-cur-1");
    expect(card.textContent).toContain("dev@cursor.sh");
    expect(card.textContent).toContain("X Ultra");
    expect(card.textContent).toContain("统一计费");
    expect(card.textContent).toContain("周窗口余量");
    expect(card.textContent).toContain("70%");
    expect(card.textContent).toContain("Auto 15%");
    expect(card.textContent).toContain("API 40%");
    expect(screen.getByTestId("cursor-wallet-cur-1").textContent).toContain("$25.00");

    fireEvent.click(screen.getByTitle(/当前已是此账号/));
    expect(onSwitch).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByTitle(/刷新/));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it("masks identity in privacyMode, shows banned banner, and renders CursorDetailBody breakdown", () => {
    const base = makeCursorCtx({ privacyMode: true });
    const bannedCtx: PlatformCardRenderContext<CursorPayload, CursorQuota> = {
      ...base,
      account: {
        ...base.account,
        status: "banned",
        payload: { ...base.account.payload, statusReason: "账号已风控封禁" },
      },
    };
    render(<CursorAccountCard ctx={bannedCtx} />);
    const card = screen.getByTestId("cursor-card-cur-1");
    expect(card.textContent).not.toContain("dev@cursor.sh");
    expect(card.textContent).toContain("受限");
    expect(card.textContent).toContain("账号已风控封禁");
    cleanup();

    const detailCtx: PlatformDetailRenderContext<CursorPayload, CursorQuota> = {
      account: makeCursorCtx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<CursorDetailBody ctx={detailCtx} />);
    expect(screen.getByText("统一计费 (Unified Billing)")).toBeTruthy();
    expect(screen.getByText("auth0|user_1")).toBeTruthy();
    expect(screen.getByText("剩余 70%")).toBeTruthy();
  });
});
