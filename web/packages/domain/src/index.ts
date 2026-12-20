// 纯无头共享领域契约与快照模型（严禁导入 react / react-dom / fe-smart-dialog，严禁堆放单模块私有 DTO）。

export type ThemeMode = "system" | "light" | "dark";
export type AppLocale = "zh-CN" | "en-US";

export interface AppearanceSettings {
  readonly themeMode: ThemeMode;
  readonly accentColor: string;
  readonly fontSize: 14 | 16 | 18;
  readonly uiScale: number;
}

export interface BehaviorSettings {
  readonly closeToTray: boolean;
  readonly openAtLogin: boolean;
  readonly startMinimizedToTray: boolean;
  readonly hideDockIcon?: boolean;
  readonly downloadMirrorPrefix: string;
}

export type StartupStatusState =
  | "enabled"
  | "disabled"
  | "blocked_by_system"
  | "stale_path"
  | "unsupported";

export interface StartupStatus {
  readonly state: StartupStatusState;
  readonly enabled: boolean;
  readonly registeredPath?: string;
  readonly currentExePath?: string;
  readonly detail?: string;
}

export interface AppSettings {
  readonly locale?: AppLocale;
  readonly appearance: AppearanceSettings;
  readonly behavior: BehaviorSettings;
}

export interface SettingsSnapshot {
  readonly settings: AppSettings;
  readonly startup: StartupStatus;
  readonly dataDir: string;
  readonly enginesDir: string;
  readonly backupsDir: string;
  readonly appVersion: string;
  readonly hostOs?: string;
  readonly nativeReady: boolean;
}

export interface BackupPreviewResult {
  readonly path: string;
  readonly fileName: string;
  readonly sizeBytes: number;
  readonly encrypted: boolean;
  readonly needsPassword: boolean;
  readonly format: string;
  readonly version: string;
  readonly exportedAt: string;
  readonly hasSettings: boolean;
  readonly hasTaskbarConfig?: boolean;
  readonly accountCount: number;
  readonly hostsProfileCount?: number;
  readonly freebiesTaskCount?: number;
  readonly freebiesKeyCount?: number;
  readonly traceKeyCount?: number;
}

export interface LogEntry {
  readonly id: number;
  readonly timestamp: number;
  readonly level: string;
  readonly scope: string;
  readonly message: string;
}

export const DefaultAppSettings: AppSettings = {
  locale: "zh-CN",
  appearance: {
    themeMode: "system",
    accentColor: "#2563EB",
    fontSize: 14,
    uiScale: 100,
  },
  behavior: {
    closeToTray: true,
    openAtLogin: false,
    startMinimizedToTray: true,
    hideDockIcon: false,
    downloadMirrorPrefix: "",
  },
};

function normalizeStartupStatus(
  raw: unknown,
  nativeReady: boolean,
  openAtLogin: boolean,
): StartupStatus {
  if (raw && typeof raw === "object") {
    const st = raw as Partial<StartupStatus>;
    const validState =
      st.state === "enabled" ||
      st.state === "disabled" ||
      st.state === "blocked_by_system" ||
      st.state === "stale_path" ||
      st.state === "unsupported"
        ? st.state
        : nativeReady
          ? openAtLogin
            ? "enabled"
            : "disabled"
          : "unsupported";
    return {
      state: validState,
      enabled: typeof st.enabled === "boolean" ? st.enabled : validState === "enabled",
      registeredPath: typeof st.registeredPath === "string" && st.registeredPath ? st.registeredPath : undefined,
      currentExePath: typeof st.currentExePath === "string" && st.currentExePath ? st.currentExePath : undefined,
      detail: typeof st.detail === "string" && st.detail ? st.detail : undefined,
    };
  }
  return {
    state: nativeReady ? (openAtLogin ? "enabled" : "disabled") : "unsupported",
    enabled: nativeReady ? openAtLogin : false,
  };
}

export function normalizeSettingsSnapshot(raw: unknown): SettingsSnapshot {
  const obj = (raw && typeof raw === "object" ? raw : {}) as Partial<SettingsSnapshot>;
  const s = (obj.settings && typeof obj.settings === "object" ? obj.settings : {}) as Partial<AppSettings>;
  const app = s.appearance ?? DefaultAppSettings.appearance;
  const beh = s.behavior ?? DefaultAppSettings.behavior;
  const nativeReady = Boolean(obj.nativeReady);
  const openAtLogin = typeof beh.openAtLogin === "boolean" ? beh.openAtLogin : false;
  return {
    settings: {
      locale: s.locale === "en-US" ? "en-US" : "zh-CN",
      appearance: {
        themeMode: app.themeMode === "light" || app.themeMode === "dark" ? app.themeMode : "system",
        accentColor: typeof app.accentColor === "string" && app.accentColor.startsWith("#") ? app.accentColor : "#2563EB",
        fontSize: app.fontSize === 16 || app.fontSize === 18 ? app.fontSize : 14,
        uiScale: typeof app.uiScale === "number" && app.uiScale >= 85 && app.uiScale <= 130 ? app.uiScale : 100,
      },
      behavior: {
        closeToTray: typeof beh.closeToTray === "boolean" ? beh.closeToTray : true,
        openAtLogin,
        startMinimizedToTray: typeof beh.startMinimizedToTray === "boolean" ? beh.startMinimizedToTray : true,
        hideDockIcon: typeof beh.hideDockIcon === "boolean" ? beh.hideDockIcon : false,
        downloadMirrorPrefix: typeof beh.downloadMirrorPrefix === "string" ? beh.downloadMirrorPrefix : "",
      },
    },
    startup: normalizeStartupStatus(obj.startup, nativeReady, openAtLogin),
    dataDir: typeof obj.dataDir === "string" ? obj.dataDir : "",
    enginesDir: typeof obj.enginesDir === "string" ? obj.enginesDir : "",
    backupsDir: typeof obj.backupsDir === "string" ? obj.backupsDir : "",
    appVersion: typeof obj.appVersion === "string" ? obj.appVersion : "0.1.0",
    hostOs: typeof obj.hostOs === "string" ? obj.hostOs : undefined,
    nativeReady,
  };
}

export * from "./updater/UpdatePromptContracts";
export * from "./updater/UpdaterController";
export * from "./webdav";
