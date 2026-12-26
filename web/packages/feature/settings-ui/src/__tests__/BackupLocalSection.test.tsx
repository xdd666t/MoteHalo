import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloOverlayProvider } from "@motehalo/core-design-system";
import { BackupLocalSection } from "../BackupLocalSection";

afterEach(() => {
  cleanup();
});

describe("BackupLocalSection", () => {
  it("reports real domain restore counts in toast, displays error banner, and blocks double-click submit", async () => {
    let resolveImport: ((v: unknown) => void) | undefined;
    const callSpy = vi.fn((method: string) => {
      if (method === "settings.previewBackup") {
        return Promise.resolve({
          path: "C:\\bak\\ok.json",
          fileName: "ok.json",
          sizeBytes: 2048,
          encrypted: false,
          needsPassword: false,
          format: "motehalo-backup-v1",
          version: "1.0.0",
          exportedAt: "2026-12-26T00:00:00Z",
          hasSettings: true,
          hasTaskbarConfig: true,
          accountCount: 3,
          hostsProfileCount: 2,
          freebiesKeyCount: 4,
          traceKeyCount: 5,
        });
      }
      if (method === "settings.importBackup") {
        return new Promise((resolve) => {
          resolveImport = resolve;
        });
      }
      return Promise.resolve({});
    });
    const env = { backend: { call: callSpy, subscribe: vi.fn(() => () => {}) } } as unknown as AppEnvironment;

    render(
      <AppEnvironmentProvider value={env}>
        <MoteHaloOverlayProvider>
          <BackupLocalSection dataDir="C:\\d" enginesDir="C:\\e" backupsDir="C:\\b" />
        </MoteHaloOverlayProvider>
      </AppEnvironmentProvider>,
    );

    fireEvent.change(screen.getByPlaceholderText("选择 .json 或 .enc.json 备份文件路径..."), {
      target: { value: "C:\\bak\\ok.json" },
    });
    fireEvent.click(screen.getByRole("button", { name: "校验预览" }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "确认合并恢复" })).toBeTruthy();
    });

    const confirmBtn = screen.getByRole("button", { name: "确认合并恢复" });
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    fireEvent.click(confirmBtn);
    expect(callSpy.mock.calls.filter((c) => c[0] === "settings.importBackup")).toHaveLength(1);

    resolveImport?.({
      restoredSettings: true,
      restoredTaskbar: true,
      restoredHosts: 2,
      restoredFreebies: 4,
      restoredTrace: 5,
      restoredAccounts: 3,
    });
    await waitFor(() => {
      expect(
        screen.getByText(
          /恢复成功：外观与常规设置 · 任务栏配置 · 3 个 AI 账号 · 2 套 Hosts · 4 项羊毛数据 · 5 项操作记忆/,
        ),
      ).toBeTruthy();
    });

    // 损坏模块失败报错应可见
    callSpy.mockImplementationOnce(() =>
      Promise.resolve({
        path: "C:\\bak\\bad.json",
        fileName: "bad.json",
        sizeBytes: 100,
        encrypted: false,
        needsPassword: false,
        format: "motehalo-backup-v1",
        version: "1.0.0",
        exportedAt: "2026-12-26T00:00:00Z",
        hasSettings: true,
        accountCount: 0,
      }),
    );
    callSpy.mockImplementationOnce(() =>
      Promise.reject(new Error("备份中模块「hostsProfiles」数据结构损坏")),
    );
    fireEvent.change(screen.getByPlaceholderText("选择 .json 或 .enc.json 备份文件路径..."), {
      target: { value: "C:\\bak\\bad.json" },
    });
    fireEvent.click(screen.getByRole("button", { name: "校验预览" }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "确认合并恢复" })).toBeTruthy();
    });
    fireEvent.click(screen.getByRole("button", { name: "确认合并恢复" }));
    await waitFor(() => {
      expect(screen.getByTestId("local-backup-import-error").textContent).toContain("hostsProfiles");
    });
  });
});
