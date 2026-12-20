import "../locales/zh-CN";
import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from "react";
import { useAppEnvironment, type AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t } from "@motehalo/core-i18n";
import { ANTIGRAVITYTraceKeys } from "../generated/traceKeys";
import type { AgyCLIInstallStatus } from "../types";

function isAgyCliBusyPhase(phase?: string): boolean {
  return (
    phase === "checking" ||
    phase === "downloading" ||
    phase === "verifying" ||
    phase === "installing"
  );
}

export interface AgyCliController {
  readonly status: AgyCLIInstallStatus | null;
  readonly busy: boolean;
  readonly ready: boolean;
  readonly justInstalled: boolean;
  readonly dismissed: boolean;
  readonly forceVisible: boolean;
  readonly fetchStatus: (force: boolean) => Promise<AgyCLIInstallStatus | null>;
  readonly startInstall: () => Promise<void>;
  readonly installOrReveal: () => Promise<void>;
  readonly cancelInstall: () => Promise<void>;
  readonly dismiss: () => void;
  readonly clearJustInstalled: () => void;
}

const AgyCliContext = createContext<AgyCliController | null>(null);

export function useOptionalAgyCliController(): AgyCliController | null {
  return useContext(AgyCliContext);
}

export const AgyCliProvider: React.FC<{ readonly children: React.ReactNode }> = ({ children }) => {
  const env = useAppEnvironment();
  const controller = useAgyCliController(env, { enabled: true });
  return React.createElement(AgyCliContext.Provider, { value: controller }, children);
};

function useAgyCliDismissedState(traceManager: AppEnvironment["traceManager"]) {
  const [dismissed, setDismissedState] = useState<boolean>(
    () => traceManager?.get(ANTIGRAVITYTraceKeys.antigravityCliFloatingDismissed) === "true",
  );
  const setDismissed = useCallback(
    (next: boolean) => {
      setDismissedState(next);
      traceManager?.set(
        ANTIGRAVITYTraceKeys.antigravityCliFloatingDismissed,
        next ? "true" : "false",
      );
    },
    [traceManager],
  );
  useEffect(() => {
    if (typeof traceManager?.subscribe !== "function") return;
    return traceManager.subscribe(() => {
      setDismissedState(
        traceManager.get(ANTIGRAVITYTraceKeys.antigravityCliFloatingDismissed) === "true",
      );
    });
  }, [traceManager]);
  return [dismissed, setDismissed] as const;
}

function useAgyCliSyncEffects(args: {
  readonly env: AppEnvironment;
  readonly enabled: boolean;
  readonly busy: boolean;
  readonly fetchStatus: (force: boolean) => Promise<AgyCLIInstallStatus | null>;
  readonly hideTimerRef: React.MutableRefObject<ReturnType<typeof setTimeout> | null>;
}) {
  const { env, enabled, busy, fetchStatus, hideTimerRef } = args;

  useEffect(() => {
    if (!enabled) return;
    void fetchStatus(false);
  }, [enabled, fetchStatus]);

  useEffect(() => {
    const unsub = env.backend.subscribe("ai.progress", (ev) => {
      if (!ev || typeof ev !== "object") return;
      if (ev.kind !== "install_agy_cli") return;
      void fetchStatus(ev.status === "completed" || ev.status === "failed");
    });
    return () => unsub();
  }, [env.backend, fetchStatus]);

  useEffect(() => {
    if (!busy) return;
    const timer = setInterval(() => {
      void fetchStatus(false);
    }, 900);
    return () => clearInterval(timer);
  }, [busy, fetchStatus]);

  useEffect(() => {
    return () => {
      if (hideTimerRef.current) clearTimeout(hideTimerRef.current);
    };
  }, [hideTimerRef]);
}

export function useAgyCliController(
  env: AppEnvironment,
  options: { readonly enabled: boolean },
): AgyCliController {
  const { enabled } = options;
  const [status, setStatus] = useState<AgyCLIInstallStatus | null>(null);
  const [dismissed, setDismissed] = useAgyCliDismissedState(env.traceManager);
  const [starting, setStarting] = useState(false);
  const [justInstalled, setJustInstalled] = useState(false);
  const [forceVisible, setForceVisible] = useState(false);
  const wasBusyRef = useRef(false);
  const hideTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const notifyInstallReady = useCallback(
    (next: AgyCLIInstallStatus) => {
      setDismissed(false);
      if (!wasBusyRef.current) return;
      wasBusyRef.current = false;
      setJustInstalled(true);
      showMoteHaloToast(
        t("antigravity:cli.toastReady", { version: next.installedVersion ? `v${next.installedVersion} ` : "" }),
      );
      if (hideTimerRef.current) clearTimeout(hideTimerRef.current);
      hideTimerRef.current = setTimeout(() => {
        setJustInstalled(false);
        setForceVisible(false);
      }, 5000);
    },
    [setDismissed],
  );

  const fetchStatus = useCallback(
    async (force: boolean): Promise<AgyCLIInstallStatus | null> => {
      try {
        const next = await env.backend.call("antigravity.cliStatus", { force });
        if (!next || typeof next !== "object") return null;
        setStatus(next);
        if (next.ready) notifyInstallReady(next);
        else if (isAgyCliBusyPhase(next.phase)) wasBusyRef.current = true;
        else if (next.phase === "failed" || next.phase === "cancelled") wasBusyRef.current = false;
        return next;
      } catch {
        return null;
      }
    },
    [env.backend, notifyInstallReady],
  );

  const busy = starting || isAgyCliBusyPhase(status?.phase);
  useAgyCliSyncEffects({ env, enabled, busy, fetchStatus, hideTimerRef });

  const startInstall = useCallback(async () => {
    if (busy) return;
    setStarting(true);
    setJustInstalled(false);
    wasBusyRef.current = true;
    try {
      const next = await env.backend.call("antigravity.installCli", {});
      if (next && typeof next === "object") setStatus(next);
    } catch (err) {
      wasBusyRef.current = false;
      showMoteHaloToast(err instanceof Error ? err.message : t("antigravity:cli.toastStartFailed"));
      void fetchStatus(true);
    } finally {
      setStarting(false);
    }
  }, [busy, env.backend, fetchStatus]);

  const installOrReveal = useCallback(async () => {
    setDismissed(false);
    setForceVisible(true);
    const cur = status ?? (await fetchStatus(false));
    if (cur?.ready || isAgyCliBusyPhase(cur?.phase) || starting) return;
    if (cur && !cur.supported) return;
    await startInstall();
  }, [status, fetchStatus, starting, startInstall, setDismissed]);

  const cancelInstall = useCallback(async () => {
    try {
      const next = await env.backend.call("antigravity.cancelCliInstall", {});
      if (next && typeof next === "object") setStatus(next);
      wasBusyRef.current = false;
    } catch {
      // ignore
    }
  }, [env.backend]);

  const dismiss = useCallback(() => {
    if (justInstalled) setJustInstalled(false);
    else setDismissed(true);
    setForceVisible(false);
  }, [justInstalled, setDismissed]);

  const clearJustInstalled = useCallback(() => {
    setJustInstalled(false);
    setForceVisible(false);
  }, []);

  return {
    status,
    busy,
    ready: Boolean(status?.ready),
    justInstalled,
    dismissed,
    forceVisible,
    fetchStatus,
    startInstall,
    installOrReveal,
    cancelInstall,
    dismiss,
    clearJustInstalled,
  };
}
