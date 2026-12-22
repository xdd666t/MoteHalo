import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { ShellTestTags, SideNavItemStatus, type MoteHaloSideNavItem } from "../ShellContracts";
import { SideNav } from "../sidebar/SideNav";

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
    expect(within(systoolsBtn).getByTestId(ShellTestTags.dragHandle("systools")).style.cursor).toBe("pointer");
    expect(within(freebiesBtn).getByTestId(ShellTestTags.dragHandle("freebies")).style.cursor).toBe("pointer");
    expect(within(toolboxBtn).queryByTestId(ShellTestTags.dragHandle("toolbox"))).toBeNull();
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
});
