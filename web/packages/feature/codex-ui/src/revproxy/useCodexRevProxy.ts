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
    { key: "prepare", title: "校验号池与 OAuth 绑定", status: "running", detail: "正在校验白名单号池与绑定 OAuth 登录身份" },
    { key: "start_proxy", title: "启动本地反代网关", status: "pending" },
    { key: "stop_client", title: "优雅退出 Codex 客户端", status: rest },
    { key: "write_creds", title: "写入反代路由与 OAuth 身份", status: "pending" },
    { key: "cooldown", title: "自然冷却等待", status: rest },
    { key: "launch_client", title: "模拟桌面启动", status: rest },
    { key: "verify", title: "核验反代状态就绪", status: "pending" },
  ];
}

function buildStopSteps(expectRestart: boolean): SwitchProgressStep[] {
  const rest: SwitchProgressStep["status"] = expectRestart ? "pending" : "skipped";
  return [
    { key: "stop_proxy", title: "停止本地反代网关", status: "running", detail: "正在回写轮转凭据并关闭本地反代进程" },
    { key: "stop_client", title: "优雅退出 Codex 客户端", status: rest },
    { key: "write_creds", title: "恢复官方直连配置", status: "pending" },
    { key: "cooldown", title: "自然冷却等待", status: rest },
    { key: "launch_client", title: "模拟桌面启动", status: rest },
    { key: "verify", title: "核验官方直连就绪", status: "pending" },
  ];
}

function buildRebindSteps(expectRestart: boolean): SwitchProgressStep[] {
  const rest: SwitchProgressStep["status"] = expectRestart ? "pending" : "skipped";
  return [
    { key: "prepare", title: "校验新绑定 OAuth 账号", status: "running", detail: "正在校验并刷新目标 OAuth 凭据" },
    { key: "stop_client", title: "优雅退出 Codex 客户端", status: rest },
    { key: "write_creds", title: "热写入 OAuth 登录身份", status: "pending" },
    { key: "cooldown", title: "自然冷却等待", status: rest },
    { key: "launch_client", title: "模拟桌面启动", status: rest },
    { key: "verify", title: "核验反代绑定就绪", status: "pending" },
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
        const boundLabel = snapshot?.boundOAuth?.email ? `Codex 反代池 · ${snapshot.boundOAuth.email}` : "Codex 反代池";
        bridge.begin?.({
          taskId,
          platform: "codex",
          platformLabel: "Codex",
          accountId: "__codex_revproxy__",
          accountLabel: boundLabel,
          steps: buildStartSteps(expectRestart),
          customTitles: {
            running: "正在切入 Codex 反代池",
            completed: "已切入 Codex 反代池",
            completedWarning: "已切入反代池（有提示）",
            failed: "切入反代池未完成",
            minimizedRunning: "正在切入反代",
            minimizedCompleted: "反代已启动",
            minimizedFailed: "切入反代失败",
            footerHint: "双轨模式：auth.json 保持 OAuth 登录态，config.toml 转发至本地反代",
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
              launchCodex ? "已切入 Codex 反代池并启动客户端" : "已切入 Codex 反代池",
              next.lastError || undefined,
            );
          } else {
            showMoteHaloToast(launchCodex ? "已切入 Codex 反代池并启动 Codex" : "已切入 Codex 反代池");
          }
          void Promise.all([bridge.loadPlatform?.("codex", true), bridge.loadOverview?.()]);
          return next;
        } catch (err) {
          bridge.fail?.(err instanceof Error ? err.message : "切入反代池失败");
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
            accountLabel: "恢复 Codex 官方直连",
            steps: buildStopSteps(Boolean(snapshot?.config.autoRestartCodex ?? true)),
            customTitles: {
              running: "正在停止反代并恢复直连",
              completed: "已恢复官方直连",
              completedWarning: "已停止反代（有提示）",
              failed: "停止反代未完成",
              minimizedRunning: "正在停止反代",
              minimizedCompleted: "已恢复官方直连",
              minimizedFailed: "停止反代失败",
              footerHint: "自动回写轮转凭据并按「原普通号 → 绑定 OAuth → 切前快照」顺序恢复",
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
              next.running ? "已恢复直连，其他客户端服务继续运行" : "已停止反代并恢复本机 Codex 官方直连",
              next.lastError || undefined,
            );
          } else {
            showMoteHaloToast(
              next.running
                ? "已恢复直连，服务继续运行"
                : !snapshot?.activeMode
                  ? "服务已停止"
                  : restoreCodex
                    ? "已停止反代并恢复本机 Codex 官方直连"
                    : "已停止 Codex 反代",
            );
          }
          void Promise.all([bridge.loadPlatform?.("codex", true), bridge.loadOverview?.()]);
          return next;
        } catch (err) {
          if (trackDialog) bridge.fail?.(err instanceof Error ? err.message : "停止反代失败");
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
            accountLabel: "热更新反代 OAuth 绑定",
            steps: buildRebindSteps(Boolean(snapshot?.config.autoRestartCodex ?? true)),
            customTitles: {
              running: "正在热更新反代 OAuth 绑定",
              completed: "OAuth 绑定已生效",
              completedWarning: "OAuth 绑定已更新（有提示）",
              failed: "热更新 OAuth 绑定未完成",
              minimizedRunning: "正在更新 OAuth 绑定",
              minimizedCompleted: "OAuth 绑定已生效",
              minimizedFailed: "更新 OAuth 绑定失败",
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
            bridge.complete?.("已热更新反代 OAuth 登录身份");
          } else {
            showMoteHaloToast(accountId ? "已更新反代 OAuth 绑定账号" : "已解除反代 OAuth 绑定");
          }
          void bridge.loadPlatform?.("codex", true);
          return next;
        } catch (err) {
          if (hotActive) bridge.fail?.(err instanceof Error ? err.message : "更新 OAuth 绑定失败");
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
        showMoteHaloToast("本地服务已就绪");
        return next;
      }),
    openCodex: async () => {
      await runAction("open", async () => {
        await backend.call("codex.revproxyOpenCodex", {});
        showMoteHaloToast("正在拉起 Codex 客户端");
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
        showMoteHaloToast("反代网关配置已保存");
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
              ? `拨测通过 · ${res.results[0]!.latencyMs}ms`
              : `拨测失败 · ${res.results[0]!.detail}`
            : `全池拨测完成：${okCount}/${res.results.length} 连通正常`,
        );
        return res.results;
      }),
    runDoctor: () =>
      runAction("doctor", async () => backend.call("codex.revproxyDoctor", {})),
    reloadEngine: () =>
      runAction("reload", async () => {
        const next = normalizeRevProxySnapshot(await backend.call("codex.revproxyReload", {}));
        setSnapshot(next);
        showMoteHaloToast("蓝绿无缝热切已完成");
        return next;
      }),
    checkEngine: () =>
      runAction("checkEngine", async () => {
        const info = await backend.call("codex.revproxyCheckEngine", {});
        await refresh();
        showMoteHaloToast(
          info.updateAvailable
            ? `发现 CLIProxyAPI 新版本 ${info.latestVersion ?? ""}`
            : `已核验最新版本：${info.latestVersion ?? info.version ?? "最新"}`,
        );
        return info;
      }),
    downloadEngine: () =>
      runAction("downloadEngine", async () => {
        const info = await backend.call("codex.revproxyDownloadEngine", {});
        await refresh();
        showMoteHaloToast(`CLIProxyAPI ${info.version ?? ""} 已就绪`);
        return info;
      }),
    uninstallEngine: () =>
      runAction("uninstallEngine", async () => {
        const info = await backend.call("codex.revproxyUninstallEngine", {});
        await refresh();
        showMoteHaloToast("已卸载 CLIProxyAPI 反代引擎");
        return info;
      }),
    copyEndpoint: async () => {
      const url = snapshot?.baseUrl ?? "http://127.0.0.1:8317/v1";
      try {
        await navigator.clipboard.writeText(url);
      } catch {
        showMoteHaloToast("复制失败，请检查剪贴板权限");
        return;
      }
      showMoteHaloToast(`已复制反代端点：${url}`);
    },
    copyApiKey: async (clientId?: string) => {
      try {
        const res = await backend.call("codex.revproxyRevealKey", clientId ? { id: clientId } : {});
        await navigator.clipboard.writeText(res.apiKey);
        showMoteHaloToast(clientId && clientId !== "default" ? "已复制该客户端接入密钥" : "已复制本地反代 API Key");
      } catch (err) {
        showMoteHaloToast(err instanceof Error ? err.message : "读取本地 Key 失败");
      }
    },
    revealApiKey: async (clientId?: string) => {
      try {
        const res = await backend.call("codex.revproxyRevealKey", clientId ? { id: clientId } : {});
        return res.apiKey;
      } catch (err) {
        showMoteHaloToast(err instanceof Error ? err.message : "读取本地 Key 失败");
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
        showMoteHaloToast("已清空反代请求日志");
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
    showMoteHaloToast("已隐藏 Codex 反代卡片，可随时在右上角「更多操作（⋯）」菜单中重新开启");
  }, [setCardHidden]);

  const showCard = useCallback(() => {
    setCardHidden(false);
    showMoteHaloToast("已重新显示 Codex 首位反代卡片");
  }, [setCardHidden]);

  const setModalTab = useCallback((tab: CodexRevProxyModalTab) => setRawTab(tab), [setRawTab]);

  const runAction = useCallback(async <T>(key: string, fn: () => Promise<T>, silentToast = false): Promise<T | null> => {
    setBusyAction(key);
    try {
      return await fn();
    } catch (err) {
      if (!silentToast) {
        showMoteHaloToast(err instanceof Error ? err.message : "操作失败");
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
