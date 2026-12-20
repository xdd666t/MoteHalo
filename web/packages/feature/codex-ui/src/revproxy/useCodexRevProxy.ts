import "../locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import { useCallback, useEffect, useState } from "react";
import {
  useAppEnvironment,
  useTraceBool,
  useTraceString,
  type BackendClient,
  type RpcMethodMap,
  useRpcQuery,
} from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { useOptionalAIStoreApi, type CustomSwitchSessionInit, type SwitchProgressStep } from "@motehalo/ai-sdk";
import { CODEXTraceKeys } from "../generated/traceKeys";
import {
  normalizeModalTab,
  normalizeRevProxySnapshot,
  type CodexRevProxyEngineInfo,
  type CodexRevProxyLogsPage,
  type CodexRevProxyModalTab,
  type CodexRevProxySnapshot,
  type PoolPolicy,
  type RevProxyClientPatch,
  type RevProxyDoctorReport,
  type RevProxyProbeResult,
} from "./types";

export interface UseCodexRevProxyOptions {
  readonly pollActive?: boolean;
}

export interface RevProxyConfigPatch {
  readonly options?: import("./types").Routing;
  readonly poolPolicy?: PoolPolicy;
  readonly force?: boolean;
  readonly port?: number;
  readonly routingStrategy?: string;
  readonly autoRestartCodex?: boolean;
  readonly syncWsl?: boolean;
  readonly customBinaryPath?: string;
  readonly regenerateApiKey?: boolean;
}

export type RevProxyLogQuery = RpcMethodMap["codex.revproxyLogs"]["req"];

export interface CodexRevProxyController {
  readonly snapshot: CodexRevProxySnapshot | null;
  readonly loading: boolean;
  readonly busyAction: string | null;
  readonly cardHidden: boolean;
  readonly modalTab: CodexRevProxyModalTab;
  readonly setModalTab: (tab: CodexRevProxyModalTab) => void;
  readonly hideCard: () => void;
  readonly showCard: () => void;
  readonly startService: () => Promise<CodexRevProxySnapshot | null>;
  readonly refresh: () => Promise<CodexRevProxySnapshot | null>;
  readonly switchAndStart: (launchCodex: boolean) => Promise<CodexRevProxySnapshot | null>;
  readonly stopProxy: (restoreCodex?: boolean, all?: boolean) => Promise<CodexRevProxySnapshot | null>;
  readonly bindOAuth: (accountId: string) => Promise<CodexRevProxySnapshot | null>;
  readonly openCodex: () => Promise<void>;
  readonly updateWhitelist: (accountIds: readonly string[]) => Promise<void>;
  readonly updateConfig: (patch: RevProxyConfigPatch) => Promise<void>;
  readonly updateClient: (patch: RevProxyClientPatch) => Promise<CodexRevProxySnapshot | null>;
  readonly probeAccount: (accountId?: string) => Promise<RevProxyProbeResult[] | null>;
  readonly runDoctor: () => Promise<RevProxyDoctorReport | null>;
  readonly reloadEngine: () => Promise<CodexRevProxySnapshot | null>;
  readonly checkEngine: () => Promise<CodexRevProxyEngineInfo | null>;
  readonly downloadEngine: () => Promise<CodexRevProxyEngineInfo | null>;
  readonly uninstallEngine: () => Promise<CodexRevProxyEngineInfo | null>;
  readonly copyEndpoint: () => Promise<void>;
  readonly copyApiKey: (clientId?: string) => Promise<void>;
  readonly revealApiKey: (clientId?: string) => Promise<string | null>;
  readonly queryLogs: (params: RevProxyLogQuery) => Promise<CodexRevProxyLogsPage>;
  readonly clearLogs: () => Promise<void>;
}

function buildStartSteps(expectRestart: boolean): SwitchProgressStep[] {
  const rest: SwitchProgressStep["status"] = expectRestart ? "pending" : "skipped";
  return [
    { key: "prepare", title: t("codex:revproxy.hook.stepStartPrepare"), status: "running", detail: t("codex:revproxy.hook.stepStartPrepareDetail") },
    { key: "start_proxy", title: t("codex:revproxy.hook.stepStartProxy"), status: "pending" },
    { key: "stop_client", title: t("codex:revproxy.hook.stepStopClient"), status: rest },
    { key: "write_creds", title: t("codex:revproxy.hook.stepStartWrite"), status: "pending" },
    { key: "cooldown", title: t("codex:revproxy.hook.stepCooldown"), status: rest },
    { key: "launch_client", title: t("codex:revproxy.hook.stepLaunch"), status: rest },
    { key: "verify", title: t("codex:revproxy.hook.stepStartVerify"), status: "pending" },
  ];
}

function buildStopSteps(expectRestart: boolean): SwitchProgressStep[] {
  const rest: SwitchProgressStep["status"] = expectRestart ? "pending" : "skipped";
  return [
    { key: "stop_proxy", title: t("codex:revproxy.hook.stepStopProxy"), status: "running", detail: t("codex:revproxy.hook.stepStopProxyDetail") },
    { key: "stop_client", title: t("codex:revproxy.hook.stepStopClient"), status: rest },
    { key: "write_creds", title: t("codex:revproxy.hook.stepStopWrite"), status: "pending" },
    { key: "cooldown", title: t("codex:revproxy.hook.stepCooldown"), status: rest },
    { key: "launch_client", title: t("codex:revproxy.hook.stepLaunch"), status: rest },
    { key: "verify", title: t("codex:revproxy.hook.stepStopVerify"), status: "pending" },
  ];
}

function buildRebindSteps(expectRestart: boolean): SwitchProgressStep[] {
  const rest: SwitchProgressStep["status"] = expectRestart ? "pending" : "skipped";
  return [
    { key: "prepare", title: t("codex:revproxy.hook.stepRebindPrepare"), status: "running", detail: t("codex:revproxy.hook.stepRebindPrepareDetail") },
    { key: "stop_client", title: t("codex:revproxy.hook.stepStopClient"), status: rest },
    { key: "write_creds", title: t("codex:revproxy.hook.stepRebindWrite"), status: "pending" },
    { key: "cooldown", title: t("codex:revproxy.hook.stepCooldown"), status: rest },
    { key: "launch_client", title: t("codex:revproxy.hook.stepLaunch"), status: rest },
    { key: "verify", title: t("codex:revproxy.hook.stepRebindVerify"), status: "pending" },
  ];
}

function makeRevProxyTaskId(prefix: string): string {
  return `${prefix}_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`;
}

interface SwitchSessionBridge {
  readonly begin?: (init: CustomSwitchSessionInit) => void;
  readonly complete?: (message: string, warning?: string) => void;
  readonly fail?: (errMsg: string) => void;
  readonly loadPlatform?: (platform: string, force?: boolean) => Promise<unknown>;
  readonly loadOverview?: () => Promise<unknown>;
}

type RunActionFn = <T>(key: string, fn: () => Promise<T>, silentToast?: boolean) => Promise<T | null>;

function createSwitchAndStartAction(
  backend: BackendClient,
  snapshot: CodexRevProxySnapshot | null,
  setSnapshot: (next: CodexRevProxySnapshot) => void,
  runAction: RunActionFn,
  bridge: SwitchSessionBridge,
) {
  const switchAndStart = (launchCodex: boolean): Promise<CodexRevProxySnapshot | null> =>
    runAction(
      "start",
      async () => {
        const taskId = makeRevProxyTaskId("revproxy_start");
        const expectRestart = launchCodex || Boolean(snapshot?.config.autoRestartCodex ?? true);
        const boundLabel = snapshot?.boundOAuth?.email ? `${t("codex:revproxy.card.compactTitle")} · ${snapshot.boundOAuth.email}` : t("codex:revproxy.card.compactTitle");
        bridge.begin?.({
          taskId,
          platform: "codex",
          platformLabel: "Codex",
          accountId: "__codex_revproxy__",
          accountLabel: boundLabel,
          steps: buildStartSteps(expectRestart),
          customTitles: {
            running: t("codex:revproxy.hook.startRunning"),
            completed: t("codex:revproxy.hook.startDone"),
            completedWarning: t("codex:revproxy.hook.startDoneWarn"),
            failed: t("codex:revproxy.hook.startFail"),
            minimizedRunning: t("codex:revproxy.hook.startMinRunning"),
            minimizedCompleted: t("codex:revproxy.hook.startMinDone"),
            minimizedFailed: t("codex:revproxy.hook.startMinFail"),
            footerHint: t("codex:revproxy.hook.startFooterHint"),
          },
          customRetry: () => {
            void switchAndStart(launchCodex);
          },
        });
        try {
          const next = normalizeRevProxySnapshot(await backend.call("codex.revproxySwitchAndStart", { launchCodex, taskId }));
          setSnapshot(next);
          if (bridge.complete) {
            bridge.complete(
              launchCodex ? t("codex:revproxy.hook.startDoneLaunch") : t("codex:revproxy.hook.startDone"),
              next.lastError || undefined,
            );
          } else {
            showMoteHaloToast(launchCodex ? t("codex:revproxy.hook.startToastLaunch") : t("codex:revproxy.hook.startDone"));
          }
          void Promise.all([bridge.loadPlatform?.("codex", true), bridge.loadOverview?.()]);
          return next;
        } catch (err) {
          bridge.fail?.(err instanceof Error ? err.message : t("codex:revproxy.hook.startFailMsg"));
          throw err;
        }
      },
      Boolean(bridge.begin),
    );
  return switchAndStart;
}

function createStopProxyAction(
  backend: BackendClient,
  snapshot: CodexRevProxySnapshot | null,
  setSnapshot: (next: CodexRevProxySnapshot) => void,
  runAction: RunActionFn,
  bridge: SwitchSessionBridge,
) {
  const stopProxy = (restoreCodex = true, all = false): Promise<CodexRevProxySnapshot | null> =>
    runAction(
      "stop",
      async () => {
        const trackDialog = restoreCodex && Boolean(snapshot?.activeMode) && Boolean(bridge.begin);
        const taskId = trackDialog ? makeRevProxyTaskId("revproxy_stop") : undefined;
        if (trackDialog && taskId) {
          bridge.begin?.({
            taskId,
            platform: "codex",
            platformLabel: "Codex",
            accountId: "__codex_revproxy__",
            accountLabel: t("codex:revproxy.hook.stopLabel"),
            steps: buildStopSteps(Boolean(snapshot?.config.autoRestartCodex ?? true)),
            customTitles: {
              running: t("codex:revproxy.hook.stopRunning"),
              completed: t("codex:revproxy.hook.stopDone"),
              completedWarning: t("codex:revproxy.hook.stopDoneWarn"),
              failed: t("codex:revproxy.hook.stopFail"),
              minimizedRunning: t("codex:revproxy.hook.stopMinRunning"),
              minimizedCompleted: t("codex:revproxy.hook.stopDone"),
              minimizedFailed: t("codex:revproxy.hook.stopMinFail"),
              footerHint: t("codex:revproxy.hook.stopFooterHint"),
            },
            customRetry: () => {
              void stopProxy(restoreCodex, all);
            },
          });
        }
        try {
          const next = normalizeRevProxySnapshot(await backend.call("codex.revproxyStop", { restoreCodex, taskId, all }));
          setSnapshot(next);
          if (trackDialog) {
            bridge.complete?.(
              next.running ? t("codex:revproxy.hook.stopDoneOtherRunning") : t("codex:revproxy.hook.stopDoneAll"),
              next.lastError || undefined,
            );
          } else {
            showMoteHaloToast(
              next.running
                ? t("codex:revproxy.hook.stopToastOtherRunning")
                : !snapshot?.activeMode
                  ? t("codex:revproxy.hook.stopToastStopped")
                  : restoreCodex
                    ? t("codex:revproxy.hook.stopDoneAll")
                    : t("codex:revproxy.hook.stopToastOnlyProxy"),
            );
          }
          void Promise.all([bridge.loadPlatform?.("codex", true), bridge.loadOverview?.()]);
          return next;
        } catch (err) {
          if (trackDialog) bridge.fail?.(err instanceof Error ? err.message : t("codex:revproxy.hook.stopFailMsg"));
          throw err;
        }
      },
      Boolean(restoreCodex && snapshot?.activeMode && bridge.begin),
    );
  return stopProxy;
}

function createBindOAuthAction(
  backend: BackendClient,
  snapshot: CodexRevProxySnapshot | null,
  setSnapshot: (next: CodexRevProxySnapshot) => void,
  runAction: RunActionFn,
  bridge: SwitchSessionBridge,
) {
  const bindOAuth = (accountId: string): Promise<CodexRevProxySnapshot | null> =>
    runAction(
      "bindOAuth",
      async () => {
        const hotActive = Boolean(snapshot?.activeMode && snapshot?.running && accountId.trim() && bridge.begin);
        const taskId = hotActive ? makeRevProxyTaskId("revproxy_rebind") : undefined;
        if (hotActive && taskId) {
          bridge.begin?.({
            taskId,
            platform: "codex",
            platformLabel: "Codex",
            accountId: "__codex_revproxy__",
            accountLabel: t("codex:revproxy.hook.rebindLabel"),
            steps: buildRebindSteps(Boolean(snapshot?.config.autoRestartCodex ?? true)),
            customTitles: {
              running: t("codex:revproxy.hook.rebindRunning"),
              completed: t("codex:revproxy.hook.rebindDone"),
              completedWarning: t("codex:revproxy.hook.rebindDoneWarn"),
              failed: t("codex:revproxy.hook.rebindFail"),
              minimizedRunning: t("codex:revproxy.hook.rebindMinRunning"),
              minimizedCompleted: t("codex:revproxy.hook.rebindDone"),
              minimizedFailed: t("codex:revproxy.hook.rebindMinFail"),
            },
            customRetry: () => {
              void bindOAuth(accountId);
            },
          });
        }
        try {
          const next = normalizeRevProxySnapshot(await backend.call("codex.revproxyBindOAuth", { accountId, taskId }));
          setSnapshot(next);
          if (hotActive) {
            bridge.complete?.(t("codex:revproxy.hook.rebindDoneMsg"));
          } else {
            showMoteHaloToast(accountId ? t("codex:revproxy.hook.rebindToastBound") : t("codex:revproxy.hook.rebindToastUnbound"));
          }
          void bridge.loadPlatform?.("codex", true);
          return next;
        } catch (err) {
          if (hotActive) bridge.fail?.(err instanceof Error ? err.message : t("codex:revproxy.hook.rebindMinFail"));
          throw err;
        }
      },
      Boolean(snapshot?.activeMode && snapshot?.running && accountId.trim() && bridge.begin),
    );
  return bindOAuth;
}

function buildRevProxySwitchActions(
  backend: BackendClient,
  snapshot: CodexRevProxySnapshot | null,
  setSnapshot: (next: CodexRevProxySnapshot) => void,
  runAction: RunActionFn,
  bridge: SwitchSessionBridge,
) {
  return {
    switchAndStart: createSwitchAndStartAction(backend, snapshot, setSnapshot, runAction, bridge),
    stopProxy: createStopProxyAction(backend, snapshot, setSnapshot, runAction, bridge),
    bindOAuth: createBindOAuthAction(backend, snapshot, setSnapshot, runAction, bridge),
  };
}

function buildRevProxyConfigActions(
  backend: BackendClient,
  snapshot: CodexRevProxySnapshot | null,
  setSnapshot: (next: CodexRevProxySnapshot) => void,
  refresh: () => Promise<CodexRevProxySnapshot | null>,
  runAction: <T>(key: string, fn: () => Promise<T>, silentToast?: boolean) => Promise<T | null>,
) {
  return {
    startService: () =>
      runAction("service", async () => {
        const next = await backend.call("codex.revproxyStartService", {});
        setSnapshot(next);
        showMoteHaloToast(t("codex:revproxy.hook.serviceReady"));
        return next;
      }),
    openCodex: async () => {
      await runAction("open", async () => {
        await backend.call("codex.revproxyOpenCodex", {});
        showMoteHaloToast(t("codex:revproxy.hook.openingCodex"));
      });
    },
    updateWhitelist: async (accountIds: readonly string[]) => {
      await runAction("whitelist", async () => {
        const next = normalizeRevProxySnapshot(
          await backend.call("codex.revproxyUpdateWhitelist", {
            accountIds: [...accountIds],
          }),
        );
        setSnapshot(next);
      });
    },
    updateConfig: async (patch: RevProxyConfigPatch) => {
      await runAction("config", async () => {
        const next = normalizeRevProxySnapshot(await backend.call("codex.revproxyUpdateConfig", patch));
        setSnapshot(next);
        showMoteHaloToast(t("codex:revproxy.hook.configSaved"));
      });
    },
    updateClient: (patch: RevProxyClientPatch) =>
      runAction("client", async () => {
        const next = normalizeRevProxySnapshot(await backend.call("codex.revproxyClient", patch));
        setSnapshot(next);
        return next;
      }),
    probeAccount: (accountId?: string) =>
      runAction("probe", async () => {
        const res = await backend.call("codex.revproxyProbeAccount", { accountId });
        await refresh();
        const okCount = res.results.filter((r) => r.ok).length;
        showMoteHaloToast(
          res.results.length === 1
            ? res.results[0]!.ok
              ? t("codex:revproxy.hook.probeOk", { ms: res.results[0]!.latencyMs })
              : t("codex:revproxy.hook.probeFail", { detail: res.results[0]!.detail })
            : t("codex:revproxy.hook.probeAll", { ok: okCount, total: res.results.length }),
        );
        return res.results;
      }),
    runDoctor: () =>
      runAction("doctor", async () => backend.call("codex.revproxyDoctor", {})),
    reloadEngine: () =>
      runAction("reload", async () => {
        const next = normalizeRevProxySnapshot(await backend.call("codex.revproxyReload", {}));
        setSnapshot(next);
        showMoteHaloToast(t("codex:revproxy.hook.reloadDone"));
        return next;
      }),
    checkEngine: () =>
      runAction("checkEngine", async () => {
        const info = await backend.call("codex.revproxyCheckEngine", {});
        await refresh();
        showMoteHaloToast(
          info.updateAvailable
            ? t("codex:revproxy.hook.engineUpdateFound", { version: info.latestVersion ?? "" })
            : t("codex:revproxy.hook.engineUpToDate", { version: info.latestVersion ?? info.version ?? t("codex:revproxy.hook.engineLatestFallback") }),
        );
        return info;
      }),
    downloadEngine: () =>
      runAction("downloadEngine", async () => {
        const info = await backend.call("codex.revproxyDownloadEngine", {});
        await refresh();
        showMoteHaloToast(t("codex:revproxy.hook.engineReady", { version: info.version ?? "" }));
        return info;
      }),
    uninstallEngine: () =>
      runAction("uninstallEngine", async () => {
        const info = await backend.call("codex.revproxyUninstallEngine", {});
        await refresh();
        showMoteHaloToast(t("codex:revproxy.hook.engineUninstalled"));
        return info;
      }),
    copyEndpoint: async () => {
      const url = snapshot?.baseUrl ?? "http://127.0.0.1:8317/v1";
      try {
        await navigator.clipboard.writeText(url);
      } catch {
        showMoteHaloToast(t("codex:revproxy.hook.copyFailed"));
        return;
      }
      showMoteHaloToast(t("codex:revproxy.hook.copiedEndpoint", { url }));
    },
    copyApiKey: async (clientId?: string) => {
      try {
        const res = await backend.call("codex.revproxyRevealKey", clientId ? { id: clientId } : {});
        await navigator.clipboard.writeText(res.apiKey);
        showMoteHaloToast(clientId && clientId !== "default" ? t("codex:revproxy.hook.copiedClientKey") : t("codex:revproxy.hook.copiedLocalKey"));
      } catch (err) {
        showMoteHaloToast(err instanceof Error ? err.message : t("codex:revproxy.hook.readKeyFailed"));
      }
    },
    revealApiKey: async (clientId?: string) => {
      try {
        const res = await backend.call("codex.revproxyRevealKey", clientId ? { id: clientId } : {});
        return res.apiKey;
      } catch (err) {
        showMoteHaloToast(err instanceof Error ? err.message : t("codex:revproxy.hook.readKeyFailed"));
        return null;
      }
    },
    queryLogs: async (params: RevProxyLogQuery) => {
      const res = await backend.call("codex.revproxyLogs", params);
      return {
        items: Array.isArray(res?.items) ? res.items : [],
        total: typeof res?.total === "number" ? res.total : 0,
        hasMore: Boolean(res?.hasMore),
      };
    },
    clearLogs: async () => {
      await runAction("clearLogs", async () => {
        await backend.call("codex.revproxyClearLogs", {});
        await refresh();
        showMoteHaloToast(t("codex:revproxy.hook.logsCleared"));
      });
    },
  };
}

export function useCodexRevProxy(opts: UseCodexRevProxyOptions = {}): CodexRevProxyController {
  const { pollActive = false } = opts;
  const env = useAppEnvironment();
  const [cardHidden, setCardHidden] = useTraceBool(CODEXTraceKeys.codexRevproxyCardHidden);
  const [rawTab, setRawTab] = useTraceString(CODEXTraceKeys.codexRevproxyModalTab);
  const modalTab = normalizeModalTab(rawTab);

  // @ephemeral-state: 后端实时反代快照与进行中操作锁，每次打开从守护进程水合
  const [snapshot, setSnapshot] = useState<CodexRevProxySnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [busyAction, setBusyAction] = useState<string | null>(null);

  const { data, refetch } = useRpcQuery(
    "codex.revproxyStatus",
    {},
    { staleTime: 1000, refetchInterval: pollActive ? 15000 : false },
  );
  const accept = useCallback((raw?: CodexRevProxySnapshot) => {
    if (!raw?.config || !raw.engine) return null;
    const next = normalizeRevProxySnapshot(raw);
    setSnapshot((prev) => (prev && prev.updatedAtMs > next.updatedAtMs ? prev : next));
    setLoading(false);
    return next;
  }, []);
  useEffect(() => {
    accept(data);
  }, [data, accept]);
  const refresh = useCallback(async () => accept((await refetch({ cancelRefetch: false })).data), [refetch, accept]);
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const schedule = () => {
      if (document.hidden || timer) return;
      timer = setTimeout(() => {
        timer = undefined;
        void refresh();
      }, 160);
    };
    const unsub = env.backend.subscribe("codex.revproxy.updated", schedule);
    const activity = env.backend.subscribe("codex.revproxy.activity", (ev) => {
      if (!document.hidden) setSnapshot((prev) => (prev ? { ...prev, active: ev.active } : prev));
    });
    const platform = env.backend.subscribe("ai.platform.updated", (ev) => {
      if (ev.platform === "codex") schedule();
    });
    document.addEventListener("visibilitychange", schedule);
    return () => {
      unsub();
      activity();
      platform();
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", schedule);
    };
  }, [env.backend, refresh]);

  const hideCard = useCallback(() => {
    setCardHidden(true);
    showMoteHaloToast(t("codex:revproxy.hook.cardHiddenToast"));
  }, [setCardHidden]);

  const showCard = useCallback(() => {
    setCardHidden(false);
    showMoteHaloToast(t("codex:revproxy.hook.cardShownToast"));
  }, [setCardHidden]);

  const setModalTab = useCallback((tab: CodexRevProxyModalTab) => setRawTab(tab), [setRawTab]);

  const runAction = useCallback(async <T>(key: string, fn: () => Promise<T>, silentToast = false): Promise<T | null> => {
    setBusyAction(key);
    try {
      return await fn();
    } catch (err) {
      if (!silentToast) {
        showMoteHaloToast(err instanceof Error ? err.message : t("codex:revproxy.hook.actionFailed"));
      }
      return null;
    } finally {
      setBusyAction(null);
    }
  }, []);

  const aiStoreApi = useOptionalAIStoreApi();
  const bridge: SwitchSessionBridge = aiStoreApi
    ? {
        begin: (init) => aiStoreApi.getState().beginCustomSwitchSession(init),
        complete: (msg, warn) => aiStoreApi.getState().completeCustomSwitchSession(msg, warn),
        fail: (err) => aiStoreApi.getState().failCustomSwitchSession(err),
        loadPlatform: (plat, force) => aiStoreApi.getState().loadPlatform(plat, force),
        loadOverview: () => aiStoreApi.getState().loadOverview(),
      }
    : {};

  const switchActions = buildRevProxySwitchActions(env.backend, snapshot, setSnapshot, runAction, bridge);
  const configActions = buildRevProxyConfigActions(env.backend, snapshot, setSnapshot, refresh, runAction);

  return {
    snapshot,
    loading,
    busyAction,
    cardHidden,
    modalTab,
    setModalTab,
    hideCard,
    showCard,
    refresh,
    ...switchActions,
    ...configActions,
  };
}
