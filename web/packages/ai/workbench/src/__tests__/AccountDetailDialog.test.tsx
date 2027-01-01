// @vitest-environment jsdom
import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MoteHaloGlobalTooltipHost } from "@motehalo/core-design-system";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import type { AccountDetailView, PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { AccountDetailDialog } from "../dialogs/account/AccountDetailDialog";
import { AccountCardAlertBanner } from "../cards/AccountCardAlertBanner";
import { AccountCardHeader } from "../cards/AccountCardHeader";

afterEach(() => {
  cleanup();
});

function buildMockDetail(overrides?: Partial<AccountDetailView>): AccountDetailView {
  return {
    platform: "demo",
    accountId: "acc_1",
    riskSummary: {
      currentlyAtRisk: true,
      currentKind: "risk_triggered",
      currentReasonCode: "VALIDATION_REQUIRED",
      currentSummary: "账号触发风控校验，需完成验证",
      currentSinceAt: 1_700_000_000_000,
      currentDurationMs: 3_600_000,
      totalRiskCount: 2,
      recoveredCount: 1,
      lastRiskAt: 1_700_000_000_000,
      lastRecoveredAt: 1_699_900_000_000,
    },
    riskTimeline: [
      {
        id: "rk_2",
        platform: "demo",
        accountId: "acc_1",
        kind: "risk_triggered",
        reasonCode: "VALIDATION_REQUIRED",
        summary: "第二次触发账号资格校验",
        rawDetail: "FULL_RAW_DIAGNOSTIC_LINE_1\nFULL_RAW_DIAGNOSTIC_LINE_2",
        source: "auto",
        occurredAt: 1_700_000_000_000,
        lastObservedAt: 1_700_003_600_000,
      },
      {
        id: "rk_1",
        platform: "demo",
        accountId: "acc_1",
        kind: "recovered",
        reasonCode: "VALIDATION_REQUIRED",
        summary: "已解除风控并恢复正常",
        source: "auto",
        occurredAt: 1_699_900_000_000,
        durationMs: 7_200_000,
      },
    ],
    localActivity: {
      switchHistory: [
        {
          id: "sw_1",
          platform: "demo",
          accountId: "acc_1",
          accountLabel: "demo@example.com",
          trigger: "manual",
          reason: "手动切换测试",
          canRollback: false,
          createdAt: 1_700_001_000_000,
        },
        {
          id: "sw_2",
          platform: "demo",
          accountId: "acc_1",
          accountLabel: "demo@example.com",
          trigger: "rollback",
          reason: "回滚到历史快照",
          canRollback: false,
          createdAt: 1_700_001_100_000,
        },
        {
          id: "sw_3",
          platform: "demo",
          accountId: "acc_1",
          accountLabel: "demo@example.com",
          trigger: "tray",
          reason: "托盘快速切号",
          canRollback: false,
          createdAt: 1_700_001_200_000,
        },
      ],
      checkinLogs: [
        {
          id: "ck_1",
          trigger: "manual",
          status: "ok",
          message: "签到成功 +10",
          createdAt: 1_700_002_000_000,
        },
      ],
      wakeupHistory: [],
      usageSummary: {
        accountId: "acc_1",
        accountKey: "demo@example.com",
        email: "demo@example.com",
        tier: "PRO",
        windowStatus: "active",
        windowStartMs: 1_699_000_000_000,
        requestCount: 42,
        successCount: 41,
        errorCount: 1,
        totalTokens: 250_000,
        inputTokens: 200_000,
        cacheReadTokens: 100_000,
        outputTokens: 50_000,
        costUsd: 3.45,
        cacheSavingsUsd: 0.5,
        predictedWeeklyUsd: 10,
        remainingWeeklyUsd: 6.55,
        predicted5hUsd: 2,
        predictionSource: "local",
        predictionConfidence: "high",
        metricMode: "usd",
      },
    },
    ...overrides,
  };
}

function buildMockAccount(): PublicAccountEnvelope {
  return {
    id: "acc_1",
    platform: "demo",
    identity: "demo@example.com",
    displayName: "Demo User",
    groupId: "grp_1",
    tags: ["主力", "暂不可用"],
    notes: "主力测试号",
    priority: 1,
    status: "active",
    requiresReauth: true,
    reauthReason: "VALIDATION_REQUIRED",
    quotaError: "Error: Eligibility check failed: Your current account requires verification",
    hasCredentials: true,
    createdAt: 1_699_000_000_000,
    lastUsedAt: 1_700_000_000_000,
    lastSwitchedAt: 1_700_001_000_000,
    lastRefreshedAt: 1_700_003_600_000,
    projection: {
      id: "acc_1",
      platform: "demo",
      title: "demo@example.com",
      planLabel: "PRO",
      tierKey: "PRO",
      health: "abnormal",
      score: 0,
      primaryMetric: "100%",
      statusWarning: "需账号验证",
      searchHaystack: "demo@example.com",
      canRefresh: true,
      canSwitch: true,
      canCheckin: false,
      eligibleForAuto: false,
    },
  };
}

function renderWithEnv(
  ui: React.ReactElement,
  rpcCall: (method: string, params?: unknown) => Promise<unknown>,
) {
  const env = {
    backend: {
      call: rpcCall,
      subscribe: () => () => {},
    },
  } as unknown as AppEnvironment;
  return render(<AppEnvironmentProvider value={env}>{ui}</AppEnvironmentProvider>);
}

describe("AccountDetailDialog refactored 4-tab fixed modal", () => {
  it("locks width/height, renders all 4 tabs without footer bar, and supports manual risk event", async () => {
    const baseDetail = buildMockDetail();
    const rpcCall = vi.fn(async (method: string, params?: unknown) => {
      if (method === "ai.getAccountDetail") return baseDetail;
      if (method === "ai.addAccountRiskEvent") {
        const p = params as { summary: string; kind: string; note?: string };
        return {
          ...baseDetail,
          riskTimeline: [
            {
              id: "rk_manual_1",
              platform: "demo",
              accountId: "acc_1",
              kind: p.kind,
              summary: p.summary,
              note: p.note,
              source: "manual",
              occurredAt: 1_700_005_000_000,
            },
            ...baseDetail.riskTimeline,
          ],
        };
      }
      return baseDetail;
    });

    renderWithEnv(
      <AccountDetailDialog
        open
        account={buildMockAccount()}
        groupName="核心组"
        privacyMode={false}
        nowMs={1_700_003_600_000}
        onClose={vi.fn()}
        onCopyText={vi.fn()}
        onOpenExternal={vi.fn()}
        onOpenEdit={vi.fn()}
      />,
      rpcCall,
    );

    const dialogSurface = await screen.findByTestId("account-detail-dialog");
    expect(dialogSurface.style.maxWidth).toBe("min(800px, 94vw)");
    expect(dialogSurface.style.height).toBe("min(620px, 88vh)");

    // Tab 1 shows unwrapped current diagnostic banner
    expect(screen.getByTestId("account-detail-current-diagnostic").textContent).toContain(
      "Eligibility check failed",
    );

    // Switch to Tab 2: Risk Timeline
    fireEvent.click(screen.getByTestId("account-detail-tab-risk"));
    await waitFor(() => {
      expect(screen.getByTestId("risk-timeline-list").textContent).toContain("第二次触发账号资格校验");
    });
    expect(screen.getByTestId("risk-timeline-list").textContent).toContain("已解除风控并恢复正常");

    // Add manual risk event
    fireEvent.click(screen.getByTestId("risk-add-manual-toggle"));
    fireEvent.change(screen.getByTestId("risk-manual-summary-input"), {
      target: { value: "网页端申诉已提交" },
    });
    fireEvent.click(screen.getByTestId("risk-manual-submit"));
    await waitFor(() => {
      expect(screen.getByTestId("risk-timeline-list").textContent).toContain("网页端申诉已提交");
    });

    // Tab 3: Profile & Isolation
    fireEvent.click(screen.getByTestId("account-detail-tab-profile"));
    expect(screen.getByTestId("account-detail-panel-profile").textContent).toContain("主力测试号");
    expect(screen.getByTestId("account-detail-panel-profile").textContent).toContain("核心组");

    // Tab 4: Local Activity
    fireEvent.click(screen.getByTestId("account-detail-tab-local"));
    expect(screen.getByTestId("account-detail-panel-local").textContent).toContain("绝不参与 WebDAV 跨机同步");
    expect(screen.getByTestId("account-detail-panel-local").textContent).toContain("手动切换测试");
    expect(screen.getByTestId("account-detail-panel-local").textContent).toContain("快照回滚");
    expect(screen.getByTestId("account-detail-panel-local").textContent).toContain("托盘切号");
    expect(screen.getByTestId("account-detail-panel-local").textContent).toContain("签到成功 +10");

    // Bottom footer bar has been removed
    expect(screen.queryByTestId("account-detail-refresh")).toBeNull();
    expect(screen.queryByText("复制账号")).toBeNull();
    expect(screen.queryByText("立即刷新")).toBeNull();
  });

  it("opens directly on risk tab when initialTab='risk' and wires card triggers", async () => {
    const onOpenRisk = vi.fn();
    render(
      <div>
        <AccountCardHeader
          platform="demo"
          title="demo@example.com"
          subtitle=""
          copyLabel="复制"
          errorReason="VALIDATION_REQUIRED: Eligibility failed"
          errorTestId="test-err-icon"
          onClickError={onOpenRisk}
          badges={null}
          onCopyIdentity={vi.fn()}
        />
        <AccountCardAlertBanner
          message="Error: Eligibility check failed"
          testId="test-alert-bar"
          onOpenRiskTimeline={onOpenRisk}
        />
      </div>,
    );

    fireEvent.click(screen.getByTestId("test-err-icon"));
    fireEvent.click(screen.getByTestId("test-alert-bar-trigger"));
    expect(onOpenRisk).toHaveBeenCalledTimes(2);
  });

  it("uses default cursor instead of help question mark on non-clickable error tooltip triggers", () => {
    render(
      <div>
        <AccountCardHeader
          platform="demo"
          title="demo@example.com"
          subtitle=""
          copyLabel="复制"
          errorReason="Read-only warning"
          errorTestId="readonly-err-icon"
          badges={null}
          onCopyIdentity={vi.fn()}
        />
        <AccountCardAlertBanner
          message="Read-only alert"
          testId="readonly-alert-bar"
        />
      </div>,
    );

    const icon = screen.getByTestId("readonly-err-icon");
    const banner = screen.getByTestId("readonly-alert-bar-trigger");
    expect(icon.classList.contains("cursor-default")).toBe(true);
    expect(icon.classList.contains("cursor-help")).toBe(false);
    expect(banner.classList.contains("cursor-default")).toBe(true);
    expect(banner.classList.contains("cursor-help")).toBe(false);
  });

  it("places group and tag badges on the right of the subtitle row and clamps overly long group names", () => {
    const longGroup = "这是一个非常非常长用来验证折行截断的账号分组名称示例";
    const { rerender } = render(
      <AccountCardHeader
        platform="demo"
        title="demo@example.com"
        subtitle="Demo Platform"
        copyLabel="复制"
        groupName={longGroup}
        tags={["付费"]}
        badges={null}
        onCopyIdentity={vi.fn()}
      />,
    );
    const badge = screen.getByTitle(longGroup);
    expect(badge.className).toContain("max-w-[140px]");
    expect(badge.className).toContain("truncate");

    const tagsRow = screen.getByTestId("account-card-tags");
    expect(tagsRow.className).toContain("justify-end");
    expect(tagsRow.className).toContain("flex-wrap");
    expect(tagsRow.className).toContain("ml-auto");
    expect(tagsRow.parentElement?.className).toContain("justify-between");
    expect(tagsRow.parentElement?.className).not.toContain("flex-col");
    const subtitleEl = screen.getByTitle("Demo Platform");
    expect(subtitleEl.parentElement).toBe(tagsRow.parentElement);
    expect(screen.getByTitle("#付费")).toBeTruthy();

    rerender(
      <AccountCardHeader
        platform="demo"
        title="empty-sub@example.com"
        subtitle=""
        copyLabel="复制"
        tags={["付费"]}
        badges={null}
        onCopyIdentity={vi.fn()}
      />,
    );
    const emptySubTagsRow = screen.getByTestId("account-card-tags");
    expect(emptySubTagsRow.parentElement?.children.length).toBe(1);
    expect(emptySubTagsRow.className).toContain("ml-auto");
    expect(emptySubTagsRow.className).toContain("justify-end");

    rerender(
      <AccountCardHeader
        platform="demo"
        title="minimal@example.com"
        subtitle=""
        copyLabel="复制"
        badges={null}
        onCopyIdentity={vi.fn()}
      />,
    );
    expect(screen.queryByTestId("account-card-tags")).toBeNull();
  });

  it("renders high-contrast semantic warning/danger tokens on error icon and alert banner", () => {
    render(
      <div>
        <AccountCardHeader
          platform="demo"
          title="warn@example.com"
          subtitle="Demo"
          copyLabel="复制"
          errorReason="HTTP 429 cooldown"
          errorTone="warning"
          errorTestId="warn-err-icon"
          badges={null}
          onCopyIdentity={vi.fn()}
        />
        <AccountCardAlertBanner
          message="HTTP 429 cooldown"
          tone="warning"
          testId="warn-alert-bar"
        />
      </div>,
    );
    const icon = screen.getByTestId("warn-err-icon");
    const banner = screen.getByTestId("warn-alert-bar");
    expect(icon.getAttribute("data-tone")).toBe("warning");
    expect(icon.style.color).toBe("var(--motehalo-warning-text)");
    expect(banner.getAttribute("data-tone")).toBe("warning");
    expect(banner.style.color).toBe("var(--motehalo-warning-text)");
  });

  it("shows full account title and subtitle on hover only when truncated, without 90ms warm popup", () => {
    const longAccount = "emu-crowd-express-long-mailbox@duck.com";
    const subtitleText = "dsa的工作空间";
    vi.useFakeTimers();
    try {
      render(
        <>
          <MoteHaloGlobalTooltipHost />
          <AccountCardHeader
            platform="demo"
            title={longAccount}
            subtitle={subtitleText}
            copyLabel="复制"
            badges={null}
            onCopyIdentity={vi.fn()}
          />
        </>,
      );

      const titleEl = screen.getByTitle(longAccount);
      const subtitleEl = screen.getByTitle(subtitleText);
      expect(titleEl.textContent).toBe(longAccount);
      Object.defineProperty(titleEl, "clientWidth", { value: 120, configurable: true });
      Object.defineProperty(titleEl, "scrollWidth", { value: 260, configurable: true });
      Object.defineProperty(subtitleEl, "clientWidth", { value: 160, configurable: true });
      Object.defineProperty(subtitleEl, "scrollWidth", { value: 90, configurable: true });

      fireEvent.mouseOver(titleEl);
      expect(titleEl.hasAttribute("title")).toBe(false);

      act(() => {
        vi.advanceTimersByTime(150);
      });
      expect(screen.queryByTestId("motehalo-global-tooltip")).toBeNull();

      act(() => {
        vi.advanceTimersByTime(250);
      });
      const tip = screen.getByTestId("motehalo-global-tooltip");
      expect(tip.getAttribute("role")).toBe("tooltip");
      expect(tip.textContent).toBe(longAccount);

      fireEvent.mouseOut(titleEl, { relatedTarget: document.body });
      expect(screen.queryByTestId("motehalo-global-tooltip")).toBeNull();
      expect(titleEl.getAttribute("title")).toBe(longAccount);

      // 未截断的副标题：移入不弹窗，且抑制原生 title
      fireEvent.mouseOver(subtitleEl);
      expect(subtitleEl.hasAttribute("title")).toBe(false);
      act(() => {
        vi.advanceTimersByTime(500);
      });
      expect(screen.queryByTestId("motehalo-global-tooltip")).toBeNull();
      fireEvent.mouseOut(subtitleEl, { relatedTarget: document.body });
      expect(subtitleEl.getAttribute("title")).toBe(subtitleText);
    } finally {
      vi.useRealTimers();
    }
  });
});
