import React, { useRef, useState } from "react";
import {
  Copy,
  Download,
  Edit3,
  Fingerprint,
  Loader2,
  ShieldCheck,
  Sparkles,
  Trash2,
} from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloConfirmDialog, MoteHaloDialogFrame, MoteHaloIconButton, MoteHaloInput } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { getAIPlatformPlugin, type DeviceFingerprintProfile } from "@motehalo/ai-sdk";

export interface FingerprintProfileInput {
  readonly id?: string;
  readonly name: string;
  readonly platformHint?: string;
  readonly machineId?: string;
  readonly macMachineId?: string;
  readonly devDeviceId?: string;
  readonly sqmId?: string;
  readonly serviceMachineId?: string;
  readonly cliMachineId?: string;
  readonly notes?: string;
}

export interface FingerprintVaultDialogProps {
  readonly open: boolean;
  readonly platform: string;
  readonly profiles: readonly DeviceFingerprintProfile[];
  readonly fingerprintInstanceCounts?: Readonly<Record<string, number>>;
  readonly fingerprintAccountCounts?: Readonly<Record<string, number>>;
  readonly onClose: () => void;
  readonly onGenerate: (name: string, platformHint?: string) => Promise<DeviceFingerprintProfile | null>;
  readonly onCaptureHost: (platform: string, name?: string) => Promise<DeviceFingerprintProfile | null>;
  readonly onUpsert: (input: FingerprintProfileInput) => Promise<DeviceFingerprintProfile | null>;
  readonly onDelete: (id: string) => Promise<boolean>;
  readonly onCopyText?: (text: string, label: string) => void;
}

const shortHash = (val?: string) => {
  if (!val) return "—";
  if (val.length <= 14) return val;
  return `${val.slice(0, 8)}…${val.slice(-4)}`;
};

export const FingerprintVaultDialog: React.FC<FingerprintVaultDialogProps> = ({
  open,
  platform,
  profiles,
  fingerprintInstanceCounts,
  fingerprintAccountCounts,
  onClose,
  onGenerate,
  onCaptureHost,
  onUpsert,
  onDelete,
  onCopyText,
}) => {
  useAppLocale();
  const [editingId, setEditingId] = useState<string | undefined>(undefined);
  const [name, setName] = useState("");
  const [notes, setNotes] = useState("");
  const [machineId, setMachineId] = useState("");
  const [macMachineId, setMacMachineId] = useState("");
  const [devDeviceId, setDevDeviceId] = useState("");
  const [sqmId, setSqmId] = useState("");
  const [serviceMachineId, setServiceMachineId] = useState("");
  const [cliMachineId, setCliMachineId] = useState("");
  const [busyAction, setBusyAction] = useState<null | "capture" | "generate" | "save">(null);
  const [deleteTarget, setDeleteTarget] = useState<DeviceFingerprintProfile | null>(null);
  const [deleting, setDeleting] = useState(false);
  const deleteBusyRef = useRef(false);
  const actionBusyRef = useRef(false);
  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleteBusyRef.current) return;
    deleteBusyRef.current = true;
    setDeleting(true);
    try {
      if (await onDelete(deleteTarget.id)) setDeleteTarget(null);
    } finally {
      deleteBusyRef.current = false;
      setDeleting(false);
    }
  };

  const label = getAIPlatformPlugin(platform)?.displayName ?? platform;

  const resetForm = () => {
    setEditingId(undefined);
    setName("");
    setNotes("");
    setMachineId("");
    setMacMachineId("");
    setDevDeviceId("");
    setSqmId("");
    setServiceMachineId("");
    setCliMachineId("");
  };

  const loadForEdit = (fp: DeviceFingerprintProfile) => {
    setEditingId(fp.id);
    setName(fp.name);
    setNotes(fp.notes ?? "");
    setMachineId(fp.machineId);
    setMacMachineId(fp.macMachineId);
    setDevDeviceId(fp.devDeviceId);
    setSqmId(fp.sqmId);
    setServiceMachineId(fp.serviceMachineId);
    setCliMachineId(fp.cliMachineId ?? "");
  };

  const runAction = async (kind: "capture" | "generate" | "save", fn: () => Promise<void>) => {
    if (actionBusyRef.current) return;
    actionBusyRef.current = true;
    setBusyAction(kind);
    try {
      await fn();
    } finally {
      actionBusyRef.current = false;
      setBusyAction(null);
    }
  };

  const handleQuickGenerate = async () => {
    await runAction("generate", async () => {
      await onGenerate(t("aiWorkbench:fingerprintVault.defaultIsolatedName", { label, index: profiles.length + 1 }), platform);
    });
  };

  const handleCaptureHost = async () => {
    await runAction("capture", async () => {
      await onCaptureHost(platform, t("aiWorkbench:fingerprintVault.defaultHostName", { label }));
    });
  };

  const handleSave = async () => {
    if (!name.trim()) return;
    await runAction("save", async () => {
      const saved = await onUpsert({
        id: editingId,
        name: name.trim(),
        platformHint: platform,
        machineId: machineId.trim() || undefined,
        macMachineId: macMachineId.trim() || undefined,
        devDeviceId: devDeviceId.trim() || undefined,
        sqmId: sqmId.trim() || undefined,
        serviceMachineId: serviceMachineId.trim() || undefined,
        cliMachineId: cliMachineId.trim() || undefined,
        notes: notes.trim(),
      });
      if (saved) resetForm();
    });
  };

  const sourceLabel = (src?: string) => {
    if (src === "captured" || src === "captured_host") return t("aiWorkbench:fingerprintVault.sourceCaptured");
    if (src === "manual") return t("aiWorkbench:fingerprintVault.sourceManual");
    return t("aiWorkbench:fingerprintVault.sourceGenerated");
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:fingerprintVault.dialogTitle")}
      size="lg"
      fixedHeight="560px"
      footer={
        <>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={busyAction !== null}
            icon={busyAction === "capture" ? <Loader2 size={12} className="animate-spin" /> : <Download size={12} />}
            onClick={() => void handleCaptureHost()}
          >
            {t("aiWorkbench:fingerprintVault.captureBtn", { label })}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={busyAction !== null}
            icon={busyAction === "generate" ? <Loader2 size={12} className="animate-spin" /> : <Sparkles size={12} />}
            data-testid="fingerprint-generate-btn"
            onClick={() => void handleQuickGenerate()}
          >
            {t("aiWorkbench:fingerprintVault.generateBtn")}
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="primary" onClick={onClose}>
            {t("aiWorkbench:fingerprintVault.done")}
          </MoteHaloButton>
        </>
      }
    >
      <div className="grid h-full min-h-0 grid-cols-1 gap-3 md:grid-cols-12">
        <div className="flex min-h-0 flex-col gap-2 overflow-y-auto pr-1 md:col-span-7">
          {profiles.length === 0 ? (
            <div
              className="flex flex-1 flex-col items-center justify-center gap-2 rounded-[12px] p-6 text-center"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px dashed var(--motehalo-border-strong)" }}
            >
              <Fingerprint size={22} style={{ color: "var(--motehalo-text-tertiary)" }} />
              <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("aiWorkbench:fingerprintVault.emptyTitle")}
              </div>
              <p className="max-w-[320px] text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:fingerprintVault.emptyDesc")}
              </p>
            </div>
          ) : (
            profiles.map((fp) => {
              const isEditing = editingId === fp.id;
              return (
                <div
                  key={fp.id}
                  data-testid={`fingerprint-item-${fp.id}`}
                  className="flex flex-col gap-1.5 rounded-[11px] p-2.5"
                  style={{
                    backgroundColor: "var(--motehalo-surface)",
                    border: isEditing ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                  }}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                          {fp.name}
                        </span>
                        <MoteHaloBadge tone={fp.source === "captured_host" ? "accent" : "neutral"}>
                          {sourceLabel(fp.source)}
                        </MoteHaloBadge>
                        {fp.platformHint && <MoteHaloBadge tone="purple">{fp.platformHint}</MoteHaloBadge>}
                      </div>
                      {fp.notes && (
                        <div className="mt-0.5 truncate text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                          {fp.notes}
                        </div>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {onCopyText && (
                        <MoteHaloIconButton
                          size="sm"
                          title={t("aiWorkbench:fingerprintVault.copyJsonTitle")}
                          aria-label={t("aiWorkbench:fingerprintVault.copyAria", { name: fp.name })}
                          onClick={() =>
                            onCopyText(
                              JSON.stringify(
                                {
                                  machineId: fp.machineId,
                                  macMachineId: fp.macMachineId,
                                  devDeviceId: fp.devDeviceId,
                                  sqmId: fp.sqmId,
                                  serviceMachineId: fp.serviceMachineId,
                                  cliMachineId: fp.cliMachineId,
                                },
                                null,
                                2,
                              ),
                              t("aiWorkbench:fingerprintVault.copyLabel", { name: fp.name }),
                            )
                          }
                        >
                          <Copy size={12} />
                        </MoteHaloIconButton>
                      )}
                      <MoteHaloIconButton size="sm" title={t("aiWorkbench:fingerprintVault.editTitle")} aria-label={t("aiWorkbench:fingerprintVault.editAria", { name: fp.name })} onClick={() => loadForEdit(fp)}>
                        <Edit3 size={12} />
                      </MoteHaloIconButton>
                      <MoteHaloIconButton
                        size="sm"
                        variant="danger"
                        title={t("aiWorkbench:fingerprintVault.deleteTitle")}
                        aria-label={t("aiWorkbench:fingerprintVault.deleteAria", { name: fp.name })}
                        onClick={() => setDeleteTarget(fp)}
                      >
                        <Trash2 size={12} />
                      </MoteHaloIconButton>
                    </div>
                  </div>

                  <div
                    className="grid grid-cols-2 gap-x-3 gap-y-0.5 rounded-[8px] px-2.5 py-1.5 font-mono text-[10px]"
                    style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
                  >
                    <span title={fp.machineId}>machineId: {shortHash(fp.machineId)}</span>
                    <span title={fp.devDeviceId}>devDeviceId: {shortHash(fp.devDeviceId)}</span>
                    <span title={fp.sqmId}>sqmId: {shortHash(fp.sqmId)}</span>
                    <span title={fp.serviceMachineId}>serviceId: {shortHash(fp.serviceMachineId)}</span>
                  </div>
                </div>
              );
            })
          )}
        </div>

        <div
          className="flex flex-col gap-2 overflow-y-auto rounded-[12px] p-3 md:col-span-5"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {editingId ? t("aiWorkbench:fingerprintVault.formEditTitle") : t("aiWorkbench:fingerprintVault.formCreateTitle")}
            </span>
            {editingId && (
              <button
                type="button"
                onClick={resetForm}
                className="cursor-pointer text-[11px] hover:underline"
                style={{ color: "var(--motehalo-accent-text)" }}
              >
                {t("aiWorkbench:fingerprintVault.switchToCreate")}
              </button>
            )}
          </div>

          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:fingerprintVault.nameLabel")}</label>
            <MoteHaloInput value={name} onChange={(e) => setName(e.target.value)} placeholder={t("aiWorkbench:fingerprintVault.namePlaceholder")} />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:fingerprintVault.notesLabel")}</label>
            <MoteHaloInput value={notes} onChange={(e) => setNotes(e.target.value)} placeholder={t("aiWorkbench:fingerprintVault.notesPlaceholder")} />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:fingerprintVault.machineIdLabel")}</label>
            <MoteHaloInput className="font-mono text-[11px]" value={machineId} onChange={(e) => setMachineId(e.target.value)} placeholder={t("aiWorkbench:fingerprintVault.machineIdPlaceholder")} />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:fingerprintVault.devDeviceIdLabel")}</label>
            <MoteHaloInput className="font-mono text-[11px]" value={devDeviceId} onChange={(e) => setDevDeviceId(e.target.value)} placeholder={t("aiWorkbench:fingerprintVault.autoGenPlaceholder")} />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:fingerprintVault.sqmIdLabel")}</label>
            <MoteHaloInput className="font-mono text-[11px]" value={sqmId} onChange={(e) => setSqmId(e.target.value)} placeholder={t("aiWorkbench:fingerprintVault.autoGenPlaceholder")} />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:fingerprintVault.serviceMachineIdLabel")}</label>
            <MoteHaloInput className="font-mono text-[11px]" value={serviceMachineId} onChange={(e) => setServiceMachineId(e.target.value)} placeholder={t("aiWorkbench:fingerprintVault.autoGenPlaceholder")} />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("aiWorkbench:fingerprintVault.cliMachineIdLabel")}</label>
            <MoteHaloInput className="font-mono text-[11px]" value={cliMachineId} onChange={(e) => setCliMachineId(e.target.value)} placeholder={t("aiWorkbench:fingerprintVault.autoGenPlaceholder")} />
          </div>

          <div className="mt-auto flex items-center justify-between gap-2 pt-2">
            <span className="flex items-center gap-1 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              <ShieldCheck size={12} /> {t("aiWorkbench:fingerprintVault.noGlobalHint")}
            </span>
            <MoteHaloButton
              size="sm"
              variant="primary"
              disabled={busyAction !== null || !name.trim()}
              onClick={() => void handleSave()}
            >
              {editingId ? t("aiWorkbench:fingerprintVault.saveChanges") : t("aiWorkbench:fingerprintVault.saveProfile")}
            </MoteHaloButton>
          </div>
        </div>
      </div>
      <MoteHaloConfirmDialog
        open={deleteTarget !== null}
        danger
        busy={deleting}
        title={t("aiWorkbench:fingerprintVault.deleteConfirmTitle")}
        description={
          deleteTarget
            ? t("aiWorkbench:fingerprintVault.deleteConfirmDesc", {
                name: deleteTarget.name,
                count: fingerprintInstanceCounts?.[deleteTarget.id] ?? 0,
                accountCount: fingerprintAccountCounts?.[deleteTarget.id] ?? 0,
              })
            : ""
        }
        confirmLabel={t("aiWorkbench:fingerprintVault.deleteConfirmBtn")}
        onCancel={() => { if (!deleteBusyRef.current) setDeleteTarget(null); }}
        onConfirm={() => void handleConfirmDelete()}
      />
    </MoteHaloDialogFrame>
  );
};
