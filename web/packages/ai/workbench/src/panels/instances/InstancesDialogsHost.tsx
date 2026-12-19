import React, { Suspense } from "react";
import { AlertTriangle, CheckCircle2, Play, XCircle } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloButton, MoteHaloDialogFrame, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import type {
  InstancePreflightReport,
  ManagedInstance,
  PlatformSnapshot,
  ProxyBindingConfig,
} from "@motehalo/ai-sdk";
import type { FingerprintProfileInput } from "../../dialogs/infra/FingerprintVaultDialog";
import type { ManagedInstanceForm } from "../../dialogs/infra/InstanceEditorDialog";
import type { ProxyProfileInput } from "../../dialogs/infra/ProxyPoolDialog";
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
  readonly onCloseEditor: () => void;
  readonly onSaveInstance: (form: ManagedInstanceForm) => Promise<ManagedInstance | null>;
  readonly onSetProxyDialogOpen: (open: boolean) => void;
  readonly onSetFpDialogOpen: (open: boolean) => void;
  readonly onClosePreflight: () => void;
  readonly onStartInstance: (id: string, unboundBootstrap: boolean) => Promise<void>;
  readonly onCloseReset: () => void;
  readonly onSetResetKeepPrefs: (keep: boolean) => void;
  readonly onConfirmReset: (id: string, keepPrefs: boolean) => Promise<void>;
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
  onCloseEditor,
  onSaveInstance,
  onSetProxyDialogOpen,
  onSetFpDialogOpen,
  onClosePreflight,
  onStartInstance,
  onCloseReset,
  onSetResetKeepPrefs,
  onConfirmReset,
  onReloadPlatform,
}) => {
  const env = useAppEnvironment();

  return (
    <>
      <Suspense fallback={null}>
        <InstanceEditorDialog
        open={editorOpen}
        platform={platform}
        editingInstance={editingInstance}
        defaultName={`${label} 实例 ${scopedCount + 1}`}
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
          } catch {
            return null;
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
        onClose={() => onSetProxyDialogOpen(false)}
        onUpsertProxy={async (input: ProxyProfileInput) => {
          const saved = await env.backend.call("ai.upsertProxyProfile", input);
          await onReloadPlatform(platform);
          return saved;
        }}
        onDeleteProxy={async (id) => {
          await env.backend.call("ai.deleteProxyProfile", { id });
          await onReloadPlatform(platform);
          return true;
        }}
        onProbeProxy={async (id) => {
          const res = await env.backend.call("ai.probeProxyProfile", { id });
          await onReloadPlatform(platform);
          return res;
        }}
        onProbeAllProxies={async () => {
          const res = await env.backend.call("ai.probeAllProxies", {});
          await onReloadPlatform(platform);
          return res;
        }}
        onSetPlatformDefaultProxy={async (plat, proxy: ProxyBindingConfig) => {
          await env.backend.call("ai.setPlatformProxy", { platform: plat, binding: proxy });
          await onReloadPlatform(platform);
          return true;
        }}
      />

      <FingerprintVaultDialog
        open={fpDialogOpen}
        platform={platform}
        profiles={snapshot.fingerprintProfiles}
        onClose={() => onSetFpDialogOpen(false)}
        onGenerate={async (name, platformHint) => {
          const fp = await env.backend.call("ai.generateFingerprint", { name, platformHint });
          await onReloadPlatform(platform);
          return fp;
        }}
        onCaptureHost={async (plat, name) => {
          const fp = await env.backend.call("ai.captureHostFingerprint", { platform: plat, name });
          await onReloadPlatform(platform);
          return fp;
        }}
        onUpsert={async (input: FingerprintProfileInput) => {
          const fp = await env.backend.call("ai.upsertFingerprint", input);
          await onReloadPlatform(platform);
          return fp;
        }}
        onDelete={async (id) => {
          await env.backend.call("ai.deleteFingerprint", { id });
          await onReloadPlatform(platform);
          return true;
        }}
        onCopyText={(text, lbl) => {
          void env.backend.call("host.writeClipboard", { text }).catch(() => {});
          showMoteHaloToast(`已复制 ${lbl}`);
        }}
      />
      </Suspense>

      <MoteHaloDialogFrame
        open={Boolean(preflightReport)}
        onClose={onClosePreflight}
        title={`启动前合规预检 — ${preflightReport?.name ?? ""}`}
        subtitle={
          preflightReport?.report.canStart
            ? "全部强门禁通过，可安全启动"
            : preflightReport?.report.blockingError
        }
        size="sm"
        fixedHeight="420px"
        footer={
          <>
            <MoteHaloButton variant="secondary" onClick={onClosePreflight}>关闭</MoteHaloButton>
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
                立即启动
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
        title="重置实例隔离目录"
        subtitle={resetTarget?.name}
        size="sm"
        fixedHeight="280px"
        footer={
          <>
            <MoteHaloButton variant="secondary" onClick={onCloseReset}>取消</MoteHaloButton>
            <MoteHaloButton
              variant="danger"
              onClick={async () => {
                if (!resetTarget) return;
                const targetId = resetTarget.id;
                onCloseReset();
                await onConfirmReset(targetId, resetKeepPrefs);
              }}
            >
              确认重置目录
            </MoteHaloButton>
          </>
        }
      >
        <div className="flex flex-col gap-3 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
          <p>
            将清空该实例的隔离缓存、Cookie、锁文件与旧会话数据（不影响你的账号库凭据与实例代理/指纹配置）。下次启动时会重新写入干净隔离环境。
          </p>
          <div
            className="flex items-center justify-between rounded-[9px] p-2.5"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              保留编辑器偏好（settings / keybindings）
            </span>
            <MoteHaloSwitch checked={resetKeepPrefs} onChange={onSetResetKeepPrefs} ariaLabel="保留编辑器偏好" />
          </div>
        </div>
      </MoteHaloDialogFrame>
    </>
  );
};
