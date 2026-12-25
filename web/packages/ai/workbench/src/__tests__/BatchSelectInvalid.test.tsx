import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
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
  AIRuntimeProvider,
  BatchActionBar,
  CompactAccountGrid,
  CompactAccountTable,
  SortableCardShell,
  StandardPlatformWorkbench,
  ToolbarSearchInput,
} from "../index";
import { isInvalidAccount } from "../workbenchHelpers";

afterEach(() => {
  cleanup();
  clearAIPlatformPlugins();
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

function makeAccount(
  id: string,
  overrides?: Partial<PublicAccountEnvelope> & {
    readonly health?: "healthy" | "abnormal";
    readonly statusWarning?: string;
    readonly searchExtra?: string;
  },
): PublicAccountEnvelope {
  const identity = overrides?.identity ?? `${id}@demo.test`;
  const health = overrides?.health ?? "healthy";
  const statusWarning = overrides?.statusWarning;
  const tags = overrides?.tags ?? [];
  return {
    id,
    platform: "demo",
    identity,
    displayName: overrides?.displayName ?? id,
    priority: overrides?.priority ?? 0,
    status: overrides?.status ?? "active",
    requiresReauth: overrides?.requiresReauth ?? false,
    reauthReason: overrides?.reauthReason,
    quotaError: overrides?.quotaError,
    hasCredentials: true,
    tags,
    projection: {
      id,
      platform: "demo",
      title: identity,
      planLabel: "PRO",
      tierKey: "PRO",
      health,
      score: health === "abnormal" ? -100 : 80,
      primaryMetric: "80%",
      statusWarning,
      tags,
      searchHaystack: `${identity} ${tags.join(" ")} ${overrides?.searchExtra ?? ""}`.toLowerCase(),
      canRefresh: true,
      canSwitch: health !== "abnormal",
      canCheckin: false,
      eligibleForAuto: health !== "abnormal",
    },
    createdAt: 1,
    lastUsedAt: 1,
    lastRefreshedAt: 1,
  };
}

describe("isInvalidAccount", () => {
  it("classifies healthy vs errored/invalid accounts accurately", () => {
    expect(isInvalidAccount(makeAccount("ok"))).toBe(false);
    expect(isInvalidAccount(makeAccount("ws", { quotaError: "   ", statusWarning: " \t " }))).toBe(false);
    expect(isInvalidAccount(makeAccount("abn", { health: "abnormal" }))).toBe(true);
    expect(isInvalidAccount(makeAccount("reauth", { requiresReauth: true }))).toBe(true);
    expect(isInvalidAccount(makeAccount("dis", { status: "disabled" }))).toBe(true);
    expect(isInvalidAccount(makeAccount("ban", { status: "banned" }))).toBe(true);
    expect(isInvalidAccount(makeAccount("qerr", { quotaError: "HTTP 401 unauthorized" }))).toBe(true);
    expect(isInvalidAccount(makeAccount("warn", { statusWarning: "设备数超限" }))).toBe(true);
  });
});

describe("BatchActionBar select invalid button", () => {
  const baseProps = {
    selectedCount: 1,
    totalVisibleCount: 4,
    singlePlatform: "demo",
    groups: [],
    busy: false,
    onSelectAllVisible: vi.fn(),
    onClearSelection: vi.fn(),
    onBatchRefresh: vi.fn(),
    onBatchUpdateTags: vi.fn(),
    onBatchAssignGroup: vi.fn(),
    onBatchExport: vi.fn(),
    onBatchDelete: vi.fn(),
  };

  it("renders 选中失效 directly before 批量刷新 and fires callback when invalid accounts exist", () => {
    const onSelectInvalidVisible = vi.fn();
    render(
      <BatchActionBar
        {...baseProps}
        invalidVisibleCount={2}
        onSelectInvalidVisible={onSelectInvalidVisible}
      />,
    );
    const selectInvalidBtn = screen.getByTestId("batch-select-invalid") as HTMLButtonElement;
    const refreshBtn = screen.getByRole("button", { name: "批量刷新" });
    expect(selectInvalidBtn.textContent).toContain("选中失效 (2)");
    expect(selectInvalidBtn.disabled).toBe(false);
    expect(selectInvalidBtn.nextElementSibling).toBe(refreshBtn);

    fireEvent.click(selectInvalidBtn);
    expect(onSelectInvalidVisible).toHaveBeenCalledTimes(1);
  });

  it("disables 选中失效 when invalidVisibleCount is 0", () => {
    render(
      <BatchActionBar
        {...baseProps}
        invalidVisibleCount={0}
        onSelectInvalidVisible={vi.fn()}
      />,
    );
    const selectInvalidBtn = screen.getByTestId("batch-select-invalid") as HTMLButtonElement;
    expect(selectInvalidBtn.textContent).toBe("选中失效");
    expect(selectInvalidBtn.disabled).toBe(true);
  });

  it("closes tag sub-panel on first Escape and clears selection on second Escape unless input is focused", () => {
    const onClearSelection = vi.fn();
    render(
      <div>
        <input data-testid="external-focus-input" />
        <BatchActionBar
          {...baseProps}
          onClearSelection={onClearSelection}
          groups={[{ id: "g1", platform: "demo", name: "超长分组名称示例用于校验限宽省略", order: 1, createdAt: 1 }]}
        />
      </div>,
    );

    expect(screen.getByTestId("batch-assign-group-select")).toBeTruthy();

    // 打开批量标签子面板后，首次 Esc 优先收起子面板而非直接清空多选
    fireEvent.click(screen.getByRole("button", { name: "批量标签" }));
    expect(screen.getByTestId("batch-tag-panel")).toBeTruthy();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByTestId("batch-tag-panel")).toBeNull();
    expect(onClearSelection).not.toHaveBeenCalled();

    // 聚焦输入框时不抢占 Esc
    const extInput = screen.getByTestId("external-focus-input");
    extInput.focus();
    fireEvent.keyDown(extInput, { key: "Escape" });
    expect(onClearSelection).not.toHaveBeenCalled();

    // 失焦后再按 Esc 清空多选态
    extInput.blur();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClearSelection).toHaveBeenCalledTimes(1);
  });

  it("blurs empty ToolbarSearchInput on first Escape without clearing selection, clears on second Escape", () => {
    const onClearSelection = vi.fn();
    render(
      <div>
        <ToolbarSearchInput value="" onChange={vi.fn()} />
        <BatchActionBar {...baseProps} onClearSelection={onClearSelection} />
      </div>,
    );
    const searchInput = screen.getByTestId("ai-search-input");
    searchInput.focus();
    expect(document.activeElement).toBe(searchInput);

    // 首次 Esc 仅失焦空搜索框，严禁冒泡触发批量多选清空
    fireEvent.keyDown(searchInput, { key: "Escape" });
    expect(document.activeElement).not.toBe(searchInput);
    expect(onClearSelection).not.toHaveBeenCalled();

    // 再次 Esc（此时焦点已离开输入框）才清空批量多选
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClearSelection).toHaveBeenCalledTimes(1);
  });
});

describe("StandardPlatformWorkbench batch select invalid visible accounts", () => {
  it("selects only invalid/errored accounts within the current active filter", async () => {
    const accounts: PublicAccountEnvelope[] = [
      makeAccount("healthy-a", { tags: ["team-a"], searchExtra: "group-alpha" }),
      makeAccount("quota-err-a", {
        tags: ["team-a"],
        searchExtra: "group-alpha",
        quotaError: "HTTP 401 token expired",
        statusWarning: "HTTP 401 token expired",
      }),
      makeAccount("reauth-a", {
        tags: ["team-a"],
        searchExtra: "group-alpha",
        requiresReauth: true,
        health: "abnormal",
        statusWarning: "授权失效，请重新登录",
      }),
      makeAccount("healthy-b", { tags: ["team-b"], searchExtra: "group-beta" }),
      makeAccount("quota-err-b", {
        tags: ["team-b"],
        searchExtra: "group-beta",
        health: "abnormal",
        quotaError: "account suspended",
        statusWarning: "account suspended",
      }),
    ];

    const snap: PlatformSnapshot = {
      platform: "demo",
      revision: 1,
      descriptor: MOCK_DESC,
      activeAccountId: "healthy-a",
      accounts,
      summary: { platform: "demo", total: 5, healthy: 3, abnormal: 2 },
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
      globalSettings: DefaultGlobalAISettings,
      proxyProfiles: [],
      fingerprintProfiles: [],
      accountProxies: {},
      accountFingerprints: {},
      updatedAtMs: 1700000000000,
    };

    const overview: OverviewSnapshot = {
      revision: 1,
      catalog: [MOCK_DESC],
      globalSettings: DefaultGlobalAISettings,
      platforms: [],
      totalAccounts: 5,
      healthyAccounts: 3,
      abnormalAccounts: 2,
      recycledCount: 0,
      detectedClients: 1,
      updatedAtMs: 1700000000000,
    };

    const traceBag: Record<string, string> = {};
    const traceManager = {
      get: (k: string) => traceBag[k] ?? "",
      set: (k: string, v: string) => {
        traceBag[k] = v;
      },
      subscribe: () => () => {},
    } as unknown as OperationTraceManager;

    const backend = {
      call: vi.fn(async (method: string) => {
        if (method === "ai.getOverview") return overview;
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

    render(
      <AppEnvironmentProvider value={{ backend, traceManager }}>
        <AIRuntimeProvider>
          <StandardPlatformWorkbench platform="demo" />
        </AIRuntimeProvider>
      </AppEnvironmentProvider>,
    );

    const healthyCardA = await screen.findByTestId("demo-card-healthy-a");
    // 先选中一个健康账号进入批量模式
    fireEvent.click(screen.getByTestId("demo-more-healthy-a"));
    fireEvent.click(screen.getByTestId("demo-select-healthy-a"));
    expect(screen.getByTestId("aihub-batch-bar").textContent).toContain("已选 1 项");
    expect(healthyCardA.getAttribute("data-selected")).toBe("true");

    // 全部视图下共有 3 个失效/报错账号
    const selectInvalidBtn = screen.getByTestId("batch-select-invalid") as HTMLButtonElement;
    expect(selectInvalidBtn.textContent).toContain("选中失效 (3)");
    fireEvent.click(selectInvalidBtn);

    expect(screen.getByTestId("aihub-batch-bar").textContent).toContain("已选 3 项");
    expect(screen.getByTestId("demo-card-healthy-a").getAttribute("data-selected")).toBeNull();
    expect(screen.getByTestId("demo-card-healthy-b").getAttribute("data-selected")).toBeNull();
    expect(screen.getByTestId("demo-card-quota-err-a").getAttribute("data-selected")).toBe("true");
    expect(screen.getByTestId("demo-card-reauth-a").getAttribute("data-selected")).toBe("true");
    expect(screen.getByTestId("demo-card-quota-err-b").getAttribute("data-selected")).toBe("true");

    // 输入筛选词 group-alpha，仅保留 A 组（2 个失效账号），隐藏 B 组的 quota-err-b
    fireEvent.change(screen.getByTestId("ai-search-input"), { target: { value: "group-alpha" } });
    await waitFor(() => expect(screen.queryByTestId("demo-card-quota-err-b")).toBeNull());
    expect(screen.getByTestId("batch-select-invalid").textContent).toContain("选中失效 (2)");

    // 点击「选中失效 (2)」后，仅选中当前筛选下的 2 个失效账号，不再包含被隐藏的 quota-err-b
    fireEvent.click(screen.getByTestId("batch-select-invalid"));
    expect(screen.getByTestId("aihub-batch-bar").textContent).toContain("已选 2 项");
    expect(screen.getByTestId("demo-card-healthy-a").getAttribute("data-selected")).toBeNull();
    expect(screen.getByTestId("demo-card-quota-err-a").getAttribute("data-selected")).toBe("true");
    expect(screen.getByTestId("demo-card-reauth-a").getAttribute("data-selected")).toBe("true");

    // 切换到仅含健康账号的筛选时，按钮自动禁用
    fireEvent.change(screen.getByTestId("ai-search-input"), { target: { value: "healthy" } });
    await waitFor(() => expect(screen.queryByTestId("demo-card-quota-err-a")).toBeNull());
    const disabledBtn = screen.getByTestId("batch-select-invalid") as HTMLButtonElement;
    expect(disabledBtn.textContent).toBe("选中失效");
    expect(disabledBtn.disabled).toBe(true);
  });
});

describe("CompactAccountTable layout and active action semantics", () => {
  it("uses table-fixed with sticky opaque actions column, nowrap quota segments, and 重写 label on active row", () => {
    render(
      <CompactAccountTable
        singlePlatform={null}
        hideSelection
        selectedKeys={new Set()}
        busyRefreshKey={null}
        busySwitchKey={null}
        busyCheckinId={null}
        onToggleSelect={vi.fn()}
        onToggleSelectAll={vi.fn()}
        onCopyIdentity={vi.fn()}
        onOpenDetail={vi.fn()}
        onSwitch={vi.fn()}
        onRefresh={vi.fn()}
        onDelete={vi.fn()}
        rows={[
          {
            platform: "demo",
            id: "a1",
            title: "very-long-account-address-for-overflow-check@example.com",
            rawIdentity: "very-long-account-address-for-overflow-check@example.com",
            planLabel: "PRO",
            isActive: true,
            groupName: "超长分组名称示例",
            quotaSummary: "5h 92% · 7d 68%",
            resetHint: "5h 92% · 7d 68%",
            quotaPercent: 92,
            chips: [],
            canRefresh: true,
            canSwitch: true,
            canCheckin: false,
          },
          {
            platform: "demo",
            id: "a2",
            title: "backup@example.com",
            rawIdentity: "backup@example.com",
            planLabel: "FREE",
            isActive: false,
            quotaSummary: "40%",
            quotaPercent: 40,
            chips: [],
            canRefresh: true,
            canSwitch: true,
            canCheckin: false,
          },
        ]}
      />,
    );

    const wrap = screen.getByTestId("aihub-compact-table");
    const table = wrap.querySelector("table")!;
    expect(table.className).toContain("table-fixed");

    const actionHeader = table.querySelector("thead th:last-child") as HTMLElement;
    expect(actionHeader.className).toContain("w-[136px]");
    expect(actionHeader.className).toContain("xl:w-[236px]");

    const rows = table.querySelectorAll("tbody tr");
    const activeActionCell = rows[0]!.querySelector("td:last-child") as HTMLElement;
    expect(activeActionCell.className).toContain("sticky");
    expect(activeActionCell.className).toContain("right-0");
    expect(activeActionCell.style.backgroundColor).toBe("var(--motehalo-surface)");
    const refreshIconBtn = activeActionCell.querySelector('button[aria-label="刷新配额"]');
    expect(refreshIconBtn).toBeTruthy();
    expect(refreshIconBtn!.className).toContain("hidden");
    expect(refreshIconBtn!.className).toContain("xl:inline-flex");

    const activeSwitchBtn = rows[0]!.querySelector("button.motehalo-card-switch-main")!;
    const backupSwitchBtn = rows[1]!.querySelector("button.motehalo-card-switch-main")!;
    expect(activeSwitchBtn.textContent).toContain("重写");
    expect(backupSwitchBtn.textContent).toContain("切号");

    const planHeader = table.querySelector("thead th:nth-child(2)") as HTMLElement;
    expect(planHeader.className).toContain("min-w-[112px]");
    expect(planHeader.className).toContain("w-[30%]");
    const planMeta = rows[0]!.querySelector('[data-testid="table-row-plan-meta"]') as HTMLElement;
    expect(planMeta).toBeTruthy();
    expect(planMeta.parentElement?.className).toContain("flex-col");

    const nowrapSpans = Array.from(rows[0]!.querySelectorAll("span.whitespace-nowrap")).map((el) => el.textContent);
    expect(nowrapSpans).toContain("5h 92%");
    expect(nowrapSpans).toContain("7d 68%");
    // 重复的 resetHint 不应再次渲染
    expect(rows[0]!.textContent?.match(/5h 92% · 7d 68%/g)?.length ?? 0).toBeLessThanOrEqual(1);
  });

  it("reserves drag spacer in header checkbox cell when sortable and respects warningTone in grid and table", () => {
    render(
      <>
        <CompactAccountGrid
          singlePlatform="demo"
          canDragSort
          onReorder={vi.fn()}
          selectedKeys={new Set()}
          busyRefreshKey={null}
          busySwitchKey={null}
          busyCheckinId={null}
          onToggleSelect={vi.fn()}
          onCopyIdentity={vi.fn()}
          onOpenDetail={vi.fn()}
          onSwitch={vi.fn()}
          onOpenLaunchOptions={vi.fn()}
          onRefresh={vi.fn()}
          items={[
            {
              platform: "demo",
              id: "w1",
              title: "rate@example.com",
              rawIdentity: "rate@example.com",
              planLabel: "PRO",
              isActive: false,
              chips: [],
              warning: "HTTP 429 cooldown",
              warningTone: "warning",
              canRefresh: true,
            },
            {
              platform: "demo",
              id: "d1",
              title: "mdm@example.com",
              rawIdentity: "mdm@example.com",
              planLabel: "ENTERPRISE",
              isActive: false,
              chips: [],
              warning: "MDM restricted",
              warningTone: "danger",
              canRefresh: true,
            },
          ]}
        />
        <CompactAccountTable
          singlePlatform="demo"
          canDragSort
          onReorder={vi.fn()}
          selectedKeys={new Set()}
          busyRefreshKey={null}
          busySwitchKey={null}
          busyCheckinId={null}
          onToggleSelect={vi.fn()}
          onToggleSelectAll={vi.fn()}
          onCopyIdentity={vi.fn()}
          onOpenDetail={vi.fn()}
          onSwitch={vi.fn()}
          onRefresh={vi.fn()}
          onDelete={vi.fn()}
          rows={[
            {
              platform: "demo",
              id: "w1",
              title: "rate@example.com",
              rawIdentity: "rate@example.com",
              planLabel: "PRO",
              isActive: false,
              statusWarn: "HTTP 429 cooldown",
              warningTone: "warning",
              canRefresh: true,
            },
            {
              platform: "demo",
              id: "d1",
              title: "mdm@example.com",
              rawIdentity: "mdm@example.com",
              planLabel: "ENTERPRISE",
              isActive: false,
              statusWarn: "MDM restricted",
              warningTone: "danger",
              canRefresh: false,
            },
          ]}
        />
      </>,
    );

    const headerSpacer = screen.getByTestId("table-header-drag-spacer");
    expect(headerSpacer.className).toContain("w-[13px]");
    expect(headerSpacer.closest("th")?.className).toContain("px-3");
    expect(screen.getByTestId("compact-warning-demo-w1").style.color).toBe("var(--motehalo-warning-text)");
    expect(screen.getByTestId("compact-warning-demo-d1").style.color).toBe("var(--motehalo-danger-text)");
    expect(screen.getByTestId("table-warning-demo-w1").style.color).toBe("var(--motehalo-warning-text)");
    expect(screen.getByTestId("table-warning-demo-d1").style.color).toBe("var(--motehalo-danger-text)");

    const refreshSpacer = screen.getByTestId("table-action-refresh-spacer");
    expect(refreshSpacer.getAttribute("aria-hidden")).toBe("true");
    expect(refreshSpacer.className).toContain("h-7");
    expect(refreshSpacer.className).toContain("w-7");
    expect(refreshSpacer.className).toContain("xl:inline-block");
    expect(refreshSpacer.closest("tr")?.textContent).toContain("mdm@example.com");
  });
});
