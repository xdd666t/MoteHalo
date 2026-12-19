import React from "react";
import { ChevronDown, Download, FileCode2, RefreshCw, Trash2 } from "lucide-react";
import { formatBytes } from "@motehalo/core-foundation";
import { formatWebdavDateTime, type WebdavBackupItem } from "@motehalo/domain";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";

export interface WebdavBackupListProps {
  readonly open: boolean;
  readonly backups: readonly WebdavBackupItem[];
  readonly loading: boolean;
  readonly busy: boolean;
  readonly exportingFile: string | null;
  readonly confirmDeleteFile: string | null;
  readonly onToggle: () => void;
  readonly onRefresh: () => void;
  readonly onRestoreItem: (item: WebdavBackupItem) => void;
  readonly onExportDecryptor: (item: WebdavBackupItem) => void;
  readonly onDeleteItem: (item: WebdavBackupItem) => void;
  readonly onResetConfirmDelete: () => void;
}

export const WebdavBackupList: React.FC<WebdavBackupListProps> = ({
  open,
  backups,
  loading,
  busy,
  exportingFile,
  confirmDeleteFile,
  onToggle,
  onRefresh,
  onRestoreItem,
  onExportDecryptor,
  onDeleteItem,
  onResetConfirmDelete,
}) => (
  <div
    className="overflow-hidden rounded-[12px]"
    style={{
      backgroundColor: "var(--motehalo-surface-subtle)",
      border: "1px solid var(--motehalo-border)",
    }}
  >
    <div className="flex items-center justify-between gap-2 px-3.5 py-2.5">
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="flex min-w-0 flex-1 items-center gap-2 text-left text-xs font-semibold cursor-pointer"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        <span>远端历史快照 ({backups.length})</span>
      </button>
      <div className="flex shrink-0 items-center gap-3">
        <button
          type="button"
          disabled={busy || loading}
          onClick={onRefresh}
          className="inline-flex items-center gap-1 text-xs font-medium cursor-pointer hover:underline disabled:opacity-50"
          style={{ color: "var(--motehalo-accent)" }}
        >
          <RefreshCw size={12} className={loading ? "animate-spin" : ""} />
          刷新列表
        </button>
        <button
          type="button"
          onClick={onToggle}
          aria-label={open ? "收起云端快照列表" : "展开云端快照列表"}
          className="rounded p-0.5 cursor-pointer"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <ChevronDown size={15} className={open ? "rotate-180 transition-transform" : "transition-transform"} />
        </button>
      </div>
    </div>

    {open && (
      <div className="p-2.5" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        {backups.length === 0 ? (
          <div className="py-5 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            远端目录中暂无加密快照记录
          </div>
        ) : (
          <div className="flex max-h-60 flex-col gap-2 overflow-y-auto pr-0.5">
            {backups.map((item) => {
              const isConfirmDel = confirmDeleteFile === item.fileName;
              const isExporting = exportingFile === item.fileName;
              return (
                <div
                  key={item.fileName}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2.5 text-xs"
                  style={{
                    backgroundColor: "var(--motehalo-surface)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span
                        className="truncate font-mono font-semibold"
                        style={{ color: "var(--motehalo-text-primary)" }}
                      >
                        {item.fileName}
                      </span>
                      <MoteHaloBadge tone="success">PBKDF2 · AES-256</MoteHaloBadge>
                    </div>
                    <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {formatWebdavDateTime(item.createdAt ?? item.lastModified)} · {formatBytes(item.sizeBytes)}
                    </div>
                  </div>

                  <div className="flex shrink-0 items-center gap-1.5">
                    <MoteHaloButton
                      size="sm"
                      variant="ghost"
                      disabled={busy || Boolean(exportingFile)}
                      icon={<FileCode2 size={12} />}
                      title="下载为单文件零 CDN HTML 离线解密器"
                      onClick={() => onExportDecryptor(item)}
                    >
                      {isExporting ? "生成中..." : "离线解密器"}
                    </MoteHaloButton>
                    <MoteHaloButton
                      size="sm"
                      variant="secondary"
                      disabled={busy}
                      icon={<Download size={12} />}
                      onClick={() => onRestoreItem(item)}
                    >
                      恢复预览
                    </MoteHaloButton>
                    <MoteHaloButton
                      size="sm"
                      variant={isConfirmDel ? "danger" : "secondary"}
                      disabled={busy}
                      icon={<Trash2 size={12} />}
                      onClick={() => onDeleteItem(item)}
                      onMouseLeave={() => {
                        if (isConfirmDel) onResetConfirmDelete();
                      }}
                      onBlur={() => {
                        if (isConfirmDel) onResetConfirmDelete();
                      }}
                    >
                      {isConfirmDel ? "确认删除" : "删除"}
                    </MoteHaloButton>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    )}
  </div>
);
