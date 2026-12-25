import React from "react";
import { Cloud, CloudDownload, X } from "lucide-react";
import { formatBytes } from "@motehalo/core-foundation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { formatWebdavDateTime } from "@motehalo/domain";
import "../locales/zh-CN";
import { MoteHaloBadge, MoteHaloButton, MoteHaloCard, MoteHaloSwitch } from "@motehalo/core-design-system";
import { useWebdavController } from "./useWebdavController";
import { WebdavBackupList } from "./WebdavBackupList";
import { WebdavConfigForm } from "./WebdavConfigForm";
import { WebdavRestoreConfirmDialog } from "./WebdavRestoreConfirmDialog";

export interface WebdavSyncSectionProps {
  readonly onRestored?: () => Promise<void> | void;
}

export const WebdavSyncSection: React.FC<WebdavSyncSectionProps> = ({ onRestored }) => {
  useAppLocale();
  const ctrl = useWebdavController({ onRestored });
  const { snapshot } = ctrl;
  const notice = snapshot.remoteNotice;

  const statusBadge = !ctrl.enabled
    ? { tone: "neutral" as const, label: t("settings:webdav.statusDisabled") }
    : snapshot.operation === "uploading"
      ? { tone: "accent" as const, label: t("settings:webdav.statusUploading") }
      : snapshot.operation === "testing"
        ? { tone: "accent" as const, label: t("settings:webdav.statusTesting") }
        : snapshot.operation === "restoring"
          ? { tone: "accent" as const, label: t("settings:webdav.statusRestoring") }
          : snapshot.lastSyncStatus === "error"
            ? { tone: "danger" as const, label: t("settings:webdav.statusError") }
            : snapshot.lastSyncAt
              ? { tone: "success" as const, label: t("settings:webdav.statusSynced") }
              : { tone: "accent" as const, label: t("settings:webdav.statusReady") };

  return (
    <MoteHaloCard className="flex flex-col gap-3 p-4" data-testid="settings-webdav-card">
      {/* 顶部标题与总开关 */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <Cloud size={16} style={{ color: "var(--motehalo-accent-text)" }} />
          <span className="text-[14px] font-semibold">{t("settings:webdav.title")}</span>
          <MoteHaloBadge tone={statusBadge.tone} dot={ctrl.enabled}>
            {statusBadge.label}
          </MoteHaloBadge>
          {snapshot.deviceName && ctrl.enabled && (
            <span className="hidden text-[11px] sm:inline" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("settings:webdav.deviceLabel", { name: snapshot.deviceName })}
            </span>
          )}
        </div>
        <MoteHaloSwitch
          checked={ctrl.enabled}
          ariaLabel={t("settings:webdav.ariaEnable")}
          onChange={(v) => void ctrl.handleToggleEnabled(v)}
        />
      </div>

      {/* 未启用时 0px 收起表单，仅留 1 行精炼说明 */}
      {!ctrl.enabled ? (
        <p className="text-xs leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("settings:webdav.disabledDesc")}
        </p>
      ) : (
        <div className="flex flex-col gap-3">
          {/* 启动/巡检发现远端较新快照温柔提示条 */}
          {notice && (
            <div
              data-testid="webdav-remote-notice"
              className="flex flex-wrap items-center justify-between gap-2.5 rounded-[11px] px-3.5 py-2.5 text-xs"
              style={{
                backgroundColor: "var(--motehalo-accent-soft)",
                border: "1px solid var(--motehalo-accent-ring)",
                color: "var(--motehalo-text-primary)",
              }}
            >
              <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1 gap-y-0.5">
                <CloudDownload size={15} style={{ color: "var(--motehalo-accent-text)" }} className="mr-1 shrink-0" />
                <span className="shrink-0 whitespace-nowrap">{t("settings:webdav.noticePrefix")}</span>
                <strong className="min-w-0 max-w-[240px] truncate font-mono" title={notice.fileName}>
                  {notice.fileName}
                </strong>
                <span
                  data-testid="webdav-remote-notice-meta"
                  className="shrink-0 whitespace-nowrap"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  {t("settings:webdav.noticeOpenParen")}
                  {formatWebdavDateTime(notice.createdAt)} · {formatBytes(notice.sizeBytes)}
                  {t("settings:webdav.noticeCloseParen")}
                </span>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                <MoteHaloButton
                  size="sm"
                  variant="primary"
                  disabled={ctrl.busy}
                  onClick={() => void ctrl.handlePreviewRestore(notice.fileName)}
                >
                  {t("settings:webdav.previewMergeBtn")}
                </MoteHaloButton>
                <button
                  type="button"
                  aria-label={t("settings:webdav.dismissNoticeAria")}
                  onClick={() => void ctrl.handleDismissNotice()}
                  className="rounded-md p-1 cursor-pointer hover:opacity-75"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  <X size={14} />
                </button>
              </div>
            </div>
          )}

          <WebdavConfigForm
            snapshot={snapshot}
            autoSync={ctrl.autoSync}
            url={ctrl.url}
            username={ctrl.username}
            passwordDraft={ctrl.passwordDraft}
            syncPassDraft={ctrl.syncPassDraft}
            remoteDir={ctrl.remoteDir}
            retentionDays={ctrl.retentionDays}
            busy={ctrl.busy}
            operation={snapshot.operation}
            onChangeAutoSync={(v) => void ctrl.handleToggleAutoSync(v)}
            onChangeUrl={ctrl.setUrl}
            onChangeUsername={ctrl.setUsername}
            onChangePasswordDraft={ctrl.setPasswordDraft}
            onChangeSyncPassDraft={ctrl.setSyncPassDraft}
            onChangeRemoteDir={ctrl.setRemoteDir}
            onChangeRetentionDays={ctrl.setRetentionDays}
            onBlurPersist={() => void ctrl.persistConfig().catch(() => {})}
            onApplyPreset={ctrl.applyPreset}
            onTest={() => void ctrl.handleSaveAndTest()}
            onUploadNow={() => void ctrl.handleUploadNow(true)}
            onPreviewLatest={() => void ctrl.handlePreviewLatest()}
          />

          <WebdavRestoreConfirmDialog
            preview={ctrl.restorePreview}
            restoreMode={ctrl.restoreMode}
            customDecryptPwd={ctrl.customDecryptPwd}
            useCustomDecryptPwd={ctrl.useCustomDecryptPwd}
            previewBusy={ctrl.previewBusy}
            applyBusy={ctrl.applyBusy}
            onChangeMode={ctrl.setRestoreMode}
            onChangeDecryptPwd={ctrl.setCustomDecryptPwd}
            onToggleCustomDecryptPwd={() => ctrl.setUseCustomDecryptPwd((v) => !v)}
            onDecryptPreview={() => {
              if (ctrl.restorePreview) {
                void ctrl.handlePreviewRestore(ctrl.restorePreview.fileName, ctrl.customDecryptPwd);
              }
            }}
            onCancel={() => ctrl.setRestorePreview(null)}
            onConfirm={() => void ctrl.handleApplyRestore()}
          />

          <WebdavBackupList
            open={ctrl.showBackups}
            backups={ctrl.backups}
            loading={ctrl.listLoading}
            busy={ctrl.busy}
            exportingFile={ctrl.decryptorExportingFile}
            confirmDeleteFile={ctrl.confirmDeleteFile}
            onToggle={ctrl.handleToggleBackups}
            onRefresh={() => void ctrl.handleRefreshList()}
            onRestoreItem={(item) => void ctrl.handlePreviewRestore(item.fileName)}
            onExportDecryptor={(item) => void ctrl.handleExportDecryptor(item.fileName)}
            onDeleteItem={(item) => void ctrl.handleDeleteBackup(item)}
            onResetConfirmDelete={() => ctrl.setConfirmDeleteFile(null)}
          />
        </div>
      )}
    </MoteHaloCard>
  );
};
