// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEnvironmentProvider, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloThemeProvider } from "@motehalo/core-design-system";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import { SettingsPage } from "../SettingsPage";

afterEach(() => {
  cleanup();
});

interface MockSettingsOptions {
  initialTrace?: Record<string, string>;
  nativeReady?: boolean;
  openAtLogin?: boolean;
  startMinimizedToTray?: boolean;
  startup?: Record<string, unknown>;
}

function createSettingsMockEnv(opts: MockSettingsOptions = {}) {
  const traceMap = new Map<string, string>(Object.entries(opts.initialTrace ?? {}));
  const listeners = new Set<() => void>();
  const nativeReady = opts.nativeReady ?? true;
  const openAtLogin = opts.openAtLogin ?? false;
  const startMinimizedToTray = opts.startMinimizedToTray ?? true;

  const buildSnapshot = (override?: Record<string, unknown>) => ({
    appVersion: "0.2.0",
    nativeReady,
    dataDir: "C:\\Users\\test\\AppData\\Local\\MoteHalo",
    enginesDir: "C:\\Users\\test\\AppData\\Local\\MoteHalo\\engines",
    backupsDir: "C:\\Users\\test\\AppData\\Local\\MoteHalo\\backups",
    startup: opts.startup ?? {
      state: nativeReady ? (openAtLogin ? "enabled" : "disabled") : "unsupported",
      enabled: nativeReady ? openAtLogin : false,
      currentExePath: "D:\\MySoftware\\Tool\\MoteHalo\\MoteHalo.exe",
    },
    settings: {
      appearance: { themeMode: "light", accentColor: "#2563EB", fontSize: 14, uiScale: 100 },
      behavior: {
        closeToTray: true,
        openAtLogin,
        startMinimizedToTray,
        downloadMirrorPrefix: "",
      },
    },
    ...override,
  });

  let currentSnap = buildSnapshot();

  const callSpy = vi.fn(async (method: string, params?: Record<string, unknown>) => {
    switch (method) {
      case "settings.snapshot":
        return currentSnap;
      case "settings.update": {
        const nextBehavior = ((params?.behavior as Record<string, unknown>) ?? {});
        const nextOpen = Boolean(nextBehavior.openAtLogin);
        currentSnap = buildSnapshot({
          startup: {
            state: nextOpen ? "enabled" : "disabled",
            enabled: nextOpen,
            registeredPath: nextOpen ? "D:\\MySoftware\\Tool\\MoteHalo\\MoteHalo.exe" : undefined,
            currentExePath: "D:\\MySoftware\\Tool\\MoteHalo\\MoteHalo.exe",
          },
          settings: params as typeof currentSnap.settings,
        });
        return currentSnap;
      }
      case "updater.status":
        return { currentVersion: "0.2.0", phase: "Idle", updateEnabled: false };
      case "host.automationInfo":
        return {
          cliPath: "D:\\MySoftware\\Tool\\MoteHalo\\motehalo-cli.exe",
          cliDetected: true,
          dataDir: "C:\\Users\\test\\AppData\\Local\\MoteHalo",
          mcpConfigJson: JSON.stringify(
            {
              mcpServers: {
                motehalo: {
                  command: "D:\\MySoftware\\Tool\\MoteHalo\\motehalo-cli.exe",
                  args: ["mcp", "serve"],
                },
              },
            },
            null,
            2,
          ),
          doctorCommand: '"D:\\MySoftware\\Tool\\MoteHalo\\motehalo-cli.exe" doctor --json',
        };
      case "diagnostics.queryLogs":
        return {
          entries: [
            { id: 1, timestamp: 1700000000000, level: "INFO", scope: "runtime", message: "MoteHalo 启动完成" },
            { id: 2, timestamp: 1700000001000, level: "ERROR", scope: "updater", message: "拉取更新超时" },
            { id: 3, timestamp: 1700000002000, level: "DEBUG", scope: "proxy", message: "代理探活调试详情" },
          ],
        };
      case "webdav.snapshot":
        return {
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
        };
      default:
        return {};
    }
  });

  const topicListeners = new Map<string, Set<(payload: unknown) => void>>();
  const env = {
    backend: {
      call: callSpy,
      subscribe: vi.fn((topic: string, handler: (payload: unknown) => void) => {
        if (!topicListeners.has(topic)) topicListeners.set(topic, new Set());
        topicListeners.get(topic)!.add(handler);
        return () => {
          topicListeners.get(topic)?.delete(handler);
        };
      }),
    },
    traceManager: {
      get: (key: string) => traceMap.get(key) ?? "",
      set: (key: string, value: string) => {
        traceMap.set(key, value);
        listeners.forEach((fn) => fn());
      },
      subscribe: (fn: () => void) => {
        listeners.add(fn);
        return () => {
          listeners.delete(fn);
        };
      },
    },
  } as unknown as AppEnvironment;

  const emitTopic = (topic: string, payload: unknown) => {
    topicListeners.get(topic)?.forEach((fn) => fn(payload));
  };

  return { env, callSpy, emitTopic, buildSnapshot };
}

describe("SettingsPage redesigned tabs and startup controls", () => {
  it("defaults to General as the first tab and migrates legacy behavior tab trace", async () => {
    const { env } = createSettingsMockEnv({
      initialTrace: { [OperationTraceKeys.settingsActiveTab]: "behavior" },
    });

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    const tabs = screen.getAllByRole("tab");
    expect(tabs.map((el) => el.textContent?.trim())).toEqual(["常规", "外观", "数据与备份", "诊断"]);
    expect(screen.getByTestId("settings-tab-general").getAttribute("aria-selected")).toBe("true");
    expect(await screen.findByTestId("settings-general-section")).toBeTruthy();
  });

  it("conditionally reveals start-minimized switch when openAtLogin is enabled", async () => {
    const { env, callSpy } = createSettingsMockEnv({ openAtLogin: false });

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("startup-status-badge").textContent).toContain("未开启");
    });
    expect(screen.queryByTestId("startup-silent-row")).toBeNull();

    fireEvent.click(screen.getByRole("switch", { name: "开机自启" }));

    await waitFor(() => {
      expect(screen.getByTestId("startup-status-badge").textContent).toContain("已生效");
      expect(screen.getByTestId("startup-silent-row")).toBeTruthy();
    });

    fireEvent.click(screen.getByRole("switch", { name: "启动后静默驻留托盘" }));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "settings.update",
        expect.objectContaining({
          behavior: expect.objectContaining({
            openAtLogin: true,
            startMinimizedToTray: false,
          }),
        }),
      );
    });
  });

  it("shows stale path banner and repairs startup path on click", async () => {
    const { env, callSpy } = createSettingsMockEnv({
      openAtLogin: false,
      startup: {
        state: "stale_path",
        enabled: false,
        registeredPath: "C:\\OldDir\\MoteHalo.exe",
        currentExePath: "D:\\MySoftware\\Tool\\MoteHalo\\MoteHalo.exe",
      },
    });

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    expect(await screen.findByTestId("startup-stale-banner")).toBeTruthy();
    expect(screen.getByTestId("startup-status-badge").textContent).toContain("路径已变更");

    fireEvent.click(screen.getByTestId("startup-repair-btn"));

    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "settings.update",
        expect.objectContaining({
          behavior: expect.objectContaining({ openAtLogin: true }),
        }),
      );
      expect(screen.getByTestId("startup-status-badge").textContent).toContain("已生效");
    });
  });

  it("shows system-blocked banner and opens Windows startup settings", async () => {
    const { env, callSpy } = createSettingsMockEnv({
      openAtLogin: false,
      startup: {
        state: "blocked_by_system",
        enabled: false,
        registeredPath: "D:\\MySoftware\\Tool\\MoteHalo\\MoteHalo.exe",
        currentExePath: "D:\\MySoftware\\Tool\\MoteHalo\\MoteHalo.exe",
      },
    });

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    expect(await screen.findByTestId("startup-blocked-banner")).toBeTruthy();
    fireEvent.click(screen.getByTestId("startup-open-system-btn"));

    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith("host.openExternal", { url: "ms-settings:startupapps" });
    });
  });

  it("places WebDAV alone on the left tab and local backup sections on the right tab", async () => {
    const { env } = createSettingsMockEnv();

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    fireEvent.click(screen.getByTestId("settings-tab-backup"));

    const webdavTab = await screen.findByTestId("backup-subtab-webdav");
    const localTab = screen.getByTestId("backup-subtab-local");

    expect(webdavTab.getAttribute("aria-selected")).toBe("true");
    expect(localTab.getAttribute("aria-selected")).toBe("false");
    expect(await screen.findByText("WebDAV 云端加密同步")).toBeTruthy();
    expect(await screen.findByTestId("webdav-url-input")).toBeTruthy();
    expect(screen.queryByTestId("settings-local-backup-section")).toBeNull();
    expect(screen.queryByText("本地数据目录")).toBeNull();

    fireEvent.click(localTab);

    await waitFor(() => {
      expect(localTab.getAttribute("aria-selected")).toBe("true");
      expect(screen.queryByText("WebDAV 云端加密同步")).toBeNull();
      expect(screen.getByTestId("settings-local-backup-section")).toBeTruthy();
      expect(screen.getByText("本地数据目录")).toBeTruthy();
      expect(screen.getByText("加密备份与离线解密器")).toBeTruthy();
      expect(screen.getByText("导入与恢复备份（恢复前强制校验预览）")).toBeTruthy();
    });

    fireEvent.click(webdavTab);
    await waitFor(() => {
      expect(screen.getByText("WebDAV 云端加密同步")).toBeTruthy();
      expect(screen.queryByTestId("settings-local-backup-section")).toBeNull();
    });
  });

  it("syncs appearance theme mode when settings.updated is broadcast externally", async () => {
    const { env, emitTopic } = createSettingsMockEnv();

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    fireEvent.click(screen.getByTestId("settings-tab-appearance"));

    await waitFor(() => {
      expect(screen.getByTestId("theme-mode-light").style.border).toContain("var(--motehalo-accent-ring)");
    });

    emitTopic("settings.updated", {
      appVersion: "0.2.0",
      nativeReady: true,
      dataDir: "C:\\Users\\test\\AppData\\Local\\MoteHalo",
      enginesDir: "C:\\Users\\test\\AppData\\Local\\MoteHalo\\engines",
      backupsDir: "C:\\Users\\test\\AppData\\Local\\MoteHalo\\backups",
      settings: {
        appearance: { themeMode: "dark", accentColor: "#2563EB", fontSize: 14, uiScale: 100 },
        behavior: { closeToTray: true, openAtLogin: false, startMinimizedToTray: true, downloadMirrorPrefix: "" },
      },
    });

    await waitFor(() => {
      expect(screen.getByTestId("theme-mode-dark").style.border).toContain("var(--motehalo-accent-ring)");
      expect(screen.getByTestId("theme-mode-light").style.border).not.toContain("var(--motehalo-accent-ring)");
    });
  });

  it("filters diagnostic logs by level", async () => {
    const { env } = createSettingsMockEnv();

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    fireEvent.click(screen.getByTestId("settings-tab-diagnostics"));
    expect(await screen.findByText("MoteHalo 启动完成")).toBeTruthy();
    expect(screen.getByText("拉取更新超时")).toBeTruthy();
    expect(screen.getByTestId("diagnostics-log-level-info").style.color).toBe("var(--motehalo-accent-text)");
    expect(screen.getByTestId("diagnostics-log-level-error").style.color).toBe("var(--motehalo-danger-text)");

    fireEvent.click(screen.getByTestId("diagnostics-level-error"));
    await waitFor(() => {
      expect(screen.queryByText("MoteHalo 启动完成")).toBeNull();
      expect(screen.queryByText("代理探活调试详情")).toBeNull();
      expect(screen.getByText("拉取更新超时")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("diagnostics-level-debug"));
    await waitFor(() => {
      expect(screen.queryByText("MoteHalo 启动完成")).toBeNull();
      expect(screen.queryByText("拉取更新超时")).toBeNull();
      expect(screen.getByText("代理探活调试详情")).toBeTruthy();
    });
  });

  it("positions 100% scale tick mathematically and middle-truncates local backup paths", async () => {
    const { env, callSpy, buildSnapshot } = createSettingsMockEnv();
    callSpy.mockImplementation(async (method: string) => {
      if (method === "settings.snapshot") {
        return buildSnapshot({
          dataDir: "C:\\Users\\Administrator\\AppData\\Roaming\\MoteHalo\\data",
          enginesDir: "C:\\Users\\Administrator\\AppData\\Roaming\\MoteHalo\\engines",
          backupsDir: "C:\\Users\\Administrator\\AppData\\Roaming\\MoteHalo\\backups",
        });
      }
      if (method === "updater.status") return { currentVersion: "0.2.0", phase: "Idle", updateEnabled: false };
      return {};
    });

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    fireEvent.click(screen.getByTestId("settings-tab-appearance"));
    const tick = await screen.findByTestId("appearance-scale-standard-tick");
    expect(parseFloat(tick.style.left)).toBeCloseTo(((100 - 90) / (125 - 90)) * 100, 2);

    fireEvent.click(screen.getByTestId("settings-tab-backup"));
    fireEvent.click(await screen.findByTestId("backup-subtab-local"));
    const dataEl = await screen.findByTestId("local-backup-dir-data");
    const backupsEl = screen.getByTestId("local-backup-dir-backups");
    expect(dataEl.textContent).toContain("C:\\Users\\");
    expect(dataEl.textContent).toContain("…\\data");
    expect(backupsEl.textContent).toContain("…\\backups");
    expect(dataEl.getAttribute("title")).toBe("C:\\Users\\Administrator\\AppData\\Roaming\\MoteHalo\\data");
  });

  it("keeps encrypted backup password input open for retry when wrong password is entered", async () => {
    const { env, callSpy, buildSnapshot } = createSettingsMockEnv();
    callSpy.mockImplementation(async (method: string, params?: Record<string, unknown>) => {
      if (method === "settings.snapshot") {
        return buildSnapshot({
          dataDir: "C:\\MoteHalo",
          enginesDir: "C:\\MoteHalo\\engines",
          backupsDir: "C:\\MoteHalo\\backups",
        });
      }
      if (method === "updater.status") return { currentVersion: "0.2.0", phase: "Idle", updateEnabled: false };
      if (method === "settings.previewBackup") {
        if (!params?.passphrase) {
          return {
            path: "C:\\MoteHalo\\backups\\sample.motehalo.enc.json",
            fileName: "sample.motehalo.enc.json",
            sizeBytes: 1024,
            encrypted: true,
            needsPassword: true,
            format: "motehalo-encrypted-backup-v1",
            hasSettings: false,
            accountCount: 0,
          };
        }
        if (params.passphrase === "wrong") {
          throw new Error("主密码错误或密文已损坏，解密失败");
        }
        return {
          path: "C:\\MoteHalo\\backups\\sample.motehalo.enc.json",
          fileName: "sample.motehalo.enc.json",
          sizeBytes: 1024,
          encrypted: true,
          needsPassword: false,
          format: "motehalo-encrypted-backup-v1",
          hasSettings: true,
          accountCount: 2,
        };
      }
      return {};
    });

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    fireEvent.click(screen.getByTestId("settings-tab-backup"));
    fireEvent.click(await screen.findByTestId("backup-subtab-local"));

    const pathInput = screen.getByPlaceholderText(/\.enc\.json/);
    fireEvent.change(pathInput, { target: { value: "C:\\MoteHalo\\backups\\sample.motehalo.enc.json" } });
    fireEvent.click(screen.getByText("校验预览"));

    const pwdInput = await screen.findByPlaceholderText(/解密预览/);
    fireEvent.change(pwdInput, { target: { value: "wrong" } });
    fireEvent.click(screen.getByText("验证解密"));

    await waitFor(() => {
      expect(screen.getByText("主密码错误或密文已损坏，解密失败")).toBeTruthy();
      expect(screen.getByPlaceholderText(/解密预览/)).toBeTruthy();
    });

    fireEvent.change(screen.getByPlaceholderText(/解密预览/), { target: { value: "correct" } });
    fireEvent.click(screen.getByText("验证解密"));

    await waitFor(() => {
      expect(screen.getByText("已解密验证")).toBeTruthy();
    });
  });

  it("renders CLI & local MCP card and copies MCP JSON via host clipboard RPC", async () => {
    const { env, callSpy } = createSettingsMockEnv();

    render(
      <MoteHaloThemeProvider>
        <AppEnvironmentProvider value={env}>
          <SettingsPage />
        </AppEnvironmentProvider>
      </MoteHaloThemeProvider>,
    );

    expect(await screen.findByTestId("settings-mcp-card")).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByText("motehalo-cli 已就绪")).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId("settings-copy-mcp-btn"));
    await waitFor(() => {
      expect(callSpy).toHaveBeenCalledWith(
        "host.writeClipboard",
        expect.objectContaining({ text: expect.stringContaining('"mcpServers"') }),
      );
    });
  });
});
