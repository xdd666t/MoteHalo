import React, { Suspense } from "react";
import { AlertTriangle, CheckCircle2, Play, XCircle } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloButton,
  MoteHaloConfirmDialog,
  MoteHaloDialogFrame,
  MoteHaloSwitch,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import type {
  InstancePreflightReport,
  ManagedInstance,
  PlatformSnapshot,
} from "@motehalo/ai-sdk";
import type { ManagedInstanceForm } from "../../dialogs/infra/InstanceEditorDialog";
import { computeInfraBindingCounts, useInfraVaultHandlers } from "../../dialogs/infra/useInfraVaultHandlers";
import {
  FingerprintVaultDialog,
  InstanceEditorDialog,
  ProxyPoolDialog,
} from "../../lazyDialogs";

export interface InstancesDialogsHostProps {
  readonly platform: string;
  readonly label: string;
  readonly scopedCount: number;
  readonly snapshot: PlatformSnapshot;
  readonly accountOptions: readonly { readonly id: string; readonly label: string }[];
  readonly editorOpen: boolean;
  readonly editingInstance: ManagedInstance | null;
  readonly proxyDialogOpen: boolean;
  readonly fpDialogOpen: boolean;
  readonly preflightReport: { name: string; report: InstancePreflightReport } | null;
  readonly resetTarget: ManagedInstance | null;
  readonly resetKeepPrefs: boolean;
  readonly deleteTarget: ManagedInstance | null;
  readonly deleteBoundLabel: string;
  readonly deleting: boolean;
  readonly onCloseEditor: () => void;
  readonly onSaveInstance: (form: ManagedInstanceForm) => Promise<ManagedInstance | null>;
  readonly onSetProxyDialogOpen: (open: boolean) => void;
  readonly onSetFpDialogOpen: (open: boolean) => void;
  readonly onClosePreflight: () => void;
  readonly onStartInstance: (id: string, unboundBootstrap: boolean) => Promise<void>;
  readonly onCloseReset: () => void;
  readonly onSetResetKeepPrefs: (keep: boolean) => void;
  readonly onConfirmReset: (id: string, keepPrefs: boolean) => Promise<void>;
  readonly onCloseDelete: () => void;
  readonly onConfirmDelete: () => Promise<void>;
  readonly onReloadPlatform: (platform: string) => Promise<void>;
}

export const InstancesDialogsHost: React.FC<InstancesDialogsHostProps> = ({
  platform,
  label,
  scopedCount,
  snapshot,
  accountOptions,
  editorOpen,
  editingInstance,
  proxyDialogOpen,
  fpDialogOpen,
  preflightReport,
  resetTarget,
  resetKeepPrefs,
  deleteTarget,
  deleteBoundLabel,
  deleting,
  onCloseEditor,
  onSaveInstance,
  onSetProxyDialogOpen,
  onSetFpDialogOpen,
  onClosePreflight,
  onStartInstance,
  onCloseReset,
  onSetResetKeepPrefs,
  onConfirmReset,
  onCloseDelete,
  onConfirmDelete,
  onReloadPlatform,
}) => {
  const env = useAppEnvironment();
  useAppLocale();

  const {
    proxyInstanceCounts,
    proxyAccountCounts,
    fingerprintInstanceCounts,
    fingerprintAccountCounts,
  } = computeInfraBindingCounts(snapshot);
  const { toastErr, proxyHandlers, fingerprintHandlers } = useInfraVaultHandlers({
    env,
    onReloadProxies: () => onReloadPlatform(platform),
    onReloadFingerprints: () => onReloadPlatform(platform),
    onReloadPlatformDefault: (plat) => onReloadPlatform(plat),
  });

  return (
    <>
      <Suspense fallback={null}>
        <InstanceEditorDialog
        open={editorOpen}
        platform={platform}
        traceManager={env.traceManager}
        editingInstance={editingInstance}
        defaultName={t("aiWorkbench:instances.defaultInstanceName", { label, index: scopedCount + 1 })}
        accountOptions={accountOptions}
        proxyProfiles={snapshot.proxyProfiles}
        fingerprintProfiles={snapshot.fingerprintProfiles}
        onClose={onCloseEditor}
        onSave={onSaveInstance}
        onPickDirectory={async (title) => {
          const res = await env.backend.call("host.pickDirectory", { title }).catch(() => null);
          return res?.path ?? null;
        }}
        onProbeProxyBinding={async (plat, bindAccountId, proxy) => {
          try {
            return await env.backend.call("ai.probeProxyBinding", {
              platform: plat,
              bindAccountId,
              binding: proxy,
            });
          } catch (err) {
            const msg = toastErr(err, "aiWorkbench:instanceEditor.probeFailed");
            return {
              reachable: false,
              latencyMs: 0,
              countryMatched: false,
              error: msg,
              checkedAt: Date.now(),
            };
          }
        }}
        onOpenProxyPool={() => onSetProxyDialogOpen(true)}
        onOpenFingerprintVault={() => onSetFpDialogOpen(true)}
      />

      <ProxyPoolDialog
        open={proxyDialogOpen}
        platform={platform}
        proxyProfiles={snapshot.proxyProfiles}
        platformDefaultProxy={snapshot.platformProxy}
        proxyInstanceCounts={proxyInstanceCounts}
        proxyAccountCounts={proxyAccountCounts}
        onClose={() => onSetProxyDialogOpen(false)}
        {...proxyHandlers}
      />

      <FingerprintVaultDialog
        open={fpDialogOpen}
        platform={platform}
        profiles={snapshot.fingerprintProfiles}
        fingerprintInstanceCounts={fingerprintInstanceCounts}
        fingerprintAccountCounts={fingerprintAccountCounts}
        onClose={() => onSetFpDialogOpen(false)}
        {...fingerprintHandlers}
        onCopyText={(text, lbl) => {
          void env.backend.call("host.writeClipboard", { text }).catch(() => {});
          showMoteHaloToast(t("aiWorkbench:instances.copiedToast", { label: lbl }));
        }}
      />
      </Suspense>

      <MoteHaloDialogFrame
        open={Boolean(preflightReport)}
        onClose={onClosePreflight}
        title={t("aiWorkbench:instances.preflightTitle", { name: preflightReport?.name ?? "" })}
        subtitle={
          preflightReport?.report.canStart
            ? t("aiWorkbench:instances.preflightAllPass")
            : preflightReport?.report.blockingError
        }
        size="sm"
        fixedHeight="420px"
        footer={
          <>
            <MoteHaloButton variant="secondary" onClick={onClosePreflight}>{t("aiWorkbench:instances.close")}</MoteHaloButton>
            {preflightReport?.report.canStart && (
              <MoteHaloButton
                variant="primary"
                icon={<Play size={12} />}
                onClick={() => {
                  const id = preflightReport.report.instanceId;
                  onClosePreflight();
                  void onStartInstance(id, false);
                }}
              >
                {t("aiWorkbench:instances.startNowBtn")}
              </MoteHaloButton>
            )}
          </>
        }
      >
        <div className="flex flex-col gap-2">
          {preflightReport?.report.checks.map((c) => (
            <div
              key={c.key}
              className="flex items-start gap-2 rounded-[9px] p-2.5 text-xs"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
            >
              {c.status === "pass" ? (
                <CheckCircle2 size={14} style={{ color: "var(--motehalo-success)" }} className="mt-0.5 shrink-0" />
              ) : c.status === "warn" ? (
                <AlertTriangle size={14} style={{ color: "var(--motehalo-warning)" }} className="mt-0.5 shrink-0" />
              ) : (
                <XCircle size={14} style={{ color: "var(--motehalo-danger)" }} className="mt-0.5 shrink-0" />
              )}
              <div className="min-w-0 flex-1">
                <div className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{c.label}</div>
                <div className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{c.message}</div>
                {c.detail && (
                  <div className="mt-0.5 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{c.detail}</div>
                )}
              </div>
            </div>
          ))}
        </div>
      </MoteHaloDialogFrame>

      <MoteHaloDialogFrame
        open={Boolean(resetTarget)}
        onClose={onCloseReset}
        title={t("aiWorkbench:instances.resetTitle")}
        subtitle={resetTarget?.name}
        size="sm"
        fixedHeight="280px"
        footer={
          <>
            <MoteHaloButton variant="secondary" onClick={onCloseReset}>{t("aiWorkbench:instances.cancel")}</MoteHaloButton>
            <MoteHaloButton
              variant="danger"
              onClick={async () => {
                if (!resetTarget) return;
                const targetId = resetTarget.id;
                onCloseReset();
                await onConfirmReset(targetId, resetKeepPrefs);
              }}
            >
              {t("aiWorkbench:instances.confirmResetBtn")}
            </MoteHaloButton>
          </>
        }
      >
        <div className="flex flex-col gap-3 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
          <p>
            {t("aiWorkbench:instances.resetDesc")}
          </p>
          <div
            className="flex items-center justify-between rounded-[9px] p-2.5"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              {t("aiWorkbench:instances.keepPrefsLabel")}
            </span>
            <MoteHaloSwitch checked={resetKeepPrefs} onChange={onSetResetKeepPrefs} ariaLabel={t("aiWorkbench:instances.keepPrefsAria")} />
          </div>
        </div>
      </MoteHaloDialogFrame>
      <MoteHaloConfirmDialog
        open={Boolean(deleteTarget)}
        danger
        busy={deleting}
        title={t("aiWorkbench:instances.deleteConfirmTitle")}
        description={
          deleteTarget
            ? t("aiWorkbench:instances.deleteConfirmDesc", {
                name: deleteTarget.name,
                account: deleteBoundLabel,
                dir: deleteTarget.profileDir,
              })
            : ""
        }
        confirmLabel={t("aiWorkbench:instances.deleteConfirmBtn")}
        onCancel={onCloseDelete}
        onConfirm={() => void onConfirmDelete()}
      />
    </>
  );
};
