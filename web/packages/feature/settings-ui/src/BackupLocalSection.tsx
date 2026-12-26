import React, { useRef, useState } from "react";
import { Download, FolderOpen, Shield, Upload } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { formatBytes } from "@motehalo/core-foundation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { BackupPreviewResult } from "@motehalo/domain";
import { MoteHaloBadge, MoteHaloButton, MoteHaloCard, MoteHaloInput, showMoteHaloToast } from "@motehalo/core-design-system";
import "./locales/zh-CN";

export interface BackupLocalSectionProps {
  readonly dataDir: string;
  readonly enginesDir: string;
  readonly backupsDir: string;
  readonly onRestored?: () => Promise<void> | void;
}

function formatMiddleTruncatePath(rawPath: string, head = 14, tail = 16): string {
  if (!rawPath) return "--";
  if (rawPath.length <= head + tail + 3) return rawPath;
  const sepIdx = Math.max(rawPath.lastIndexOf("\\"), rawPath.lastIndexOf("/"));
  const safeTail = sepIdx >= 0 && rawPath.length - sepIdx <= tail + 6 ? rawPath.slice(sepIdx) : rawPath.slice(-tail);
  const maxHead = Math.max(8, Math.min(head, rawPath.length - safeTail.length - 3));
  return `${rawPath.slice(0, maxHead)}…${safeTail}`;
}

export const BackupLocalSection: React.FC<BackupLocalSectionProps> = ({
  dataDir,
  enginesDir,
  backupsDir,
  onRestored,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const [backupPassphrase, setBackupPassphrase] = useState("");
  const [lastBackupResult, setLastBackupResult] = useState<{
    backupPath: string;
    decryptorHtmlPath?: string;
  } | null>(null);
  const [importPath, setImportPath] = useState("");
  const [importPass, setImportPass] = useState("");
  const [importPreview, setImportPreview] = useState<BackupPreviewResult | null>(null);
  const [importError, setImportError] = useState<string | null>(null);
  const [importBusy, setImportBusy] = useState(false);
  const [exportBusy, setExportBusy] = useState(false);
  const importBusyRef = useRef(false);
  const exportBusyRef = useRef(false);

  const handleExportBackup = async (encrypted: boolean) => {
    if (exportBusyRef.current) return;
    if (encrypted && !backupPassphrase.trim()) {
      showMoteHaloToast(t("settings:localBackup.exportPassRequired"));
      return;
    }
    exportBusyRef.current = true;
    setExportBusy(true);
    try {
      const res = await env.backend.call("settings.exportBackup", {
        passphrase: encrypted ? backupPassphrase.trim() : "",
      });
      setLastBackupResult(res);
      setBackupPassphrase("");
      showMoteHaloToast(encrypted ? t("settings:localBackup.exportEncryptedToast") : t("settings:localBackup.exportPlainToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("settings:localBackup.exportFailed"));
    } finally {
      exportBusyRef.current = false;
      setExportBusy(false);
    }
  };

  const handlePreviewBackup = async (targetPath?: string, withPassword = false) => {
    if (importBusyRef.current) return;
    const clean = (targetPath ?? importPath).trim();
    if (!clean) {
      showMoteHaloToast(t("settings:localBackup.importPathRequired"));
      return;
    }
    const effectivePass = withPassword ? importPass.trim() : "";
    if (!withPassword) {
      setImportPass("");
    }
    setImportError(null);
    importBusyRef.current = true;
    setImportBusy(true);
    try {
      const prev = await env.backend.call("settings.previewBackup", {
        path: clean,
        passphrase: effectivePass || undefined,
      });
      setImportPreview(prev);
      if (prev.needsPassword) {
        showMoteHaloToast(t("settings:localBackup.needsPassToast"));
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : t("settings:localBackup.parseFailed");
      if (withPassword && importPreview?.needsPassword) {
        setImportError(msg);
      } else {
        setImportPreview(null);
        setImportError(msg);
      }
      showMoteHaloToast(msg);
    } finally {
      importBusyRef.current = false;
      setImportBusy(false);
    }
  };

  const handleConfirmImport = async () => {
    if (!importPreview || importPreview.needsPassword || importBusyRef.current) return;
    importBusyRef.current = true;
    setImportBusy(true);
    setImportError(null);
    try {
      const res = await env.backend.call("settings.importBackup", {
        path: importPreview.path,
        passphrase: importPass.trim() || undefined,
        restoreSettings: true,
        restoreAI: true,
      });
      setImportPreview(null);
      setImportPass("");
      await onRestored?.();
      const parts: string[] = [];
      if (res.restoredSettings) parts.push(t("settings:localBackup.partSettings"));
      if (res.restoredTaskbar) parts.push(t("settings:localBackup.partTaskbar"));
      if (res.restoredAccounts > 0) parts.push(t("settings:localBackup.partAccounts", { count: res.restoredAccounts }));
      if (res.restoredHosts > 0) parts.push(t("settings:localBackup.partHosts", { count: res.restoredHosts }));
      if (res.restoredFreebies > 0) parts.push(t("settings:localBackup.partFreebies", { count: res.restoredFreebies }));
      if (res.restoredTrace > 0) parts.push(t("settings:localBackup.partTrace", { count: res.restoredTrace }));
      showMoteHaloToast(
        parts.length > 0
          ? t("settings:localBackup.importSuccessDetails", { details: parts.join(" · ") })
          : t("settings:localBackup.importSuccessNone"),
      );
    } catch (err) {
      const msg = err instanceof Error ? err.message : t("settings:localBackup.importFailed");
      setImportError(msg);
      showMoteHaloToast(msg, { tone: "error" });
    } finally {
      importBusyRef.current = false;
      setImportBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-3.5" data-testid="settings-local-backup-section">
      <MoteHaloCard className="flex flex-col gap-3 p-5">
        <div className="text-[14px] font-semibold">{t("settings:localBackup.dirsTitle")}</div>
        <div className="grid gap-2.5 text-xs sm:grid-cols-3">
          {[
            { key: "data", label: t("settings:localBackup.dataDir"), path: dataDir },
            { key: "engines", label: t("settings:localBackup.enginesDir"), path: enginesDir },
            { key: "backups", label: t("settings:localBackup.backupsDir"), path: backupsDir },
          ].map((row) => (
            <div
              key={row.label}
              className="flex flex-col justify-between gap-2.5 rounded-[12px] p-3.5"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            >
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{row.label}</span>
              <span
                className="block min-w-0 truncate font-mono text-[11px]"
                title={row.path}
                data-testid={`local-backup-dir-${row.key}`}
              >
                {formatMiddleTruncatePath(row.path)}
              </span>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={!row.path}
                icon={<FolderOpen size={12} />}
                onClick={() =>
                  void env.backend.call("host.openPath", { path: row.path }).catch((err) => {
                    showMoteHaloToast(err instanceof Error ? err.message : t("settings:localBackup.openDirFailed"));
                  })
                }
              >
                {t("settings:localBackup.openDirBtn")}
              </MoteHaloButton>
            </div>
          ))}
        </div>
      </MoteHaloCard>

      <MoteHaloCard className="flex flex-col gap-3.5 p-5">
        <div className="flex items-center gap-2">
          <Shield size={16} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="text-[14px] font-semibold">
            {t("settings:localBackup.exportTitle")}
          </span>
        </div>
        <p className="text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("settings:localBackup.exportDesc")}
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <div className="min-w-[200px] flex-1">
            <MoteHaloInput
              type="password"
              value={backupPassphrase}
              onChange={(e) => setBackupPassphrase(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && backupPassphrase.trim() && !exportBusy) {
                  e.preventDefault();
                  void handleExportBackup(true);
                }
              }}
              placeholder={t("settings:localBackup.exportPassPlaceholder")}
            />
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <MoteHaloButton
              variant="primary"
              className="whitespace-nowrap"
              disabled={exportBusy}
              icon={<Download size={14} />}
              onClick={() => void handleExportBackup(true)}
            >
              {exportBusy ? t("settings:localBackup.exportingBtn") : t("settings:localBackup.exportEncryptedBtn")}
            </MoteHaloButton>
            <MoteHaloButton
              variant="secondary"
              className="whitespace-nowrap"
              disabled={exportBusy}
              onClick={() => void handleExportBackup(false)}
            >
              {t("settings:localBackup.exportPlainBtn")}
            </MoteHaloButton>
          </div>
        </div>
        {lastBackupResult && (
          <div
            className="rounded-[11px] p-3 text-xs"
            style={{ backgroundColor: "var(--motehalo-success-soft)", color: "var(--motehalo-success)" }}
          >
            <div>{t("settings:localBackup.exportedFile", { path: lastBackupResult.backupPath })}</div>
            {lastBackupResult.decryptorHtmlPath && (
              <div className="mt-1">{t("settings:localBackup.exportedDecryptor", { path: lastBackupResult.decryptorHtmlPath })}</div>
            )}
          </div>
        )}
      </MoteHaloCard>

      <MoteHaloCard className="flex flex-col gap-3.5 p-5">
        <div className="flex items-center gap-2">
          <Upload size={16} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="text-[14px] font-semibold">{t("settings:localBackup.importTitle")}</span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="min-w-[200px] flex-1">
            <MoteHaloInput
              value={importPath}
              onChange={(e) => {
                setImportPath(e.target.value);
                setImportPreview(null);
                setImportPass("");
                setImportError(null);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" && importPath.trim() && !importBusy) {
                  e.preventDefault();
                  void handlePreviewBackup(undefined, false);
                }
              }}
              placeholder={t("settings:localBackup.importPathPlaceholder")}
            />
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <MoteHaloButton
              variant="secondary"
              className="whitespace-nowrap"
              icon={<FolderOpen size={13} />}
              onClick={async () => {
                try {
                  const res = await env.backend.call("host.pickFile", { title: t("settings:localBackup.pickBackupTitle") });
                  if (res.path) {
                    setImportPath(res.path);
                    setImportPass("");
                    setImportError(null);
                    void handlePreviewBackup(res.path, false);
                  }
                } catch (err) {
                  showMoteHaloToast(err instanceof Error ? err.message : t("settings:localBackup.pickBackupFailed"));
                }
              }}
            >
              {t("settings:localBackup.pickBackupBtn")}
            </MoteHaloButton>
            <MoteHaloButton
              variant="secondary"
              className="whitespace-nowrap"
              disabled={importBusy || !importPath.trim()}
              onClick={() => void handlePreviewBackup(undefined, false)}
            >
              {t("settings:localBackup.verifyPreviewBtn")}
            </MoteHaloButton>
          </div>
        </div>

        {importPreview?.needsPassword && (
          <div className="flex flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <div className="min-w-[220px] flex-1">
                <MoteHaloInput
                  type="password"
                  value={importPass}
                  onChange={(e) => {
                    setImportPass(e.target.value);
                    setImportError(null);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && importPass.trim() && !importBusy) {
                      e.preventDefault();
                      void handlePreviewBackup(undefined, true);
                    }
                  }}
                  placeholder={t("settings:localBackup.decryptPassPlaceholder")}
                />
              </div>
              <MoteHaloButton variant="primary" disabled={importBusy || !importPass.trim()} onClick={() => void handlePreviewBackup(undefined, true)}>
                {t("settings:localBackup.decryptBtn")}
              </MoteHaloButton>
            </div>
            {importError && (
              <div className="text-xs font-medium" style={{ color: "var(--motehalo-danger-text)" }}>
                {importError}
              </div>
            )}
          </div>
        )}

        {importError && !importPreview?.needsPassword && (
          <div
            data-testid="local-backup-import-error"
            className="rounded-[9px] px-3 py-2 text-xs font-medium"
            style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger-text)" }}
          >
            {importError}
          </div>
        )}

        {importPreview && !importPreview.needsPassword && (
          <div
            className="flex flex-wrap items-center justify-between gap-3 rounded-[11px] p-3.5 text-xs"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex flex-col gap-1">
              <div className="flex items-center gap-2 font-semibold">
                <span>{importPreview.fileName}</span>
                <MoteHaloBadge tone={importPreview.encrypted ? "accent" : "neutral"}>
                  {importPreview.encrypted ? t("settings:localBackup.badgeEncrypted") : t("settings:localBackup.badgePlain")}
                </MoteHaloBadge>
                <span className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {formatBytes(importPreview.sizeBytes)}
                </span>
              </div>
              <div style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("settings:localBackup.summaryBase", {
                  time: importPreview.exportedAt || "--",
                  hasSettings: importPreview.hasSettings ? t("settings:localBackup.yes") : t("settings:localBackup.no"),
                })}
                {importPreview.hasTaskbarConfig ? t("settings:localBackup.summaryTaskbar") : ""}
                {t("settings:localBackup.summaryAccounts", { count: importPreview.accountCount })}
                {importPreview.hostsProfileCount ? t("settings:localBackup.summaryHosts", { count: importPreview.hostsProfileCount }) : ""}
                {importPreview.freebiesKeyCount ? t("settings:localBackup.summaryFreebies", { count: importPreview.freebiesKeyCount }) : ""}
                {importPreview.traceKeyCount ? t("settings:localBackup.summaryTrace", { count: importPreview.traceKeyCount }) : ""}
              </div>
            </div>
            <MoteHaloButton variant="primary" size="sm" disabled={importBusy} onClick={() => void handleConfirmImport()}>
              {t("settings:localBackup.confirmImportBtn")}
            </MoteHaloButton>
          </div>
        )}
      </MoteHaloCard>
    </div>
  );
};
