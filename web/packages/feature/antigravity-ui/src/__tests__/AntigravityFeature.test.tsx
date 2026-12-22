import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import {
  DefaultAntigravitySmartRefreshSettings,
  antigravityAIPlugin,
  antigravityFeatureManifest,
} from "../index";
import { AntigravityAccountCard } from "../AntigravityAccountCard";
import { AntigravityDetailBody } from "../AntigravityDetailBody";
import { AntigravitySmartRefreshCard } from "../AntigravitySmartRefreshCard";
import { formatAntigravityTier, getEffectiveAntigravityQuota } from "../antigravityHelpers";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("@motehalo/feature-antigravity-ui", () => {
  it("exports autonomous manifest and AI platform plugin without auto-switch section or strictCliMode toggle", () => {
    expect(antigravityFeatureManifest.id).toBe("antigravity");
    expect(antigravityAIPlugin.id).toBe("antigravity");
    expect(typeof antigravityAIPlugin.renderAccountCard).toBe("function");
    expect(antigravityAIPlugin.renderAutoGuardSection).toBeUndefined();

    const extra = antigravityAIPlugin.renderRefreshStrategyExtra?.({
      platform: "antigravity",
      settings: {},
      disabled: false,
      onChange: vi.fn(),
    });
    render(<div>{extra}</div>);
    expect(screen.getByTestId("antigravity-cli-only-notice").textContent).toContain("agy CLI");
    expect(screen.queryByRole("switch", { name: "Antigravity 仅使用官方 agy CLI 查额" })).toBeNull();
    expect(screen.queryByTestId("antigravity-bg-pool-refresh-card")).toBeNull();
    expect(screen.getByTestId("smart-refresh-settings-card")).toBeTruthy();

    const hybridPatch = antigravityAIPlugin.resolveRefreshPresetPatch?.("hybrid", {});
    expect(hybridPatch?.smartRefresh).toMatchObject({ enabled: true, profile: "conservative" });
    const localPatch = antigravityAIPlugin.resolveRefreshPresetPatch?.("local_first", {});
    expect(localPatch?.smartRefresh).toMatchObject({ enabled: false, profile: "conservative" });
    const remotePatch = antigravityAIPlugin.resolveRefreshPresetPatch?.("remote_first", {});
    expect(remotePatch?.smartRefresh).toMatchObject({ enabled: true, profile: "sensitive" });
    const manualPatch = antigravityAIPlugin.resolveRefreshPresetPatch?.("manual_only", {
      smartRefresh: { ...DefaultAntigravitySmartRefreshSettings, enabled: true },
    });
    expect(manualPatch?.smartRefresh).toMatchObject({ enabled: false });
  });

  it("applies redesigned conservative smart refresh presets and 180s floor", () => {
    const onChange = vi.fn();
    render(
      <AntigravitySmartRefreshCard
        value={{ ...DefaultAntigravitySmartRefreshSettings, enabled: true }}
        onChange={onChange}
      />,
    );

    expect(DefaultAntigravitySmartRefreshSettings).toMatchObject({
      enabled: false,
      profile: "conservative",
      minCooldownSeconds: 600,
      maxHourlyRefreshes: 4,
      ultraLite5hDropPct: 25,
      ultraLiteWeeklyDropPct: 8,
      ultra5hDropPct: 15,
      ultraWeeklyDropPct: 5,
      pro5hDropPct: 30,
      proWeeklyDropPct: 12,
      free5hDropPct: 35,
      freeWeeklyDropPct: 15,
      lowQuotaAccelerate: false,
    });

    fireEvent.click(screen.getByTestId("smart-refresh-profile-balanced"));
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        profile: "balanced",
        minCooldownSeconds: 300,
        maxHourlyRefreshes: 6,
        ultraLite5hDropPct: 15,
        ultraLiteWeeklyDropPct: 5,
        ultra5hDropPct: 10,
        ultraWeeklyDropPct: 3,
        pro5hDropPct: 20,
        proWeeklyDropPct: 8,
        free5hDropPct: 25,
        freeWeeklyDropPct: 10,
        lowQuotaAccelerate: true,
      }),
    );

    fireEvent.click(screen.getByTestId("smart-refresh-profile-conservative"));
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        profile: "conservative",
        minCooldownSeconds: 600,
        maxHourlyRefreshes: 4,
        ultraLite5hDropPct: 25,
        ultraLiteWeeklyDropPct: 8,
        ultra5hDropPct: 15,
        ultraWeeklyDropPct: 5,
        pro5hDropPct: 30,
        proWeeklyDropPct: 12,
        free5hDropPct: 35,
        freeWeeklyDropPct: 15,
        lowQuotaAccelerate: false,
      }),
    );

    fireEvent.click(screen.getByTestId("smart-refresh-profile-sensitive"));
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        profile: "sensitive",
        minCooldownSeconds: 180,
        maxHourlyRefreshes: 10,
        ultraLite5hDropPct: 10,
        ultraLiteWeeklyDropPct: 3,
        ultra5hDropPct: 6,
        ultraWeeklyDropPct: 2,
        pro5hDropPct: 15,
        proWeeklyDropPct: 5,
        free5hDropPct: 20,
        freeWeeklyDropPct: 8,
        lowQuotaAccelerate: true,
      }),
    );

    expect(screen.getByTestId("smart-refresh-settings-card").textContent).toContain("≥ 180 秒");
  });

  it("wires inline validation and reauth alertAction buttons into compact and table rows", () => {
    const onOpenExternal = vi.fn();
    const onCopyText = vi.fn();
    const onReauth = vi.fn();
    const baseCtx = {
      isActive: false,
      privacyMode: false,
      nowMs: Date.now(),
      refreshing: false,
      onOpenExternal,
      onCopyText,
      onReauth,
    };

    const verifyAcc = {
      id: "ag-val",
      platform: "antigravity",
      identity: "verify@gmail.com",
      priority: 1,
      requiresReauth: false,
      quotaError: "VALIDATION_REQUIRED",
      hasCredentials: true,
      payload: { validationUrl: "https://accounts.google.com/verify" },
      quota: { isForbidden: true, buckets: [], models: [], credits: [], updatedAt: 1 },
      projection: {} as never,
      createdAt: 1,
      lastUsedAt: 1,
      lastRefreshedAt: 1,
    };
    const compact = antigravityAIPlugin.toCompactItem?.(verifyAcc as never, baseCtx);
    expect(compact?.alertAction).toBeTruthy();
    render(<div>{compact?.alertAction}</div>);
    fireEvent.click(screen.getByTestId("compact-ag-copy-validation-ag-val"));
    fireEvent.click(screen.getByTestId("compact-ag-verify-ag-val"));
    expect(onCopyText).toHaveBeenCalledWith(
      "https://accounts.google.com/verify",
      expect.stringContaining("验证链接"),
    );
    expect(onOpenExternal).toHaveBeenCalledWith("https://accounts.google.com/verify");
    cleanup();

    const pendingAcc = {
      ...verifyAcc,
      id: "ag-pending",
      quotaError: undefined,
      payload: { pendingOAuth: true },
      quota: { isForbidden: false, buckets: [], models: [], credits: [], updatedAt: 1 },
    };
    const row = antigravityAIPlugin.toTableRow?.(pendingAcc as never, baseCtx);
    expect(row?.alertAction).toBeTruthy();
    render(<div>{row?.alertAction}</div>);
    fireEvent.click(screen.getByTestId("table-ag-reauth-ag-pending"));
    expect(onReauth).toHaveBeenCalledWith("ag-pending");
  });

  it("renders circular header error icon with hover tooltip for passive quotaError and keeps inline banner when actionable", () => {
    vi.useFakeTimers();
    const baseCardCtx = {
      isActive: false,
      isSelected: false,
      isRecommended: false,
      isBusy: false,
      privacyMode: false,
      nowMs: Date.now(),
      onToggleSelect: vi.fn(),
      onSwitch: vi.fn(),
      onRefresh: vi.fn(),
      onDelete: vi.fn(),
      onEdit: vi.fn(),
      onOpenMeta: vi.fn(),
      onOpenDetail: vi.fn(),
      onOpenLaunch: vi.fn(),
    };

    const passiveErrAcc = {
      id: "ag-cli-err",
      platform: "antigravity",
      identity: "ds@outlook.com",
      priority: 1,
      requiresReauth: false,
      quotaError: "agy CLI 返回异常",
      hasCredentials: true,
      payload: {},
      quota: {
        subscriptionTier: "PRO",
        isForbidden: false,
        buckets: [{ key: "gemini_5h", label: "Gemini · 5h", percentage: 100 }],
        models: [],
        credits: [],
        updatedAt: 1,
      },
      projection: {} as never,
      createdAt: 1,
      lastUsedAt: 1,
      lastRefreshedAt: 1,
    };

    render(<AntigravityAccountCard ctx={{ ...baseCardCtx, account: passiveErrAcc as never }} />);
    // 纯报错不再撑开底部横幅，改为顶栏圆形红感叹号图标
    expect(screen.queryByText("agy CLI 返回异常")).toBeNull();
    const iconBtn = screen.getByTestId("ag-error-icon-ag-cli-err");
    fireEvent.mouseEnter(iconBtn);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    const tip = screen.getByTestId("ag-error-icon-ag-cli-err-tooltip");
    expect(tip.textContent).toContain("agy CLI 返回异常");
    cleanup();

    // 若包含可点击恢复操作（如去验证/复制链接），仍保留内联告警条而非折叠进图标
    const actionableAcc = {
      ...passiveErrAcc,
      id: "ag-val-err",
      quotaError: "VALIDATION_REQUIRED",
      payload: { validationUrl: "https://accounts.google.com/verify" },
      quota: { subscriptionTier: "PRO", isForbidden: true, buckets: [], models: [], credits: [], updatedAt: 1 },
    };
    render(
      <AntigravityAccountCard
        ctx={{
          ...baseCardCtx,
          account: actionableAcc as never,
          onOpenExternal: vi.fn(),
          onCopyText: vi.fn(),
        }}
      />,
    );
    expect(screen.queryByTestId("ag-error-icon-ag-val-err")).toBeNull();
    expect(screen.getByText("VALIDATION_REQUIRED")).toBeTruthy();
    expect(screen.getByText("去验证")).toBeTruthy();
    cleanup();

    // 失效账号也只显示感叹号，避免重复的“已失效”标签
    render(<AntigravityAccountCard ctx={{ ...baseCardCtx, account: { ...passiveErrAcc, id: "ag-disabled", status: "disabled", payload: { disabledReason: "旧的失效原因" } } as never }} />);
    const disabledIcon = screen.getByTestId("ag-error-icon-ag-disabled");
    fireEvent.mouseEnter(disabledIcon);
    act(() => { vi.advanceTimersByTime(150); });
    expect(screen.getByTestId("ag-error-icon-ag-disabled-tooltip").textContent).toContain("agy CLI 返回异常");
    expect(screen.queryByText("已失效")).toBeNull();
    cleanup();

    // 存量 CLI 登录错误即使残留验证链接，也只显示顶栏感叹号
    const signInErrAcc = {
      ...passiveErrAcc,
      id: "ag-signin-err",
      requiresReauth: true,
      payload: { validationUrl: "https://accounts.google.com/verify" },
      quotaError: "Error: Please sign in to view account usage. Launch the CLI without arguments to sign in.",
    };
    render(
      <AntigravityAccountCard
        ctx={{
          ...baseCardCtx,
          account: signInErrAcc as never,
          onReauth: vi.fn(),
          onOpenExternal: vi.fn(),
          onCopyText: vi.fn(),
        }}
      />,
    );
    expect(screen.getByTestId("ag-error-icon-ag-signin-err")).toBeTruthy();
    expect(screen.queryByText("去验证")).toBeNull();
    expect(screen.queryByTestId("ag-reauth-ag-signin-err")).toBeNull();
  });

  it("formats ULTRA 5X/20X tiers, enforces weekly-exhausted gating, and renders agyError", () => {
    expect(formatAntigravityTier("ULTRA LITE")).toBe("ULTRA 5X");
    expect(formatAntigravityTier("ULTRA")).toBe("ULTRA 20X");

    const nowMs = 2_000_000;
    const gated = getEffectiveAntigravityQuota(
      [
        { key: "gemini:5h", group: "gemini", period: "5h", label: "Gemini 5h", percentage: 20, resetAt: 1_000_000 },
        { key: "gemini:weekly", group: "gemini", period: "weekly", label: "Gemini Weekly", percentage: 0, exhausted: true, resetAt: 5_000_000 },
      ],
      nowMs,
    );
    expect(gated.buckets[0]?.effective.percentage).toBe(100);
    expect(gated.buckets[0]?.effective.resetLabel).toBe("受周限额阻断");
    expect(gated.minPercentage).toBe(0);

    const unblocked = getEffectiveAntigravityQuota(
      [
        { key: "gemini:5h", group: "gemini", period: "5h", label: "Gemini 5h", percentage: 0, exhausted: true },
        { key: "gemini:weekly", group: "gemini", period: "weekly", label: "Gemini Weekly", percentage: 0, exhausted: true, resetAt: 1_000_000 },
      ],
      nowMs,
    );
    expect(unblocked.buckets[0]?.effective.percentage).toBe(100);
    expect(unblocked.buckets[1]?.effective.percentage).toBe(100);

    const forbidden = getEffectiveAntigravityQuota(
      [{ key: "gemini:5h", group: "gemini", period: "5h", label: "Gemini 5h", percentage: 15, resetAt: 1_000_000 }],
      nowMs,
      { isForbidden: true },
    );
    expect(forbidden.buckets[0]?.effective.percentage).toBe(15);

    const mixedPools = getEffectiveAntigravityQuota(
      [
        { key: "gemini:5h", group: "gemini", period: "5h", label: "Gemini · 5h", percentage: 100, resetAt: 5_000_000 },
        { key: "gemini:weekly", group: "gemini", period: "weekly", label: "Gemini · Weekly", percentage: 99, resetAt: 9_000_000 },
        { key: "claude:5h", group: "claude", period: "5h", label: "Claude · 5h", percentage: 100, resetAt: 5_000_000 },
        { key: "claude:weekly", group: "claude", period: "weekly", label: "Claude · Weekly", percentage: 54, resetAt: 6_000_000 },
      ],
      nowMs,
    );
    expect(mixedPools.buckets).toHaveLength(4);
    expect(mixedPools.minPercentage).toBe(99);

    const claudeOnly = getEffectiveAntigravityQuota(
      [{ key: "claude:weekly", group: "claude", period: "weekly", label: "Claude · Weekly", percentage: 35, resetAt: 6_000_000 }],
      nowMs,
    );
    expect(claudeOnly.minPercentage).toBe(35);

    render(
      <AntigravityDetailBody
        ctx={{
          account: {
            id: "ag-diag",
            platform: "antigravity",
            identity: "diag@example.com",
            priority: 1,
            requiresReauth: false,
            hasCredentials: true,
            payload: { agyError: "CLI timeout fallback" },
            quota: { subscriptionTier: "ULTRA LITE", buckets: [], models: [], credits: [], updatedAt: nowMs },
            projection: {} as never,
            createdAt: 1,
            lastUsedAt: 1,
            lastRefreshedAt: 1,
          } as never,
          privacyMode: false,
          nowMs,
        }}
      />,
    );
    expect(screen.getByText("ULTRA 5X")).toBeTruthy();
    expect(screen.getByText("CLI timeout fallback")).toBeTruthy();
  });

  it("renders stopExternalAcp toggle in Antigravity linkage settings and defaults to enabled", () => {
    const onChange = vi.fn();
    const node = antigravityAIPlugin.renderLinkageSettingsSection?.({
      platform: "antigravity",
      settings: { syncIde: true, syncCli: true },
      onChange,
    });
    render(<div>{node}</div>);

    const toggle = screen.getByRole("switch", { name: "切号时清理外部 ACP/CLI 进程" });
    expect(toggle.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(toggle);
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ stopExternalAcp: false }));
  });

  it("merges model list into detail view, places detail button on far left of actions, and moves export into overflow menu", () => {
    const onOpenDetail = vi.fn();
    const onOpenMeta = vi.fn();
    const onExport = vi.fn();
    const acc = {
      id: "ag-merged",
      platform: "antigravity",
      identity: "merged@example.com",
      priority: 1,
      requiresReauth: false,
      hasCredentials: true,
      payload: {},
      quota: {
        subscriptionTier: "PRO",
        buckets: [{ key: "gemini:5h", group: "gemini", period: "5h", label: "Gemini · 5h", percentage: 80 }],
        models: [
          { name: "gemini-4-hydrogen-high", displayName: "Gemini 4 Hydrogen (High)", percentage: 80, resetAt: 5_000_000 },
        ],
        credits: [],
        updatedAt: 2_000_000,
      },
      projection: {} as never,
      createdAt: 1,
      lastUsedAt: 1,
      lastRefreshedAt: 1,
    };
    render(
      <AntigravityAccountCard
        ctx={{
          account: acc as never,
          isActive: false,
          isSelected: false,
          isRecommended: false,
          isBusy: false,
          privacyMode: false,
          nowMs: 2_000_000,
          onToggleSelect: vi.fn(),
          onSwitch: vi.fn(),
          onRefresh: vi.fn(),
          onDelete: vi.fn(),
          onOpenMeta,
          onOpenDetail,
          onExport,
          onOpenLaunch: vi.fn(),
        }}
      />,
    );

    expect(screen.queryByTestId("ag-export-ag-merged")).toBeNull();
    const detailBtn = screen.getByTestId("ag-detail-ag-merged");
    expect(detailBtn.parentElement?.firstElementChild).toBe(detailBtn);
    fireEvent.click(detailBtn);
    expect(onOpenDetail).toHaveBeenCalledWith();

    fireEvent.click(screen.getByTestId("ag-more-ag-merged"));
    expect(screen.queryByText("查看模型列表")).toBeNull();
    expect(screen.queryByText("查看详情")).toBeNull();
    expect(screen.getByText("多选")).toBeTruthy();
    expect(screen.getByText("移入回收站")).toBeTruthy();
    fireEvent.click(screen.getByTestId("ag-export-ag-merged"));
    expect(onExport).toHaveBeenCalledWith("merged@example.com");
    cleanup();

    render(
      <AntigravityDetailBody
        ctx={{ account: acc as never, privacyMode: false, nowMs: 2_000_000 }}
      />,
    );
    expect(screen.getByText("订阅等级")).toBeTruthy();
    expect(screen.getByText("全部模型配额明细 (1)")).toBeTruthy();
    expect(screen.getByText("Gemini 4 Hydrogen (High)")).toBeTruthy();
  });
});
