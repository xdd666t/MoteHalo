import React, { useMemo, useState } from "react";
import { AlertTriangle, Fingerprint, Globe, Layers, Plus, Square } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, showMoteHaloToast } from "@motehalo/core-design-system";
import {
  maskIdentity,
  useAIPlatformPlugin,
  useAIStore,
  type InstancePreflightReport,
  type ManagedInstance,
  type PlatformSnapshot,
} from "@motehalo/ai-sdk";
import type { ManagedInstanceForm } from "../../dialogs/infra/InstanceEditorDialog";
import { InstanceCardItem, type InstanceBusyAction } from "./InstanceCardItem";
import { InstancesDialogsHost } from "./InstancesDialogsHost";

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
  const [busyInstance, setBusyInstance] = useState<{ id: string; action: InstanceBusyAction } | null>(null);
  const [batchBusy, setBatchBusy] = useState(false);
  const [preflightReport, setPreflightReport] = useState<{
    name: string;
    report: InstancePreflightReport;
  } | null>(null);
  const [resetTarget, setResetTarget] = useState<ManagedInstance | null>(null);
  const [resetKeepPrefs, setResetKeepPrefs] = useState(true);

  const privacyMode = snapshot.globalSettings.privacyMode;
  const label = plugin?.displayName ?? snapshot.descriptor.displayName ?? platform;
  const accent = plugin?.brandColorLight ?? snapshot.descriptor.brandColorLight ?? "var(--motehalo-accent)";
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
    action: InstanceBusyAction,
    fn: () => Promise<T>,
  ): Promise<T | null> => {
    setBusyInstance({ id, action });
    try {
      return await fn();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "实例操作失败");
      return null;
    } finally {
      setBusyInstance((cur) => (cur?.id === id && cur.action === action ? null : cur));
    }
  };

  const handleUpsertInstance = async (form: ManagedInstanceForm): Promise<ManagedInstance | null> => {
    try {
      const saved = await env.backend.call("ai.upsertInstance", form);
      await loadPlatform(platform, true);
      showMoteHaloToast(form.id ? "实例配置已更新" : "已创建多开实例");
      return saved;
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "保存实例失败");
      return null;
    }
  };

  const handleStartInstance = async (id: string, unboundBootstrap = false) => {
    await withInstanceBusy(id, "start", async () => {
      await env.backend.call("ai.startInstance", { id, unboundBootstrap });
      await loadPlatform(platform, true);
      showMoteHaloToast(unboundBootstrap ? "隔离实例已初始化并启动" : "实例已启动");
    });
  };

  const handleStopInstance = async (id: string, force = false) => {
    await withInstanceBusy(id, "stop", async () => {
      await env.backend.call("ai.stopInstance", { id, force });
      await loadPlatform(platform, true);
      showMoteHaloToast(force ? "已强制结束实例进程" : "实例已停止");
    });
  };

  const handleStopAll = async () => {
    setBatchBusy(true);
    try {
      const res = await env.backend.call("ai.stopAllInstances", { platform, force: false });
      await loadPlatform(platform, true);
      showMoteHaloToast(`已停止 ${res?.stopped ?? 0} 个运行中实例`);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "全部停止失败");
    } finally {
      setBatchBusy(false);
    }
  };

  const handlePreflight = async (inst: ManagedInstance) => {
    const report = await withInstanceBusy(inst.id, "preflight", async () => {
      return await env.backend.call("ai.preflightInstance", { id: inst.id, probeNetwork: true });
    });
    if (report) setPreflightReport({ name: inst.name, report });
  };

  const handleClone = async (inst: ManagedInstance) => {
    await withInstanceBusy(inst.id, "clone", async () => {
      await env.backend.call("ai.cloneInstance", { id: inst.id });
      await loadPlatform(platform, true);
      showMoteHaloToast("已克隆为新隔离实例");
    });
  };

  const handleDelete = async (inst: ManagedInstance) => {
    await withInstanceBusy(inst.id, "delete", async () => {
      await env.backend.call("ai.deleteInstance", { id: inst.id });
      await loadPlatform(platform, true);
      showMoteHaloToast("已删除实例");
    });
  };

  const handleResetProfile = async (id: string, preserveEditorPrefs: boolean) => {
    await withInstanceBusy(id, "reset", async () => {
      await env.backend.call("ai.resetInstanceProfile", { id, preserveEditorPrefs });
      await loadPlatform(platform, true);
      showMoteHaloToast("已重置实例隔离目录");
    });
  };

  const openCreate = () => {
    setEditingInstance(null);
    setEditorOpen(true);
  };

  return (
    <div className="flex flex-col gap-3" data-testid={`instances-panel-${platform}`}>
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] px-3.5 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex min-w-0 items-center gap-2">
          <Layers size={15} style={{ color: accent }} className="shrink-0" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              <span>{label} 多开隔离工作台</span>
              <MoteHaloBadge tone={runningCount > 0 ? "success" : "neutral"}>
                运行中 {runningCount} / {scopedInstances.length}
              </MoteHaloBadge>
              {warningCount > 0 && (
                <MoteHaloBadge tone="warning">
                  <AlertTriangle size={10} className="mr-0.5 inline" />
                  {warningCount} 项隔离提醒
                </MoteHaloBadge>
              )}
            </div>
            <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {isolationHint}
            </div>
          </div>
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-1.5">
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={<Globe size={12} />}
            data-testid="instance-open-proxy-pool-btn"
            onClick={() => setProxyDialogOpen(true)}
          >
            代理池{snapshot.proxyProfiles.length > 0 ? ` (${snapshot.proxyProfiles.length})` : ""}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={<Fingerprint size={12} />}
            data-testid="instance-open-fp-vault-btn"
            onClick={() => setFpDialogOpen(true)}
          >
            设备指纹库{snapshot.fingerprintProfiles.length > 0 ? ` (${snapshot.fingerprintProfiles.length})` : ""}
          </MoteHaloButton>
          {runningCount > 0 && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              disabled={batchBusy}
              icon={<Square size={12} />}
              onClick={() => void handleStopAll()}
            >
              全部停止
            </MoteHaloButton>
          )}
          <MoteHaloButton
            size="sm"
            variant="primary"
            icon={<Plus size={13} />}
            data-testid="instance-create-btn"
            onClick={openCreate}
          >
            新建实例
          </MoteHaloButton>
        </div>
      </div>

      {scopedInstances.length === 0 ? (
        <div
          className="flex flex-col items-center justify-center gap-2.5 rounded-[14px] px-6 py-10 text-center"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px dashed var(--motehalo-border-strong)" }}
        >
          <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            尚未创建 {label} 独立多开实例
          </div>
          <p className="max-w-[460px] text-[11px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            每个实例拥有独立数据目录、永久固定的粘性设备指纹与可选独立出口代理 IP（支持 Fail-Closed 门禁与 WebRTC/DNS 防泄露），互不串号且绝不触碰宿主主客户端。
          </p>
          <MoteHaloButton size="sm" variant="primary" icon={<Plus size={12} />} onClick={openCreate}>
            创建第一个隔离多开实例
          </MoteHaloButton>
        </div>
      ) : (
        <div className="grid gap-2.5" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(340px, 1fr))" }}>
          {scopedInstances.map((inst) => (
            <InstanceCardItem
              key={inst.id}
              inst={inst}
              instBusyAction={busyInstance?.id === inst.id ? busyInstance.action : null}
              boundLabel={
                inst.bindAccountId
                  ? accountLabelById.get(inst.bindAccountId) || inst.bindAccountId
                  : "未绑定（实例内手动登录）"
              }
              variantLabel={resolveVariantLabel(inst.targetVariant)}
              supportsLocalStateBootstrap={Boolean(plugin?.supportsLocalStateBootstrap)}
              onOpenProfileDir={(dir) => void env.backend.call("host.openPath", { path: dir })}
              onFocus={(id) => void env.backend.call("ai.focusInstance", { id }).catch(() => {})}
              onStart={(id, ub) => void handleStartInstance(id, ub)}
              onStop={(id, force) => void handleStopInstance(id, force)}
              onPreflight={(item) => void handlePreflight(item)}
              onClone={(item) => void handleClone(item)}
              onRequestReset={(item) => {
                setResetKeepPrefs(true);
                setResetTarget(item);
              }}
              onEdit={(item) => {
                setEditingInstance(item);
                setEditorOpen(true);
              }}
              onDelete={(item) => void handleDelete(item)}
            />
          ))}
        </div>
      )}

      <InstancesDialogsHost
        platform={platform}
        label={label}
        scopedCount={scopedInstances.length}
        snapshot={snapshot}
        accountOptions={accountOptions}
        editorOpen={editorOpen}
        editingInstance={editingInstance}
        proxyDialogOpen={proxyDialogOpen}
        fpDialogOpen={fpDialogOpen}
        preflightReport={preflightReport}
        resetTarget={resetTarget}
        resetKeepPrefs={resetKeepPrefs}
        onCloseEditor={() => setEditorOpen(false)}
        onSaveInstance={handleUpsertInstance}
        onSetProxyDialogOpen={setProxyDialogOpen}
        onSetFpDialogOpen={setFpDialogOpen}
        onClosePreflight={() => setPreflightReport(null)}
        onStartInstance={handleStartInstance}
        onCloseReset={() => setResetTarget(null)}
        onSetResetKeepPrefs={setResetKeepPrefs}
        onConfirmReset={handleResetProfile}
        onReloadPlatform={async (p) => { await loadPlatform(p); }}
      />
    </div>
  );
};
