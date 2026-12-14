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
  MoteBadge,
  MoteButton,
  MoteCard,
  MoteFilterPills,
  MoteSelect,
  MoteSwitch,
} from "@mote/core-design-system";
import { formatMemGb, formatSpeed } from "../formatters";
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
  readonly title: string;
  readonly patch: Partial<TaskbarMonitorConfig>;
}[] = [
  { id: "trio", title: "全能融合", patch: { style: "trio", surface: "seamless", showNet: true, showCpuRam: true, showAiQuota: true } },
  { id: "capsule", title: "通透玻璃网速", patch: { style: "capsule", surface: "glass", showNet: true, showCpuRam: false, showAiQuota: false } },
  { id: "minimal", title: "极简纯网速", patch: { style: "minimal", surface: "seamless", showNet: true, showCpuRam: false, showAiQuota: false } },
];

export const TaskbarMetricsGrid: React.FC<{
  readonly latest: SystemMetricsSample;
  readonly history: readonly SystemMetricsSample[];
  readonly unit: TaskbarSpeedUnit;
}> = ({ latest, history, unit }) => {
  const cpuPct = Math.round(latest.cpuPercent || 0);
  const memPct = Math.round(latest.memPercent || 0);
  return (
    <div className="grid shrink-0 grid-cols-1 gap-3.5 lg:grid-cols-12">
      <MoteCard className="flex flex-col gap-2.5 p-4 lg:col-span-7">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2 text-xs font-semibold">
            <Activity size={13} style={{ color: "var(--mote-accent)" }} />
            <span>近 60 秒实时吞吐曲线</span>
          </div>
          <div className="flex items-center gap-3 text-[11px]">
            <span className="inline-flex items-center gap-1" style={{ color: "#10B981" }}><ArrowDown size={11} /> 下载</span>
            <span className="inline-flex items-center gap-1" style={{ color: "#6366F1" }}><ArrowUp size={11} /> 上传</span>
            <MoteBadge tone="neutral">{latest.adapterName || "自动聚合"}</MoteBadge>
          </div>
        </div>
        <ThroughputSparkline history={[...history]} />
      </MoteCard>

      <div className="grid grid-cols-2 gap-2.5 lg:col-span-5">
        <MoteCard className="flex flex-col justify-between p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
            <span>实时下载</span><ArrowDown size={13} style={{ color: "#10B981" }} />
          </div>
          <span className="font-mono text-[16px] font-bold tabular-nums">{formatSpeed(latest.downloadBps, unit)}</span>
        </MoteCard>
        <MoteCard className="flex flex-col justify-between p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
            <span>实时上传</span><ArrowUp size={13} style={{ color: "#6366F1" }} />
          </div>
          <span className="font-mono text-[16px] font-bold tabular-nums">{formatSpeed(latest.uploadBps, unit)}</span>
        </MoteCard>
        <MoteCard className="flex flex-col justify-between gap-1.5 p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
            <span>处理器 CPU</span><Cpu size={13} style={{ color: "var(--mote-accent)" }} />
          </div>
          <span className="font-mono text-[15px] font-bold tabular-nums">{cpuPct}%</span>
        </MoteCard>
        <MoteCard className="flex flex-col justify-between gap-1.5 p-3.5">
          <div className="flex items-center justify-between text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
            <span>物理内存</span><HardDrive size={13} style={{ color: "var(--mote-accent)" }} />
          </div>
          <div className="flex items-baseline justify-between gap-1">
            <span className="font-mono text-[15px] font-bold tabular-nums">{memPct}%</span>
            <span className="truncate font-mono text-[10px] tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
              {formatMemGb(latest.memUsedMb)} / {formatMemGb(latest.memTotalMb)}
            </span>
          </div>
        </MoteCard>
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
}) => (
  <MoteCard className="flex flex-col gap-3.5 p-4 lg:col-span-7">
    <div className="flex items-center justify-between gap-2">
      <div className="flex items-center gap-2 text-xs font-semibold">
        <Layers size={13} style={{ color: "var(--mote-accent)" }} />
        <span>自定义显示模块与 AI 额度</span>
      </div>
      <div className="flex items-center gap-1.5">
        {QUICK_PRESETS.map((preset) => (
          <button
            key={preset.id}
            type="button"
            data-testid={`taskbar-style-${preset.id}`}
            onClick={() => onApplyPatch(preset.patch)}
            className="rounded-[6px] px-2 py-0.5 text-[10.5px] font-medium cursor-pointer transition-colors hover:bg-[var(--mote-accent-soft)]"
            style={{
              backgroundColor: cfg.style === preset.id ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
              color: cfg.style === preset.id ? "var(--mote-accent)" : "var(--mote-text-secondary)",
            }}
          >
            {preset.title}
          </button>
        ))}
      </div>
    </div>

    <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
      {([
        { key: "showNet", title: "实时网速", desc: "双行纤细矢量箭头与分列速率", active: showNet },
        { key: "showCpuRam", title: "CPU & 内存", desc: "去进度条极简双行，省 ~50px 空间", active: showCpuRam },
        { key: "showAiQuota", title: "AI 额度仪表", desc: "矢量微圆环，单击直接切号", active: showAiQuota },
      ] as const).map((mod) => (
        <button
          key={mod.key}
          type="button"
          data-testid={`taskbar-module-${mod.key}`}
          onClick={() => onToggleModule(mod.key)}
          className="mote-focus-ring flex flex-col items-start gap-1 rounded-[10px] p-3 text-left cursor-pointer transition-all"
          style={{
            backgroundColor: mod.active ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
            border: mod.active ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
          }}
        >
          <div className="flex w-full items-center justify-between">
            <span className="text-xs font-semibold" style={{ color: mod.active ? "var(--mote-accent)" : "var(--mote-text-primary)" }}>{mod.title}</span>
            <span className="inline-flex h-4 w-4 items-center justify-center rounded-full" style={{ backgroundColor: mod.active ? "var(--mote-accent)" : "transparent", border: mod.active ? "none" : "1px solid var(--mote-border)", color: "var(--mote-on-accent)" }}>
              {mod.active && <Check size={10} strokeWidth={3} />}
            </span>
          </div>
          <span className="text-[10.5px] leading-4" style={{ color: "var(--mote-text-tertiary)" }}>{mod.desc}</span>
        </button>
      ))}
    </div>

    {showAiQuota && (
      <div className="flex flex-col gap-2.5 rounded-[10px] p-3" style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="flex items-center gap-1.5 text-xs font-medium" style={{ color: "var(--mote-text-secondary)" }}>
            <Sparkles size={12} style={{ color: "var(--mote-accent)" }} />
            展示 AI 平台（最多固定 2 个，留空自动轮换）
          </span>
          <MoteFilterPills<TaskbarAiQuotaMode>
            value={aiQuotaMode}
            onChange={(mode) => onApplyPatch({ aiQuotaMode: mode })}
            items={[{ id: "compact", label: "超紧凑微点" }, { id: "ring", label: "微圆环仪表" }]}
          />
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => onApplyPatch({ aiPlatforms: [] })}
            className="rounded-[7px] px-2.5 py-1 text-[11px] font-medium cursor-pointer transition-colors"
            style={{
              backgroundColor: pinnedPlatforms.length === 0 ? "var(--mote-accent)" : "var(--mote-surface)",
              color: pinnedPlatforms.length === 0 ? "var(--mote-on-accent)" : "var(--mote-text-secondary)",
              border: "1px solid var(--mote-border)",
            }}
          >
            自动活跃（滚轮切换）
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
                  backgroundColor: selected ? "var(--mote-accent-soft)" : "var(--mote-surface)",
                  color: selected ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                  border: selected ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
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
      <span className="text-xs font-medium" style={{ color: "var(--mote-text-secondary)" }}>外观材质</span>
      <MoteFilterPills<TaskbarMonitorSurface> value={surface} onChange={(s) => onApplyPatch({ surface: s })} items={[{ id: "seamless", label: "原生无缝融合" }, { id: "glass", label: "通透微玻璃" }]} />
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <span className="text-xs font-medium" style={{ color: "var(--mote-text-secondary)" }}>停靠位置</span>
      <MoteFilterPills<TaskbarMonitorDock>
        value={cfg.dock}
        onChange={(dock) => onApplyPatch({ dock })}
        items={[{ id: "left", label: "任务栏左下角" }, { id: "tray-left", label: "托盘区左侧" }, { id: "floating", label: "桌面自由悬浮" }]}
      />
    </div>

    {cfg.dock !== "floating" && (
      <div className="flex items-center gap-3">
        <span className="w-20 shrink-0 text-xs font-medium" style={{ color: "var(--mote-text-secondary)" }}>水平偏移</span>
        <input type="range" min={0} max={480} step={2} value={cfg.offsetX} onChange={(e) => onSchedulePatch({ offsetX: Number(e.target.value) })} className="flex-1 cursor-pointer accent-[var(--mote-accent)]" />
        <span className="w-12 text-right font-mono text-xs tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>{cfg.offsetX}px</span>
        <MoteButton size="sm" variant="ghost" icon={<RotateCcw size={11} />} onClick={() => onApplyPatch({ offsetX: 10 })}>重置</MoteButton>
      </div>
    )}

    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <span className="text-xs font-medium" style={{ color: "var(--mote-text-secondary)" }}>浅深主题适配</span>
      <MoteFilterPills<TaskbarMonitorTheme>
        value={cfg.theme}
        onChange={(theme) => onApplyPatch({ theme })}
        items={[{ id: "auto", label: "跟随系统任务栏" }, { id: "light", label: "浅色墨" }, { id: "dark", label: "深色墨" }]}
      />
    </div>

    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <span className="text-xs font-medium" style={{ color: "var(--mote-text-secondary)" }}>速率单位</span>
      <MoteFilterPills<TaskbarSpeedUnit> value={cfg.unit} onChange={(unit) => onApplyPatch({ unit })} items={[{ id: "bytes", label: "KB/s · MB/s" }, { id: "bits", label: "Kbps · Mbps" }]} />
    </div>
  </MoteCard>
);

export const TaskbarBehaviorCard: React.FC<{
  readonly cfg: TaskbarMonitorConfig;
  readonly adapters: readonly NetworkAdapterInfo[];
  readonly onApplyPatch: (patch: Partial<TaskbarMonitorConfig>) => void;
}> = ({ cfg, adapters, onApplyPatch }) => (
  <MoteCard className="flex flex-col gap-3 p-4 lg:col-span-5">
    <div className="flex items-center gap-2 text-xs font-semibold">
      <Wifi size={13} style={{ color: "var(--mote-accent)" }} />
      <span>监听网卡与交互策略</span>
    </div>

    <div className="flex flex-col gap-1.5">
      <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>网络接口</span>
      <MoteSelect value={cfg.adapterName} onChange={(e) => onApplyPatch({ adapterName: e.target.value })}>
        <option value="">自动聚合活跃物理网卡（推荐）</option>
        {adapters.map((a) => (
          <option key={a.name} value={a.name}>
            {`${a.name}${a.up ? "" : " (未连接)"}${a.speedMbps ? ` · ${a.speedMbps} Mbps` : ""}`}
          </option>
        ))}
      </MoteSelect>
    </div>

    <div className="flex flex-col divide-y" style={{ borderColor: "var(--mote-border)" }}>
      {[
        { icon: <MonitorOff size={13} />, label: "全屏自动隐藏", sub: "玩游戏或全屏播放视频时自动避让", checked: cfg.hideOnFullscreen, onChange: (v: boolean) => onApplyPatch({ hideOnFullscreen: v }) },
        { icon: <Lock size={13} />, label: "锁定位置", sub: "防止鼠标误拖拽改变停靠偏移", checked: cfg.locked, onChange: (v: boolean) => onApplyPatch({ locked: v }) },
        { icon: <MousePointerClick size={13} />, label: "鼠标穿透", sub: "点击直接穿透到底层任务栏", checked: cfg.clickThrough, onChange: (v: boolean) => onApplyPatch({ clickThrough: v }) },
        { icon: <Gauge size={13} />, label: "随 Mote 启动自动显示", sub: "桌面就绪后自动恢复任务栏监控", checked: cfg.autoStart, onChange: (v: boolean) => onApplyPatch({ autoStart: v }) },
      ].map((row) => (
        <div key={row.label} className="flex items-center justify-between gap-3 py-2.5 first:pt-1 last:pb-0">
          <div className="flex min-w-0 items-center gap-2.5">
            <span style={{ color: "var(--mote-text-tertiary)" }}>{row.icon}</span>
            <div className="flex min-w-0 flex-col">
              <span className="text-xs font-medium">{row.label}</span>
              <span className="truncate text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>{row.sub}</span>
            </div>
          </div>
          <MoteSwitch checked={row.checked} onChange={row.onChange} ariaLabel={row.label} />
        </div>
      ))}
    </div>

    <p className="rounded-[9px] px-3 py-2 text-[11px] leading-4" style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-tertiary)" }}>
      交互提示：单击 AI 额度位弹出快捷切号浮层；滚轮在额度位滚动切平台；右键弹出零延迟原生切号菜单与模块开关；未锁定时可直接拖拽微调位置。
    </p>
  </MoteCard>
);
