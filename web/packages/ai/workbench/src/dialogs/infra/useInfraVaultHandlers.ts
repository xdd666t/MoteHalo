import { useCallback, useMemo } from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t } from "@motehalo/core-i18n";
import type { PlatformSnapshot, ProxyBindingConfig } from "@motehalo/ai-sdk";
import type { FingerprintProfileInput } from "./FingerprintVaultDialog";
import type { ProxyProfileInput } from "./ProxyPoolDialog";

export interface InfraBindingCounts {
  readonly proxyInstanceCounts: Readonly<Record<string, number>>;
  readonly proxyAccountCounts: Readonly<Record<string, number>>;
  readonly fingerprintInstanceCounts: Readonly<Record<string, number>>;
  readonly fingerprintAccountCounts: Readonly<Record<string, number>>;
}

export function computeInfraBindingCounts(
  snapshot?: PlatformSnapshot,
  allSnapshots?: Readonly<Record<string, PlatformSnapshot>>,
): InfraBindingCounts {
  const proxyInstanceCounts: Record<string, number> = {};
  const proxyAccountCounts: Record<string, number> = {};
  const fingerprintInstanceCounts: Record<string, number> = {};
  const fingerprintAccountCounts: Record<string, number> = {};

  const list = allSnapshots ? Object.values(allSnapshots) : snapshot ? [snapshot] : [];
  for (const snap of list) {
    if (!snap) continue;
    for (const inst of snap.instances ?? []) {
      if (inst.proxy?.mode === "profile" && inst.proxy.profileId) {
        proxyInstanceCounts[inst.proxy.profileId] = (proxyInstanceCounts[inst.proxy.profileId] ?? 0) + 1;
      }
      if (inst.fingerprintMode === "bound_profile" && inst.fingerprintId) {
        fingerprintInstanceCounts[inst.fingerprintId] = (fingerprintInstanceCounts[inst.fingerprintId] ?? 0) + 1;
      }
    }
    for (const cfg of Object.values(snap.accountProxies ?? {})) {
      if (cfg?.mode === "profile" && cfg.profileId) {
        proxyAccountCounts[cfg.profileId] = (proxyAccountCounts[cfg.profileId] ?? 0) + 1;
      }
    }
    for (const fpId of Object.values(snap.accountFingerprints ?? {})) {
      if (fpId) {
        fingerprintAccountCounts[fpId] = (fingerprintAccountCounts[fpId] ?? 0) + 1;
      }
    }
  }

  return {
    proxyInstanceCounts,
    proxyAccountCounts,
    fingerprintInstanceCounts,
    fingerprintAccountCounts,
  };
}

export interface UseInfraVaultHandlersOptions {
  readonly env: AppEnvironment;
  readonly onReloadProxies: () => Promise<unknown>;
  readonly onReloadFingerprints: () => Promise<unknown>;
  readonly onReloadPlatformDefault?: (platform: string) => Promise<unknown>;
}

export function useInfraVaultHandlers({
  env,
  onReloadProxies,
  onReloadFingerprints,
  onReloadPlatformDefault,
}: UseInfraVaultHandlersOptions) {
  const toastErr = useCallback((err: unknown, fallbackKey: string): string => {
    const msg = err instanceof Error ? err.message : t(fallbackKey);
    showMoteHaloToast(msg, { tone: "error" });
    return msg;
  }, []);

  const proxyHandlers = useMemo(
    () => ({
      onUpsertProxy: async (input: ProxyProfileInput) => {
        try {
          const saved = await env.backend.call("ai.upsertProxyProfile", input);
          await onReloadProxies();
          return saved;
        } catch (err) {
          toastErr(err, "aiWorkbench:proxyPool.saveFailedToast");
          return null;
        }
      },
      onDeleteProxy: async (id: string) => {
        try {
          await env.backend.call("ai.deleteProxyProfile", { id });
          await onReloadProxies();
          return true;
        } catch (err) {
          toastErr(err, "aiWorkbench:proxyPool.deleteFailedToast");
          return false;
        }
      },
      onProbeProxy: async (id: string) => {
        try {
          const res = await env.backend.call("ai.probeProxyProfile", { id });
          await onReloadProxies();
          return res;
        } catch (err) {
          toastErr(err, "aiWorkbench:proxyPool.probeFailedToast");
          return null;
        }
      },
      onCancelProbeAll: () => {
        void env.backend.call("ai.cancelTask", { taskId: "probe_all_proxies" }).catch(() => {});
      },
      onProbeAllProxies: async () => {
        try {
          const res = await env.backend.call("ai.probeAllProxies", {});
          await onReloadProxies();
          return res;
        } catch (err) {
          toastErr(err, "aiWorkbench:proxyPool.probeAllFailedToast");
          return null;
        }
      },
      onSetPlatformDefaultProxy: async (plat: string, proxy: ProxyBindingConfig) => {
        try {
          await env.backend.call("ai.setPlatformProxy", { platform: plat, binding: proxy });
          if (onReloadPlatformDefault) await onReloadPlatformDefault(plat);
          else await onReloadProxies();
          return true;
        } catch (err) {
          toastErr(err, "aiWorkbench:proxyPool.setDefaultFailedToast");
          return false;
        }
      },
    }),
    [env, onReloadProxies, onReloadPlatformDefault, toastErr],
  );

  const fingerprintHandlers = useMemo(
    () => ({
      onGenerate: async (name: string, platformHint?: string) => {
        try {
          const fp = await env.backend.call("ai.generateFingerprint", { name, platformHint });
          await onReloadFingerprints();
          return fp;
        } catch (err) {
          toastErr(err, "aiWorkbench:fingerprintVault.generateFailedToast");
          return null;
        }
      },
      onCaptureHost: async (plat: string, name?: string) => {
        try {
          const fp = await env.backend.call("ai.captureHostFingerprint", { platform: plat, name });
          await onReloadFingerprints();
          return fp;
        } catch (err) {
          toastErr(err, "aiWorkbench:fingerprintVault.captureFailedToast");
          return null;
        }
      },
      onUpsert: async (input: FingerprintProfileInput) => {
        try {
          const fp = await env.backend.call("ai.upsertFingerprint", input);
          await onReloadFingerprints();
          return fp;
        } catch (err) {
          toastErr(err, "aiWorkbench:fingerprintVault.saveFailedToast");
          return null;
        }
      },
      onDelete: async (id: string) => {
        try {
          await env.backend.call("ai.deleteFingerprint", { id });
          await onReloadFingerprints();
          return true;
        } catch (err) {
          toastErr(err, "aiWorkbench:fingerprintVault.deleteFailedToast");
          return false;
        }
      },
    }),
    [env, onReloadFingerprints, toastErr],
  );

  return { toastErr, proxyHandlers, fingerprintHandlers };
}
