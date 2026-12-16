import { useCallback, useEffect, useState } from "react";
import {
  useAppEnvironment,
  useTraceBool,
  useTraceString,
  type BackendClient,
} from "@mote/app-desktop-ipc";
import { showMoteToast } from "@mote/core-design-system";
import { CODEXTraceKeys } from "../generated/traceKeys";
import {
  normalizeModalTab,
  normalizeRevProxySnapshot,
  type CodexRevProxyEngineInfo,
  type CodexRevProxyLogsPage,
  type CodexRevProxyModalTab,
  type CodexRevProxySnapshot,
} from "./types";

export interface UseCodexRevProxyOptions {
  readonly pollActive?: boolean;
}

export interface RevProxyConfigPatch {
  readonly port?: number;
  readonly routingStrategy?: string;
  readonly autoRestartCodex?: boolean;
  readonly syncWsl?: boolean;
  readonly customBinaryPath?: string;
  readonly regenerateApiKey?: boolean;
}

export interface RevProxyLogQuery {
  readonly outcome?: string;
  readonly model?: string;
  readonly accountId?: string;
  readonly search?: string;
  readonly offset?: number;
  readonly limit?: number;
}

export interface CodexRevProxyController {
  readonly snapshot: CodexRevProxySnapshot | null;
  readonly loading: boolean;
  readonly busyAction: string | null;
  readonly cardHidden: boolean;
  readonly modalTab: CodexRevProxyModalTab;
  readonly setModalTab: (tab: CodexRevProxyModalTab) => void;
  readonly hideCard: () => void;
  readonly showCard: () => void;
  readonly refresh: () => Promise<CodexRevProxySnapshot | null>;
  readonly switchAndStart: (launchCodex: boolean) => Promise<CodexRevProxySnapshot | null>;
  readonly stopProxy: (restoreCodex?: boolean) => Promise<CodexRevProxySnapshot | null>;
  readonly openCodex: () => Promise<void>;
  readonly updateWhitelist: (accountIds: readonly string[]) => Promise<void>;
  readonly updateConfig: (patch: RevProxyConfigPatch) => Promise<void>;
  readonly checkEngine: () => Promise<CodexRevProxyEngineInfo | null>;
  readonly downloadEngine: () => Promise<CodexRevProxyEngineInfo | null>;
  readonly uninstallEngine: () => Promise<CodexRevProxyEngineInfo | null>;
  readonly copyEndpoint: () => Promise<void>;
  readonly copyApiKey: () => Promise<void>;
  readonly queryLogs: (params: RevProxyLogQuery) => Promise<CodexRevProxyLogsPage>;
  readonly clearLogs: () => Promise<void>;
}

function buildRevProxyActions(
  backend: BackendClient,
  snapshot: CodexRevProxySnapshot | null,
  setSnapshot: (next: CodexRevProxySnapshot) => void,
  refresh: () => Promise<CodexRevProxySnapshot | null>,
  runAction: <T>(key: string, fn: () => Promise<T>) => Promise<T | null>,
) {
  return {
    switchAndStart: (launchCodex: boolean) =>
      runAction("start", async () => {
        const next = normalizeRevProxySnapshot(
          await backend.call("codex.revproxySwitchAndStart", { launchCodex }),
        );
        setSnapshot(next);
        showMoteToast(launchCodex ? "已切入 Codex 反代池并启动 Codex" : "已切入 Codex 反代池");
        return next;
      }),
    stopProxy: (restoreCodex = true) =>
      runAction("stop", async () => {
        const next = normalizeRevProxySnapshot(
          await backend.call("codex.revproxyStop", { restoreCodex }),
        );
        setSnapshot(next);
        showMoteToast(restoreCodex ? "已停止反代并恢复本机 Codex 官方直连" : "已停止 Codex 反代");
        return next;
      }),
    openCodex: async () => {
      await runAction("open", async () => {
        await backend.call("codex.revproxyOpenCodex", {});
        showMoteToast("正在拉起 Codex 客户端");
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
        const next = normalizeRevProxySnapshot(
          await backend.call("codex.revproxyUpdateConfig", patch),
        );
        setSnapshot(next);
        showMoteToast("反代网关配置已保存");
      });
    },
    checkEngine: () =>
      runAction("checkEngine", async () => {
        const info = await backend.call("codex.revproxyCheckEngine", {});
        await refresh();
        showMoteToast(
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
        showMoteToast(`CLIProxyAPI ${info.version ?? ""} 已就绪`);
        return info;
      }),
    uninstallEngine: () =>
      runAction("uninstallEngine", async () => {
        const info = await backend.call("codex.revproxyUninstallEngine", {});
        await refresh();
        showMoteToast("已卸载 CLIProxyAPI 反代引擎");
        return info;
      }),
    copyEndpoint: async () => {
      const url = snapshot?.baseUrl ?? "http://127.0.0.1:8317/v1";
      await navigator.clipboard?.writeText(url).catch(() => {});
      showMoteToast(`已复制反代端点：${url}`);
    },
    copyApiKey: async () => {
      try {
        const res = await backend.call("codex.revproxyRevealKey", {});
        await navigator.clipboard?.writeText(res.apiKey).catch(() => {});
        showMoteToast("已复制本地反代 API Key");
      } catch (err) {
        showMoteToast(err instanceof Error ? err.message : "读取本地 Key 失败");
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
        showMoteToast("已清空反代请求日志");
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

  const refresh = useCallback(async (): Promise<CodexRevProxySnapshot | null> => {
    try {
      const next = await env.backend.call("codex.revproxyStatus", {});
      if (next && typeof next === "object" && "config" in next && "engine" in next && "poolQuota" in next) {
        const normalized = normalizeRevProxySnapshot(next);
        setSnapshot(normalized);
        return normalized;
      }
      return null;
    } catch {
      return null;
    } finally {
      setLoading(false);
    }
  }, [env.backend]);

  useEffect(() => {
    void refresh();
    const unsub = env.backend.subscribe("codex.revproxy.updated", () => void refresh());
    const unsubPlat = env.backend.subscribe("ai.platform.updated", () => void refresh());
    return () => {
      unsub();
      unsubPlat();
    };
  }, [env.backend, refresh]);

  useEffect(() => {
    if (!pollActive) return;
    const timer = setInterval(() => void refresh(), 5000);
    return () => clearInterval(timer);
  }, [pollActive, refresh]);

  const hideCard = useCallback(() => {
    setCardHidden(true);
    showMoteToast("已隐藏 Codex 反代卡片，可随时在右上角「更多操作（⋯）」菜单中重新开启");
  }, [setCardHidden]);

  const showCard = useCallback(() => {
    setCardHidden(false);
    showMoteToast("已重新显示 Codex 首位反代卡片");
  }, [setCardHidden]);

  const setModalTab = useCallback((tab: CodexRevProxyModalTab) => setRawTab(tab), [setRawTab]);

  const runAction = useCallback(async <T,>(key: string, fn: () => Promise<T>): Promise<T | null> => {
    setBusyAction(key);
    try {
      return await fn();
    } catch (err) {
      showMoteToast(err instanceof Error ? err.message : "操作失败");
      return null;
    } finally {
      setBusyAction(null);
    }
  }, []);

  const actions = buildRevProxyActions(env.backend, snapshot, setSnapshot, refresh, runAction);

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
    ...actions,
  };
}
