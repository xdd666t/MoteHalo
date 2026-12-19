import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext } from "@motehalo/ai-sdk";
import { grokAIPlugin, grokFeatureManifest } from "../index";
import { GrokAccountCard } from "../GrokAccountCard";
import { GrokDetailBody } from "../GrokDetailBody";
import type { GrokPayload, GrokQuota } from "../types";

afterEach(cleanup);

describe("@motehalo/feature-grok-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(grokFeatureManifest.id).toBe("grok");
    expect(grokFeatureManifest.defaultPinned).toBe(false);
    expect(grokAIPlugin.id).toBe("grok");
    expect(typeof grokAIPlugin.renderAccountCard).toBe("function");
    expect(typeof grokAIPlugin.renderDetailBody).toBe("function");
    expect(typeof grokAIPlugin.renderOverviewActiveBody).toBe("function");
    expect(typeof grokAIPlugin.renderTaskbarFloatingBody).toBe("function");
    expect(typeof grokAIPlugin.renderImportAuthExtras).toBe("function");
  });

  it("renders per-product quota breakdown in GrokDetailBody", () => {
    render(
      <GrokDetailBody
        ctx={{
          account: {
            id: "grok-1",
            platform: "grok",
            identity: "dev@x.ai",
            priority: 1,
            requiresReauth: false,
            hasCredentials: true,
            payload: { authMode: "oauth", email: "dev@x.ai" },
            quota: {
              plan: "SUPERGROK",
              remainingPercent: 75,
              hasUsage: true,
              products: [{ product: "grok-code", usagePercent: 30, used: 30, total: 100 }],
              updatedAt: 1,
            },
            projection: { planLabel: "SUPERGROK" } as never,
            createdAt: 1,
            lastUsedAt: 1,
            lastRefreshedAt: 1,
          } as never,
          privacyMode: false,
          nowMs: Date.now(),
        }}
      />,
    );
    expect(screen.getByText("产品额度明细")).toBeTruthy();
    expect(screen.getByText("grok-code")).toBeTruthy();
  });

  it("renders GrokAccountCard OAuth billing, weekly quota, reauth CTA, and privacy masking", () => {
    const onReauth = vi.fn();
    const onRefresh = vi.fn();
    const ctx: PlatformCardRenderContext<GrokPayload, GrokQuota> = {
      account: {
        id: "grok-oauth-1",
        platform: "grok",
        identity: "dev@x.ai",
        priority: 1,
        requiresReauth: true,
        reauthReason: "xAI 会话过期",
        hasCredentials: true,
        payload: { authMode: "oauth", email: "dev@x.ai", planType: "SUPERGROK" },
        quota: {
          plan: "SUPERGROK",
          periodType: "USAGE_PERIOD_TYPE_WEEKLY",
          prepaidBalanceCents: 1250,
          remainingPercent: 75,
          hasUsage: true,
          periodEndMs: 1_700_100_000_000,
          updatedAt: 1_700_000_000_000,
        },
        projection: {
          id: "grok-oauth-1",
          platform: "grok",
          title: "dev@x.ai",
          planLabel: "SUPERGROK",
          tierKey: "SUPERGROK",
          health: "abnormal",
          score: 0,
          remainingPct: 75,
          primaryMetric: "75%",
          searchHaystack: "dev@x.ai",
          canRefresh: true,
          canSwitch: true,
          canCheckin: false,
          eligibleForAuto: false,
        },
        createdAt: 1_700_000_000_000,
        lastUsedAt: 1_700_000_000_000,
        lastRefreshedAt: 1_700_000_000_000,
      },
      isActive: false,
      isSelected: false,
      isRecommended: false,
      isBusy: false,
      privacyMode: true,
      nowMs: 1_700_000_000_000,
      onToggleSelect: vi.fn(),
      onSwitch: vi.fn(),
      onRefresh,
      onReauth,
      onDelete: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenLaunch: vi.fn(),
      onCopyIdentity: vi.fn(),
    };

    render(<GrokAccountCard ctx={ctx} />);
    const card = screen.getByTestId("grok-card-grok-oauth-1");
    expect(card.textContent).toContain("SUPERGROK");
    expect(card.textContent).toContain("周配额剩余");
    expect(card.textContent).toContain("75%");
    expect(card.textContent).toContain("预付余额 $12.50");
    expect(card.textContent).toContain("xAI 会话过期");
    expect(card.textContent).not.toContain("dev@x.ai");

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "刷新配额" }));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it("renders GrokAccountCard API Key mode without refresh button and supports switching", () => {
    const onSwitch = vi.fn();
    const ctx: PlatformCardRenderContext<GrokPayload, GrokQuota> = {
      account: {
        id: "grok-key-1",
        platform: "grok",
        identity: "Work Key",
        displayName: "Work Key",
        priority: 1,
        requiresReauth: false,
        hasCredentials: true,
        payload: { authMode: "api_key", apiModel: "grok-3" },
        projection: {
          id: "grok-key-1",
          platform: "grok",
          title: "Work Key",
          planLabel: "API KEY",
          tierKey: "API_KEY",
          health: "healthy",
          score: 100,
          remainingPct: 100,
          primaryMetric: "KEY",
          searchHaystack: "Work Key",
          canRefresh: false,
          canSwitch: true,
          canCheckin: false,
          eligibleForAuto: false,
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
      onSwitch,
      onRefresh: vi.fn(),
      onDelete: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenLaunch: vi.fn(),
      onCopyIdentity: vi.fn(),
    };

    render(<GrokAccountCard ctx={ctx} />);
    const card = screen.getByTestId("grok-card-grok-key-1");
    expect(card.textContent).toContain("API KEY");
    expect(card.textContent).toContain("通过 XAI_API_KEY 注入");
    expect(screen.queryByRole("button", { name: "刷新配额" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "切号" }));
    expect(onSwitch).toHaveBeenCalledTimes(1);
  });
});
