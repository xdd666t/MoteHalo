import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Cloud,
  Database,
  HardDrive,
  Palette,
  SlidersHorizontal,
  Terminal,
} from "lucide-react";
import {
  MoteHaloQueryKeys,
  useAppEnvironment,
  useQueryClient,
  useRpcQuery,
  useTraceBool,
  useTraceState,
} from "@motehalo/app-desktop-ipc";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "./locales/zh-CN";
import {
  DefaultAppSettings,
  dispatchUpdaterPrompt,
  normalizeSettingsSnapshot,
  normalizeUpdaterStatus,
  type AppSettings,
  type LogEntry,
  type SettingsSnapshot,
  type UpdaterStatus,
} from "@motehalo/domain";
import {
  MoteHaloSegmentedTabs,
  showMoteHaloToast,
  useMoteHaloTheme,
} from "@motehalo/core-design-system";
import { BackupLocalSection } from "./BackupLocalSection";
import { AppearanceSettingsSection } from "./sections/AppearanceSettingsSection";
import { DiagnosticsSettingsSection } from "./sections/DiagnosticsSettingsSection";
import { GeneralSettingsSection } from "./sections/GeneralSettingsSection";
import { WebdavSyncSection } from "./webdav/WebdavSyncSection";

type SettingsTab = "general" | "appearance" | "backup" | "diagnostics";
type BackupSubTab = "webdav" | "local";

const normalizeSettingsTab = (raw: string): SettingsTab => {
  if (raw === "appearance" || raw === "backup" || raw === "diagnostics") {
    return raw;
  }
  return "general";
};

const normalizeBackupSubTab = (raw: string): BackupSubTab =>
  raw === "local" ? "local" : "webdav";

const EMPTY_LOGS: LogEntry[] = [];
const DIAGNOSTICS_LOG_PARAMS = { limit: 200 } as const;

export const SettingsPage: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const queryClient = useQueryClient();
  const theme = useMoteHaloTheme();
  const [activeTab, setActiveTab] = useTraceState<SettingsTab>(
    OperationTraceKeys.settingsActiveTab,
    normalizeSettingsTab,
  );
  const [snapshot, setSnapshot] = useState<SettingsSnapshot>(() =>
    normalizeSettingsSnapshot({ settings: DefaultAppSettings }),
  );
  const [mirrorDraft, setMirrorDraft] = useState("");
  const [backupSubTab, setBackupSubTab] = useTraceState<BackupSubTab>(
    OperationTraceKeys.settingsBackupSubTab,
    normalizeBackupSubTab,
  );
  const [updaterStatus, setUpdaterStatus] = useState<UpdaterStatus>(() => normalizeUpdaterStatus({}));
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [autoCheckUpdate, setAutoCheckUpdate] = useTraceBool(OperationTraceKeys.updaterAutoCheck);
  const settingsRef = useRef<AppSettings>(DefaultAppSettings);
  const applyAppearanceRef = useRef(theme.applyAppearance);
  applyAppearanceRef.current = theme.applyAppearance;
  const saveSeqRef = useRef(0);
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  settingsRef.current = snapshot.settings;

  const logsQuery = useRpcQuery("diagnostics.queryLogs", DIAGNOSTICS_LOG_PARAMS, {
    enabled: activeTab === "diagnostics",
    staleTime: 0,
    select: (res) => (res.entries as LogEntry[]) ?? [],
  });
  const logs = logsQuery.data ?? EMPTY_LOGS;

  const loadSettings = useCallback(async () => {
    try {
      const raw = await env.backend.call("settings.snapshot", {});
      const norm = normalizeSettingsSnapshot(raw);
      settingsRef.current = norm.settings;
      setSnapshot(norm);
      setMirrorDraft(norm.settings.behavior.downloadMirrorPrefix);
      applyAppearanceRef.current(norm.settings.appearance);
    } catch {
      // 忽略离线首帧异常
    }
  }, [env]);

  useEffect(() => {
    void loadSettings();
    let cancelled = false;
    void env.backend
      .call("updater.status", {})
      .then((raw) => {
        if (!cancelled) setUpdaterStatus(normalizeUpdaterStatus(raw));
      })
      .catch(() => {});
    const unsubStatus = env.backend.subscribe("updater.status", (raw) => {
      setUpdaterStatus(normalizeUpdaterStatus(raw));
    });
    const unsubProgress = env.backend.subscribe("updater.progress", (raw) => {
      setUpdaterStatus(normalizeUpdaterStatus(raw));
    });
    const unsubSettings = env.backend.subscribe("settings.updated", (raw) => {
      const norm = normalizeSettingsSnapshot(raw);
      settingsRef.current = norm.settings;
      setSnapshot(norm);
      setMirrorDraft(norm.settings.behavior.downloadMirrorPrefix);
      applyAppearanceRef.current(norm.settings.appearance);
    });
    // 应用回到前台时刷新系统自启实时状态（如用户在任务管理器修改了启动项）
    const unsubForeground = env.backend.subscribe("host.appForeground", () => {
      void loadSettings();
    });
    return () => {
      cancelled = true;
      if (debounceTimerRef.current) {
        clearTimeout(debounceTimerRef.current);
        debounceTimerRef.current = null;
      }
      unsubStatus();
      unsubProgress();
      unsubSettings();
      unsubForeground();
    };
  }, [env, loadSettings]);

  const handleRestored = useCallback(async () => {
    await env.traceManager.hydrateFromBackend();
    await loadSettings();
  }, [env.traceManager, loadSettings]);

  const openUpdaterModal = (st: UpdaterStatus) => {
    dispatchUpdaterPrompt(
      st,
      () => {
        void env.backend.call("updater.install", {}).catch(() => {});
      },
      {
        onRetry: () => {
          void handleManualCheckUpdate();
        },
        onSkipVersion: (ver) => {
          void env.backend.call("updater.skipVersion", { version: ver }).catch(() => {});
        },
      },
    );
  };

  const handleManualCheckUpdate = async () => {
    if (checkingUpdate) return;
    setCheckingUpdate(true);
    try {
      const raw = await env.backend.call("updater.check", { manual: true });
      const st = normalizeUpdaterStatus(raw);
      setUpdaterStatus(st);
      if (st.hasUpdate || st.readyToInstall) {
        openUpdaterModal(st);
      } else if (st.phase === "Unsupported") {
        showMoteHaloToast(st.message || t("settings:toasts.devModeUpdate"));
      } else if (st.phase === "Failed") {
        showMoteHaloToast(st.message || t("settings:toasts.checkUpdateFailedNetwork"));
      } else {
        showMoteHaloToast(t("settings:toasts.alreadyLatest", { version: st.currentVersion }));
      }
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:toasts.checkUpdateFailed"));
    } finally {
      setCheckingUpdate(false);
    }
  };

  const saveSettings = async (next: AppSettings, toastMsg?: string) => {
    if (debounceTimerRef.current) {
      clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    const prevSettings = settingsRef.current;
    settingsRef.current = next;
    const seq = ++saveSeqRef.current;
    setSnapshot((prev) => ({ ...prev, settings: next }));
    theme.applyAppearance(next.appearance);
    try {
      const raw = await env.backend.call("settings.update", next);
      if (seq === saveSeqRef.current) {
        const norm = normalizeSettingsSnapshot(raw);
        settingsRef.current = norm.settings;
        setSnapshot(norm);
        setMirrorDraft(norm.settings.behavior.downloadMirrorPrefix);
      }
      if (toastMsg) showMoteHaloToast(toastMsg);
    } catch (err) {
      if (seq === saveSeqRef.current) {
        settingsRef.current = prevSettings;
        setSnapshot((prev) => ({ ...prev, settings: prevSettings }));
        theme.applyAppearance(prevSettings.appearance);
      }
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:toasts.saveFailed"));
    }
  };

  const scheduleSaveSettings = (next: AppSettings) => {
    settingsRef.current = next;
    setSnapshot((prev) => ({ ...prev, settings: next }));
    theme.applyAppearance(next.appearance);
    if (debounceTimerRef.current) {
      clearTimeout(debounceTimerRef.current);
    }
    debounceTimerRef.current = setTimeout(() => {
      debounceTimerRef.current = null;
      void saveSettings(settingsRef.current);
    }, 120);
  };

  const handleOpenSystemStartupSettings = () => {
    void env.backend.call("host.openExternal", { url: "ms-settings:startupapps" }).catch((err) => {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:toasts.openStartupSettingsFailed"));
    });
  };

  const handleClearLogs = async () => {
    try {
      await env.backend.call("diagnostics.clearLogs", {});
      queryClient.setQueryData(
        MoteHaloQueryKeys.rpc("diagnostics.queryLogs", DIAGNOSTICS_LOG_PARAMS),
        { entries: [] },
      );
      showMoteHaloToast(t("settings:toasts.logsCleared"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:toasts.clearLogsFailed"));
    }
  };

  const handleCopyLogs = async (text: string) => {
    try {
      await env.backend.call("host.writeClipboard", { text });
      showMoteHaloToast(t("settings:toasts.logsCopied"));
    } catch {
      try {
        await navigator.clipboard.writeText(text);
        showMoteHaloToast(t("settings:toasts.logsCopied"));
      } catch {
        showMoteHaloToast(t("settings:toasts.copyLogsFailed"));
      }
    }
  };

  return (
    <div className="flex w-full flex-col gap-3 px-3.5 pt-2 pb-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <MoteHaloSegmentedTabs
          variant="surface"
          value={activeTab}
          onChange={(next) => {
            setActiveTab(next);
            if (next === "general") {
              void loadSettings();
            }
          }}
          items={[
            { id: "general", label: t("settings:tabs.general"), icon: <SlidersHorizontal size={13} />, testId: "settings-tab-general" },
            { id: "appearance", label: t("settings:tabs.appearance"), icon: <Palette size={13} />, testId: "settings-tab-appearance" },
            { id: "backup", label: t("settings:tabs.backup"), icon: <Database size={13} />, testId: "settings-tab-backup" },
            { id: "diagnostics", label: t("settings:tabs.diagnostics"), icon: <Terminal size={13} />, testId: "settings-tab-diagnostics" },
          ]}
        />
        {activeTab === "backup" && (
          <MoteHaloSegmentedTabs
            variant="surface"
            value={backupSubTab}
            onChange={setBackupSubTab}
            items={[
              {
                id: "webdav",
                label: t("settings:tabs.webdav"),
                icon: <Cloud size={14} />,
                testId: "backup-subtab-webdav",
              },
              {
                id: "local",
                label: t("settings:tabs.local"),
                icon: <HardDrive size={14} />,
                testId: "backup-subtab-local",
              },
            ]}
          />
        )}
      </div>

      {activeTab === "general" && (
        <GeneralSettingsSection
          snapshot={snapshot}
          updaterStatus={updaterStatus}
          checkingUpdate={checkingUpdate}
          autoCheckUpdate={autoCheckUpdate}
          mirrorDraft={mirrorDraft}
          onChangeMirrorDraft={setMirrorDraft}
          onSaveSettings={saveSettings}
          onToggleAutoCheckUpdate={(v) => {
            setAutoCheckUpdate(v);
            showMoteHaloToast(v ? t("settings:toasts.autoCheckEnabled") : t("settings:toasts.autoCheckDisabled"));
          }}
          onManualCheckUpdate={handleManualCheckUpdate}
          onOpenUpdaterModal={openUpdaterModal}
          onInstallUpdate={() => void env.backend.call("updater.install", {}).catch(() => {})}
          onOpenSystemStartupSettings={handleOpenSystemStartupSettings}
        />
      )}

      {activeTab === "appearance" && (
        <AppearanceSettingsSection
          settings={snapshot.settings}
          onSaveSettings={saveSettings}
          onScheduleSaveSettings={scheduleSaveSettings}
        />
      )}

      {activeTab === "backup" &&
        (backupSubTab === "webdav" ? (
          <WebdavSyncSection onRestored={handleRestored} />
        ) : (
          <BackupLocalSection
            dataDir={snapshot.dataDir}
            enginesDir={snapshot.enginesDir}
            backupsDir={snapshot.backupsDir}
            onRestored={handleRestored}
          />
        ))}

      {activeTab === "diagnostics" && (
        <DiagnosticsSettingsSection
          logs={logs}
          refreshing={logsQuery.isFetching}
          onRefresh={() => void logsQuery.refetch()}
          onClear={handleClearLogs}
          onCopyText={handleCopyLogs}
        />
      )}
    </div>
  );
};
