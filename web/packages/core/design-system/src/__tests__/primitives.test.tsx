import React, { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { cn } from "../cn";
import { MoteHaloSwitch, WindowControls } from "../controls";
import { MoteHaloFilterPills } from "../primitives";
import { MoteHaloSelect } from "../MoteHaloSelect";
import { MoteHaloPopover, MoteHaloTooltip } from "../overlay";
import { MoteHaloThemeProvider, computeAccentTextColor, computeOnAccentColor, useMoteHaloTheme } from "../theme";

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
    const minBtn = screen.getByRole("button", { name: "最小化" });
    const btn = screen.getByTestId("window-maximize-btn");
    const closeBtn = screen.getByRole("button", { name: "关闭窗口" });
    expect(minBtn.className).toContain("motehalo-focus-ring");
    expect(btn.className).toContain("motehalo-focus-ring");
    expect(closeBtn.className).toContain("motehalo-focus-ring");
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

  it("sets data-theme-switching during light/dark theme toggle and clears it after frames", () => {
    vi.useFakeTimers();
    const rafQueue: FrameRequestCallback[] = [];
    const origRaf = window.requestAnimationFrame;
    const origCancelRaf = window.cancelAnimationFrame;
    let rafId = 0;
    window.requestAnimationFrame = (cb) => {
      rafId += 1;
      rafQueue.push(cb);
      return rafId;
    };
    window.cancelAnimationFrame = () => {};

    const ThemeToggleProbe: React.FC = () => {
      const { resolvedDark, applyAppearance } = useMoteHaloTheme();
      return (
        <button
          type="button"
          data-testid="toggle-theme-btn"
          onClick={() => applyAppearance({ themeMode: resolvedDark ? "light" : "dark" })}
        >
          {resolvedDark ? "dark" : "light"}
        </button>
      );
    };

    try {
      render(
        <MoteHaloThemeProvider initialThemeMode="light">
          <ThemeToggleProbe />
        </MoteHaloThemeProvider>,
      );

      expect(document.documentElement.dataset.theme).toBe("light");
      expect(document.documentElement.hasAttribute("data-theme-switching")).toBe(false);

      fireEvent.click(screen.getByTestId("toggle-theme-btn"));
      expect(document.documentElement.dataset.theme).toBe("dark");
      expect(document.documentElement.getAttribute("data-theme-switching")).toBe("true");

      // 第一帧 rAF 后仍保持禁过渡标记，第二帧完成后才移除
      const first = rafQueue.shift();
      act(() => {
        first?.(16);
      });
      expect(document.documentElement.getAttribute("data-theme-switching")).toBe("true");

      const second = rafQueue.shift();
      act(() => {
        second?.(32);
      });
      expect(document.documentElement.hasAttribute("data-theme-switching")).toBe(false);

      // 回切浅色时如 rAF 未回调，超时兜底也会清理
      fireEvent.click(screen.getByTestId("toggle-theme-btn"));
      expect(document.documentElement.dataset.theme).toBe("light");
      expect(document.documentElement.getAttribute("data-theme-switching")).toBe("true");
      act(() => {
        vi.advanceTimersByTime(130);
      });
      expect(document.documentElement.hasAttribute("data-theme-switching")).toBe(false);
    } finally {
      window.requestAnimationFrame = origRaf;
      window.cancelAnimationFrame = origCancelRaf;
      document.documentElement.removeAttribute("data-theme-switching");
    }
  });

  it("renders MoteHaloFilterPills container with rounded-[14px] instead of rounded-full", () => {
    const { container } = render(
      <MoteHaloFilterPills
        value="all"
        onChange={() => {}}
        items={[
          { id: "all", label: "全部", count: 10 },
          { id: "daily", label: "每日", count: 4 },
        ]}
      />,
    );
    const wrapper = container.firstElementChild as HTMLElement;
    expect(wrapper.className).toContain("rounded-[14px]");
    expect(wrapper.className).not.toContain("rounded-full");
  });

  it("syncs --motehalo-on-accent and --color-accent-ink with WCAG-safe accent helpers", () => {
    const toTriplet = (hex: string) => {
      const c = hex.replace("#", "");
      return `${Number.parseInt(c.slice(0, 2), 16)} ${Number.parseInt(c.slice(2, 4), 16)} ${Number.parseInt(c.slice(4, 6), 16)}`;
    };
    const { unmount } = render(
      <MoteHaloThemeProvider initialThemeMode="light" initialAccentColor="#D97706">
        <div />
      </MoteHaloThemeProvider>,
    );
    expect(document.documentElement.style.getPropertyValue("--motehalo-on-accent")).toBe(
      computeOnAccentColor("#D97706"),
    );
    expect(document.documentElement.style.getPropertyValue("--color-accent-ink")).toBe(
      toTriplet(computeAccentTextColor("#D97706", false)),
    );
    unmount();

    render(
      <MoteHaloThemeProvider initialThemeMode="dark" initialAccentColor="#10B981">
        <div />
      </MoteHaloThemeProvider>,
    );
    expect(document.documentElement.style.getPropertyValue("--motehalo-on-accent")).toBe(
      computeOnAccentColor("#10B981"),
    );
    expect(document.documentElement.style.getPropertyValue("--color-accent-ink")).toBe(
      toTriplet(computeAccentTextColor("#10B981", true)),
    );
  });
});
