import React, { useCallback, useEffect, useRef, useState } from "react";
import { Shield, ShieldAlert } from "lucide-react";
import { useAppEnvironment, useTraceBool } from "@mote/app-desktop-ipc";
import { MoteButton, MoteConfirmDialog, showMoteToast } from "@mote/core-design-system";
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
        if (seq === scanSeqRef.current) showMoteToast(err instanceof Error ? err.message : "扫描文件占用失败");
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
      showMoteToast(res.message || (res.success ? "操作完成" : "操作未完全成功"));
      if (res.newPath) applyTargetAndScan(res.newPath);
      else if (draftPath.trim()) await runScan(draftPath);
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "执行操作失败");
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
      className={`flex min-h-0 flex-1 flex-col gap-3 ${compact ? "p-3.5" : "p-0"}`}
      onDragOver={(e) => { e.preventDefault(); if (!dragActive) setDragActive(true); }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragActive(false); }}
      onDrop={handleDrop}
    >
      <UnlockerTargetHeader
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
        onPickFile={() =>
          void env.backend.call("host.pickFile", { title: "选择需要解除占用或删除的文件" })
            .then((res) => { if (res.path) applyTargetAndScan(res.path); })
            .catch((err) => showMoteToast(err instanceof Error ? err.message : "选择文件失败"))
        }
        onPickFolder={() =>
          void env.backend.call("host.pickDirectory", { title: "选择需要解除占用或删除的文件夹" })
            .then((res) => { if (res.path) applyTargetAndScan(res.path); })
            .catch((err) => showMoteToast(err instanceof Error ? err.message : "选择文件夹失败"))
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
          className="flex flex-wrap items-center justify-between gap-2.5 rounded-[11px] px-3.5 py-2.5 text-xs"
          style={{ backgroundColor: "rgba(217, 119, 6, 0.09)", border: "1px solid rgba(217, 119, 6, 0.28)" }}
        >
          <div className="flex min-w-0 items-center gap-2">
            <ShieldAlert size={15} className="shrink-0 text-amber-500" />
            <span style={{ color: "var(--mote-text-primary)" }}>
              部分锁定进程权限高于当前账户；普通权限占用已最大限度处理。若本机具备管理员权限，可按需单次提权处理：
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <MoteButton
              size="sm"
              variant="secondary"
              className="h-7"
              icon={<Shield size={12} />}
              disabled={busyAction !== null}
              onClick={() => void runAction("elevated-unlock", { targetPath: draftPath.trim(), action: "unlock", terminateIfLocked: false }, true)}
            >
              按需提权解锁
            </MoteButton>
            {canDelete && (
              <MoteButton
                size="sm"
                variant="danger"
                className="h-7"
                disabled={busyAction !== null}
                onClick={() => void runAction("elevated-delete", { targetPath: draftPath.trim(), action: "delete", deleteMode: "trash", terminateIfLocked: false }, true)}
              >
                提权移入回收站
              </MoteButton>
            )}
          </div>
        </div>
      )}

      <UnlockerProcessCanvas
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
        onRequestKillProc={setConfirmKillProc}
        onRevealExe={(exePath) => void env.backend.call("systools.revealInExplorer", { targetPath: exePath }).catch(() => {})}
      />

      <MoteConfirmDialog
        open={confirmPermanent}
        danger
        title="确认彻底粉碎删除？"
        description={`将先解除占用并直接永久删除「${extractBaseName(draftPath) || draftPath}」，绕过系统回收站且不可恢复。`}
        confirmLabel="彻底删除"
        onCancel={() => setConfirmPermanent(false)}
        onConfirm={() => {
          setConfirmPermanent(false);
          void runAction("delete-permanent", { targetPath: actionTargetPath, action: "delete", deleteMode: "permanent", terminateIfLocked: false });
        }}
      />

      <MoteConfirmDialog
        open={confirmKillProc !== null}
        danger
        title="确认强制结束占用进程？"
        description={
          confirmKillProc
            ? confirmKillProc.isExplorer
              ? `进程 explorer.exe (PID ${confirmKillProc.pid}) 是 Windows 桌面与资源管理器，终止会导致桌面短暂重启。建议优先使用「释放句柄」。仍要结束吗？`
              : `强制终止「${confirmKillProc.name}」(PID ${confirmKillProc.pid})，该程序未保存的工作可能会丢失。`
            : ""
        }
        confirmLabel="确认结束"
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
