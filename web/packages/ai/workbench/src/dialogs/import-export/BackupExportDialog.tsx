import React, { useEffect, useRef, useState } from "react";
import { Archive, ShieldCheck } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloDialogFrame, MoteHaloSegmentedTabs, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AITraceKeys,
  DefaultGlobalAISettings,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  useAIStore,
  type AutoBackupEntry,
} from "@motehalo/ai-sdk";
import { BackupExportTab, BackupHistoryTab, type ExportMode } from "./BackupExportTabs";

export interface BackupExportDialogProps {
  readonly open: boolean;
  readonly initialTab?: "export" | "backups";
  readonly platform?: string;
  readonly accountIds?: readonly string[];
  readonly singleAccountLabel?: string;
  readonly onClose: () => void;
}

function normalizeBackupFormat(fmt: string | undefined): "vault" | "encrypted" {
  return fmt === "encrypted" ? "encrypted" : "vault";
}

export const BackupExportDialog: React.FC<BackupExportDialogProps> = ({
  open,
  initialTab,
  platform: initialPlatform,
  accountIds,
  singleAccountLabel,
  onClose,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const overview = useAIStore((s) => s.overview);
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const loadOverview = useAIStore((s) => s.loadOverview);
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const globalSettings = overview?.globalSettings ?? DefaultGlobalAISettings;
  const autoBackupSettings = globalSettings.autoBackup;
  const plugins = getAllAIPlatformPlugins();

  const normalizeBackupTab = (raw: string | undefined): "export" | "backups" =>
    raw === "backups" ? "backups" : "export";
  const normalizeExportMode = (raw: string | undefined): ExportMode =>
    raw === "cockpit_json" ? "cockpit_json" : "encrypted";

  const [tab, setTabState] = useState<"export" | "backups">(() =>
    initialTab ?? normalizeBackupTab(env.traceManager?.get(AITraceKeys.aiBackupDialogActiveTab)),
  );
  const setTab = (next: "export" | "backups") => {
    setTabState(next);
    setErrorText("");
    env.traceManager?.set(AITraceKeys.aiBackupDialogActiveTab, next);
  };
  const [mode, setModeState] = useState<ExportMode>(() =>
    normalizeExportMode(env.traceManager?.get(AITraceKeys.aiBackupExportMode)),
  );
  const setMode = (next: ExportMode) => {
    setModeState(next);
    env.traceManager?.set(AITraceKeys.aiBackupExportMode, next);
  };
  const [platform, setPlatform] = useState<string>(initialPlatform || "all");
  const [passphrase, setPassphrase] = useState("");
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [cockpitRiskAck, setCockpitRiskAck] = useState(false);
  const [backupPassphrase, setBackupPassphrase] = useState("");
  const [showBackupPassphrase, setShowBackupPassphrase] = useState(false);
  const [activeAction, setActiveAction] = useState<null | "save_file" | "create_backup" | "restore_backup">(null);
  const [copied, setCopied] = useState(false);
  const [errorText, setErrorText] = useState("");
  const copyingRef = useRef(false);
  const copiedTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const [backupDir, setBackupDir] = useState("");
  const [backups, setBackups] = useState<readonly AutoBackupEntry[]>([]);
  const [abEnabled, setAbEnabled] = useState(autoBackupSettings.enabled);
  const [abInterval, setAbInterval] = useState(autoBackupSettings.intervalHours);
  const [abRetDays, setAbRetDays] = useState(autoBackupSettings.retentionDays);
  const [abMaxCount, setAbMaxCount] = useState(autoBackupSettings.maxCount);
  const [abFormat, setAbFormat] = useState<"vault" | "encrypted">(normalizeBackupFormat(autoBackupSettings.format));
  const [restoreConfirm, setRestoreConfirm] = useState<AutoBackupEntry | null>(null);

  const loadBackups = async () => {
    try {
      const res = await env.backend.call("ai.listBackups", {});
      setBackupDir(res.backupDir || "");
      setBackups(res.items ?? []);
    } catch {
      // ignore
    }
  };

  const clearCopiedState = () => {
    if (copiedTimerRef.current) {
      clearTimeout(copiedTimerRef.current);
      copiedTimerRef.current = null;
    }
    setCopied(false);
  };

  useEffect(() => () => { if (copiedTimerRef.current) clearTimeout(copiedTimerRef.current); }, []);

  useEffect(() => {
    if (!open) return;
    setTabState(initialTab ?? normalizeBackupTab(env.traceManager?.get(AITraceKeys.aiBackupDialogActiveTab)));
    setModeState(normalizeExportMode(env.traceManager?.get(AITraceKeys.aiBackupExportMode)));
    setPlatform(initialPlatform || "all");
    setPassphrase("");
    setShowPassphrase(false);
    setCockpitRiskAck(false);
    setBackupPassphrase("");
    setShowBackupPassphrase(false);
    clearCopiedState();
    setErrorText("");
    setRestoreConfirm(null);
    setAbEnabled(autoBackupSettings.enabled);
    setAbInterval(autoBackupSettings.intervalHours);
    setAbRetDays(autoBackupSettings.retentionDays);
    setAbMaxCount(autoBackupSettings.maxCount);
    setAbFormat(normalizeBackupFormat(autoBackupSettings.format));
    void loadBackups();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialTab, initialPlatform]);

  const scopedIds = accountIds && accountIds.length > 0 ? accountIds : undefined;
  const isSingleAccount = Boolean(singleAccountLabel && scopedIds?.length === 1);

  const validateExport = (): string | null => {
    if (mode === "encrypted" && passphrase.trim().length < 6) return t("aiWorkbench:backup.errPassphraseLen");
    if (mode === "cockpit_json" && !cockpitRiskAck) return t("aiWorkbench:backup.errCockpitAck");
    return null;
  };

  const writeClipboardText = async (text: string): Promise<void> => {
    try {
      await env.backend.call("host.writeClipboard", { text });
      return;
    } catch {
      if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
        return;
      }
      throw new Error(t("aiWorkbench:backup.errClipboard"));
    }
  };

  const handleExport = async (toFile: boolean) => {
    const err = validateExport();
    if (err) {
      setErrorText(err);
      return;
    }
    if (!toFile) {
      if (copyingRef.current) return;
      copyingRef.current = true;
    } else {
      if (activeAction === "save_file") return;
      setActiveAction("save_file");
    }
    setErrorText("");
    try {
      let savePath: string | undefined;
      if (toFile) {
        const now = new Date();
        const pad = (n: number) => String(n).padStart(2, "0");
        const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}_${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
        const defName =
          mode === "encrypted"
            ? `motehalo_ai_encrypted_${stamp}.json`
            : `cockpit_${platform === "all" ? "all" : platform}_${stamp}.json`;
        const picked = await env.backend.call("host.pickSavePath", {
          title: t("aiWorkbench:backup.savePickerTitle"),
          defaultName: defName,
          extensions: ["json"],
        });
        if (!picked?.path) return;
        savePath = picked.path;
      }

      const res = await env.backend.call("ai.exportData", {
        mode,
        platform: platform === "all" ? undefined : platform,
        accountIds: scopedIds ? [...scopedIds] : undefined,
        passphrase: mode === "encrypted" ? passphrase.trim() : undefined,
        savePath,
        stripPersonalMeta: isSingleAccount,
      });

      if (!toFile) {
        if (!res.content) throw new Error(t("aiWorkbench:backup.errNoContent"));
        await writeClipboardText(res.content);
        if (copiedTimerRef.current) clearTimeout(copiedTimerRef.current);
        setCopied(true);
        copiedTimerRef.current = setTimeout(() => {
          setCopied(false);
          copiedTimerRef.current = null;
        }, 2200);
        showMoteHaloToast(
          mode === "encrypted"
            ? t("aiWorkbench:backup.copiedEncryptedToast", { count: res.accountCount })
            : t("aiWorkbench:backup.copiedPlainToast", { count: res.accountCount }),
        );
      } else if (res.savedPath) {
        const decHint = res.decryptorPath ? t("aiWorkbench:backup.decryptorSuffix") : "";
        showMoteHaloToast(t("aiWorkbench:backup.exportedPathToast", { count: res.accountCount, path: res.savedPath, hint: decHint }));
      } else {
        showMoteHaloToast(t("aiWorkbench:backup.exportedCountToast", { count: res.accountCount }));
      }
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : t("aiWorkbench:backup.exportFailedErr"));
    } finally {
      if (!toFile) copyingRef.current = false;
      else setActiveAction((cur) => (cur === "save_file" ? null : cur));
    }
  };

  const handleCreateManagedBackup = async () => {
    if (abFormat === "encrypted" && backupPassphrase.trim().length < 6) {
      setErrorText(t("aiWorkbench:backup.errBackupPassphraseLen"));
      return;
    }
    setErrorText("");
    setActiveAction("create_backup");
    try {
      await env.backend.call("ai.createBackup", {
        format: abFormat,
        passphrase: abFormat === "encrypted" ? backupPassphrase.trim() : undefined,
      });
      await loadBackups();
      showMoteHaloToast(t("aiWorkbench:backup.backupCreatedToast"));
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : t("aiWorkbench:backup.createBackupFailedErr"));
    } finally {
      setActiveAction((cur) => (cur === "create_backup" ? null : cur));
    }
  };

  const handleRestoreEntry = async (entry: AutoBackupEntry) => {
    setActiveAction("restore_backup");
    try {
      const prev = await env.backend.call("ai.previewImport", { filePaths: [entry.filePath] });
      if (prev.needsPassphrase) {
        setErrorText(t("aiWorkbench:backup.errEncryptedRestore"));
        return;
      }
      await env.backend.call("ai.commitImport", {
        previewId: prev.previewId,
        importGroups: true,
        refreshAfter: true,
      });
      await loadOverview();
      if (initialPlatform && initialPlatform !== "all") await loadPlatform(initialPlatform);
      setRestoreConfirm(null);
      showMoteHaloToast(t("aiWorkbench:backup.restoredToast"));
      onClose();
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : t("aiWorkbench:backup.restoreFailedErr"));
    } finally {
      setActiveAction((cur) => (cur === "restore_backup" ? null : cur));
    }
  };

  const singlePlatformLabel =
    platform === "all" ? t("aiWorkbench:backup.allPlatforms") : (getAIPlatformPlugin(platform)?.displayName ?? platform);

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={isSingleAccount ? t("aiWorkbench:backup.titleSingle") : t("aiWorkbench:backup.titleAll")}
      maxWidth="min(570px, 94vw)"
      fixedHeight={isSingleAccount ? undefined : "460px"}
      scrollResetKey={tab}
      testId="ai-backup-export-dialog"
      headerExtra={
        !isSingleAccount ? (
          <MoteHaloSegmentedTabs
            variant="subtle"
            size="sm"
            value={tab}
            onChange={setTab}
            items={[
              { id: "export", label: t("aiWorkbench:backup.tabExport"), icon: <ShieldCheck size={12} />, testId: "backup-tab-export" },
              { id: "backups", label: t("aiWorkbench:backup.tabBackups", { count: backups.length }), icon: <Archive size={12} />, testId: "backup-tab-list" },
            ]}
          />
        ) : undefined
      }
    >
      <div className="flex min-h-full flex-col gap-3.5">
        {(isSingleAccount || tab === "export") && (
          <BackupExportTab
            isSingleAccount={isSingleAccount}
            singleAccountLabel={singleAccountLabel}
            singlePlatformLabel={singlePlatformLabel}
            scopedIds={scopedIds}
            platform={platform}
            plugins={plugins}
            mode={mode}
            passphrase={passphrase}
            showPassphrase={showPassphrase}
            cockpitRiskAck={cockpitRiskAck}
            savingFile={activeAction === "save_file"}
            copied={copied}
            errorText={errorText}
            onChangePlatform={setPlatform}
            onSelectMode={(m) => {
              setMode(m);
              setCockpitRiskAck(false);
              clearCopiedState();
              setErrorText("");
            }}
            onChangePassphrase={(v) => {
              setPassphrase(v);
              if (copied) clearCopiedState();
              if (errorText) setErrorText("");
            }}
            onToggleShowPassphrase={() => setShowPassphrase((v) => !v)}
            onChangeCockpitAck={(checked) => {
              setCockpitRiskAck(checked);
              if (checked) setErrorText("");
            }}
            onExport={(toFile) => void handleExport(toFile)}
          />
        )}

        {!isSingleAccount && tab === "backups" && (
          <BackupHistoryTab
            backupDir={backupDir}
            backups={backups}
            abEnabled={abEnabled}
            abInterval={abInterval}
            abRetDays={abRetDays}
            abMaxCount={abMaxCount}
            abFormat={abFormat}
            backupPassphrase={backupPassphrase}
            showBackupPassphrase={showBackupPassphrase}
            activeAction={activeAction}
            restoreConfirm={restoreConfirm}
            errorText={errorText}
            onChangeAbEnabled={setAbEnabled}
            onChangeAbInterval={setAbInterval}
            onChangeAbRetDays={setAbRetDays}
            onChangeAbMaxCount={setAbMaxCount}
            onChangeAbFormat={(fmt) => {
              setAbFormat(fmt);
              if (errorText) setErrorText("");
            }}
            onChangeBackupPassphrase={(v) => {
              setBackupPassphrase(v);
              if (errorText) setErrorText("");
            }}
            onToggleShowBackupPassphrase={() => setShowBackupPassphrase((v) => !v)}
            onCreateBackup={() => void handleCreateManagedBackup()}
            onCleanupBackups={() => {
              void env.backend
                .call("ai.cleanupBackups", {})
                .catch(() => ({ removed: 0 }))
                .then(async (res) => {
                  await loadBackups();
                  showMoteHaloToast(t("aiWorkbench:backup.cleanedToast", { count: res.removed ?? 0 }));
                });
            }}
            onOpenBackupDir={() => void env.backend.call("ai.openBackupDir", {})}
            onSaveAutoBackupPolicy={() => {
              void updateGlobalSettings({
                ...globalSettings,
                autoBackup: {
                  ...autoBackupSettings,
                  enabled: abEnabled,
                  intervalHours: abInterval,
                  retentionDays: abRetDays,
                  maxCount: abMaxCount,
                  format: abFormat,
                },
              }).then(() => showMoteHaloToast(t("aiWorkbench:backup.policySavedToast")));
            }}
            onRequestRestore={setRestoreConfirm}
            onConfirmRestore={(b) => void handleRestoreEntry(b)}
            onDeleteBackup={(fileName) => {
              void env.backend.call("ai.deleteBackup", { fileName }).then(() => loadBackups());
            }}
          />
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
