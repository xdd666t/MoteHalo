import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { PlatformCardRenderContext, PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import { qoderAIPlugin, qoderFeatureManifest } from "../index";
import { QoderAccountCard } from "../QoderAccountCard";
import { QoderDetailBody } from "../QoderDetailBody";
import type { QoderPayload, QoderQuota } from "../types";

afterEach(() => {
  cleanup();
});

function makeQoderCtx(
  overrides: Partial<PlatformCardRenderContext<QoderPayload, QoderQuota>> = {},
): PlatformCardRenderContext<QoderPayload, QoderQuota> {
  return {
    account: {
      id: "qd-1",
      platform: "qoder",
      identity: "dev@qoder.cn",
      displayName: "QoderCNDev",
      partitionKey: "qoder_cn",
      priority: 1,
      status: "active",
      requiresReauth: false,
      hasCredentials: true,
      payload: {
        channel: "qoder_cn",
        userId: "u_qd_1",
        displayName: "QoderCNDev",
        planType: "PRO",
        checkin: { checkedInToday: false, active: true, amount: 50, lastMessage: "可签到" },
      },
      quota: {
        planTag: "PRO",
        isEnterpriseManaged: true,
        userQuota: { used: 300, total: 1000, remaining: 700, percentage: 30, present: true },
        addOnQuota: { used: 50, total: 200, remaining: 150, percentage: 25, present: true },
        totalUsagePercent: 30,
        remainingPercent: 70,
        hasUsage: true,
        detailUrl: "https://qoder.cn/billing",
        expiresAt: 2_000_000_000_000,
        updatedAt: 1_700_000_000_000,
      },
      projection: {
        id: "qd-1",
        platform: "qoder",
        title: "QoderCNDev",
        planLabel: "PRO",
        tierKey: "PRO",
        partitionKey: "qoder_cn",
        health: "healthy",
        score: 70,
        remainingPct: 70,
        primaryMetric: "70%",
        searchHaystack: "dev@qoder.cn",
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

describe("@motehalo/feature-qoder-ui", () => {
  it("exports autonomous manifest and AI platform plugin", () => {
    expect(qoderFeatureManifest.id).toBe("qoder");
    expect(qoderAIPlugin.id).toBe("qoder");
    expect(typeof qoderAIPlugin.renderAccountCard).toBe("function");
    expect(typeof qoderAIPlugin.renderDetailBody).toBe("function");
  });

  it("renders QoderAccountCard CN enterprise quota, checkin button, and reauth banner interactions", () => {
    const onCheckin = vi.fn();
    const onReauth = vi.fn();
    const base = makeQoderCtx({ onCheckin, onReauth });
    const ctx: PlatformCardRenderContext<QoderPayload, QoderQuota> = {
      ...base,
      account: {
        ...base.account,
        requiresReauth: true,
        reauthReason: "Qoder RefreshToken 已失效",
      },
    };
    render(<QoderAccountCard ctx={ctx} />);

    const card = screen.getByTestId("qoder-card-qd-1");
    expect(card.textContent).toContain("QoderCNDev");
    expect(card.textContent).toContain("企业托管");
    expect(card.textContent).toContain("70%");
    expect(card.textContent).toContain("渠道隔离：仅作用于国内端");
    expect(card.textContent).toContain("Qoder RefreshToken 已失效");

    fireEvent.click(screen.getByTestId("qoder-more-qd-1"));
    fireEvent.click(screen.getByTestId("qoder-checkin-qd-1"));
    expect(onCheckin).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "重新登录" }));
    expect(onReauth).toHaveBeenCalledTimes(1);
  });

  it("renders QoderDetailBody buckets and triggers external billing link", () => {
    const onOpenExternal = vi.fn();
    const detailCtx: PlatformDetailRenderContext<QoderPayload, QoderQuota> = {
      account: makeQoderCtx().account,
      privacyMode: false,
      nowMs: 1_700_000_000_000,
      onOpenExternal,
    };
    render(<QoderDetailBody ctx={detailCtx} />);
    expect(screen.getByText("套餐积分桶")).toBeTruthy();
    expect(screen.getByText("加量包积分桶")).toBeTruthy();
    expect(screen.getByText("Qoder CN 活动签到")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /配额详情页/ }));
    expect(onOpenExternal).toHaveBeenCalledWith("https://qoder.cn/billing");
  });
});
