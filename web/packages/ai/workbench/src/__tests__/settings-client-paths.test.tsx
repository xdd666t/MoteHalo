import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import {
  clearAIPlatformPlugins,
  registerAIPlatformPlugin,
  type ClientStatus,
  type GlobalAISettings,
  type PlatformDescriptor,
} from "@motehalo/ai-sdk";
import { AIHubSettingsDialog } from "../dialogs/settings/AIHubSettingsDialog";
import { PlatformToolbar } from "../components/toolbar/PlatformToolbar";

afterEach(() => {
  cleanup();
  clearAIPlatformPlugins();
});

describe("AIHubSettingsDialog multi-variant client path resolution", () => {
  it("shows each variant target detected path independently without leaking CN path into Global", () => {
    clearAIPlatformPlugins();
    registerAIPlatformPlugin({
      id: "alpha",
      displayName: "Alpha",
      shortName: "AL",
      route: "/ai/alpha",
      brandColorLight: "#0EA5E9",
      brandColorDark: "#38BDF8",
      brandSoftBg: "rgba(14,165,233,0.12)",
      order: 1,
      clientPathEntries: [
        { key: "alpha_cn", label: "Alpha CN（国内版）" },
        { key: "alpha", label: "Alpha（国际版）" },
      ],
      renderIcon: () => null,
      renderAccountCard: () => null,
    });

    const desc: PlatformDescriptor = {
      id: "alpha",
      displayName: "Alpha",
      shortName: "AL",
      microCode: "AL",
      brandColorLight: "#0EA5E9",
      brandColorDark: "#38BDF8",
      brandSoftBg: "rgba(14,165,233,0.12)",
      glyphKind: "alpha",
      subtitle: "dual",
      order: 1,
      defaultPinned: true,
      supportsOAuth: true,
      supportsCheckin: false,
      supportsUsage: false,
      supportsMulti: true,
      supportsLive: false,
      supportsWakeup: false,
    };

    const clients: ClientStatus[] = [
      {
        platform: "alpha",
        displayName: "Alpha",
        detected: true,
        running: false,
        clientExePath: "D:\\Custom\\Alpha CN\\Alpha CN.exe",
        clientExeExists: true,
        diskMatched: false,
        targets: [
          {
            id: "alpha_cn",
            label: "Alpha CN",
            detected: true,
            running: false,
            path: "D:\\Custom\\Alpha CN\\Alpha CN.exe",
            synced: false,
          },
          {
            id: "alpha",
            label: "Alpha",
            detected: false,
            running: false,
            path: "",
            synced: false,
          },
        ],
      },
    ];

    const settings: GlobalAISettings = {
      privacyMode: false,
      customClientPaths: {},
      displayCurrency: "CNY",
      pricingMode: "standard",
      refreshStrategy: {
        mode: "local_first",
        activeRefreshMinutes: 0,
        autoRefreshMinutes: 0,
        foregroundRefreshEnabled: false,
        quietHoursEnabled: false,
        quietHoursStart: "23:00",
        quietHoursEnd: "08:00",
        resetDueAutoVerify: false,
        localPollSeconds: 60,
        budgetSourceMode: "auto",
        floorClampPct: 0,
        crossResetVirtualAnchor: false,
        remoteGapAntiPollution: false,
        lowQuotaPreGuardVerify: false,
        localCalcDebugLog: false,
      },
      autoBackup: { enabled: false, intervalHours: 24, retentionDays: 7, maxCount: 5, format: "encrypted" },
      wakeupRiskAccepted: false,
    };

    render(
      <AIHubSettingsDialog
        open
        settings={settings}
        catalog={[desc]}
        clients={clients}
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

    expect(screen.getByPlaceholderText("D:\\Custom\\Alpha CN\\Alpha CN.exe")).toBeTruthy();
    expect(screen.getByPlaceholderText("自动探测 Alpha（国际版）")).toBeTruthy();
  });

  it("places toolbar region filter extension to the left of the filter Config button", () => {
    render(
      <PlatformToolbar
        platform="alpha"
        subTabContext={{
          activeSubTab: "accounts",
          accountsCount: 2,
          instancesCount: 0,
          wakeupCount: 0,
          onChangeSubTab: () => {},
        }}
        searchQuery=""
        onSearchChange={() => {}}
        viewMode="grid"
        onToggleViewMode={() => {}}
        privacyMode={false}
        onTogglePrivacy={() => {}}
        refreshingAll={false}
        onRefreshAll={() => {}}
        onOpenImport={() => {}}
        onImportLocal={() => {}}
        onOpenBackupExport={() => {}}
        onReconcileLocal={() => {}}
        reconciling={false}
        onOpenRecycleBin={() => {}}
        onOpenSwitchHistory={() => {}}
        onOpenSettings={() => {}}
        afterFilterExtra={<div data-testid="region-filter-pill">全部 国内 国际</div>}
        filterConfig={{
          visible: true,
          groups: [],
          allTags: [],
          availableTiers: [],
          healthCounts: { all: 2, healthy: 2, low: 0, exhausted: 0, reauth: 0 },
          tierCounts: {},
          groupCounts: {},
          tagCounts: {},
          groupFilters: [],
          tierFilters: [],
          healthFilters: [],
          tagFilters: [],
          excludeTagFilters: [],
          sortBy: "priority",
          currentFirst: true,
          presets: [],
          activePresetId: "",
          onToggleGroup: () => {},
          onToggleTier: () => {},
          onToggleHealth: () => {},
          onToggleTag: () => {},
          onToggleExcludeTag: () => {},
          onClearGroups: () => {},
          onClearTiers: () => {},
          onClearHealth: () => {},
          onClearTags: () => {},
          onSortChange: () => {},
          onToggleCurrentFirst: () => {},
          onSelectPreset: () => {},
          onSavePreset: () => {},
          onDeletePreset: () => {},
          onResetFilters: () => {},
          onOpenGroupManager: () => {},
          onOpenTagManager: () => {},
        }}
      />,
    );

    const regionPill = screen.getByTestId("region-filter-pill");
    const configBtn = screen.getByRole("button", { name: /配置/ });
    expect(Boolean(regionPill.compareDocumentPosition(configBtn) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);

    const leftGroup = screen.getByTestId("aihub-toolbar-left");
    const rightGroup = screen.getByTestId("aihub-toolbar").children[1] as HTMLElement;
    expect(leftGroup.className).toContain("flex-auto");
    expect(rightGroup.className).not.toContain("sm:w-auto");
    expect(rightGroup.className).not.toContain("justify-between");
    expect(rightGroup.className).toContain("xl:w-auto");
    const secondaryLeft = screen.getByTestId("aihub-toolbar-secondary-left");
    expect(secondaryLeft.contains(configBtn)).toBe(true);
    const actionsGroup = screen.getByTestId("aihub-toolbar-actions");
    expect(actionsGroup.className).toContain("ml-auto");
    const searchBox = screen.getByTestId("ai-search-box");
    expect(searchBox.className).toContain("min-w-[200px]");
  });
});
