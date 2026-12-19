import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import { formatShortDateTime, type PlatformCardRenderContext } from "@motehalo/ai-sdk";
import { CodexAccountCard } from "../components/CodexAccountCard";
import type { CodexPayload, CodexQuota } from "../types";

afterEach(cleanup);
const nowMs = Date.parse("2026-12-12T04:00:00Z");
const hour = 3_600_000;
const credit = { grantedAt: nowMs - hour, expiresAt: nowMs + 10 * hour };

function card(id: string, quota: Partial<CodexQuota> = {}, payload: CodexPayload = {}) {
  const ctx: PlatformCardRenderContext<CodexPayload, CodexQuota> = {
    account: {
      id, platform: "codex", identity: id + "@example.com", priority: 0,
      requiresReauth: false, hasCredentials: true,
      createdAt: nowMs, lastUsedAt: nowMs, lastRefreshedAt: nowMs,
      projection: {
        id, platform: "codex", title: id, planLabel: "TEAM", tierKey: "TEAM",
        health: "healthy", score: 80, primaryMetric: "5h", searchHaystack: id,
        canRefresh: true, canSwitch: true, canCheckin: false, eligibleForAuto: true,
      },
      payload: { authMode: "oauth", ...payload },
      quota: {
        hourlyPresent: true, hourlyPercentage: 50, hourlyResetAt: nowMs + hour,
        weeklyPresent: true, weeklyPercentage: 90, weeklyResetAt: nowMs + 48 * hour,
        resetCreditsAvailable: 1, updatedAt: nowMs, ...quota,
      },
    },
    nowMs, isActive: false, isSelected: false, isBusy: false, isRecommended: false,
    privacyMode: true, sortable: true,
    onToggleSelect: vi.fn(), onSwitch: vi.fn(), onRefresh: vi.fn(),
    onDelete: vi.fn(), onOpenDetail: vi.fn(), onOpenMeta: vi.fn(), onOpenLaunch: vi.fn(),
  };
  return ctx;
}

function mount(remote: ReturnType<typeof vi.fn>, ...cards: ReturnType<typeof card>[]) {
  mountWithCache(null, remote, ...cards);
}

function mountWithCache(cache: unknown, remote: ReturnType<typeof vi.fn>, ...cards: ReturnType<typeof card>[]) {
  const call = (method: string, params: unknown) => method === "codex.cachedResetTimes" ? Promise.resolve(cache) : remote(method, params);
  const backend = { call } as unknown as BackendClient;
  const traceManager = {} as OperationTraceManager;
  render(
    <AppEnvironmentProvider value={{ backend, traceManager }}>
      {cards.map((ctx) => <CodexAccountCard key={ctx.account.id} ctx={ctx} />)}
    </AppEnvironmentProvider>,
  );
}

function open(id: string) {
  const el = screen.getByTestId("codex-card-" + id);
  fireEvent.click(within(el).getByRole("button", { name: /可重置次数/ }));
  return within(screen.getByRole("dialog", { name: "重置时间" }));
}

it("opens locally, respects privacy, and queries only the chosen account on explicit request", async () => {
  const call = vi.fn().mockResolvedValue({ availableCount: 1, credits: [credit], checkedAt: nowMs });
  const first = card("alpha");
  mount(call, first, card("beta"));
  const dialog = open("alpha");
  expect(dialog.getByText("al***@example.com")).toBeTruthy();
  expect(dialog.getByText(formatShortDateTime(nowMs + hour))).toBeTruthy();
  expect(dialog.getByText(formatShortDateTime(nowMs + 48 * hour))).toBeTruthy();
  expect(call).not.toHaveBeenCalled();
  fireEvent.click(dialog.getByRole("button", { name: "查询有效期" }));
  expect(await dialog.findByText(formatShortDateTime(credit.expiresAt))).toBeTruthy();
  expect(dialog.getByText(formatShortDateTime(credit.grantedAt))).toBeTruthy();
  expect(call).toHaveBeenCalledWith("codex.getResetCreditTimes", { accountId: "alpha" });
  fireEvent.click(dialog.getByLabelText("关闭弹窗"));
  const second = open("beta");
  expect(second.queryByText(formatShortDateTime(credit.expiresAt))).toBeNull();
  fireEvent.click(second.getByLabelText("关闭弹窗"));
  expect(open("alpha").getByText("剩余 10小时")).toBeTruthy();
  expect(call).toHaveBeenCalledTimes(1);
  expect(first.onSwitch).not.toHaveBeenCalled();
  expect(first.onRefresh).not.toHaveBeenCalled();
  expect(first.onToggleSelect).not.toHaveBeenCalled();
});

it("shows local credit dates and handles elapsed and missing windows without querying", () => {
  const call = vi.fn();
  mount(call, card("local", { resetCredits: [credit], hourlyResetAt: nowMs, weeklyPresent: false }));
  const dialog = open("local");
  expect(dialog.getByText("剩余 10小时")).toBeTruthy();
  expect(dialog.getByText("已到重置点 · 待同步")).toBeTruthy();
  expect(dialog.getByText("未提供")).toBeTruthy();
  expect(dialog.queryByText("查询有效期")).toBeNull();
  expect(call).not.toHaveBeenCalled();
});

it("keeps the local dates visible on rate limiting, never retries, and clears stale alert on reopen", async () => {
  const call = vi.fn().mockRejectedValueOnce(new Error("Codex 正在限流，请约 15分钟 后再试"))
    .mockResolvedValueOnce({ availableCount: 1, credits: [credit], checkedAt: nowMs });
  mount(call, card("limited"));
  const dialog = open("limited");
  fireEvent.click(dialog.getByText("查询有效期"));
  expect((await dialog.findByRole("alert")).textContent).toContain("限流");
  expect(dialog.getByText("1小时后重置")).toBeTruthy();
  expect(call).toHaveBeenCalledTimes(1);
  fireEvent.click(dialog.getByLabelText("关闭弹窗"));
  const reopened = open("limited");
  expect(reopened.queryByRole("alert")).toBeNull();
  fireEvent.click(reopened.getByText("查询有效期"));
  expect(await reopened.findByText("剩余 10小时")).toBeTruthy();
  expect(call).toHaveBeenCalledTimes(2);
});

it("suppresses unavailable entries and prevents querying restricted accounts", () => {
  mount(vi.fn(), card("none", { resetCreditsAvailable: 0 }), card("key", {}, { authMode: "apikey" }),
    card("blocked", {}, { deviceRestricted: true }));
  expect(screen.getAllByText(/可重置次数/)).toHaveLength(1);
  expect(open("blocked").queryByText("查询有效期")).toBeNull();
});

it("restores local times, verifies online and only consumes after confirmation", async () => {
  const saved = { checkedAt: nowMs - hour, credits: [credit], availableCount: 1 };
  const call = vi.fn().mockResolvedValueOnce({ ...saved, checkedAt: nowMs, confirmation: "once" })
    .mockResolvedValueOnce({ reset: true });
  const ctx = card("restart");
  mountWithCache(saved, call, ctx);
  const dialog = open("restart");
  fireEvent.click(await dialog.findByRole("button", { name: "手动重置" }));
  const confirm = await screen.findByRole("button", { name: "确认使用 1 次" });
  expect(call).toHaveBeenCalledTimes(1);
  fireEvent.click(confirm);
  expect(call).toHaveBeenLastCalledWith("codex.consumeResetCredit", { accountId: "restart", confirmation: "once" });
  await waitFor(() => expect(ctx.onRefresh).toHaveBeenCalledTimes(1));
});

it("requires another look when the verified expiry changes", async () => {
  const saved = { checkedAt: nowMs - hour, credits: [credit], availableCount: 1 };
  const call = vi.fn().mockResolvedValue({ ...saved, checkedAt: nowMs, confirmation: "new",
    credits: [{ ...credit, expiresAt: nowMs + 2 * hour }] });
  mountWithCache(saved, call, card("changed"));
  const dialog = open("changed");
  fireEvent.click(await dialog.findByRole("button", { name: "手动重置" }));
  expect(await dialog.findByText("剩余 2小时")).toBeTruthy();
  expect(screen.queryByText("确认使用 1 次")).toBeNull();
  expect(call).toHaveBeenCalledTimes(1);
});
