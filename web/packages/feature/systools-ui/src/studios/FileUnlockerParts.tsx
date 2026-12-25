import "../locales/zh-CN";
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
import { t, useAppLocale } from "@motehalo/core-i18n";
import { extractBaseName, formatFileSize } from "../formatters";
import type { LockingProcessInfo, UnlockerScanResult } from "../types";

export const UnlockerTargetHeader: React.FC<{
  readonly compact?: boolean;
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
  compact = false,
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
}) => {
  useAppLocale();
  return (
  <div
    className={`flex flex-col rounded-[12px] transition-all ${compact ? "gap-1.5 p-2" : "gap-2.5 p-3"}`}
    style={{ backgroundColor: "var(--motehalo-surface)", border: dragActive ? "1.5px dashed var(--motehalo-accent)" : "1px solid var(--motehalo-border)" }}
  >
    <div className="flex items-center gap-2">
      <div className={`flex shrink-0 items-center justify-center rounded-[9px] ${compact ? "h-8 w-8" : "h-9 w-9"}`} style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-accent-text)" }}>
        {scan?.isDir ? <Folder size={compact ? 14 : 16} /> : <FileIcon size={compact ? 14 : 16} />}
      </div>
      <MoteHaloInput
        value={draftPath}
        onChange={(e) => onChangeDraftPath(e.target.value)}
        onKeyDown={(e) => { if (e.key === "Enter") onScanDraft(); }}
        placeholder={t("systools:unlocker.pathPlaceholder")}
        className={`flex-1 font-mono text-xs ${compact ? "h-8" : "h-9"}`}
      />
      <MoteHaloButton
        size="sm"
        variant="secondary"
        className={`shrink-0 ${compact ? "h-8" : "h-9"}`}
        icon={<FolderOpen size={13} />}
        title={t("systools:unlocker.pickBtnTitle")}
        onClick={onPickTarget}
      >
        {t("systools:unlocker.browse")}
      </MoteHaloButton>
      <MoteHaloIconButton title={t("systools:unlocker.rescanTitle")} disabled={!hasTarget || scanning} onClick={onScanDraft} className={`shrink-0 ${compact ? "h-8 w-8" : "h-9 w-9"}`}>
        <RefreshCw size={14} className={scanning ? "animate-spin" : ""} />
      </MoteHaloIconButton>
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex flex-wrap items-center gap-1.5">
        <MoteHaloButton size="sm" variant="primary" className={compact ? "h-7" : "h-8"} icon={<Unlock size={13} />} disabled={!hasTarget || !hasLocks || busyAction !== null} onClick={onUnlock}>
          {t(busyAction === "unlock" ? "systools:unlocker.unlocking" : "systools:unlocker.unlock")}
        </MoteHaloButton>
        <MoteHaloButton size="sm" variant="danger" className={compact ? "h-7" : "h-8"} icon={<Trash2 size={13} />} disabled={!canDelete || busyAction !== null} onClick={onDeleteTrash}>
          {t(busyAction === "delete-trash" ? "systools:unlocker.deleting" : "systools:unlocker.moveToTrash")}
        </MoteHaloButton>

        <div className="relative" ref={moreRef}>
          <MoteHaloButton size="sm" variant="secondary" className={compact ? "h-7" : "h-8"} disabled={!hasTarget || busyAction !== null} onClick={onToggleMore}>
            <span>{t("systools:unlocker.moreActions")}</span>
            <ChevronDown size={13} />
          </MoteHaloButton>

          {moreOpen && (
            <div className="absolute left-0 top-9 z-40 flex w-[236px] flex-col rounded-[11px] p-1.5 shadow-xl" style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}>
              <button type="button" disabled={!canDelete} onClick={onRequestPermanentDelete} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-danger-soft)] disabled:opacity-40" style={{ color: "var(--motehalo-danger-text)" }}>
                <Skull size={13} />
                <span>{t("systools:unlocker.shredDelete")}</span>
              </button>
              <button type="button" disabled={!canDelete} onClick={onOpenRename} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-40">
                <Edit3 size={13} />
                <span>{t("systools:unlocker.unlockAndRename")}</span>
              </button>
              <button type="button" disabled={!canDelete} onClick={onDeleteOnReboot} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-40">
                <Clock size={13} />
                <span>{t("systools:unlocker.deleteOnReboot")}</span>
              </button>
              <div className="my-1 h-px" style={{ backgroundColor: "var(--motehalo-border)" }} />
              <button type="button" onClick={onRevealTarget} className="flex h-8 items-center gap-2 rounded-[8px] px-2.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]">
                <FolderOpen size={13} />
                <span>{t("systools:unlocker.revealInExplorer")}</span>
              </button>
            </div>
          )}
        </div>
      </div>

      <div className="flex items-center gap-2 text-[11px]">
        {draftDirty && <MoteHaloBadge tone="warning">{t("systools:unlocker.pathDirtyBadge")}</MoteHaloBadge>}
        {isDraftSynced && scan && (
          <>
            <MoteHaloBadge tone={scan.isElevated ? "success" : "neutral"}>
              {t(scan.isElevated ? "systools:unlocker.elevatedBadge" : "systools:unlocker.standardUserBadge")}
            </MoteHaloBadge>
            {scan.exists && (
              <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {scan.isDir ? t("systools:unlocker.folder") : formatFileSize(scan.sizeBytes)}
                {scan.isReadOnly ? t("systools:unlocker.readOnlySuffix") : ""}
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
          placeholder={t("systools:unlocker.renamePlaceholder", { name: extractBaseName(draftPath) || t("systools:unlocker.defaultTarget") })}
          className="h-8 flex-1 font-mono text-xs"
        />
        <MoteHaloButton size="sm" variant="primary" className="h-8" disabled={!renameDraft.trim() || busyAction !== null} onClick={onConfirmRename}>
          {t("systools:unlocker.confirmRename")}
        </MoteHaloButton>
        <MoteHaloIconButton size="sm" onClick={onCloseRename} title={t("systools:unlocker.cancel")}><X size={13} /></MoteHaloIconButton>
      </div>
    )}
  </div>
  );
};

export const UnlockerProcessCanvas: React.FC<{
  readonly compact?: boolean;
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
  compact = false,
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
}) => {
  useAppLocale();
  return (
  <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}>
    <div className={`flex items-center justify-between text-xs ${compact ? "px-3 py-1.5" : "px-3.5 py-2"}`} style={{ backgroundColor: "var(--motehalo-surface-subtle)", borderBottom: "1px solid var(--motehalo-border)" }}>
      <div className="flex items-center gap-2 font-semibold">
        <Lock size={12} style={{ color: hasLocks ? "var(--motehalo-danger-text)" : "var(--motehalo-text-tertiary)" }} />
        <span>{t("systools:unlocker.lockListTitle")}</span>
        <MoteHaloBadge tone={hasLocks ? "danger" : "neutral"}>{processes.length}</MoteHaloBadge>
      </div>
      {hasLocks && (
        <button type="button" onClick={onToggleDetails} className="inline-flex items-center gap-1 text-[11px] font-medium cursor-pointer transition-colors hover:opacity-80" style={{ color: "var(--motehalo-text-secondary)" }}>
          {showDetails ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
          <span>{t(showDetails ? "systools:unlocker.hideDetails" : "systools:unlocker.showDetails")}</span>
        </button>
      )}
    </div>

    <div className={`min-h-0 flex-1 overflow-y-auto ${compact ? "p-2" : "p-3"}`}>
      {!hasTarget && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2.5 text-center">
          <div className="flex h-11 w-11 items-center justify-center rounded-[12px]" style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}>
            <Unlock size={20} />
          </div>
          <div className="text-xs font-semibold">{t("systools:unlocker.emptyTitle")}</div>
          <div className="max-w-[400px] text-pretty text-[11.5px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("systools:unlocker.emptyDesc")}
          </div>
        </div>
      )}

      {draftDirty && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2 text-center">
          <div className="text-xs font-semibold">{t("systools:unlocker.dirtyTitle")}</div>
          <div className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("systools:unlocker.dirtyDesc")}
          </div>
          <MoteHaloButton size="sm" variant="primary" onClick={onScanDraft}>{t("systools:unlocker.scanNow")}</MoteHaloButton>
        </div>
      )}

      {hasTarget && scanning && !isDraftSynced && (
        <div className="flex h-full min-h-[160px] items-center justify-center gap-2 text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          <RefreshCw size={14} className="animate-spin" />
          <span>{t("systools:unlocker.scanningHint")}</span>
        </div>
      )}

      {isDraftSynced && scan && !scan.exists && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2 text-center">
          <CheckCircle2 size={28} style={{ color: "var(--motehalo-success-text)" }} />
          <div className="text-xs font-semibold">{t("systools:unlocker.notExistsTitle")}</div>
          <div className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {scan.notice || t("systools:unlocker.notExistsFallback")}
          </div>
        </div>
      )}

      {isDraftSynced && scan && scan.exists && !hasLocks && (
        <div className="flex h-full min-h-[160px] flex-col items-center justify-center gap-2.5 text-center">
          <div className="flex h-12 w-12 items-center justify-center rounded-full" style={{ backgroundColor: "var(--motehalo-success-soft)", color: "var(--motehalo-success-text)" }}>
            <ShieldCheck size={24} />
          </div>
          <div className="text-[13px] font-semibold">{t("systools:unlocker.noLocksTitle")}</div>
          <div className="max-w-[380px] text-[11.5px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("systools:unlocker.noLocksDesc")}
            {scan.isReadOnly ? t("systools:unlocker.readOnlyNote") : ""}
          </div>
        </div>
      )}

      {isDraftSynced && scan && hasLocks && (
        <div className={`flex flex-col ${compact ? "gap-1.5" : "gap-2"}`}>
          {processes.map((proc) => (
            <div key={proc.pid} className={`flex flex-col rounded-[10px] transition-colors ${compact ? "gap-1.5 p-2" : "gap-2 p-3"}`} style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <div
                    className={`flex shrink-0 items-center justify-center rounded-[8px] font-mono text-[11px] font-bold ${compact ? "h-7 w-7" : "h-8 w-8"}`}
                    style={{
                      backgroundColor: proc.isCriticalSystem ? "var(--motehalo-surface)" : "var(--motehalo-accent-soft)",
                      color: proc.isCriticalSystem ? "var(--motehalo-text-tertiary)" : "var(--motehalo-accent-text)",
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
                      {proc.handleCount > 0 && (
                        <MoteHaloBadge tone="accent">
                          {proc.handleCount === 1
                            ? t("systools:unlocker.handlesCountOne")
                            : t("systools:unlocker.handlesCount", { count: proc.handleCount })}
                        </MoteHaloBadge>
                      )}
                      {proc.isCriticalSystem ? (
                        <MoteHaloBadge tone="neutral">{t("systools:unlocker.badgeCritical")}</MoteHaloBadge>
                      ) : proc.isExplorer ? (
                        <MoteHaloBadge tone="warning">{t("systools:unlocker.badgeExplorer")}</MoteHaloBadge>
                      ) : proc.requiresAdmin ? (
                        <MoteHaloBadge tone="warning">{t("systools:unlocker.badgeAdmin")}</MoteHaloBadge>
                      ) : (
                        <MoteHaloBadge tone="success">{t("systools:unlocker.badgeDirect")}</MoteHaloBadge>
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
                      {t("systools:unlocker.releaseHandles")}
                    </MoteHaloButton>
                  )}
                  {!proc.isCriticalSystem && !proc.isExplorer && (
                    <MoteHaloButton size="sm" variant="danger" className="h-7" disabled={busyAction !== null} onClick={() => onRequestKillProc(proc)}>
                      {t("systools:unlocker.killProcess")}
                    </MoteHaloButton>
                  )}
                  {proc.exePath && (
                    <MoteHaloIconButton size="sm" title={t("systools:unlocker.revealExeTitle")} onClick={() => onRevealExe(proc.exePath!)}>
                      <FolderOpen size={12} />
                    </MoteHaloIconButton>
                  )}
                </div>
              </div>

              {showDetails && (
                <div className="flex flex-col gap-1 rounded-[8px] px-2.5 py-2 font-mono text-[10.5px]" style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-secondary)" }}>
                  {proc.exePath && <div className="truncate">{t("systools:unlocker.programPrefix", { path: proc.exePath })}</div>}
                  {(proc.handles ?? []).slice(0, 6).map((h) => (
                    <div key={`${proc.pid}-${h.handleValue}`} className="truncate">
                      {t("systools:unlocker.handlePrefix", { hex: h.handleValue.toString(16).toUpperCase(), path: h.objectPath })}
                    </div>
                  ))}
                  {(proc.handles ?? []).length > 6 && (
                    <div style={{ color: "var(--motehalo-text-tertiary)" }}>{t("systools:unlocker.moreHandles", { count: (proc.handles ?? []).length - 6 })}</div>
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
};
