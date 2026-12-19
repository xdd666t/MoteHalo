import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  installChunkLoadRecovery,
  isDynamicImportError,
} from "../chunkLoadRecovery";
import { MoteHaloErrorBoundary } from "../MoteHaloErrorBoundary";

const ThrowingChild: React.FC<{ shouldThrow: boolean; message?: string }> = ({
  shouldThrow,
  message = "Simulated render crash",
}) => {
  if (shouldThrow) {
    throw new Error(message);
  }
  return <div data-testid="healthy-child">OK</div>;
};

describe("MoteHaloErrorBoundary", () => {
  it("isolates render errors and recovers on fallback action or resetKey change", () => {
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const onFallback = vi.fn();

    const { rerender } = render(
      <MoteHaloErrorBoundary
        resetKey="tab-a"
        title="测试模块异常"
        fallbackActionLabel="返回首页"
        onFallbackAction={onFallback}
      >
        <ThrowingChild shouldThrow />
      </MoteHaloErrorBoundary>,
    );

    expect(screen.getByTestId("motehalo-error-boundary-fallback")).toBeTruthy();
    expect(screen.getByText("测试模块异常")).toBeTruthy();
    expect(screen.getByText("Simulated render crash")).toBeTruthy();

    fireEvent.click(screen.getByText("返回首页"));
    expect(onFallback).toHaveBeenCalledTimes(1);

    // resetKey 变更后自动恢复正常渲染
    rerender(
      <MoteHaloErrorBoundary
        resetKey="tab-b"
        title="测试模块异常"
        fallbackActionLabel="返回首页"
        onFallbackAction={onFallback}
      >
        <ThrowingChild shouldThrow={false} />
      </MoteHaloErrorBoundary>,
    );

    expect(screen.getByTestId("healthy-child")).toBeTruthy();
    expect(screen.queryByTestId("motehalo-error-boundary-fallback")).toBeNull();
    errorSpy.mockRestore();
  });

  afterEach(() => {
    window.name = "";
  });

  it("detects dynamic import errors and reloads window on retry instead of stuck local reset", () => {
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const onReload = vi.fn();

    render(
      <MoteHaloErrorBoundary
        title="「Codex」页面渲染异常"
        onReloadWindow={onReload}
      >
        <ThrowingChild
          shouldThrow
          message="Failed to fetch dynamically imported module: http://mygo.localhost/assets/CodexPage-8ZXLML3I.js"
        />
      </MoteHaloErrorBoundary>,
    );

    expect(screen.getByText("「Codex」页面渲染异常")).toBeTruthy();
    expect(
      screen.getByText("页面静态资源版本已变更或加载中断，重新加载窗口即可恢复。"),
    ).toBeTruthy();

    const reloadBtn = screen.getByRole("button", { name: "重新加载窗口" });
    fireEvent.click(reloadBtn);
    expect(onReload).toHaveBeenCalledTimes(1);
    errorSpy.mockRestore();
  });

  it("identifies cross-browser dynamic import error patterns", () => {
    expect(
      isDynamicImportError(
        new TypeError(
          "Failed to fetch dynamically imported module: http://mygo.localhost/assets/CodexPage-8ZXLML3I.js",
        ),
      ),
    ).toBe(true);
    expect(isDynamicImportError(new Error("Importing a module script failed."))).toBe(true);
    expect(isDynamicImportError(new Error("Unable to preload CSS for /assets/x.css"))).toBe(true);
    expect(isDynamicImportError(new Error("Simulated render crash"))).toBe(false);
  });

  it("auto-reloads once on vite:preloadError and respects cooldown to prevent reload loops", () => {
    let clock = 100_000;
    const reload = vi.fn();
    const dispose = installChunkLoadRecovery({
      now: () => clock,
      reload,
      cooldownMs: 15_000,
    });

    const first = new Event("vite:preloadError", { cancelable: true });
    window.dispatchEvent(first);
    expect(first.defaultPrevented).toBe(true);
    expect(reload).toHaveBeenCalledTimes(1);

    // 冷却期内再次触发禁止无限循环刷新
    clock += 5_000;
    const second = new Event("vite:preloadError", { cancelable: true });
    window.dispatchEvent(second);
    expect(second.defaultPrevented).toBe(false);
    expect(reload).toHaveBeenCalledTimes(1);

    // 冷却期结束后允许再次自愈
    clock += 16_000;
    const third = new Event("vite:preloadError", { cancelable: true });
    window.dispatchEvent(third);
    expect(third.defaultPrevented).toBe(true);
    expect(reload).toHaveBeenCalledTimes(2);

    dispose();
  });
});
