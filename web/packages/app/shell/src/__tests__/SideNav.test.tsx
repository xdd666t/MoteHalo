import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { MainRouteIds, registerFeatureManifests, unregisterFeatureManifests } from "@motehalo/core-navigation";
import { ShellTestTags, SideNavItemStatus, type MoteHaloSideNavItem } from "../ShellContracts";
import { SideNav } from "../sidebar/SideNav";
import { SidebarResizeHandle } from "../sidebar/SidebarResizeHandle";
import { ToolboxPage } from "../ToolboxPage";

afterEach(() => {
  cleanup();
});

const MAIN_ITEMS: readonly MoteHaloSideNavItem[] = [
  {
    routeId: "ai-overview",
    label: "AI 总览",
    fullLabel: "AI 账号与额度总览",
    status: SideNavItemStatus.Pinned,
    removable: true,
    showDragHandle: true,
  },
];

const SYSTOOLS_ITEM: MoteHaloSideNavItem = {
  routeId: "systools",
  label: "系统工具",
  fullLabel: "系统工具",
  status: SideNavItemStatus.Pinned,
  removable: true,
  showDragHandle: true,
};

const FREEBIES_ITEM: MoteHaloSideNavItem = {
  routeId: "freebies",
  label: "羊毛雷达",
  fullLabel: "羊毛雷达",
  status: SideNavItemStatus.Pinned,
  removable: true,
  showDragHandle: true,
};

describe("SideNav divider and fixed bottom utility section", () => {
  it("renders horizontal divider above [systools, freebies, toolbox] with independent bottom sorting and fixed toolbox", () => {
    const onMoveItem = vi.fn();
    const onMoveBottomItem = vi.fn();
    const { rerender } = render(
      <SideNav
        items={MAIN_ITEMS}
        bottomItems={[SYSTOOLS_ITEM, FREEBIES_ITEM]}
        selectedRouteId="ai-overview"
        compactSidebar={false}
        onSelect={vi.fn()}
        onMoveItem={onMoveItem}
        onMoveBottomItem={onMoveBottomItem}
      />,
    );

    const divider = screen.getByTestId(ShellTestTags.bottomDivider);
    const bottomGroup = screen.getByTestId(ShellTestTags.bottomGroup);
    const mainBtn = screen.getByTestId(ShellTestTags.item("ai-overview"));
    const systoolsBtn = within(bottomGroup).getByTestId(ShellTestTags.item("systools"));
    const freebiesBtn = within(bottomGroup).getByTestId(ShellTestTags.item("freebies"));
    const toolboxBtn = within(bottomGroup).getByTestId(ShellTestTags.item("toolbox"));

    expect(Boolean(mainBtn.compareDocumentPosition(divider) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    expect(Boolean(divider.compareDocumentPosition(bottomGroup) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    expect(Boolean(systoolsBtn.compareDocumentPosition(freebiesBtn) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    expect(Boolean(freebiesBtn.compareDocumentPosition(toolboxBtn) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    const systoolsHandle = within(bottomGroup).getByTestId(ShellTestTags.dragHandle("systools"));
    const freebiesHandle = within(bottomGroup).getByTestId(ShellTestTags.dragHandle("freebies"));
    expect(systoolsBtn.contains(systoolsHandle)).toBe(false);
    expect(freebiesBtn.contains(freebiesHandle)).toBe(false);
    expect(systoolsHandle.style.cursor).toBe("pointer");
    expect(freebiesHandle.style.cursor).toBe("pointer");
    expect(systoolsHandle.className).toContain("opacity-0");
    expect(systoolsHandle.className).toContain("group-hover/navitem:opacity-85");
    expect(within(bottomGroup).queryByTestId(ShellTestTags.dragHandle("toolbox"))).toBeNull();
    expect(mainBtn.getAttribute("title")).toBe("AI 账号与额度总览");
    expect(systoolsBtn.getAttribute("title")).toBe("系统工具");

    // 底部工具项仅在组内排序，不触发上方主列表排序，且百宝箱始终固定在底部
    fireEvent.dragStart(freebiesBtn);
    fireEvent.dragOver(systoolsBtn);
    fireEvent.drop(systoolsBtn);
    expect(onMoveBottomItem).toHaveBeenCalledWith(1, 0);
    expect(onMoveItem).not.toHaveBeenCalled();

    fireEvent.contextMenu(systoolsBtn);
    expect(within(bottomGroup).queryByTestId("side-nav-quick-remove-systools")).toBeNull();

    // 在百宝箱工作台移除底部工具项后保留分割线且百宝箱仍处于底部区域
    rerender(
      <SideNav
        items={MAIN_ITEMS}
        bottomItems={[]}
        selectedRouteId="ai-overview"
        compactSidebar={false}
        onSelect={vi.fn()}
        onMoveItem={onMoveItem}
        onMoveBottomItem={onMoveBottomItem}
      />,
    );
    expect(screen.getByTestId(ShellTestTags.bottomDivider)).toBeTruthy();
    expect(within(screen.getByTestId(ShellTestTags.bottomGroup)).queryByTestId(ShellTestTags.item("systools"))).toBeNull();
    expect(within(screen.getByTestId(ShellTestTags.bottomGroup)).getByTestId(ShellTestTags.item("toolbox"))).toBeTruthy();
  });

  it("renders ToolboxPage cards without nested interactive button/role=button elements", () => {
    registerFeatureManifests([
      {
        id: "toolbox-test-route",
        order: 99,
        route: {
          id: "toolbox-test-route",
          label: "测试工具",
          shortLabel: "测试",
          description: "用于验证无嵌套交互结构",
          phaseStatus: "live",
          keywords: ["test"],
          pinEligible: true,
          fixedSelectable: false,
          visibleInToolbox: true,
        },
        icon: () => null,
        renderPage: () => null,
      },
    ]);
    try {
      const onOpenRoute = vi.fn();
      const onTogglePin = vi.fn();
      render(
        <ToolboxPage
          pinnedRouteIds={[]}
          searchQuery=""
          onSearchQueryChange={vi.fn()}
          onTogglePin={onTogglePin}
          onOpenRoute={onOpenRoute}
        />,
      );
      const grid = screen.getByTestId("toolbox-grid");
      const nested = grid.querySelectorAll("button button, [role='button'] button, button [role='button']");
      expect(nested).toHaveLength(0);
      const firstCard = screen.getByTestId(ShellTestTags.toolboxCard("toolbox-test-route"));
      const firstPin = screen.getByTestId(ShellTestTags.toolboxPinAction("toolbox-test-route"));
      expect(firstCard.contains(firstPin)).toBe(false);
      fireEvent.click(firstCard);
      expect(onOpenRoute).toHaveBeenCalledWith("toolbox-test-route");
      fireEvent.click(firstPin);
      expect(onTogglePin).toHaveBeenCalledWith("toolbox-test-route");
    } finally {
      unregisterFeatureManifests(["toolbox-test-route"]);
    }
  });

  it("insets the active sidebar indicator inside the highlighted card for both expanded and rail modes", () => {
    const { rerender } = render(
      <SideNav
        items={[
          { routeId: MainRouteIds.settings, label: "设置", fullLabel: "设置", status: SideNavItemStatus.Pinned, removable: true, showDragHandle: true },
        ]}
        selectedRouteId={MainRouteIds.settings}
        compactSidebar={false}
        iconOnly={false}
        onSelect={vi.fn()}
        onMoveItem={vi.fn()}
      />,
    );
    const expandedIndicator = screen.getByTestId(`sidebar-active-indicator-${MainRouteIds.settings}`);
    expect(expandedIndicator.style.left).toBe("3px");

    rerender(
      <SideNav
        items={[
          { routeId: MainRouteIds.settings, label: "设置", fullLabel: "设置", status: SideNavItemStatus.Pinned, removable: true, showDragHandle: true },
        ]}
        selectedRouteId={MainRouteIds.settings}
        compactSidebar
        iconOnly
        onSelect={vi.fn()}
        onMoveItem={vi.fn()}
      />,
    );
    const railIndicator = screen.getByTestId(`sidebar-active-indicator-${MainRouteIds.settings}`);
    expect(railIndicator.style.left).toBe("3px");
  });

  it("shows a high-contrast accent indicator bar when SidebarResizeHandle receives keyboard focus", () => {
    render(
      <SidebarResizeHandle
        currentWidth={240}
        minWidth={180}
        maxWidth={360}
        onPreviewWidth={vi.fn()}
        onCommitWidth={vi.fn()}
        onResetWidth={vi.fn()}
      />,
    );
    const handle = screen.getByTestId(ShellTestTags.sidebarResizeHandle);
    const indicator = screen.getByTestId("motehalo-sidebar-resize-indicator");
    expect(handle.className).toContain("group/resize");
    expect(indicator.className).toContain("group-focus-visible/resize:!bg-[var(--motehalo-accent)]");
    expect(indicator.style.backgroundColor).toBe("transparent");

    fireEvent.focus(handle);
    expect(handle.getAttribute("data-focused")).toBe("true");
    expect(indicator.style.backgroundColor).toBe("var(--motehalo-accent)");
    expect(indicator.style.width).toBe("3px");

    fireEvent.blur(handle);
    expect(handle.getAttribute("data-focused")).toBeNull();
    expect(indicator.style.backgroundColor).toBe("transparent");
  });
});
