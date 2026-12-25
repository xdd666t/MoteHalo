import "../locales/zh-CN";
import React from "react";
import {
  Activity,
  ArrowDown,
  ArrowUp,
  Check,
  Cpu,
  Gauge,
  HardDrive,
  Layers,
  Lock,
  MonitorOff,
  MousePointerClick,
  RotateCcw,
  Sparkles,
  Wifi,
} from "lucide-react";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloFilterPills,
  MoteHaloSelect,
  MoteHaloSwitch,
} from "@motehalo/core-design-system";
import { formatMemGb, formatSpeed } from "../formatters";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type {
  NetworkAdapterInfo,
  SystemMetricsSample,
  TaskbarAiQuotaMode,
  TaskbarMonitorConfig,
  TaskbarMonitorDock,
  TaskbarMonitorStyle,
  TaskbarMonitorSurface,
  TaskbarMonitorTheme,
  TaskbarSpeedUnit,
} from "../types";
import { ThroughputSparkline } from "./TaskbarPreviewStage";

const QUICK_PRESETS: readonly {
  readonly id: TaskbarMonitorStyle;
  readonly titleKey: string;
  readonly patch: Partial<TaskbarMonitorConfig>;
}[] = [
  { id: "trio", titleKey: "systools:taskbar.presetTrio", patch: { style: "trio", surface: "seamless", showNet: true, showCpuRam: true, showAiQuota: true } },
  { id: "capsule", titleKey: "systools:taskbar.presetCapsule", patch: { style: "capsule", surface: "glass", showNet: true, showCpuRam: false, showAiQuota: false } },
  { id: "minimal", titleKey: "systools:taskbar.presetMinimal", patch: { style: "minimal", surface: "seamless", showNet: true, showCpuRam: false, showAiQuota: false } },
];

export const TaskbarMetricsGrid: React.FC<{
  readonly latest: SystemMetricsSample;
  readonly history: readonly SystemMetricsSample[];
  readonly unit: TaskbarSpeedUnit;
}> = ({ latest, history, unit }) => {
  useAppLocale();
  const cpuPct = Math.round(latest.cpuPercent || 0);
  const memPct = Math.round(latest.memPercent || 0);
  return (
    <div className="grid min-w-0 shrink-0 grid-cols-1 gap-3.5 lg:grid-cols-12">
      <MoteHaloCard className="flex min-w-0 flex-col gap-2.5 p-4 lg:col-span-7">
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
          <div className="flex shrink-0 items-center gap-2 text-xs font-semibold whitespace-nowrap">
            <Activity size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
            <span>{t("systools:taskbar.throughputTitle")}</span>
          </div>
          <div className="flex min-w-0 items-center gap-2.5 text-[11px]">
            <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap font-medium" style={{ color: "var(--motehalo-success-text)" }}><ArrowDown size={11} className="shrink-0" /> {t("systools:taskbar.download")}</span>
            <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap font-medium" style={{ color: "var(--motehalo-purple-text)" }}><ArrowUp size={11} className="shrink-0" /> {t("systools:taskbar.upload")}</span>
            <span className="min-w-0" title={latest.adapterName || t("systools:taskbar.autoAggregate")}>
              <MoteHaloBadge tone="neutral" className="block max-w-[180px] truncate">{latest.adapterName || t("systools:taskbar.autoAggregate")}</MoteHaloBadge>
            </span>
          </div>
        </div>
        <ThroughputSparkline history={[...history]} />
      </MoteHaloCard>

      <div className="grid min-w-0 grid-cols-2 gap-2.5 lg:col-span-5">
        <MoteHaloCard className="flex min-w-0 flex-col justify-between p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span className="truncate">{t("systools:taskbar.realtimeDown")}</span><ArrowDown size={13} className="shrink-0" style={{ color: "var(--motehalo-success-text)" }} />
          </div>
          <span className="truncate font-mono text-[16px] font-bold tabular-nums">{formatSpeed(latest.downloadBps, unit)}</span>
        </MoteHaloCard>
        <MoteHaloCard className="flex min-w-0 flex-col justify-between p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span className="truncate">{t("systools:taskbar.realtimeUp")}</span><ArrowUp size={13} className="shrink-0" style={{ color: "var(--motehalo-purple-text)" }} />
          </div>
          <span className="truncate font-mono text-[16px] font-bold tabular-nums">{formatSpeed(latest.uploadBps, unit)}</span>
        </MoteHaloCard>
        <MoteHaloCard className="flex min-w-0 flex-col justify-between gap-1.5 p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span className="truncate">{t("systools:taskbar.cpuTitle")}</span><Cpu size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
          </div>
          <span className="font-mono text-[15px] font-bold tabular-nums">{cpuPct}%</span>
        </MoteHaloCard>
        <MoteHaloCard className="flex min-w-0 flex-col justify-between gap-1.5 p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            <span className="truncate">{t("systools:taskbar.ramTitle")}</span><HardDrive size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
          </div>
          <div className="flex min-w-0 items-baseline justify-between gap-1">
            <span className="shrink-0 font-mono text-[15px] font-bold tabular-nums">{memPct}%</span>
            <span className="min-w-0 truncate font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {formatMemGb(latest.memUsedMb)} / {formatMemGb(latest.memTotalMb)}
            </span>
          </div>
        </MoteHaloCard>
      </div>
    </div>
  );
};

export const TaskbarModulesConfigCard: React.FC<{
  readonly cfg: TaskbarMonitorConfig;
  readonly showNet: boolean;
  readonly showCpuRam: boolean;
  readonly showAiQuota: boolean;
  readonly surface: TaskbarMonitorSurface;
  readonly aiQuotaMode: TaskbarAiQuotaMode;
  readonly pinnedPlatforms: readonly string[];
  readonly availablePlatformSet: ReadonlySet<string>;
  readonly platformOptions: readonly { readonly id: string; readonly label: string }[];
  readonly onApplyPatch: (patch: Partial<TaskbarMonitorConfig>) => void;
  readonly onSchedulePatch: (patch: Partial<TaskbarMonitorConfig>) => void;
  readonly onToggleModule: (key: "showNet" | "showCpuRam" | "showAiQuota") => void;
  readonly onTogglePinnedPlatform: (pid: string) => void;
}> = ({
  cfg,
  showNet,
  showCpuRam,
  showAiQuota,
  surface,
  aiQuotaMode,
  pinnedPlatforms,
  availablePlatformSet,
  platformOptions,
  onApplyPatch,
  onSchedulePatch,
  onToggleModule,
  onTogglePinnedPlatform,
}) => {
  useAppLocale();
  return (
  <MoteHaloCard className="flex min-w-0 flex-col gap-3.5 p-4 lg:col-span-7">
    <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
      <div className="flex shrink-0 items-center gap-2 text-xs font-semibold whitespace-nowrap">
        <Layers size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
        <span>{t("systools:taskbar.modulesTitle")}</span>
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        {QUICK_PRESETS.map((preset) => (
          <button
            key={preset.id}
            type="button"
            data-testid={`taskbar-style-${preset.id}`}
            onClick={() => onApplyPatch(preset.patch)}
            className="shrink-0 whitespace-nowrap rounded-[6px] px-2 py-0.5 text-[10.5px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-accent-soft)]"
            style={{
              backgroundColor: cfg.style === preset.id ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: cfg.style === preset.id ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            }}
          >
            {t(preset.titleKey)}
          </button>
        ))}
      </div>
    </div>

    <div className="grid min-w-0 grid-cols-1 gap-2 sm:grid-cols-3">
      {([
        { key: "showNet", title: t("systools:taskbar.modNetTitle"), desc: t("systools:taskbar.modNetDesc"), active: showNet },
        { key: "showCpuRam", title: t("systools:taskbar.modCpuRamTitle"), desc: t("systools:taskbar.modCpuRamDesc"), active: showCpuRam },
        { key: "showAiQuota", title: t("systools:taskbar.modAiTitle"), desc: t("systools:taskbar.modAiDesc"), active: showAiQuota },
      ] as const).map((mod) => (
        <button
          key={mod.key}
          type="button"
          data-testid={`taskbar-module-${mod.key}`}
          onClick={() => onToggleModule(mod.key)}
          className="motehalo-focus-ring flex min-w-0 flex-col items-start gap-1 rounded-[10px] p-3 text-left cursor-pointer transition-all"
          style={{
            backgroundColor: mod.active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
            border: mod.active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex w-full items-center justify-between">
            <span className="text-xs font-semibold" style={{ color: mod.active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)" }}>{mod.title}</span>
            <span className="inline-flex h-4 w-4 items-center justify-center rounded-full" style={{ backgroundColor: mod.active ? "var(--motehalo-accent)" : "transparent", border: mod.active ? "none" : "1px solid var(--motehalo-border)", color: "var(--motehalo-on-accent)" }}>
              {mod.active && <Check size={10} strokeWidth={3} />}
            </span>
          </div>
          <span className="text-[10.5px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>{mod.desc}</span>
        </button>
      ))}
    </div>

    {showAiQuota && (
      <div className="flex flex-col gap-2.5 rounded-[10px] p-3" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="flex items-center gap-1.5 text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            <Sparkles size={12} style={{ color: "var(--motehalo-accent-text)" }} />
            {t("systools:taskbar.aiPlatformsLabel")}
          </span>
          <MoteHaloFilterPills<TaskbarAiQuotaMode>
            value={aiQuotaMode}
            onChange={(mode) => onApplyPatch({ aiQuotaMode: mode })}
            items={[{ id: "compact", label: t("systools:taskbar.aiModeCompact") }, { id: "ring", label: t("systools:taskbar.aiModeRing") }]}
          />
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => onApplyPatch({ aiPlatforms: [] })}
            className="rounded-[7px] px-2.5 py-1 text-[11px] font-medium cursor-pointer transition-colors"
            style={{
              backgroundColor: pinnedPlatforms.length === 0 ? "var(--motehalo-accent)" : "var(--motehalo-surface)",
              color: pinnedPlatforms.length === 0 ? "var(--motehalo-on-accent)" : "var(--motehalo-text-secondary)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {t("systools:taskbar.aiAutoRotate")}
          </button>
          {platformOptions.map((p) => {
            const selected = pinnedPlatforms.includes(p.id);
            const hasAcc = availablePlatformSet.has(p.id);
            return (
              <button
                key={p.id}
                type="button"
                data-testid={`taskbar-ai-platform-${p.id}`}
                onClick={() => onTogglePinnedPlatform(p.id)}
                className="inline-flex items-center gap-1 rounded-[7px] px-2.5 py-1 text-[11px] font-medium cursor-pointer transition-colors"
                style={{
                  backgroundColor: selected ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                  color: selected ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: selected ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                  opacity: hasAcc || selected ? 1 : 0.6,
                }}
              >
                <span>{p.label}</span>
                {hasAcc && <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />}
              </button>
            );
          })}
        </div>
      </div>
    )}

    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <span className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:taskbar.surfaceLabel")}</span>
      <MoteHaloFilterPills<TaskbarMonitorSurface> value={surface} onChange={(s) => onApplyPatch({ surface: s })} items={[{ id: "seamless", label: t("systools:taskbar.surfaceSeamless") }, { id: "glass", label: t("systools:taskbar.surfaceGlass") }]} />
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <span className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:taskbar.dockLabel")}</span>
      <MoteHaloFilterPills<TaskbarMonitorDock>
        value={cfg.dock}
        onChange={(dock) => onApplyPatch({ dock })}
        items={[{ id: "left", label: t("systools:taskbar.dockLeft") }, { id: "tray-left", label: t("systools:taskbar.dockTrayLeft") }, { id: "floating", label: t("systools:taskbar.dockFloating") }]}
      />
    </div>

    {cfg.dock !== "floating" && (
      <div className="flex items-center gap-3">
        <span className="w-20 shrink-0 text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:taskbar.offsetXLabel")}</span>
        <input type="range" min={0} max={480} step={2} value={cfg.offsetX} onChange={(e) => onSchedulePatch({ offsetX: Number(e.target.value) })} className="flex-1 cursor-pointer accent-[var(--motehalo-accent)]" />
        <span className="w-12 text-right font-mono text-xs tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>{cfg.offsetX}px</span>
        <MoteHaloButton size="sm" variant="ghost" icon={<RotateCcw size={11} />} onClick={() => onApplyPatch({ offsetX: 10 })}>{t("systools:taskbar.reset")}</MoteHaloButton>
      </div>
    )}

    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <span className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:taskbar.themeLabel")}</span>
      <MoteHaloFilterPills<TaskbarMonitorTheme>
        value={cfg.theme}
        onChange={(theme) => onApplyPatch({ theme })}
        items={[{ id: "auto", label: t("systools:taskbar.themeAuto") }, { id: "light", label: t("systools:taskbar.themeLight") }, { id: "dark", label: t("systools:taskbar.themeDark") }]}
      />
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <span className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:taskbar.unitLabel")}</span>
      <MoteHaloFilterPills<TaskbarSpeedUnit> value={cfg.unit} onChange={(unit) => onApplyPatch({ unit })} items={[{ id: "bytes", label: "KB/s · MB/s" }, { id: "bits", label: "Kbps · Mbps" }]} />
    </div>
  </MoteHaloCard>
  );
};

export const TaskbarBehaviorCard: React.FC<{
  readonly cfg: TaskbarMonitorConfig;
  readonly adapters: readonly NetworkAdapterInfo[];
  readonly onApplyPatch: (patch: Partial<TaskbarMonitorConfig>) => void;
}> = ({ cfg, adapters, onApplyPatch }) => {
  useAppLocale();
  return (
  <MoteHaloCard className="flex min-w-0 flex-col gap-3 p-4 lg:col-span-5">
    <div className="flex items-center gap-2 text-xs font-semibold">
      <Wifi size={13} style={{ color: "var(--motehalo-accent-text)" }} />
      <span>{t("systools:taskbar.behaviorTitle")}</span>
    </div>

    <div className="flex min-w-0 flex-col gap-1.5">
      <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{t("systools:taskbar.nicLabel")}</span>
      <MoteHaloSelect value={cfg.adapterName} onChange={(e) => onApplyPatch({ adapterName: e.target.value })} className="w-full min-w-0">
        <option value="">{t("systools:taskbar.nicAuto")}</option>
        {adapters.map((a) => (
          <option key={a.name} value={a.name}>
            {`${a.name}${a.up ? "" : t("systools:taskbar.nicDown")}${a.speedMbps ? ` · ${a.speedMbps} Mbps` : ""}`}
          </option>
        ))}
      </MoteHaloSelect>
    </div>

    <div className="flex flex-col divide-y" style={{ borderColor: "var(--motehalo-border)" }}>
      {[
        { icon: <MonitorOff size={13} />, label: t("systools:taskbar.hideFullscreen"), sub: t("systools:taskbar.hideFullscreenSub"), checked: cfg.hideOnFullscreen, onChange: (v: boolean) => onApplyPatch({ hideOnFullscreen: v }) },
        { icon: <Lock size={13} />, label: t("systools:taskbar.lockPos"), sub: t("systools:taskbar.lockPosSub"), checked: cfg.locked, onChange: (v: boolean) => onApplyPatch({ locked: v }) },
        { icon: <MousePointerClick size={13} />, label: t("systools:taskbar.clickThrough"), sub: t("systools:taskbar.clickThroughSub"), checked: cfg.clickThrough, onChange: (v: boolean) => onApplyPatch({ clickThrough: v }) },
        { icon: <Gauge size={13} />, label: t("systools:taskbar.autoStart"), sub: t("systools:taskbar.autoStartSub"), checked: cfg.autoStart, onChange: (v: boolean) => onApplyPatch({ autoStart: v }) },
      ].map((row) => (
        <div key={row.label} className="flex items-center justify-between gap-3 py-2.5 first:pt-1 last:pb-0">
          <div className="flex min-w-0 items-center gap-2.5">
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>{row.icon}</span>
            <div className="flex min-w-0 flex-col">
              <span className="text-xs font-medium">{row.label}</span>
              <span className="truncate text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{row.sub}</span>
            </div>
          </div>
          <MoteHaloSwitch checked={row.checked} onChange={row.onChange} ariaLabel={row.label} />
        </div>
      ))}
    </div>

    <p className="rounded-[9px] px-3 py-2 text-[11px] leading-4" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}>
      {t("systools:taskbar.interactionTip")}
    </p>
  </MoteHaloCard>
  );
};
