import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { windsurfAIPlugin, windsurfFeatureManifest } from "../index";
import { WindsurfAccountCard } from "../WindsurfAccountCard";
import { WindsurfDetailBody } from "../WindsurfDetailBody";
import type { WindsurfPayload, WindsurfQuota } from "../types";

afterEach(() => {
  cleanup();
});

function makeWindsurfCtx(
  overrides: Partial<PlatformCardRenderContext<WindsurfPayload, WindsurfQuota>> = {},
): PlatformCardRenderContext<WindsurfPayload, WindsurfQuota> {
  return {
    account: {
      id: "ws-1",
      platform: "windsurf",
      identity: "alice@windsurf.dev",
      displayName: "Alice",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        email: "alice@windsurf.dev",
        name: "Alice",
        tokenType: "devin-session",
        planName: "PRO",
      },
      quota: {
        planName: "PRO",
        hasUsage: true,
        remainingPercent: 80,
        promptCredits: { used: 100, total: 500, remaining: 400, percentage: 80, present: true },
        addOnCredits: { used: 20, total: 200, remaining: 180, percentage: 90, present: true },
        resetAtMs: 2_000_000_000_000,
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "ws-1",
        platform: "windsurf",
        title: "alice@windsurf.dev",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy",
        score: 80,
        remainingPct: 80,
        primaryMetric: "80%",
        searchHaystack: "alice@windsurf.dev",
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

describe("@motehalo/feature-windsurf-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(windsurfFeatureManifest.id).toBe("windsurf");
    expect(windsurfAIPlugin.id).toBe("windsurf");
    expect(typeof windsurfAIPlugin.renderAccountCard).toBe("function");
    expect(typeof windsurfAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders WindsurfAccountCard prompt/add-on credits, Devin Auth badge, and interactive reauth/switch controls", () => {
    const onSwitch = vi.fn();
    const onReauth = vi.fn();
    const base = makeWindsurfCtx({ onSwitch, onReauth });
    const ctx: PlatformCardRenderContext<WindsurfPayload, WindsurfQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "Windsurf auth1 凭据已失效",
      },
    };
    render(<WindsurfAccountCard ctx={ctx} />);

    const card = screen.getByTestId("windsurf-card-ws-1");
    expect(card.textContent).toContain("alice@windsurf.dev");
    expect(card.textContent).toContain("Devin Auth");
    expect(card.textContent).toContain("400 / 500 (80%)");
    expect(card.textContent).toContain("180 / 200");
    expect(card.textContent).toContain("Windsurf auth1 凭据已失效");

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTitle(/当前已是此账号/));
    expect(onSwitch).toHaveBeenCalledTimes(1);
  });

  it("masks email under privacyMode and renders WindsurfDetailBody credit buckets", () => {
    render(<WindsurfAccountCard ctx={makeWindsurfCtx({ privacyMode: true })} />);
    expect(screen.getByTestId("windsurf-card-ws-1").textContent).not.toContain("alice@windsurf.dev");
    cleanup();

    const detailCtx: PlatformDetailRenderContext<WindsurfPayload, WindsurfQuota> = {
      account: makeWindsurfCtx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<WindsurfDetailBody ctx={detailCtx} />);
    expect(screen.getByText("Devin Auth (2026-04+)")).toBeTruthy();
    expect(screen.getByText("Add-on / Flex Credits")).toBeTruthy();
    expect(screen.getByText("180 / 200 (90%)")).toBeTruthy();
  });
});
