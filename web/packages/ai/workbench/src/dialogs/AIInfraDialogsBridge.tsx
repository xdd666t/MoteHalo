import React from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  maskIdentity,
  useAIStore,
  type AIDialogRequest,
  type ClientStatus,
  type DeviceFingerprintProfile,
  type GlobalAISettings,
  type PlatformDescriptor,
  type PlatformSnapshot,
  type ProxyBindingConfig,
  type ProxyProfileView,
} from "@motehalo/ai-sdk";
import type { FingerprintProfileInput } from "./infra/FingerprintVaultDialog";
import type { ManagedInstanceForm } from "./infra/InstanceEditorDialog";
import type { ProxyProfileInput } from "./infra/ProxyPoolDialog";
import {
  AIHubSettingsDialog,
  FingerprintVaultDialog,
  InstanceEditorDialog,
  LocalUsageScanDialog,
  ProxyPoolDialog,
  QuotaRefreshStrategyDialog,
} from "../lazyDialogs";

export interface InfraDialogBridgeProps {
  readonly env: AppEnvironment;
  readonly open?: boolean;
  readonly activeDialog: AIDialogRequest;
  readonly snapshot?: PlatformSnapshot;
  readonly platforms: Readonly<Record<string, PlatformSnapshot>>;
  readonly globalSettings: GlobalAISettings;
  readonly privacy: boolean;
  readonly catalog: readonly PlatformDescriptor[];
  readonly allClients: readonly ClientStatus[];
  readonly platformSettingsByPlatform: Readonly<Record<string, Record<string, unknown>>>;
  readonly liveQuotaLogPath?: string;
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly fpProfiles: readonly DeviceFingerprintProfile[];
  readonly onRefreshProxies: () => Promise<unknown>;
  readonly onRefreshFingerprints: () => Promise<unknown>;
  readonly copyText: (text: string, label?: string) => void;
  readonly openPath: (p: string) => void;
  readonly pickClientExe: (label: string) => Promise<string | null>;
  readonly pickDirectory: (title: string) => Promise<string | null>;
}

export const AIInfraDialogsBridge: React.FC<InfraDialogBridgeProps> = ({
  env,
  open = true,
  activeDialog,
  snapshot,
  platforms,
  globalSettings,
  privacy,
  catalog,
  allClients,
  platformSettingsByPlatform,
  liveQuotaLogPath,
  proxyProfiles,
  fpProfiles,
  onRefreshProxies,
  onRefreshFingerprints,
  copyText,
  openPath,
  pickClientExe,
  pickDirectory,
}) => {
  useAppLocale();
  const closeDialog = useAIStore((s) => s.closeDialog);
  const openDialog = useAIStore((s) => s.openDialog);
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  const loadOverview = useAIStore((s) => s.loadOverview);
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const updatePlatformSettings = useAIStore((s) => s.updatePlatformSettings);
  const updatePlatformQuotaStrategy = useAIStore((s) => s.updatePlatformQuotaStrategy);
  const recomputeLiveQuota = useAIStore((s) => s.recomputeLiveQuota);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);

  switch (activeDialog.kind) {
    case "settings":
      return (
        <AIHubSettingsDialog
          open={open}
          initialTab={activeDialog.initialTab}
          initialCheckinPlatform={activeDialog.platform}
          traceManager={env.traceManager}
          settings={globalSettings}
          catalog={catalog}
          clients={allClients}
          platformSettingsByPlatform={platformSettingsByPlatform}
          onClose={closeDialog}
          onSaveGlobal={async (next) => {
            await updateGlobalSettings(next);
            showMoteHaloToast(t("aiWorkbench:accountBridges.globalSettingsSaved"));
          }}
          onSavePlatformSettings={async (plat, next) => {
            await updatePlatformSettings(plat, next);
          }}
          onOpenRefreshStrategy={() => {
            openDialog({ kind: "refresh_strategy", scope: activeDialog.platform || "all" });
          }}
          onPickClientExe={pickClientExe}
          onPickDirectory={pickDirectory}
          onCheckinAllPlatform={async (plat) => {
            const log = await performCheckinAll(plat, "manual");
            showMoteHaloToast(
              t("aiWorkbench:accountBridges.checkinDoneToast", {
                ok: log.successCount,
                already: log.alreadyCheckedCount,
                failed: log.failedCount,
              }),
            );
          }}
          onListCheckinLogs={async (plat) => {
            const list = await env.backend.call("ai.listCheckinLogs", { platform: plat });
            return Array.isArray(list) ? list : [];
          }}
          onClearCheckinLogs={async (plat) => {
            const res = await env.backend.call("ai.clearCheckinLogs", { platform: plat });
            return Boolean(res?.ok);
          }}
        />
      );
    case "refresh_strategy":
      return (
        <QuotaRefreshStrategyDialog
          open={open}
          initialPlatform={activeDialog.scope}
          traceManager={env.traceManager}
          catalog={catalog}
          settings={globalSettings}
          platformSettingsByPlatform={platformSettingsByPlatform}
          liveQuotaLogPath={liveQuotaLogPath}
          onClose={closeDialog}
          onSaveStrategy={async (platform, entry) => {
            const saved = await updatePlatformQuotaStrategy(platform, { entry });
            return saved.platformStrategies?.[platform];
          }}
          onAfterSaveRecompute={(platform) => void recomputeLiveQuota(platform).catch(() => {})}
          onOpenPath={openPath}
          onCopyText={copyText}
        />
      );
    case "proxies": {
      const targetPlat = activeDialog.platform || catalog[0]?.id || getAllAIPlatformPlugins()[0]?.id || "";
      return (
        <ProxyPoolDialog
          open={open}
          platform={targetPlat}
          proxyProfiles={proxyProfiles}
          platformDefaultProxy={platforms[targetPlat]?.platformProxy}
          onClose={closeDialog}
          onUpsertProxy={async (input: ProxyProfileInput) => {
            const res = await env.backend.call("ai.upsertProxyProfile", input);
            await onRefreshProxies();
            return res;
          }}
          onDeleteProxy={async (id) => {
            await env.backend.call("ai.deleteProxyProfile", { id });
            await onRefreshProxies();
            return true;
          }}
          onProbeProxy={async (id) => {
            const res = await env.backend.call("ai.probeProxyProfile", { id });
            await onRefreshProxies();
            return res;
          }}
          onCancelProbeAll={() => {
            void env.backend.call("ai.cancelTask", { taskId: "probe_all_proxies" }).catch(() => {});
          }}
          onProbeAllProxies={async () => {
            const res = await env.backend.call("ai.probeAllProxies", {});
            await onRefreshProxies();
            return res;
          }}
          onSetPlatformDefaultProxy={async (plat, proxy: ProxyBindingConfig) => {
            await env.backend.call("ai.setPlatformProxy", { platform: plat, binding: proxy });
            await loadOverview();
            return true;
          }}
        />
      );
    }
    case "fingerprints": {
      const defaultPlat = catalog[0]?.id ?? getAllAIPlatformPlugins()[0]?.id ?? "";
      return (
        <FingerprintVaultDialog
          open={open}
          platform={defaultPlat}
          profiles={fpProfiles}
          onClose={closeDialog}
          onGenerate={async (name, platformHint) => {
            const res = await env.backend.call("ai.generateFingerprint", { name, platformHint });
            await onRefreshFingerprints();
            return res;
          }}
          onCaptureHost={async (plat, name) => {
            const res = await env.backend.call("ai.captureHostFingerprint", { platform: plat, name });
            await onRefreshFingerprints();
            return res;
          }}
          onUpsert={async (input: FingerprintProfileInput) => {
            const res = await env.backend.call("ai.upsertFingerprint", input);
            await onRefreshFingerprints();
            return res;
          }}
          onDelete={async (id) => {
            await env.backend.call("ai.deleteFingerprint", { id });
            await onRefreshFingerprints();
            return true;
          }}
          onCopyText={(t, lbl) => copyText(t, lbl)}
        />
      );
    }
    case "usage_recovery":
      return (
        <LocalUsageScanDialog
          open={open}
          scope={activeDialog.scope ?? "all"}
          privacyMode={privacy}
          onClose={closeDialog}
          onCompleted={() => {
            void loadOverview();
          }}
        />
      );
    case "instance_editor": {
      const editingInst =
        snapshot && activeDialog.instanceId
          ? snapshot.instances.find((i) => i.id === activeDialog.instanceId) ?? null
          : null;
      const accountOptions = (snapshot?.accounts ?? []).map((a) => ({
        id: a.id,
        label: maskIdentity(a.projection.title || a.identity || a.id, privacy),
      }));
      const platLabel = getAIPlatformPlugin(activeDialog.platform)?.displayName ?? activeDialog.platform;
      return (
        <InstanceEditorDialog
          open={open}
          platform={activeDialog.platform}
          traceManager={env.traceManager}
          editingInstance={editingInst}
          defaultName={t("aiWorkbench:accountBridges.defaultInstanceName", { label: platLabel, index: (snapshot?.instances.length ?? 0) + 1 })}
          accountOptions={accountOptions}
          proxyProfiles={snapshot?.proxyProfiles ?? []}
          fingerprintProfiles={snapshot?.fingerprintProfiles ?? []}
          onClose={closeDialog}
          onSave={async (form: ManagedInstanceForm) => {
            const saved = await env.backend.call("ai.upsertInstance", form);
            await loadPlatform(activeDialog.platform);
            showMoteHaloToast(form.id ? t("aiWorkbench:accountBridges.instanceUpdated") : t("aiWorkbench:accountBridges.instanceCreated"));
            return saved;
          }}
          onPickDirectory={pickDirectory}
          onProbeProxyBinding={async (plat, bindAccountId, proxy) =>
            await env.backend.call("ai.probeProxyBinding", {
              platform: plat,
              bindAccountId,
              binding: proxy,
            })
          }
          onOpenProxyPool={() => openDialog({ kind: "proxies", platform: activeDialog.platform })}
          onOpenFingerprintVault={() => openDialog({ kind: "fingerprints" })}
        />
      );
    }
    default:
      return null;
  }
};
