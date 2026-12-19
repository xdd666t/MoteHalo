import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { workbuddyAIPlugin, workbuddyFeatureManifest } from "../index";
import { WorkBuddyAccountCard } from "../WorkBuddyAccountCard";
import { WorkBuddyDetailBody } from "../WorkBuddyDetailBody";
import type { WorkBuddyPayload, WorkBuddyQuota } from "../types";

afterEach(() => {
  cleanup();
});

function makeWorkBuddyCtx(
  overrides: Partial<PlatformCardRenderContext<WorkBuddyPayload, WorkBuddyQuota>> = {},
): PlatformCardRenderContext<WorkBuddyPayload, WorkBuddyQuota> {
  return {
    account: {
      id: "wb-1",
      platform: "workbuddy",
      identity: "dev@workbuddy.cn",
      displayName: "WBDev",
      partitionKey: "cn",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        partition: "cn",
        uid: "u_wb_1",
        nickname: "WBDev",
        enterpriseName: "Acme Corp",
        checkin: { checkedInToday: false, active: true, streakDays: 3 },
      },
      quota: {
        planLabel: "PRO",
        planBadge: "PRO",
        totalLeft: 640,
        hasTotalLeft: true,
        expiring24h: 40,
        dosageNormal: true,
        groups: [
          { kind: "planBase", label: "套餐基础", left: 600, used: 400, total: 1000, remainPct: 60 },
          { kind: "benefit", label: "奖励权益", left: 40, used: 60, total: 100, remainPct: 40, expiring: true, timeMs: 1_700_040_000_000 },
        ],
        packages: [
          { id: "p1", packageCode: "WB_PRO", groupKind: "planBase", name: "月度专业包", total: 1000, used: 400, left: 600 },
          { id: "p2", packageCode: "WB_ACT", groupKind: "benefit", name: "签到激励包", total: 100, used: 60, left: 40, expireAt: 1_700_040_000_000 },
        ],
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "wb-1",
        platform: "workbuddy",
        title: "WBDev",
        planLabel: "PRO",
        tierKey: "PRO",
        partitionKey: "cn",
        health: "healthy",
        score: 640,
        remainingPct: 60,
        primaryMetric: "640",
        searchHaystack: "dev@workbuddy.cn",
        canRefresh: true,
        canSwitch: true,
        canCheckin: true,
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

describe("@motehalo/feature-workbuddy-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(workbuddyFeatureManifest.id).toBe("workbuddy");
    expect(workbuddyAIPlugin.id).toBe("workbuddy");
    expect(typeof workbuddyAIPlugin.renderAccountCard).toBe("function");
    expect(typeof workbuddyAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders WorkBuddyAccountCard total credits, 24h expiry badge, groups, and opens detail modal on click", () => {
    const onOpenDetail = vi.fn();
    const onReauth = vi.fn();
    const base = makeWorkBuddyCtx({ onOpenDetail, onReauth });
    const ctx: PlatformCardRenderContext<WorkBuddyPayload, WorkBuddyQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "WorkBuddy 登录已过期",
      },
    };
    render(<WorkBuddyAccountCard ctx={ctx} />);

    const card = screen.getByTestId("wb-card-wb-1");
    expect(card.textContent).toContain("WBDev");
    expect(card.textContent).toContain("640");
    expect(card.textContent).toContain("24h 到期");
    expect(card.textContent).toContain("临期");
    expect(card.textContent).toContain("WorkBuddy 登录已过期");

    fireEvent.click(screen.getByRole("button", { name: /查看 2 个积分包/ }));
    expect(onOpenDetail).toHaveBeenCalledWith();

    fireEvent.click(screen.getByRole("button", { name: "重新登录" }));
    expect(onReauth).toHaveBeenCalledTimes(1);
  });

  it("renders WorkBuddyDetailBody package list and handles empty packages state", () => {
    const detailCtx: PlatformDetailRenderContext<WorkBuddyPayload, WorkBuddyQuota> = {
      account: makeWorkBuddyCtx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
    };
    render(<WorkBuddyDetailBody ctx={detailCtx} />);
    expect(screen.getByText("活跃积分包明细 (2)")).toBeTruthy();
    expect(screen.getByText("月度专业包")).toBeTruthy();
    expect(screen.getByText("签到激励包")).toBeTruthy();
    cleanup();

    const emptyAcc = {
      ...makeWorkBuddyCtx().account,
      quota: { planLabel: "FREE", planBadge: "FREE", dosageNormal: true, totalLeft: 0, hasTotalLeft: false, packages: [], updatedAt: 1 },
    };
    render(<WorkBuddyDetailBody ctx={{ account: emptyAcc, privacyMode: false, nowMs: 1_700_000_000_000 }} />);
    expect(screen.getByText(/暂无活跃积分包明细/)).toBeTruthy();
  });
});
