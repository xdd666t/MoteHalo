import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext } from "@motehalo/ai-sdk";
import { codebuddyAIPlugin, codebuddyFeatureManifest } from "../index";
import { CodeBuddyAccountCard } from "../CodeBuddyAccountCard";
import { CodeBuddyDetailBody } from "../CodeBuddyDetailBody";
import type { CodeBuddyPayload, CodeBuddyQuota } from "../types";

afterEach(cleanup);

describe("@motehalo/feature-codebuddy-ui", () => {
  it("exports autonomous dual-partition manifest and AI platform plugin", () => {
    expect(codebuddyFeatureManifest.id).toBe("codebuddy");
    expect(codebuddyFeatureManifest.defaultPinned).toBe(false);
    expect(codebuddyAIPlugin.id).toBe("codebuddy");
    expect(codebuddyAIPlugin.instanceVariantOptions?.length).toBe(3);
    expect(typeof codebuddyAIPlugin.renderAccountCard).toBe("function");
    expect(typeof codebuddyAIPlugin.renderToolbarAfterFilterExtra).toBe("function");
    expect(typeof codebuddyAIPlugin.renderPlatformToolbarExtra).toBe("function");
  });

  it("renders v5.9 credit groups, expiring24h, and dosage warning in CodeBuddyDetailBody", () => {
    render(
      <CodeBuddyDetailBody
        ctx={{
          account: {
            id: "cb-1",
            platform: "codebuddy",
            partitionKey: "codebuddy_cn",
            identity: "cb@example.com",
            priority: 1,
            requiresReauth: false,
            hasCredentials: true,
            payload: { partition: "codebuddy_cn", email: "cb@example.com" },
            quota: {
              plan: "PRO",
              totalCredits: 500,
              usedCredits: 100,
              remainingCredits: 400,
              remainingPercent: 80,
              hasUsage: true,
              paymentType: "prepaid",
              dosageNormal: false,
              dosageMessage: "月度额度已触发限速提醒",
              expiring24h: 35,
              groups: [
                { key: "paid", label: "付费资源包", total: 400, used: 50, remaining: 350, percentage: 88 },
                { key: "free", label: "赠送积分", total: 100, used: 50, remaining: 50, percentage: 50 },
              ],
              updatedAt: 1,
            },
            projection: { planLabel: "PRO" } as never,
            createdAt: 1,
            lastUsedAt: 1,
            lastRefreshedAt: 1,
          } as never,
          privacyMode: false,
          nowMs: Date.now(),
        }}
      />,
    );
    expect(screen.getByText("积分分组明细")).toBeTruthy();
    expect(screen.getByText("付费资源包")).toBeTruthy();
    expect(screen.getByText(/月度额度已触发限速提醒/)).toBeTruthy();
    expect(screen.getByText(/24h 内临期：35/)).toBeTruthy();
  });

  it("renders CodeBuddyAccountCard CN partition with 24h expiry, dosage alert, and overflow checkin", () => {
    const onCheckin = vi.fn();
    const onSwitch = vi.fn();
    const onRefresh = vi.fn();
    const ctx: PlatformCardRenderContext<CodeBuddyPayload, CodeBuddyQuota> = {
      account: {
        id: "cb-cn-1",
        platform: "codebuddy",
        partitionKey: "codebuddy_cn",
        identity: "cbcn@tencent.example",
        priority: 1,
        requiresReauth: false,
        hasCredentials: true,
        payload: {
          partition: "codebuddy_cn",
          email: "cbcn@tencent.example",
          nickname: "CNDev",
          checkin: { checkedInToday: false, active: true },
        },
        quota: {
          plan: "PRO",
          totalCredits: 500,
          usedCredits: 100,
          remainingCredits: 400,
          remainingPercent: 80,
          hasUsage: true,
          dosageNormal: false,
          dosageMessage: "月度额度已触发限速提醒",
          expiring24h: 35,
          updatedAt: 1_700_000_000_000,
        },
        projection: {
          id: "cb-cn-1",
          platform: "codebuddy",
          title: "CNDev",
          planLabel: "PRO",
          tierKey: "PRO",
          partitionKey: "codebuddy_cn",
          health: "healthy",
          score: 80,
          remainingPct: 80,
          primaryMetric: "80%",
          searchHaystack: "cbcn@tencent.example",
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
      onSwitch,
      onRefresh,
      onCheckin,
      onDelete: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenLaunch: vi.fn(),
      onCopyIdentity: vi.fn(),
    };

    render(<CodeBuddyAccountCard ctx={ctx} />);
    const card = screen.getByTestId("codebuddy-card-cb-cn-1");
    expect(card.textContent).toContain("24h临期 35");
    expect(card.textContent).toContain("400 / 500 (80%)");
    expect(card.textContent).toContain("CN 今日未签");
    expect(card.textContent).toContain("月度额度已触发限速提醒");

    fireEvent.click(screen.getByTestId("codebuddy-more-cb-cn-1"));
    fireEvent.click(screen.getByTestId("codebuddy-checkin-cb-cn-1"));
    expect(onCheckin).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "切号" }));
    expect(onSwitch).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "刷新配额" }));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it("isolates Global partition without checkin action, shows reauth CTA, and respects privacy mode", () => {
    const onReauth = vi.fn();
    const ctx: PlatformCardRenderContext<CodeBuddyPayload, CodeBuddyQuota> = {
      account: {
        id: "cb-intl-1",
        platform: "codebuddy",
        partitionKey: "codebuddy_intl",
        identity: "global@codebuddy.example",
        priority: 1,
        requiresReauth: true,
        reauthReason: "Global 会话过期",
        hasCredentials: true,
        payload: {
          partition: "codebuddy_intl",
          email: "global@codebuddy.example",
        },
        quota: {
          plan: "PRO",
          totalCredits: 200,
          usedCredits: 50,
          remainingCredits: 150,
          remainingPercent: 75,
          hasUsage: true,
          updatedAt: 1_700_000_000_000,
        },
        projection: {
          id: "cb-intl-1",
          platform: "codebuddy",
          title: "global@codebuddy.example",
          planLabel: "PRO",
          tierKey: "PRO",
          partitionKey: "codebuddy_intl",
          health: "abnormal",
          score: 0,
          remainingPct: 75,
          primaryMetric: "75%",
          searchHaystack: "global@codebuddy.example",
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
      onRefresh: vi.fn(),
      onCheckin: vi.fn(),
      onReauth,
      onDelete: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenLaunch: vi.fn(),
      onCopyIdentity: vi.fn(),
    };

    render(<CodeBuddyAccountCard ctx={ctx} />);
    const card = screen.getByTestId("codebuddy-card-cb-intl-1");
    expect(card.textContent).toContain("国际版独立隔离");
    expect(card.textContent).toContain("Global 会话过期");
    expect(card.textContent).not.toContain("global@codebuddy.example");

    fireEvent.click(screen.getByRole("button", { name: "重新授权" }));
    expect(onReauth).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTestId("codebuddy-more-cb-intl-1"));
    expect(screen.queryByTestId("codebuddy-checkin-cb-intl-1")).toBeNull();
  });
});
