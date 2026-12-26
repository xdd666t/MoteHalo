import React, { useCallback, useEffect, useState } from "react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { useScopedStore, useStore } from "@motehalo/core-foundation";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  DefaultGlobalAISettings,
  createAIStore,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  resolvePlatformPricingMode,
  type AIStoreApi,
  type GlobalAISettings,
} from "@motehalo/ai-sdk";
import { PlatformUsageView } from "./PlatformUsageView";

interface UsageTarget {
  readonly platform: string;
  readonly accountKey: string;
  readonly tab: string;
  readonly version: number;
}

function resolvePlatformId(raw: string | null | undefined): string {
  const clean = (raw ?? "").trim().toLowerCase();
  if (clean) return clean;
  return getAllAIPlatformPlugins()[0]?.id ?? "";
}

function parseTab(raw: string | null | undefined): string {
  const lower = (raw ?? "").trim().toLowerCase();
  if (lower === "pricing") return "quota";
  return lower;
}

function readInitialTargetFromURL(): UsageTarget {
  if (typeof window === "undefined") {
    return { platform: resolvePlatformId(""), accountKey: "", tab: "", version: 0 };
  }
  const params = new URLSearchParams(window.location.search);
  return {
    platform: resolvePlatformId(params.get("platform")),
    accountKey: (params.get("account") ?? "").trim(),
    tab: parseTab(params.get("tab")),
    version: 0,
  };
}

export interface PlatformUsageWindowSettingsSlotProps {
  readonly open: boolean;
  readonly platform: string;
  readonly settings: GlobalAISettings;
  readonly store: AIStoreApi;
  readonly onClose: () => void;
}

export interface PlatformUsageWindowAppProps {
  readonly renderSettingsDialog?: (props: PlatformUsageWindowSettingsSlotProps) => React.ReactNode;
}

export const PlatformUsageWindowApp: React.FC<PlatformUsageWindowAppProps> = ({
  renderSettingsDialog,
}) => {
  const locale = useAppLocale();
  const env = useAppEnvironment();
  const store = useScopedStore(() => createAIStore(env.backend, { deferEffects: true }));
  const overview = useStore(store, (s) => s.overview);
  const platforms = useStore(store, (s) => s.platforms);
  const [target, setTarget] = useState<UsageTarget>(readInitialTargetFromURL);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [localSettings, setLocalSettings] = useState<GlobalAISettings>(DefaultGlobalAISettings);

  // 独立弹窗首屏仅拉取轻量 ai.getGlobalSettings（避免全平台 ai.getOverview 阻塞首帧渲染）
  useEffect(() => {
    let alive = true;
    void env.backend
      .call("ai.getGlobalSettings", {})
      .then((res) => {
        if (alive && res && typeof res === "object") {
          setLocalSettings({ ...DefaultGlobalAISettings, ...res });
        }
      })
      .catch(() => {});
    return () => {
      alive = false;
      store.dispose?.();
    };
  }, [env, store]);

  // 仅当打开设置对话框或 URL 未提供平台且需兜底目录时，按需懒加载完整 overview
  useEffect(() => {
    if (!overview && (settingsOpen || !target.platform)) {
      void store.getState().loadOverview();
    }
  }, [overview, settingsOpen, store, target.platform]);

  const effectivePlatform = target.platform || overview?.catalog[0]?.id || "";
  const settings = overview?.globalSettings ?? platforms[effectivePlatform]?.globalSettings ?? localSettings;
  const savedPlatformCurrency =
    settings.platformStrategies?.[effectivePlatform]?.displayCurrency?.trim().toUpperCase() || "";
  const overviewDescriptor = overview?.catalog.find((c) => c.id === effectivePlatform);
  const resolvedDisplayCurrency = savedPlatformCurrency || overviewDescriptor?.defaultCurrency || undefined;

  const closeWindow = useCallback(() => {
    void env.backend
      .call("ai.closeUsageWindow", {})
      .catch(() => {})
      .finally(() => {
        if (typeof window !== "undefined" && window.opener && typeof window.close === "function") {
          window.close();
        }
      });
  }, [env]);

  useEffect(() => {
    const label = getAIPlatformPlugin(effectivePlatform)?.displayName ?? effectivePlatform;
    if (label) {
      document.title = t("aiUsage:view.windowTitle", { name: label });
    }
  }, [effectivePlatform, locale]);

  useEffect(() => {
    const unsub = env.backend.subscribe("ai.usageWindowTarget", (payload) => {
      if (!payload || typeof payload !== "object") return;
      setTarget((prev) => ({
        platform: resolvePlatformId(payload.platform),
        accountKey: (payload.accountKey ?? "").trim(),
        tab: parseTab(payload.tab),
        version: prev.version + 1,
      }));
    });
    return () => unsub();
  }, [env]);

  useEffect(() => {
    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key !== "Escape" || ev.defaultPrevented) return;
      if (settingsOpen || document.querySelector('[role="dialog"]')) return;
      closeWindow();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [closeWindow, settingsOpen]);

  return (
    <div data-testid="platform-usage-window" className="h-screen w-screen overflow-hidden">
      {effectivePlatform ? (
        <PlatformUsageView
          platform={effectivePlatform}
          env={env}
          initialAccountKey={target.accountKey}
          initialTab={target.tab}
          targetVersion={target.version}
          displayCurrency={resolvedDisplayCurrency}
          pricingMode={resolvePlatformPricingMode(settings, effectivePlatform)}
          privacyMode={settings.privacyMode}
          standaloneWindow
          onClose={closeWindow}
          onMinimize={() => void env.backend.call("ai.minimizeUsageWindow", {}).catch(() => {})}
          onMaximize={() => void env.backend.call("ai.maximizeUsageWindow", {}).catch(() => {})}
          onUpdateDisplayPrefs={async (patch) => {
            if (!effectivePlatform) return;
            if (patch.pricingMode || patch.displayCurrency) {
              const saved = await store.getState().updatePlatformQuotaStrategy(effectivePlatform, {
                ...(patch.pricingMode ? { pricingMode: patch.pricingMode } : {}),
                ...(patch.displayCurrency ? { displayCurrency: patch.displayCurrency } : {}),
              });
              setLocalSettings(saved);
            }
          }}
          onOpenSettings={renderSettingsDialog ? () => setSettingsOpen(true) : undefined}
        />
      ) : (
        <div className="flex h-full items-center justify-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiUsage:view.loadingCatalog")}
        </div>
      )}

      {renderSettingsDialog?.({
        open: settingsOpen,
        platform: effectivePlatform,
        settings,
        store,
        onClose: () => setSettingsOpen(false),
      })}
    </div>
  );
};
