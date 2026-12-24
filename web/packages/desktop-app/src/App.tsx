import React, { Suspense, useEffect, useMemo, useState } from "react";
import {
  AppEnvironmentProvider,
  BackendClient,
  createMoteHaloQueryClient,
  useAppEnvironment,
} from "@motehalo/app-desktop-ipc";
import {
  installChunkLoadRecovery,
  MoteHaloErrorBoundary,
  MoteHaloOverlayProvider,
  MoteHaloThemeProvider,
  useMoteHaloTheme,
} from "@motehalo/core-design-system";
import {
  MoteHaloI18nProvider,
  normalizeLocale,
  setAppLocale,
  t,
  useAppLocale,
} from "@motehalo/core-i18n";
import "./locales/zh-CN";
import { getRegisteredExtraView, registerFeatureManifests } from "@motehalo/core-navigation";
import { OperationTraceKeys, OperationTraceManager } from "@motehalo/core-persistence";
import {
  normalizeSettingsSnapshot,
  registerUpdaterSnoozeStorage,
} from "@motehalo/domain";

const LazyMainShellRoot = React.lazy(() =>
  import("./MainShellRoot").then((m) => ({ default: m.MainShellRoot })),
);

const SYSTOOLS_EXTRA_VIEWS = new Set([
  "taskbar-net-popover",
  "taskbar-perf-popover",
  "file-unlocker",
]);

const AI_EXTRA_VIEWS = new Set([
  "taskbar-popover",
  "platform-usage",
]);

const loadedExtraBuckets = new Set<string>();

async function ensureExtraViewRegistered(viewKey: string): Promise<void> {
  if (getRegisteredExtraView(viewKey)) return;
  if (SYSTOOLS_EXTRA_VIEWS.has(viewKey)) {
    if (!loadedExtraBuckets.has("systools")) {
      const mod = await import("@motehalo/feature-systools-ui");
      registerFeatureManifests([mod.systoolsFeatureManifest]);
      loadedExtraBuckets.add("systools");
    }
    return;
  }
  if (AI_EXTRA_VIEWS.has(viewKey)) {
    if (!loadedExtraBuckets.has("ai-all")) {
      const reg = await import("./featureRegistry");
      reg.ensureDesktopFeaturesRegistered();
      loadedExtraBuckets.add("ai-all");
    }
    return;
  }
  if (!loadedExtraBuckets.has("ai-all")) {
    const reg = await import("./featureRegistry");
    reg.ensureDesktopFeaturesRegistered();
    loadedExtraBuckets.add("ai-all");
  }
}

const BootShellSkeleton: React.FC = () => (
  <div
    data-testid="app-boot-skeleton"
    role="status"
    aria-busy="true"
    aria-label="MoteHalo"
    className="flex h-screen w-screen overflow-hidden"
    style={{
      backgroundColor: "var(--motehalo-app-bg)",
      color: "var(--motehalo-text-tertiary)",
    }}
  >
    <div
      className="hidden h-full w-[220px] shrink-0 flex-col gap-3 p-4 sm:flex"
      style={{
        backgroundColor: "var(--motehalo-sidebar-bg)",
        borderRight: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex items-center gap-2.5 pb-2">
        <div
          className="h-7 w-7 animate-pulse rounded-[8px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        />
        <span
          className="text-[13px] font-semibold tracking-tight"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          MoteHalo
        </span>
      </div>
      {[0, 1, 2, 3, 4].map((idx) => (
        <div
          key={idx}
          className="h-8 animate-pulse rounded-[9px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        />
      ))}
    </div>
    <div className="flex min-w-0 flex-1 flex-col gap-4 p-5">
      <div
        className="h-10 w-full animate-pulse rounded-[12px]"
        style={{
          backgroundColor: "var(--motehalo-surface)",
          border: "1px solid var(--motehalo-border)",
        }}
      />
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {[0, 1, 2].map((idx) => (
          <div
            key={idx}
            className="h-36 animate-pulse rounded-[14px]"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              border: "1px solid var(--motehalo-border)",
            }}
          />
        ))}
      </div>
    </div>
  </div>
);

const ThemeSynchronizer: React.FC<{ readonly children: React.ReactNode }> = ({ children }) => {
  const env = useAppEnvironment();
  const { applyAppearance } = useMoteHaloTheme();
  const [localeReady, setLocaleReady] = useState(
    () => normalizeLocale(env.traceManager.get(OperationTraceKeys.settingsLocale)) === "zh-CN",
  );

  useEffect(() => {
    let cancelled = false;
    const syncLocale = (raw: unknown, releaseBoot = false) => {
      const target = normalizeLocale(raw);
      void setAppLocale(target).finally(() => {
        if (!cancelled && releaseBoot) setLocaleReady(true);
      });
    };
    const cachedLocale = normalizeLocale(env.traceManager.get(OperationTraceKeys.settingsLocale));
    if (cachedLocale === "en-US") {
      syncLocale(cachedLocale, true);
    }

    void env.backend
      .call("settings.snapshot", {})
      .then((raw) => {
        if (cancelled) return;
        const norm = normalizeSettingsSnapshot(raw);
        applyAppearance(norm.settings.appearance);
        if (norm.settings.locale) {
          env.traceManager.set(OperationTraceKeys.settingsLocale, norm.settings.locale);
          syncLocale(norm.settings.locale, true);
        }
      })
      .catch(() => {
        if (!cancelled) setLocaleReady(true);
      });

    const unsubSettings = env.backend.subscribe("settings.updated", (payload) => {
      const norm = normalizeSettingsSnapshot(payload);
      applyAppearance(norm.settings.appearance);
      if (norm.settings.locale) {
        env.traceManager.set(OperationTraceKeys.settingsLocale, norm.settings.locale);
        syncLocale(norm.settings.locale);
      }
    });
    const unsubTrace = env.traceManager.subscribeKey(OperationTraceKeys.settingsLocale, () => {
      syncLocale(env.traceManager.get(OperationTraceKeys.settingsLocale));
    });
    return () => {
      cancelled = true;
      unsubSettings();
      unsubTrace();
    };
  }, [env, applyAppearance]);

  if (!localeReady) return <BootShellSkeleton />;
  return <>{children}</>;
};

const LocalizedErrorBoundary: React.FC<{ readonly children: React.ReactNode }> = ({
  children,
}) => {
  useAppLocale();
  return (
    <MoteHaloErrorBoundary
      title={t("desktopApp:errorBoundary.title")}
      description={t("desktopApp:errorBoundary.description")}
      fallbackActionLabel={t("desktopApp:errorBoundary.reloadWindow")}
      onFallbackAction={() => {
        if (typeof window !== "undefined") {
          window.location.reload();
        }
      }}
    >
      {children}
    </MoteHaloErrorBoundary>
  );
};

const TASKBAR_POPOVER_VIEWS = new Set([
  "taskbar-popover",
  "taskbar-net-popover",
  "taskbar-perf-popover",
]);

export const App: React.FC = () => {
  const [extraViewKey, setExtraViewKey] = useState<string | null>(() => {
    if (typeof window === "undefined") return null;
    return new URLSearchParams(window.location.search).get("view");
  });
  const [extraViewRev, setExtraViewRev] = useState(0);
  const isTaskbarPopoverHost = extraViewKey !== null && TASKBAR_POPOVER_VIEWS.has(extraViewKey);

  useEffect(() => {
    if (!extraViewKey) return;
    let alive = true;
    void ensureExtraViewRegistered(extraViewKey).then(() => {
      if (alive) setExtraViewRev((n) => n + 1);
    });
    return () => {
      alive = false;
    };
  }, [extraViewKey]);

  const extraViewRenderer = useMemo(
    () => getRegisteredExtraView(extraViewKey),
    [extraViewKey, extraViewRev],
  );

  const env = useMemo(() => {
    const backend = new BackendClient();
    const traceManager = new OperationTraceManager({ backend });
    const queryClient = createMoteHaloQueryClient();
    return { backend, traceManager, queryClient };
  }, []);

  useEffect(() => installChunkLoadRecovery(), []);

  useEffect(() => {
    if (!isTaskbarPopoverHost) return;
    const unsub = env.backend.subscribe("host.popoverRoute", (payload) => {
      const nextView = typeof payload?.view === "string" ? payload.view.trim() : "";
      if (!nextView || !TASKBAR_POPOVER_VIEWS.has(nextView)) return;
      const nextPlatform = typeof payload?.platform === "string" ? payload.platform.trim() : "";
      if (typeof window !== "undefined" && typeof window.history?.replaceState === "function") {
        const params = new URLSearchParams();
        params.set("view", nextView);
        if (nextPlatform) {
          params.set("platform", nextPlatform);
        }
        try {
          window.history.replaceState(null, "", `/?${params.toString()}`);
        } catch {
          // 忽略测试环境非同源 history 限制
        }
      }
      setExtraViewKey(nextView);
    });
    return () => unsub();
  }, [env, isTaskbarPopoverHost]);

  const isExtraViewWindow = extraViewKey !== null;

  // 全局订阅后端 trace.updated 事件（覆盖 WebDAV/本地备份恢复与跨窗口偏好同步）
  useEffect(() => {
    registerUpdaterSnoozeStorage({
      read: () => env.traceManager.get(OperationTraceKeys.updaterSnoozedVersions),
      write: (raw) => env.traceManager.set(OperationTraceKeys.updaterSnoozedVersions, raw),
    });
    const unsub = env.backend.subscribe("trace.updated", (payload) => {
      const ev = payload as { updates?: Record<string, string>; replace?: boolean } | null;
      const updates = ev?.updates;
      if (updates && typeof updates === "object") {
        env.traceManager.applyRemoteUpdates?.(updates, { replace: Boolean(ev?.replace) });
      }
    });
    return () => {
      unsub();
      registerUpdaterSnoozeStorage(null);
    };
  }, [env]);

  // 仅在窗口真正销毁卸载时关闭事件总线与缓存，严禁在任务栏三浮窗切页时误关 BackendClient
  useEffect(() => {
    return () => {
      env.queryClient.clear();
      env.traceManager.dispose?.();
      env.backend.close();
    };
  }, [env]);

  useEffect(() => {
    if (!isExtraViewWindow) return;
    void env.traceManager.hydrateFromBackend().catch(() => {});
  }, [env, isExtraViewWindow]);

  const initialAppearance = useMemo(() => {
    const mode = env.traceManager.get(OperationTraceKeys.settingsThemeMode);
    const accent = env.traceManager.get(OperationTraceKeys.settingsAccentColor);
    const fontSizeRaw = Number(env.traceManager.get(OperationTraceKeys.settingsFontSize));
    const uiScaleRaw = Number(env.traceManager.get(OperationTraceKeys.settingsUIScale));
    return {
      themeMode: (mode === "light" || mode === "dark" ? mode : "system") as "system" | "light" | "dark",
      accentColor: accent.startsWith("#") ? accent : "#2563EB",
      fontSize: (fontSizeRaw === 16 || fontSizeRaw === 18 ? fontSizeRaw : 14) as 14 | 16 | 18,
      uiScale: Number.isFinite(uiScaleRaw) && uiScaleRaw >= 85 && uiScaleRaw <= 130 ? uiScaleRaw : 100,
    };
  }, [env]);

  return (
    <MoteHaloI18nProvider>
      <AppEnvironmentProvider value={env}>
      <MoteHaloThemeProvider
        initialThemeMode={initialAppearance.themeMode}
        initialAccentColor={initialAppearance.accentColor}
        initialFontSize={initialAppearance.fontSize}
        initialUIScale={initialAppearance.uiScale}
      >
        <ThemeSynchronizer>
          <MoteHaloOverlayProvider>
            <LocalizedErrorBoundary>
              {isExtraViewWindow ? (
                isTaskbarPopoverHost ? (
                  <div
                    className="h-screen w-screen overflow-hidden"
                    style={{ backgroundColor: "var(--motehalo-app-bg)" }}
                  >
                    <div key={extraViewKey} className="motehalo-popover-stage h-full w-full">
                      {extraViewRenderer ? extraViewRenderer() : null}
                    </div>
                  </div>
                ) : (
                  extraViewRenderer ? extraViewRenderer() : null
                )
              ) : (
                <Suspense fallback={<BootShellSkeleton />}>
                  <LazyMainShellRoot />
                </Suspense>
              )}
            </LocalizedErrorBoundary>
          </MoteHaloOverlayProvider>
        </ThemeSynchronizer>
      </MoteHaloThemeProvider>
    </AppEnvironmentProvider>
    </MoteHaloI18nProvider>
  );
};
