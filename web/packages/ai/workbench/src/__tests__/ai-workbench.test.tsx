import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppEnvironmentProvider, type BackendClient } from "@motehalo/app-desktop-ipc";
import type { OperationTraceManager } from "@motehalo/core-persistence";
import {
  clearAIPlatformPlugins,
  DefaultGlobalAISettings,
  registerAIPlatformPlugin,
  type OverviewSnapshot,
  type PlatformDescriptor,
  type PlatformSnapshot,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import {
  AccountCardFooter,
  AccountCardHeader,
  AIHubSettingsDialog,
  AIRuntimeProvider,
  BackupExportDialog,
  CompactAccountGrid,
  CompactAccountTable,
  GroupTagManagerDialog,
  ImportWizardDialog,
  InstancesPanel,
  LocalUsageScanDialog,
  ProgressBanner,
  QuotaRefreshStrategyDialog,
  SortableCardShell,
  StandardPlatformWorkbench,
} from "../index";
import { AccountMetaDialog } from "../dialogs/account/AccountMetaDialog";
import { AccountFilterPopover } from "../components/AccountFilterPopover";
import { AIEmptyState } from "../components/AIEmptyState";
import { ImportWizardTokenTab } from "../dialogs/import-export/ImportWizardTokenTab";
import { AccountMetaWithSubDialogs } from "../dialogs/account/meta/AccountMetaSubDialogs";
import { AutoSwitchStormBanner } from "../panels/automation/AutoSwitchStatusBanners";
import { AutoSwitchCandidatePickerModal } from "../panels/automation/AutoSwitchCandidatePickerModal";

afterEach(() => {
  cleanup();
});

const MOCK_DESC: PlatformDescriptor = {
  id: "demo",
  displayName: "Demo AI",
  shortName: "Demo",
  microCode: "DM",
  brandColorLight: "#2563EB",
  brandColorDark: "#60A5FA",
  glyphKind: "demo",
  subtitle: "测试用虚拟平台",
  order: 1,
  defaultPinned: true,
  supportsOAuth: true,
  supportsCheckin: false,
  supportsUsage: false,
  supportsLive: false,
  supportsMulti: true,
  supportsWakeup: false,
};

const MOCK_ACC: PublicAccountEnvelope = {
  id: "acc-1",
  platform: "demo",
  identity: "alice@demo.test",
  displayName: "Alice",
  priority: 1,
  requiresReauth: false,
  hasCredentials: true,
  projection: {
    id: "acc-1",
    platform: "demo",
    title: "Alice",
    subtitle: "alice@demo.test",
    planLabel: "Pro",
    tierKey: "pro",
    health: "healthy",
    score: 88,
    remainingPct: 88,
    primaryMetric: "88%",
    searchHaystack: "alice@demo.test pro",
    canRefresh: true,
    canSwitch: true,
    canCheckin: false,
    eligibleForAuto: true,
    quotaChips: [{ label: "5h 窗口", percentage: 88, valueText: "88%" }],
  },
  createdAt: 1700000000000,
  lastUsedAt: 1700000000000,
  lastRefreshedAt: 1700000000000,
};

const MOCK_SNAP: PlatformSnapshot = {
  platform: "demo",
  revision: 1,
  descriptor: MOCK_DESC,
  activeAccountId: "acc-1",
  accounts: [MOCK_ACC],
  summary: {
    platform: "demo",
    total: 1,
    healthy: 1,
    abnormal: 0,
    activeAccount: MOCK_ACC.projection,
  },
  client: {
    platform: "demo",
    displayName: "Demo AI",
    detected: true,
    running: false,
    clientExeExists: true,
    diskMatched: true,
  },
  groups: [],
  tags: [],
  instances: [],
  wakeupTasks: [],
  platformSettings: {},
  globalSettings: {
    privacyMode: false,
    displayCurrency: "USD",
    pricingMode: "standard",
    wakeupRiskAccepted: false,
    autoBackup: { enabled: false, intervalHours: 24, retentionDays: 7, maxCount: 10, format: "vault" },
    refreshStrategy: {
      mode: "hybrid",
      activeRefreshMinutes: 0,
      autoRefreshMinutes: 0,
      foregroundRefreshEnabled: true,
      quietHoursEnabled: false,
      quietHoursStart: "23:00",
      quietHoursEnd: "07:00",
      resetDueAutoVerify: true,
      localPollSeconds: 30,
      budgetSourceMode: "auto",
      floorClampPct: 0,
      crossResetVirtualAnchor: true,
      remoteGapAntiPollution: true,
      lowQuotaPreGuardVerify: true,
      localCalcDebugLog: false,
    },
  },
  proxyProfiles: [],
  fingerprintProfiles: [],
  accountProxies: {},
  accountFingerprints: {},
  updatedAtMs: 1700000000000,
};

const MOCK_OVERVIEW: OverviewSnapshot = {
  revision: 1,
  catalog: [MOCK_DESC],
  globalSettings: MOCK_SNAP.globalSettings,
  platforms: [
    {
      descriptor: MOCK_DESC,
      revision: 1,
      activeAccountId: "acc-1",
      summary: MOCK_SNAP.summary,
      client: MOCK_SNAP.client,
      accounts: [MOCK_ACC.projection],
    },
  ],
  totalAccounts: 1,
  healthyAccounts: 1,
  abnormalAccounts: 0,
  recycledCount: 0,
  detectedClients: 1,
  updatedAtMs: 1700000000000,
};

function createFakeBackend(): BackendClient {
  return {
    call: vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      return {};
    }),
    subscribe: vi.fn(() => () => {}),
    onStatusChange: vi.fn(() => () => {}),
    getStatus: () => "connected",
  } as unknown as BackendClient;
}

const fakeTraceManager = {
  get: () => undefined,
  set: () => {},
  subscribe: () => () => {},
} as unknown as OperationTraceManager;

describe("@motehalo/ai-workbench", () => {
  it("renders StandardPlatformWorkbench with plugin-provided card", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span data-testid="demo-icon">D</span>,
      renderAccountCard: (ctx) => <div data-testid={`custom-card-${ctx.account.id}`}>{ctx.account.projection.title}</div>,
    });

    render(
      <AppEnvironmentProvider value={{ backend: createFakeBackend(), traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("ai-platform-page-demo")).toBeTruthy();
      expect(screen.getByTestId("aihub-toolbar")).toBeTruthy();
      expect(screen.getByTestId("custom-card-acc-1")).toBeTruthy();
    });
    expect(screen.getByText("账号")).toBeTruthy();
    clearAIPlatformPlugins();
  });

  it("renders error card with retry button instead of infinite skeleton when loadPlatform fails", async () => {
    clearAIPlatformPlugins();
    let fail = true;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getPlatformSnapshot") {
          if (fail) throw new Error("method MoteHalo.Invoke is not bound");
          return MOCK_SNAP;
        }
        return MOCK_OVERVIEW;
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span data-testid="demo-icon">D</span>,
      renderAccountCard: (ctx) => <div data-testid={`custom-card-${ctx.account.id}`}>{ctx.account.projection.title}</div>,
    });

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("aihub-load-error")).toBeTruthy();
    });
    expect(screen.queryByTestId("aihub-loading-skeleton")).toBeNull();
    expect(screen.getByText("method MoteHalo.Invoke is not bound")).toBeTruthy();

    fail = false;
    screen.getByText("重试").click();
    await waitFor(() => {
      expect(screen.getByTestId("custom-card-acc-1")).toBeTruthy();
    });
    clearAIPlatformPlugins();
  });

  it("renders dual-track ProgressBanner with visible and hidden tracks and real labels", () => {
    render(
      <ProgressBanner
        progress={{
          taskId: "t1",
          kind: "refresh_all",
          completed: 2,
          done: 2,
          total: 5,
          succeeded: 2,
          failed: 0,
          activeTrack: "visible",
          currentLabel: "alice@demo.test",
          status: "running",
          tracks: [
            {
              key: "visible",
              label: "当前筛选可见",
              completed: 2,
              done: 2,
              total: 3,
              succeeded: 2,
              failed: 0,
              currentLabel: "alice@demo.test",
              status: "running",
            },
            {
              key: "hidden",
              label: "已筛选隐藏",
              completed: 0,
              done: 0,
              total: 2,
              succeeded: 0,
              failed: 0,
              status: "pending",
            },
          ],
        }}
        onDismiss={() => {}}
      />,
    );

    const banner = screen.getByTestId("aihub-progress-banner");
    expect(banner.textContent).toContain("当前筛选可见");
    expect(banner.textContent).toContain("已筛选隐藏");
    expect(banner.textContent).toContain("alice@demo.test");
    expect(screen.getByTestId("aihub-progress-track-visible")).toBeTruthy();
    expect(screen.getByTestId("aihub-progress-track-hidden")).toBeTruthy();
  });

  it("separates newly checked-in, already checked-in and failed counts for batch_checkin", () => {
    render(
      <ProgressBanner
        progress={{
          taskId: "chk-1",
          kind: "batch_checkin",
          done: 4,
          completed: 4,
          total: 4,
          succeeded: 1,
          already: 2,
          failed: 1,
          status: "completed",
        }}
        onDismiss={() => {}}
      />,
    );
    const text = screen.getByTestId("aihub-progress-banner").textContent ?? "";
    expect(text).toContain("1新签");
    expect(text).toContain("2已签");
    expect(text).toContain("1失败");
  });

  it("shows a stop button on running batch refresh that cancels the task, and marks cancelled state", () => {
    const onCancel = vi.fn();
    const { rerender } = render(
      <ProgressBanner
        progress={{ taskId: "rf_1", kind: "batch_refresh", done: 1, completed: 1, total: 3, succeeded: 1, failed: 0, status: "running" }}
        onDismiss={() => {}}
        onCancel={onCancel}
      />,
    );
    fireEvent.click(screen.getByTestId("aihub-progress-cancel"));
    expect(onCancel).toHaveBeenCalledWith("rf_1");

    rerender(
      <ProgressBanner
        progress={{ taskId: "rf_1", kind: "batch_refresh", done: 1, completed: 1, total: 3, succeeded: 1, failed: 0, status: "cancelled" }}
        onDismiss={() => {}}
        onCancel={onCancel}
      />,
    );
    expect(screen.queryByTestId("aihub-progress-cancel")).toBeNull();
    expect(screen.getByTestId("aihub-progress-banner").textContent).toContain("已终止");
  });

  it("shows a stop button for running batch_checkin and labels it as stopping the check-in", () => {
    const onCancel = vi.fn();
    render(
      <ProgressBanner
        progress={{ taskId: "chk_1", kind: "batch_checkin", done: 4, completed: 4, total: 8, succeeded: 0, already: 4, failed: 0, status: "running" }}
        onDismiss={() => {}}
        onCancel={onCancel}
      />,
    );
    const btn = screen.getByTestId("aihub-progress-cancel");
    expect(btn.getAttribute("aria-label")).toBe("终止签到");
    fireEvent.click(btn);
    expect(onCancel).toHaveBeenCalledWith("chk_1");
  });

  it("exports encrypted bundle via native host.pickSavePath dialog", async () => {
    const backendCall = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "host.pickSavePath") return { path: "D:\\exports\\motehalo-backup.json" };
      if (method === "ai.exportData") {
        return {
          payload: "{}",
          savedPath: "D:\\exports\\motehalo-backup.json",
          decryptorPath: "D:\\exports\\motehalo-offline-decryptor.html",
          count: 1,
        };
      }
      return {};
    });
    const backend = {
      call: backendCall,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <BackupExportDialog
            open
            initialTab="export"
            platform="demo"
            onClose={() => {}}
          />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    fireEvent.change(screen.getByTestId("export-passphrase-input"), { target: { value: "secret123" } });
    fireEvent.click(screen.getByTestId("export-save-file-btn"));

    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith(
        "host.pickSavePath",
        expect.objectContaining({ defaultName: expect.stringContaining(".json") }),
      );
      expect(backendCall).toHaveBeenCalledWith(
        "ai.exportData",
        expect.objectContaining({ savePath: "D:\\exports\\motehalo-backup.json" }),
      );
    });
  });

  it("preserves independent per-platform customProfile across preset mode toggles and auto-saves with recompute", async () => {
    const onSaveStrategy = vi.fn(async () => {});
    const onAfterSaveRecompute = vi.fn();
    const liveDesc: PlatformDescriptor = { ...MOCK_DESC, supportsLive: true };
    const customSettings = {
      ...MOCK_SNAP.globalSettings,
      platformStrategiesMigratedV1: true,
      platformStrategies: {
        demo: {
          strategy: {
            ...MOCK_SNAP.globalSettings.refreshStrategy,
            mode: "custom" as const,
            localPollSeconds: 60,
            floorClampPct: 3,
          },
          customProfile: {
            ...MOCK_SNAP.globalSettings.refreshStrategy,
            mode: "custom" as const,
            localPollSeconds: 60,
            floorClampPct: 3,
          },
          pricingMode: "standard" as const,
        },
      },
    };

    render(
      <QuotaRefreshStrategyDialog
        open
        catalog={[liveDesc]}
        settings={customSettings}
        onClose={() => {}}
        onSaveStrategy={onSaveStrategy}
        onAfterSaveRecompute={onAfterSaveRecompute}
      />,
    );

    // 切到 local_first 预设再切回 custom，自定义参数应保持 localPollSeconds=60 不丢失并自动保存
    fireEvent.click(screen.getByTestId("qrs-mode-local_first"));
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "demo",
        expect.objectContaining({
          strategy: expect.objectContaining({ mode: "local_first", localPollSeconds: 10 }),
        }),
      );
    });
    fireEvent.click(screen.getByTestId("qrs-mode-custom"));

    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "demo",
        expect.objectContaining({
          strategy: expect.objectContaining({ mode: "custom", localPollSeconds: 60, floorClampPct: 3 }),
          customProfile: expect.objectContaining({ localPollSeconds: 60, floorClampPct: 3 }),
        }),
      );
      expect(onAfterSaveRecompute).toHaveBeenCalledWith("demo");
    });
  });

  it("guards cockpit_json plaintext export behind explicit risk confirmation checkbox", async () => {
    const backendCall = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "host.pickSavePath") return { path: "D:\\exports\\cockpit_demo.json" };
      if (method === "ai.exportData") {
        return { content: "[]", savedPath: "D:\\exports\\cockpit_demo.json", accountCount: 1 };
      }
      return {};
    });
    const backend = {
      call: backendCall,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <BackupExportDialog open initialTab="export" platform="demo" onClose={() => {}} />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    fireEvent.click(screen.getByTestId("export-mode-cockpit_json"));
    const saveBtn = screen.getByTestId("export-save-file-btn") as HTMLButtonElement;
    const copyBtn = screen.getByTestId("export-copy-btn") as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);
    expect(copyBtn.disabled).toBe(true);

    fireEvent.click(screen.getByTestId("export-cockpit-ack"));
    expect(saveBtn.disabled).toBe(false);
    expect(copyBtn.disabled).toBe(false);

    fireEvent.click(saveBtn);
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith(
        "host.pickSavePath",
        expect.objectContaining({ defaultName: expect.stringMatching(/^cockpit_demo_.*\.json$/) }),
      );
      expect(backendCall).toHaveBeenCalledWith(
        "ai.exportData",
        expect.objectContaining({ mode: "cockpit_json", platform: "demo" }),
      );
    });
  });

  it("syncs plugin resolveRefreshPresetPatch and auto-saves immediately on preset mode switch", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span>D</span>,
      renderAccountCard: () => null,
      resolveRefreshPresetPatch: (mode, current) => ({
        ...current,
        presetSyncedMode: mode,
      }),
    });
    const onSaveStrategy = vi.fn(async () => {});

    render(
      <QuotaRefreshStrategyDialog
        open
        catalog={[MOCK_DESC]}
        settings={MOCK_SNAP.globalSettings}
        platformSettingsByPlatform={{ demo: { existing: true } }}
        onClose={() => {}}
        onSaveStrategy={onSaveStrategy}
      />,
    );

    fireEvent.click(screen.getByTestId("qrs-mode-remote_first"));
    fireEvent.click(screen.getByRole("button", { name: "已知晓风险，确认切换" }));

    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenCalledWith(
        "demo",
        expect.objectContaining({
          strategy: expect.objectContaining({ mode: "remote_first" }),
          pluginSettings: expect.objectContaining({ existing: true, presetSyncedMode: "remote_first" }),
        }),
      );
    });
    clearAIPlatformPlugins();
  });

  it("keeps defaultAutoRefreshDisabled platforms unchecked by default in hybrid mode and isolates edits per platform", async () => {
    const optOutDesc: PlatformDescriptor = {
      ...MOCK_DESC,
      id: "optout",
      displayName: "OptOut Platform",
      defaultAutoRefreshDisabled: true,
    };
    const onSaveStrategy = vi.fn(async () => {});
    render(
      <QuotaRefreshStrategyDialog
        open
        catalog={[MOCK_DESC, optOutDesc]}
        settings={MOCK_SNAP.globalSettings}
        onClose={() => {}}
        onSaveStrategy={onSaveStrategy}
      />,
    );

    // Demo AI 默认开启自动刷新
    const demoSwitch = screen.getByRole("switch", { name: "Demo AI 参与自动刷新" });
    expect(demoSwitch.getAttribute("aria-checked")).toBe("true");

    // 切换到 OptOut Platform：默认关闭自动刷新，且仅修改 OptOut 时只保存 optout 绝不串改 demo
    fireEvent.click(screen.getByTestId("qrs-plat-tab-optout"));
    const optOutSwitch = screen.getByRole("switch", { name: "OptOut Platform 参与自动刷新" });
    expect(optOutSwitch.getAttribute("aria-checked")).toBe("false");

    fireEvent.click(optOutSwitch);
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenCalledTimes(1);
      expect(onSaveStrategy).toHaveBeenCalledWith(
        "optout",
        expect.objectContaining({
          strategy: expect.objectContaining({
            mode: "custom",
            platformAutoRefresh: { optout: true },
          }),
        }),
      );
    });

    // 切回 Demo AI 仍保持原样 hybrid
    fireEvent.click(screen.getByTestId("qrs-plat-tab-demo"));
    expect(screen.getByTestId("qrs-mode-hybrid").getAttribute("aria-checked")).toBe("true");
  });

  it("shows token keepalive toggle only for capable platforms and preserves mode and toggle across preset changes", async () => {
    const keepaliveDesc: PlatformDescriptor = {
      ...MOCK_DESC,
      id: "keeperplat",
      displayName: "Keeper AI",
      supportsTokenKeepalive: true,
    };
    const noKeepaliveDesc: PlatformDescriptor = {
      ...MOCK_DESC,
      id: "nokeepr",
      displayName: "Static AI",
      supportsTokenKeepalive: false,
    };
    const onSaveStrategy = vi.fn(async () => {});
    render(
      <QuotaRefreshStrategyDialog
        open
        catalog={[keepaliveDesc, noKeepaliveDesc]}
        settings={MOCK_SNAP.globalSettings}
        onClose={() => {}}
        onSaveStrategy={onSaveStrategy}
      />,
    );

    const toggle = screen.getByRole("switch", { name: "Keeper AI 后台 OAuth 令牌自动保活" });
    expect(toggle.getAttribute("aria-checked")).toBe("true");

    fireEvent.click(toggle);
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenCalledWith(
        "keeperplat",
        expect.objectContaining({
          strategy: expect.objectContaining({
            mode: "hybrid",
            tokenKeepaliveEnabled: false,
          }),
        }),
      );
    });

    // 切换预设到 manual_only 时，必须保留已关闭的 tokenKeepaliveEnabled=false
    fireEvent.click(screen.getByTestId("qrs-mode-manual_only"));
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "keeperplat",
        expect.objectContaining({
          strategy: expect.objectContaining({
            mode: "manual_only",
            tokenKeepaliveEnabled: false,
          }),
        }),
      );
    });

    // 不支持保活的平台绝不展示保活开关
    fireEvent.click(screen.getByTestId("qrs-plat-tab-nokeepr"));
    expect(screen.queryByRole("switch", { name: "Static AI 后台 OAuth 令牌自动保活" })).toBeNull();
  });

  it("defaults platforms declaring defaultStrategyMode='local_first' to local mode while siblings default to hybrid and allow switching to hybrid", async () => {
    const localDefaultDesc: PlatformDescriptor = {
      ...MOCK_DESC,
      id: "localplat",
      displayName: "Local Default AI",
      supportsLive: true,
      defaultStrategyMode: "local_first",
      defaultPollingOffInHybrid: true,
    };
    const siblingDesc: PlatformDescriptor = {
      ...MOCK_DESC,
      id: "siblingplat",
      displayName: "Sibling AI",
    };
    const onSaveStrategy = vi.fn(async () => {});
    render(
      <QuotaRefreshStrategyDialog
        open
        catalog={[localDefaultDesc, siblingDesc]}
        settings={DefaultGlobalAISettings}
        onClose={() => {}}
        onSaveStrategy={onSaveStrategy}
      />,
    );

    expect(screen.getByTestId("qrs-mode-local_first").getAttribute("aria-checked")).toBe("true");
    expect(screen.getByRole("switch", { name: "Local Default AI 参与自动刷新" }).getAttribute("aria-checked")).toBe("false");
    expect(screen.getByRole("switch", { name: "切回前台自动刷新当前活跃号" }).getAttribute("aria-checked")).toBe("false");
    expect(screen.getByTestId("qrs-auto-refresh-dependents").className).toContain("opacity-60");
    fireEvent.click(screen.getByRole("tab", { name: /本地计算与日志/ }));
    expect(screen.getByTestId("qrs-poll-10").getAttribute("aria-checked")).toBe("true");

    // 开关本地调试日志不破坏「本地」预设模式，且切回「混合」时保留
    fireEvent.click(screen.getByRole("switch", { name: "开启本地计算调试日志" }));
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "localplat",
        expect.objectContaining({
          strategy: expect.objectContaining({ mode: "local_first", localCalcDebugLog: true }),
        }),
      );
    });
    expect(screen.getByTestId("qrs-mode-local_first").getAttribute("aria-checked")).toBe("true");

    // 另一平台不支持本地推算：保持默认「混合」且隐藏「本地」档位
    fireEvent.click(screen.getByTestId("qrs-plat-tab-siblingplat"));
    expect(screen.getByTestId("qrs-mode-hybrid").getAttribute("aria-checked")).toBe("true");
    expect(screen.queryByTestId("qrs-mode-local_first")).toBeNull();

    // 切回 localplat 后仍可手动切换回「混合」模式并保留调试日志状态
    fireEvent.click(screen.getByTestId("qrs-plat-tab-localplat"));
    fireEvent.click(screen.getByTestId("qrs-mode-hybrid"));
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "localplat",
        expect.objectContaining({
          strategy: expect.objectContaining({ mode: "hybrid", localCalcDebugLog: true }),
        }),
      );
    });
  });

  it("hides lowQuotaPreGuardVerify when autoSwitchUnsupported and keeps preset plugin values authoritative over stale native settings", () => {
    const noAutoSwitchLive: PlatformDescriptor = {
      ...MOCK_DESC,
      id: "aglike",
      displayName: "AG Like",
      supportsLive: true,
      autoSwitchUnsupported: true,
      defaultStrategyMode: "local_first",
      defaultPollingOffInHybrid: true,
    };
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "aglike",
      displayName: "AG Like",
      shortName: "AG",
      route: "/ai/aglike",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 99,
      renderIcon: () => null,
      renderAccountCard: () => null,
      resolveRefreshPresetPatch: (mode) => ({ smartRefresh: { enabled: mode === "hybrid" } }),
      renderRefreshStrategyExtra: ({ settings }) => (
        <div data-testid="aglike-extra">{String((settings.smartRefresh as { enabled?: boolean })?.enabled)}</div>
      ),
    });
    render(
      <QuotaRefreshStrategyDialog
        open
        catalog={[noAutoSwitchLive]}
        settings={{
          ...DefaultGlobalAISettings,
          platformStrategies: {
            aglike: {
              strategy: { ...DefaultGlobalAISettings.refreshStrategy, mode: "local_first", platformAutoRefresh: { aglike: false } },
              pricingMode: "standard",
              pluginSettings: { smartRefresh: { enabled: true } },
            },
          },
        }}
        platformSettingsByPlatform={{ aglike: { smartRefresh: { enabled: true } } }}
        onClose={() => {}}
        onSaveStrategy={async () => {}}
      />,
    );
    expect(screen.getByTestId("aglike-extra").textContent).toBe("false");
    fireEvent.click(screen.getByRole("tab", { name: /本地计算与日志/ }));
    expect(screen.queryByRole("switch", { name: "推算跌破自动切号阈值时提前远端核验" })).toBeNull();
    clearAIPlatformPlugins();
  });

  it("renders full-height platform sidebar without bottom footer and puts tabs inside right pane", () => {
    const other = { ...MOCK_DESC, id: "other", displayName: "Other AI" };
    render(
      <QuotaRefreshStrategyDialog
        open
        initialTab="schedule"
        catalog={[MOCK_DESC, other]}
        settings={MOCK_SNAP.globalSettings}
        onClose={() => {}}
        onSaveStrategy={async () => {}}
      />,
    );
    expect(screen.queryByTestId("qrs-save-btn")).toBeNull();
    expect(screen.queryByTestId("qrs-preset-locked-banner")).toBeNull();
    const nav = screen.getByRole("navigation", { name: "平台策略" });
    const rightPane = screen.getByTestId("qrs-right-pane");
    expect(nav.className).toContain("h-full");
    expect(nav.className).toContain("w-[168px]");
    expect(nav.querySelectorAll(".rounded-full").length).toBe(0);
    expect(rightPane.querySelector("h2")).toBeNull();
    expect(rightPane.contains(screen.getByRole("tab", { name: /刷新与调度/ }))).toBe(true);
    expect(rightPane.contains(screen.getByRole("tab", { name: /本地计算与日志/ }))).toBe(true);
    expect(screen.getByTestId("qrs-platform-panel-demo")).toBeTruthy();

    fireEvent.click(screen.getByTestId("qrs-plat-tab-other"));
    expect(screen.getByTestId("qrs-platform-panel-other")).toBeTruthy();
    expect(screen.getByTestId("qrs-plat-tab-other").getAttribute("aria-current")).toBe("page");
  });

  it("refreshes AccountMetaDialog draft state when reopened for the same account after props update", () => {
    const baseProps = {
      account: { ...MOCK_ACC, notes: "initial-note" },
      groups: [],
      tags: [],
      fallbackTags: [],
      proxyProfiles: [],
      fingerprintProfiles: [],
      accountProxy: { mode: "inherit" as const },
      accountFingerprintId: "",
      onClose: () => {},
      onSaveMeta: async () => true,
      onSaveAccountProxy: async () => true,
    };
    const { rerender } = render(<AccountMetaDialog {...baseProps} open />);
    expect((screen.getByDisplayValue("initial-note") as HTMLInputElement).value).toBe("initial-note");
    expect(screen.getByLabelText("账号绑定代理").textContent).toContain("跟随平台默认 / 系统代理");

    // Close and update proxy/notes externally, then reopen for the SAME account id
    rerender(<AccountMetaDialog {...baseProps} open={false} />);
    rerender(
      <AccountMetaDialog
        {...baseProps}
        open
        account={{ ...MOCK_ACC, notes: "updated-note" }}
        accountProxy={{ mode: "direct" }}
      />,
    );
    expect((screen.getByDisplayValue("updated-note") as HTMLTextAreaElement).value).toBe("updated-note");
    expect(screen.getByLabelText("账号绑定代理").textContent).toContain("强制直连（绕过代理）");
  });

  it("supports inline group creation, full custom proxy config + probe, fingerprint generation, and dirty-only Ctrl+Enter save", async () => {
    const onSaveMeta = vi.fn(async () => true);
    const onSaveAccountProxy = vi.fn(async () => true);
    const onSaveAccountFingerprint = vi.fn(async () => true);
    const onCreateGroup = vi.fn(async () => "grp-new");
    const onProbeProxy = vi.fn(async () => ({
      reachable: true,
      exitIp: "1.2.3.4",
      countryCode: "US",
      countryMatched: true,
      latencyMs: 88,
      checkedAt: Date.now(),
    }));
    const onGenerateFingerprint = vi.fn(async () => ({
      id: "fp-gen-1",
      name: "demo 专用指纹",
      source: "generated" as const,
      machineId: "mach-1234567890",
      macMachineId: "mac-1",
      devDeviceId: "dev-1",
      sqmId: "sqm-1",
      serviceMachineId: "svc-1",
      cliMachineId: "cli-1",
      createdAt: 1,
      updatedAt: 1,
    }));
    const onClose = vi.fn();
    const baseProps = {
      account: { ...MOCK_ACC, notes: "note-a", groupId: "" },
      groups: [],
      tags: [],
      fallbackTags: [],
      proxyProfiles: [],
      fingerprintProfiles: [],
      accountProxy: { mode: "inherit" as const },
      accountFingerprintId: "",
      onClose,
      onSaveMeta,
      onSaveAccountProxy,
      onSaveAccountFingerprint,
      onCreateGroup,
      onProbeProxy,
      onGenerateFingerprint,
    };

    const { rerender } = render(<AccountMetaDialog {...baseProps} open />);
    const saveBtn = screen.getByTestId("meta-save-btn") as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);

    // Inline group creation inside the group dropdown popover preserves draft edits
    fireEvent.change(screen.getByTestId("meta-notes-input"), { target: { value: "note-updated" } });
    fireEvent.click(screen.getByTestId("meta-group-select"));
    expect(screen.getByTestId("meta-group-popover")).toBeTruthy();
    fireEvent.change(screen.getByTestId("meta-new-group-input"), { target: { value: "工作组" } });
    fireEvent.click(screen.getByTestId("meta-create-group-btn"));
    await waitFor(() => expect(onCreateGroup).toHaveBeenCalledWith("demo", "工作组"));
    rerender(
      <AccountMetaDialog
        {...baseProps}
        open
        groups={[{ id: "grp-new", platform: "demo", name: "工作组", order: 1, createdAt: 1 }]}
      />,
    );
    expect((screen.getByTestId("meta-notes-input") as HTMLTextAreaElement).value).toBe("note-updated");
    const groupTrigger = screen.getByTestId("meta-group-select");
    expect(groupTrigger.getAttribute("data-group-id")).toBe("grp-new");
    expect(groupTrigger.textContent).toContain("工作组");

    // Custom proxy mode + guards + live probe
    fireEvent.click(screen.getByLabelText("账号绑定代理"));
    fireEvent.click(await screen.findByText("自定义代理地址"));
    fireEvent.change(screen.getByTestId("meta-proxy-custom-url"), {
      target: { value: "socks5h://127.0.0.1:7890" },
    });
    fireEvent.change(screen.getByTestId("meta-proxy-country"), { target: { value: "us" } });
    fireEvent.click(screen.getByRole("switch", { name: "Fail-Closed 门禁" }));
    fireEvent.click(screen.getByTestId("meta-probe-proxy-btn"));
    await waitFor(() => expect(onProbeProxy).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId("meta-proxy-probe-result").textContent).toContain("1.2.3.4 · US · 88ms");

    // Generate fingerprint inline and auto-select with preview
    fireEvent.click(screen.getByTestId("meta-generate-fp-btn"));
    await waitFor(() => expect(onGenerateFingerprint).toHaveBeenCalledTimes(1));
    const genFp = {
      id: "fp-gen-1",
      name: "demo 专用指纹",
      source: "generated" as const,
      machineId: "mach-1234567890",
      macMachineId: "mac-1",
      devDeviceId: "dev-1",
      sqmId: "sqm-1",
      serviceMachineId: "svc-1",
      cliMachineId: "cli-1",
      createdAt: 1,
      updatedAt: 1,
    };
    rerender(
      <AccountMetaDialog
        {...baseProps}
        open
        groups={[{ id: "grp-new", platform: "demo", name: "工作组", order: 1, createdAt: 1 }]}
        fingerprintProfiles={[genFp]}
      />,
    );
    expect(screen.getByTestId("meta-fp-preview").textContent).toContain("mach-1234567890");
    expect(screen.getByTestId("meta-dirty-hint").textContent).toContain("3 项未保存更改");

    // Save via Ctrl+Enter
    fireEvent.keyDown(screen.getByTestId("meta-notes-input"), { key: "Enter", ctrlKey: true });
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(onSaveMeta).toHaveBeenCalledWith("note-updated", [], "grp-new");
    expect(onSaveAccountProxy).toHaveBeenCalledWith(
      "demo",
      MOCK_ACC.id,
      expect.objectContaining({
        mode: "custom",
        customUrl: "socks5h://127.0.0.1:7890",
        expectedCountry: "US",
        failClosed: true,
      }),
    );
    expect(onSaveAccountFingerprint).toHaveBeenCalledWith("demo", MOCK_ACC.id, "fp-gen-1");

    // Dirty-only save skips untouched proxy and fingerprint RPCs
    onSaveMeta.mockClear();
    onSaveAccountProxy.mockClear();
    onSaveAccountFingerprint.mockClear();
    rerender(<AccountMetaDialog {...baseProps} open={false} />);
    rerender(
      <AccountMetaDialog
        {...baseProps}
        open
        accountProxy={{ mode: "custom", customUrlRedacted: "socks5h://***@127.0.0.1:7890", failClosed: true }}
        accountFingerprintId="fp-gen-1"
      />,
    );
    fireEvent.change(screen.getByTestId("meta-notes-input"), { target: { value: "only-note" } });
    fireEvent.click(screen.getByTestId("meta-save-btn"));
    await waitFor(() => expect(onSaveMeta).toHaveBeenCalledWith("only-note", [], ""));
    expect(onSaveAccountProxy).not.toHaveBeenCalled();
    expect(onSaveAccountFingerprint).not.toHaveBeenCalled();
  });

  it("stacks proxy pool, fingerprint vault, and tag manager dialogs over AccountMetaDialog without closing it or losing drafts", async () => {
    const backend: BackendClient = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") {
          return {
            revision: 1,
            catalog: [],
            platforms: [],
            globalSettings: DefaultGlobalAISettings,
            updatedAtMs: 1,
          };
        }
        if (method === "ai.listProxyProfiles" || method === "ai.listFingerprintProfiles") return [];
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
    } as unknown as BackendClient;
    const traceManager = {
      get: vi.fn(() => undefined),
      set: vi.fn(),
      hydrateFromBackend: vi.fn(async () => {}),
      subscribePrefix: vi.fn(() => () => {}),
    } as unknown as OperationTraceManager;
    const onClose = vi.fn();

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIRuntimeProvider>
          <AccountMetaWithSubDialogs
            env={{ backend, traceManager }}
            account={{ ...MOCK_ACC, notes: "keep-my-draft" }}
            platformId="demo"
            privacy={false}
            allGroups={[]}
            allTags={[]}
            tagUsageCountsByPlatform={{}}
            proxyProfiles={[]}
            fpProfiles={[]}
            copyText={vi.fn()}
            onClose={onClose}
          />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    const noteInput = (await screen.findByTestId("meta-notes-input")) as HTMLTextAreaElement;
    fireEvent.change(noteInput, { target: { value: "unsaved-draft-123" } });

    // Open Proxy Pool on top
    fireEvent.click(screen.getByTestId("meta-open-proxy-pool"));
    expect(await screen.findByText("代理池暂无节点")).toBeTruthy();
    expect(screen.getByTestId("account-meta-dialog")).toBeTruthy();
    expect((screen.getByTestId("meta-notes-input") as HTMLTextAreaElement).value).toBe("unsaved-draft-123");
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByText("代理池暂无节点")).toBeNull());
    expect(screen.getByTestId("account-meta-dialog")).toBeTruthy();
    expect((screen.getByTestId("meta-notes-input") as HTMLTextAreaElement).value).toBe("unsaved-draft-123");

    // Open Fingerprint Vault on top
    fireEvent.click(screen.getByTestId("meta-open-fp-vault"));
    expect(await screen.findByText(/设备指纹库/)).toBeTruthy();
    expect(screen.getByTestId("account-meta-dialog")).toBeTruthy();
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByText(/设备指纹库/)).toBeNull());
    expect((screen.getByTestId("meta-notes-input") as HTMLTextAreaElement).value).toBe("unsaved-draft-123");

    // Open Group Manager directly on groups tab without losing draft
    fireEvent.click(screen.getByTestId("meta-open-group-manager"));
    expect(await screen.findByTestId("group-manager-dialog")).toBeTruthy();
    expect(screen.getByTestId("group-tag-tab-groups").getAttribute("aria-selected")).toBe("true");
    expect(screen.getByTestId("account-meta-dialog")).toBeTruthy();
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("group-manager-dialog")).toBeNull());
    expect((screen.getByTestId("meta-notes-input") as HTMLTextAreaElement).value).toBe("unsaved-draft-123");

    // Open Tag Manager on top
    fireEvent.click(screen.getByTestId("meta-open-tag-manager"));
    expect(await screen.findByText(/分组与标签/)).toBeTruthy();
    expect(screen.getByTestId("tag-manager-dialog")).toBeTruthy();
    expect(screen.getByTestId("account-meta-dialog")).toBeTruthy();
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => expect(screen.queryByText(/分组与标签/)).toBeNull());
    expect(onClose).not.toHaveBeenCalled();
    expect((screen.getByTestId("meta-notes-input") as HTMLTextAreaElement).value).toBe("unsaved-draft-123");
  });

  it("supports inline group rename, duplicate rejection, confirmed delete, and LIFO Escape inside AccountMetaDialog dropdown", async () => {
    const onRenameGroup = vi.fn(async () => true);
    const onDeleteGroup = vi.fn(async () => true);
    const onClose = vi.fn();
    const initialGroups = [
      { id: "g1", platform: "demo", name: "主力组", order: 0, createdAt: 1 },
      { id: "g2", platform: "demo", name: "备用组", order: 1, createdAt: 2 },
    ];
    const baseProps = {
      account: { ...MOCK_ACC, groupId: "g1", notes: "draft-init" },
      groupCounts: { g1: 3, g2: 0 },
      onClose,
      onSaveMeta: vi.fn(async () => true),
      onRenameGroup,
      onDeleteGroup,
    };

    const { rerender } = render(<AccountMetaDialog {...baseProps} open groups={initialGroups} />);
    const trigger = screen.getByTestId("meta-group-select");
    expect(trigger.textContent).toContain("主力组");
    expect(trigger.textContent).toContain("3");

    fireEvent.click(trigger);
    expect(await screen.findByTestId("meta-group-popover")).toBeTruthy();
    expect(screen.getByTestId("meta-group-count-g1").textContent).toBe("3");
    expect(screen.getByTestId("meta-group-count-g2").textContent).toBe("0");

    // Duplicate rename is blocked inline
    fireEvent.click(screen.getByTestId("meta-group-edit-g1"));
    fireEvent.change(screen.getByTestId("meta-group-rename-input-g1"), { target: { value: "备用组" } });
    fireEvent.click(screen.getByTestId("meta-group-rename-confirm-g1"));
    expect(screen.getByTestId("meta-group-rename-error-g1").textContent).toContain("已存在");
    expect(onRenameGroup).not.toHaveBeenCalled();

    // First Escape cancels inline rename without closing popover or parent modal
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByTestId("meta-group-edit-row-g1")).toBeNull();
    expect(screen.getByTestId("meta-group-popover")).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();

    // Valid rename keeps selection and updates trigger text
    fireEvent.click(screen.getByTestId("meta-group-edit-g1"));
    fireEvent.change(screen.getByTestId("meta-group-rename-input-g1"), { target: { value: "核心组" } });
    fireEvent.click(screen.getByTestId("meta-group-rename-confirm-g1"));
    await waitFor(() => expect(onRenameGroup).toHaveBeenCalledWith("demo", "g1", "核心组"));
    rerender(
      <AccountMetaDialog
        {...baseProps}
        open
        groups={[
          { id: "g1", platform: "demo", name: "核心组", order: 0, createdAt: 1 },
          { id: "g2", platform: "demo", name: "备用组", order: 1, createdAt: 2 },
        ]}
      />,
    );
    expect(screen.getByTestId("meta-group-select").textContent).toContain("核心组");
    expect(screen.getByTestId("meta-group-select").getAttribute("data-group-id")).toBe("g1");

    // Delete requires inline confirmation; Escape cancels confirmation first
    fireEvent.click(screen.getByTestId("meta-group-delete-g1"));
    expect(screen.getByTestId("meta-group-delete-confirm-g1").textContent).toContain("3 个账号");
    expect(onDeleteGroup).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByTestId("meta-group-delete-confirm-g1")).toBeNull();
    expect(screen.getByTestId("meta-group-popover")).toBeTruthy();

    // Confirming delete removes selected group and reconciles draft & initial state without false dirty flag
    fireEvent.click(screen.getByTestId("meta-group-delete-g1"));
    fireEvent.click(screen.getByTestId("meta-group-delete-yes-g1"));
    await waitFor(() => expect(onDeleteGroup).toHaveBeenCalledWith("demo", "g1"));
    rerender(
      <AccountMetaDialog
        {...baseProps}
        open
        groups={[{ id: "g2", platform: "demo", name: "备用组", order: 1, createdAt: 2 }]}
      />,
    );
    expect(screen.getByTestId("meta-group-select").getAttribute("data-group-id")).toBe("");
    expect(screen.getByTestId("meta-group-select").textContent).toContain("未分组");
    expect((screen.getByTestId("meta-save-btn") as HTMLButtonElement).disabled).toBe(true);
    expect(onClose).not.toHaveBeenCalled();
  });

  it("drives LocalUsageScanDialog probe, scan calibration, and 1-click unattributed assignment", async () => {
    const call = vi.fn(async (method: string) => {
      if (method === "ai.getUsageRecoveryStatus") {
        return {
          shouldPrompt: true,
          promptReason: "reinstall_or_gap_detected",
          promptFingerprint: "fp-demo",
          totalFiles: 5,
          totalGapAccounts: 1,
          totalUnattributed: 2,
          platforms: [
            {
              platform: "demo",
              displayName: "Demo AI",
              sourceLabel: "Local DB",
              supportsLocalScan: true,
              candidateFiles: 5,
              instanceDirs: 1,
              totalBytes: 20480,
              accountCount: 2,
              gapAccountCount: 1,
              unattributedCount: 2,
              totalParsedEvents: 0,
              availableAccountKeys: ["alice@demo.test", "bob@demo.test"],
              needsBootstrap: true,
            },
          ],
        };
      }
      if (method === "ai.runUsageRecoveryScan") {
        return {
          scope: "all",
          completedAtMs: 1700000001000,
          totalEvents: 10,
          totalAttributed: 8,
          totalUnattributed: 2,
          totalCalibrated: 2,
          platforms: [
            {
              platform: "demo",
              displayName: "Demo AI",
              scannedFiles: 5,
              parsedEvents: 10,
              attributedEvents: 8,
              unattributedEvents: 2,
              calibratedAccounts: 2,
              gapAccounts: 1,
              attribution: { instanceBoundDirs: 1, logAnchors: 2, windowAnchors: 1, credMtimeAnchors: 1 },
              availableAccountKeys: ["alice@demo.test", "bob@demo.test"],
            },
          ],
        };
      }
      if (method === "ai.assignUnattributedUsage") {
        return {
          scope: "demo",
          completedAtMs: 1700000002000,
          totalEvents: 10,
          totalAttributed: 10,
          totalUnattributed: 0,
          totalCalibrated: 2,
          platforms: [
            {
              platform: "demo",
              displayName: "Demo AI",
              scannedFiles: 5,
              parsedEvents: 10,
              attributedEvents: 10,
              unattributedEvents: 0,
              calibratedAccounts: 2,
              gapAccounts: 0,
              availableAccountKeys: ["alice@demo.test", "bob@demo.test"],
            },
          ],
        };
      }
      return { ok: true };
    });

    const backend = {
      call,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <LocalUsageScanDialog open onClose={vi.fn()} />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("usage-recovery-probe-demo")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("usage-recovery-start-btn"));

    await waitFor(() => {
      expect(screen.getByTestId("usage-recovery-result-demo")).toBeTruthy();
      expect(screen.getByTestId("usage-recovery-assign-btn-demo")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("usage-recovery-assign-btn-demo"));

    await waitFor(() => {
      expect(call).toHaveBeenCalledWith("ai.assignUnattributedUsage", {
        platform: "demo",
        targetAccountKey: "alice@demo.test",
      });
    });
  });

  it("does not auto-open LocalUsageScanDialog on startup and opens it manually from the three-dots menu", async () => {
    clearAIPlatformPlugins();
    const usageDesc: PlatformDescriptor = { ...MOCK_DESC, supportsUsage: true };
    const usageSnap: PlatformSnapshot = { ...MOCK_SNAP, descriptor: usageDesc };
    const usageOverview: OverviewSnapshot = {
      ...MOCK_OVERVIEW,
      catalog: [usageDesc],
      platforms: [{ ...MOCK_OVERVIEW.platforms[0]!, descriptor: usageDesc }],
    };
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span data-testid="demo-icon">D</span>,
      renderAccountCard: () => <div data-testid="demo-card" />,
    });

    const call = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return usageOverview;
      if (method === "ai.getPlatformSnapshot") return usageSnap;
      if (method === "ai.getUsageRecoveryStatus") {
        return {
          shouldPrompt: true,
          promptReason: "fresh_local_history",
          promptFingerprint: "fp-auto",
          totalFiles: 3,
          totalGapAccounts: 0,
          totalUnattributed: 0,
          platforms: [],
        };
      }
      if (method === "ai.getUsageSummaries") return { platform: "demo", summaries: {} };
      return { ok: true };
    });

    const backend = {
      call,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("ai-more-menu")).toBeTruthy();
    });

    // 使用假时钟推进超过原 350ms 自动弹窗计时器，确认不会自动弹出扫描窗口且不真实等待 450ms
    vi.useFakeTimers();
    try {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(450);
      });
    } finally {
      vi.useRealTimers();
    }
    expect(screen.queryByTestId("local-usage-scan-dialog")).toBeNull();
    expect(call).not.toHaveBeenCalledWith("ai.getUsageRecoveryStatus", { scope: "all" });

    // 通过工具栏「...」更多菜单手动触发弹窗
    fireEvent.click(screen.getByTestId("ai-more-menu"));
    const triggerItem = await screen.findByTestId("ai-open-usage-recovery");
    fireEvent.click(triggerItem);

    await waitFor(() => {
      expect(screen.getByTestId("local-usage-scan-dialog")).toBeTruthy();
    });
    expect(call).toHaveBeenCalledWith("ai.getUsageRecoveryStatus", { scope: "demo" });
  });

  it("suppresses ProgressBanner for usage_recovery events", () => {
    const { container } = render(
      <ProgressBanner
        progress={{
          taskId: "t-rec",
          kind: "usage_recovery",
          label: "本地记录扫描与额度校准完成",
          done: 1,
          completed: 1,
          total: 1,
          succeeded: 1,
          failed: 0,
          status: "completed",
        }}
        onDismiss={vi.fn()}
      />,
    );
    expect(container.firstChild).toBeNull();
  });

  it("persists QuotaRefreshStrategyDialog active tab per platform in OperationTraceManager without affecting siblings", () => {
    const store = new Map<string, string>();
    const traceMgr = {
      get: (k: string) => store.get(k) ?? "",
      set: (k: string, v: string) => {
        store.set(k, v);
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const other: PlatformDescriptor = { ...MOCK_DESC, id: "other", displayName: "Other AI" };

    const { unmount } = render(
      <QuotaRefreshStrategyDialog
        open
        traceManager={traceMgr}
        catalog={[MOCK_DESC, other]}
        settings={MOCK_SNAP.globalSettings}
        onClose={() => {}}
        onSaveStrategy={async () => {}}
      />,
    );

    fireEvent.click(screen.getByRole("tab", { name: /本地计算与日志/ }));
    expect(store.get("ai.refresh_strategy_tab_demo")).toBe("local");

    // 切换到 other 平台：不应被 demo 的 tab 影响，other 仍保持默认「刷新与调度」
    fireEvent.click(screen.getByTestId("qrs-plat-tab-other"));
    expect(screen.getByRole("tab", { name: /刷新与调度/ }).getAttribute("aria-selected")).toBe("true");
    expect(store.get("ai.refresh_strategy_tab_other")).toBeUndefined();

    // 切回 demo 仍停留在「本地计算与日志」
    fireEvent.click(screen.getByTestId("qrs-plat-tab-demo"));
    expect(screen.getByRole("tab", { name: /本地计算与日志/ }).getAttribute("aria-selected")).toBe("true");

    unmount();
    render(
      <QuotaRefreshStrategyDialog
        open
        initialPlatform="demo"
        traceManager={traceMgr}
        catalog={[MOCK_DESC, other]}
        settings={MOCK_SNAP.globalSettings}
        onClose={() => {}}
        onSaveStrategy={async () => {}}
      />,
    );
    expect(screen.getByRole("tab", { name: /本地计算与日志/ }).getAttribute("aria-selected")).toBe("true");
    fireEvent.click(screen.getByTestId("qrs-plat-tab-other"));
    expect(screen.getByRole("tab", { name: /刷新与调度/ }).getAttribute("aria-selected")).toBe("true");
  });

  it("merges groups and tags into GroupTagManagerDialog with header tabs and trace persistence", () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      brandSoftBg: "rgba(37,99,235,0.1)",
      order: 1,
      renderIcon: () => null,
      renderAccountCard: (ctx) => <div>{ctx.account.projection.title}</div>,
    });
    const store = new Map<string, string>();
    const traceMgr = {
      get: (k: string) => store.get(k) ?? "",
      set: (k: string, v: string) => {
        store.set(k, v);
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    const onUpsertGroup = vi.fn(async () => true);
    const onDeleteGroup = vi.fn(async () => {});
    const onClose = vi.fn();

    const { unmount } = render(
      <GroupTagManagerDialog
        open
        initialPlatform="demo"
        traceManager={traceMgr}
        groups={[
          { id: "g1", platform: "demo", name: "主力组", order: 1, createdAt: 1 },
          { id: "g2", platform: "demo", name: "空组", order: 2, createdAt: 2 },
        ]}
        tags={[{ id: "t1", platform: "demo", name: "vip", order: 1, createdAt: 1 }]}
        groupUsageCountsByPlatform={{ demo: { g1: 2, g2: 0 } }}
        tagUsageCountsByPlatform={{ demo: { vip: 2 } }}
        onClose={onClose}
        onUpsertGroup={onUpsertGroup}
        onDeleteGroup={onDeleteGroup}
        onUpsertTag={async () => "ok"}
        onDeleteTag={async () => {}}
      />,
    );

    expect(screen.getByTestId("group-tag-tab-groups").getAttribute("aria-selected")).toBe("true");
    expect(screen.getByText("主力组")).toBeTruthy();
    expect(screen.getByTestId("group-manager-count-g1").textContent).toContain("2 个账号");
    expect(screen.getByTestId("group-manager-count-g2").textContent).toContain("未使用");

    // Duplicate group rename blocked inline; Escape cancels edit instead of closing dialog
    fireEvent.click(screen.getByTestId("group-manager-edit-g1"));
    fireEvent.change(screen.getByTestId("group-manager-rename-input-g1"), { target: { value: "空组" } });
    fireEvent.click(screen.getByTestId("group-manager-rename-confirm-g1"));
    expect(screen.getByTestId("group-manager-rename-error-g1").textContent).toContain("已存在");
    expect(onUpsertGroup).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByTestId("group-manager-rename-input-g1")).toBeNull();
    expect(onClose).not.toHaveBeenCalled();

    // Group delete requires inline confirmation; Escape cancels confirm before closing dialog
    fireEvent.click(screen.getByTestId("group-manager-delete-g1"));
    expect(screen.getByTestId("group-manager-delete-confirm-g1").textContent).toContain("2 个账号");
    expect(onDeleteGroup).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByTestId("group-manager-delete-confirm-g1")).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("group-manager-delete-g1"));
    fireEvent.click(screen.getByTestId("group-manager-delete-yes-g1"));
    expect(onDeleteGroup).toHaveBeenCalledWith("demo", "g1");

    fireEvent.click(screen.getByTestId("group-tag-tab-tags"));
    expect(store.get("ai.group_tag_manager_tab")).toBe("tags");
    expect(screen.getByText("#vip")).toBeTruthy();
    expect(screen.getByTestId("tag-manager-count-t1").textContent).toContain("2 个账号");

    unmount();
    render(
      <GroupTagManagerDialog
        open
        initialPlatform="demo"
        traceManager={traceMgr}
        groups={[]}
        tags={[]}
        tagUsageCountsByPlatform={{}}
        onClose={() => {}}
        onUpsertGroup={async () => true}
        onDeleteGroup={async () => {}}
        onUpsertTag={async () => "ok"}
        onDeleteTag={async () => {}}
      />,
    );
    expect(screen.getByTestId("group-tag-tab-tags").getAttribute("aria-selected")).toBe("true");
  });

  it("exposes merged group-tags entry and removes import-all-local from PlatformToolbar overflow menu", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      brandSoftBg: "rgba(37,99,235,0.1)",
      order: 1,
      renderIcon: () => null,
      renderAccountCard: (ctx) => <div>{ctx.account.projection.title}</div>,
    });
    const store = new Map<string, string>();
    const traceMgr = {
      get: (k: string) => store.get(k) ?? "",
      set: (k: string, v: string) => {
        store.set(k, v);
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const call = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      return {};
    });
    const backend = {
      call,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("ai-more-menu")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("ai-more-menu"));
    const groupTagsMenu = await screen.findByTestId("ai-menu-group-tags");
    expect(groupTagsMenu.textContent).toContain("分组与标签管理");
    expect(screen.queryByTestId("ai-menu-groups")).toBeNull();
    expect(screen.queryByTestId("ai-menu-tags")).toBeNull();
    expect(screen.queryByText("一键读取本机全部客户端")).toBeNull();
    expect(screen.getByTestId("ai-open-settings").textContent).toContain("AI 中心设置");

    fireEvent.click(groupTagsMenu);
    await waitFor(() => {
      expect(screen.getByTestId("group-tag-manager-dialog")).toBeTruthy();
    });
  });

  it("provides import-all-local inside ImportWizardDialog local tab and hoists AIHubSettingsDialog tabs to header", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      brandSoftBg: "rgba(37,99,235,0.1)",
      order: 1,
      renderIcon: () => null,
      renderAccountCard: (ctx) => <div>{ctx.account.projection.title}</div>,
    });
    const call = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "ai.importAllLocal") return { importedCount: 1 };
      return {};
    });
    const backend = {
      call,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const traceMgr = {
      get: () => "",
      set: () => {},
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    const onClose = vi.fn();
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
        <AIRuntimeProvider>
          <ImportWizardDialog open platform="demo" initialTab="local" onClose={onClose} />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    const importAllBtn = await screen.findByTestId("import-all-local-btn");
    fireEvent.click(importAllBtn);
    await waitFor(() => {
      expect(call).toHaveBeenCalledWith("ai.importAllLocal", {});
    });

    cleanup();
    render(
      <AIHubSettingsDialog
        open
        traceManager={traceMgr}
        settings={MOCK_SNAP.globalSettings}
        catalog={[MOCK_DESC]}
        clients={[]}
        platformSettingsByPlatform={{}}
        onClose={() => {}}
        onSaveGlobal={async () => {}}
        onSavePlatformSettings={async () => {}}
        onPickClientExe={async () => null}
        onPickDirectory={async () => null}
        onCheckinAllPlatform={async () => {}}
        onListCheckinLogs={async () => []}
        onClearCheckinLogs={async () => true}
      />,
    );
    expect(screen.getByRole("tab", { name: /常规与路径/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /多端联动/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /自动签到/ })).toBeTruthy();
    expect(screen.queryByText(/配置切号行为/)).toBeNull();
  });

  it("handles encrypted backup preview with null platforms, survives overview refreshes, keeps single picker button, and commits after decrypt", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      brandSoftBg: "rgba(37,99,235,0.1)",
      order: 1,
      renderIcon: () => null,
      renderAccountCard: (ctx) => <div>{ctx.account.projection.title}</div>,
    });
    const listeners = new Map<string, Set<(payload: unknown) => void>>();
    let overviewSeq = 0;
    const makeFreshOverview = () => ({
      ...MOCK_OVERVIEW,
      generatedAt: Date.now() + ++overviewSeq,
      catalog: MOCK_OVERVIEW.catalog.map((c) => ({ ...c })),
      globalSettings: {
        ...MOCK_OVERVIEW.globalSettings,
        autoBackup: { ...MOCK_OVERVIEW.globalSettings.autoBackup },
      },
    });
    const call = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.getOverview") return makeFreshOverview();
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "host.pickFiles") return { paths: ["C:\\Downloads\\motehalo_ai_encrypted_test.json"] };
      if (method === "ai.previewImport") {
        const pass = String(params?.passphrase ?? "");
        if (!pass) {
          return {
            previewId: "",
            detectedFormat: "motehalo-ai-encrypted-v2",
            sourceLabel: "motehalo_ai_encrypted_test.json",
            encrypted: true,
            needsPassphrase: true,
            totalAccounts: 0,
            groupCount: 0,
            platforms: null,
          };
        }
        if (pass !== "secret123") {
          throw new Error("主密码错误或加密文件已损坏");
        }
        return {
          previewId: "imp_test_1",
          detectedFormat: "motehalo-ai-encrypted-v2",
          sourceLabel: "motehalo_ai_encrypted_test.json",
          encrypted: true,
          needsPassphrase: false,
          totalAccounts: 1,
          groupCount: 0,
          platforms: [{ platform: "demo", label: "Demo AI", count: 1, newCount: 1, mergeCount: 0, samples: ["alice@demo.test"] }],
        };
      }
      if (method === "ai.commitImport") {
        return { importedCount: 1, updatedCount: 0, groupCount: 0, skippedCount: 0, platforms: ["demo"] };
      }
      return {};
    });
    const backend = {
      call,
      subscribe: vi.fn((event: string, cb: (payload: unknown) => void) => {
        if (!listeners.has(event)) listeners.set(event, new Set());
        listeners.get(event)!.add(cb);
        return () => listeners.get(event)?.delete(cb);
      }),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const traceMgr = {
      get: () => "",
      set: () => {},
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const onClose = vi.fn();

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
        <AIRuntimeProvider>
          <ImportWizardDialog open platform="demo" initialTab="file" onClose={onClose} />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    // Merged single file picker button (no duplicate "浏览上传" button).
    expect(screen.queryByRole("button", { name: "浏览上传" })).toBeNull();
    fireEvent.click(screen.getByTestId("import-pick-file-btn"));
    const passInput = (await screen.findByTestId("import-passphrase-input")) as HTMLInputElement;
    expect(screen.queryByTestId("import-preview-error")).toBeNull();

    // Simulate background overview SSE push while user is typing passphrase:
    // passphrase box and typed value must NOT flash and disappear.
    fireEvent.change(passInput, { target: { value: "wrongpass" } });
    const pushedOverview = makeFreshOverview();
    act(() => {
      for (const cb of listeners.get("ai.overview.updated") ?? []) {
        cb(pushedOverview);
      }
    });
    expect(listeners.get("ai.overview.updated")?.size ?? 0).toBeGreaterThan(0);
    expect((screen.getByTestId("import-passphrase-input") as HTMLInputElement).value).toBe("wrongpass");

    // Wrong passphrase should show error while keeping the passphrase prompt open.
    fireEvent.click(screen.getByTestId("import-decrypt-btn"));
    expect((await screen.findByTestId("import-preview-error")).textContent).toContain("主密码错误");
    expect(screen.getByTestId("import-passphrase-input")).toBeTruthy();

    // Correct passphrase decrypts and allows commit.
    fireEvent.change(screen.getByTestId("import-passphrase-input"), { target: { value: "secret123" } });
    fireEvent.click(screen.getByTestId("import-decrypt-btn"));
    const commitBtn = await screen.findByTestId("import-commit-btn");
    expect(screen.queryByTestId("import-preview-error")).toBeNull();
    fireEvent.click(commitBtn);
    await waitFor(() => {
      expect(call).toHaveBeenCalledWith(
        "ai.commitImport",
        expect.objectContaining({ previewId: "imp_test_1", platforms: ["demo"] }),
      );
      expect(onClose).toHaveBeenCalled();
    });

    // Also verify BackupExportDialog does not clear typed passphrase on background overview push.
    cleanup();
    render(
      <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
        <AIRuntimeProvider>
          <BackupExportDialog open platform="demo" onClose={() => {}} />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );
    const passField = (await screen.findByTestId("export-passphrase-input")) as HTMLInputElement;
    fireEvent.change(passField, { target: { value: "exportSecret99" } });
    const nextOverview = makeFreshOverview();
    act(() => {
      for (const cb of listeners.get("ai.overview.updated") ?? []) {
        cb(nextOverview);
      }
    });
    expect(passField.value).toBe("exportSecret99");
  });

  it("renders 自动切号 pro panel with 0px collapsed off-state, dry-run, collapsible advanced guard, and splits 定时唤醒 subtab", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span data-testid="demo-icon">D</span>,
      renderAccountCard: (ctx) => <div data-testid={`card-${ctx.account.id}`}>{ctx.account.projection.title}</div>,
    });

    const wakeupDesc: PlatformDescriptor = { ...MOCK_DESC, supportsWakeup: true, supportsTaskResume: true };
    const standbyAcc: PublicAccountEnvelope = {
      ...MOCK_ACC,
      id: "acc-2",
      identity: "secret-bob@demo.test",
      displayName: "secret-bob@demo.test",
      projection: {
        ...MOCK_ACC.projection,
        id: "acc-2",
        title: "secret-bob@demo.test",
        remainingPct: 95,
        primaryMetric: "95%",
      },
    };
    let currentSettings: Record<string, unknown> = {};
    const makeSnap = (): PlatformSnapshot => ({
      ...MOCK_SNAP,
      descriptor: wakeupDesc,
      accounts: [MOCK_ACC, standbyAcc],
      globalSettings: { ...MOCK_SNAP.globalSettings, privacyMode: true },
      platformSettings: currentSettings,
      autoSwitchView: {
        enabled: Boolean((currentSettings.autoSwitch as Record<string, unknown> | undefined)?.autoSwitchEnabled),
        state: "prewarming",
        detectionMode: "realtime_watcher",
        executionMode: "turn_boundary",
        selectionStrategy: "fefo",
        activeAccountId: "acc-1",
        activeTitle: "Alice",
        activeMetric: "88%",
        triggerHint: "剩余额度 ≤ 15%",
        candidates: [
          {
            id: "acc-2",
            title: "secret-bob@demo.test",
            primaryMetric: "95%",
            reasonTag: "1h后重置 · 优先烧完",
            prewarmed: true,
          },
        ],
        skipped: [
          { id: "acc-3", title: "broken@demo.test", reason: "quarantined", detail: "临时隔离中（剩 4m）" },
        ],
        quarantinedCount: 1,
      },
    });
    const traceStore = new Map<string, string>();
    const traceListeners = new Set<() => void>();
    const traceMgr = {
      get: (k: string) => traceStore.get(k),
      set: (k: string, v: string) => {
        traceStore.set(k, v);
        traceListeners.forEach((fn) => fn());
      },
      subscribe: (fn: () => void) => {
        traceListeners.add(fn);
        return () => {
          traceListeners.delete(fn);
        };
      },
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string, params?: Record<string, unknown>) => {
        if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, catalog: [wakeupDesc] };
        if (method === "ai.getPlatformSnapshot") return makeSnap();
        if (method === "ai.updatePlatformSettings") {
          currentSettings = (params?.settings ?? {}) as Record<string, unknown>;
          return makeSnap();
        }
        if (method === "ai.dryRunAutoSwitch") {
          return {
            platform: "demo",
            enabled: true,
            wouldTriggerNow: false,
            plannedAction: "sync_idle_credentials",
            clientRunning: false,
            detectionMode: "realtime_watcher",
            nextCandidate: {
              id: "acc-2",
              title: "secret-bob@demo.test",
              primaryMetric: "95%",
              reasonTag: "1h后重置 · 优先烧完",
              prewarmed: true,
            },
            candidateCount: 1,
            evaluatedAtMs: Date.now(),
          };
        }
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    const autoTab = await screen.findByTestId("platform-subtab-automation");
    expect(autoTab.textContent).toContain("自动切号");
    const wakeupTab = await screen.findByTestId("platform-subtab-wakeup");
    expect(wakeupTab.textContent).toContain("定时唤醒");

    fireEvent.click(autoTab);
    const panel = await screen.findByTestId("automation-panel-demo");
    expect(panel.textContent).toContain("Demo AI 自动切号");
    // 总开关默认关闭，但下方完整布局（接力队列、配置区、任务续跑与高级护栏）始终展开可见
    const masterSwitch = screen.getByRole("switch", { name: "开启 Demo AI 自动切号" });
    expect(masterSwitch.getAttribute("aria-checked")).toBe("false");
    expect(panel.textContent).toContain("未开启");
    expect(await screen.findByTestId("autoswitch-relay-queue")).toBeTruthy();
    expect(await screen.findByTestId("relay-prewarmed-1")).toBeTruthy();
    expect(await screen.findByTestId("autoswitch-task-resume-card")).toBeTruthy();
    expect(await screen.findByTestId("guard-advanced-section")).toBeTruthy();
    expect(screen.queryByTestId("guard-save-btn")).toBeNull();
    // 高级护栏默认折叠
    expect(screen.queryByTestId("guard-advanced-body")).toBeNull();

    // 点击「可用候补」打开自定义候选账号弹窗：校验隐私打码、搜索筛选与保存「仅限指定账号池」
    fireEvent.click(screen.getByTestId("relay-candidates-picker-btn"));
    const pickerModal = await screen.findByTestId("autoswitch-candidate-picker-modal");
    expect(pickerModal.textContent).not.toContain("secret-bob@demo.test");
    const acc2Item = await screen.findByTestId("candidate-picker-item-acc-2");
    expect(acc2Item.getAttribute("aria-checked")).toBe("true");
    // 取消勾选 acc-1，仅保留 acc-2，确认后自动切换为 selected 并持久化 candidateAccountIds
    fireEvent.click(screen.getByTestId("candidate-picker-item-acc-1"));
    fireEvent.click(screen.getByTestId("candidate-picker-confirm"));
    await waitFor(() => {
      expect(backend.call).toHaveBeenCalledWith(
        "ai.updatePlatformSettings",
        expect.objectContaining({
          platform: "demo",
          settings: expect.objectContaining({
            autoSwitch: expect.objectContaining({
              scopeMode: "selected",
              candidateAccountIds: ["acc-2"],
            }),
          }),
        }),
      );
    });

    // 开启自动切号总开关
    fireEvent.click(masterSwitch);
    await waitFor(() => {
      expect(backend.call).toHaveBeenCalledWith(
        "ai.updatePlatformSettings",
        expect.objectContaining({
          platform: "demo",
          settings: expect.objectContaining({
            autoSwitch: expect.objectContaining({
              autoSwitchEnabled: true,
            }),
          }),
        }),
      );
    });

    // 隐私模式校验：处于「仅限指定账号池」时绝不裸露明文邮箱
    expect(screen.getByTestId("guard-scope-select").textContent).toContain("仅限指定账号池");
    expect(screen.getByTestId("guard-selected-summary-btn")).toBeTruthy();
    expect(panel.textContent).not.toContain("secret-bob@demo.test");

    // 点击演练按钮 -> 调用 ai.dryRunAutoSwitch 并展示内联结果横幅
    fireEvent.click(screen.getByTestId("guard-dryrun-btn"));
    const dryBanner = await screen.findByTestId("guard-dryrun-result");
    expect(dryBanner.textContent).toContain("静默同步凭据不弹窗");
    expect(dryBanner.textContent).not.toContain("secret-bob@demo.test");

    // 展开高级护栏（OperationTrace 按平台持久化）并设置 60s 冷却
    fireEvent.click(screen.getByTestId("guard-advanced-toggle"));
    expect(traceStore.get("ai.automation_advanced_open_demo")).toBe("true");
    fireEvent.click(await screen.findByTestId("guard-cooldown-60"));

    // 「切号后任务自动续跑」默认关闭（0px 收起）；开启后展开配置项并配置无损交接模式 + 5 次熔断上限
    expect(screen.getByRole("switch", { name: "开启切号后任务自动续跑" }).getAttribute("aria-checked")).toBe("false");
    expect(screen.queryByTestId("autoswitch-task-resume-options")).toBeNull();
    fireEvent.click(screen.getByRole("switch", { name: "开启切号后任务自动续跑" }));
    expect(await screen.findByTestId("autoswitch-task-resume-options")).toBeTruthy();
    fireEvent.click(await screen.findByTestId("resume-mode-handoff_only"));
    fireEvent.click(await screen.findByTestId("resume-max-relays-5"));
    await waitFor(() => {
      expect(backend.call).toHaveBeenCalledWith(
        "ai.updatePlatformSettings",
        expect.objectContaining({
          platform: "demo",
          settings: expect.objectContaining({
            autoSwitch: expect.objectContaining({
              cooldownSeconds: 60,
              autoResumeEnabled: true,
              autoResumeMode: "handoff_only",
              autoResumeMaxRelays: 5,
            }),
          }),
        }),
      );
    });

    // 「排障日志收集」默认关闭，开启后持久化 debugLogEnabled=true 并展示日志路径条
    const debugSwitch = screen.getByRole("switch", { name: "开启自动切号排障日志收集" });
    expect(debugSwitch.getAttribute("aria-checked")).toBe("false");
    fireEvent.click(debugSwitch);
    await waitFor(() => {
      expect(backend.call).toHaveBeenCalledWith(
        "ai.updatePlatformSettings",
        expect.objectContaining({
          platform: "demo",
          settings: expect.objectContaining({
            autoSwitch: expect.objectContaining({
              debugLogEnabled: true,
            }),
          }),
        }),
      );
    });

    const customRelayInput = (await screen.findByTestId(
      "resume-max-relays-custom-input",
    )) as HTMLInputElement;
    fireEvent.focus(customRelayInput);
    fireEvent.change(customRelayInput, { target: { value: "15" } });
    fireEvent.blur(customRelayInput);
    expect(customRelayInput.value).toBe("15");
    expect((await screen.findByTestId("resume-max-relays-5")).getAttribute("aria-pressed")).toBe("false");

    // 切换切号方式与选号策略后，验证此前保存的 cooldownSeconds & autoResumeMode 完整保留（B1 零配置覆盖回归）
    fireEvent.click(await screen.findByTestId("guard-exec-immediate_restart"));
    fireEvent.click(await screen.findByTestId("guard-strategy-max_quota"));
    await waitFor(() => {
      expect(backend.call).toHaveBeenLastCalledWith(
        "ai.updatePlatformSettings",
        expect.objectContaining({
          platform: "demo",
          settings: expect.objectContaining({
            autoSwitch: expect.objectContaining({
              selectionStrategy: "max_quota",
              executionMode: "immediate_restart",
              cooldownSeconds: 60,
              autoResumeEnabled: true,
              autoResumeMode: "handoff_only",
            }),
          }),
        }),
      );
    });

    // 切换到独立「定时唤醒」子页签
    fireEvent.click(wakeupTab);
    expect(await screen.findByTestId("wakeup-panel-demo")).toBeTruthy();
    fireEvent.click(await screen.findByTestId("wakeup-create-btn"));
    const times = await screen.findByPlaceholderText("07:30, 13:00, 18:30");
    fireEvent.change(times, { target: { value: "8:00, 25:99" } });
    expect(screen.getByText(/请输入有效的 24 小时时间/)).toBeTruthy();
    fireEvent.change(times, { target: { value: "8:00, 08:01" } });
    expect(screen.queryByText(/请输入有效的 24 小时时间/)).toBeNull();

    cleanup();

    const unsupportedDesc: PlatformDescriptor = {
      ...MOCK_DESC,
      id: "noauto",
      displayName: "NoAuto",
      supportsWakeup: false,
      autoSwitchUnsupported: true,
    };
    const unsupportedSnap: PlatformSnapshot = {
      ...MOCK_SNAP,
      platform: "noauto",
      descriptor: unsupportedDesc,
    };
    const backendUnsupported = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, catalog: [unsupportedDesc] };
        if (method === "ai.getPlatformSnapshot") return unsupportedSnap;
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend: backendUnsupported, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="noauto" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await screen.findByTestId("platform-subtab-accounts");
    await waitFor(() => {
      expect(screen.queryByTestId("platform-subtab-automation")).toBeNull();
      expect(screen.queryByTestId("platform-subtab-wakeup")).toBeNull();
    });
  });

  it("sorts AutoSwitchCandidatePickerModal by ULTRA -> PRO -> FREE, skips auto-selecting FREE, supports detailed tier/group/tag filters, and preserves filters across background updates", () => {
    const makeAcc = (
      id: string,
      tierKey: string,
      planLabel: string,
      opts: { groupId?: string; tags?: string[]; score?: number; priority?: number } = {},
    ): PublicAccountEnvelope => ({
      ...MOCK_ACC,
      id,
      identity: `${id}@demo.test`,
      displayName: id,
      groupId: opts.groupId,
      tags: opts.tags,
      priority: opts.priority ?? 1,
      projection: {
        ...MOCK_ACC.projection,
        id,
        title: `${id}@demo.test`,
        planLabel,
        tierKey,
        score: opts.score ?? 80,
        groupId: opts.groupId,
        tags: opts.tags,
      },
    });

    const freeAcc = makeAcc("acc-free", "FREE", "FREE", { groupId: "g-backup", tags: ["免费"], score: 100, priority: 1 });
    const proAcc = makeAcc("acc-pro", "PRO", "PRO", { groupId: "g-main", tags: ["付费"], score: 60, priority: 3 });
    const ultra5xAcc = makeAcc("acc-u5", "ULTRA_LITE", "ULTRA 5X", { groupId: "g-main", tags: ["付费", "主力"], score: 70, priority: 4 });
    const ultra20xAcc = makeAcc("acc-u20", "ULTRA", "ULTRA 20X", { tags: ["主力"], score: 50, priority: 5 });

    const groups = [
      { id: "g-main", platform: "demo", name: "主力组", order: 1, createdAt: 1 },
      { id: "g-backup", platform: "demo", name: "备用组", order: 2, createdAt: 2 },
    ];
    const tags = [
      { id: "t1", platform: "demo", name: "付费", order: 1, createdAt: 1 },
      { id: "t2", platform: "demo", name: "主力", order: 2, createdAt: 2 },
      { id: "t3", platform: "demo", name: "免费", order: 3, createdAt: 3 },
    ];

    const runtimeView = {
      enabled: true,
      state: "monitoring" as const,
      detectionMode: "adaptive_poll" as const,
      executionMode: "turn_boundary" as const,
      selectionStrategy: "fefo" as const,
      activeAccountId: "acc-pro",
      candidates: [
        // 故意把 FREE 放在后端顺位 #1，验证弹窗依然按 ULTRA -> PRO -> FREE 排序
        { id: "acc-free", title: "acc-free@demo.test", planLabel: "FREE", primaryMetric: "100%", reasonTag: "余量 100%" },
        { id: "acc-u5", title: "acc-u5@demo.test", planLabel: "ULTRA 5X", primaryMetric: "70%", reasonTag: "余量 70%" },
        { id: "acc-u20", title: "acc-u20@demo.test", planLabel: "ULTRA 20X", primaryMetric: "50%", reasonTag: "余量 50%" },
      ],
      skipped: [],
    };

    const onApplySelected = vi.fn();
    const initialAccounts = [freeAcc, proAcc, ultra5xAcc, ultra20xAcc];

    const { rerender } = render(
      <AutoSwitchCandidatePickerModal
        open
        onClose={() => {}}
        displayName="Demo AI"
        accounts={initialAccounts}
        groups={groups}
        tags={tags}
        tierFilterOptions={[
          { value: "ULTRA", label: "ULTRA 20X" },
          { value: "ULTRA_LITE", label: "ULTRA 5X" },
          { value: "PRO", label: "PRO" },
          { value: "FREE", label: "FREE" },
        ]}
        activeAccountId="acc-pro"
        runtimeView={runtimeView}
        scopeMode="all"
        candidateGroupId=""
        selectedAccountIds={[]}
        privacyMode={false}
        onApplySelected={onApplySelected}
        onResetAll={() => {}}
      />,
    );

    // 0. 弹窗使用 xl 大尺寸，给筛选栏与候选列表留出充足空间
    const modalEl = screen.getByTestId("autoswitch-candidate-picker-modal");
    expect(modalEl.style.maxWidth).toBe("min(1040px, 94vw)");
    expect(modalEl.style.height).toBe("840px");
    expect(modalEl.style.maxHeight).toBe("88vh");

    // 1. 排序：ULTRA 20X -> ULTRA 5X -> PRO -> FREE
    const listEl = screen.getByTestId("candidate-picker-list");
    const renderedIds = Array.from(listEl.querySelectorAll("[data-testid^='candidate-picker-item-']")).map((el) =>
      el.getAttribute("data-testid")?.replace("candidate-picker-item-", ""),
    );
    expect(renderedIds).toEqual(["acc-u20", "acc-u5", "acc-pro", "acc-free"]);

    // 2. FREE 自动不被选中，ULTRA/PRO 健康账号自动被选中
    expect(screen.getByTestId("candidate-picker-item-acc-u20").getAttribute("aria-checked")).toBe("true");
    expect(screen.getByTestId("candidate-picker-item-acc-u5").getAttribute("aria-checked")).toBe("true");
    expect(screen.getByTestId("candidate-picker-item-acc-pro").getAttribute("aria-checked")).toBe("true");
    expect(screen.getByTestId("candidate-picker-item-acc-free").getAttribute("aria-checked")).toBe("false");

    // 3. 点击「分组: 主力组」筛选，并在后台 accounts / selectedAccountIds 新引用刷新后保持分组筛选不被重置
    fireEvent.click(screen.getByTestId("candidate-picker-group-g-main"));
    expect(screen.queryByTestId("candidate-picker-item-acc-u20")).toBeNull();
    expect(screen.queryByTestId("candidate-picker-item-acc-free")).toBeNull();
    expect(screen.getByTestId("candidate-picker-item-acc-u5")).toBeTruthy();
    expect(screen.getByTestId("candidate-picker-item-acc-pro")).toBeTruthy();

    rerender(
      <AutoSwitchCandidatePickerModal
        open
        onClose={() => {}}
        displayName="Demo AI"
        accounts={[...initialAccounts]}
        groups={groups}
        tags={tags}
        tierFilterOptions={[
          { value: "ULTRA", label: "ULTRA 20X" },
          { value: "ULTRA_LITE", label: "ULTRA 5X" },
          { value: "PRO", label: "PRO" },
          { value: "FREE", label: "FREE" },
        ]}
        activeAccountId="acc-pro"
        runtimeView={runtimeView}
        scopeMode="all"
        candidateGroupId=""
        selectedAccountIds={[]}
        privacyMode={false}
        onApplySelected={onApplySelected}
        onResetAll={() => {}}
      />,
    );
    expect(screen.getByTestId("candidate-picker-group-g-main").getAttribute("aria-pressed")).toBe("true");
    expect(screen.queryByTestId("candidate-picker-item-acc-free")).toBeNull();
    expect(screen.getByTestId("candidate-picker-item-acc-pro")).toBeTruthy();

    // 4. 叠加「套餐: PRO」筛选
    fireEvent.click(screen.getByTestId("candidate-picker-tier-PRO"));
    expect(screen.queryByTestId("candidate-picker-item-acc-u5")).toBeNull();
    expect(screen.getByTestId("candidate-picker-item-acc-pro")).toBeTruthy();

    // 5. 重置筛选后测试「未分组」与「标签」筛选
    fireEvent.click(screen.getByTestId("candidate-picker-reset-filters"));
    fireEvent.click(screen.getByTestId("candidate-picker-group-__ungrouped__"));
    expect(screen.getByTestId("candidate-picker-item-acc-u20")).toBeTruthy();
    expect(screen.queryByTestId("candidate-picker-item-acc-pro")).toBeNull();

    fireEvent.click(screen.getByTestId("candidate-picker-group-all"));
    fireEvent.click(screen.getByTestId("candidate-picker-tag-付费"));
    expect(screen.getByTestId("candidate-picker-item-acc-u5")).toBeTruthy();
    expect(screen.getByTestId("candidate-picker-item-acc-pro")).toBeTruthy();
    expect(screen.queryByTestId("candidate-picker-item-acc-u20")).toBeNull();
    expect(screen.queryByTestId("candidate-picker-item-acc-free")).toBeNull();

    // 6. 仅选付费健康按钮也跳过 FREE
    fireEvent.click(screen.getByTestId("candidate-picker-reset-filters"));
    fireEvent.click(screen.getByTestId("candidate-picker-select-filtered")); // 包含 FREE
    expect(screen.getByTestId("candidate-picker-item-acc-free").getAttribute("aria-checked")).toBe("true");
    fireEvent.click(screen.getByTestId("candidate-picker-select-healthy")); // 仅选付费健康
    expect(screen.getByTestId("candidate-picker-item-acc-free").getAttribute("aria-checked")).toBe("false");
    expect(screen.getByTestId("candidate-picker-item-acc-u20").getAttribute("aria-checked")).toBe("true");
  });

  it("supports include and exclude tag filtering inside Config popover and persists excludeTagFilters", async () => {
    const mk = (id: string, email: string, tags: string[]): PublicAccountEnvelope => ({
      ...MOCK_ACC,
      id,
      identity: email,
      displayName: id,
      tags,
      projection: {
        ...MOCK_ACC.projection,
        id,
        title: email,
        tags,
        searchHaystack: email,
      },
    });
    const accounts = [
      mk("acc-main-ok", "main-ok@demo.test", ["主力"]),
      mk("acc-main-limited", "main-limited@demo.test", ["主力", "受限"]),
      mk("acc-backup", "backup@demo.test", ["备用"]),
    ];
    const snap: PlatformSnapshot = {
      ...MOCK_SNAP,
      accounts,
      tags: [
        { id: "tg-1", platform: "demo", name: "主力", order: 1, createdAt: 1 },
        { id: "tg-2", platform: "demo", name: "受限", order: 2, createdAt: 2 },
        { id: "tg-3", platform: "demo", name: "备用", order: 3, createdAt: 3 },
      ],
    };
    const traceBag: Record<string, string> = {};
    const traceMgr = {
      get: (k: string) => traceBag[k] ?? "",
      set: (k: string, v: string) => {
        traceBag[k] = v;
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, platforms: [] };
        if (method === "ai.getPlatformSnapshot") return snap;
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await screen.findByText("main-ok@demo.test");

    // 1. 打开「配置」弹窗，确认包含/排除 Tab 不在主面板内，点击加号打开标签选择弹窗并切换到「排除」排除 #受限
    fireEvent.click(screen.getByTestId("filter-popover-trigger"));
    expect(screen.queryByTestId("filter-tag-mode-switch")).toBeNull();
    fireEvent.click(screen.getByTestId("filter-tag-add-btn"));
    expect(screen.getByTestId("filter-tag-picker-popover")).toBeTruthy();
    fireEvent.click(screen.getByTestId("filter-tag-mode-exclude"));
    fireEvent.click(screen.getByTestId("filter-tag-受限"));

    await waitFor(() => {
      expect(screen.queryByText("main-limited@demo.test")).toBeNull();
      expect(screen.getByText("main-ok@demo.test")).toBeTruthy();
      expect(screen.getByText("backup@demo.test")).toBeTruthy();
      expect(screen.queryByTestId("filter-popover-badge")).toBeNull();
      expect(screen.getByTestId("filter-active-exclude-受限")).toBeTruthy();
      expect(traceBag["ai.tab_filter_demo"]).toContain("excludeTagFilters");
    });

    // 2. 再切到「包含」模式并选择 #主力：最终仅展示含 #主力 且不含 #受限 的账号
    fireEvent.click(screen.getByTestId("filter-tag-mode-include"));
    fireEvent.click(screen.getByTestId("filter-tag-主力"));

    await waitFor(() => {
      expect(screen.getByText("main-ok@demo.test")).toBeTruthy();
      expect(screen.queryByText("main-limited@demo.test")).toBeNull();
      expect(screen.queryByText("backup@demo.test")).toBeNull();
      expect(screen.getByTestId("filter-active-include-主力")).toBeTruthy();
      expect(screen.queryByTestId("filter-popover-badge")).toBeNull();
    });

    // 3. 点击标签选择弹窗顶栏关闭按钮收起小弹窗（主配置弹窗仍保持展开），再直接点击标签区胶囊一键移除「不含 #受限」
    fireEvent.click(screen.getByTestId("filter-tag-picker-close"));
    expect(screen.queryByTestId("filter-tag-picker-popover")).toBeNull();
    expect(screen.getByTestId("filter-popover-panel")).toBeTruthy();
    fireEvent.click(screen.getByTestId("filter-active-exclude-受限"));
    await waitFor(() => {
      expect(screen.getByText("main-limited@demo.test")).toBeTruthy();
      expect(screen.queryByTestId("filter-active-exclude-受限")).toBeNull();
      expect(screen.queryByTestId("filter-popover-badge")).toBeNull();
    });
  });

  it("displays account counts for 全部/健康/异常 inside Config popover", async () => {
    const mk = (id: string, email: string, health: "healthy" | "abnormal"): PublicAccountEnvelope => ({
      ...MOCK_ACC,
      id,
      identity: email,
      displayName: id,
      requiresReauth: health === "abnormal",
      projection: {
        ...MOCK_ACC.projection,
        id,
        title: email,
        health,
        searchHaystack: email,
      },
    });
    const snap: PlatformSnapshot = {
      ...MOCK_SNAP,
      accounts: [
        mk("acc-h1", "h1@demo.test", "healthy"),
        mk("acc-h2", "h2@demo.test", "healthy"),
        mk("acc-ab1", "ab1@demo.test", "abnormal"),
      ],
    };
    const traceBag: Record<string, string> = {};
    const traceMgr = {
      get: (k: string) => traceBag[k] ?? "",
      set: (k: string, v: string) => {
        traceBag[k] = v;
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, platforms: [] };
        if (method === "ai.getPlatformSnapshot") return snap;
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    await screen.findByText("h1@demo.test");

    fireEvent.click(screen.getByTestId("filter-popover-trigger"));
    expect(screen.getByTestId("filter-health-all-count").textContent).toBe("3");
    expect(screen.getByTestId("filter-health-healthy-count").textContent).toBe("2");
    expect(screen.getByTestId("filter-health-abnormal-count").textContent).toBe("1");
  });

  it("forces usage summaries scan alongside account refresh when refreshing a single card", async () => {
    clearAIPlatformPlugins();
    const usageSnap: PlatformSnapshot = {
      ...MOCK_SNAP,
      descriptor: { ...MOCK_DESC, supportsUsage: true },
      accounts: [{ ...MOCK_ACC, projection: { ...MOCK_ACC.projection, planLabel: "FREE" } }],
    };
    const refreshedSnap: PlatformSnapshot = {
      ...usageSnap,
      revision: 2,
      accounts: [{ ...MOCK_ACC, projection: { ...MOCK_ACC.projection, planLabel: "PRO" } }],
    };
    const callMock = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, platforms: [] };
      if (method === "ai.getPlatformSnapshot") return usageSnap;
      if (method === "ai.refreshAccount") return refreshedSnap;
      if (method === "ai.getUsageSummaries") {
        const cost = params?.forceScan ? 1.51 : 0.87;
        return {
          platform: "demo",
          updatedAtMs: Date.now(),
          currency: "USD",
          fxRate: 1,
          pricingMode: "standard",
          summaries: {
            "acc-1": {
              accountId: "acc-1",
              accountKey: "alice@demo.test",
              requestCount: params?.forceScan ? 8 : 7,
              totalTokens: params?.forceScan ? 3_260_000 : 2_850_000,
              costUsd: cost,
              observedCostUsd: cost,
              estimatedTotalCostUsd: cost,
              predictedWeeklyUsd: 68.51,
              remainingWeeklyUsd: 67.0,
              metricMode: "usd_budget",
            },
          },
        };
      }
      return {};
    });
    const traceBag: Record<string, string> = {};
    const traceMgr = {
      get: (k: string) => traceBag[k] ?? "",
      set: (k: string, v: string) => {
        traceBag[k] = v;
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: callMock,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span>D</span>,
      renderAccountCard: (ctx) => (
        <div>
          <span data-testid="card-plan">{ctx.account.projection.planLabel}</span>
          <span data-testid="card-cost">{ctx.usageSummary?.costUsd ?? 0}</span>
          <button type="button" onClick={ctx.onRefresh}>
            刷新配额
          </button>
        </div>
      ),
    });

    try {
      render(
        <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
          <AIRuntimeProvider>
            <StandardPlatformWorkbench platform="demo" />
          </AIRuntimeProvider>
        </AppEnvironmentProvider>,
      );

      await waitFor(() => {
        expect(screen.getByTestId("card-plan").textContent).toBe("FREE");
        expect(screen.getByTestId("card-cost").textContent).toBe("0.87");
      });
      fireEvent.click(screen.getByRole("button", { name: "刷新配额" }));

      await waitFor(() => {
        expect(screen.getByTestId("card-plan").textContent).toBe("PRO");
        expect(screen.getByTestId("card-cost").textContent).toBe("1.51");
      });
      expect(callMock).toHaveBeenCalledWith("ai.refreshAccount", {
        platform: "demo",
        id: "acc-1",
        force: true,
      });
      expect(callMock).toHaveBeenCalledWith("ai.getUsageSummaries", {
        platform: "demo",
        forceScan: true,
      });
    } finally {
      clearAIPlatformPlugins();
    }
  });

  it("renders inline search input inside PlatformToolbar left group without popover and supports clear/Escape/subTab toggle", async () => {
    clearAIPlatformPlugins();
    const mk = (id: string, email: string): PublicAccountEnvelope => ({
      ...MOCK_ACC,
      id,
      identity: email,
      displayName: id,
      projection: {
        ...MOCK_ACC.projection,
        id,
        title: email,
        subtitle: email,
        searchHaystack: email,
      },
    });
    const snap: PlatformSnapshot = {
      ...MOCK_SNAP,
      accounts: [mk("acc-1", "alpha@demo.test"), mk("acc-2", "beta@demo.test")],
    };
    const traceBag: Record<string, string> = {};
    const traceMgr = {
      get: (k: string) => traceBag[k] ?? "",
      set: (k: string, v: string) => {
        traceBag[k] = v;
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, platforms: [] };
        if (method === "ai.getPlatformSnapshot") return snap;
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span>D</span>,
      renderAccountCard: (ctx) => <div>{ctx.account.projection.title}</div>,
    });

    try {
      render(
        <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
          <AIRuntimeProvider>
            <StandardPlatformWorkbench platform="demo" />
          </AIRuntimeProvider>
        </AppEnvironmentProvider>,
      );

      await screen.findByText("alpha@demo.test");
      expect(screen.queryByTestId("ai-search-trigger")).toBeNull();
      expect(screen.queryByTestId("ai-search-popover")).toBeNull();

      const leftGroup = screen.getByTestId("aihub-toolbar-left");
      const searchBox = screen.getByTestId("ai-search-box");
      const searchInput = screen.getByTestId("ai-search-input") as HTMLInputElement;
      expect(leftGroup.contains(searchBox)).toBe(true);
      expect(screen.queryByTestId("ai-search-clear")).toBeNull();

      // 输入过滤
      fireEvent.change(searchInput, { target: { value: "beta" } });
      await waitFor(() => {
        expect(screen.queryByText("alpha@demo.test")).toBeNull();
        expect(screen.getByText("beta@demo.test")).toBeTruthy();
      });

      // 点击清空按钮恢复
      fireEvent.click(screen.getByTestId("ai-search-clear"));
      await waitFor(() => {
        expect(screen.getByText("alpha@demo.test")).toBeTruthy();
        expect(searchInput.value).toBe("");
      });

      // Esc 清空当前搜索词
      fireEvent.change(searchInput, { target: { value: "alpha" } });
      await waitFor(() => {
        expect(screen.queryByText("beta@demo.test")).toBeNull();
      });
      fireEvent.keyDown(searchInput, { key: "Escape" });
      await waitFor(() => {
        expect(screen.getByText("beta@demo.test")).toBeTruthy();
        expect(searchInput.value).toBe("");
      });

      // 切换至「多开」子页签隐藏搜索框，切回「账号」重新展示
      fireEvent.click(screen.getByTestId("platform-subtab-instances"));
      expect(screen.queryByTestId("ai-search-box")).toBeNull();
      fireEvent.click(screen.getByTestId("platform-subtab-accounts"));
      expect(screen.getByTestId("ai-search-box")).toBeTruthy();
    } finally {
      clearAIPlatformPlugins();
    }
  });

  it("keeps CompactAccountTable non-shrinking inside flex-col scroll container in list view", async () => {
    clearAIPlatformPlugins();
    const accounts = Array.from({ length: 20 }, (_, i) => ({
      ...MOCK_ACC,
      id: `acc-${i + 1}`,
      identity: `user${i + 1}@demo.test`,
      displayName: `User ${i + 1}`,
      priority: i + 1,
      projection: {
        ...MOCK_ACC.projection,
        id: `acc-${i + 1}`,
        title: `user${i + 1}@demo.test`,
        subtitle: `user${i + 1}@demo.test`,
        searchHaystack: `user${i + 1}@demo.test`,
      },
    }));
    const snap: PlatformSnapshot = {
      ...MOCK_SNAP,
      accounts,
      summary: { ...MOCK_SNAP.summary, total: accounts.length, healthy: accounts.length },
    };
    const traceBag: Record<string, string> = { "ai.view_mode_demo": "list" };
    const traceMgr = {
      get: (k: string) => traceBag[k] ?? "",
      set: (k: string, v: string) => {
        traceBag[k] = v;
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, platforms: [] };
        if (method === "ai.getPlatformSnapshot") return snap;
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span>D</span>,
      renderAccountCard: (ctx) => <div>{ctx.account.projection.title}</div>,
    });

    try {
      render(
        <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
          <AIRuntimeProvider>
            <StandardPlatformWorkbench platform="demo" />
          </AIRuntimeProvider>
        </AppEnvironmentProvider>,
      );

      const tableWrap = await screen.findByTestId("aihub-compact-table");
      expect(tableWrap.querySelectorAll("tbody tr")).toHaveLength(20);
      expect(tableWrap.className).toContain("shrink-0");
      expect(tableWrap.className).toContain("overflow-x-auto");
      expect(tableWrap.className).toContain("overflow-y-hidden");

      const scrollParent = tableWrap.parentElement;
      expect(scrollParent).toBeTruthy();
      expect(scrollParent?.className).toContain("overflow-y-auto");
      expect(scrollParent?.className).toContain("min-h-0");
      expect(scrollParent?.className).toContain("flex-1");
    } finally {
      clearAIPlatformPlugins();
    }
  });

  it("defaults scheduled polling intervals to 0, auto-promotes preset edits, and guards polling behind risk confirmation", async () => {
    expect(DefaultGlobalAISettings.refreshStrategy.activeRefreshMinutes).toBe(0);
    expect(DefaultGlobalAISettings.refreshStrategy.autoRefreshMinutes).toBe(0);
    expect(DefaultGlobalAISettings.scheduledPollingResetV1).toBe(true);

    const onSaveStrategy = vi.fn(async () => {});
    const other: PlatformDescriptor = { ...MOCK_DESC, id: "other", displayName: "Other AI" };
    render(
      <QuotaRefreshStrategyDialog
        open
        catalog={[MOCK_DESC, other]}
        settings={DefaultGlobalAISettings}
        onClose={() => {}}
        onSaveStrategy={onSaveStrategy}
      />,
    );

    // 默认混合模式下两项定时刷新均为「关闭」
    expect(screen.getByTestId("qrs-active-interval-0").getAttribute("aria-checked")).toBe("true");
    expect(screen.getByTestId("qrs-auto-interval-0").getAttribute("aria-checked")).toBe("true");

    // 1. 尝试切到「远端优先」预设 -> 弹出风险警告，取消后保持在混合模式且不保存
    fireEvent.click(screen.getByTestId("qrs-mode-remote_first"));
    expect(screen.getByText("风险警告：切换至「远端优先」模式")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(screen.getByTestId("qrs-mode-hybrid").getAttribute("aria-checked")).toBe("true");
    expect(onSaveStrategy).not.toHaveBeenCalled();

    // 2. 在混合预设下直接点击 15m -> 弹出风险警告，取消保持关闭，确认后自动转为「自定义」并立即自动保存
    fireEvent.click(screen.getByTestId("qrs-active-interval-15"));
    expect(screen.getByText("风险警告：开启活跃账号定时刷新")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "保持关闭" }));
    expect(screen.getByTestId("qrs-active-interval-0").getAttribute("aria-checked")).toBe("true");

    fireEvent.click(screen.getByTestId("qrs-active-interval-15"));
    fireEvent.click(screen.getByRole("button", { name: "已知晓风险，确认开启" }));
    await waitFor(() => {
      expect(screen.getByTestId("qrs-mode-custom").getAttribute("aria-checked")).toBe("true");
      expect(screen.getByTestId("qrs-active-interval-15").getAttribute("aria-checked")).toBe("true");
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "demo",
        expect.objectContaining({
          strategy: expect.objectContaining({ mode: "custom", activeRefreshMinutes: 15 }),
        }),
      );
    });

    // 已开启状态下调整间隔（15m -> 30m）及关闭（30m -> 0）不重复弹窗；再次从 0 开启需重新弹窗确认
    fireEvent.click(screen.getByTestId("qrs-active-interval-30"));
    expect(screen.queryByText("风险警告：开启活跃账号定时刷新")).toBeNull();

    fireEvent.click(screen.getByTestId("qrs-active-interval-0"));
    fireEvent.click(screen.getByTestId("qrs-active-interval-60"));
    expect(screen.getByText("风险警告：开启活跃账号定时刷新")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "已知晓风险，确认开启" }));

    // 3. 点击全量账号池后台串行巡检 30m -> 弹出风险警告，确认后自动保存，且另一平台 other 不受影响
    fireEvent.click(screen.getByTestId("qrs-auto-interval-30"));
    expect(screen.getByText("风险警告：开启全量账号池后台巡检")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "已知晓风险，确认开启" }));

    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "demo",
        expect.objectContaining({
          strategy: expect.objectContaining({
            mode: "custom",
            activeRefreshMinutes: 60,
            autoRefreshMinutes: 30,
          }),
        }),
      );
    });
    fireEvent.click(screen.getByTestId("qrs-plat-tab-other"));
    expect(screen.getByTestId("qrs-mode-hybrid").getAttribute("aria-checked")).toBe("true");
    expect(screen.getByTestId("qrs-active-interval-0").getAttribute("aria-checked")).toBe("true");
  });

  it("renders capability-specific local tab content and auto-enables auto-refresh when editing from manual_only", async () => {
    const livePlat: PlatformDescriptor = { ...MOCK_DESC, id: "liveplat", displayName: "Live AI", supportsLive: true, supportsUsage: true };
    const usageOnlyPlat: PlatformDescriptor = { ...MOCK_DESC, id: "usageplat", displayName: "Usage AI", supportsLive: false, supportsUsage: true };
    const remoteOnlyPlat: PlatformDescriptor = { ...MOCK_DESC, id: "remoteplat", displayName: "Remote AI", supportsLive: false, supportsUsage: false };
    const onSaveStrategy = vi.fn(async () => {});

    render(
      <QuotaRefreshStrategyDialog
        open
        initialTab="local"
        catalog={[livePlat, usageOnlyPlat, remoteOnlyPlat]}
        settings={DefaultGlobalAISettings}
        onClose={() => {}}
        onSaveStrategy={onSaveStrategy}
      />,
    );

    // 1. supportsLive 平台：显示本地推算、计价口径和调试日志
    expect(screen.getByTestId("qrs-poll-20")).toBeTruthy();
    expect(screen.getByTestId("qrs-pricing-standard")).toBeTruthy();
    expect(screen.getByTestId("qrs-debug-log-card")).toBeTruthy();

    // 2. 切换到仅 supportsUsage 平台：默认保持独立「刷新与调度」标签，切到「本地计算与日志」后隐藏推算项并保留独立计价口径
    fireEvent.click(screen.getByTestId("qrs-plat-tab-usageplat"));
    expect(screen.getByRole("tab", { name: /刷新与调度/ }).getAttribute("aria-selected")).toBe("true");
    fireEvent.click(screen.getByRole("tab", { name: /本地计算与日志/ }));
    expect(screen.queryByTestId("qrs-poll-20")).toBeNull();
    expect(screen.queryByTestId("qrs-debug-log-card")).toBeNull();
    expect(screen.getByTestId("qrs-pricing-standard")).toBeTruthy();
    fireEvent.click(screen.getByTestId("qrs-pricing-promo"));
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "usageplat",
        expect.objectContaining({
          pricingMode: "promo",
          strategy: expect.objectContaining({ mode: "custom" }),
        }),
      );
    });

    // 3. 切换到纯远端平台：各自保持独立默认「刷新与调度」，切到本地标签仅显示说明卡
    fireEvent.click(screen.getByTestId("qrs-plat-tab-remoteplat"));
    expect(screen.getByRole("tab", { name: /刷新与调度/ }).getAttribute("aria-selected")).toBe("true");
    fireEvent.click(screen.getByRole("tab", { name: /本地计算与日志/ }));
    expect(screen.queryByTestId("qrs-pricing-standard")).toBeNull();
    expect(screen.getByTestId("qrs-tab-local").textContent).toContain("仅支持远端配额刷新");

    // 4. 在手动模式下开启前台自动刷新 -> 自动开启 platformAutoRefresh 并转为自定义
    fireEvent.click(screen.getByRole("tab", { name: /刷新与调度/ }));
    fireEvent.click(screen.getByTestId("qrs-mode-manual_only"));
    await waitFor(() => {
      expect(screen.getByTestId("qrs-mode-manual_only").getAttribute("aria-checked")).toBe("true");
    });
    fireEvent.click(screen.getByRole("switch", { name: "切回前台自动刷新当前活跃号" }));
    await waitFor(() => {
      expect(onSaveStrategy).toHaveBeenLastCalledWith(
        "remoteplat",
        expect.objectContaining({
          strategy: expect.objectContaining({
            mode: "custom",
            foregroundRefreshEnabled: true,
            platformAutoRefresh: { remoteplat: true },
          }),
        }),
      );
    });
  });

  it("renders AccountCardHeader and CompactAccountGrid without top-left checkboxes and toggles selection via overflow 多选", () => {
    const onHeaderSelect = vi.fn();
    const onCompactSelect = vi.fn();
    const { container } = render(
      <>
        <AccountCardHeader
          platform="demo"
          title="alice@example.com"
          subtitle="Demo"
          copyLabel="复制"
          badges={<span>FREE</span>}
          onCopyIdentity={vi.fn()}
        />
        <AccountCardFooter
          isActive={false}
          isSwitching={false}
          switchTitle="切号"
          onSwitch={vi.fn()}
          onEdit={vi.fn()}
          exportTestId="footer-export-1"
          onExport={vi.fn()}
          detailTestId="footer-detail-1"
          moreButtonTestId="footer-more-1"
          selected={false}
          selectTestId="footer-select-1"
          onToggleSelect={onHeaderSelect}
          onOpenDetail={vi.fn()}
        />
        <CompactAccountGrid
          singlePlatform="demo"
          items={[
            {
              platform: "demo",
              id: "c1",
              title: "bob@example.com",
              rawIdentity: "bob@example.com",
              planLabel: "PRO",
              isActive: false,
              chips: [],
              canRefresh: true,
              canCheckin: false,
            },
          ]}
          selectedKeys={new Set(["demo:c1"])}
          busyRefreshKey={null}
          busySwitchKey={null}
          busyCheckinId={null}
          onToggleSelect={onCompactSelect}
          onCopyIdentity={vi.fn()}
          onOpenDetail={vi.fn()}
          onSwitch={vi.fn()}
          onOpenLaunchOptions={vi.fn()}
          onRefresh={vi.fn()}
        />
      </>,
    );

    expect(container.querySelector('input[type="checkbox"]')).toBeNull();
    expect(screen.getByTestId("compact-card-demo-c1").getAttribute("data-selected")).toBe("true");
    expect(screen.getByTitle("alice@example.com")).toBeTruthy();
    expect(screen.getByTitle("bob@example.com")).toBeTruthy();

    expect(screen.queryByTestId("footer-export-1")).toBeNull();
    const footerDetailBtn = screen.getByTestId("footer-detail-1");
    expect(footerDetailBtn.parentElement?.firstElementChild).toBe(footerDetailBtn);

    fireEvent.click(screen.getByTestId("footer-more-1"));
    expect(screen.queryByRole("menuitem", { name: "查看详情" })).toBeNull();
    expect(screen.getByTestId("footer-export-1")).toBeTruthy();
    fireEvent.click(screen.getByTestId("footer-select-1"));
    expect(onHeaderSelect).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTestId("compact-more-demo-c1"));
    expect(screen.getByRole("menuitem", { name: "查看详情" })).toBeTruthy();
    const compactSelect = screen.getByTestId("compact-select-demo-c1");
    expect(compactSelect.textContent).toContain("多选");
    expect(compactSelect.textContent).toContain("已选");
    fireEvent.click(compactSelect);
    expect(onCompactSelect).toHaveBeenCalledWith("demo", "c1");
  });

  it("preserves a saved wakeup tab while platform capabilities load", async () => {
    let finishLoad!: (snapshot: PlatformSnapshot) => void;
    const pendingSnapshot = new Promise<PlatformSnapshot>((resolve) => { finishLoad = resolve; });
    const traceManager = {
      get: (key: string) => key === "ai.sub_tab_demo" ? "wakeup" : "",
      set: vi.fn(),
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return MOCK_OVERVIEW;
        if (method === "ai.getPlatformSnapshot") return pendingSnapshot;
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
    } as unknown as BackendClient;
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );
    await waitFor(() => expect(backend.call).toHaveBeenCalledWith("ai.getPlatformSnapshot", { platform: "demo" }));
    expect(traceManager.set).not.toHaveBeenCalledWith("ai.sub_tab_demo", "accounts");
    finishLoad({ ...MOCK_SNAP, descriptor: { ...MOCK_DESC, supportsWakeup: true } });
    expect(await screen.findByText(/暂无 .* 唤醒任务/)).toBeTruthy();
  });

  it("selects the visible row when only a hidden row was previously selected", async () => {
    const second = {
      ...MOCK_ACC, id: "acc-2", identity: "bob@demo.test", displayName: "Bob",
      projection: { ...MOCK_ACC.projection, id: "acc-2", title: "Bob", searchHaystack: "bob@demo.test" },
    };
    const traceManager = {
      get: (key: string) => key === "ai.view_mode_demo" ? "list" : "",
      set: vi.fn(),
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return MOCK_OVERVIEW;
        if (method === "ai.getPlatformSnapshot") return { ...MOCK_SNAP, accounts: [MOCK_ACC, second] };
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
    } as unknown as BackendClient;
    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );
    const selectAll = await screen.findByRole<HTMLInputElement>("checkbox", { name: "全选当前列表" });
    const aliceCheckbox = (await screen.findByText("Alice")).closest("tr")!.querySelector("input")!;
    fireEvent.click(aliceCheckbox);
    expect(aliceCheckbox.checked).toBe(true);
    fireEvent.change(screen.getByTestId("ai-search-input"), { target: { value: "bob" } });
    await waitFor(() => expect(screen.queryByText("Alice")).toBeNull());
    expect(screen.getByTestId("aihub-batch-bar").textContent).toContain("已选 1 项");
    expect(selectAll.checked).toBe(false);
    fireEvent.click(selectAll);
    expect(selectAll.checked).toBe(true);
  });

  it("supports direct card click, corner badges, invert/clear in selection mode across StandardPlatformWorkbench, CompactAccountGrid, and CompactAccountTable", async () => {
    clearAIPlatformPlugins();
    const accounts: PublicAccountEnvelope[] = [
      { ...MOCK_ACC, id: "acc-1", identity: "one@demo.test", displayName: "One" },
      { ...MOCK_ACC, id: "acc-2", identity: "two@demo.test", displayName: "Two" },
    ];
    const snap: PlatformSnapshot = {
      ...MOCK_SNAP,
      accounts,
      activeAccountId: "acc-1",
      summary: { ...MOCK_SNAP.summary, total: 2, healthy: 2 },
    };
    const traceBag: Record<string, string> = {};
    const traceMgr = {
      get: (k: string) => traceBag[k] ?? "",
      set: (k: string, v: string) => {
        traceBag[k] = v;
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;
    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return { ...MOCK_OVERVIEW, platforms: [] };
        if (method === "ai.getPlatformSnapshot") return snap;
        return {};
      }),
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      order: 1,
      renderIcon: () => <span>D</span>,
      renderAccountCard: (ctx) => (
        <SortableCardShell
          id={ctx.account.id}
          sortable={Boolean(ctx.sortable)}
          isActive={ctx.isActive}
          selected={ctx.isSelected}
          testId={`demo-card-${ctx.account.id}`}
        >
          <div>{ctx.account.identity}</div>
          <AccountCardFooter
            isActive={ctx.isActive}
            isSwitching={false}
            switchTitle="切号"
            onSwitch={ctx.onSwitch}
            moreButtonTestId={`demo-more-${ctx.account.id}`}
            selected={ctx.isSelected}
            selectTestId={`demo-select-${ctx.account.id}`}
            onToggleSelect={ctx.onToggleSelect}
            onOpenDetail={() => ctx.onOpenDetail()}
          />
        </SortableCardShell>
      ),
    });

    try {
      render(
        <AppEnvironmentProvider value={{ backend, traceManager: traceMgr }}>
          <AIRuntimeProvider>
            <StandardPlatformWorkbench platform="demo" />
          </AIRuntimeProvider>
        </AppEnvironmentProvider>,
      );

      const card1 = await screen.findByTestId("demo-card-acc-1");
      const card2 = screen.getByTestId("demo-card-acc-2");

      // 常态下无勾选角标、无多选态标记，点击卡片本体不会选中
      expect(screen.queryByTestId("demo-card-acc-1-select-badge")).toBeNull();
      expect(card1.getAttribute("data-selection-mode")).toBeNull();
      fireEvent.click(card2);
      expect(screen.queryByTestId("aihub-batch-bar")).toBeNull();

      // 通过底栏「... -> 多选」选中第一张卡后进入多选态
      fireEvent.click(screen.getByTestId("demo-more-acc-1"));
      fireEvent.click(screen.getByTestId("demo-select-acc-1"));
      expect(screen.getByTestId("aihub-batch-bar").textContent).toContain("已选 1 项");
      expect(card1.getAttribute("data-selection-mode")).toBe("true");
      expect(card2.getAttribute("data-selection-mode")).toBe("true");
      expect(screen.getByTestId("demo-card-acc-1-select-badge").getAttribute("aria-checked")).toBe("true");
      expect(screen.getByTestId("demo-card-acc-2-select-badge").getAttribute("aria-checked")).toBe("false");

      // 多选态下点击卡片内部「切号」按钮不误触选中，直接点击卡片本体可勾选第二张
      const switchBtn = card2.querySelector("button.motehalo-card-switch-main") as HTMLButtonElement;
      fireEvent.click(switchBtn);
      expect(card2.getAttribute("data-selected")).toBeNull();

      fireEvent.click(card2);
      expect(card2.getAttribute("data-selected")).toBe("true");
      expect(screen.getByTestId("aihub-batch-bar").textContent).toContain("已选 2 项");
      expect(screen.getByRole("button", { name: "取消全选" })).toBeTruthy();

      // 反选后清空，退出多选态并隐藏角标
      fireEvent.click(screen.getByTestId("demo-card-acc-1-select-badge"));
      expect(card1.getAttribute("data-selected")).toBeNull();
      expect(card2.getAttribute("data-selected")).toBe("true");
      fireEvent.click(screen.getByRole("button", { name: "反选" }));
      expect(card1.getAttribute("data-selected")).toBe("true");
      expect(card2.getAttribute("data-selected")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "取消" }));
      expect(screen.queryByTestId("aihub-batch-bar")).toBeNull();
      expect(screen.queryByTestId("demo-card-acc-1-select-badge")).toBeNull();
    } finally {
      clearAIPlatformPlugins();
    }

    // 紧凑网格与表格在多选态下也支持直接点选卡片/行且不拦截内部按钮
    const onCompactToggle = vi.fn();
    const onCompactSwitch = vi.fn();
    const onTableToggle = vi.fn();
    render(
      <>
        <CompactAccountGrid
          singlePlatform="demo"
          items={[
            {
              platform: "demo",
              id: "c1",
              title: "c1@demo.test",
              rawIdentity: "c1@demo.test",
              planLabel: "PRO",
              isActive: false,
              chips: [],
              canRefresh: false,
              canCheckin: false,
            },
          ]}
          selectedKeys={new Set(["demo:other"])}
          busyRefreshKey={null}
          busySwitchKey={null}
          busyCheckinId={null}
          onToggleSelect={onCompactToggle}
          onCopyIdentity={vi.fn()}
          onOpenDetail={vi.fn()}
          onSwitch={onCompactSwitch}
          onOpenLaunchOptions={vi.fn()}
          onRefresh={vi.fn()}
        />
        <CompactAccountTable
          singlePlatform="demo"
          rows={[
            {
              platform: "demo",
              id: "t1",
              title: "t1@demo.test",
              rawIdentity: "t1@demo.test",
              planLabel: "PRO",
              isActive: false,
              canRefresh: false,
              canCheckin: false,
            },
          ]}
          selectedKeys={new Set(["demo:other"])}
          busyRefreshKey={null}
          busySwitchKey={null}
          busyCheckinId={null}
          onToggleSelect={onTableToggle}
          onToggleSelectAll={vi.fn()}
          onCopyIdentity={vi.fn()}
          onOpenDetail={vi.fn()}
          onSwitch={vi.fn()}
          onRefresh={vi.fn()}
          onDelete={vi.fn()}
        />
      </>,
    );

    const compactCard = screen.getByTestId("compact-card-demo-c1");
    expect(compactCard.getAttribute("data-selection-mode")).toBe("true");
    fireEvent.click(compactCard.querySelector("button.motehalo-card-switch-main") as HTMLButtonElement);
    expect(onCompactSwitch).toHaveBeenCalledTimes(1);
    expect(onCompactToggle).not.toHaveBeenCalled();

    fireEvent.click(compactCard);
    expect(onCompactToggle).toHaveBeenCalledWith("demo", "c1");

    fireEvent.click(screen.getByText("t1@demo.test"));
    expect(onTableToggle).toHaveBeenCalledWith("demo", "t1");
  });

  it("uses pointer cursor instead of grab hand on idle sortable cards and table rows", () => {
    const items = [
      {
        platform: "demo",
        id: "c1",
        title: "c1@demo.test",
        rawIdentity: "c1@demo.test",
        planLabel: "PRO",
        isActive: false,
        chips: [],
        canRefresh: false,
        canCheckin: false,
      },
      {
        platform: "demo",
        id: "c2",
        title: "c2@demo.test",
        rawIdentity: "c2@demo.test",
        planLabel: "PRO",
        isActive: false,
        chips: [],
        canRefresh: false,
        canCheckin: false,
      },
    ];
    const rows = items.map(({ chips: _chips, ...rest }) => rest);

    const { container } = render(
      <>
        <SortableCardShell id="s1" sortable isActive={false} testId="sortable-card-s1">
          <span>card</span>
        </SortableCardShell>
        <CompactAccountGrid
          singlePlatform="demo"
          canDragSort
          items={items}
          selectedKeys={new Set()}
          busyRefreshKey={null}
          busySwitchKey={null}
          busyCheckinId={null}
          onReorder={vi.fn()}
          onToggleSelect={vi.fn()}
          onCopyIdentity={vi.fn()}
          onOpenDetail={vi.fn()}
          onSwitch={vi.fn()}
          onOpenLaunchOptions={vi.fn()}
          onRefresh={vi.fn()}
        />
        <CompactAccountTable
          singlePlatform="demo"
          canDragSort
          rows={rows}
          selectedKeys={new Set()}
          busyRefreshKey={null}
          busySwitchKey={null}
          busyCheckinId={null}
          onReorder={vi.fn()}
          onToggleSelect={vi.fn()}
          onToggleSelectAll={vi.fn()}
          onCopyIdentity={vi.fn()}
          onOpenDetail={vi.fn()}
          onSwitch={vi.fn()}
          onRefresh={vi.fn()}
          onDelete={vi.fn()}
        />
      </>,
    );

    const standardCard = screen.getByTestId("sortable-card-s1");
    expect(standardCard.classList.contains("cursor-pointer")).toBe(true);
    expect(standardCard.classList.contains("cursor-grab")).toBe(false);
    expect(standardCard.className).not.toContain("active:cursor-grabbing");

    const compactCard = screen.getByTestId("compact-card-demo-c1");
    expect(compactCard.classList.contains("cursor-pointer")).toBe(true);
    expect(compactCard.classList.contains("cursor-grab")).toBe(false);
    expect(compactCard.className).not.toContain("active:cursor-grabbing");

    const tableRow = container.querySelector("tr.motehalo-account-row") as HTMLElement;
    expect(tableRow.classList.contains("cursor-pointer")).toBe(true);
    expect(tableRow.classList.contains("cursor-grab")).toBe(false);
    expect(tableRow.className).not.toContain("active:cursor-grabbing");
  });

  it("removes sanitized export track, uses single 6-char passphrase with visibility toggle, keeps password on copy, and shows copied state", async () => {
    const encryptedEnvelope = JSON.stringify({
      format: "motehalo-ai-encrypted-v2",
      kdf: "PBKDF2-SHA256",
      cipher: "AES-256-GCM",
      iterations: 200000,
      salt: "abc",
      nonce: "def",
      ciphertext: "ghi",
    });
    const backendCall = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "ai.listBackups") return { backupDir: "", items: [] };
      if (method === "ai.exportData") {
        return { mode: "encrypted", format: "motehalo-ai-encrypted-v2", accountCount: 1, encrypted: true, content: encryptedEnvelope };
      }
      if (method === "host.writeClipboard") return { ok: true };
      return {};
    });
    const backend = {
      call: backendCall,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <BackupExportDialog
            open
            initialTab="export"
            platform="demo"
            accountIds={["acc-1"]}
            singleAccountLabel="user@demo.test"
            onClose={() => {}}
          />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    // 零凭据脱敏清单已移除，仅保留加密压缩与 Cockpit 迁移两个模式
    expect(screen.queryByTestId("export-mode-sanitized")).toBeNull();
    expect(screen.getByTestId("export-mode-encrypted")).toBeTruthy();
    expect(screen.getByTestId("export-mode-cockpit_json")).toBeTruthy();

    // 单主密码输入框，支持明文显示切换，最低 6 位
    const passInput = screen.getByTestId("export-passphrase-input") as HTMLInputElement;
    expect(passInput.type).toBe("password");
    expect(passInput.placeholder).toContain("6 位");
    fireEvent.click(screen.getByTestId("export-passphrase-toggle"));
    expect(passInput.type).toBe("text");

    fireEvent.change(passInput, { target: { value: "12345" } });
    fireEvent.click(screen.getByTestId("export-copy-btn"));
    const inlineErr = await screen.findByTestId("export-inline-error");
    expect(inlineErr.textContent).toContain("至少 6 位主密码");
    // 校验错误必须放在按钮行右侧槽内，且弹窗保持紧凑宽度（570px）与稳定高度
    expect(screen.getByTestId("export-action-row").contains(inlineErr)).toBe(true);
    expect(screen.getByTestId("ai-backup-export-dialog").style.maxWidth).toBe("min(570px, 94vw)");

    fireEvent.change(passInput, { target: { value: "secret123" } });
    const saveFileBtn = screen.getByTestId("export-save-file-btn") as HTMLButtonElement;
    const copyBtn = screen.getByTestId("export-copy-btn") as HTMLButtonElement;
    fireEvent.click(copyBtn);
    // 点击「复制到剪贴板」时绝不禁用/闪灰相邻的「导出保存到文件」按钮，也不闪灰复制按钮本身
    expect(saveFileBtn.disabled).toBe(false);
    expect(copyBtn.disabled).toBe(false);

    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith(
        "ai.exportData",
        expect.objectContaining({ mode: "encrypted", passphrase: "secret123", stripPersonalMeta: true }),
      );
      expect(backendCall).toHaveBeenCalledWith("host.writeClipboard", { text: encryptedEnvelope });
    });

    // 复制成功后按钮提示已复制，且绝不清空已输入的密码
    expect(screen.getByTestId("export-copy-btn").textContent).toContain("已复制");
    expect(passInput.value).toBe("secret123");
  });

  it("hides platform grid in Token/Key tab, auto-detects encrypted text with passphrase prompt, renders platform result card, and offers fallback on error", async () => {
    const encryptedEnvelope = JSON.stringify({
      format: "motehalo-ai-encrypted-v2",
      kdf: "PBKDF2-SHA256",
      cipher: "AES-256-GCM",
      iterations: 200000,
      salt: "abc",
      nonce: "def",
      ciphertext: "cipher-payload",
    });
    const backendCall = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "ai.importTokens") {
        if (params?.rawText === "unknown-bare-token" && !params?.forcePlatform) {
          throw new Error("未识别到有效的 AI 平台账号数据");
        }
        if (params?.passphrase === "secret123") {
          return {
            importedCount: 1,
            updatedCount: 0,
            groupCount: 0,
            skippedCount: 0,
            platforms: ["demo"],
            encrypted: true,
            platformSummaries: [
              {
                platform: "demo",
                label: "Demo AI",
                count: 1,
                newCount: 1,
                mergeCount: 0,
                samples: ["alice@demo.test"],
              },
            ],
          };
        }
        return {
          importedCount: 1,
          updatedCount: 0,
          groupCount: 0,
          skippedCount: 0,
          platforms: ["demo"],
          platformSummaries: [
            { platform: "demo", label: "Demo AI", count: 1, newCount: 1, mergeCount: 0, samples: ["bob@demo.test"] },
          ],
        };
      }
      return {};
    });
    const backend = {
      call: backendCall,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;
    const onClose = vi.fn();

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <ImportWizardDialog open platform="demo" initialTab="token" onClose={onClose} />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    // Token / Key 页签不显示顶部 15 平台选择网格
    expect(screen.queryByTestId("add-platform-demo")).toBeNull();

    // 提交按钮位于右上角，底部加密主密码输入框默认直接显示，主输入框保持固定高度不随识别态变化
    const submitBtn = screen.getByTestId("token-import-submit-btn");
    expect(screen.getByTestId("token-import-header-row").contains(submitBtn)).toBe(true);
    expect(screen.getByTestId("token-encrypted-passphrase-box")).toBeTruthy();
    const textarea = screen.getByTestId("token-import-textarea") as HTMLTextAreaElement;
    const initialClass = textarea.className;
    const passInput = screen.getByTestId("token-passphrase-input") as HTMLInputElement;
    expect(passInput).toBeTruthy();

    // 粘贴加密授权文本后自动识别并保持主输入框高度不变
    fireEvent.change(textarea, { target: { value: encryptedEnvelope } });
    expect(textarea.className).toBe(initialClass);
    expect(submitBtn.textContent).toContain("解密并导入账号");

    fireEvent.change(passInput, { target: { value: "secret123" } });
    fireEvent.click(screen.getByTestId("token-import-submit-btn"));

    // 一步解密入库后展示优雅的平台结果卡片（不直接闪退关闭）
    const resultCard = await screen.findByTestId("token-import-result-card");
    expect(resultCard.textContent).toContain("识别并导入完成");
    expect(resultCard.textContent).toContain("Demo AI");
    expect(resultCard.textContent).toContain("alice@demo.test");
    expect(onClose).not.toHaveBeenCalled();

    // 点击「继续导入」回到空输入态，测试无法自动识别时按需弹出手动指定平台兜底
    fireEvent.click(screen.getByTestId("token-import-more-btn"));
    const nextTextarea = screen.getByTestId("token-import-textarea") as HTMLTextAreaElement;
    fireEvent.change(nextTextarea, { target: { value: "unknown-bare-token" } });
    fireEvent.click(screen.getByTestId("token-import-submit-btn"));

    const tokenErr = await screen.findByTestId("token-import-error");
    expect(tokenErr).toBeTruthy();
    expect(screen.getByTestId("token-import-action-row").contains(tokenErr)).toBe(true);
    expect(screen.getByTestId("token-fallback-platform-select")).toBeTruthy();

    // 按指定平台重新导入成功
    fireEvent.click(screen.getByTestId("token-import-submit-btn"));
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith(
        "ai.importTokens",
        expect.objectContaining({ rawText: "unknown-bare-token", forcePlatform: true, platform: "demo" }),
      );
    });
    expect(await screen.findByTestId("token-import-result-card")).toBeTruthy();
    fireEvent.click(screen.getByTestId("token-import-done-btn"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("replaces device-code flow with copy-auth-link button, removes waiting-panel action buttons, and reuses pending sessions", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      brandSoftBg: "rgba(37,99,235,0.1)",
      order: 1,
      oauthButtonLabel: "Demo 浏览器授权",
      renderIcon: () => null,
      renderAccountCard: (ctx) => <div>{ctx.account.projection.title}</div>,
      renderImportAuthExtras: (ctx) => (
        <button
          type="button"
          data-testid="toggle-qr-mode-btn"
          onClick={() => ctx.onChangeOAuthMode?.(ctx.oauthMode === "wxide_qr" ? "browser" : "wxide_qr")}
        >
          切换扫码模式
        </button>
      ),
    });

    let seq = 0;
    const backendCall = vi.fn(async (method: string, params?: Record<string, unknown>) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "ai.startOAuth") {
        seq += 1;
        return {
          platform: "demo",
          mode: "browser",
          loginId: `login-${seq}`,
          authUrl: `https://auth.demo.test/authorize?seq=${seq}`,
          status: "pending",
          expiresAt: Date.now() + 300_000,
          callbackHint: "完成浏览器授权后自动同步。",
        };
      }
      if (method === "ai.cancelOAuth") return { ok: true };
      if (method === "host.writeClipboard") return { ok: true, text: params?.text };
      if (method === "host.openExternal") return { ok: true };
      return {};
    });
    const backend = {
      call: backendCall,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <ImportWizardDialog open platform="demo" initialTab="oauth" onClose={vi.fn()} />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    // 顶部显示「复制授权链接」，无「使用设备码登录」
    const copyBtn = await screen.findByTestId("oauth-copy-link-btn");
    expect(copyBtn.textContent).toContain("复制授权链接");
    expect(screen.queryByText("使用设备码登录")).toBeNull();

    // 首次点击「复制授权链接」：后台创建会话（禁用内置窗口）、不自动弹默认浏览器、直接复制链接
    fireEvent.click(copyBtn);
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith(
        "ai.startOAuth",
        expect.objectContaining({
          platform: "demo",
          mode: "browser",
          extra: expect.objectContaining({ useBuiltinWindow: false }),
        }),
      );
      expect(backendCall).toHaveBeenCalledWith("host.writeClipboard", {
        text: "https://auth.demo.test/authorize?seq=1",
      });
    });
    expect(backendCall).not.toHaveBeenCalledWith("host.openExternal", expect.anything());

    // 等待框展示状态，且右上角已移除「重开链接」与「复制」按钮
    expect(await screen.findByText("等待浏览器完成授权...")).toBeTruthy();
    expect(screen.queryByText("重开链接")).toBeNull();
    expect(screen.queryByText("外部浏览器打开")).toBeNull();
    expect(screen.queryByRole("button", { name: "复制" })).toBeNull();

    // 再次点击「复制授权链接」：直接复用当前 pending 会话链接，不重新发起 startOAuth
    fireEvent.click(screen.getByTestId("oauth-copy-link-btn"));
    await waitFor(() => {
      const copyCalls = backendCall.mock.calls.filter(([m]) => m === "host.writeClipboard");
      expect(copyCalls).toHaveLength(2);
      expect(copyCalls[1]?.[1]).toEqual({ text: "https://auth.demo.test/authorize?seq=1" });
    });
    expect(backendCall.mock.calls.filter(([m]) => m === "ai.startOAuth")).toHaveLength(1);

    // 此时若点击主按钮，则直接用默认浏览器打开同一 pending 会话链接，不作废会话
    fireEvent.click(screen.getByRole("button", { name: "Demo 浏览器授权" }));
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith("host.openExternal", {
        url: "https://auth.demo.test/authorize?seq=1",
      });
    });
    expect(backendCall.mock.calls.filter(([m]) => m === "ai.startOAuth")).toHaveLength(1);

    // 取消授权后再点「复制授权链接」：重新生成新会话并复制新链接
    fireEvent.click(screen.getByRole("button", { name: "取消授权" }));
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith("ai.cancelOAuth", { loginId: "login-1" });
    });
    fireEvent.click(screen.getByTestId("oauth-copy-link-btn"));
    await waitFor(() => {
      expect(backendCall.mock.calls.filter(([m]) => m === "ai.startOAuth")).toHaveLength(2);
      expect(backendCall).toHaveBeenCalledWith("host.writeClipboard", {
        text: "https://auth.demo.test/authorize?seq=2",
      });
    });

    // 切到二维码模式（*_qr）时自动隐藏「复制授权链接」按钮
    fireEvent.click(screen.getByTestId("toggle-qr-mode-btn"));
    expect(screen.queryByTestId("oauth-copy-link-btn")).toBeNull();
  });

  it("prepares reauth session without auto-opening browser and lets user copy the reauth link", async () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "demo",
      displayName: "Demo AI",
      shortName: "Demo",
      route: "/ai/demo",
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      brandSoftBg: "rgba(37,99,235,0.1)",
      order: 1,
      oauthButtonLabel: "Demo 浏览器授权",
      renderIcon: () => null,
      renderAccountCard: (ctx) => (
        <div>
          <span>{ctx.account.projection.title}</span>
          <button type="button" data-testid="card-reauth-btn" onClick={() => ctx.onReauth?.()}>
            重新授权
          </button>
        </div>
      ),
    });

    const backendCall = vi.fn(async (method: string) => {
      if (method === "ai.getOverview") return MOCK_OVERVIEW;
      if (method === "ai.getPlatformSnapshot") return MOCK_SNAP;
      if (method === "ai.startOAuth") {
        return {
          platform: "demo",
          mode: "browser",
          loginId: "reauth-login-1",
          authUrl: "https://auth.demo.test/reauth?acc=acc-1",
          reauthAccountId: "acc-1",
          status: "pending",
          expiresAt: Date.now() + 300_000,
        };
      }
      if (method === "host.writeClipboard") return { ok: true };
      if (method === "host.openExternal") return { ok: true };
      return {};
    });
    const backend = {
      call: backendCall,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    const reauthBtn = await screen.findByTestId("card-reauth-btn");
    fireEvent.click(reauthBtn);

    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith(
        "ai.startOAuth",
        expect.objectContaining({
          platform: "demo",
          mode: "browser",
          reauthAccountId: "acc-1",
          extra: expect.objectContaining({ useBuiltinWindow: false }),
        }),
      );
    });
    // 不自动唤起默认浏览器
    expect(backendCall).not.toHaveBeenCalledWith("host.openExternal", expect.anything());
    expect(await screen.findByText("等待浏览器完成授权...")).toBeTruthy();

    // 在弹窗中直接点「复制授权链接」即可复用该重授权链接
    fireEvent.click(screen.getByTestId("oauth-copy-link-btn"));
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith("host.writeClipboard", {
        text: "https://auth.demo.test/reauth?acc=acc-1",
      });
    });
    expect(backendCall.mock.calls.filter(([m]) => m === "ai.startOAuth")).toHaveLength(1);
    expect(backendCall).not.toHaveBeenCalledWith("host.openExternal", expect.anything());
  });

  it("renders storm backoff banner with reset button, last-event strip, and debug log pathbar", async () => {
    const { AutomationPanel } = await import("../panels/automation/AutomationPanel");
    const stormSnap: PlatformSnapshot = {
      ...MOCK_SNAP,
      platformSettings: {
        autoSwitch: {
          autoSwitchEnabled: true,
          threshold: 15,
          executionMode: "turn_boundary",
          debugLogEnabled: true,
        },
      },
      autoSwitchView: {
        enabled: true,
        state: "storm_cooldown",
        detectionMode: "realtime_watcher",
        executionMode: "turn_boundary",
        selectionStrategy: "fefo",
        cooldownRemainingSec: 600,
        stormActive: true,
        stormLevel: 1,
        stormReason: "10 分钟内已连续自动重启 2 次，触发指数退避熔断",
        debugLogEnabled: true,
        debugLogPath: "C:\\MoteHalo\\logs\\ai-autoswitch-debug.jsonl",
        lastEvent: {
          kind: "verify_failed",
          reason: "切前候选验活未通过",
          detail: "候选账号余量不足，已隔离并顺位下一候选",
          targetTitle: "backup@demo.test",
          atMs: Date.now(),
        },
        candidates: [],
      },
    };
    const backendCall = vi.fn(async (method: string) => {
      if (method === "ai.resetAutoSwitchGuard") {
        return {
          ...stormSnap,
          autoSwitchView: { ...stormSnap.autoSwitchView!, state: "monitoring", stormActive: false, cooldownRemainingSec: 0 },
        };
      }
      if (method === "host.openPath" || method === "host.writeClipboard") return { ok: true };
      return stormSnap;
    });
    const backend = {
      call: backendCall,
      subscribe: vi.fn(() => () => {}),
      onStatusChange: vi.fn(() => () => {}),
      getStatus: () => "connected",
    } as unknown as BackendClient;

    render(
      <AppEnvironmentProvider value={{ backend, traceManager: fakeTraceManager }}>
        <AIRuntimeProvider>
          <AutomationPanel platform="demo" snapshot={stormSnap} />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    expect(screen.getByTestId("guard-storm-banner").textContent).toContain("第 1 档");
    expect(screen.getByTestId("guard-last-event-strip").textContent).toContain("验活跳过");
    expect(screen.getByTestId("guard-debug-log-pathbar").textContent).toContain("ai-autoswitch-debug.jsonl");

    fireEvent.click(screen.getByTestId("guard-open-debug-log-dir-btn"));
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith("host.openPath", { path: "C:\\MoteHalo\\logs" });
    });

    fireEvent.click(screen.getByTestId("guard-copy-debug-log-btn"));
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith("host.writeClipboard", {
        text: "C:\\MoteHalo\\logs\\ai-autoswitch-debug.jsonl",
      });
    });

    fireEvent.click(screen.getByTestId("guard-reset-storm-btn"));
    await waitFor(() => {
      expect(backendCall).toHaveBeenCalledWith("ai.resetAutoSwitchGuard", { platform: "demo" });
    });
  });
});

it("shows the retry countdown and only offers reset after suspension", () => {
  const reset = vi.fn();
  const view = { enabled: true, detectionMode: "adaptive_poll", executionMode: "turn_boundary", selectionStrategy: "fefo", guardDetail: "目标凭据回弹" };
  const panel = render(<AutoSwitchStormBanner view={{ ...view, state: "retry_wait", cooldownRemainingSec: 600 }} resetting={false} onReset={reset} />);
  expect(screen.getByTestId("guard-storm-banner").textContent).toContain("10m");
  expect(screen.queryByTestId("guard-reset-storm-btn")).toBeNull();
  panel.rerender(<AutoSwitchStormBanner view={{ ...view, state: "paused" }} resetting={false} onReset={reset} />);
  expect(screen.getByText("自动切号已暂停")).toBeTruthy();
  expect(screen.getByText("目标凭据回弹")).toBeTruthy();
  fireEvent.click(screen.getByTestId("guard-reset-storm-btn"));
  expect(reset).toHaveBeenCalledTimes(1);
});

it("deduplicates aliased tiers in AccountFilterPopover and sums alias counts", () => {
  render(
    <AccountFilterPopover
      activePlatform="all"
      groups={[]}
      allTags={[]}
      availableTiers={["PRO", "PLUS", "TEAM", "ENTERPRISE"]}
      tierCounts={{ PRO: 2, PLUS: 3, TEAM: 1, ENTERPRISE: 4 }}
      groupFilters={[]}
      tierFilters={[]}
      healthFilters={[]}
      tagFilters={[]}
      onToggleGroup={vi.fn()}
      onToggleTier={vi.fn()}
      onToggleHealth={vi.fn()}
      onToggleTag={vi.fn()}
      onResetFilters={vi.fn()}
      onOpenGroupManager={vi.fn()}
    />,
  );

  fireEvent.click(screen.getByTestId("filter-popover-trigger"));
  const panel = screen.getByTestId("filter-popover-panel");
  expect(panel.className).toContain("w-[min(448px,calc(100vw-24px))]");
  expect(panel.style.maxWidth).toContain("--radix-popover-content-available-width");
  expect(panel.style.maxHeight).toContain("--radix-popover-content-available-height");
  expect(screen.getByTestId("filter-tier-PRO").textContent).toContain("5");
  expect(screen.queryByTestId("filter-tier-PLUS")).toBeNull();
  expect(screen.getByTestId("filter-tier-ENTERPRISE").textContent).toContain("5");
  expect(screen.queryByTestId("filter-tier-TEAM")).toBeNull();
});

it("hides duplicate header create button on empty InstancesPanel, stretches empty card vertically, uses sans placeholder on token textarea, and avoids listing 15 platforms in AIEmptyState", () => {
  const backend = {
    call: vi.fn(async () => ({})),
    subscribe: vi.fn(() => () => {}),
    onStatusChange: vi.fn(() => () => {}),
  } as unknown as BackendClient;
  const traceManager = {
    get: () => "",
    set: vi.fn(),
    subscribe: () => () => {},
  } as unknown as OperationTraceManager;

  const emptySnap: PlatformSnapshot = {
    ...MOCK_SNAP,
    instances: [],
  };
  const { rerender } = render(
    <AppEnvironmentProvider value={{ backend, traceManager }}>
      <AIRuntimeProvider>
        <InstancesPanel platform="demo" snapshot={emptySnap} />
      </AIRuntimeProvider>
    </AppEnvironmentProvider>,
  );
  expect(screen.queryByTestId("instance-create-btn")).toBeNull();
  const emptyCard = screen.getByTestId("instances-empty-state");
  expect(emptyCard.className).toContain("flex-1");
  expect(screen.getByTestId("instance-empty-create-btn")).toBeTruthy();

  rerender(
    <AppEnvironmentProvider value={{ backend, traceManager }}>
      <AIRuntimeProvider>
        <InstancesPanel
          platform="demo"
          snapshot={{
            ...emptySnap,
            instances: [
              {
                id: "inst-1",
                platform: "demo",
                name: "Demo 1",
                profileDir: "C:/demo-1",
                launchMode: "gui",
                running: false,
                createdAt: 1,
              },
            ],
          }}
        />
      </AIRuntimeProvider>
    </AppEnvironmentProvider>,
  );
  expect(screen.getByTestId("instance-create-btn")).toBeTruthy();
  expect(screen.queryByTestId("instances-empty-state")).toBeNull();

  // Token textarea placeholder uses sans-serif font
  render(
    <ImportWizardTokenTab
      open
      platform="demo"
      partitionKey=""
      onChangePartitionKey={vi.fn()}
      onImportTokens={vi.fn(async () => ({ importedCount: 0, updatedCount: 0, groupCount: 0, skippedCount: 0, platforms: [] }))}
      onClose={vi.fn()}
    />,
  );
  expect(screen.getByTestId("token-import-textarea").className).toContain("placeholder:font-sans");

  // AIEmptyState avoids enumerating all registered platforms separated by slashes
  clearAIPlatformPlugins();
  for (const name of ["Alpha", "Beta", "Gamma", "Delta"]) {
    registerAIPlatformPlugin({
      id: name.toLowerCase(),
      displayName: name,
      shortName: name,
      route: `/ai/${name.toLowerCase()}`,
      brandColorLight: "#2563EB",
      brandColorDark: "#60A5FA",
      brandSoftBg: "rgba(37,99,235,0.1)",
      order: 1,
      renderIcon: () => null,
      renderAccountCard: () => null,
    });
  }
  render(
    <AIEmptyState
      singlePlatform="alpha"
      defaultPlatform="alpha"
      hasActiveFilter={false}
      onResetFilters={vi.fn()}
      onOpenImportFile={vi.fn()}
      onOpenImportOAuth={vi.fn()}
      onImportLocal={vi.fn()}
    />,
  );
  const emptyText = screen.getByTestId("aihub-empty").textContent ?? "";
  expect(emptyText).not.toContain("Alpha / Beta / Gamma");
  expect(emptyText).toContain("Alpha");
  expect(emptyText).not.toContain("cockpit-tools");
  const buttons = screen.getByTestId("aihub-empty").querySelectorAll("button");
  expect(buttons[0]?.textContent).toContain("读取本机 Alpha");
  expect((buttons[0] as HTMLElement).style.backgroundColor).toBe("var(--motehalo-accent)");
  expect(buttons[2]?.textContent).toContain("导入备份 (.zip / .json)");
});
