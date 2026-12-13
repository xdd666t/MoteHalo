import React, { useMemo, useState } from "react";
import {
  AlertTriangle,
  AppWindow,
  CheckCircle2,
  CopyPlus,
  Edit3,
  Fingerprint,
  FolderOpen,
  Globe,
  Layers,
  Loader2,
  Play,
  Plus,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Square,
  Terminal,
  Trash2,
  XCircle,
  ZapOff,
} from "lucide-react";
import { useAppEnvironment } from "@mote/app-desktop-ipc";
import { MoteBadge, MoteButton, MoteDialogFrame, MoteIconButton, MoteSwitch, showMoteToast } from "@mote/core-design-system";
import {
  maskIdentity,
  useAIPlatformPlugin,
  useAIStore,
  type DeviceFingerprintProfile,
  type InstancePreflightReport,
  type ManagedInstance,
  type PlatformSnapshot,
  type ProxyBindingConfig,
  type ProxyProbeResult,
  type ProxyProfileView,
} from "@mote/ai-sdk";
import { FingerprintVaultDialog, type FingerprintProfileInput } from "../dialogs/FingerprintVaultDialog";
import { InstanceEditorDialog, type ManagedInstanceForm } from "../dialogs/InstanceEditorDialog";
import { ProxyPoolDialog, type ProxyProfileInput } from "../dialogs/ProxyPoolDialog";

export interface InstancesPanelProps {
  readonly platform: string;
  readonly snapshot: PlatformSnapshot;
}

export const InstancesPanel: React.FC<InstancesPanelProps> = ({ platform, snapshot }) => {
  const env = useAppEnvironment();
  const plugin = useAIPlatformPlugin(platform);
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const [editorOpen, setEditorOpen] = useState(false);
  const [editingInstance, setEditingInstance] = useState<ManagedInstance | null>(null);
  const [proxyDialogOpen, setProxyDialogOpen] = useState(false);
  const [fpDialogOpen, setFpDialogOpen] = useState(false);
  const [busyInstance, setBusyInstance] = useState<{
    id: string;
    action: "start" | "stop" | "preflight" | "clone" | "delete" | "reset";
  } | null>(null);
  const [batchBusy, setBatchBusy] = useState(false);
  const [preflightReport, setPreflightReport] = useState<{ name: string; report: InstancePreflightReport } | null>(null);
  const [resetTarget, setResetTarget] = useState<ManagedInstance | null>(null);
  const [resetKeepPrefs, setResetKeepPrefs] = useState(true);

  const privacyMode = snapshot.globalSettings.privacyMode;
  const label = plugin?.displayName ?? snapshot.descriptor.displayName ?? platform;
  const accent = plugin?.brandColorLight ?? snapshot.descriptor.brandColorLight ?? "var(--mote-accent)";
  const scopedInstances = useMemo(
    () => snapshot.instances.filter((i) => i.platform === platform),
    [platform, snapshot.instances],
  );
  const runningCount = scopedInstances.filter((i) => i.running).length;
  const warningCount = scopedInstances.reduce((sum, i) => sum + (i.isolationWarnings?.length ?? 0), 0);

  const accountOptions = useMemo(
    () =>
      snapshot.accounts.map((a) => ({
        id: a.id,
        label: maskIdentity(a.projection.title || a.id, privacyMode),
      })),
    [privacyMode, snapshot.accounts],
  );
  const accountLabelById = useMemo(
    () => new Map(accountOptions.map((o) => [o.id, o.label])),
    [accountOptions],
  );

  const resolveVariantLabel = (variant?: string): string | null => {
    if (!variant) return null;
    const found = plugin?.instanceVariantOptions?.find((v) => v.value === variant);
    if (found) return found.label;
    if (variant === "ide") return "IDE";
    if (variant === "desktop") return "Desktop";
    return variant;
  };

  const isolationHint =
    plugin?.isolationHint ??
    "独立 --user-data-dir + 粘性设备指纹 + 加密代理池回环桥 + 遥测收敛；停机自动回采最新 Token，禁止同号并发双开。";

  const withInstanceBusy = async <T,>(
    id: string,
    action: "start" | "stop" | "preflight" | "clone" | "delete" | "reset",
    fn: () => Promise<T>,
  ): Promise<T | null> => {
    setBusyInstance({ id, action });
    try {
      return await fn();
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "实例操作失败");
      return null;
    } finally {
      setBusyInstance((cur) => (cur?.id === id && cur.action === action ? null : cur));
    }
  };

  const handleUpsertInstance = async (form: ManagedInstanceForm): Promise<ManagedInstance | null> => {
    try {
      const saved = (await env.backend.call(
        "ai.upsertInstance",
        form as unknown as Record<string, unknown>,
      )) as unknown as ManagedInstance;
      await loadPlatform(platform, true);
      showMoteToast(form.id ? "实例配置已更新" : "已创建多开实例");
      return saved;
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "保存实例失败");
      return null;
    }
  };

  const handleStartInstance = async (id: string, unboundBootstrap = false) => {
    await withInstanceBusy(id, "start", async () => {
      await env.backend.call("ai.startInstance", { id, unboundBootstrap });
      await loadPlatform(platform, true);
      showMoteToast(unboundBootstrap ? "隔离实例已初始化并启动" : "实例已启动");
    });
  };

  const handleStopInstance = async (id: string, force = false) => {
    await withInstanceBusy(id, "stop", async () => {
      await env.backend.call("ai.stopInstance", { id, force });
      await loadPlatform(platform, true);
      showMoteToast(force ? "已强制结束实例进程" : "实例已停止");
    });
  };

  const handleStopAll = async () => {
    setBatchBusy(true);
    try {
      const res = await env.backend.call("ai.stopAllInstances", { platform, force: false });
      await loadPlatform(platform, true);
      showMoteToast(`已停止 ${res?.stopped ?? 0} 个运行中实例`);
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "全部停止失败");
    } finally {
      setBatchBusy(false);
    }
  };

  const handlePreflight = async (inst: ManagedInstance) => {
    const report = await withInstanceBusy(inst.id, "preflight", async () => {
      return (await env.backend.call("ai.preflightInstance", {
        id: inst.id,
        probeNetwork: true,
      })) as unknown as InstancePreflightReport;
    });
    if (report) setPreflightReport({ name: inst.name, report });
  };

  const handleClone = async (inst: ManagedInstance) => {
    await withInstanceBusy(inst.id, "clone", async () => {
      await env.backend.call("ai.cloneInstance", { id: inst.id });
      await loadPlatform(platform, true);
      showMoteToast("已克隆为新隔离实例");
    });
  };

  const handleDelete = async (inst: ManagedInstance) => {
    await withInstanceBusy(inst.id, "delete", async () => {
      await env.backend.call("ai.deleteInstance", { id: inst.id });
      await loadPlatform(platform, true);
      showMoteToast("已删除实例");
    });
  };

  const handleResetProfile = async (id: string, preserveEditorPrefs: boolean) => {
    await withInstanceBusy(id, "reset", async () => {
      await env.backend.call("ai.resetInstanceProfile", { id, preserveEditorPrefs });
      await loadPlatform(platform, true);
      showMoteToast("已重置实例隔离目录");
    });
  };

  const handleFocus = async (id: string) => {
    await env.backend.call("ai.focusInstance", { id }).catch(() => {});
  };

  const openCreate = () => {
    setEditingInstance(null);
    setEditorOpen(true);
  };

  const openEdit = (inst: ManagedInstance) => {
    setEditingInstance(inst);
    setEditorOpen(true);
  };

  return (
    <div className="flex flex-col gap-3" data-testid={`instances-panel-${platform}`}>
      {/* 顶部控制条 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] px-3.5 py-2.5"
        style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}
      >
        <div className="flex min-w-0 items-center gap-2">
          <Layers size={15} style={{ color: accent }} className="shrink-0" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
              <span>{label} 多开隔离工作台</span>
              <MoteBadge tone={runningCount > 0 ? "success" : "neutral"}>
                运行中 {runningCount} / {scopedInstances.length}
              </MoteBadge>
              {warningCount > 0 && (
                <MoteBadge tone="warning">
                  <AlertTriangle size={10} className="mr-0.5 inline" />
                  {warningCount} 项隔离提醒
                </MoteBadge>
              )}
            </div>
            <div className="mt-0.5 text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
              {isolationHint}
            </div>
          </div>
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-1.5">
          <MoteButton
            size="sm"
            variant="secondary"
            icon={<Globe size={12} />}
            data-testid="instance-open-proxy-pool-btn"
            onClick={() => setProxyDialogOpen(true)}
          >
            代理池{snapshot.proxyProfiles.length > 0 ? ` (${snapshot.proxyProfiles.length})` : ""}
          </MoteButton>
          <MoteButton
            size="sm"
            variant="secondary"
            icon={<Fingerprint size={12} />}
            data-testid="instance-open-fp-vault-btn"
            onClick={() => setFpDialogOpen(true)}
          >
            设备指纹库{snapshot.fingerprintProfiles.length > 0 ? ` (${snapshot.fingerprintProfiles.length})` : ""}
          </MoteButton>
          {runningCount > 0 && (
            <MoteButton
              size="sm"
              variant="secondary"
              disabled={batchBusy}
              icon={<Square size={12} />}
              onClick={() => void handleStopAll()}
            >
              全部停止
            </MoteButton>
          )}
          <MoteButton
            size="sm"
            variant="primary"
            icon={<Plus size={13} />}
            data-testid="instance-create-btn"
            onClick={openCreate}
          >
            新建实例
          </MoteButton>
        </div>
      </div>

      {/* 实例列表 */}
      {scopedInstances.length === 0 ? (
        <div
          className="flex flex-col items-center justify-center gap-2.5 rounded-[14px] px-6 py-10 text-center"
          style={{ backgroundColor: "var(--mote-surface)", border: "1px dashed var(--mote-border-strong)" }}
        >
          <div className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            尚未创建 {label} 独立多开实例
          </div>
          <p className="max-w-[460px] text-[11px] leading-5" style={{ color: "var(--mote-text-tertiary)" }}>
            每个实例拥有独立数据目录、永久固定的粘性设备指纹与可选独立出口代理 IP（支持 Fail-Closed 门禁与 WebRTC/DNS 防泄露），互不串号且绝不触碰宿主主客户端。
          </p>
          <MoteButton size="sm" variant="primary" icon={<Plus size={12} />} onClick={openCreate}>
            创建第一个隔离多开实例
          </MoteButton>
        </div>
      ) : (
        <div className="grid gap-2.5" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(340px, 1fr))" }}>
          {scopedInstances.map((inst) => {
            const instBusyAction = busyInstance?.id === inst.id ? busyInstance.action : null;
            const busyLifecycle =
              instBusyAction === "start" ||
              instBusyAction === "stop" ||
              instBusyAction === "delete" ||
              instBusyAction === "reset";
            const boundLabel = inst.bindAccountId
              ? accountLabelById.get(inst.bindAccountId) || inst.bindAccountId
              : "未绑定（实例内手动登录）";
            const vLabel = resolveVariantLabel(inst.targetVariant);
            const hasWarnings = (inst.isolationWarnings?.length ?? 0) > 0;
            const needsBootstrap =
              Boolean(plugin?.supportsLocalStateBootstrap) && !inst.localStateReady && !inst.running;

            return (
              <div
                key={inst.id}
                data-testid={`instance-card-${inst.id}`}
                className="flex flex-col justify-between gap-2.5 rounded-[13px] p-3.5"
                style={{
                  backgroundColor: "var(--mote-surface)",
                  border: inst.running ? "1.5px solid var(--mote-success)" : "1px solid var(--mote-border)",
                  boxShadow: "var(--mote-shadow-card)",
                }}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="truncate text-[13px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {inst.name}
                      </span>
                      {inst.launchMode === "cli" && (
                        <MoteBadge tone="purple">
                          <Terminal size={10} className="mr-0.5 inline" />
                          CLI
                        </MoteBadge>
                      )}
                      {vLabel && <MoteBadge tone="neutral">{vLabel}</MoteBadge>}
                      {plugin?.supportsLocalStateBootstrap && (
                        <MoteBadge tone={inst.localStateReady ? "success" : "warning"}>
                          {inst.localStateReady ? "加密存储就绪" : "待初始化"}
                        </MoteBadge>
                      )}
                    </div>
                    <div className="mt-1 truncate text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
                      绑定账号：{boundLabel}
                    </div>
                  </div>
                  <MoteBadge tone={inst.running ? "success" : "neutral"} dot>
                    {inst.running ? (inst.lastPid ? `PID ${inst.lastPid}` : "运行中") : "已停止"}
                  </MoteBadge>
                </div>

                <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
                  <MoteBadge tone={inst.fingerprintMode === "system_default" ? "neutral" : "accent"}>
                    <Fingerprint size={10} className="mr-0.5 inline" />
                    {inst.fingerprintLabel || "自动隔离指纹"}
                    {inst.fingerprintShort ? ` · ${inst.fingerprintShort}` : ""}
                  </MoteBadge>
                  <MoteBadge tone={inst.proxy?.failClosed ? "success" : "neutral"}>
                    <Globe size={10} className="mr-0.5 inline" />
                    {inst.effectiveProxyLabel || "继承系统代理"}
                    {inst.lastExitCountry ? ` [${inst.lastExitCountry}]` : ""}
                  </MoteBadge>
                  {inst.proxy?.failClosed && (
                    <MoteBadge tone="purple">
                      <ShieldCheck size={10} className="mr-0.5 inline" />
                      Fail-Closed
                    </MoteBadge>
                  )}
                  {inst.extensionsMode === "isolated" && <MoteBadge tone="neutral">独立扩展</MoteBadge>}
                  {inst.lastExitIp && (
                    <span className="font-mono text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                      出口 {inst.lastExitIp}
                    </span>
                  )}
                </div>

                {hasWarnings && (
                  <div
                    className="flex flex-col gap-0.5 rounded-[8px] px-2.5 py-1.5 text-[10px]"
                    style={{
                      backgroundColor: "color-mix(in srgb, var(--mote-warning) 10%, transparent)",
                      border: "1px solid color-mix(in srgb, var(--mote-warning) 35%, transparent)",
                      color: "var(--mote-warning)",
                    }}
                  >
                    {inst.isolationWarnings!.map((w, idx) => (
                      <div key={idx} className="flex items-start gap-1">
                        <AlertTriangle size={11} className="mt-0.5 shrink-0" />
                        <span>{w}</span>
                      </div>
                    ))}
                  </div>
                )}

                <div
                  className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 font-mono text-[10px]"
                  style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-tertiary)" }}
                >
                  <span className="truncate" title={inst.profileDir}>
                    {inst.profileDir}
                  </span>
                  <button
                    type="button"
                    title="打开实例隔离目录"
                    onClick={() => void env.backend.call("host.openPath", { path: inst.profileDir })}
                    className="shrink-0 cursor-pointer hover:text-[var(--mote-accent)]"
                  >
                    <FolderOpen size={12} />
                  </button>
                </div>

                <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--mote-border)" }}>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {inst.running ? (
                      <>
                        {inst.launchMode !== "cli" && (
                          <MoteButton
                            size="sm"
                            variant="secondary"
                            icon={<AppWindow size={11} />}
                            onClick={() => void handleFocus(inst.id)}
                          >
                            聚焦
                          </MoteButton>
                        )}
                        <MoteButton
                          size="sm"
                          variant="secondary"
                          disabled={busyLifecycle}
                          icon={instBusyAction === "stop" ? <Loader2 size={11} className="animate-spin" /> : <Square size={11} />}
                          onClick={() => void handleStopInstance(inst.id, false)}
                        >
                          停止
                        </MoteButton>
                        <MoteIconButton
                          size="sm"
                          variant="danger"
                          title="强制结束实例进程树"
                          aria-label="强制结束实例"
                          disabled={busyLifecycle}
                          onClick={() => void handleStopInstance(inst.id, true)}
                        >
                          <ZapOff size={12} />
                        </MoteIconButton>
                      </>
                    ) : (
                      <>
                        {needsBootstrap ? (
                          <MoteButton
                            size="sm"
                            variant="primary"
                            disabled={busyLifecycle}
                            icon={instBusyAction === "start" ? <Loader2 size={11} className="animate-spin" /> : <Sparkles size={11} />}
                            onClick={() => void handleStartInstance(inst.id, true)}
                          >
                            一键初始化
                          </MoteButton>
                        ) : (
                          <MoteButton
                            size="sm"
                            variant="primary"
                            disabled={busyLifecycle}
                            icon={instBusyAction === "start" ? <Loader2 size={11} className="animate-spin" /> : <Play size={11} />}
                            onClick={() => void handleStartInstance(inst.id, false)}
                          >
                            启动实例
                          </MoteButton>
                        )}
                        <MoteIconButton
                          size="sm"
                          title="启动前 6 步合规与代理预检"
                          aria-label={`预检实例 ${inst.name}`}
                          disabled={instBusyAction === "preflight"}
                          onClick={() => void handlePreflight(inst)}
                        >
                          {instBusyAction === "preflight" ? <Loader2 size={12} className="animate-spin" /> : <ShieldAlert size={12} />}
                        </MoteIconButton>
                      </>
                    )}
                  </div>
                  <div className="flex items-center gap-1">
                    <MoteIconButton
                      size="sm"
                      title="克隆为新隔离实例（自动生成全新指纹）"
                      aria-label={`克隆实例 ${inst.name}`}
                      disabled={instBusyAction === "clone"}
                      onClick={() => void handleClone(inst)}
                    >
                      {instBusyAction === "clone" ? <Loader2 size={12} className="animate-spin" /> : <CopyPlus size={12} />}
                    </MoteIconButton>
                    <MoteIconButton
                      size="sm"
                      title="重置实例隔离目录"
                      aria-label={`重置实例目录 ${inst.name}`}
                      disabled={busyLifecycle || inst.running}
                      onClick={() => {
                        setResetKeepPrefs(true);
                        setResetTarget(inst);
                      }}
                    >
                      <RotateCcw size={12} />
                    </MoteIconButton>
                    <MoteIconButton size="sm" title="编辑实例" aria-label="编辑实例" disabled={busyLifecycle || inst.running} onClick={() => openEdit(inst)}>
                      <Edit3 size={12} />
                    </MoteIconButton>
                    {!inst.isDefault && (
                      <MoteIconButton
                        size="sm"
                        variant="danger"
                        title="删除实例"
                        aria-label="删除实例"
                        disabled={busyLifecycle || inst.running}
                        onClick={() => void handleDelete(inst)}
                      >
                        <Trash2 size={12} />
                      </MoteIconButton>
                    )}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      <InstanceEditorDialog
        open={editorOpen}
        platform={platform}
        editingInstance={editingInstance}
        defaultName={`${label} 实例 ${scopedInstances.length + 1}`}
        accountOptions={accountOptions}
        proxyProfiles={snapshot.proxyProfiles}
        fingerprintProfiles={snapshot.fingerprintProfiles}
        onClose={() => setEditorOpen(false)}
        onSave={handleUpsertInstance}
        onPickDirectory={async (title) => {
          const res = await env.backend.call("host.pickDirectory", { title }).catch(() => null);
          return res?.path ?? null;
        }}
        onProbeProxyBinding={async (plat, bindAccountId, proxy) => {
          try {
            return (await env.backend.call("ai.probeProxyBinding", {
              platform: plat,
              bindAccountId,
              binding: proxy as unknown as Record<string, unknown>,
            })) as unknown as ProxyProbeResult;
          } catch {
            return null;
          }
        }}
        onOpenProxyPool={() => setProxyDialogOpen(true)}
        onOpenFingerprintVault={() => setFpDialogOpen(true)}
      />

      <ProxyPoolDialog
        open={proxyDialogOpen}
        platform={platform}
        proxyProfiles={snapshot.proxyProfiles}
        platformDefaultProxy={snapshot.platformProxy}
        onClose={() => setProxyDialogOpen(false)}
        onUpsertProxy={async (input: ProxyProfileInput) => {
          const saved = (await env.backend.call(
            "ai.upsertProxyProfile",
            input as unknown as Record<string, unknown>,
          )) as unknown as ProxyProfileView;
          await loadPlatform(platform);
          return saved;
        }}
        onDeleteProxy={async (id) => {
          await env.backend.call("ai.deleteProxyProfile", { id });
          await loadPlatform(platform);
          return true;
        }}
        onProbeProxy={async (id) => {
          const res = (await env.backend.call("ai.probeProxyProfile", { id })) as unknown as ProxyProbeResult;
          await loadPlatform(platform);
          return res;
        }}
        onProbeAllProxies={async () => {
          const res = (await env.backend.call("ai.probeAllProxies", {})) as unknown as Record<string, ProxyProbeResult>;
          await loadPlatform(platform);
          return res;
        }}
        onSetPlatformDefaultProxy={async (plat, proxy: ProxyBindingConfig) => {
          await env.backend.call("ai.setPlatformProxy", {
            platform: plat,
            binding: proxy as unknown as Record<string, unknown>,
          });
          await loadPlatform(platform);
          return true;
        }}
      />

      <FingerprintVaultDialog
        open={fpDialogOpen}
        platform={platform}
        profiles={snapshot.fingerprintProfiles}
        onClose={() => setFpDialogOpen(false)}
        onGenerate={async (name, platformHint) => {
          const fp = (await env.backend.call("ai.generateFingerprint", {
            name,
            platformHint,
          })) as unknown as DeviceFingerprintProfile;
          await loadPlatform(platform);
          return fp;
        }}
        onCaptureHost={async (plat, name) => {
          const fp = (await env.backend.call("ai.captureHostFingerprint", {
            platform: plat,
            name,
          })) as unknown as DeviceFingerprintProfile;
          await loadPlatform(platform);
          return fp;
        }}
        onUpsert={async (input: FingerprintProfileInput) => {
          const fp = (await env.backend.call(
            "ai.upsertFingerprint",
            input as unknown as Record<string, unknown>,
          )) as unknown as DeviceFingerprintProfile;
          await loadPlatform(platform);
          return fp;
        }}
        onDelete={async (id) => {
          await env.backend.call("ai.deleteFingerprint", { id });
          await loadPlatform(platform);
          return true;
        }}
        onCopyText={(text, lbl) => {
          void env.backend.call("host.writeClipboard", { text }).catch(() => {});
          showMoteToast(`已复制 ${lbl}`);
        }}
      />

      <MoteDialogFrame
        open={Boolean(preflightReport)}
        onClose={() => setPreflightReport(null)}
        title={`启动前合规预检 — ${preflightReport?.name ?? ""}`}
        subtitle={preflightReport?.report.canStart ? "全部强门禁通过，可安全启动" : preflightReport?.report.blockingError}
        size="sm"
        fixedHeight="420px"
        footer={
          <>
            <MoteButton variant="secondary" onClick={() => setPreflightReport(null)}>关闭</MoteButton>
            {preflightReport?.report.canStart && (
              <MoteButton
                variant="primary"
                icon={<Play size={12} />}
                onClick={() => {
                  const id = preflightReport.report.instanceId;
                  setPreflightReport(null);
                  void handleStartInstance(id, false);
                }}
              >
                立即启动
              </MoteButton>
            )}
          </>
        }
      >
        <div className="flex flex-col gap-2">
          {preflightReport?.report.checks.map((c) => (
            <div
              key={c.key}
              className="flex items-start gap-2 rounded-[9px] p-2.5 text-xs"
              style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
            >
              {c.status === "pass" ? (
                <CheckCircle2 size={14} style={{ color: "var(--mote-success)" }} className="mt-0.5 shrink-0" />
              ) : c.status === "warn" ? (
                <AlertTriangle size={14} style={{ color: "var(--mote-warning)" }} className="mt-0.5 shrink-0" />
              ) : (
                <XCircle size={14} style={{ color: "var(--mote-danger)" }} className="mt-0.5 shrink-0" />
              )}
              <div className="min-w-0 flex-1">
                <div className="font-medium" style={{ color: "var(--mote-text-primary)" }}>{c.label}</div>
                <div className="text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>{c.message}</div>
                {c.detail && <div className="mt-0.5 text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>{c.detail}</div>}
              </div>
            </div>
          ))}
        </div>
      </MoteDialogFrame>

      <MoteDialogFrame
        open={Boolean(resetTarget)}
        onClose={() => setResetTarget(null)}
        title="重置实例隔离目录"
        subtitle={resetTarget?.name}
        size="sm"
        fixedHeight="280px"
        footer={
          <>
            <MoteButton variant="secondary" onClick={() => setResetTarget(null)}>取消</MoteButton>
            <MoteButton
              variant="danger"
              onClick={async () => {
                if (!resetTarget) return;
                const targetId = resetTarget.id;
                setResetTarget(null);
                await handleResetProfile(targetId, resetKeepPrefs);
              }}
            >
              确认重置目录
            </MoteButton>
          </>
        }
      >
        <div className="flex flex-col gap-3 text-xs" style={{ color: "var(--mote-text-secondary)" }}>
          <p>
            将清空该实例的隔离缓存、Cookie、锁文件与旧会话数据（不影响你的账号库凭据与实例代理/指纹配置）。下次启动时会重新写入干净隔离环境。
          </p>
          <div className="flex items-center justify-between rounded-[9px] p-2.5" style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}>
            <span className="text-[11px] font-medium" style={{ color: "var(--mote-text-primary)" }}>
              保留编辑器偏好（settings / keybindings）
            </span>
            <MoteSwitch checked={resetKeepPrefs} onChange={setResetKeepPrefs} ariaLabel="保留编辑器偏好" />
          </div>
        </div>
      </MoteDialogFrame>
    </div>
  );
};
