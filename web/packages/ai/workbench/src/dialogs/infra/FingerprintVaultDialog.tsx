import React, { useState } from "react";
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
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloIconButton, MoteHaloInput } from "@motehalo/core-design-system";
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
  onClose,
  onGenerate,
  onCaptureHost,
  onUpsert,
  onDelete,
  onCopyText,
}) => {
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

  const handleQuickGenerate = async () => {
    setBusyAction("generate");
    try {
      await onGenerate(`${label} 隔离指纹 #${profiles.length + 1}`, platform);
    } finally {
      setBusyAction((cur) => (cur === "generate" ? null : cur));
    }
  };

  const handleCaptureHost = async () => {
    setBusyAction("capture");
    try {
      await onCaptureHost(platform, `${label} 宿主采集指纹`);
    } finally {
      setBusyAction((cur) => (cur === "capture" ? null : cur));
    }
  };

  const handleSave = async () => {
    if (!name.trim()) return;
    setBusyAction("save");
    try {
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
    } finally {
      setBusyAction((cur) => (cur === "save" ? null : cur));
    }
  };

  const sourceLabel = (src?: string) => {
    if (src === "captured" || src === "captured_host") return "宿主采集";
    if (src === "manual") return "手动配置";
    return "合规生成";
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title="粘性设备指纹库"
      size="lg"
      fixedHeight="560px"
      footer={
        <>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={busyAction === "capture"}
            icon={busyAction === "capture" ? <Loader2 size={12} className="animate-spin" /> : <Download size={12} />}
            onClick={() => void handleCaptureHost()}
          >
            只读采集 {label} 宿主指纹
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={busyAction === "generate"}
            icon={busyAction === "generate" ? <Loader2 size={12} className="animate-spin" /> : <Sparkles size={12} />}
            data-testid="fingerprint-generate-btn"
            onClick={() => void handleQuickGenerate()}
          >
            一键生成合规指纹
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="primary" onClick={onClose}>
            完成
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
                尚未创建持久化设备指纹档案
              </div>
              <p className="max-w-[320px] text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                默认情况下每个多开实例会自动生成并永久固定一份独立指纹。需要跨重装/跨设备复现同一账号稳定环境时，可在此创建持久化指纹档案并绑定。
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
                          title="复制完整指纹 JSON"
                          aria-label={`复制指纹 ${fp.name}`}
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
                              `指纹 ${fp.name}`,
                            )
                          }
                        >
                          <Copy size={12} />
                        </MoteHaloIconButton>
                      )}
                      <MoteHaloIconButton size="sm" title="编辑指纹档案" aria-label={`编辑指纹 ${fp.name}`} onClick={() => loadForEdit(fp)}>
                        <Edit3 size={12} />
                      </MoteHaloIconButton>
                      <MoteHaloIconButton
                        size="sm"
                        variant="danger"
                        title="删除指纹档案"
                        aria-label={`删除指纹 ${fp.name}`}
                        onClick={() => void onDelete(fp.id)}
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
              {editingId ? "编辑指纹档案" : "手动创建指纹档案"}
            </span>
            {editingId && (
              <button
                type="button"
                onClick={resetForm}
                className="cursor-pointer text-[11px] hover:underline"
                style={{ color: "var(--motehalo-accent)" }}
              >
                切回新建
              </button>
            )}
          </div>

          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>档案名称</label>
            <MoteHaloInput value={name} onChange={(e) => setName(e.target.value)} placeholder="如：主力美区工作机" />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>备注</label>
            <MoteHaloInput value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="用途说明（可选）" />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>telemetry.machineId（64位十六进制，留空自动生成）</label>
            <MoteHaloInput className="font-mono text-[11px]" value={machineId} onChange={(e) => setMachineId(e.target.value)} placeholder="留空自动生成合规值" />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>telemetry.devDeviceId（UUIDv4）</label>
            <MoteHaloInput className="font-mono text-[11px]" value={devDeviceId} onChange={(e) => setDevDeviceId(e.target.value)} placeholder="留空自动生成" />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>telemetry.sqmId（花括号大写 UUID）</label>
            <MoteHaloInput className="font-mono text-[11px]" value={sqmId} onChange={(e) => setSqmId(e.target.value)} placeholder="留空自动生成" />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>storage.serviceMachineId</label>
            <MoteHaloInput className="font-mono text-[11px]" value={serviceMachineId} onChange={(e) => setServiceMachineId(e.target.value)} placeholder="留空自动生成" />
          </div>
          <div>
            <label className="mb-1 block text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>CLI machine_id</label>
            <MoteHaloInput className="font-mono text-[11px]" value={cliMachineId} onChange={(e) => setCliMachineId(e.target.value)} placeholder="留空自动生成" />
          </div>

          <div className="mt-auto flex items-center justify-between gap-2 pt-2">
            <span className="flex items-center gap-1 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              <ShieldCheck size={12} /> 不触碰系统全局配置
            </span>
            <MoteHaloButton
              size="sm"
              variant="primary"
              disabled={busyAction === "save" || !name.trim()}
              onClick={() => void handleSave()}
            >
              {editingId ? "保存修改" : "保存档案"}
            </MoteHaloButton>
          </div>
        </div>
      </div>
    </MoteHaloDialogFrame>
  );
};
