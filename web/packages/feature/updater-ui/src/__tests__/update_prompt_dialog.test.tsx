// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { dismissMoteHaloDialog, MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { showUpdatePromptDialog, UPDATER_PROMPT_DIALOG_TAG } from "../UpdatePromptDialog";
import { UpdatePromptModalContent } from "../UpdatePromptModal";

describe("UpdatePromptModalContent", () => {
  it("renders downloading progress and disables primary button", () => {
    render(
      <UpdatePromptModalContent
        info={{
          currentVersion: "0.1.0",
          latestVersion: "0.1.1",
          phase: "Downloading",
          progressPercent: 64,
          releaseNotes: "- 新增免 Token 更新",
          message: "正在下载更新包...",
        }}
        onInstall={vi.fn()}
        onClose={vi.fn()}
      />,
    );

    expect(screen.getByTestId("updater-progress")).toBeTruthy();
    expect(screen.getByTestId("updater-progress-bar").style.width).toBe("64%");
    expect(screen.getByTestId("updater-progress-text").textContent).toBe("64%");
    const primaryBtn = screen.getByTestId("updater-primary-btn") as HTMLButtonElement;
    expect(primaryBtn.disabled).toBe(true);
    expect(primaryBtn.textContent).toBe("正在下载...");
    const notes = screen.getByTestId("updater-release-notes");
    expect(notes.querySelector("ul li")?.textContent).toBe("新增免 Token 更新");
  });

  it("renders markdown release notes safely and strips unsafe scripts/links", () => {
    render(
      <UpdatePromptModalContent
        info={{
          currentVersion: "0.1.11",
          latestVersion: "0.1.12",
          phase: "Ready",
          readyToInstall: true,
          releaseNotes: [
            "### 核心修复",
            "- 修复 **图片处理** `X-MoteHalo-Token` 鉴权头缺失问题",
            "- 查看 [发布说明](https://github.com/xdd666t/MoteHalo/releases) 与 [恶意链接](javascript:alert(1))",
            "",
            "<script>window.__xss = true</script>",
          ].join("\n"),
        }}
        onInstall={vi.fn()}
        onClose={vi.fn()}
      />,
    );

    const notes = screen.getByTestId("updater-release-notes");
    expect(notes.querySelector("h3")?.textContent).toBe("核心修复");
    expect(notes.querySelector("strong")?.textContent).toBe("图片处理");
    expect(notes.querySelector("code")?.textContent).toBe("X-MoteHalo-Token");
    const items = notes.querySelectorAll("ul > li");
    expect(items.length).toBe(2);

    const links = notes.querySelectorAll("a");
    expect(links.length).toBe(1);
    expect(links[0]?.getAttribute("href")).toBe("https://github.com/xdd666t/MoteHalo/releases");
    expect(links[0]?.getAttribute("target")).toBe("_blank");
    expect(links[0]?.getAttribute("rel")).toBe("noopener noreferrer");

    expect(notes.querySelector("script")).toBeNull();
    expect(notes.innerHTML).not.toContain("javascript:");
  });

  it("triggers install on Ready and supports skip/later when not forced", () => {
    const onInstall = vi.fn();
    const onClose = vi.fn();
    const onSkipVersion = vi.fn();
    render(
      <UpdatePromptModalContent
        info={{
          currentVersion: "0.1.0",
          latestVersion: "0.1.2",
          readyToInstall: true,
          phase: "Ready",
          progressPercent: 100,
          releaseNotes: "- 修复打包细节",
        }}
        onInstall={onInstall}
        onClose={onClose}
        callbacks={{ onSkipVersion }}
      />,
    );

    expect(screen.queryByTestId("updater-progress")).toBeNull();
    fireEvent.click(screen.getByTestId("updater-primary-btn"));
    expect(onInstall).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTestId("updater-skip-btn"));
    expect(onSkipVersion).toHaveBeenCalledWith("0.1.2");
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("hides close/skip/later buttons in forceUpdate mode", () => {
    render(
      <UpdatePromptModalContent
        info={{
          currentVersion: "0.1.0",
          latestVersion: "0.1.3",
          readyToInstall: true,
          forceUpdate: true,
          phase: "Ready",
        }}
        onInstall={vi.fn()}
        onClose={vi.fn()}
      />,
    );

    expect(screen.queryByTestId("updater-close-btn")).toBeNull();
    expect(screen.queryByTestId("updater-skip-btn")).toBeNull();
    expect(screen.queryByTestId("updater-later-btn")).toBeNull();
    expect(screen.getByText("强制更新")).toBeTruthy();
  });

  it("renders available state (not downloading) when phase is Idle with hasUpdate true", () => {
    const onInstall = vi.fn();
    const onRetry = vi.fn();
    render(
      <UpdatePromptModalContent
        info={{
          currentVersion: "0.2.68",
          latestVersion: "0.2.69",
          hasUpdate: true,
          readyToInstall: false,
          phase: "Idle",
          releaseNotes: "- 修复若干体验问题",
        }}
        onInstall={onInstall}
        onClose={vi.fn()}
        callbacks={{ onRetry }}
      />,
    );

    expect(screen.getByTestId("updater-phase-available")).toBeTruthy();
    expect(screen.queryByTestId("updater-progress")).toBeNull();
    const primaryBtn = screen.getByTestId("updater-primary-btn") as HTMLButtonElement;
    expect(primaryBtn.disabled).toBe(false);
    expect(primaryBtn.textContent).toBe("立即更新");

    fireEvent.click(primaryBtn);
    expect(onRetry).toHaveBeenCalledTimes(1);
    expect(onInstall).not.toHaveBeenCalled();
  });
});

describe("showUpdatePromptDialog (Unified Imperative Facade)", () => {
  afterEach(async () => {
    await dismissMoteHaloDialog({ tag: UPDATER_PROMPT_DIALOG_TAG, force: true });
  });

  it("updates in-place without remounting and closes cleanly on Escape when not forced", async () => {
    const onClose = vi.fn();
    render(
      <MoteHaloOverlayProvider>
        <div>root</div>
      </MoteHaloOverlayProvider>,
    );

    act(() => {
      showUpdatePromptDialog(
        {
          currentVersion: "0.1.0",
          latestVersion: "0.1.5",
          phase: "Downloading",
          progressPercent: 40,
          message: "正在下载更新...",
        },
        vi.fn(),
        { onClose },
      );
    });

    await waitFor(() => {
      expect(screen.getByTestId("motehalo-updater-modal")).toBeTruthy();
      expect(screen.getByTestId("updater-progress-text").textContent).toBe("40%");
      expect(screen.getByTestId("updater-primary-btn").textContent).toBe("正在下载...");
    });

    // 同 tag 原地更新为 Ready，不重播入场动画
    act(() => {
      showUpdatePromptDialog(
        {
          currentVersion: "0.1.0",
          latestVersion: "0.1.5",
          phase: "Ready",
          readyToInstall: true,
          progressPercent: 100,
        },
        vi.fn(),
        { onClose },
      );
    });

    await waitFor(() => {
      expect(screen.getByTestId("updater-phase-ready")).toBeTruthy();
      expect(screen.queryByTestId("updater-progress")).toBeNull();
      expect(screen.getByTestId("updater-primary-btn").textContent).toBe("立即重启更新");
    });

    fireEvent.keyDown(window, { key: "Escape" });
    await waitFor(() => {
      expect(onClose).toHaveBeenCalledTimes(1);
    });
  });

  it("blocks Escape and triggers nudge in forceUpdate mode", async () => {
    const onClose = vi.fn();
    render(
      <MoteHaloOverlayProvider>
        <div>root</div>
      </MoteHaloOverlayProvider>,
    );

    act(() => {
      showUpdatePromptDialog(
        {
          currentVersion: "0.1.0",
          latestVersion: "0.2.0",
          phase: "Ready",
          readyToInstall: true,
          forceUpdate: true,
        },
        vi.fn(),
        { onClose },
      );
    });

    await waitFor(() => {
      expect(screen.getByTestId("motehalo-updater-modal")).toBeTruthy();
    });

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByTestId("motehalo-updater-modal").getAttribute("data-nudging")).toBe("true");
  });

  it("does not close when clicking backdrop even when not forced", async () => {
    const onClose = vi.fn();
    render(
      <MoteHaloOverlayProvider>
        <div>root</div>
      </MoteHaloOverlayProvider>,
    );

    act(() => {
      showUpdatePromptDialog(
        {
          currentVersion: "0.1.0",
          latestVersion: "0.1.6",
          phase: "Ready",
          readyToInstall: true,
        },
        vi.fn(),
        { onClose },
      );
    });

    await waitFor(() => {
      expect(screen.getByTestId("motehalo-updater-modal")).toBeTruthy();
    });

    // 越过 200ms 开启防误触保护期（模拟时钟推进，避免真实 sleep 250ms），验证确实是 closeOnBackdrop: false 阻止关闭
    const realNow = Date.now();
    const nowSpy = vi.spyOn(Date, "now").mockReturnValue(realNow + 250);
    try {
      const overlayLayer = document.querySelector('[data-motehalo-overlay-layer="true"]');
      expect(overlayLayer).toBeTruthy();
      fireEvent.mouseDown(overlayLayer!);
      fireEvent.click(overlayLayer!);
    } finally {
      nowSpy.mockRestore();
    }

    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByTestId("motehalo-updater-modal")).toBeTruthy();
    expect(screen.getByTestId("motehalo-updater-modal").getAttribute("data-nudging")).toBe("true");
  });
});
