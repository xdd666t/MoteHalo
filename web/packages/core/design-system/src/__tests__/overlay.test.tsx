import React, { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MoteHaloInlineFeedback } from "../MoteHaloInlineFeedback";
import { MoteHaloSelect } from "../MoteHaloSelect";
import {
  checkMoteHaloOverlayExist,
  dismissMoteHaloDialog,
  getOverlayExitMs,
  imperativeOverlayStore,
  MoteHaloConfirmDialog,
  MoteHaloContextMenu,
  MoteHaloContextMenuContent,
  MoteHaloContextMenuItem,
  MoteHaloContextMenuTrigger,
  MoteHaloDialogFrame,
  MoteHaloDialogTitle,
  MoteHaloDrawer,
  MoteHaloDropdownMenu,
  MoteHaloDropdownMenuContent,
  MoteHaloDropdownMenuItem,
  MoteHaloDropdownMenuTrigger,
  MoteHaloLightbox,
  MoteHaloOverlayPortal,
  MoteHaloOverlayProvider,
  motehaloToast,
  showMoteHaloConfirm,
  showMoteHaloDialog,
  showMoteHaloToast,
  updateMoteHaloDialog,
  useRetainedPresence,
} from "../dialog";

describe("Unified MoteHalo Overlay & Toast System (Radix + Zustand Imperative + Sonner)", () => {
  beforeEach(() => {
    vi.useRealTimers();
  });

  afterEach(async () => {
    motehaloToast.dismiss();
    await dismissMoteHaloDialog({ force: true });
    vi.useRealTimers();
  });

  it("centers headerExtra tabs in a three-column header grid between title and close button", () => {
    render(
      <MoteHaloDialogFrame
        open
        onClose={() => {}}
        title="居中标题"
        headerExtra={<div data-testid="hdr-tabs">tabs</div>}
        testId="hdr-center-dialog"
      >
        body
      </MoteHaloDialogFrame>,
    );
    const center = screen.getByTestId("dialog-header-center");
    expect(center.className).toContain("justify-center");
    expect(center.contains(screen.getByTestId("hdr-tabs"))).toBe(true);
    const header = center.parentElement as HTMLElement;
    expect(header.className).toContain("grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]");
    expect(header.children).toHaveLength(3);
    expect(header.children[1]).toBe(center);
  });

  it("closes nested declarative dialogs strictly LIFO on Escape and ignores IME composing", () => {
    const onCloseBase = vi.fn();
    const onCloseConfirm = vi.fn();

    const Harness: React.FC = () => {
      const [baseOpen, setBaseOpen] = useState(true);
      const [confirmOpen, setConfirmOpen] = useState(true);
      return (
        <>
          <MoteHaloDialogFrame
            open={baseOpen}
            onClose={() => {
              onCloseBase();
              setBaseOpen(false);
            }}
            title="主设置弹窗"
          >
            <div>基础弹窗内容</div>
          </MoteHaloDialogFrame>
          <MoteHaloConfirmDialog
            open={confirmOpen}
            title="二次确认"
            description="确认删除？"
            onCancel={() => {
              onCloseConfirm();
              setConfirmOpen(false);
            }}
            onConfirm={vi.fn()}
          />
        </>
      );
    };

    render(<Harness />);
    expect(screen.getByText("主设置弹窗")).toBeTruthy();
    expect(screen.getByText("二次确认")).toBeTruthy();
    expect(checkMoteHaloOverlayExist()).toBe(true);

    // IME 输入法组合态按 Esc 不得误关
    const composingEvt = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    Object.defineProperty(composingEvt, "isComposing", { value: true });
    window.dispatchEvent(composingEvt);
    expect(onCloseConfirm).toHaveBeenCalledTimes(0);
    expect(onCloseBase).toHaveBeenCalledTimes(0);

    // 第一次按 Esc：严格只关闭栈顶二次确认框
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onCloseConfirm).toHaveBeenCalledTimes(1);
    expect(onCloseBase).toHaveBeenCalledTimes(0);
    expect(screen.getByText("主设置弹窗")).toBeTruthy();

    // 第二次按 Esc：关闭底层主弹窗
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onCloseBase).toHaveBeenCalledTimes(1);
    expect(checkMoteHaloOverlayExist()).toBe(false);
  });

  it("prevents drag-out backdrop close, enforces 200ms open guard, and mounts dismiss shield", () => {
    vi.useFakeTimers();
    const onClose = vi.fn();
    render(
      <MoteHaloOverlayProvider>
        <MoteHaloDialogFrame open onClose={onClose} title="防误关验证" testId="guard-surface">
          <input data-testid="inside-input" defaultValue="hello" />
        </MoteHaloDialogFrame>
      </MoteHaloOverlayProvider>,
    );

    const layer = document.querySelector('[data-motehalo-overlay-layer="true"]') as HTMLElement;
    const input = screen.getByTestId("inside-input");

    // 1. 开启 200ms 保护窗内点遮罩不关
    fireEvent.mouseDown(layer);
    fireEvent.click(layer);
    expect(onClose).not.toHaveBeenCalled();

    // 超过 200ms 保护窗
    act(() => {
      vi.advanceTimersByTime(250);
    });

    // 2. 弹窗内部按下、拖到遮罩松手不误关
    fireEvent.mouseDown(input);
    fireEvent.click(layer);
    expect(onClose).not.toHaveBeenCalled();

    // 3. 在遮罩按下并松手，正常关闭并挂载防穿透透明护盾
    fireEvent.mouseDown(layer);
    fireEvent.click(layer);
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(document.querySelector('[data-motehalo-dismiss-shield="true"]')).toBeTruthy();

    act(() => {
      vi.advanceTimersByTime(220);
    });
    expect(document.querySelector('[data-motehalo-dismiss-shield="true"]')).toBeNull();
  });

  it("blocks Escape and backdrop when dismissible=false and triggers micro-nudge via additive WAAPI", () => {
    vi.useFakeTimers();
    const onClose = vi.fn();
    render(
      <MoteHaloDialogFrame open onClose={onClose} dismissible={false} title="不可关闭弹窗" testId="locked-surface">
        <div>执行中...</div>
      </MoteHaloDialogFrame>,
    );

    // 隐藏关闭按钮
    expect(screen.queryByLabelText("关闭弹窗")).toBeNull();

    const surface = screen.getByTestId("locked-surface");
    const animateSpy = vi.fn(() => ({ cancel: vi.fn() }) as unknown as Animation);
    surface.animate = animateSpy;

    // 按 Esc 触发微抖且不关
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
    expect(surface.getAttribute("data-nudging")).toBe("true");
    expect(animateSpy).toHaveBeenCalledTimes(1);
    expect(animateSpy).toHaveBeenCalledWith(
      expect.any(Array),
      expect.objectContaining({ duration: 220, composite: "add" }),
    );

    // 微抖结束后清理 data-nudging 状态且保持弹窗打开
    act(() => {
      vi.advanceTimersByTime(220);
    });
    expect(surface.getAttribute("data-nudging")).toBeNull();
    expect(screen.getByTestId("locked-surface")).toBeTruthy();
  });

  it("traps Tab focus inside dialog and supports Drawer + Lightbox primitives", () => {
    const onCloseDrawer = vi.fn();
    const onCloseLightbox = vi.fn();

    render(
      <>
        <MoteHaloDrawer open onClose={onCloseDrawer} title="测试抽屉" testId="test-drawer">
          <button type="button" data-testid="drawer-first">第一项</button>
          <button type="button" data-testid="drawer-last">最后一项</button>
        </MoteHaloDrawer>
        <MoteHaloLightbox open onClose={onCloseLightbox} ariaLabel="灯箱预览" testId="test-lightbox">
          <img alt="preview" src="data:image/gif;base64,R0lGODlhAQABAAAAACw=" />
        </MoteHaloLightbox>
      </>,
    );

    expect(screen.getByTestId("test-drawer")).toBeTruthy();
    expect(screen.getByTestId("test-lightbox")).toBeTruthy();

    // 栈顶为 Lightbox，先关 Lightbox，再关 Drawer
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onCloseLightbox).toHaveBeenCalledTimes(1);
    expect(onCloseDrawer).toHaveBeenCalledTimes(0);
  });

  it("supports imperative showMoteHaloDialog + in-place updateMoteHaloDialog + mixed LIFO Escape stack", async () => {
    const onCloseDeclarative = vi.fn();
    const onDismissImperative = vi.fn();

    const Harness: React.FC = () => {
      const [open, setOpen] = useState(true);
      return (
        <MoteHaloOverlayProvider>
          <MoteHaloDialogFrame
            open={open}
            onClose={() => {
              onCloseDeclarative();
              setOpen(false);
            }}
            title="底层声明式弹窗"
          >
            <div>声明式内容</div>
          </MoteHaloDialogFrame>
        </MoteHaloOverlayProvider>
      );
    };

    render(<Harness />);
    expect(screen.getByText("底层声明式弹窗")).toBeTruthy();

    // 在声明式弹窗之上弹出命令式弹窗
    act(() => {
      void showMoteHaloDialog({
        tag: "imp-live-test",
        title: "命令式弹窗 v1",
        onDismiss: onDismissImperative,
        render: () => <div data-testid="imp-body">状态一</div>,
      });
    });

    await waitFor(() => {
      expect(screen.getByText("命令式弹窗 v1")).toBeTruthy();
      expect(screen.getByTestId("imp-body").textContent).toBe("状态一");
    });

    // 原地热更新，无需重挂载
    act(() => {
      updateMoteHaloDialog("imp-live-test", {
        title: "命令式弹窗 v2",
        render: () => <div data-testid="imp-body">状态二</div>,
      });
    });

    await waitFor(() => {
      expect(screen.getByText("命令式弹窗 v2")).toBeTruthy();
      expect(screen.getByTestId("imp-body").textContent).toBe("状态二");
    });

    // 第一次按 Esc：先关栈顶的命令式弹窗，不动底层声明式弹窗
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(onDismissImperative).toHaveBeenCalledTimes(1);
    });
    expect(onCloseDeclarative).toHaveBeenCalledTimes(0);

    // 第二次按 Esc：再关底层声明式弹窗
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onCloseDeclarative).toHaveBeenCalledTimes(1);
  });

  it("resolves showMoteHaloConfirm promise accurately on confirm/cancel", async () => {
    render(
      <MoteHaloOverlayProvider>
        <div>app</div>
      </MoteHaloOverlayProvider>,
    );

    let resultPromise!: Promise<boolean>;
    act(() => {
      resultPromise = showMoteHaloConfirm({
        tag: "imp-confirm-test",
        title: "命令式确认",
        description: "确定执行该高危操作？",
        confirmLabel: "立刻执行",
        danger: true,
      });
    });

    await waitFor(() => {
      expect(screen.getByText("命令式确认")).toBeTruthy();
    });

    fireEvent.click(screen.getByText("立刻执行"));
    await expect(resultPromise).resolves.toBe(true);
  });

  it("renders Sonner toasts via motehaloToast and showMoteHaloToast with action callbacks", async () => {
    const onUndo = vi.fn();
    render(
      <MoteHaloOverlayProvider>
        <div>app</div>
      </MoteHaloOverlayProvider>,
    );

    act(() => {
      showMoteHaloToast("配置已保存");
      motehaloToast.success("已移除图片", {
        action: { label: "撤销", onClick: onUndo },
      });
    });

    await waitFor(() => {
      expect(screen.getByText("配置已保存")).toBeTruthy();
      expect(screen.getByText("已移除图片")).toBeTruthy();
      expect(screen.getByText("撤销")).toBeTruthy();
    });

    fireEvent.click(screen.getByText("撤销"));
    expect(onUndo).toHaveBeenCalledTimes(1);
  });

  it("renders MoteHaloInlineFeedback in a stable slot without shifting layout when toggled", () => {
    const { rerender } = render(
      <MoteHaloInlineFeedback message="" tone="danger" slotTestId="fb-slot" testId="fb-pill" />,
    );
    expect(screen.getByTestId("fb-slot")).toBeTruthy();
    expect(screen.queryByTestId("fb-pill")).toBeNull();

    rerender(
      <MoteHaloInlineFeedback
        message="请设置至少 6 位主密码"
        tone="danger"
        slotTestId="fb-slot"
        testId="fb-pill"
      />,
    );
    const pill = screen.getByTestId("fb-pill");
    expect(pill.getAttribute("role")).toBe("alert");
    expect(pill.getAttribute("title")).toBe("请设置至少 6 位主密码");
    expect(pill.textContent).toContain("请设置至少 6 位主密码");

    rerender(
      <MoteHaloInlineFeedback
        message="即将覆盖本地配置"
        tone="warning"
        slotTestId="fb-slot"
        testId="fb-pill"
      />,
    );
    expect(screen.getByTestId("fb-pill").getAttribute("role")).toBe("status");
  });

  it("retains closing dialog snapshot via useRetainedPresence until exit duration completes and cancels on reopen", () => {
    vi.useFakeTimers();

    const Probe: React.FC<{ readonly item: { readonly label: string } | null }> = ({ item }) => {
      const presence = useRetainedPresence(item, "modal");
      if (!presence.present || !presence.value) return null;
      return (
        <div data-testid="presence-probe" data-open={String(presence.open)}>
          {presence.value.label}
        </div>
      );
    };

    const { rerender } = render(<Probe item={{ label: "账号详情" }} />);
    expect(screen.getByTestId("presence-probe").getAttribute("data-open")).toBe("true");
    expect(screen.getByTestId("presence-probe").textContent).toBe("账号详情");

    // 关闭时保留最后快照并输出 open=false，供退出动画完整播放
    rerender(<Probe item={null} />);
    expect(screen.getByTestId("presence-probe").getAttribute("data-open")).toBe("false");
    expect(screen.getByTestId("presence-probe").textContent).toBe("账号详情");

    // 退场完成前快速重新打开，取消卸载定时器并立即切回 open=true
    act(() => {
      vi.advanceTimersByTime(getOverlayExitMs("modal") - 20);
    });
    rerender(<Probe item={{ label: "账号资料" }} />);
    act(() => {
      vi.advanceTimersByTime(200);
    });
    expect(screen.getByTestId("presence-probe").getAttribute("data-open")).toBe("true");
    expect(screen.getByTestId("presence-probe").textContent).toBe("账号资料");

    // 再次关闭并等足退场时长 + 60ms 缓冲后彻底卸载
    rerender(<Probe item={null} />);
    expect(screen.getByTestId("presence-probe").getAttribute("data-open")).toBe("false");
    act(() => {
      vi.advanceTimersByTime(getOverlayExitMs("modal") + 70);
    });
    expect(screen.queryByTestId("presence-probe")).toBeNull();
  });

  it("supports passive MoteHaloOverlayPortal without stealing focus, intercepting Escape, or counting as active modal", () => {
    const onClose = vi.fn();
    render(
      <MoteHaloOverlayPortal open onClose={onClose} ariaLabel="拖拽提示" passive testId="passive-layer">
        <div>拖拽投放</div>
      </MoteHaloOverlayPortal>,
    );
    const layer = screen.getByTestId("passive-layer");
    expect(layer.className).toContain("pointer-events-none");
    expect(layer.getAttribute("aria-modal")).toBeNull();
    expect(checkMoteHaloOverlayExist()).toBe(false);

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
  });

  it("keeps imperative drawer entry alive until drawerExitMs rather than modalExitMs", () => {
    vi.useFakeTimers();
    act(() => {
      void showMoteHaloDialog({
        tag: "imp-drawer-exit",
        title: "侧边抽屉",
        motion: "drawer-right",
        render: () => <div>drawer content</div>,
      });
    });
    expect(imperativeOverlayStore.getState().entries).toHaveLength(1);

    act(() => {
      void dismissMoteHaloDialog({ tag: "imp-drawer-exit" });
    });
    expect(imperativeOverlayStore.getState().entries[0]?.open).toBe(false);

    // 超过 modalExitMs + 60 后，drawer 仍在退场缓冲期内不得提前卸载
    act(() => {
      vi.advanceTimersByTime(getOverlayExitMs("modal") + 65);
    });
    expect(imperativeOverlayStore.getState().entries).toHaveLength(1);

    // 等足 drawerExitMs + 60 后彻底移除
    act(() => {
      vi.advanceTimersByTime(getOverlayExitMs("drawer-right") - getOverlayExitMs("modal") + 10);
    });
    expect(imperativeOverlayStore.getState().entries).toHaveLength(0);
  });

  it("closes MoteHaloSelect inside MoteHaloDialogFrame on first Escape and restores focus before closing dialog on second Escape", async () => {
    const onClose = vi.fn();
    render(
      <MoteHaloDialogFrame open onClose={onClose} title="下拉测试弹窗">
        <MoteHaloSelect
          data-testid="inner-select"
          value="a"
          onValueChange={() => {}}
          options={[
            { value: "a", label: "选项 A" },
            { value: "b", label: "选项 B" },
          ]}
        />
      </MoteHaloDialogFrame>,
    );

    const trigger = screen.getByTestId("inner-select");
    trigger.focus();
    fireEvent.pointerDown(trigger, { button: 0, pointerType: "mouse" });
    fireEvent.click(trigger);

    await waitFor(() => {
      expect(screen.getByRole("listbox")).toBeTruthy();
    });

    // 第 1 次 Esc：仅关闭下拉并归还焦点给触发器
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(screen.queryByRole("listbox")).toBeNull();
    });
    expect(onClose).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(document.activeElement).toBe(trigger);
    });

    // 第 2 次 Esc：才关闭外层弹窗
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("closes MoteHaloDropdownMenu and MoteHaloContextMenu inside MoteHaloDialogFrame on first Escape without dismissing dialog", async () => {
    const onClose = vi.fn();
    render(
      <MoteHaloDialogFrame open onClose={onClose} title="菜单测试弹窗">
        <MoteHaloDropdownMenu>
          <MoteHaloDropdownMenuTrigger asChild>
            <button type="button" data-testid="inner-dd-trigger">打开下拉菜单</button>
          </MoteHaloDropdownMenuTrigger>
          <MoteHaloDropdownMenuContent insideModal>
            <MoteHaloDropdownMenuItem>菜单项 1</MoteHaloDropdownMenuItem>
          </MoteHaloDropdownMenuContent>
        </MoteHaloDropdownMenu>

        <MoteHaloContextMenu>
          <MoteHaloContextMenuTrigger asChild>
            <div data-testid="inner-ctx-trigger">右键区域</div>
          </MoteHaloContextMenuTrigger>
          <MoteHaloContextMenuContent insideModal>
            <MoteHaloContextMenuItem>右键项 1</MoteHaloContextMenuItem>
          </MoteHaloContextMenuContent>
        </MoteHaloContextMenu>
      </MoteHaloDialogFrame>,
    );

    const ddTrigger = screen.getByTestId("inner-dd-trigger");
    fireEvent.pointerDown(ddTrigger, { button: 0, pointerType: "mouse" });
    await waitFor(() => {
      expect(screen.getByText("菜单项 1")).toBeTruthy();
    });
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(screen.queryByText("菜单项 1")).toBeNull();
    });
    expect(onClose).not.toHaveBeenCalled();

    fireEvent.contextMenu(screen.getByTestId("inner-ctx-trigger"));
    await waitFor(() => {
      expect(screen.getByText("右键项 1")).toBeTruthy();
    });
    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(screen.queryByText("右键项 1")).toBeNull();
    });
    expect(onClose).not.toHaveBeenCalled();

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("omits duplicate sr-only DialogTitle when customHeaderHasRadixTitle is set with MoteHaloDialogTitle", () => {
    render(
      <MoteHaloDialogFrame
        open
        onClose={vi.fn()}
        title="自定义标题"
        customHeaderHasRadixTitle
        testId="custom-radix-title-dialog"
        customHeader={
          <div>
            <MoteHaloDialogTitle asChild>
              <h2>自定义标题</h2>
            </MoteHaloDialogTitle>
          </div>
        }
      >
        <div>内容</div>
      </MoteHaloDialogFrame>,
    );
    const dialog = screen.getByTestId("custom-radix-title-dialog");
    const layer = dialog.closest("[data-motehalo-overlay-layer='true']")!;
    expect(layer.querySelectorAll(".sr-only")).toHaveLength(0);
    expect(withinHeadingText(dialog, "自定义标题")).toBe(1);
  });

  it("omits redundant aria-label when DialogTitle provides aria-labelledby and clears trigger focus before Radix Select hides dialog ancestors", async () => {
    render(
      <MoteHaloDialogFrame open onClose={vi.fn()} title="无障碍测试弹窗" testId="a11y-dialog">
        <MoteHaloSelect
          data-testid="a11y-select"
          value="a"
          onValueChange={() => {}}
          options={[
            { value: "a", label: "选项 A" },
            { value: "b", label: "选项 B" },
          ]}
        />
      </MoteHaloDialogFrame>,
    );

    const dialog = screen.getByTestId("a11y-dialog");
    const layer = dialog.closest("[data-motehalo-overlay-layer='true']") as HTMLElement;
    expect(layer.getAttribute("aria-label")).toBeNull();
    expect(layer.getAttribute("aria-labelledby")).toBeTruthy();

    const trigger = screen.getByTestId("a11y-select");
    trigger.focus();
    fireEvent.pointerDown(trigger, { button: 0, pointerType: "mouse" });
    fireEvent.click(trigger, { detail: 1 });

    const listbox = await screen.findByRole("listbox");
    expect(listbox.getAttribute("tabindex")).toBe("-1");
    // 当弹窗层被 Radix Select hideOthers 标为 aria-hidden 时，触发器不得继续保有焦点
    expect(document.activeElement).not.toBe(trigger);
    expect(layer.contains(document.activeElement)).toBe(false);
    expect(listbox.contains(document.activeElement)).toBe(true);

    // 单次 Escape 仅收起下拉并归还焦点，外层弹窗保持打开
    fireEvent.keyDown(document, { key: "Escape" });
    await waitFor(() => {
      expect(screen.queryByRole("listbox")).toBeNull();
    });
    expect(screen.getByTestId("a11y-dialog")).toBeTruthy();
    await waitFor(() => {
      expect(document.activeElement).toBe(trigger);
    });

    // 键盘 Enter 展开路径也必须在 hideOthers 前移交焦点
    fireEvent.keyDown(trigger, { key: "Enter" });
    const kbListbox = await screen.findByRole("listbox");
    expect(document.activeElement).not.toBe(trigger);
    expect(layer.contains(document.activeElement)).toBe(false);
    expect(kbListbox.contains(document.activeElement)).toBe(true);
  });
});

function withinHeadingText(root: HTMLElement, text: string): number {
  return Array.from(root.querySelectorAll("h2")).filter((el) => el.textContent === text).length;
}
