import React, { useEffect, useMemo } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { ShellPage } from "@motehalo/app-shell";
import { getRegisteredRouteRenderers } from "@motehalo/core-navigation";
import { OperationTraceKeys } from "@motehalo/core-persistence";
import {
  createUpdaterPromptSession,
  registerUpdaterPromptPresenter,
} from "@motehalo/domain";
import { AIRuntimeProvider } from "@motehalo/feature-ai-overview-ui";
import { registerDesktopUpdaterPresenter } from "@motehalo/feature-updater-ui";
import { ensureDesktopFeaturesRegistered } from "./featureRegistry";

ensureDesktopFeaturesRegistered();

export const MainShellRoot: React.FC = () => {
  const env = useAppEnvironment();

  useEffect(() => {
    registerDesktopUpdaterPresenter();
    let cancelled = false;
    const promptSession = createUpdaterPromptSession({
      backend: env.backend,
      onInstall: () => {
        void env.backend.call("updater.install", {}).catch(() => {});
      },
    });
    const shouldAutoCheck = () => env.traceManager.get(OperationTraceKeys.updaterAutoCheck) !== "false";
    const detachForeground = promptSession.attachForegroundListeners(() => cancelled, shouldAutoCheck);

    void (async () => {
      try {
        await env.traceManager.hydrateFromBackend();
        if (cancelled || !shouldAutoCheck()) return;
        await promptSession.checkOnStartup(() => cancelled);
      } catch {
        // 离线或单测环境下静默忽略启动自动检查异常
      }
    })();

    return () => {
      cancelled = true;
      detachForeground();
      promptSession.dispose();
      registerUpdaterPromptPresenter(null);
    };
  }, [env]);

  const routeRenderers = useMemo(() => getRegisteredRouteRenderers(), []);

  return (
    <AIRuntimeProvider>
      <ShellPage routeRenderers={routeRenderers} />
    </AIRuntimeProvider>
  );
};
