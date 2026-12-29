import React, { useEffect, useMemo, useRef, useState } from "react";
import { useAppEnvironment, useRpcQuery, type BackendClient } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast, useRetainedPresence } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AIStoreContext,
  DefaultGlobalAISettings,
  applyAITraceUpdates,
  createAIStore,
  getAllAIPlatformPlugins,
  hydrateAITraceState,
  maskIdentity,
  useAIStore,
  useOptionalAIStoreApi,
  type AIDialogRequest,
  type AIStoreApi,
  type ClientStatus,
} from "@motehalo/ai-sdk";
import { AIProgressBannerHost } from "./AIProgressBannerHost";
import { AIAccountDialogsBridge } from "./dialogs/AIAccountDialogsBridge";
import { AIInfraDialogsBridge } from "./dialogs/AIInfraDialogsBridge";
import { SwitchProgressDialog } from "./dialogs/account/SwitchProgressDialog";

export const AIWorkbenchDialogsHost: React.FC = () => {
  const activeDialog = useAIStore((s) => s.activeDialog);
  const dialogPresence = useRetainedPresence(activeDialog, "modal");
  if (!dialogPresence.present || !dialogPresence.value) return null;
  return (
    <React.Suspense fallback={null}>
      <AIWorkbenchDialogsHostInner activeDialog={dialogPresence.value} open={dialogPresence.open} />
    </React.Suspense>
  );
};

const INFRA_DIALOG_KINDS = new Set([
  "settings",
  "refresh_strategy",
  "proxies",
  "fingerprints",
  "cli_manager",
  "usage_recovery",
  "instance_editor",
]);

const AIWorkbenchDialogsHostInner: React.FC<{
  readonly activeDialog: AIDialogRequest;
  readonly open: boolean;
}> = ({ activeDialog, open }) => {
  useAppLocale();
  const env = useAppEnvironment();
  const overview = useAIStore((s) => s.overview);
  const platforms = useAIStore((s) => s.platforms);
  const loadPlatform = useAIStore((s) => s.loadPlatform);

  const [nowMs, setNowMs] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNowMs(Date.now()), 30_000);
    return () => clearInterval(timer);
  }, []);

  const dialogPlatform = "platform" in activeDialog ? activeDialog.platform : undefined;
  useEffect(() => {
    if (!open) return;
    if (
      activeDialog.kind === "settings" ||
      activeDialog.kind === "refresh_strategy" ||
      activeDialog.kind === "group_tags"
    ) {
      const relevantIds =
        overview?.platforms
          ?.filter((c) => c.summary.total > 0 || c.client.detected || (c.groups?.length ?? 0) > 0)
          .map((c) => c.descriptor.id) ?? [];
      const ids =
        relevantIds.length > 0
          ? relevantIds
          : (overview?.catalog?.map((c) => c.id) ?? getAllAIPlatformPlugins().map((p) => p.id));
      for (const pid of ids) {
        if (!platforms[pid]) void loadPlatform(pid);
      }
    } else if (
      dialogPlatform &&
      (activeDialog.kind === "detail" ||
        activeDialog.kind === "meta" ||
        activeDialog.kind === "launch" ||
        activeDialog.kind === "instance_editor" ||
        activeDialog.kind === "proxies" ||
        activeDialog.kind === "import")
    ) {
      if (!platforms[dialogPlatform]) void loadPlatform(dialogPlatform);
    }
  }, [open, activeDialog.kind, dialogPlatform, overview?.catalog]);

  const proxyQuery = useRpcQuery("ai.listProxyProfiles", {}, { enabled: open && activeDialog.kind === "proxies" });
  const fpQuery = useRpcQuery("ai.listFingerprintProfiles", {}, { enabled: open && activeDialog.kind === "fingerprints" });
  const proxyProfiles = Array.isArray(proxyQuery.data) ? proxyQuery.data : [];
  const fpProfiles = Array.isArray(fpQuery.data) ? fpQuery.data : [];

  const allGroups = useMemo(() => {
    const seen = new Set<string>();
    const out = [];
    for (const snap of Object.values(platforms)) {
      for (const g of snap.groups ?? []) {
        if (seen.has(g.id)) continue;
        seen.add(g.id);
        out.push(g);
      }
    }
    return out;
  }, [platforms]);

  const allTags = useMemo(() => {
    const seen = new Set<string>();
    const out = [];
    for (const snap of Object.values(platforms)) {
      for (const t of snap.tags ?? []) {
        const key = `${t.platform}:${t.name.toLowerCase()}`;
        if (seen.has(key)) continue;
        seen.add(key);
        out.push(t);
      }
    }
    return out;
  }, [platforms]);

  const groupUsageCountsByPlatform = useMemo(() => {
    const out: Record<string, Record<string, number>> = {};
    for (const [pid, snap] of Object.entries(platforms)) {
      const counts: Record<string, number> = {};
      for (const g of snap.groups ?? []) {
        if (g.platform === pid && !(g.id in counts)) counts[g.id] = 0;
      }
      for (const acc of snap.accounts ?? []) {
        if (acc.groupId) counts[acc.groupId] = (counts[acc.groupId] ?? 0) + 1;
      }
      out[pid] = counts;
    }
    return out;
  }, [platforms]);

  const tagUsageCountsByPlatform = useMemo(() => {
    const out: Record<string, Record<string, number>> = {};
    for (const [pid, snap] of Object.entries(platforms)) {
      const counts: Record<string, number> = {};
      for (const t of snap.tags ?? []) {
        if (t.platform === pid && !(t.name in counts)) counts[t.name] = 0;
      }
      for (const acc of snap.accounts ?? []) {
        for (const tg of acc.tags ?? []) {
          if (tg) counts[tg] = (counts[tg] ?? 0) + 1;
        }
      }
      out[pid] = counts;
    }
    return out;
  }, [platforms]);

  const platformSettingsByPlatform = useMemo(() => {
    const out: Record<string, Record<string, unknown>> = {};
    for (const [pid, snap] of Object.entries(platforms)) {
      out[pid] = (snap.platformSettings ?? {}) as Record<string, unknown>;
    }
    return out;
  }, [platforms]);

  const allClients = useMemo<ClientStatus[]>(() => {
    const out: ClientStatus[] = [];
    const seen = new Set<string>();
    for (const snap of Object.values(platforms)) {
      if (snap.client && !seen.has(snap.platform)) {
        seen.add(snap.platform);
        out.push(snap.client);
      }
    }
    for (const card of overview?.platforms ?? []) {
      const pid = card.descriptor.id;
      if (card.client && !seen.has(pid)) {
        seen.add(pid);
        out.push(card.client);
      }
    }
    return out;
  }, [platforms, overview?.platforms]);

  const globalSettings = overview?.globalSettings ?? DefaultGlobalAISettings;
  const privacy = globalSettings.privacyMode;
  const catalog = overview?.catalog ?? [];
  const snapshot = dialogPlatform ? platforms[dialogPlatform] : undefined;

  const copyText = (text: string, label = t("aiWorkbench:common.content")) => {
    void env.backend
      .call("host.writeClipboard", { text })
      .then(() => showMoteHaloToast(t("aiWorkbench:common.copiedLabel", { label })))
      .catch(() => showMoteHaloToast(t("aiWorkbench:common.copyFailed")));
  };
  const openExternal = (url: string) => {
    void env.backend.call("host.openExternal", { url }).catch(() => showMoteHaloToast(t("aiWorkbench:common.openExternalFailed")));
  };
  const openPath = (p: string) => {
    void env.backend.call("host.openPath", { path: p }).catch(() => showMoteHaloToast(t("aiWorkbench:common.openPathFailed")));
  };
  const pickClientExe = async (label: string): Promise<string | null> => {
    try {
      return (await env.backend.call("host.pickFile", { title: t("aiWorkbench:common.pickExeTitle", { label }) }))?.path ?? null;
    } catch {
      return null;
    }
  };
  const pickDirectory = async (title: string): Promise<string | null> => {
    try {
      return (await env.backend.call("host.pickDirectory", { title }))?.path ?? null;
    } catch {
      return null;
    }
  };

  if (INFRA_DIALOG_KINDS.has(activeDialog.kind)) {
    return (
      <AIInfraDialogsBridge
        env={env}
        open={open}
        activeDialog={activeDialog}
        snapshot={snapshot}
        platforms={platforms}
        globalSettings={globalSettings}
        privacy={privacy}
        catalog={catalog}
        allClients={allClients}
        platformSettingsByPlatform={platformSettingsByPlatform}
        liveQuotaLogPath={overview?.liveQuotaLogPath}
        proxyProfiles={proxyProfiles}
        fpProfiles={fpProfiles}
        onRefreshProxies={() => proxyQuery.refetch()}
        onRefreshFingerprints={() => fpQuery.refetch()}
        copyText={copyText}
        openExternal={openExternal}
        openPath={openPath}
        pickClientExe={pickClientExe}
        pickDirectory={pickDirectory}
      />
    );
  }

  return (
    <AIAccountDialogsBridge
      env={env}
      open={open}
      activeDialog={activeDialog}
      snapshot={snapshot}
      globalSettings={globalSettings}
      privacy={privacy}
      catalog={catalog}
      nowMs={nowMs}
      allGroups={allGroups}
      allTags={allTags}
      groupUsageCountsByPlatform={groupUsageCountsByPlatform}
      tagUsageCountsByPlatform={tagUsageCountsByPlatform}
      proxyProfiles={proxyProfiles}
      fpProfiles={fpProfiles}
      onRefreshProxies={() => proxyQuery.refetch()}
      onRefreshFingerprints={() => fpQuery.refetch()}
      copyText={copyText}
      openExternal={openExternal}
      pickClientExe={pickClientExe}
      pickDirectory={pickDirectory}
    />
  );
};

/**
 * 挂载在 desktop-app 根部的 AI 运行时容器：
 * 持有作用域化的 AIStore（Zustand Vanilla Store + SSE 订阅生命周期），并统一托管进度悬浮卡与全部工作台弹窗。
 */
export const AIRuntimeProvider: React.FC<{ readonly children: React.ReactNode }> = ({ children }) => {
  const env = useAppEnvironment();
  const storeRef = useRef<{ readonly backend: BackendClient; readonly store: AIStoreApi } | null>(null);
  if (!storeRef.current || storeRef.current.backend !== env.backend) {
    storeRef.current = {
      backend: env.backend,
      store: createAIStore(env.backend, { deferEffects: true }),
    };
  }
  const store = storeRef.current.store;

  useEffect(() => {
    const deactivateStore = store.activate?.();
    hydrateAITraceState(store, env.traceManager);
    const unsubLocalTrace =
      typeof env.traceManager.subscribePrefix === "function"
        ? env.traceManager.subscribePrefix("ai.", () => {
            hydrateAITraceState(store, env.traceManager);
          })
        : typeof env.traceManager.subscribe === "function"
          ? env.traceManager.subscribe(() => {
              hydrateAITraceState(store, env.traceManager);
            })
          : () => {};
    const unsubRemoteTrace = env.backend.subscribe("trace.updated", (payload) => {
      if (payload?.updates) applyAITraceUpdates(store, payload.updates, payload);
    });
    const unsubExternalDrift = env.backend.subscribe("ai.externalDrift", (ev) => {
      if (!ev || typeof ev !== "object") return;
      const privacy = Boolean(store.getState().overview?.globalSettings?.privacyMode);
      const toText = maskIdentity(ev.toLabel || ev.toAccountId, privacy);
      const headline = ev.rebounded
        ? t("aiWorkbench:common.driftRebounded", { name: ev.displayName, to: toText })
        : t("aiWorkbench:common.driftChanged", { name: ev.displayName, to: toText });
      const suffix = ev.detail ? t("aiWorkbench:common.detailParen", { text: ev.detail }) : "";
      showMoteHaloToast(`${headline}${suffix}`);
    });
    void store
      .getState()
      .loadOverview()
      .then((ov) => {
        if (ov?.catalog?.length) {
          hydrateAITraceState(
            store,
            env.traceManager,
            ov.catalog.map((c) => c.id),
          );
        }
      });
    return () => {
      unsubLocalTrace();
      unsubRemoteTrace();
      unsubExternalDrift();
      deactivateStore?.();
    };
  }, [env.backend, env.traceManager, store]);

  return (
    <AIStoreContext.Provider store={store}>
      {children}
      <AIProgressBannerHost />
      <SwitchProgressDialog />
      <AIWorkbenchDialogsHost />
    </AIStoreContext.Provider>
  );
};

/**
 * 若上层已存在 AIRuntimeProvider 则零开销复用；否则在独立单测中自动降级为局部作用域 Store 与弹窗宿主。
 */
export const AIStoreBoundary: React.FC<{ readonly children: React.ReactNode }> = ({ children }) => {
  const existing = useOptionalAIStoreApi();
  if (existing) return <>{children}</>;
  return <AIRuntimeProvider>{children}</AIRuntimeProvider>;
};
