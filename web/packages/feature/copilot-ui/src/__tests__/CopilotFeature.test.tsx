import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { copilotAIPlugin, copilotFeatureManifest } from "../index";
import { CopilotAccountCard } from "../CopilotAccountCard";
import { CopilotDetailBody } from "../CopilotDetailBody";
import type { CopilotPayload, CopilotQuota } from "../types";

afterEach(() => {
  cleanup();
});

function makeCopilotCtx(
  overrides: Partial<PlatformCardRenderContext<CopilotPayload, CopilotQuota>> = {},
): PlatformCardRenderContext<CopilotPayload, CopilotQuota> {
  return {
    account: {
      id: "cp-1",
      platform: "copilot",
      identity: "octocat@github.com",
      displayName: "octocat",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        githubLogin: "octocat",
        githubEmail: "octocat@github.com",
        copilotPlan: "individual_pro",
      },
      quota: {
        plan: "PRO",
        hasUsage: true,
        remainingPercent: 80,
        chatEnabled: true,
        premium: { key: "premium", label: "Premium 请求", percentage: 80, remaining: 240, total: 300, hasData: true },
        chat: { key: "chat", label: "Chat 对话", percentage: 100, unlimited: true, hasData: true },
        resetAtMs: 2_000_000_000_000,
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "cp-1",
        platform: "copilot",
        title: "octocat",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy",
        score: 80,
        remainingPct: 80,
        primaryMetric: "80%",
        searchHaystack: "octocat",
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

describe("@motehalo/feature-copilot-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(copilotFeatureManifest.id).toBe("copilot");
    expect(copilotAIPlugin.id).toBe("copilot");
    expect(typeof copilotAIPlugin.renderAccountCard).toBe("function");
    expect(typeof copilotAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders CopilotAccountCard premium/unlimited metrics and triggers switch & reauth actions", () => {
    const onSwitch = vi.fn();
    const onReauth = vi.fn();
    const base = makeCopilotCtx({ onSwitch, onReauth });
    const ctx: PlatformCardRenderContext<CopilotPayload, CopilotQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "GitHub 授权已失效",
      },
    };
    render(<CopilotAccountCard ctx={ctx} />);

    const card = screen.getByTestId("copilot-card-cp-1");
    expect(card.textContent).toContain("octocat");
    expect(card.textContent).toContain("PRO");
    expect(card.textContent).toContain("240 / 300 (80%)");
    expect(card.textContent).toContain("无限");
    expect(card.textContent).toContain("GitHub 授权已失效");

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTitle(/切到此账号/));
    expect(onSwitch).toHaveBeenCalledTimes(1);
  });

  it("masks identity in privacyMode and renders CopilotDetailBody metrics", () => {
    const ctx = makeCopilotCtx({ privacyMode: true });
    render(<CopilotAccountCard ctx={ctx} />);
    expect(screen.getByTestId("copilot-card-cp-1").textContent).not.toContain("octocat@github.com");
    cleanup();

    const detailCtx: PlatformDetailRenderContext<CopilotPayload, CopilotQuota> = {
      account: makeCopilotCtx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<CopilotDetailBody ctx={detailCtx} />);
    expect(screen.getByText("GitHub 用户名")).toBeTruthy();
    expect(screen.getByText("Premium 请求")).toBeTruthy();
    expect(screen.getByText("240 / 300 (80%)")).toBeTruthy();
  });
});
