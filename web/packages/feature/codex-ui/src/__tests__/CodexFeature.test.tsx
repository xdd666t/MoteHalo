import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import type { PlatformCardRenderContext, PlatformSnapshot } from "@motehalo/ai-sdk";
import { AIStoreBoundary } from "@motehalo/ai-workbench";
import { codexAIPlugin, codexFeatureManifest } from "../index";
import { CodexAccountCard } from "../components/CodexAccountCard";
import { CodexDetailBody } from "../components/CodexDetailBody";
import { ActiveCodexSummary, FloatingCodexBody } from "../CodexOverviewAndFloating";
import { buildCodexOAuthCandidates } from "../components/CodexOAuthBindingPicker";
import { CodexSessionRepairModal } from "../components/CodexSessionRepairModal";
import { CodexRefreshStrategyExtra } from "../CodexRefreshStrategyExtra";
import { CodexWakeupToolbarExtra } from "../wakeup/CodexWakeupToolbarExtra";
import { getCodexSubscriptionInfo, getCodexWindowLabels } from "../codexHelpers";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";

afterEach(() => {
  cleanup();
});

describe("@motehalo/feature-codex-ui", () => {
  it("exports autonomous manifest and aligned AI platform plugin metadata", () => {
    expect(codexFeatureManifest.id).toBe("codex");
    expect(codexAIPlugin.id).toBe("codex");
    expect(typeof codexAIPlugin.renderAccountCard).toBe("function");
    expect(typeof codexAIPlugin.renderImportTab).toBe("function");
    expect(typeof codexAIPlugin.renderAutoGuardSection).toBe("function");
    expect(typeof codexAIPlugin.renderRefreshStrategyExtra).toBe("function");
    expect(codexAIPlugin.tierFilterOptions?.map((o) => o.value)).toEqual([
      "PRO",
      "ENTERPRISE",
      "FREE",
      "API_KEY",
    ]);
  });

  it("renders Codex plan filter pills and smart refresh thresholds with 90s floor clamp", () => {
    const onChange = vi.fn();
    render(<CodexRefreshStrategyExtra settings={{}} onChange={onChange} />);

    fireEvent.click(screen.getByTestId("qrs-plan-PRO"));
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ refreshPlanFilter: ["PRO"] }),
    );

    expect(screen.getByTestId("codex-smart-refresh-card")).toBeTruthy();
    fireEvent.change(screen.getByTestId("qrs-codex-cooldown"), { target: { value: "30" } });
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        smartRefresh: expect.objectContaining({ minCooldownSeconds: 90 }),
      }),
      true,
    );
  });

  it("computes subscription countdown tones and labels across active, warning, <24h, >99d and expired states", () => {
    const nowMs = Date.parse("2026-12-07T06:00:00Z");

    const active = getCodexSubscriptionInfo("2027-01-02T04:29:00Z", nowMs);
    expect(active?.tone).toBe("active");
    expect(active?.shortLabel).toBe("26天");

    const longTerm = getCodexSubscriptionInfo("2027-06-01T00:00:00Z", nowMs);
    expect(longTerm?.tone).toBe("active");
    expect(longTerm?.shortLabel).toBe("99+天");

    const soon = getCodexSubscriptionInfo("2026-12-10T04:00:00Z", nowMs);
    expect(soon?.tone).toBe("warning");
    expect(soon?.shortLabel).toBe("3天");

    const hours = getCodexSubscriptionInfo("2026-12-07T18:00:00Z", nowMs);
    expect(hours?.tone).toBe("warning");
    expect(hours?.shortLabel).toBe("12小时");

    const expired = getCodexSubscriptionInfo("2026-12-06T00:00:00Z", nowMs);
    expect(expired?.tone).toBe("expired");
    expect(expired?.shortLabel).toBe("已到期");

    const stalePaid = getCodexSubscriptionInfo("2026-12-06T00:00:00Z", nowMs, true);
    expect(stalePaid?.tone).toBe("stale");
    expect(stalePaid?.shortLabel).toBe("待同步");

    const numericSec = getCodexSubscriptionInfo(String(Math.floor(Date.parse("2026-12-20T06:00:00Z") / 1000)), nowMs);
    expect(numericSec?.shortLabel).toBe("13天");

    expect(getCodexSubscriptionInfo("", nowMs)).toBeNull();
    expect(getCodexSubscriptionInfo("invalid", nowMs)).toBeNull();
  });

  it("renders styled subscription validity strip on CodexAccountCard and hides it for Free / API Key accounts", () => {
    const nowMs = Date.parse("2026-12-07T06:00:00Z");
    const makeCtx = (
      id: string,
      payload: CodexPayload,
      onRefresh = vi.fn(),
    ): PlatformCardRenderContext<CodexPayload, CodexQuota> => ({
      account: {
        id,
        platform: "codex",
        identity: `${id}@example.com`,
        displayName: `${id}-space`,
        status: "active",
        priority: 0,
        requiresReauth: false,
        hasCredentials: true,
        projection: {
          id,
          platform: "codex",
          title: `${id}-space`,
          planLabel: (payload.planType || "TEAM").toUpperCase(),
          tierKey: (payload.planType || "TEAM").toUpperCase(),
          health: "healthy",
          score: 80,
          primaryMetric: "5h 89%",
          searchHaystack: id,
          canRefresh: payload.authMode !== "apikey",
          canSwitch: true,
          canCheckin: false,
          eligibleForAuto: true,
        },
        payload,
        quota: {
          hourlyPercentage: 89,
          hourlyPresent: true,
          hourlyResetAt: nowMs + 3_600_000,
          weeklyPercentage: 71,
          weeklyPresent: true,
          weeklyResetAt: nowMs + 3 * 86_400_000,
          updatedAt: nowMs,
        },
        createdAt: nowMs,
        lastUsedAt: nowMs,
        lastRefreshedAt: nowMs,
      },
      nowMs,
      isActive: id === "team-ok",
      isSelected: false,
      isRecommended: false,
      isBusy: false,
      privacyMode: false,
      onToggleSelect: vi.fn(),
      onSwitch: vi.fn(),
      onRefresh,
      onDelete: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenLaunch: vi.fn(),
    });

    const { rerender } = render(
      <CodexAccountCard
        ctx={makeCtx("team-ok", {
          authMode: "oauth",
          planType: "team",
          accountName: "工作空间",
          subscriptionActiveUntil: "2027-01-02T04:29:00Z",
        })}
      />,
    );
    const activeStrip = screen.getByTestId("codex-sub-strip-team-ok");
    expect(activeStrip.getAttribute("data-subscription-tone")).toBe("active");
    expect(activeStrip.textContent).toContain("订阅有效期");
    expect(activeStrip.textContent).toContain("26天");
    // 顶部主标题展示邮箱，副标题展示工作空间名称，不再重复渲染空间名
    const cardText = screen.getByTestId("codex-card-team-ok").textContent ?? "";
    expect(cardText).toContain("team-ok@example.com");
    expect(cardText).toContain("工作空间");
    expect(cardText.match(/工作空间/g)?.length).toBe(1);

    rerender(
      <CodexAccountCard
        ctx={makeCtx("team-soon", {
          authMode: "oauth",
          planType: "team",
          subscriptionActiveUntil: "2026-12-10T04:00:00Z",
        })}
      />,
    );
    const soonStrip = screen.getByTestId("codex-sub-strip-team-soon");
    expect(soonStrip.getAttribute("data-subscription-tone")).toBe("warning");
    expect(soonStrip.textContent).toContain("3天");

    const onStaleRefresh = vi.fn();
    rerender(
      <CodexAccountCard
        ctx={makeCtx(
          "team-stale",
          {
            authMode: "oauth",
            planType: "team",
            subscriptionActiveUntil: "2026-12-01T00:00:00Z",
          },
          onStaleRefresh,
        )}
      />,
    );
    const staleStrip = screen.getByTestId("codex-sub-strip-team-stale");
    expect(staleStrip.getAttribute("data-subscription-tone")).toBe("stale");
    expect(staleStrip.textContent).toContain("套餐有效 · 待同步");
    fireEvent.click(screen.getByTestId("codex-sub-refresh-team-stale"));
    expect(onStaleRefresh).toHaveBeenCalledTimes(1);

    const baseExpiredCtx = makeCtx("team-expired", {
      authMode: "oauth",
      planType: "team",
      subscriptionActiveUntil: "2026-12-01T00:00:00Z",
    });
    const expiredCtx: PlatformCardRenderContext<CodexPayload, CodexQuota> = {
      ...baseExpiredCtx,
      account: { ...baseExpiredCtx.account, requiresReauth: true },
    };
    rerender(<CodexAccountCard ctx={expiredCtx} />);
    const expiredStrip = screen.getByTestId("codex-sub-strip-team-expired");
    expect(expiredStrip.getAttribute("data-subscription-tone")).toBe("expired");
    expect(expiredStrip.textContent).toContain("订阅已到期");

    const onRefresh = vi.fn();
    rerender(
      <CodexAccountCard
        ctx={makeCtx("team-missing", { authMode: "oauth", planType: "team" }, onRefresh)}
      />,
    );
    fireEvent.click(screen.getByTestId("codex-sub-refresh-team-missing"));
    expect(onRefresh).toHaveBeenCalledTimes(1);

    rerender(
      <CodexAccountCard
        ctx={makeCtx("free-acc", { authMode: "oauth", planType: "free" })}
      />,
    );
    expect(screen.queryByTestId("codex-sub-strip-free-acc")).toBeNull();

    rerender(
      <CodexAccountCard
        ctx={makeCtx("apikey-acc", { authMode: "apikey", planType: "API_KEY", apiKeyMasked: "sk-••••" })}
      />,
    );
    expect(screen.queryByTestId("codex-sub-strip-apikey-acc")).toBeNull();
  });

  it("renders toolbar one-click wakeup button, opens dialog sorted by 5h quota, and invokes codex.wakeupAccounts", async () => {
    const nowMs = Date.now();
    const callMock = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") {
        return {
          revision: 1,
          catalog: [],
          platforms: [],
          globalSettings: { privacyMode: false },
          recycledCount: 0,
        };
      }
      if (method === "codex.wakeupCliStatus") {
        return {
          available: true,
          compatible: true,
          binaryPath: "C:\\npm\\codex.exe",
          version: "0.172.0",
          source: "npm_native",
          message: "官方 Codex CLI 已就绪",
        };
      }
      if (method === "codex.listModels") {
        return {
          models: [
            { id: "gpt-6.3-astra", displayName: "GPT-6.3 Astra（推荐）", defaultEffort: "medium", supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"], isDefault: true },
            { id: "gpt-6.2-sol", displayName: "GPT-6.2 Sol", defaultEffort: "low", supportedEfforts: ["low", "medium", "high", "xhigh", "max", "ultra"] },
          ],
          defaultModel: "gpt-6.3-astra",
          source: "live",
        };
      }
      if (method === "codex.wakeupAccounts") {
        return {
          total: 1,
          successCount: 1,
          failureCount: 0,
          engine: "cli",
          model: "gpt-6.3-astra",
          prompt: "hi",
          durationMs: 850,
          records: [
            {
              accountId: "acc-full",
              email: "full@example.com",
              workspaceName: "workspace",
              engine: "cli",
              success: true,
              model: "gpt-6.3-astra",
              reasoningEffort: "medium",
              reply: "Hi there!",
              durationMs: 850,
            },
          ],
        };
      }
      return {};
    });
    const backend = {
      call: callMock,
      subscribe: () => () => {},
      getState: () => ({ connected: true }),
    } as unknown as BackendClient;
    const traceState = new Map<string, string>();
    const listeners = new Set<() => void>();
    const traceManager = {
      get: (k: string) => traceState.get(k) ?? "",
      set: (k: string, v: string) => {
        traceState.set(k, v);
        listeners.forEach((notify) => notify());
      },
      subscribe: (notify: () => void) => {
        listeners.add(notify);
        return () => listeners.delete(notify);
      },
    } as unknown as OperationTraceManager;
    const refreshMock = vi.fn(async () => {});

    const makeAcc = (id: string, email: string, hPct: number, authMode: "oauth" | "apikey" = "oauth") => ({
      id,
      platform: "codex",
      identity: email,
      displayName: "workspace",
      status: "active",
      priority: 0,
      requiresReauth: false,
      hasCredentials: true,
      projection: {
        id,
        platform: "codex",
        title: email,
        subtitle: "workspace",
        planLabel: authMode === "apikey" ? "API_KEY" : "TEAM",
        tierKey: authMode === "apikey" ? "API_KEY" : "ENTERPRISE",
        health: "healthy" as const,
        score: hPct,
        primaryMetric: `5h ${hPct}%`,
        searchHaystack: email,
        canRefresh: authMode !== "apikey",
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: authMode !== "apikey",
      },
      payload: { authMode, planType: authMode === "apikey" ? "API_KEY" : "team", accountName: "workspace" },
      quota: {
        hourlyPercentage: hPct,
        hourlyPresent: true,
        hourlyResetAt: nowMs + 3_600_000,
        weeklyPercentage: 80,
        weeklyPresent: true,
        weeklyResetAt: nowMs + 3 * 86_400_000,
        updatedAt: nowMs,
      },
      createdAt: nowMs,
      lastUsedAt: nowMs,
      lastRefreshedAt: nowMs,
    });

    const accounts = [
      makeAcc("acc-half", "half@example.com", 54),
      makeAcc("acc-full", "full@example.com", 100),
      makeAcc("acc-key", "sk-key", 100, "apikey"),
    ];
    const snapshot = {
      platform: "codex",
      descriptor: {
        id: "codex",
        displayName: "Codex",
        shortName: "Codex",
        microCode: "CX",
        brandColorLight: "#10A37F",
        brandColorDark: "#34D399",
        brandSoftBg: "rgba(16,163,127,0.12)",
        glyphKind: "codex",
        subtitle: "Codex",
        order: 10,
        defaultPinned: true,
        supportsOAuth: true,
        supportsCheckin: false,
        supportsUsage: true,
        supportsLive: true,
        supportsWakeup: true,
        supportsMulti: true,
      },
      accounts,
      groups: [],
      tags: [],
      instances: [],
      wakeupTasks: [],
      proxyProfiles: [],
      fingerprintProfiles: [],
      platformSettings: {},
      globalSettings: {
        privacyMode: false,
        autoRefreshEnabled: true,
        autoRefreshIntervalMin: 5,
        wakeupRiskAccepted: false,
        customClientPaths: {},
      },
      summary: { total: accounts.length, healthy: accounts.length, abnormal: 0 },
      client: { platform: "codex", displayName: "Codex", detected: true, running: false, clientExeExists: true, diskMatched: false },
    } as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexWakeupToolbarExtra
            ctx={{
              snapshot,
              visibleAccounts: accounts,
              partitionKey: "all",
              refresh: refreshMock,
            }}
          />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    const trigger = screen.getByTestId("codex-wakeup-toolbar-btn");
    expect(trigger.textContent).toContain("一键唤醒");
    fireEvent.click(trigger);

    expect(screen.getByTestId("codex-wakeup-dialog")).toBeTruthy();
    // API Key 账号不应出现在可唤醒列表中；防误触同 IP 群扫：多号时不自动全选，点击「仅选满额」后再发起官方 CLI 唤醒
    expect(screen.queryByTestId("codex-wakeup-row-acc-key")).toBeNull();
    expect(screen.getByTestId("codex-wakeup-row-acc-full")).toBeTruthy();
    expect(screen.getByTestId("codex-wakeup-row-acc-half")).toBeTruthy();

    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("codex.wakeupCliStatus", {});
    });
    expect(screen.getByTestId("codex-wakeup-start-btn").hasAttribute("disabled")).toBe(true);

    const modelSelect = screen.getByTestId("codex-wakeup-model-select");
    expect(modelSelect.textContent).toContain("GPT-6.3 Astra");
    fireEvent.click(modelSelect);
    fireEvent.click(screen.getByRole("option", { name: "GPT-6.2 Sol" }));
    expect(modelSelect.textContent).toContain("GPT-6.2 Sol");
    fireEvent.click(screen.getByTestId("codex-wakeup-select-full"));
    // 弹窗顶部已有 ×，底部不再重复渲染冗余「关闭」按钮
    expect(screen.queryByRole("button", { name: "关闭" })).toBeNull();
    fireEvent.click(screen.getByTestId("codex-wakeup-start-btn"));

    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith(
        "codex.wakeupAccounts",
        expect.objectContaining({
          accountIds: ["acc-full"],
          model: "gpt-6.2-sol",
          reasoningEffort: "medium",
          refreshAfter: true,
        }),
      );
    });
    await waitFor(() => {
      expect(screen.getByTestId("codex-wakeup-result-acc-full").textContent).toContain("Hi there!");
    });
    expect(refreshMock).toHaveBeenCalledTimes(1);
  });

  it("shows short id suffix on duplicate email accounts in wakeup dialog", async () => {
    const baseNow = Date.now();
    const callMock = vi.fn(async (method: string) => {
      if (method === "codex.wakeupCliStatus") {
        return { available: true, compatible: true, version: "0.174.0", message: "ok" };
      }
      return {};
    });
    const baseAcc = (id: string) => ({
      id,
      platform: "codex" as const,
      identity: "dup@example.com",
      displayName: "dup@example.com",
      priority: 0,
      status: "active" as const,
      requiresReauth: false,
      hasCredentials: true,
      createdAt: baseNow,
      lastUsedAt: baseNow,
      lastRefreshedAt: baseNow,
      payload: { authMode: "oauth" as const, planType: "PRO", accountName: "Team A" },
      quota: { hourlyPresent: true, hourlyPercentage: 100, weeklyPresent: true, weeklyPercentage: 90 },
      projection: {
        id,
        platform: "codex" as const,
        title: "dup@example.com",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "healthy" as const,
        score: 100,
        primaryMetric: "5h 100%",
        searchHaystack: "dup@example.com",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
    });
    const dupSnap = {
      platform: "codex",
      revision: 1,
      descriptor: {
        id: "codex",
        displayName: "Codex",
        shortName: "Codex",
        microCode: "CX",
        brandColorLight: "#111",
        brandColorDark: "#eee",
        glyphKind: "codex",
        subtitle: "",
        order: 1,
        defaultPinned: true,
        supportsOAuth: true,
        supportsCheckin: false,
        supportsUsage: false,
        supportsLive: false,
        supportsMulti: false,
        supportsWakeup: true,
      },
      activeAccountId: "acc-dup-1a2b",
      accounts: [baseAcc("acc-dup-1a2b"), baseAcc("acc-dup-3c4d")],
      summary: { platform: "codex", total: 2, healthy: 2, abnormal: 0 },
      groups: [],
      tags: [],
      instances: [],
      proxies: [],
      fingerprints: [],
      wakeupTasks: [],
      globalSettings: { privacyMode: false },
      settings: { privacyMode: false, autoCheckin: false, autoRefresh: false, wakeupRiskAccepted: false },
    };
    const backend = {
      call: callMock,
      subscribe: () => () => {},
      getState: () => ({ connected: true }),
    } as unknown as BackendClient;
    const traceState = new Map<string, string>();
    const listeners = new Set<() => void>();
    const traceManager = {
      get: (k: string) => traceState.get(k) ?? "",
      set: (k: string, v: string) => {
        traceState.set(k, v);
        listeners.forEach((notify) => notify());
      },
      subscribe: (notify: () => void) => {
        listeners.add(notify);
        return () => listeners.delete(notify);
      },
    } as unknown as OperationTraceManager;
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexWakeupToolbarExtra
            ctx={{
              snapshot: dupSnap as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>,
              visibleAccounts: dupSnap.accounts as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>["accounts"],
              partitionKey: "all",
              refresh: vi.fn(async () => {}),
            }}
          />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );
    fireEvent.click(screen.getByTestId("codex-wakeup-toolbar-btn"));
    expect(screen.getByTestId("codex-wakeup-dup-acc-dup-1a2b").textContent).toBe("#1a2b");
    expect(screen.getByTestId("codex-wakeup-dup-acc-dup-3c4d").textContent).toBe("#3c4d");
  });

  it("offers one-click official Codex CLI installation when CLI is missing and shows live progress", async () => {
    const nowMs = Date.now();
    const callMock = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") {
        return {
          revision: 1,
          catalog: [],
          platforms: [],
          globalSettings: { privacyMode: false },
          recycledCount: 0,
        };
      }
      if (method === "codex.wakeupCliStatus") {
        return { available: false, compatible: false, installPhase: "idle", message: "未检测到本机官方 Codex CLI" };
      }
      if (method === "codex.installCli") {
        return {
          available: false,
          compatible: false,
          installing: true,
          installPhase: "downloading",
          targetVersion: "0.174.0",
          receivedBytes: 20 * 1024 * 1024,
          totalBytes: 100 * 1024 * 1024,
        };
      }
      return {};
    });
    const backend = {
      call: callMock,
      subscribe: () => () => {},
      getState: () => ({ connected: true }),
    } as unknown as BackendClient;
    const traceState = new Map<string, string>();
    const traceManager = {
      get: (k: string) => traceState.get(k) ?? "",
      set: (k: string, v: string) => {
        traceState.set(k, v);
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    const acc = {
      id: "acc-1",
      platform: "codex",
      identity: "one@example.com",
      displayName: "workspace",
      status: "active",
      priority: 0,
      requiresReauth: false,
      hasCredentials: true,
      projection: {
        id: "acc-1",
        platform: "codex",
        title: "one@example.com",
        subtitle: "workspace",
        planLabel: "TEAM",
        tierKey: "ENTERPRISE",
        health: "healthy" as const,
        score: 100,
        primaryMetric: "5h 100%",
        searchHaystack: "one@example.com",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      payload: { authMode: "oauth" as const, planType: "team", accountName: "workspace" },
      quota: {
        hourlyPercentage: 100,
        hourlyPresent: true,
        hourlyResetAt: nowMs + 3_600_000,
        weeklyPercentage: 90,
        weeklyPresent: true,
        weeklyResetAt: nowMs + 3 * 86_400_000,
        updatedAt: nowMs,
      },
      createdAt: nowMs,
      lastUsedAt: nowMs,
      lastRefreshedAt: nowMs,
    };

    const snapshot = {
      platform: "codex",
      descriptor: {
        id: "codex",
        displayName: "Codex",
        shortName: "Codex",
        microCode: "CX",
        brandColorLight: "#10A37F",
        brandColorDark: "#34D399",
        brandSoftBg: "rgba(16,163,127,0.12)",
        glyphKind: "codex",
        subtitle: "Codex",
        order: 10,
        defaultPinned: true,
        supportsOAuth: true,
        supportsCheckin: false,
        supportsUsage: true,
        supportsLive: true,
        supportsWakeup: true,
        supportsMulti: true,
      },
      accounts: [acc],
      groups: [],
      tags: [],
      instances: [],
      wakeupTasks: [],
      proxyProfiles: [],
      fingerprintProfiles: [],
      platformSettings: {},
      globalSettings: {
        privacyMode: false,
        autoRefreshEnabled: true,
        autoRefreshIntervalMin: 5,
        wakeupRiskAccepted: false,
        customClientPaths: {},
      },
      summary: { total: 1, healthy: 1, abnormal: 0 },
      client: { platform: "codex", displayName: "Codex", detected: true, running: false, clientExeExists: true, diskMatched: false },
    } as unknown as PlatformSnapshot<CodexPayload, CodexQuota, CodexSettings>;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIStoreBoundary>
          <CodexWakeupToolbarExtra
            ctx={{
              snapshot,
              visibleAccounts: [acc],
              partitionKey: "all",
              refresh: vi.fn(async () => {}),
            }}
          />
        </AIStoreBoundary>
      </AppEnvironmentProvider>,
    );

    fireEvent.click(screen.getByTestId("codex-wakeup-toolbar-btn"));

    await waitFor(() => {
      expect(screen.getByTestId("codex-wakeup-install-cli-btn")).toBeTruthy();
    });
    expect(screen.getByTestId("codex-wakeup-start-btn").hasAttribute("disabled")).toBe(true);

    fireEvent.click(screen.getByTestId("codex-wakeup-install-cli-btn"));

    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("codex.installCli", {});
      expect(screen.getByTestId("codex-wakeup-cli-installing")).toBeTruthy();
    });
    expect(screen.getByTestId("codex-wakeup-cli-installing").textContent).toContain("v0.174.0");
  });

  it("removes top-left checkbox from CodexAccountCard and exposes 多选 in bottom-right overflow menu", () => {
    const nowMs = Date.now();
    const onToggleSelect = vi.fn();
    const makeCtx = (isSelected: boolean): PlatformCardRenderContext<CodexPayload, CodexQuota> => ({
      account: {
        id: "sel-1",
        platform: "codex",
        identity: "sel-1@example.com",
        displayName: "工作空间",
        notes: "",
        tags: [],
        status: "active",
        priority: 0,
        hasCredentials: true,
        requiresReauth: false,
        projection: {
          id: "sel-1",
          platform: "codex",
          title: "sel-1@example.com",
          planLabel: "TEAM",
          tierKey: "TEAM",
          health: "healthy",
          score: 90,
          primaryMetric: "5h 90%",
          searchHaystack: "sel-1",
          canRefresh: true,
          canSwitch: true,
          canCheckin: false,
          eligibleForAuto: true,
        },
        payload: { authMode: "oauth", planType: "team" },
        quota: { hourlyPercentage: 90, hourlyPresent: true, weeklyPercentage: 85, weeklyPresent: true, updatedAt: nowMs },
        createdAt: nowMs,
        lastUsedAt: nowMs,
        lastRefreshedAt: nowMs,
      },
      nowMs,
      isActive: false,
      isSelected,
      isRecommended: false,
      isBusy: false,
      privacyMode: false,
      onToggleSelect,
      onSwitch: vi.fn(),
      onRefresh: vi.fn(),
      onDelete: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenLaunch: vi.fn(),
    });

    const { rerender } = render(<CodexAccountCard ctx={makeCtx(false)} />);
    const card = screen.getByTestId("codex-card-sel-1");
    expect(card.querySelector('input[type="checkbox"]')).toBeNull();
    expect(card.getAttribute("data-selected")).toBeNull();

    fireEvent.click(screen.getByTestId("codex-more-sel-1"));
    const selectItem = screen.getByTestId("codex-select-sel-1");
    expect(selectItem.textContent).toContain("多选");
    fireEvent.click(selectItem);
    expect(onToggleSelect).toHaveBeenCalledTimes(1);

    rerender(<CodexAccountCard ctx={makeCtx(true)} />);
    expect(screen.getByTestId("codex-card-sel-1").getAttribute("data-selected")).toBe("true");
    fireEvent.click(screen.getByTestId("codex-more-sel-1"));
    expect(screen.getByTestId("codex-select-sel-1").textContent).toContain("已选");
  });

  it("shows inline reauth action when tokenRevoked is true even if requiresReauth was cleared", () => {
    const nowMs = Date.now();
    const onReauth = vi.fn();
    render(
      <CodexAccountCard
        ctx={{
          account: {
            id: "revoked-team",
            platform: "codex",
            identity: "sta@example.com",
            displayName: "Team Workspace",
            status: "active",
            priority: 0,
            hasCredentials: true,
            requiresReauth: false,
            quotaError: "Codex 配额响应 user_id 与目标账号不匹配",
            projection: {
              id: "revoked-team",
              platform: "codex",
              title: "sta@example.com",
              subtitle: "Team Workspace",
              planLabel: "TEAM",
              tierKey: "TEAM",
              health: "abnormal",
              score: -100,
              primaryMetric: "50%/90%",
              searchHaystack: "sta@example.com",
              canRefresh: true,
              canSwitch: false,
              canCheckin: false,
              eligibleForAuto: false,
            },
            payload: { authMode: "oauth", planType: "team", tokenRevoked: true },
            quota: { hourlyPercentage: 50, hourlyPresent: true, weeklyPercentage: 90, weeklyPresent: true, updatedAt: nowMs },
            createdAt: nowMs,
            lastUsedAt: nowMs,
            lastRefreshedAt: nowMs,
          },
          nowMs,
          isActive: false,
          isSelected: false,
          isRecommended: false,
          isBusy: false,
          privacyMode: false,
          onToggleSelect: vi.fn(),
          onSwitch: vi.fn(),
          onRefresh: vi.fn(),
          onReauth,
          onDelete: vi.fn(),
          onOpenDetail: vi.fn(),
          onOpenMeta: vi.fn(),
          onOpenLaunch: vi.fn(),
        }}
      />,
    );

    const card = screen.getByTestId("codex-card-revoked-team");
    expect(card.textContent).toContain("已撤销");
    expect(card.textContent).toContain("Codex 配额响应 user_id 与目标账号不匹配");
    fireEvent.click(screen.getByText("重新授权"));
    expect(onReauth).toHaveBeenCalledTimes(1);
  });

  it("renders expired badge and inline reauth banner instead of a lone exclamation icon for explicit token_expired quotaError", () => {
    const nowMs = Date.now();
    const onReauth = vi.fn();
    const rawExpired = `failed to fetch codex rate limits: GET https://chatgpt.com/backend-api/wham/usage failed: 401 Unauthorized; content-type=text/plain; body={"error":{"message":"Provided authentication token is expired. Please try signing in again.","type":"invalid_request_error","code":"token_expired","param":null},"status":401,"detail":{"code":"token_expired","message":"Provided authentication token is expired. Please try signing in again."}}`;
    render(
      <CodexAccountCard
        ctx={{
          account: {
            id: "expired-team",
            platform: "codex",
            identity: "fiddle-saggy-turf@duck.com",
            displayName: "Team Workspace",
            status: "active",
            priority: 0,
            requiresReauth: false,
            quotaError: rawExpired,
            tags: [],
            hasCredentials: true,
            projection: {
              id: "expired-team",
              platform: "codex",
              title: "fiddle-saggy-turf@duck.com",
              planLabel: "TEAM",
              tierKey: "ENTERPRISE",
              health: "abnormal",
              score: -100,
              primaryMetric: "100%/100%",
              searchHaystack: "fiddle-saggy-turf@duck.com",
              canRefresh: true,
              canSwitch: false,
              canCheckin: false,
              eligibleForAuto: false,
            },
            payload: { authMode: "oauth", planType: "team" },
            quota: { hourlyPercentage: 100, hourlyPresent: true, weeklyPercentage: 100, weeklyPresent: true, updatedAt: nowMs },
            createdAt: nowMs,
            lastUsedAt: nowMs,
            lastRefreshedAt: nowMs,
          },
          nowMs,
          isActive: false,
          isSelected: false,
          isRecommended: false,
          isBusy: false,
          privacyMode: false,
          onToggleSelect: vi.fn(),
          onSwitch: vi.fn(),
          onRefresh: vi.fn(),
          onReauth,
          onDelete: vi.fn(),
          onOpenDetail: vi.fn(),
          onOpenMeta: vi.fn(),
          onOpenLaunch: vi.fn(),
        }}
      />,
    );

    const card = screen.getByTestId("codex-card-expired-team");
    expect(screen.queryByTestId("codex-error-icon-expired-team")).toBeNull();
    expect(card.textContent).toContain("已过期");
    expect(screen.getByTestId("codex-alert-banner-expired-team").textContent).toContain(
      "Codex 授权已过期（token_expired），请重新授权",
    );
    fireEvent.click(screen.getByText("重新授权"));
    expect(onReauth).toHaveBeenCalledTimes(1);
  });

  it("previews mismatched Codex session providers and triggers close-and-repair RPC", async () => {
    const callMock = vi.fn(async (method: string, params?: unknown) => {
      if (method === "codex.repairSessionProviders") {
        const req = (params ?? {}) as { dryRun?: boolean; closeClient?: boolean };
        if (req.dryRun) {
          return {
            targetProvider: "openai",
            dryRun: true,
            scannedDbs: 2,
            updatedDbs: 0,
            mismatchedThreads: 6,
            mismatchedCatalog: 6,
            mismatchedRollouts: 6,
            updatedThreads: 0,
            updatedCatalog: 0,
            updatedRollouts: 0,
            providerCounts: [
              { provider: "openai", count: 79 },
              { provider: "motehalo_custom", count: 6 },
            ],
            encryptedContentCount: 6,
            encryptedContentWarning: "检测到 6 个待迁移会话包含来自 motehalo_custom 的 encrypted_content 推理密文。",
            clientRunning: true,
          };
        }
        return {
          targetProvider: "openai",
          dryRun: false,
          scannedDbs: 2,
          updatedDbs: 2,
          mismatchedThreads: 6,
          mismatchedCatalog: 6,
          mismatchedRollouts: 6,
          updatedThreads: 6,
          updatedCatalog: 6,
          updatedRollouts: 6,
          providerCounts: [{ provider: "openai", count: 85 }],
          backupDir: "C:/motehalo/backups/codex-sessions/20261217",
          clientRunning: true,
          clientRestarted: true,
        };
      }
      return {};
    });

    const backend = {
      call: callMock,
      subscribe: () => () => {},
      events: { on: () => () => {} },
    } as unknown as BackendClient;

    const traceManager = {
      get: () => undefined,
      set: () => {},
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <CodexSessionRepairModal open onClose={vi.fn()} />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("codex-session-repair-mismatch").textContent).toContain("6 主库 / 6 目录 / 6 会话文件");
    });
    expect(screen.getByTestId("codex-session-repair-encrypted-warn").textContent).toContain("encrypted_content");
    expect(callMock).toHaveBeenCalledWith("codex.repairSessionProviders", { dryRun: true });

    const applyBtn = screen.getByTestId("codex-session-repair-apply-btn");
    expect(applyBtn.textContent).toContain("关闭 Codex 并修复");
    fireEvent.click(applyBtn);

    await waitFor(() => {
      expect(callMock).toHaveBeenCalledWith("codex.repairSessionProviders", {
        dryRun: false,
        closeClient: true,
      });
    });
    await waitFor(() => {
      expect(screen.getByTestId("codex-session-repair-result").textContent).toContain("更新 6 条主库、6 条目录、6 个会话文件");
    });
  });

  it("renders dynamic window labels and single-window full width for free monthly accounts instead of 5h", () => {
    const nowMs = Date.parse("2026-12-19T08:00:00Z");
    const freeResetAt = nowMs + 29 * 86_400_000 + 23 * 3_600_000;

    expect(
      getCodexWindowLabels({
        hourlyPresent: true,
        hourlyPercentage: 100,
        hourlyWindowMinutes: 43200,
        hourlyResetAt: freeResetAt,
        updatedAt: nowMs,
      }),
    ).toEqual({
      hourlyShort: "30d",
      hourlyFull: "30d 月窗口",
      weeklyShort: "7d",
      weeklyFull: "7d 周窗口",
    });

    // 缺失 windowMinutes 且缺失 updatedAt 时，按 nowMs 保守推断 29d23h -> 30d 月窗口
    expect(
      getCodexWindowLabels(
        {
          hourlyPresent: true,
          hourlyPercentage: 100,
          hourlyResetAt: freeResetAt,
          updatedAt: 0,
        },
        nowMs,
      ).hourlyFull,
    ).toBe("30d 月窗口");

    expect(
      getCodexWindowLabels({
        hourlyPresent: true,
        hourlyPercentage: 100,
        hourlyWindowMinutes: 10080,
        updatedAt: nowMs,
      }).hourlyFull,
    ).toBe("7d 周窗口");

    const freeAcc = {
      id: "free-30d",
      platform: "codex",
      identity: "free@example.com",
      displayName: "Codex",
      status: "active",
      priority: 0,
      requiresReauth: false,
      hasCredentials: true,
      projection: {
        id: "free-30d",
        platform: "codex",
        title: "free@example.com",
        planLabel: "FREE",
        tierKey: "FREE",
        health: "healthy" as const,
        score: 100,
        primaryMetric: "30d 100%",
        searchHaystack: "free",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      payload: { authMode: "oauth" as const, planType: "free" },
      quota: {
        hourlyPercentage: 100,
        hourlyPresent: true,
        hourlyResetAt: freeResetAt,
        hourlyWindowMinutes: 43200,
        weeklyPercentage: 0,
        weeklyPresent: false,
        updatedAt: nowMs,
      },
      createdAt: nowMs,
      lastUsedAt: nowMs,
      lastRefreshedAt: nowMs,
    };

    const cardCtx: PlatformCardRenderContext<CodexPayload, CodexQuota> = {
      account: freeAcc,
      nowMs,
      isActive: false,
      isSelected: false,
      isRecommended: false,
      isBusy: false,
      privacyMode: false,
      onToggleSelect: vi.fn(),
      onSwitch: vi.fn(),
      onRefresh: vi.fn(),
      onDelete: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenLaunch: vi.fn(),
    };

    const { rerender } = render(<CodexAccountCard ctx={cardCtx} />);
    const cardEl = screen.getByTestId("codex-card-free-30d");
    expect(cardEl.textContent).toContain("30d 月窗口");
    expect(cardEl.textContent).not.toContain("5h");
    expect(cardEl.textContent).not.toContain("7d");
    expect(cardEl.innerHTML).toContain("grid-cols-1");

    const compact = codexAIPlugin.toCompactItem?.(freeAcc, { isActive: false, privacyMode: false, nowMs, refreshing: false });
    expect(compact?.chips.map((c) => c.label)).toEqual(["30d"]);

    const row = codexAIPlugin.toTableRow?.(freeAcc, { isActive: false, privacyMode: false, nowMs, refreshing: false });
    expect(row?.quotaSummary).toBe("30d 100%");
    expect(row?.quotaSummary).not.toContain("7d");

    const candidates = buildCodexOAuthCandidates([freeAcc]);
    expect(candidates[0]?.hourlyLabel).toBe("30d");
    expect(candidates[0]?.hasWeekly).toBe(false);

    rerender(
      <CodexDetailBody
        ctx={{
          account: freeAcc,
          nowMs,
          privacyMode: false,
        }}
      />,
    );
    expect(screen.getByText("30d 月窗口")).toBeTruthy();

    rerender(
      <ActiveCodexSummary
        ctx={{ account: freeAcc, nowMs, privacyMode: false, refreshing: false }}
      />,
    );
    expect(screen.getByText("30d 月窗口")).toBeTruthy();

    rerender(
      <FloatingCodexBody
        ctx={{ account: freeAcc, nowMs, privacyMode: false, refreshing: false }}
      />,
    );
    expect(screen.getByText("30d")).toBeTruthy();
    expect(screen.queryByText("5h")).toBeNull();
    expect(screen.queryByText("7d")).toBeNull();
  });

  it("renders inline alert summary with warning tone for 429 cooldown and danger tone for MDM restriction, and sans countdown font", () => {
    const nowMs = Date.parse("2026-12-20T00:00:00Z");
    const baseAccount = {
      id: "rate-429",
      platform: "codex",
      identity: "rate@example.com",
      priority: 0,
      requiresReauth: false,
      hasCredentials: true,
      quotaError: "HTTP 429 rate limit cooldown (retry in 15m)",
      createdAt: nowMs,
      lastUsedAt: nowMs,
      lastRefreshedAt: nowMs,
      projection: {
        id: "rate-429",
        platform: "codex",
        title: "rate@example.com",
        planLabel: "PRO",
        tierKey: "PRO",
        health: "abnormal" as const,
        score: 0,
        primaryMetric: "5h 40%",
        searchHaystack: "rate@example.com",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: false,
      },
      payload: { authMode: "oauth" as const, planType: "pro" },
      quota: {
        hourlyPresent: true,
        hourlyPercentage: 40,
        hourlyResetAt: nowMs + 2 * 3_600_000,
        weeklyPresent: false,
        weeklyPercentage: 0,
        updatedAt: nowMs,
      },
    };
    const { rerender } = render(
      <CodexAccountCard
        ctx={{
          account: baseAccount,
          descriptor: {
            id: "codex",
            displayName: "Codex",
            shortName: "Codex",
            microCode: "CX",
            brandColorLight: "#000",
            brandColorDark: "#fff",
            glyphKind: "codex",
            subtitle: "",
            order: 1,
            defaultPinned: true,
            supportsOAuth: true,
            supportsCheckin: false,
            supportsUsage: false,
            supportsLive: false,
            supportsMulti: false,
            supportsWakeup: false,
          },
          nowMs,
          isActive: true,
          isSelected: false,
          isRecommended: false,
          isBusy: false,
          privacyMode: false,
          onToggleSelect: vi.fn(),
          onSwitch: vi.fn(),
          onRefresh: vi.fn(),
          onDelete: vi.fn(),
          onOpenDetail: vi.fn(),
          onOpenMeta: vi.fn(),
          onOpenLaunch: vi.fn(),
        }}
      />,
    );

    const warnIcon = screen.getByTestId("codex-error-icon-rate-429");
    expect(warnIcon.getAttribute("data-tone")).toBe("warning");
    const warnBanner = screen.getByTestId("codex-alert-banner-rate-429");
    expect(warnBanner.getAttribute("data-tone")).toBe("warning");
    expect(warnBanner.textContent).toContain("429");

    // 激活态卡片主按钮与表格视图统一为「重写」
    const activeCard = screen.getByTestId("codex-card-rate-429");
    expect(activeCard.querySelector("button.motehalo-card-switch-main")?.textContent).toContain("重写");

    // 中文重置倒计时必须使用 sans + tabular-nums，禁止 font-mono 导致笔画发糊
    const countdownEl = screen.getByText(/后重置/).parentElement!;
    expect(countdownEl.className).toContain("font-sans");
    expect(countdownEl.className).toContain("tabular-nums");
    expect(countdownEl.className).not.toContain("font-mono");

    rerender(
      <CodexAccountCard
        ctx={{
          account: {
            ...baseAccount,
            id: "mdm-blocked",
            quotaError: undefined,
            payload: { authMode: "oauth" as const, planType: "enterprise", deviceRestricted: true, deviceRestrictedReason: "MDM 设备策略受限" },
          },
          descriptor: {
            id: "codex",
            displayName: "Codex",
            shortName: "Codex",
            microCode: "CX",
            brandColorLight: "#000",
            brandColorDark: "#fff",
            glyphKind: "codex",
            subtitle: "",
            order: 1,
            defaultPinned: true,
            supportsOAuth: true,
            supportsCheckin: false,
            supportsUsage: false,
            supportsLive: false,
            supportsMulti: false,
            supportsWakeup: false,
          },
          nowMs,
          isActive: false,
          isSelected: false,
          isRecommended: false,
          isBusy: false,
          privacyMode: false,
          onToggleSelect: vi.fn(),
          onSwitch: vi.fn(),
          onRefresh: vi.fn(),
          onDelete: vi.fn(),
          onOpenDetail: vi.fn(),
          onOpenMeta: vi.fn(),
          onOpenLaunch: vi.fn(),
        }}
      />,
    );
    expect(screen.getByTestId("codex-error-icon-mdm-blocked").getAttribute("data-tone")).toBe("danger");
    expect(screen.getByTestId("codex-alert-banner-mdm-blocked").getAttribute("data-tone")).toBe("danger");
    expect(screen.getByTestId("codex-alert-banner-mdm-blocked").textContent).toContain("MDM 设备策略受限");

    // 紧凑与表格视图与卡片复用同一错误分级与 MDM 设备受限告警
    const rate429Acc = {
      ...baseAccount,
      id: "rate-429-row",
      quotaError: "HTTP 429 cooldown",
    };
    const compact429 = codexAIPlugin.toCompactItem?.(rate429Acc, { isActive: false, privacyMode: false, nowMs, refreshing: false });
    const row429 = codexAIPlugin.toTableRow?.(rate429Acc, { isActive: false, privacyMode: false, nowMs, refreshing: false });
    expect(compact429?.warningTone).toBe("warning");
    expect(row429?.warningTone).toBe("warning");

    const mdmAcc = {
      ...baseAccount,
      id: "mdm-row",
      quotaError: undefined,
      payload: { authMode: "oauth" as const, planType: "enterprise", deviceRestricted: true, deviceRestrictedReason: "MDM 设备策略受限" },
    };
    const compactMdm = codexAIPlugin.toCompactItem?.(mdmAcc, { isActive: false, privacyMode: false, nowMs, refreshing: false });
    const rowMdm = codexAIPlugin.toTableRow?.(mdmAcc, { isActive: false, privacyMode: false, nowMs, refreshing: false });
    expect(compactMdm?.warning).toBe("MDM 设备策略受限");
    expect(compactMdm?.warningTone).toBe("danger");
    expect(rowMdm?.statusWarn).toBe("MDM 设备策略受限");
    expect(rowMdm?.warningTone).toBe("danger");
  });

  it("uses high-contrast warning-text and danger-text tokens for CodexWindowTile percentage labels", () => {
    const nowMs = Date.parse("2026-12-07T06:00:00Z");
    const baseAccount = {
      id: "pct-contrast",
      platform: "codex" as const,
      identity: "pct@example.com",
      displayName: "pct@example.com",
      status: "active" as const,
      priority: 0,
      requiresReauth: false,
      hasCredentials: true,
      payload: { authMode: "oauth" as const, planType: "plus" },
      quota: {
        hourlyPresent: true,
        hourlyPercentage: 25,
        hourlyResetTime: nowMs + 3_600_000,
        weeklyPresent: true,
        weeklyPercentage: 5,
        weeklyResetTime: nowMs + 86_400_000,
        updatedAt: nowMs,
      },
      projection: {
        id: "pct-contrast",
        platform: "codex",
        title: "pct@example.com",
        planLabel: "PLUS",
        tierKey: "PLUS",
        health: "healthy" as const,
        score: 25,
        primaryMetric: "5h 25%",
        searchHaystack: "pct@example.com",
        canRefresh: true,
        canSwitch: true,
        canCheckin: false,
        eligibleForAuto: true,
      },
      createdAt: nowMs,
      lastUsedAt: nowMs,
      lastRefreshedAt: nowMs,
    };
    render(
      <CodexAccountCard
        ctx={{
          account: baseAccount,
          descriptor: {
            id: "codex",
            displayName: "Codex",
            shortName: "Codex",
            microCode: "CX",
            brandColorLight: "#000",
            brandColorDark: "#fff",
            glyphKind: "codex",
            subtitle: "",
            order: 1,
            defaultPinned: true,
            supportsOAuth: true,
            supportsCheckin: false,
            supportsUsage: false,
            supportsLive: false,
            supportsMulti: false,
            supportsWakeup: false,
          },
          nowMs,
          isActive: false,
          isSelected: false,
          isRecommended: false,
          isBusy: false,
          privacyMode: false,
          onToggleSelect: vi.fn(),
          onSwitch: vi.fn(),
          onRefresh: vi.fn(),
          onDelete: vi.fn(),
          onOpenDetail: vi.fn(),
          onOpenMeta: vi.fn(),
          onOpenLaunch: vi.fn(),
        }}
      />,
    );
    expect(screen.getByText("25%").style.color).toBe("var(--motehalo-warning-text)");
    expect(screen.getByText("5%").style.color).toBe("var(--motehalo-danger-text)");
  });
});
