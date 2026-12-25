import "../locales/zh-CN";
import React from "react";
import { ArrowDown, ArrowUp, Moon, Palette, Sun, Volume2, Wifi } from "lucide-react";
import { computeAccentTextColor } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { formatSpeed } from "../formatters";
import type {
  SystemMetricsSample,
  TaskbarAIPlatformQuota,
  TaskbarAIQuotaSnapshot,
  TaskbarMonitorConfig,
} from "../types";
import { TaskbarPlatformGlyphSVG } from "./TaskbarPlatformGlyph";

export type PreviewBackdropTone = "warm" | "cool" | "dark";

interface TaskbarPreviewStageProps {
  readonly config: TaskbarMonitorConfig;
  readonly sample: SystemMetricsSample;
  readonly aiQuota: TaskbarAIQuotaSnapshot;
  readonly backdrop: PreviewBackdropTone;
  readonly onChangeBackdrop: (tone: PreviewBackdropTone) => void;
}

const DEMO_AI_QUOTA: TaskbarAIPlatformQuota = {
  platform: "demo",
  shortName: "AI",
  microCode: "AI",
  brandColorLight: "#065f46",
  brandColorDark: "#5eead4",
  accountId: "demo",
  accountLabel: "demo",
  planBadge: "PRO",
  primaryLabel: "5h",
  primaryPct: 86,
  primaryText: "86%",
  secondaryLabel: "7d",
  secondaryPct: 64,
  secondaryText: "64%",
  unlimited: false,
  accountCount: 3,
  hasAlert: false,
};

function resolveBrandColor(quota: TaskbarAIPlatformQuota, isLight: boolean): string {
  const chosen = isLight ? quota.brandColorLight : quota.brandColorDark;
  const fallback = chosen || (isLight ? "#0067C0" : "#60CDFF");
  if (!/^#[0-9a-f]{6}$/i.test(fallback)) return isLight ? "#0f172a" : "#f8fafc";
  return computeAccentTextColor(fallback, !isLight);
}

const splitSpeedText = (formatted: string): readonly [string, string] => {
  const idx = formatted.indexOf(" ");
  if (idx < 0) return [formatted, ""];
  return [formatted.slice(0, idx), formatted.slice(idx + 1)];
};

function resolvePreviewPlatforms(
  config: TaskbarMonitorConfig,
  snap: TaskbarAIQuotaSnapshot,
): readonly TaskbarAIPlatformQuota[] {
  const showAi = config.showAiQuota ?? config.style === "trio";
  if (!showAi) return [];
  const all = snap.platforms ?? [];
  if (all.length === 0) return [DEMO_AI_QUOTA];
  const pinned = config.aiPlatforms ?? [];
  if (pinned.length > 0) {
    const map = new Map(all.map((p) => [p.platform, p]));
    const picked = pinned.map((id) => map.get(id)).filter((x): x is TaskbarAIPlatformQuota => Boolean(x));
    if (picked.length > 0) return picked.slice(0, 2);
  }
  return [all[0]];
}

const MiniQuotaRingSVG: React.FC<{
  readonly quota: TaskbarAIPlatformQuota;
  readonly isLight: boolean;
}> = ({ quota, isLight }) => {
  const r = 8.4;
  const circ = 2 * Math.PI * r;
  const ratio = quota.unlimited ? 1 : quota.primaryPct < 0 ? 0 : Math.min(1, Math.max(0, quota.primaryPct / 100));
  const strokeColor = quota.unlimited
    ? isLight
      ? "#0067C0"
      : "#60CDFF"
    : quota.hasAlert || (quota.primaryPct >= 0 && quota.primaryPct < 20)
      ? isLight
        ? "#CA2E20"
        : "#FF7B72"
      : quota.primaryPct >= 0 && quota.primaryPct < 45
        ? isLight
          ? "#CA7A00"
          : "#FBBF24"
        : isLight
          ? "#0D946A"
          : "#34D399";
  const brand = resolveBrandColor(quota, isLight);

  return (
    <svg width={20} height={20} viewBox="0 0 20 20" className="shrink-0">
      <circle
        cx={10}
        cy={10}
        r={r}
        fill="none"
        stroke={isLight ? "rgba(0,0,0,0.11)" : "rgba(255,255,255,0.15)"}
        strokeWidth={1.8}
      />
      {ratio > 0 && (
        <circle
          cx={10}
          cy={10}
          r={r}
          fill="none"
          stroke={strokeColor}
          strokeWidth={1.8}
          strokeLinecap="round"
          strokeDasharray={`${circ * ratio} ${circ}`}
          transform="rotate(-90 10 10)"
        />
      )}
      <TaskbarPlatformGlyphSVG
        platform={quota.platform}
        glyphLayers={quota.glyphLayers}
        glyphScale={quota.glyphScale}
        color={brand}
      />
    </svg>
  );
};

const CapsulePreview: React.FC<{
  readonly config: TaskbarMonitorConfig;
  readonly sample: SystemMetricsSample;
  readonly aiQuota: TaskbarAIQuotaSnapshot;
  readonly isLightSurface: boolean;
}> = ({ config, sample, aiQuota, isLightSurface }) => {
  useAppLocale();
  const [hoveredZone, setHoveredZone] = React.useState<string | null>(null);
  const [upVal, upUnit] = splitSpeedText(formatSpeed(sample.uploadBps, config.unit));
  const [downVal, downUnit] = splitSpeedText(formatSpeed(sample.downloadBps, config.unit));
  const cpu = Math.min(100, Math.max(0, Math.round(sample.cpuPercent)));
  const mem = Math.min(100, Math.max(0, Math.round(sample.memPercent)));

  const showNet = config.showNet ?? true;
  const showCpuRam = config.showCpuRam ?? config.style === "trio";
  const aiSlots = resolvePreviewPlatforms(config, aiQuota);
  const compactAi = config.aiQuotaMode === "compact";
  const isFloating = config.dock === "floating";
  const isGlass = (config.surface ?? (config.style === "capsule" ? "glass" : "seamless")) === "glass";

  const heatInk = (pct: number) => {
    if (pct >= 88) return isLightSurface ? "#C42B1C" : "#FF7B72";
    if (pct >= 70) return isLightSurface ? "#BE6C00" : "#FCD34D";
    return isLightSurface ? "rgba(18,20,24,0.95)" : "rgba(255,255,255,0.96)";
  };

  const textCol = isLightSurface ? "rgba(18, 20, 24, 0.96)" : "rgba(255, 255, 255, 0.97)";
  const mutedCol = isLightSurface ? "rgba(18, 20, 24, 0.72)" : "rgba(255, 255, 255, 0.78)";
  const divCol = isLightSurface ? "rgba(0, 0, 0, 0.13)" : "rgba(255, 255, 255, 0.16)";

  // 与真实任务栏 RenderTaskbarOverlayWithZone 保持一致：外框永不整体高亮，仅各独立分区呈现 Fluent slotHover 底板
  const outerStyle = (): React.CSSProperties => {
    if (isFloating) {
      return {
        borderRadius: 8,
        background: isLightSurface
          ? "linear-gradient(180deg, rgba(251,252,254,0.91) 0%, rgba(242,245,250,0.88) 100%)"
          : "linear-gradient(180deg, rgba(32,36,44,0.89) 0%, rgba(24,27,34,0.87) 100%)",
        border: isLightSurface ? "1px solid rgba(0,0,0,0.10)" : "1px solid rgba(255,255,255,0.13)",
        boxShadow: isLightSurface
          ? "inset 0 1px 0 rgba(255,255,255,0.85), 0 2px 8px rgba(0,0,0,0.08)"
          : "inset 0 1px 0 rgba(255,255,255,0.12), 0 3px 10px rgba(0,0,0,0.34)",
        color: textCol,
      };
    }
    if (isGlass) {
      return {
        borderRadius: 6,
        background: isLightSurface
          ? "linear-gradient(180deg, rgba(255,255,255,0.35) 0%, rgba(255,255,255,0.24) 100%)"
          : "linear-gradient(180deg, rgba(255,255,255,0.08) 0%, rgba(255,255,255,0.05) 100%)",
        border: isLightSurface ? "1px solid rgba(0,0,0,0.07)" : "1px solid rgba(255,255,255,0.10)",
        boxShadow: isLightSurface ? "inset 0 1px 0 rgba(255,255,255,0.58)" : "inset 0 1px 0 rgba(255,255,255,0.14)",
        color: textCol,
      };
    }
    return {
      borderRadius: 5,
      background: "transparent",
      border: "1px solid transparent",
      color: textCol,
    };
  };

  const zoneHoverStyle = (zoneId: string): React.CSSProperties => {
    if (hoveredZone !== zoneId) {
      return {
        background: "transparent",
        border: "1px solid transparent",
        boxShadow: "none",
      };
    }
    return isLightSurface
      ? {
          background: "linear-gradient(180deg, rgba(255,255,255,0.54) 0%, rgba(255,255,255,0.42) 100%)",
          border: "1px solid rgba(0,0,0,0.08)",
          boxShadow: "inset 0 1px 0 rgba(255,255,255,0.73)",
        }
      : {
          background: "linear-gradient(180deg, rgba(255,255,255,0.13) 0%, rgba(255,255,255,0.09) 100%)",
          border: "1px solid rgba(255,255,255,0.13)",
          boxShadow: "inset 0 1px 0 rgba(255,255,255,0.23)",
        };
  };

  let hasPrev = false;

  return (
    <div
      data-testid="taskbar-capsule-preview"
      onMouseLeave={() => setHoveredZone(null)}
      className="inline-flex h-[38px] shrink-0 items-center px-[4px] transition-all duration-150 select-none"
      style={outerStyle()}
    >
      {showNet && (() => {
        hasPrev = true;
        return (
          <div
            data-testid="taskbar-preview-zone-net"
            onMouseEnter={() => setHoveredZone("net")}
            onMouseLeave={() => setHoveredZone((cur) => (cur === "net" ? null : cur))}
            title={t("systools:taskbar.previewNetTitle")}
            className="flex h-[34px] flex-col justify-center gap-[1px] rounded-[5px] px-[4px] leading-[14px] tabular-nums cursor-pointer transition-all duration-150"
            style={zoneHoverStyle("net")}
          >
            <div className="flex items-center gap-1">
              <ArrowUp size={9.5} strokeWidth={2.4} style={{ color: isLightSurface ? "#4F62D8" : "#8E9AFF" }} />
              <span className="w-[29px] text-right text-[11px] font-semibold">{upVal}</span>
              <span className="w-[24px] text-left text-[9.5px]" style={{ color: mutedCol }}>
                {upUnit}
              </span>
            </div>
            <div className="flex items-center gap-1">
              <ArrowDown size={9.5} strokeWidth={2.4} style={{ color: isLightSurface ? "#0D8A68" : "#34D399" }} />
              <span className="w-[29px] text-right text-[11px] font-semibold">{downVal}</span>
              <span className="w-[24px] text-left text-[9.5px]" style={{ color: mutedCol }}>
                {downUnit}
              </span>
            </div>
          </div>
        );
      })()}

      {showCpuRam && (() => {
        const needDiv = hasPrev;
        hasPrev = true;
        return (
          <>
            {needDiv && <div className="mx-[3px] h-[20px] w-px shrink-0" style={{ backgroundColor: divCol }} />}
            <div
              data-testid="taskbar-preview-zone-perf"
              onMouseEnter={() => setHoveredZone("perf")}
              onMouseLeave={() => setHoveredZone((cur) => (cur === "perf" ? null : cur))}
              title={t("systools:taskbar.previewPerfTitle")}
              className="flex h-[34px] flex-col justify-center gap-[1px] rounded-[5px] px-[4px] leading-[14px] tabular-nums cursor-pointer transition-all duration-150"
              style={zoneHoverStyle("perf")}
            >
              <div className="flex items-center justify-between gap-1.5">
                <span className="text-[9.5px]" style={{ color: mutedCol }}>CPU</span>
                <span className="w-[25px] text-right text-[10.5px] font-semibold" style={{ color: heatInk(cpu) }}>
                  {cpu}%
                </span>
              </div>
              <div className="flex items-center justify-between gap-1.5">
                <span className="text-[9.5px]" style={{ color: mutedCol }}>RAM</span>
                <span className="w-[25px] text-right text-[10.5px] font-semibold" style={{ color: heatInk(mem) }}>
                  {mem}%
                </span>
              </div>
            </div>
          </>
        );
      })()}

      {aiSlots.map((slot, idx) => {
        const needDiv = hasPrev || idx > 0;
        hasPrev = true;
        const zoneId = `ai-${idx}`;
        return (
          <React.Fragment key={`${slot.platform}-${idx}`}>
            {needDiv && <div className="mx-[3px] h-[20px] w-px shrink-0" style={{ backgroundColor: divCol }} />}
            <div
              data-testid={`taskbar-preview-zone-ai-${idx}`}
              onMouseEnter={() => setHoveredZone(zoneId)}
              onMouseLeave={() => setHoveredZone((cur) => (cur === zoneId ? null : cur))}
              title={t("systools:taskbar.previewAiTitle")}
              className="flex h-[34px] items-center gap-1.5 rounded-[5px] px-[4px] cursor-pointer transition-all duration-150"
              style={zoneHoverStyle(zoneId)}
            >
              {compactAi ? (
                <div className="flex w-[15px] shrink-0 flex-col items-center justify-center gap-[1px] leading-[12px]">
                  <svg width={11} height={11} viewBox="4.5 4.5 11 11" className="shrink-0">
                    <TaskbarPlatformGlyphSVG
                      platform={slot.platform}
                      glyphLayers={slot.glyphLayers}
                      glyphScale={slot.glyphScale}
                      color={resolveBrandColor(slot, isLightSurface)}
                    />
                  </svg>
                  <span
                    className="text-[7.5px] font-bold tracking-tight"
                    style={{
                      color: resolveBrandColor(slot, isLightSurface),
                    }}
                  >
                    {slot.microCode || slot.shortName.slice(0, 2).toUpperCase() || "AI"}
                  </span>
                </div>
              ) : (
                <MiniQuotaRingSVG quota={slot} isLight={isLightSurface} />
              )}
              <div className="flex min-w-[40px] flex-col justify-center gap-[1px] leading-[14px] tabular-nums">
                <div className="flex items-center justify-between gap-1.5">
                  <span className="text-[9.5px]" style={{ color: mutedCol }}>
                    {slot.primaryLabel || slot.shortName}
                  </span>
                  <span
                    className="text-[10.5px] font-semibold"
                    style={{
                      color:
                        slot.hasAlert || (slot.primaryPct >= 0 && slot.primaryPct < 20)
                          ? isLightSurface
                            ? "#CA2E20"
                            : "#FF7B72"
                          : slot.primaryPct >= 0 && slot.primaryPct < 45
                            ? isLightSurface
                              ? "#BE6C00"
                              : "#FCD34D"
                            : textCol,
                    }}
                  >
                    {slot.primaryText}
                  </span>
                </div>
                <div className="flex items-center justify-between gap-1.5">
                  <span className="text-[9.5px]" style={{ color: mutedCol }}>
                    {slot.secondaryLabel || ""}
                  </span>
                  <span
                    className="max-w-[42px] truncate text-[10.5px] font-semibold"
                    style={{
                      color:
                        typeof slot.secondaryPct === "number" && slot.secondaryPct >= 0
                          ? slot.secondaryPct < 20
                            ? isLightSurface
                              ? "#CA2E20"
                              : "#FF7B72"
                            : slot.secondaryPct < 45
                              ? isLightSurface
                                ? "#BE6C00"
                                : "#FCD34D"
                              : textCol
                          : mutedCol,
                      fontWeight: typeof slot.secondaryPct === "number" && slot.secondaryPct >= 0 ? 600 : 400,
                      fontSize: typeof slot.secondaryPct === "number" && slot.secondaryPct >= 0 ? "10.5px" : "9.5px",
                    }}
                  >
                    {slot.secondaryText || slot.accountLabel}
                  </span>
                </div>
              </div>
            </div>
          </React.Fragment>
        );
      })}
    </div>
  );
};

export const TaskbarPreviewStage: React.FC<TaskbarPreviewStageProps> = ({
  config,
  sample,
  aiQuota,
  backdrop,
  onChangeBackdrop,
}) => {
  useAppLocale();
  const previewLight = backdrop !== "dark";
  const effectiveCapsuleLight =
    config.theme === "light" ? true : config.theme === "dark" ? false : previewLight;

  const wallpaperBg =
    backdrop === "warm"
      ? "radial-gradient(120% 100% at 18% 0%, #EFE2D5 0%, #E7D8C9 52%, #F3EBE2 100%)"
      : backdrop === "cool"
        ? "radial-gradient(120% 100% at 15% 0%, #E0ECFF 0%, #EFF4FC 48%, #F8FAFC 100%)"
        : "radial-gradient(120% 100% at 15% 0%, #1E293B 0%, #111827 55%, #0B1120 100%)";

  const taskbarBg =
    backdrop === "warm"
      ? "rgba(223, 209, 196, 0.92)"
      : backdrop === "cool"
        ? "rgba(236, 241, 249, 0.90)"
        : "rgba(22, 26, 35, 0.92)";

  const taskbarBorder = previewLight ? "rgba(15, 23, 42, 0.08)" : "rgba(248, 250, 252, 0.10)";
  const previewOffsetPx = Math.min(72, Math.max(8, Math.round(config.offsetX * 0.35)));

  return (
    <div
      className="relative shrink-0 overflow-hidden rounded-[14px] transition-colors duration-200"
      style={{ background: wallpaperBg, border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 pt-3 pb-4">
        <div className="flex flex-col gap-0.5">
          <span className="text-[11px] font-semibold" style={{ color: previewLight ? "#24201d" : "#E2E8F0" }}>
            {t("systools:taskbar.previewHeading")}
          </span>
          <span className="text-[10.5px]" style={{ color: previewLight ? "#3F3A36" : "#CBD5E1" }}>
            {t("systools:taskbar.previewSub")}
          </span>
        </div>

        <div
          className="inline-flex h-7 items-center gap-0.5 rounded-[8px] p-0.5 text-[11px]"
          style={{
            backgroundColor: previewLight ? "rgba(255,255,255,0.68)" : "rgba(15,23,42,0.55)",
            border: `1px solid ${taskbarBorder}`,
          }}
        >
          {(
            [
              { id: "cool", label: t("systools:taskbar.backdropCool"), icon: <Sun size={11} /> },
              { id: "warm", label: t("systools:taskbar.backdropWarm"), icon: <Palette size={11} /> },
              { id: "dark", label: t("systools:taskbar.backdropDark"), icon: <Moon size={11} /> },
            ] as const
          ).map((item) => {
            const active = backdrop === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onChangeBackdrop(item.id)}
                className="inline-flex h-6 items-center gap-1 rounded-[6px] px-2 font-medium cursor-pointer transition-colors"
                style={{
                  backgroundColor: active ? (backdrop === "dark" ? "#1E293B" : "#FFFFFF") : "transparent",
                  color: active ? (backdrop === "dark" ? "#F8FAFC" : "#0F172A") : previewLight ? "#334155" : "#CBD5E1",
                }}
              >
                {item.icon}
                {item.label}
              </button>
            );
          })}
        </div>
      </div>

      {config.dock === "floating" && (
        <div className="flex justify-end px-6 pb-3">
          <CapsulePreview config={config} sample={sample} aiQuota={aiQuota} isLightSurface={effectiveCapsuleLight} />
        </div>
      )}

      <div
        data-testid="taskbar-preview-bar"
        className="relative flex h-[48px] w-full min-w-0 items-center gap-2 overflow-x-auto px-2.5 backdrop-blur-xl xl:px-3"
        style={{ backgroundColor: taskbarBg, borderTop: `1px solid ${taskbarBorder}` }}
      >
        {config.dock === "left" && (
          <div
            className="flex shrink-0 items-center"
            style={{ paddingLeft: `${previewOffsetPx}px` }}
          >
            <CapsulePreview config={config} sample={sample} aiQuota={aiQuota} isLightSurface={effectiveCapsuleLight} />
          </div>
        )}

        <div data-testid="taskbar-preview-icons" className="hidden shrink-0 items-center gap-2 lg:mx-auto lg:flex">
          {["#2563EB", "#6366F1", "#0EA5E9", "#10B981"].map((c, idx) => (
            <div
              key={c}
              className={
                idx >= 2
                  ? "hidden h-7 w-7 items-center justify-center rounded-[7px] 2xl:flex"
                  : "flex h-7 w-7 items-center justify-center rounded-[7px]"
              }
              style={{
                backgroundColor: previewLight ? "rgba(255,255,255,0.58)" : "rgba(255,255,255,0.08)",
                border: `1px solid ${taskbarBorder}`,
              }}
            >
              <span className="h-3.5 w-3.5 rounded-[4px]" style={{ backgroundColor: c, opacity: idx === 0 ? 0.92 : 0.72 }} />
            </div>
          ))}
        </div>

        <div className="ml-auto flex shrink-0 items-center gap-2 lg:ml-0">
          {config.dock === "tray-left" && (
            <div className="shrink-0" style={{ marginRight: `${Math.min(24, Math.round(config.offsetX * 0.25))}px` }}>
              <CapsulePreview config={config} sample={sample} aiQuota={aiQuota} isLightSurface={effectiveCapsuleLight} />
            </div>
          )}
          <div className="flex shrink-0 items-center gap-1.5 text-[10.5px] tabular-nums lg:gap-2" style={{ color: previewLight ? "#24201d" : "#E2E8F0" }}>
            <Wifi size={12} />
            <Volume2 size={12} />
            <div className="flex flex-col items-end leading-[12px]">
              <span className="font-medium">22:30</span>
              <span className="text-[9.5px] opacity-75">2026/12/6</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};

interface ThroughputSparklineProps {
  readonly history: readonly SystemMetricsSample[];
}

export const ThroughputSparkline: React.FC<ThroughputSparklineProps> = ({ history }) => {
  useAppLocale();
  const width = 480;
  const height = 84;
  const points = history.length > 1 ? history : [...history, ...history];
  const maxVal = Math.max(64 * 1024, ...points.map((p) => Math.max(p.uploadBps || 0, p.downloadBps || 0)));

  const buildPath = (selector: (s: SystemMetricsSample) => number) => {
    if (points.length === 0) return { line: "", area: "" };
    const step = width / Math.max(1, points.length - 1);
    const coords = points.map((p, idx) => {
      const x = idx * step;
      const ratio = Math.min(1, Math.max(0, selector(p) / maxVal));
      const y = height - 6 - ratio * (height - 14);
      return [x, y] as const;
    });
    const line = coords.map(([x, y], i) => `${i === 0 ? "M" : "L"}${x.toFixed(1)},${y.toFixed(1)}`).join(" ");
    return { line, area: `${line} L${width},${height} L0,${height} Z` };
  };

  const down = buildPath((s) => s.downloadBps || 0);
  const up = buildPath((s) => s.uploadBps || 0);

  return (
    <svg viewBox={`0 0 ${width} ${height}`} className="h-[84px] w-full overflow-visible" preserveAspectRatio="none" aria-label={t("systools:taskbar.sparklineAria")}>
      <defs>
        <linearGradient id="motehalo-down-grad" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="#10B981" stopOpacity="0.28" />
          <stop offset="100%" stopColor="#10B981" stopOpacity="0.01" />
        </linearGradient>
        <linearGradient id="motehalo-up-grad" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="#6366F1" stopOpacity="0.24" />
          <stop offset="100%" stopColor="#6366F1" stopOpacity="0.01" />
        </linearGradient>
      </defs>
      {[0.25, 0.5, 0.75].map((r) => (
        <line key={r} x1={0} x2={width} y1={height * r} y2={height * r} stroke="var(--motehalo-border)" strokeDasharray="3 4" strokeWidth="1" />
      ))}
      {down.area && <path d={down.area} fill="url(#motehalo-down-grad)" />}
      {up.area && <path d={up.area} fill="url(#motehalo-up-grad)" />}
      {down.line && <path d={down.line} fill="none" stroke="#10B981" strokeWidth="1.8" strokeLinejoin="round" />}
      {up.line && <path d={up.line} fill="none" stroke="#6366F1" strokeWidth="1.6" strokeLinejoin="round" />}
    </svg>
  );
};
