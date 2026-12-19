import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext } from "@motehalo/ai-sdk";
import { kiroAIPlugin, kiroFeatureManifest } from "../index";
import { KiroAccountCard } from "../KiroAccountCard";
import { KiroDetailBody } from "../KiroDetailBody";
import type { KiroPayload, KiroQuota } from "../types";

afterEach(cleanup);

describe("@motehalo/feature-kiro-ui", () => {
  it("exports autonomous manifest, plugin, and Credits Ledger usage tab", () => {
    expect(kiroFeatureManifest.id).toBe("kiro");
    expect(kiroAIPlugin.id).toBe("kiro");
    expect(typeof kiroAIPlugin.renderUsageExtraTabs).toBe("function");
    const extraTabs = kiroAIPlugin.renderUsageExtraTabs?.({
      platform: "kiro",
      dashboard: null,
      accountKey: "all",
      currency: "USD",
      fxRate: 1,
    });
    expect(extraTabs?.length).toBe(1);
    expect(extraTabs?.[0]?.id).toBe("credits");
    expect(extraTabs?.[0]?.replacesStandardViews).toBe(true);
    expect(typeof kiroAIPlugin.renderImportAuthExtras).toBe("function");
  });

  it("renders multi-item resource breakdowns in KiroDetailBody", () => {
    render(
      <KiroDetailBody
        ctx={{
          account: {
            id: "kiro-1",
            platform: "kiro",
            identity: "kiro@example.com",
            priority: 1,
            requiresReauth: false,
            hasCredentials: true,
            payload: { loginProvider: "Google", authMethod: "social" },
            quota: {
              planName: "Kiro Pro",
              creditsTotal: 1500,
              creditsUsed: 300,
              creditsRemaining: 1200,
              remainingPercent: 80,
              hasCredits: true,
              breakdowns: [
                { key: "CREDIT", displayName: "Credits", used: 200, total: 1000, remaining: 800, percentage: 80 },
                { key: "VIBE", displayName: "Vibe Credits", used: 100, total: 500, remaining: 400, percentage: 80 },
              ],
              updatedAt: 1,
            },
            projection: {} as never,
            createdAt: 1,
            lastUsedAt: 1,
            lastRefreshedAt: 1,
          } as never,
          privacyMode: false,
          nowMs: Date.now(),
        }}
      />,
    );
    expect(screen.getByText("资源分项明细 (2)")).toBeTruthy();
    expect(screen.getByText("Vibe Credits")).toBeTruthy();
  });

  it("renders KiroAccountCard credits, Bonus/Trial progress, reauth CTA, and privacy masking", () => {
    const onReauth = vi.fn();
    const onSwitch = vi.fn();
    const onRefresh = vi.fn();
    const ctx: PlatformCardRenderContext<KiroPayload, KiroQuota> = {
      account: {
        id: "kiro-act-1",
        platform: "kiro",
        identity: "kiro@example.com",
        priority: 1,
        status: "active",
        requiresReauth: true,
        reauthReason: "RefreshToken 已失效",
        hasCredentials: true,
        payload: { loginProvider: "AWS IdC", authMethod: "IdC", idcRegion: "us-east-1" },
        quota: {
          planName: "Kiro Pro",
          creditsTotal: 1000,
          creditsUsed: 200,
          creditsRemaining: 800,
          remainingPercent: 80,
          hasCredits: true,
          hasBonus: true,
          bonusTotal: 500,
          bonusRemaining: 400,
          bonusExpireDays: 14,
          updatedAt: 1_700_000_000_000,
        },
        projection: {
          id: "kiro-act-1",
          platform: "kiro",
          title: "kiro@example.com",
          planLabel: "KIRO PRO",
          tierKey: "PRO",
          health: "abnormal",
          score: 0,
          remainingPct: 80,
          primaryMetric: "80%",
          searchHaystack: "kiro@example.com",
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
      onSwitch,
      onRefresh,
      onReauth,
      onDelete: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenLaunch: vi.fn(),
      onCopyIdentity: vi.fn(),
    };

    render(<KiroAccountCard ctx={ctx} />);
    const card = screen.getByTestId("kiro-card-kiro-act-1");
    expect(card.textContent).toContain("KIRO PRO");
    expect(card.textContent).toContain("Prompt Credits");
    expect(card.textContent).toContain("80%");
    expect(card.textContent).toContain("Bonus / Trial (14天)");
    expect(card.textContent).toContain("RefreshToken 已失效");
    expect(card.textContent).not.toContain("kiro@example.com");

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "切号" }));
    expect(onSwitch).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "刷新配额" }));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it("renders banned KiroAccountCard with suspended banner and disables switching", () => {
    const ctx: PlatformCardRenderContext<KiroPayload, KiroQuota> = {
      account: {
        id: "kiro-ban-1",
        platform: "kiro",
        identity: "banned@example.com",
        priority: 1,
        status: "banned",
        requiresReauth: false,
        hasCredentials: true,
        payload: {
          loginProvider: "Google",
          authMethod: "social",
          statusReason: "TemporarilySuspended by AWS",
        },
        quota: {
          planName: "FREE",
          creditsTotal: 50,
          creditsUsed: 50,
          creditsRemaining: 0,
          remainingPercent: 0,
          hasCredits: true,
          updatedAt: 1_700_000_000_000,
        },
        projection: {
          id: "kiro-ban-1",
          platform: "kiro",
          title: "banned@example.com",
          planLabel: "FREE",
          tierKey: "FREE",
          health: "abnormal",
          score: 0,
          remainingPct: 0,
          primaryMetric: "0%",
          searchHaystack: "banned@example.com",
          canRefresh: true,
          canSwitch: false,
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
    };

    render(<KiroAccountCard ctx={ctx} />);
    const bannedBanner = screen.getByTestId("kiro-banned-kiro-ban-1");
    expect(bannedBanner.textContent).toContain("TemporarilySuspended by AWS");
    expect(screen.getByTestId("kiro-card-kiro-ban-1").textContent).toContain("已暂停");
    const switchBtn = screen.getByRole("button", { name: "切号" }) as HTMLButtonElement;
    expect(switchBtn.disabled).toBe(true);
  });
});
