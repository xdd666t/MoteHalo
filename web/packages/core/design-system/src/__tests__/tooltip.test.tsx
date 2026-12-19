import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MoteHaloGlobalTooltipHost, MoteHaloTooltip } from "../overlay/popover/MoteHaloTooltip";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("MoteHaloTooltip & MoteHaloGlobalTooltipHost", () => {
  it("opens declarative card tooltip after hover delay and dismisses on leave or click", () => {
    vi.useFakeTimers();
    render(
      <MoteHaloTooltip
        variant="card"
        delayMs={300}
        testId="demo-card-tip"
        content={<div>用量明细卡片</div>}
      >
        <button type="button" data-testid="demo-trigger">
          hover me
        </button>
      </MoteHaloTooltip>,
    );

    const trigger = screen.getByTestId("demo-trigger");
    expect(trigger.getAttribute("title")).toBeNull();

    fireEvent.mouseEnter(trigger);
    expect(screen.queryByTestId("demo-card-tip")).toBeNull();

    act(() => {
      vi.advanceTimersByTime(320);
    });
    const tip = screen.getByTestId("demo-card-tip");
    expect(tip.getAttribute("role")).toBe("tooltip");
    expect(tip.getAttribute("data-variant")).toBe("card");
    expect(tip.textContent).toContain("用量明细卡片");

    // 点击瞬间立即关闭
    fireEvent.pointerDown(trigger);
    expect(screen.queryByTestId("demo-card-tip")).toBeNull();

    // 再次悬停（热态快速展开）后移出立刻关闭
    fireEvent.mouseEnter(trigger);
    act(() => {
      vi.advanceTimersByTime(100);
    });
    expect(screen.getByTestId("demo-card-tip")).toBeTruthy();
    fireEvent.mouseLeave(trigger);
    expect(screen.queryByTestId("demo-card-tip")).toBeNull();
  });

  it("intercepts native [title] attributes globally, suppresses browser title, and restores on leave", () => {
    vi.useFakeTimers();
    render(
      <>
        <MoteHaloGlobalTooltipHost />
        <button type="button" data-testid="native-single" title="刷新配额">
          refresh
        </button>
        <button type="button" data-testid="native-multi" title={"第一行标题\n第二行详情"}>
          multi
        </button>
      </>,
    );

    const singleBtn = screen.getByTestId("native-single");
    fireEvent.mouseOver(singleBtn);
    // 移入期间抑制系统原生 title，防止浏览器弹出丑陋原生浮窗
    expect(singleBtn.hasAttribute("title")).toBe(false);

    act(() => {
      vi.advanceTimersByTime(400);
    });
    const pillTip = screen.getByTestId("motehalo-global-tooltip");
    expect(pillTip.getAttribute("data-variant")).toBe("pill");
    expect(pillTip.textContent).toBe("刷新配额");

    fireEvent.mouseOut(singleBtn, { relatedTarget: document.body });
    expect(screen.queryByTestId("motehalo-global-tooltip")).toBeNull();
    // 移出后还原 title 属性，保持无障碍语义
    expect(singleBtn.getAttribute("title")).toBe("刷新配额");

    // 多行原生 title 自动升级为卡片形态
    const multiBtn = screen.getByTestId("native-multi");
    fireEvent.mouseOver(multiBtn);
    act(() => {
      vi.advanceTimersByTime(400);
    });
    const cardTip = screen.getByTestId("motehalo-global-tooltip");
    expect(cardTip.getAttribute("data-variant")).toBe("card");
    expect(cardTip.textContent).toContain("第一行标题");
    expect(cardTip.textContent).toContain("第二行详情");

    fireEvent.pointerDown(multiBtn);
    expect(screen.queryByTestId("motehalo-global-tooltip")).toBeNull();
  });
});
