import "../locales/zh-CN";
import React, { useCallback, useEffect, useRef, useState } from "react";
import { Shield, ShieldAlert } from "lucide-react";
import { useAppEnvironment, useTraceBool } from "@motehalo/app-desktop-ipc";
import { MoteHaloButton, MoteHaloConfirmDialog, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { extractBaseName } from "../formatters";
import { SysToolsTraceKeys } from "../generated/traceKeys";
import type { LockingProcessInfo, UnlockerActionResult, UnlockerScanResult } from "../types";
import { UnlockerProcessCanvas, UnlockerTargetHeader } from "./FileUnlockerParts";

export interface FileUnlockerCoreProps {
  readonly targetPath: string;
  readonly onTargetPathChange: (next: string) => void;
  readonly compact?: boolean;
  readonly autoScanOnMount?: boolean;
}

export const FileUnlockerCore: React.FC<FileUnlockerCoreProps> = ({
  targetPath,
  onTargetPathChange,
  compact = false,
  autoScanOnMount = true,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const [draftPath, setDraftPath] = useState(targetPath);
  const [scan, setScan] = useState<UnlockerScanResult | null>(null);
  const [scanning, setScanning] = useState(false);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [showDetails, setShowDetails] = useTraceBool(SysToolsTraceKeys.systoolsUnlockerShowDetails);
  const [moreOpen, setMoreOpen] = useState(false);
  const [dragActive, setDragActive] = useState(false);
  const [renameOpen, setRenameOpen] = useState(false);
  const [renameDraft, setRenameDraft] = useState("");
  const [confirmPermanent, setConfirmPermanent] = useState(false);
  const [confirmKillProc, setConfirmKillProc] = useState<LockingProcessInfo | null>(null);
  const [lastActionResult, setLastActionResult] = useState<UnlockerActionResult | null>(null);

  const moreRef = useRef<HTMLDivElement | null>(null);
  const scanSeqRef = useRef(0);
  const lastScannedInputRef = useRef("");
  const [scannedInput, setScannedInput] = useState("");

  useEffect(() => { setDraftPath(targetPath); }, [targetPath]);

  const runScan = useCallback(
    async (pathToScan: string) => {
      const clean = pathToScan.trim();
      if (!clean) {
        lastScannedInputRef.current = "";
        setScannedInput("");
        setScan(null);
        return;
      }
      lastScannedInputRef.current = clean;
      const seq = ++scanSeqRef.current;
      setScanning(true);
      try {
        const res = await env.backend.call("systools.unlockerScan", { targetPath: clean });
        if (seq === scanSeqRef.current) {
          setScan(res);
          setScannedInput(clean);
        }
      } catch (err) {
        if (seq === scanSeqRef.current) showMoteHaloToast(err instanceof Error ? err.message : t("systools:unlocker.scanFailed"), { id: "systools-unlocker-scan-error", tone: "error" });
      } finally {
        if (seq === scanSeqRef.current) setScanning(false);
      }
    },
    [env],
  );

  useEffect(() => {
    const clean = targetPath.trim();
    if (autoScanOnMount && clean && clean !== lastScannedInputRef.current) void runScan(clean);
  }, [autoScanOnMount, targetPath, runScan]);

  useEffect(() => {
    if (!moreOpen) return;
    const onDown = (e: MouseEvent) => { if (moreRef.current && !moreRef.current.contains(e.target as Node)) setMoreOpen(false); };
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") setMoreOpen(false); };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [moreOpen]);

  const applyTargetAndScan = useCallback(
    (nextPath: string) => {
      const clean = nextPath.trim();
      setDraftPath(clean);
      setLastActionResult(null);
      setRenameOpen(false);
      onTargetPathChange(clean);
      if (clean) void runScan(clean);
      else setScan(null);
    },
    [onTargetPathChange, runScan],
  );

  const runAction = async (label: string, payload: Record<string, unknown>, elevated = false) => {
    setBusyAction(label);
    setMoreOpen(false);
    try {
      const res = await (elevated
        ? env.backend.call("systools.unlockerElevatedAction", payload)
        : env.backend.call("systools.unlockerAction", payload));
      setLastActionResult(res);
      showMoteHaloToast(res.message || t(res.success ? "systools:unlocker.actionDone" : "systools:unlocker.actionPartial"));
      if (res.newPath) applyTargetAndScan(res.newPath);
      else if (draftPath.trim()) await runScan(draftPath);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("systools:unlocker.actionFailed"), { id: "systools-unlocker-action-error", tone: "error" });
    } finally {
      setBusyAction(null);
    }
  };

  const handleDrop = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setDragActive(false);
    const f = e.dataTransfer.files?.[0] as (File & { path?: string }) | undefined;
    if (f?.path) { applyTargetAndScan(f.path); return; }
    const text = e.dataTransfer.getData("text/plain")?.trim();
    if (text) applyTargetAndScan(text.replace(/^"|"$/g, ""));
  };

  const processes = scan?.processes ?? [];
  const trimmedDraft = draftPath.trim();
  const hasTarget = Boolean(trimmedDraft);
  const isDraftSynced = Boolean(scan) && Boolean(scannedInput) && trimmedDraft === scannedInput;
  const draftDirty = hasTarget && !scanning && !isDraftSynced;
  const actionTargetPath = isDraftSynced && scan?.targetPath ? scan.targetPath : trimmedDraft;
  const canDelete = isDraftSynced && Boolean(scan?.exists);
  const hasLocks = isDraftSynced && processes.length > 0;
  const needElevatedPrompt =
    isDraftSynced && !scan?.isElevated && (Boolean(scan?.hasProtectedLocks) || Boolean(lastActionResult?.needsAdminForResidual));

  return (
    <div
      className={`flex min-h-0 flex-1 flex-col ${compact ? "gap-2 p-2.5" : "gap-3 p-0"}`}
      onDragOver={(e) => { e.preventDefault(); if (!dragActive) setDragActive(true); }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragActive(false); }}
      onDrop={handleDrop}
    >
      <UnlockerTargetHeader
        compact={compact}
        draftPath={draftPath}
        scan={scan}
        scanning={scanning}
        dragActive={dragActive}
        hasTarget={hasTarget}
        hasLocks={hasLocks}
        canDelete={canDelete}
        isDraftSynced={isDraftSynced}
        draftDirty={draftDirty}
        busyAction={busyAction}
        moreOpen={moreOpen}
        moreRef={moreRef}
        renameOpen={renameOpen}
        renameDraft={renameDraft}
        onChangeDraftPath={setDraftPath}
        onScanDraft={() => applyTargetAndScan(draftPath)}
        onPickTarget={() =>
          void env.backend.call("host.pickPath", {
            title: t("systools:unlocker.pickTitle"),
          })
            .then((res) => { if (res.path) applyTargetAndScan(res.path); })
            .catch((err) => showMoteHaloToast(err instanceof Error ? err.message : t("systools:unlocker.pickFailed"), { id: "systools-unlocker-pick-error", tone: "error" }))
        }
        onUnlock={() => void runAction("unlock", { targetPath: actionTargetPath, action: "unlock", terminateIfLocked: false })}
        onDeleteTrash={() => void runAction("delete-trash", { targetPath: actionTargetPath, action: "delete", deleteMode: "trash", terminateIfLocked: false })}
        onToggleMore={() => setMoreOpen((v) => !v)}
        onRequestPermanentDelete={() => { setMoreOpen(false); setConfirmPermanent(true); }}
        onOpenRename={() => { setMoreOpen(false); setRenameDraft(extractBaseName(draftPath)); setRenameOpen(true); }}
        onDeleteOnReboot={() => void runAction("delete-reboot", { targetPath: actionTargetPath, action: "delete", deleteMode: "reboot" })}
        onRevealTarget={() => { setMoreOpen(false); void env.backend.call("systools.revealInExplorer", { targetPath: draftPath.trim() }).catch(() => {}); }}
        onChangeRenameDraft={setRenameDraft}
        onConfirmRename={() => void runAction("rename", { targetPath: draftPath.trim(), action: "rename", newName: renameDraft.trim() })}
        onCloseRename={() => setRenameOpen(false)}
      />

      {needElevatedPrompt && (
        <div
          className={`flex flex-wrap items-center justify-between rounded-[11px] ${compact ? "gap-1.5 px-2.5 py-1.5 text-[11px] leading-4" : "gap-2.5 px-3.5 py-2.5 text-xs"}`}
          style={{ backgroundColor: "rgba(217, 119, 6, 0.09)", border: "1px solid rgba(217, 119, 6, 0.28)" }}
        >
          <div className="flex min-w-0 flex-1 items-center gap-1.5">
            <ShieldAlert size={compact ? 13 : 15} className="shrink-0 text-amber-500" />
            <span className={compact ? "line-clamp-2" : undefined} style={{ color: "var(--motehalo-text-primary)" }}>
              {t("systools:unlocker.elevatedPrompt")}
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <MoteHaloButton
              size="sm"
              variant="secondary"
              className={compact ? "h-6 px-2 text-[11px]" : "h-7"}
              icon={<Shield size={12} />}
              disabled={busyAction !== null}
              onClick={() => void runAction("elevated-unlock", { targetPath: draftPath.trim(), action: "unlock", terminateIfLocked: false }, true)}
            >
              {t("systools:unlocker.elevatedUnlock")}
            </MoteHaloButton>
            {canDelete && (
              <MoteHaloButton
                size="sm"
                variant="danger"
                className={compact ? "h-6 px-2 text-[11px]" : "h-7"}
                disabled={busyAction !== null}
                onClick={() => void runAction("elevated-delete", { targetPath: draftPath.trim(), action: "delete", deleteMode: "trash", terminateIfLocked: false }, true)}
              >
                {t("systools:unlocker.elevatedDelete")}
              </MoteHaloButton>
            )}
          </div>
        </div>
      )}

      <UnlockerProcessCanvas
        compact={compact}
        hasTarget={hasTarget}
        draftDirty={draftDirty}
        scanning={scanning}
        isDraftSynced={isDraftSynced}
        hasLocks={hasLocks}
        scan={scan}
        processes={processes}
        showDetails={showDetails}
        busyAction={busyAction}
        onToggleDetails={() => setShowDetails((v) => !v)}
        onScanDraft={() => applyTargetAndScan(draftPath)}
        onUnlockPid={(pid) => void runAction(`unlock-${pid}`, { targetPath: draftPath.trim(), action: "unlock", pids: [pid] })}
        onRequestKillProc={(proc) => {
          if (!proc.isCriticalSystem && !proc.isExplorer) setConfirmKillProc(proc);
        }}
        onRevealExe={(exePath) => void env.backend.call("systools.revealInExplorer", { targetPath: exePath }).catch(() => {})}
      />

      <MoteHaloConfirmDialog
        open={confirmPermanent}
        danger
        title={t("systools:unlocker.confirmPermTitle")}
        description={t("systools:unlocker.confirmPermDesc", { name: extractBaseName(draftPath) || draftPath })}
        confirmLabel={t("systools:unlocker.confirmPermBtn")}
        onCancel={() => setConfirmPermanent(false)}
        onConfirm={() => {
          setConfirmPermanent(false);
          void runAction("delete-permanent", { targetPath: actionTargetPath, action: "delete", deleteMode: "permanent", terminateIfLocked: false });
        }}
      />

      <MoteHaloConfirmDialog
        open={confirmKillProc !== null}
        danger
        title={t("systools:unlocker.confirmKillTitle")}
        description={
          confirmKillProc
            ? t("systools:unlocker.confirmKillDesc", { name: confirmKillProc.name, pid: confirmKillProc.pid })
            : ""
        }
        confirmLabel={t("systools:unlocker.confirmKillBtn")}
        onCancel={() => setConfirmKillProc(null)}
        onConfirm={() => {
          const target = confirmKillProc;
          setConfirmKillProc(null);
          if (!target) return;
          void runAction(`kill-${target.pid}`, { targetPath: draftPath.trim(), action: "terminate", pids: [target.pid] }, target.requiresAdmin);
        }}
      />
    </div>
  );
};
