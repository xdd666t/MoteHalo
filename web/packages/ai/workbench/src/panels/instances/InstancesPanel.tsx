import React, { useMemo, useRef, useState } from "react";
import { AlertTriangle, Fingerprint, Globe, Layers, Plus, Square } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
  useAppLocale();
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
  const [deleteTarget, setDeleteTarget] = useState<ManagedInstance | null>(null);
  const deleteBusyRef = useRef(false);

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
    t("aiWorkbench:instances.defaultHint");

  const withInstanceBusy = async <T,>(
    id: string,
    action: InstanceBusyAction,
    fn: () => Promise<T>,
  ): Promise<T | null> => {
    setBusyInstance({ id, action });
    try {
      return await fn();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:instances.opFailedToast"), { tone: "error" });
      return null;
    } finally {
      setBusyInstance((cur) => (cur?.id === id && cur.action === action ? null : cur));
    }
  };

  const handleUpsertInstance = async (form: ManagedInstanceForm): Promise<ManagedInstance | null> => {
    try {
      const saved = await env.backend.call("ai.upsertInstance", form);
      await loadPlatform(platform, true);
      showMoteHaloToast(form.id ? t("aiWorkbench:instances.updatedToast") : t("aiWorkbench:instances.createdToast"));
      return saved;
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:instances.saveFailedToast"), { tone: "error" });
      return null;
    }
  };

  const handleStartInstance = async (id: string, unboundBootstrap = false) => {
    await withInstanceBusy(id, "start", async () => {
      await env.backend.call("ai.startInstance", { id, unboundBootstrap });
      await loadPlatform(platform, true);
      showMoteHaloToast(unboundBootstrap ? t("aiWorkbench:instances.bootstrappedToast") : t("aiWorkbench:instances.startedToast"));
    });
  };

  const handleStopInstance = async (id: string, force = false) => {
    await withInstanceBusy(id, "stop", async () => {
      await env.backend.call("ai.stopInstance", { id, force });
      await loadPlatform(platform, true);
      showMoteHaloToast(force ? t("aiWorkbench:instances.forceStoppedToast") : t("aiWorkbench:instances.stoppedToast"));
    });
  };

  const handleStopAll = async () => {
    setBatchBusy(true);
    try {
      const res = await env.backend.call("ai.stopAllInstances", { platform, force: false });
      await loadPlatform(platform, true);
      showMoteHaloToast(t("aiWorkbench:instances.stopAllDoneToast", { count: res?.stopped ?? 0 }));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:instances.stopAllFailedToast"), { tone: "error" });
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
      showMoteHaloToast(t("aiWorkbench:instances.clonedToast"));
    });
  };

  const handleDelete = async (inst: ManagedInstance): Promise<boolean> => {
    const ok = await withInstanceBusy(inst.id, "delete", async () => {
      await env.backend.call("ai.deleteInstance", { id: inst.id });
      await loadPlatform(platform, true);
      showMoteHaloToast(t("aiWorkbench:instances.deletedToast"));
      return true;
    });
    return ok === true;
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleteBusyRef.current) return;
    const target = deleteTarget;
    deleteBusyRef.current = true;
    try {
      if (await handleDelete(target)) setDeleteTarget(null);
    } finally {
      deleteBusyRef.current = false;
    }
  };

  const handleResetProfile = async (id: string, preserveEditorPrefs: boolean) => {
    await withInstanceBusy(id, "reset", async () => {
      await env.backend.call("ai.resetInstanceProfile", { id, preserveEditorPrefs });
      await loadPlatform(platform, true);
      showMoteHaloToast(t("aiWorkbench:instances.resetDoneToast"));
    });
  };

  const openCreate = () => {
    setEditingInstance(null);
    setEditorOpen(true);
  };

  return (
    <div className="flex min-h-full flex-col gap-3" data-testid={`instances-panel-${platform}`}>
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] px-3.5 py-2.5"
        style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex min-w-0 items-center gap-2">
          <Layers size={15} style={{ color: accent }} className="shrink-0" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              <span>{t("aiWorkbench:instances.panelTitle", { label })}</span>
              <MoteHaloBadge tone={runningCount > 0 ? "success" : "neutral"}>
                {t("aiWorkbench:instances.runningBadge", { running: runningCount, total: scopedInstances.length })}
              </MoteHaloBadge>
              {warningCount > 0 && (
                <MoteHaloBadge tone="warning">
                  <AlertTriangle size={10} className="mr-0.5 inline" />
                  {t("aiWorkbench:instances.warningBadge", { count: warningCount })}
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
            {t("aiWorkbench:instances.proxyPoolBtn", { count: snapshot.proxyProfiles.length > 0 ? ` (${snapshot.proxyProfiles.length})` : "" })}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={<Fingerprint size={12} />}
            data-testid="instance-open-fp-vault-btn"
            onClick={() => setFpDialogOpen(true)}
          >
            {t("aiWorkbench:instances.fpVaultBtn", { count: snapshot.fingerprintProfiles.length > 0 ? ` (${snapshot.fingerprintProfiles.length})` : "" })}
          </MoteHaloButton>
          {runningCount > 0 && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              disabled={batchBusy}
              icon={<Square size={12} />}
              onClick={() => void handleStopAll()}
            >
              {t("aiWorkbench:instances.stopAllBtn")}
            </MoteHaloButton>
          )}
          {scopedInstances.length > 0 && (
            <MoteHaloButton
              size="sm"
              variant="primary"
              icon={<Plus size={13} />}
              data-testid="instance-create-btn"
              onClick={openCreate}
            >
              {t("aiWorkbench:instances.createBtn")}
            </MoteHaloButton>
          )}
        </div>
      </div>

      {scopedInstances.length === 0 ? (
        <div
          data-testid="instances-empty-state"
          className="flex min-h-[240px] flex-1 flex-col items-center justify-center gap-2.5 rounded-[14px] px-6 py-10 text-center"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px dashed var(--motehalo-border-strong)" }}
        >
          <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("aiWorkbench:instances.emptyTitle", { label })}
          </div>
          <p className="max-w-[460px] text-[11px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:instances.emptyDesc")
              .split(/(Fail-Closed)/g)
              .map((part, idx) =>
                part === "Fail-Closed" ? (
                  <span key={idx} className="whitespace-nowrap">{part}</span>
                ) : (
                  part
                ),
              )}
          </p>
          <MoteHaloButton
            size="sm"
            variant="primary"
            icon={<Plus size={12} />}
            data-testid="instance-empty-create-btn"
            onClick={openCreate}
          >
            {t("aiWorkbench:instances.createFirstBtn")}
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
                  : t("aiWorkbench:instances.unboundLabel")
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
              onDelete={(item) => setDeleteTarget(item)}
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
        deleteTarget={deleteTarget}
        deleteBoundLabel={
          deleteTarget?.bindAccountId
            ? accountLabelById.get(deleteTarget.bindAccountId) || deleteTarget.bindAccountId
            : t("aiWorkbench:instances.unboundLabel")
        }
        deleting={Boolean(deleteTarget && busyInstance?.id === deleteTarget.id && busyInstance.action === "delete")}
        onCloseEditor={() => setEditorOpen(false)}
        onSaveInstance={handleUpsertInstance}
        onSetProxyDialogOpen={setProxyDialogOpen}
        onSetFpDialogOpen={setFpDialogOpen}
        onClosePreflight={() => setPreflightReport(null)}
        onStartInstance={handleStartInstance}
        onCloseReset={() => setResetTarget(null)}
        onSetResetKeepPrefs={setResetKeepPrefs}
        onConfirmReset={handleResetProfile}
        onCloseDelete={() => {
          if (!deleteBusyRef.current) setDeleteTarget(null);
        }}
        onConfirmDelete={handleConfirmDelete}
        onReloadPlatform={async (p) => { await loadPlatform(p); }}
      />
    </div>
  );
};
