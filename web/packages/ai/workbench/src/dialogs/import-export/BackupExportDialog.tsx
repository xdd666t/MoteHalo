import React, { useEffect, useRef, useState } from "react";
import { Archive, ShieldCheck } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloDialogFrame, MoteHaloSegmentedTabs, showMoteHaloToast } from "@motehalo/core-design-system";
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
    if (mode === "encrypted" && passphrase.trim().length < 6) return "请设置至少 6 位主密码";
    if (mode === "cockpit_json" && !cockpitRiskAck) return "请先勾选确认明文凭据导出风险";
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
      throw new Error("写入剪贴板失败，请改用「导出保存到文件」");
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
          title: "选择导出保存位置",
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
        if (!res.content) throw new Error("未生成可复制的导出内容");
        await writeClipboardText(res.content);
        if (copiedTimerRef.current) clearTimeout(copiedTimerRef.current);
        setCopied(true);
        copiedTimerRef.current = setTimeout(() => {
          setCopied(false);
          copiedTimerRef.current = null;
        }, 2200);
        showMoteHaloToast(
          mode === "encrypted"
            ? `已复制 ${res.accountCount} 个账号的加密文本到剪贴板`
            : `已复制 ${res.accountCount} 个账号导出内容到剪贴板`,
        );
      } else if (res.savedPath) {
        const decHint = res.decryptorPath ? "（已同目录生成离线解密器）" : "";
        showMoteHaloToast(`已导出 ${res.accountCount} 个账号至 ${res.savedPath}${decHint}`);
      } else {
        showMoteHaloToast(`已导出 ${res.accountCount} 个账号`);
      }
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : "导出失败");
    } finally {
      if (!toFile) copyingRef.current = false;
      else setActiveAction((cur) => (cur === "save_file" ? null : cur));
    }
  };

  const handleCreateManagedBackup = async () => {
    if (abFormat === "encrypted" && backupPassphrase.trim().length < 6) {
      setErrorText("主密码加密备份需输入至少 6 位主密码（或切换为本机密钥库加密）");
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
      showMoteHaloToast("加密托管备份已创建");
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : "创建备份失败");
    } finally {
      setActiveAction((cur) => (cur === "create_backup" ? null : cur));
    }
  };

  const handleRestoreEntry = async (entry: AutoBackupEntry) => {
    setActiveAction("restore_backup");
    try {
      const prev = await env.backend.call("ai.previewImport", { filePaths: [entry.filePath] });
      if (prev.needsPassphrase) {
        setErrorText("该备份为口令加密格式，请通过「导入备份文件」向导输入主密码还原");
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
      showMoteHaloToast("已从托管备份无损还原");
      onClose();
    } catch (e) {
      setErrorText(e instanceof Error ? e.message : "还原备份失败");
    } finally {
      setActiveAction((cur) => (cur === "restore_backup" ? null : cur));
    }
  };

  const singlePlatformLabel =
    platform === "all" ? "全部平台" : (getAIPlatformPlugin(platform)?.displayName ?? platform);

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={isSingleAccount ? "导出账号" : "备份与导出"}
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
              { id: "export", label: "账号导出", icon: <ShieldCheck size={12} />, testId: "backup-tab-export" },
              { id: "backups", label: `托管备份 (${backups.length})`, icon: <Archive size={12} />, testId: "backup-tab-list" },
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
                  showMoteHaloToast(`已清理 ${res.removed ?? 0} 份过期备份`);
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
              }).then(() => showMoteHaloToast("已保存自动备份策略"));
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
