import React, { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { cn } from "../cn";
import { MoteHaloSwitch, WindowControls } from "../controls";
import { MoteHaloSelect } from "../MoteHaloSelect";
import { MoteHaloPopover, MoteHaloTooltip } from "../overlay";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("Unified Radix/shadcn design-system primitives", () => {
  it("merges conflicting Tailwind utility classes cleanly via cn()", () => {
    expect(cn("px-2 py-1 text-xs", "px-4")).toBe("py-1 text-xs px-4");
  });

  it("toggles MoteHaloSwitch built on @radix-ui/react-switch", () => {
    const onChange = vi.fn();
    render(<MoteHaloSwitch checked={false} onChange={onChange} ariaLabel="自动同步" />);
    const sw = screen.getByRole("switch", { name: "自动同步" });
    expect(sw.getAttribute("aria-checked")).toBe("false");
    fireEvent.click(sw);
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("renders MoteHaloSelect built on @radix-ui/react-select and supports empty string options", () => {
    const onValueChange = vi.fn();
    const onChange = vi.fn();
    render(
      <label>
        <span>浏览器 Cookie</span>
        <MoteHaloSelect value="" onValueChange={onValueChange} onChange={onChange}>
          <option value="">不使用 Cookie</option>
          <option value="edge">Microsoft Edge</option>
          <option value="chrome">Google Chrome</option>
        </MoteHaloSelect>
      </label>,
    );

    const trigger = screen.getByLabelText("浏览器 Cookie");
    expect(trigger.textContent).toContain("不使用 Cookie");

    fireEvent.click(trigger);
    fireEvent.click(screen.getByText("Microsoft Edge"));

    expect(onValueChange).toHaveBeenCalledWith("edge");
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange.mock.calls[0]?.[0]?.target?.value).toBe("edge");
  });

  it("opens MoteHaloPopover, closes on Escape and outside mousedown", () => {
    const Harness: React.FC = () => {
      const [open, setOpen] = useState(false);
      return (
        <div>
          <button type="button" data-testid="outside-btn">
            outside
          </button>
          <MoteHaloPopover
            open={open}
            onOpenChange={setOpen}
            testId="demo-popover"
            trigger={
              <button type="button" data-testid="pop-trigger">
                open
              </button>
            }
          >
            <div>popover body</div>
          </MoteHaloPopover>
        </div>
      );
    };

    render(<Harness />);
    fireEvent.click(screen.getByTestId("pop-trigger"));
    const pop = screen.getByTestId("demo-popover");
    expect(pop).toBeTruthy();
    expect(pop.className).toContain("motehalo-popover-surface");
    expect(pop.getAttribute("data-state")).toBe("open");

    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByTestId("demo-popover")).toBeNull();

    fireEvent.click(screen.getByTestId("pop-trigger"));
    expect(screen.getByTestId("demo-popover")).toBeTruthy();
    fireEvent.mouseDown(screen.getByTestId("outside-btn"));
    expect(screen.queryByTestId("demo-popover")).toBeNull();
  });

  it("supports side='right' placement on MoteHaloTooltip for icon-only sidebar rail", () => {
    vi.useFakeTimers();
    render(
      <MoteHaloTooltip content="设置" side="right" delayMs={100} testId="rail-tip">
        <button type="button" data-testid="rail-btn">
          S
        </button>
      </MoteHaloTooltip>,
    );
    fireEvent.mouseEnter(screen.getByTestId("rail-btn"));
    act(() => {
      vi.advanceTimersByTime(120);
    });
    const tip = screen.getByTestId("rail-tip");
    expect(tip.getAttribute("data-placement")).toBe("right");
    expect(tip.textContent).toBe("设置");
  });

  it("updates WindowControls maximize/restore icon and accessible label when maximized changes", () => {
    const onMax = vi.fn();
    const { rerender } = render(
      <WindowControls maximized={false} onMinimize={() => {}} onMaximize={onMax} onClose={() => {}} />,
    );
    const btn = screen.getByTestId("window-maximize-btn");
    expect(btn.getAttribute("aria-label")).toBe("最大化窗口");
    expect(btn.getAttribute("aria-pressed")).toBe("false");
    expect(btn.querySelector("svg.lucide-square")).toBeTruthy();

    fireEvent.click(btn);
    expect(onMax).toHaveBeenCalledTimes(1);

    rerender(<WindowControls maximized={true} onMinimize={() => {}} onMaximize={onMax} onClose={() => {}} />);
    expect(btn.getAttribute("aria-label")).toBe("还原窗口");
    expect(btn.getAttribute("aria-pressed")).toBe("true");
    expect(btn.querySelector("svg.lucide-square")).toBeNull();
  });
});
