import React from "react";
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Edit3,
  File as FileIcon,
  Folder,
  FolderOpen,
  Lock,
  RefreshCw,
  ShieldCheck,
  Skull,
  Trash2,
  Unlock,
  X,
} from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton, MoteHaloInput } from "@motehalo/core-design-system";
import { extractBaseName, formatFileSize } from "../formatters";
import type { LockingProcessInfo, UnlockerScanResult } from "../types";

export const UnlockerTargetHeader: React.FC<{
  readonly draftPath: string;
  readonly scan: UnlockerScanResult | null;
  readonly scanning: boolean;
  readonly dragActive: boolean;
  readonly hasTarget: boolean;
  readonly hasLocks: boolean;
  readonly canDelete: boolean;
  readonly isDraftSynced: boolean;
  readonly draftDirty: boolean;
  readonly busyAction: string | null;
  readonly moreOpen: boolean;
  readonly moreRef: React.RefObject<HTMLDivElement | null>;
  readonly renameOpen: boolean;
  readonly renameDraft: string;
  readonly onChangeDraftPath: (v: string) => void;
  readonly onScanDraft: () => void;
  readonly onPickTarget: () => void;
  readonly onUnlock: () => void;
  readonly onDeleteTrash: () => void;
  readonly onToggleMore: () => void;
  readonly onRequestPermanentDelete: () => void;
  readonly onOpenRename: () => void;
  readonly onDeleteOnReboot: () => void;
  readonly onRevealTarget: () => void;
  readonly onChangeRenameDraft: (v: string) => void;
  readonly onConfirmRename: () => void;
  readonly onCloseRename: () => void;
}> = ({
  draftPath,
  scan,
  scanning,
  dragActive,
  hasTarget,
  hasLocks,
  canDelete,
  isDraftSynced,
  draftDirty,
  busyAction,
  moreOpen,
  moreRef,
  renameOpen,
  renameDraft,
  onChangeDraftPath,
  onScanDraft,
  onPickTarget,
  onUnlock,
  onDeleteTrash,
  onToggleMore,
  onRequestPermanentDelete,
  onOpenRename,
  onDeleteOnReboot,
  onRevealTarget,
  onChangeRenameDraft,
  onConfirmRename,
  onCloseRename,
}) => (
  <div
    className="flex flex-col gap-2.5 rounded-[12px] p-3 transition-all"
    style={{ backgroundColor: "var(--motehalo-surface)", border: dragActive ? "1.5px dashed var(--motehalo-accent)" : "1px solid var(--motehalo-border)" }}
  >
    <div className="flex items-center gap-2">
      <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[9px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-accent)" }}>
        {scan?.isDir ? <Folder size={16} /> : <FileIcon size={16} />}
      </div>
      <MoteHaloInput
        value={draftPath}
        onChange={(e) => onChangeDraftPath(e.target.value)}
        onKeyDown={(e) => { if (e.key === "Enter") onScanDraft(); }}
        placeholder="拖入文件 / 文件夹，或粘贴本机路径后按 Enter 扫描..."
        className="h-9 flex-1 font-mono text-xs"
      />
      <MoteHaloButton
        size="sm"
        variant="secondary"
        className="h-9 shrink-0"
        icon={<FolderOpen size={13} />}
        title="选择需要解除占用或删除的文件或文件夹"
        onClick={onPickTarget}
      >
        浏览
      </MoteHaloButton>
      <MoteHaloIconButton title="重新扫描占用" disabled={!hasTarget || scanning} onClick={onScanDraft} className="h-9 w-9 shrink-0">
        <RefreshCw size={14} className={scanning ? "animate-spin" : ""} />
      </MoteHaloIconButton>
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <MoteHaloButton size="sm" variant="primary" className="h-8" icon={<Unlock size={13} />} disabled={!hasTarget || !hasLocks || busyAction !== null} onClick={onUnlock}>
          {busyAction === "unlock" ? "解除中..." : "解除占用"}
        </MoteHaloButton>
        <MoteHaloButton size="sm" variant="danger" className="h-8" icon={<Trash2 size={13} />} disabled={!canDelete || busyAction !== null} onClick={onDeleteTrash}>
          {busyAction === "delete-trash" ? "删除中..." : "移至回收站"}
        </MoteHaloButton>

        <div className="relative" ref={moreRef}>
          <MoteHaloButton size="sm" variant="secondary" className="h-8" disabled={!hasTarget || busyAction !== null} onClick={onToggleMore}>
            <span>更多操作</span>
            <ChevronDown size={13} />
          </MoteHaloButton>

          {moreOpen && (
            <div className="absolute left-0 top-9 z-40 flex w-[236px] flex-col rounded-[11px] p-1.5 shadow-xl" style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}>
              <button type="button" disabled={!canDelete} onClick={onRequestPermanentDelete} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-danger-soft)] disabled:opacity-40" style={{ color: "var(--motehalo-danger)" }}>
                <Skull size={13} />
                <span>彻底粉碎删除（绕过回收站）</span>
              </button>
              <button type="button" disabled={!canDelete} onClick={onOpenRename} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-40">
                <Edit3 size={13} />
                <span>解除占用并重命名</span>
              </button>
              <button type="button" disabled={!canDelete} onClick={onDeleteOnReboot} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-40">
                <Clock size={13} />
                <span>登记为下次重启时删除</span>
              </button>
              <div className="my-1 h-px" style={{ backgroundColor: "var(--motehalo-border)" }} />
              <button type="button" onClick={onRevealTarget} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]">
                <FolderOpen size={13} />
                <span>在资源管理器中定位</span>
              </button>
            </div>
          )}
        </div>
      </div>

      <div className="flex items-center gap-2 text-[11px]">
        {draftDirty && <MoteHaloBadge tone="warning">路径已变更 · 按 Enter 重新扫描</MoteHaloBadge>}
        {isDraftSynced && scan && (
          <>
            <MoteHaloBadge tone={scan.isElevated ? "success" : "neutral"}>
              {scan.isElevated ? "管理员增强态" : "普通用户模式"}
            </MoteHaloBadge>
            {scan.exists && (
              <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {scan.isDir ? "文件夹" : formatFileSize(scan.sizeBytes)}
                {scan.isReadOnly ? " · 只读" : ""}
                {` · ${scan.scanDurationMs}ms`}
              </span>
            )}
          </>
        )}
      </div>
    </div>

    {renameOpen && (
      <div className="flex items-center gap-2 rounded-[9px] p-2" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
        <MoteHaloInput
          value={renameDraft}
          onChange={(e) => onChangeRenameDraft(e.target.value)}
          onKeyDown={(e) => { if (e.key === "Enter" && renameDraft.trim()) onConfirmRename(); }}
          placeholder={`输入 ${extractBaseName(draftPath) || "目标"} 的新名称...`}
          className="h-8 flex-1 font-mono text-xs"
        />
        <MoteHaloButton size="sm" variant="primary" className="h-8" disabled={!renameDraft.trim() || busyAction !== null} onClick={onConfirmRename}>
          确认重命名
        </MoteHaloButton>
        <MoteHaloIconButton size="sm" onClick={onCloseRename} title="取消"><X size={13} /></MoteHaloIconButton>
      </div>
    )}
  </div>
);

export const UnlockerProcessCanvas: React.FC<{
  readonly hasTarget: boolean;
  readonly draftDirty: boolean;
  readonly scanning: boolean;
  readonly isDraftSynced: boolean;
  readonly hasLocks: boolean;
  readonly scan: UnlockerScanResult | null;
  readonly processes: readonly LockingProcessInfo[];
  readonly showDetails: boolean;
  readonly busyAction: string | null;
  readonly onToggleDetails: () => void;
  readonly onScanDraft: () => void;
  readonly onUnlockPid: (pid: number) => void;
  readonly onRequestKillProc: (proc: LockingProcessInfo) => void;
  readonly onRevealExe: (exePath: string) => void;
}> = ({
  hasTarget,
  draftDirty,
  scanning,
  isDraftSynced,
  hasLocks,
  scan,
  processes,
  showDetails,
  busyAction,
  onToggleDetails,
  onScanDraft,
  onUnlockPid,
  onRequestKillProc,
  onRevealExe,
}) => (
  <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}>
    <div className="flex items-center justify-between px-3.5 py-2 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)", borderBottom: "1px solid var(--motehalo-border)" }}>
      <div className="flex items-center gap-2 font-semibold">
        <Lock size={12} style={{ color: hasLocks ? "var(--motehalo-danger)" : "var(--motehalo-text-tertiary)" }} />
        <span>占用进程列表</span>
        <MoteHaloBadge tone={hasLocks ? "danger" : "neutral"}>{processes.length}</MoteHaloBadge>
      </div>
      {hasLocks && (
        <button type="button" onClick={onToggleDetails} className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer transition-colors hover:opacity-80" style={{ color: "var(--motehalo-text-secondary)" }}>
          {showDetails ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
          <span>{showDetails ? "收起句柄详情" : "显示句柄与路径详情"}</span>
        </button>
      )}
    </div>

    <div className="min-h-0 flex-1 overflow-y-auto p-3">
      {!hasTarget && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2.5 text-center">
          <div className="flex h-11 w-11 items-center justify-center rounded-[12px]" style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}>
            <Unlock size={20} />
          </div>
          <div className="text-xs font-semibold">拖入或选择无法删除的文件 / 文件夹</div>
          <div className="max-w-[360px] text-[11.5px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            普通用户权限即可扫描并温和释放本用户进程的文件句柄与终端工作目录占用，无需强制杀死整个应用。
          </div>
        </div>
      )}

      {draftDirty && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2 text-center">
          <div className="text-xs font-semibold">路径已修改，尚未扫描</div>
          <div className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            请按 Enter 或点击右侧刷新按钮重新扫描目标占用，确认后再执行解锁或删除操作。
          </div>
          <MoteHaloButton size="sm" variant="primary" onClick={onScanDraft}>立即扫描当前路径</MoteHaloButton>
        </div>
      )}

      {hasTarget && scanning && !isDraftSynced && (
        <div className="flex h-full min-h-[160px] items-center justify-center gap-2 text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          <RefreshCw size={14} className="animate-spin" />
          <span>正在通过 Restart Manager 与 NT 句柄双引擎扫描占用进程...</span>
        </div>
      )}

      {isDraftSynced && scan && !scan.exists && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2 text-center">
          <CheckCircle2 size={28} style={{ color: "var(--motehalo-success)" }} />
          <div className="text-xs font-semibold">目标文件或文件夹已不存在</div>
          <div className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {scan.notice || "该目标可能已成功删除或移入回收站。"}
          </div>
        </div>
      )}

      {isDraftSynced && scan && scan.exists && !hasLocks && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2.5 text-center">
          <div className="flex h-12 w-12 items-center justify-center rounded-full" style={{ backgroundColor: "rgba(16, 185, 129, 0.12)", color: "#10B981" }}>
            <ShieldCheck size={24} />
          </div>
          <div className="text-[13px] font-semibold">未发现任何进程占用此目标</div>
          <div className="max-w-[380px] text-[11.5px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            可直接点击上方「移至回收站」、重命名或彻底粉碎删除。
            {scan.isReadOnly ? "（检测到只读属性，执行删除时会自动清除只读标记）" : ""}
          </div>
        </div>
      )}

      {isDraftSynced && scan && hasLocks && (
        <div className="flex flex-col gap-2">
          {processes.map((proc) => (
            <div key={proc.pid} className="flex flex-col gap-2 rounded-[10px] p-3 transition-colors" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2.5">
                  <div
                    className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[8px] font-mono text-[11px] font-bold"
                    style={{
                      backgroundColor: proc.isCriticalSystem ? "var(--motehalo-surface)" : "var(--motehalo-accent-soft)",
                      color: proc.isCriticalSystem ? "var(--motehalo-text-tertiary)" : "var(--motehalo-accent)",
                    }}
                  >
                    {(proc.name || "P").slice(0, 2).toUpperCase()}
                  </div>
                  <div className="flex min-w-0 flex-col">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="truncate text-xs font-semibold">{proc.name}</span>
                      <span className="rounded px-1.5 py-0.5 font-mono text-[10px] tabular-nums" style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-secondary)" }}>
                        PID {proc.pid}
                      </span>
                      {proc.handleCount > 0 && <MoteHaloBadge tone="accent">{proc.handleCount} 个句柄</MoteHaloBadge>}
                      {proc.isCriticalSystem ? (
                        <MoteHaloBadge tone="neutral">系统核心保护</MoteHaloBadge>
                      ) : proc.isExplorer ? (
                        <MoteHaloBadge tone="warning">桌面外壳 · 禁杀</MoteHaloBadge>
                      ) : proc.requiresAdmin ? (
                        <MoteHaloBadge tone="warning">需管理员权限</MoteHaloBadge>
                      ) : (
                        <MoteHaloBadge tone="success">可直接解锁</MoteHaloBadge>
                      )}
                    </div>
                    {proc.displayName && proc.displayName !== proc.name && (
                      <span className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{proc.displayName}</span>
                    )}
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  {!proc.isCriticalSystem && proc.handleCount > 0 && proc.canUnlockWithoutAdmin && (
                    <MoteHaloButton size="sm" variant="soft" className="h-7" disabled={busyAction !== null} onClick={() => onUnlockPid(proc.pid)}>
                      释放句柄
                    </MoteHaloButton>
                  )}
                  {!proc.isCriticalSystem && !proc.isExplorer && (
                    <MoteHaloButton size="sm" variant="danger" className="h-7" disabled={busyAction !== null} onClick={() => onRequestKillProc(proc)}>
                      结束进程
                    </MoteHaloButton>
                  )}
                  {proc.exePath && (
                    <MoteHaloIconButton size="sm" title="定位程序所在目录" onClick={() => onRevealExe(proc.exePath!)}>
                      <FolderOpen size={12} />
                    </MoteHaloIconButton>
                  )}
                </div>
              </div>

              {showDetails && (
                <div className="flex flex-col gap-1 rounded-[8px] px-2.5 py-2 font-mono text-[10.5px]" style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-secondary)" }}>
                  {proc.exePath && <div className="truncate">程序：{proc.exePath}</div>}
                  {(proc.handles ?? []).slice(0, 6).map((h) => (
                    <div key={`${proc.pid}-${h.handleValue}`} className="truncate">
                      句柄 0x{h.handleValue.toString(16).toUpperCase()} · {h.objectPath}
                    </div>
                  ))}
                  {(proc.handles ?? []).length > 6 && (
                    <div style={{ color: "var(--motehalo-text-tertiary)" }}>... 其余 {(proc.handles ?? []).length - 6} 个占用句柄</div>
                  )}
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  </div>
);
