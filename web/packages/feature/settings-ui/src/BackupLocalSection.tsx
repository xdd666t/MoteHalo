import React, { useState } from "react";
import { Download, FolderOpen, Shield, Upload } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { formatBytes } from "@motehalo/core-foundation";
import type { BackupPreviewResult } from "@motehalo/domain";
import { MoteHaloBadge, MoteHaloButton, MoteHaloCard, MoteHaloInput, showMoteHaloToast } from "@motehalo/core-design-system";

export interface BackupLocalSectionProps {
  readonly dataDir: string;
  readonly enginesDir: string;
  readonly backupsDir: string;
  readonly onRestored?: () => Promise<void> | void;
}

export const BackupLocalSection: React.FC<BackupLocalSectionProps> = ({
  dataDir,
  enginesDir,
  backupsDir,
  onRestored,
}) => {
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

  const handleExportBackup = async (encrypted: boolean) => {
    if (exportBusy) return;
    if (encrypted && !backupPassphrase.trim()) {
      showMoteHaloToast("请先输入加密主密码");
      return;
    }
    setExportBusy(true);
    try {
      const res = await env.backend.call("settings.exportBackup", {
        passphrase: encrypted ? backupPassphrase.trim() : "",
      });
      setLastBackupResult(res);
      setBackupPassphrase("");
      showMoteHaloToast(encrypted ? "已导出加密快照及离线单 HTML 解密器" : "已导出明文 JSON 备份");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "导出备份失败");
    } finally {
      setExportBusy(false);
    }
  };

  const handlePreviewBackup = async (targetPath?: string, withPassword = false) => {
    const clean = (targetPath ?? importPath).trim();
    if (!clean) {
      showMoteHaloToast("请先选择或输入备份文件路径");
      return;
    }
    const effectivePass = withPassword ? importPass.trim() : "";
    if (!withPassword) {
      setImportPass("");
    }
    setImportError(null);
    setImportBusy(true);
    try {
      const prev = await env.backend.call("settings.previewBackup", {
        path: clean,
        passphrase: effectivePass || undefined,
      });
      setImportPreview(prev);
      if (prev.needsPassword) {
        showMoteHaloToast("检测到加密备份，请输入主密码后点击「验证解密」");
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : "解析备份失败";
      if (withPassword && importPreview?.needsPassword) {
        setImportError(msg);
      } else {
        setImportPreview(null);
      }
      showMoteHaloToast(msg);
    } finally {
      setImportBusy(false);
    }
  };

  const handleConfirmImport = async () => {
    if (!importPreview || importPreview.needsPassword) return;
    setImportBusy(true);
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
      showMoteHaloToast(`恢复成功：已合并 ${res.restoredAccounts} 个 AI 账号`);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "恢复备份失败");
    } finally {
      setImportBusy(false);
    }
  };

  return (
    <div className="flex flex-col gap-3.5" data-testid="settings-local-backup-section">
      <MoteHaloCard className="flex flex-col gap-3 p-5">
        <div className="text-[14px] font-semibold">本地数据目录</div>
        <div className="grid gap-2.5 text-xs sm:grid-cols-3">
          {[
            { label: "数据根目录", path: dataDir },
            { label: "扩展引擎目录", path: enginesDir },
            { label: "安全快照与备份", path: backupsDir },
          ].map((row) => (
            <div
              key={row.label}
              className="flex flex-col justify-between gap-2.5 rounded-[12px] p-3.5"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            >
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>{row.label}</span>
              <span className="truncate font-mono text-[11px]" title={row.path}>
                {row.path || "--"}
              </span>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={!row.path}
                icon={<FolderOpen size={12} />}
                onClick={() =>
                  void env.backend.call("host.openPath", { path: row.path }).catch((err) => {
                    showMoteHaloToast(err instanceof Error ? err.message : "打开目录失败");
                  })
                }
              >
                打开目录
              </MoteHaloButton>
            </div>
          ))}
        </div>
      </MoteHaloCard>

      <MoteHaloCard className="flex flex-col gap-3.5 p-5">
        <div className="flex items-center gap-2">
          <Shield size={16} style={{ color: "var(--motehalo-accent)" }} />
          <span className="text-[14px] font-semibold">
            加密备份与离线解密器
          </span>
        </div>
        <p className="text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
          使用主密码本地加密导出全部配置与凭据，并同目录生成单文件离线 .html 解密页，换机断网也能完整还原。
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <div className="min-w-[240px] flex-1">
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
              placeholder="设置加密主密码（留空可明文导出）"
            />
          </div>
          <MoteHaloButton variant="primary" disabled={exportBusy} icon={<Download size={14} />} onClick={() => void handleExportBackup(true)}>
            {exportBusy ? "导出中..." : "加密导出 + 解密器"}
          </MoteHaloButton>
          <MoteHaloButton variant="secondary" disabled={exportBusy} onClick={() => void handleExportBackup(false)}>
            明文 JSON
          </MoteHaloButton>
        </div>
        {lastBackupResult && (
          <div
            className="rounded-[11px] p-3 text-xs"
            style={{ backgroundColor: "var(--motehalo-success-soft)", color: "var(--motehalo-success)" }}
          >
            <div>备份文件：{lastBackupResult.backupPath}</div>
            {lastBackupResult.decryptorHtmlPath && (
              <div className="mt-1">离线解密器：{lastBackupResult.decryptorHtmlPath}</div>
            )}
          </div>
        )}
      </MoteHaloCard>

      <MoteHaloCard className="flex flex-col gap-3.5 p-5">
        <div className="flex items-center gap-2">
          <Upload size={16} style={{ color: "var(--motehalo-accent)" }} />
          <span className="text-[14px] font-semibold">导入与恢复备份（恢复前强制校验预览）</span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="min-w-[240px] flex-1">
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
              placeholder="选择 .json 或 .motehalo.enc.json 备份文件路径..."
            />
          </div>
          <MoteHaloButton
            variant="secondary"
            icon={<FolderOpen size={13} />}
            onClick={async () => {
              try {
                const res = await env.backend.call("host.pickFile", { title: "选择 MoteHalo 备份文件" });
                if (res.path) {
                  setImportPath(res.path);
                  setImportPass("");
                  setImportError(null);
                  void handlePreviewBackup(res.path, false);
                }
              } catch (err) {
                showMoteHaloToast(err instanceof Error ? err.message : "选择备份文件失败");
              }
            }}
          >
            选择备份
          </MoteHaloButton>
          <MoteHaloButton variant="secondary" disabled={importBusy || !importPath.trim()} onClick={() => void handlePreviewBackup(undefined, false)}>
            校验预览
          </MoteHaloButton>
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
                  placeholder="输入该加密备份的主密码进行解密预览..."
                />
              </div>
              <MoteHaloButton variant="primary" disabled={importBusy || !importPass.trim()} onClick={() => void handlePreviewBackup(undefined, true)}>
                验证解密
              </MoteHaloButton>
            </div>
            {importError && (
              <div className="text-xs font-medium" style={{ color: "var(--motehalo-danger)" }}>
                {importError}
              </div>
            )}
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
                  {importPreview.encrypted ? "已解密验证" : "明文备份"}
                </MoteHaloBadge>
                <span className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {formatBytes(importPreview.sizeBytes)}
                </span>
              </div>
              <div style={{ color: "var(--motehalo-text-secondary)" }}>
                导出时间：{importPreview.exportedAt || "--"} · 包含设置：{importPreview.hasSettings ? "是" : "否"}
                {importPreview.hasTaskbarConfig ? " · 任务栏配置：是" : ""} · AI 账号：{importPreview.accountCount} 个
                {importPreview.hostsProfileCount ? ` · Hosts ${importPreview.hostsProfileCount} 套` : ""}
                {importPreview.freebiesKeyCount
                  ? ` · 羊毛 Key 保险箱 ${importPreview.freebiesKeyCount} 个`
                  : ""}
                {importPreview.traceKeyCount ? ` · 操作记忆 ${importPreview.traceKeyCount} 项` : ""}
              </div>
            </div>
            <MoteHaloButton variant="primary" size="sm" disabled={importBusy} onClick={() => void handleConfirmImport()}>
              确认合并恢复
            </MoteHaloButton>
          </div>
        )}
      </MoteHaloCard>
    </div>
  );
};
