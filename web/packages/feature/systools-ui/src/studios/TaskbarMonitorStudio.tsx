import "../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Gauge } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloCard, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  DEFAULT_TASKBAR_CONFIG,
  type NetworkAdapterInfo,
  type SystemMetricsSample,
  type TaskbarAIQuotaSnapshot,
  type TaskbarAiQuotaMode,
  type TaskbarMonitorConfig,
  type TaskbarMonitorState,
  type TaskbarMonitorSurface,
} from "../types";
import { TaskbarBehaviorCard, TaskbarMetricsGrid, TaskbarModulesConfigCard } from "./TaskbarMonitorParts";
import { TaskbarPreviewStage, type PreviewBackdropTone } from "./TaskbarPreviewStage";

const EMPTY_SAMPLE: SystemMetricsSample = {
  uploadBps: 0,
  downloadBps: 0,
  cpuPercent: 0,
  memPercent: 0,
  memUsedMb: 0,
  memTotalMb: 0,
  // @i18n-ignore: placeholder overridden on first backend sample
  adapterName: "自动聚合",
  timestampMs: 0,
};

const EMPTY_QUOTA: TaskbarAIQuotaSnapshot = { platforms: [], updatedAt: 0 };
const DEFAULT_AI_PLATFORM_FALLBACK: readonly { readonly id: string; readonly label: string }[] = [];

export const TaskbarMonitorStudio: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const [state, setState] = useState<TaskbarMonitorState>({
    config: DEFAULT_TASKBAR_CONFIG,
    visible: false,
    supported: true,
    systemLightTheme: true,
    hiddenByFullscreen: false,
  });
  const [latest, setLatest] = useState<SystemMetricsSample>(EMPTY_SAMPLE);
  const [history, setHistory] = useState<SystemMetricsSample[]>([]);
  const [adapters, setAdapters] = useState<NetworkAdapterInfo[]>([]);
  const [aiQuota, setAiQuota] = useState<TaskbarAIQuotaSnapshot>(EMPTY_QUOTA);
  const [backdrop, setBackdrop] = useState<PreviewBackdropTone>("cool");
  const [saving, setSaving] = useState(false);
  const configRef = useRef<TaskbarMonitorConfig>(DEFAULT_TASKBAR_CONFIG);
  const saveSeqRef = useRef(0);
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  configRef.current = state.config;

  useEffect(() => {
    let active = true;
    void env.backend
      .call("systools.taskbarStatus", {})
      .then((snap) => {
        if (!active) return;
        if (snap?.state) {
          setState(snap.state);
          setBackdrop(snap.state.systemLightTheme ? "cool" : "dark");
        }
        if (snap?.latest) setLatest(snap.latest);
        if (Array.isArray(snap?.history)) setHistory(snap.history);
        if (Array.isArray(snap?.adapters)) setAdapters(snap.adapters);
        if (snap?.aiQuota && Array.isArray(snap.aiQuota.platforms)) setAiQuota(snap.aiQuota);
      })
      .catch(() => {});

    const unsubMetrics = env.backend.subscribe("systools.metrics", (sample) => {
      if (!sample || typeof sample.timestampMs !== "number") return;
      setLatest(sample);
      setHistory((prev) => {
        const next = [...prev, sample];
        return next.length > 60 ? next.slice(next.length - 60) : next;
      });
    });
    const unsubState = env.backend.subscribe("systools.taskbarState", (st) => { if (st?.config) setState(st); });
    const unsubQuota = env.backend.subscribe("systools.taskbarQuota", (q) => { if (q && Array.isArray(q.platforms)) setAiQuota(q); });

    return () => {
      active = false;
      if (debounceTimerRef.current) { clearTimeout(debounceTimerRef.current); debounceTimerRef.current = null; }
      unsubMetrics();
      unsubState();
      unsubQuota();
    };
  }, [env]);

  const applyPatch = useCallback(
    async (patch: Partial<TaskbarMonitorConfig>, toastMsg?: string) => {
      if (debounceTimerRef.current) { clearTimeout(debounceTimerRef.current); debounceTimerRef.current = null; }
      const nextCfg: TaskbarMonitorConfig = { ...configRef.current, ...patch };
      configRef.current = nextCfg;
      const seq = ++saveSeqRef.current;
      setState((prev) => ({ ...prev, config: nextCfg }));
      setSaving(true);
      try {
        const res = await env.backend.call("systools.setTaskbarConfig", nextCfg);
        if (seq === saveSeqRef.current && res?.config) {
          configRef.current = res.config;
          setState(res);
        }
        if (toastMsg) showMoteHaloToast(toastMsg);
      } catch (err) {
        showMoteHaloToast(err instanceof Error ? err.message : t("systools:taskbar.saveFailed"), { id: "systools-taskbar-save-error", tone: "error" });
      } finally {
        if (seq === saveSeqRef.current) setSaving(false);
      }
    },
    [env],
  );

  const schedulePatch = useCallback(
    (patch: Partial<TaskbarMonitorConfig>) => {
      const nextCfg: TaskbarMonitorConfig = { ...configRef.current, ...patch };
      configRef.current = nextCfg;
      setState((prev) => ({ ...prev, config: nextCfg }));
      if (debounceTimerRef.current) clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = setTimeout(() => {
        debounceTimerRef.current = null;
        void applyPatch({});
      }, 120);
    },
    [applyPatch],
  );

  const cfg = state.config;
  const showNet = cfg.showNet ?? true;
  const showCpuRam = cfg.showCpuRam ?? cfg.style === "trio";
  const showAiQuota = cfg.showAiQuota ?? cfg.style === "trio";
  const surface: TaskbarMonitorSurface = cfg.surface ?? (cfg.style === "capsule" ? "glass" : "seamless");
  const aiQuotaMode: TaskbarAiQuotaMode = cfg.aiQuotaMode ?? "compact";
  const pinnedPlatforms = cfg.aiPlatforms ?? [];

  const toggleModule = (key: "showNet" | "showCpuRam" | "showAiQuota") => {
    const next = { showNet, showCpuRam, showAiQuota, [key]: !({ showNet, showCpuRam, showAiQuota }[key]) };
    if (!next.showNet && !next.showCpuRam && !next.showAiQuota) {
      showMoteHaloToast(t("systools:taskbar.minOneModule"));
      return;
    }
    void applyPatch(next);
  };

  const togglePinnedPlatform = (platformId: string) => {
    if (pinnedPlatforms.includes(platformId)) {
      void applyPatch({ aiPlatforms: pinnedPlatforms.filter((p) => p !== platformId) });
      return;
    }
    if (pinnedPlatforms.length >= 2) {
      showMoteHaloToast(t("systools:taskbar.maxTwoPlatforms"));
      return;
    }
    void applyPatch({ aiPlatforms: [...pinnedPlatforms, platformId] });
  };

  const availablePlatformSet = useMemo(() => new Set(aiQuota.platforms.map((p) => p.platform)), [aiQuota.platforms]);
  const platformOptions = useMemo(() => {
    const map = new Map<string, string>();
    for (const item of aiQuota.catalog ?? []) map.set(item.platform, item.displayName || item.shortName || item.platform);
    for (const item of aiQuota.platforms ?? []) if (!map.has(item.platform)) map.set(item.platform, item.shortName || item.platform);
    for (const id of pinnedPlatforms) if (!map.has(id)) map.set(id, id);
    return map.size === 0 ? DEFAULT_AI_PLATFORM_FALLBACK : Array.from(map.entries()).map(([id, label]) => ({ id, label }));
  }, [aiQuota.catalog, aiQuota.platforms, pinnedPlatforms]);

  const statusBadge = !cfg.enabled ? (
    <MoteHaloBadge tone="neutral">{t("systools:taskbar.statusDisabled")}</MoteHaloBadge>
  ) : state.hiddenByFullscreen ? (
    <MoteHaloBadge tone="warning">{t("systools:taskbar.statusFullscreen")}</MoteHaloBadge>
  ) : state.visible ? (
    <MoteHaloBadge tone="success">{t(state.ownerBound ? "systools:taskbar.statusOwnerBound" : "systools:taskbar.statusLightweight")}</MoteHaloBadge>
  ) : (
    <MoteHaloBadge tone="warning">{t("systools:taskbar.statusWaiting")}</MoteHaloBadge>
  );

  return (
    <div className="flex h-full min-h-0 flex-col gap-3.5 overflow-y-auto p-4">
      <MoteHaloCard className="flex shrink-0 flex-wrap items-center justify-between gap-3 px-4 py-3">
        <div className="flex items-center gap-3">
          <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px]" style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}>
            <Gauge size={18} />
          </div>
          <div className="flex flex-col gap-0.5">
            <div className="flex items-center gap-2">
              <span className="text-[13.5px] font-semibold">{t("systools:taskbar.title")}</span>
              {statusBadge}
            </div>
            <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("systools:taskbar.subtitle")}
            </span>
          </div>
        </div>
        <div className="flex items-center gap-2.5">
          <span className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t(cfg.enabled ? "systools:taskbar.enabledLabel" : "systools:taskbar.enablePrompt")}
          </span>
          <MoteHaloSwitch
            checked={cfg.enabled}
            disabled={saving}
            ariaLabel={t("systools:taskbar.enableAria")}
            onChange={(checked) =>
              void applyPatch(
                { enabled: checked },
                t(checked ? "systools:taskbar.toastEnabled" : "systools:taskbar.toastHidden"),
              )
            }
          />
        </div>
      </MoteHaloCard>

      <TaskbarPreviewStage config={cfg} sample={latest} aiQuota={aiQuota} backdrop={backdrop} onChangeBackdrop={setBackdrop} />
      <TaskbarMetricsGrid latest={latest} history={history} unit={cfg.unit} />

      <div className="grid shrink-0 grid-cols-1 gap-3.5 lg:grid-cols-12">
        <TaskbarModulesConfigCard
          cfg={cfg}
          showNet={showNet}
          showCpuRam={showCpuRam}
          showAiQuota={showAiQuota}
          surface={surface}
          aiQuotaMode={aiQuotaMode}
          pinnedPlatforms={pinnedPlatforms}
          availablePlatformSet={availablePlatformSet}
          platformOptions={platformOptions}
          onApplyPatch={(p) => void applyPatch(p)}
          onSchedulePatch={schedulePatch}
          onToggleModule={toggleModule}
          onTogglePinnedPlatform={togglePinnedPlatform}
        />
        <TaskbarBehaviorCard cfg={cfg} adapters={adapters} onApplyPatch={(p) => void applyPatch(p)} />
      </div>
    </div>
  );
};
