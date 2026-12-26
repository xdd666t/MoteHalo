import { act, cleanup, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { WebdavSyncSection } from "../webdav/WebdavSyncSection";
import { useWebdavController } from "../webdav/useWebdavController";

afterEach(() => {
  cleanup();
});

function createMockEnv(overrides: {
  snapshot?: Record<string, unknown>;
  backups?: Array<Record<string, unknown>>;
  preview?: Record<string, unknown>;
  onCall?: (method: string, params: Record<string, unknown>) => unknown;
}) {
  const callSpy = vi.fn(async (method: string, params: Record<string, unknown>) => {
    if (overrides.onCall) {
      const custom = overrides.onCall(method, params);
      if (custom !== undefined) return custom;
    }
    switch (method) {
      case "webdav.snapshot":
        return (
          overrides.snapshot ?? {
            config: {
              enabled: false,
              autoSync: false,
              url: "",
              username: "",
              remoteDir: "MoteHaloBackups",
              retentionDays: 30,
              intervalHours: 24,
              hasPassword: false,
              hasSyncPassphrase: false,
            },
            operation: "idle",
            deviceName: "DEV-PC",
          }
        );
      case "webdav.updateConfig":
        return {
          config: {
            enabled: Boolean(params.enabled),
            autoSync: Boolean(params.autoSync),
            url: String(params.url ?? ""),
            username: String(params.username ?? ""),
            remoteDir: String(params.remoteDir ?? "MoteHaloBackups"),
            retentionDays: Number(params.retentionDays ?? 30),
            intervalHours: 24,
            hasPassword: Boolean(params.password) || Boolean((overrides.snapshot?.config as any)?.hasPassword),
            hasSyncPassphrase:
              Boolean(params.syncPassphrase) || Boolean((overrides.snapshot?.config as any)?.hasSyncPassphrase),
          },
          operation: "idle",
          deviceName: "DEV-PC",
        };
      case "webdav.testConnection":
        return {
          ok: true,
          baseUrl: "https://dav.jianguoyun.com/dav",
          remoteDir: "我的坚果云/MoteHaloBackups",
          targetDirUrl: "https://dav.jianguoyun.com/dav/%E6%88%91%E7%9A%84%E5%9D%9A%E6%9E%9C%E4%BA%91/MoteHaloBackups",
          message: "WebDAV 连接成功，已自动创建并使用目录「我的坚果云/MoteHaloBackups」",
        };
      case "webdav.listBackups":
        return { items: overrides.backups ?? [] };
      case "webdav.previewRestore":
        return (
          overrides.preview ?? {
            fileName: "motehalo-backup-2026-12-05_18-30-00.enc.zip",
            sizeBytes: 4096,
            unlocked: true,
            autoUnlockedVault: true,
            needsPassword: false,
            manifest: {
              format: "motehalo-webdav-sync-v1",
              appVersion: "0.2.0",
              createdAt: "2026-12-05T10:30:00Z",
              createdAtMs: 1764930600000,
              deviceName: "OFFICE-PC",
              encrypted: true,
              kdf: "PBKDF2-SHA256",
              cipher: "AES-256-GCM",
              iterations: 210000,
              fingerprint: "abc",
              stats: {
                hasSettings: true,
                hasAISettings: true,
                aiPlatformCounts: { codex: 3, antigravity: 2, workbuddy: 1 },
                groupCount: 2,
                wakeupTaskCount: 1,
                hostsProfileCount: 2,
                traceKeyCount: 12,
              },
            },
            mergeDiff: {
              mode: "merge",
              totalAdded: 2,
              totalUpdated: 1,
              totalKept: 3,
              totalRemoved: 0,
              modules: [
                { label: "Codex 账号", added: 2, updated: 1, keptLocal: 0, removed: 0 },
                { label: "Hosts 方案库", added: 0, updated: 0, keptLocal: 3, removed: 0 },
              ],
            },
            replaceDiff: {
              mode: "replace",
              totalAdded: 2,
              totalUpdated: 4,
              totalKept: 0,
              totalRemoved: 1,
              modules: [{ label: "Codex 账号", added: 2, updated: 4, keptLocal: 0, removed: 1 }],
            },
          }
        );
      case "webdav.applyRestore":
        return {
          fileName: params.fileName,
          mode: params.mode,
          diff: { mode: params.mode, totalAdded: 2, totalUpdated: 1, totalKept: 3, totalRemoved: 0, modules: [] },
        };
      case "webdav.deleteBackup":
        return { ok: true };
      case "webdav.dismissNotice":
        return {
          config: overrides.snapshot?.config ?? { enabled: true },
          operation: "idle",
          deviceName: "DEV-PC",
        };
      default:
        return {};
    }
  });

  const env = {
    backend: {
      call: callSpy,
      subscribe: vi.fn(() => () => {}),
    },
  } as unknown as AppEnvironment;

  return { env, callSpy };
}

describe("WebdavSyncSection", () => {
  it("collapses form when disabled and reveals form + Nutstore preset when enabled", async () => {
    const { env, callSpy } = createMockEnv({});
    render(
      <AppEnvironmentProvider value={env}>
        <WebdavSyncSection />
      </AppEnvironmentProvider>,
    );

    expect(screen.queryByTestId("webdav-url-input")).toBeNull();
    const toggle = screen.getByRole("switch", { name: "启用 WebDAV 云端加密同步" });
    fireEvent.click(toggle);

    await waitFor(() => {
      expect(screen.getByTestId("webdav-url-input")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("webdav-preset-jianguoyun"));
    expect((screen.getByTestId("webdav-url-input") as HTMLInputElement).value).toBe(
      "https://dav.jianguoyun.com/dav/",
    );

    fireEvent.change(screen.getByTestId("webdav-username-input"), {
      target: { value: "alice@example.com" },
    });
    fireEvent.click(screen.getByTestId("webdav-test-btn"));

    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "webdav.testConnection",
        expect.objectContaining({
          enabled: true,
          url: "https://dav.jianguoyun.com/dav/",
          username: "alice@example.com",
        }),
      );
    });
  });

  it("does not persist invalid draft when testConnection fails and does not force enabled=true when previewLatest fails", async () => {
    const { env, callSpy } = createMockEnv({
      snapshot: {
        config: {
          enabled: false,
          autoSync: false,
          url: "https://valid.example/dav",
          username: "saved-user",
          remoteDir: "MoteHaloBackups",
          retentionDays: 30,
          intervalHours: 24,
          hasPassword: true,
          hasSyncPassphrase: true,
        },
        operation: "idle",
        deviceName: "DEV-PC",
      },
      onCall: (method) => {
        if (method === "webdav.testConnection") throw new Error("401 Unauthorized");
        if (method === "webdav.listBackups") throw new Error("network down");
        return undefined;
      },
    });

    const { result } = renderHook(() => useWebdavController(), {
      wrapper: ({ children }) => <AppEnvironmentProvider value={env}>{children}</AppEnvironmentProvider>,
    });

    await waitFor(() => {
      expect(result.current.snapshot.config.url).toBe("https://valid.example/dav");
    });
    expect(result.current.enabled).toBe(false);

    // 停用态调 handlePreviewLatest 失败后，绝不提前调用 updateConfig 强开 enabled=true
    await act(async () => {
      await result.current.handlePreviewLatest();
    });
    expect(callSpy).toHaveBeenCalledWith("webdav.listBackups", {});
    expect(callSpy).not.toHaveBeenCalledWith("webdav.updateConfig", expect.anything());
    expect(result.current.enabled).toBe(false);

    // 编辑无效 URL 调 handleSaveAndTest 失败，绝不提前落盘覆写原配置
    callSpy.mockClear();
    act(() => {
      result.current.setUrl("https://bad.example/dav");
    });
    await act(async () => {
      await result.current.handleSaveAndTest();
    });
    expect(callSpy).toHaveBeenCalledWith(
      "webdav.testConnection",
      expect.objectContaining({ url: "https://bad.example/dav" }),
    );
    expect(callSpy).not.toHaveBeenCalledWith("webdav.updateConfig", expect.anything());
    expect(result.current.snapshot.config.url).toBe("https://valid.example/dav");
    expect(result.current.enabled).toBe(false);
  });

  it("shows remote notice banner, opens restore diff preview, and supports 2-step delete", async () => {
    const { env, callSpy } = createMockEnv({
      snapshot: {
        config: {
          enabled: true,
          autoSync: true,
          url: "https://dav.jianguoyun.com/dav",
          username: "alice@example.com",
          remoteDir: "MoteHaloBackups",
          retentionDays: 30,
          intervalHours: 24,
          hasPassword: true,
          hasSyncPassphrase: true,
        },
        operation: "idle",
        deviceName: "DEV-PC",
        remoteNotice: {
          fileName: "motehalo-backup-2026-12-05_18-30-00.enc.zip",
          createdAt: 1764930600000,
          sizeBytes: 4096,
          encrypted: true,
          remoteDir: "MoteHaloBackups",
        },
      },
      backups: [
        {
          fileName: "motehalo-backup-2026-12-05_18-30-00.enc.zip",
          href: "/dav/MoteHaloBackups/motehalo-backup-2026-12-05_18-30-00.enc.zip",
          encrypted: true,
          sizeBytes: 4096,
          createdAt: 1764930600000,
        },
      ],
    });

    const onRestored = vi.fn();
    render(
      <AppEnvironmentProvider value={env}>
        <WebdavSyncSection onRestored={onRestored} />
      </AppEnvironmentProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("webdav-remote-notice")).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("button", { name: "预览合并" }));

    await waitFor(() => {
      expect(screen.getByRole("dialog", { name: "确认从云端快照恢复" })).toBeTruthy();
      expect(screen.getByText("预计新增 +2")).toBeTruthy();
    });

    // 切换为完整覆盖时在底栏左侧展示警示（不撑高弹窗正文）并更新确认按钮文案，随后切回智能合并
    fireEvent.click(screen.getByLabelText(/完整覆盖/));
    const replaceWarn = screen.getByTestId("webdav-replace-warning");
    expect(replaceWarn.textContent).toContain("当前已选「完整覆盖」");
    expect(screen.getByTestId("webdav-restore-confirm-dialog").contains(replaceWarn)).toBe(false);
    expect(screen.getByRole("button", { name: "确认完整覆盖恢复" })).toBeTruthy();

    fireEvent.click(screen.getByLabelText(/智能合并/));
    expect(screen.queryByTestId("webdav-replace-warning")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "确认智能合并恢复" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("webdav.applyRestore", {
        fileName: "motehalo-backup-2026-12-05_18-30-00.enc.zip",
        mode: "merge",
        passphrase: undefined,
      });
      expect(onRestored).toHaveBeenCalled();
      expect(screen.queryByRole("dialog", { name: "确认从云端快照恢复" })).toBeNull();
    });

    // 展开历史列表并验证二次确认删除
    fireEvent.click(screen.getByText(/远端历史快照/));
    const deleteBtn = await waitFor(() => screen.getByRole("button", { name: "删除" }));

    fireEvent.click(deleteBtn);
    expect(callSpy).not.toHaveBeenCalledWith("webdav.deleteBackup", expect.anything());

    fireEvent.click(screen.getByRole("button", { name: "确认删除" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("webdav.deleteBackup", {
        fileName: "motehalo-backup-2026-12-05_18-30-00.enc.zip",
      });
    });
  });

  it("blocks WebDAV upload and 24h auto-sync until master passphrase is set, then unlocks upload", async () => {
    const { env, callSpy } = createMockEnv({
      snapshot: {
        config: {
          enabled: true,
          autoSync: false,
          url: "https://dav.jianguoyun.com/dav",
          username: "alice@example.com",
          remoteDir: "MoteHaloBackups",
          retentionDays: 30,
          intervalHours: 24,
          hasPassword: true,
          hasSyncPassphrase: false,
        },
        operation: "idle",
        deviceName: "DEV-PC",
      },
      onCall: (method) => {
        if (method === "webdav.uploadNow") {
          return {
            skipped: false,
            fileName: "motehalo-backup-2026-12-05_21-00-00.enc.zip",
            sizeBytes: 2048,
            message: "加密同步上传成功",
          };
        }
        return undefined;
      },
    });

    render(
      <AppEnvironmentProvider value={env}>
        <WebdavSyncSection />
      </AppEnvironmentProvider>,
    );

    const uploadBtn = (await screen.findByTestId("webdav-upload-btn")) as HTMLButtonElement;
    const autoSyncSwitch = screen.getByRole("switch", {
      name: "开启 24 小时后台静默加密同步",
    }) as HTMLButtonElement;

    expect(uploadBtn.disabled).toBe(true);
    expect(autoSyncSwitch.disabled).toBe(true);
    expect(screen.getByTestId("webdav-upload-passphrase-hint")).toBeTruthy();

    // 仅输入空白字符仍不可上传
    fireEvent.change(screen.getByTestId("webdav-sync-pass-input"), {
      target: { value: "   " },
    });
    expect(uploadBtn.disabled).toBe(true);
    fireEvent.click(uploadBtn);
    expect(callSpy).not.toHaveBeenCalledWith("webdav.uploadNow", expect.anything());

    // 填写有效同步主密码后立即解锁上传并携带主密码落盘
    fireEvent.change(screen.getByTestId("webdav-sync-pass-input"), {
      target: { value: "my-master-secret" },
    });
    expect(uploadBtn.disabled).toBe(false);
    expect(autoSyncSwitch.disabled).toBe(false);
    expect(screen.queryByTestId("webdav-upload-passphrase-hint")).toBeNull();

    fireEvent.click(uploadBtn);
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "webdav.updateConfig",
        expect.objectContaining({
          enabled: true,
          syncPassphrase: "my-master-secret",
        }),
      );
      expect(callSpy).toHaveBeenCalledWith("webdav.uploadNow", { force: true });
    });
  });

  it("allows disabling WebDAV even when unsaved draft URL is invalid", async () => {
    const { env, callSpy } = createMockEnv({
      snapshot: {
        config: {
          enabled: true,
          autoSync: false,
          url: "https://dav.jianguoyun.com/dav",
          username: "alice@example.com",
          remoteDir: "MoteHaloBackups",
          retentionDays: 30,
          intervalHours: 24,
          hasPassword: true,
          hasSyncPassphrase: true,
        },
        operation: "idle",
        deviceName: "DEV-PC",
      },
      onCall: (method, params) => {
        if (method === "webdav.updateConfig" && String(params.url ?? "").startsWith("ftp://")) {
          throw new Error("WebDAV 服务地址必须以 https:// 或 http:// 开头");
        }
        return undefined;
      },
    });

    render(
      <AppEnvironmentProvider value={env}>
        <WebdavSyncSection />
      </AppEnvironmentProvider>,
    );

    const urlInput = (await screen.findByTestId("webdav-url-input")) as HTMLInputElement;
    fireEvent.change(urlInput, { target: { value: "ftp://invalid" } });

    const toggle = screen.getByRole("switch", { name: "启用 WebDAV 云端加密同步" });
    fireEvent.click(toggle);

    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "webdav.updateConfig",
        expect.objectContaining({
          enabled: false,
          url: "https://dav.jianguoyun.com/dav",
        }),
      );
      expect(screen.queryByTestId("webdav-url-input")).toBeNull();
    });
  });

  it("uses WCAG high-contrast semantic -text tokens for WebDAV status and warning labels", async () => {
    const { env } = createMockEnv({
      snapshot: {
        config: {
          enabled: true,
          autoSync: false,
          url: "https://dav.jianguoyun.com/dav",
          username: "alice@example.com",
          remoteDir: "MoteHaloBackups",
          retentionDays: 30,
          intervalHours: 24,
          hasPassword: true,
          hasSyncPassphrase: false,
        },
        operation: "idle",
        deviceName: "DEV-PC",
        lastSyncAt: 1764930600000,
        lastSyncStatus: "ok",
        lastUploadFileName: "backup.enc.zip",
      },
    });
    render(
      <AppEnvironmentProvider value={env}>
        <WebdavSyncSection />
      </AppEnvironmentProvider>,
    );

    const passphraseHint = await screen.findByTestId("webdav-upload-passphrase-hint");
    expect(passphraseHint.style.color).toBe("var(--motehalo-warning-text)");
    expect(
      screen.getByText(/请先设置下方「同步加密主密码」/).parentElement?.parentElement?.style.color,
    ).toBe("var(--motehalo-warning-text)");
    expect(screen.getByText("已保存 · SecretVault").style.color).toBe("var(--motehalo-success-text)");
    expect(screen.getByText("上传必填").style.color).toBe("var(--motehalo-warning-text)");
    expect(screen.getByText("成功（backup.enc.zip）").style.color).toBe("var(--motehalo-success-text)");

    fireEvent.change(screen.getByTestId("webdav-url-input"), { target: { value: "ftp://invalid" } });
    expect(screen.getByText(/https:\/\/ 或 http:\/\//).style.color).toBe("var(--motehalo-danger-text)");
  });
});
