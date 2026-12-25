import "../locales/zh-CN";
import React from "react";
import {
  Activity,
  ChevronDown,
  ChevronRight,
  FolderOpen,
  HardDrive,
  Loader2,
  Shield,
  Sparkles,
  Unlock,
  X,
} from "lucide-react";
import type { PerfRadarSnapshot } from "../types";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { formatMemGb, formatMemMbCompact } from "../formatters";
import { MiniSparkline } from "./MiniSparkline";

function heatToneColor(pct: number): string {
  if (pct >= 88) return "#DC2626";
  if (pct >= 70) return "#D97706";
  return "var(--motehalo-text-primary)";
}

function barHeatColor(pct: number, defaultColor: string): string {
  if (pct >= 88) return "#DC2626";
  if (pct >= 70) return "#D97706";
  return defaultColor;
}

export const PerfCpuRamCard: React.FC<{
  readonly snap: PerfRadarSnapshot;
  readonly cpuSeries: readonly number[];
  readonly memSeries: readonly number[];
  readonly commitPct: number | null;
}> = ({ snap, cpuSeries, memSeries, commitPct }) => {
  useAppLocale();
  return (
  <div
    className="flex flex-col gap-2 rounded-[12px] p-2.5"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)", boxShadow: "var(--motehalo-shadow-card)" }}
  >
    <div className="flex items-baseline justify-between gap-2">
      <div className="flex items-baseline gap-1.5">
        <span className="text-[10.5px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>CPU</span>
        <span className="font-mono text-[14px] font-bold tabular-nums" style={{ color: heatToneColor(snap.latest.cpuPercent) }}>
          {Math.round(snap.latest.cpuPercent)}%
        </span>
        <span className="font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{t("systools:popover.cores", { count: snap.logicalCores })}</span>
      </div>

      <div
        className="flex items-baseline gap-1.5"
        title={commitPct !== null ? t("systools:popover.commitTooltip", { used: formatMemGb(snap.latest.commitUsedMb ?? 0), total: formatMemGb(snap.latest.commitTotalMb ?? 0), pct: commitPct }) : undefined}
      >
        <span className="text-[10.5px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>RAM</span>
        <span className="font-mono text-[14px] font-bold tabular-nums" style={{ color: heatToneColor(snap.latest.memPercent) }}>
          {Math.round(snap.latest.memPercent)}%
        </span>
        <span className="font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {formatMemGb(snap.latest.memUsedMb)} / {formatMemGb(snap.latest.memTotalMb)}
        </span>
      </div>
    </div>

    <MiniSparkline
      height={56}
      fixedMax={100}
      series={[
        { id: "mem", values: memSeries, stroke: "#8B5CF6", fillOpacity: 0.14 },
        { id: "cpu", values: cpuSeries, stroke: "#2563EB", fillOpacity: 0.2 },
      ]}
    />

    {snap.perCoreCpu.length > 0 && (
      <div className="flex flex-col gap-1">
        <div className="flex items-center justify-between text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          <span>{t("systools:popover.perCoreLoad")}</span>
          <span className="font-mono tabular-nums">
            {commitPct !== null ? t("systools:popover.commitPrefix", { pct: commitPct }) : ""}
            {t("systools:popover.procCount", { count: snap.totalProcesses })}
          </span>
        </div>
        <div data-testid="perf-per-core-bars" className="flex h-[22px] items-end gap-[2px] rounded-[7px] px-1.5 py-1" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          {snap.perCoreCpu.map((pct, idx) => (
            <div key={idx} title={t("systools:popover.coreTooltip", { idx, pct: pct.toFixed(0) })} className="flex h-full min-w-[3px] flex-1 items-end rounded-[2px]" style={{ backgroundColor: "var(--motehalo-border)" }}>
              <div className="w-full rounded-[2px] transition-all duration-300" style={{ height: `${Math.max(10, Math.min(100, pct))}%`, backgroundColor: barHeatColor(pct, "var(--motehalo-accent)") }} />
            </div>
          ))}
        </div>
      </div>
    )}
  </div>
  );
};

export const PerfProcessGroupsCard: React.FC<{
  readonly processGroups: PerfRadarSnapshot["processGroups"];
  readonly sortBy: "mem" | "cpu";
  readonly maxProcMem: number;
  readonly expandedGroup: string;
  readonly confirmKillPid: number | null;
  readonly killingPid: number | null;
  readonly onSortChange: (next: "mem" | "cpu") => void;
  readonly onToggleExpand: (name: string) => void;
  readonly onRequestKillPid: (pid: number | null) => void;
  readonly onKillPID: (pid: number, label: string) => void;
  readonly onRevealExe: (exePath: string) => void;
}> = ({
  processGroups,
  sortBy,
  maxProcMem,
  expandedGroup,
  confirmKillPid,
  killingPid,
  onSortChange,
  onToggleExpand,
  onRequestKillPid,
  onKillPID,
  onRevealExe,
}) => {
  useAppLocale();
  return (
  <div
    className="flex flex-col gap-1.5 rounded-[12px] p-2.5"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)", boxShadow: "var(--motehalo-shadow-card)" }}
  >
    <div className="flex items-center justify-between gap-2">
      <span className="text-[11px] font-semibold">{t("systools:popover.topProcs")}</span>
      <div className="inline-flex items-center gap-0.5 rounded-[7px] p-[2px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
        {([
          { id: "mem" as const, label: t("systools:popover.sortMem") },
          { id: "cpu" as const, label: t("systools:popover.sortCpu") },
        ] as const).map((opt) => {
          const active = sortBy === opt.id;
          return (
            <button
              key={opt.id}
              type="button"
              data-testid={`perf-sort-${opt.id}`}
              onClick={() => onSortChange(opt.id)}
              className="h-[20px] rounded-[5px] px-2 text-[10px] cursor-pointer transition-colors"
              style={{
                backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
                color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                fontWeight: active ? 600 : 500,
              }}
            >
              {opt.label}
            </button>
          );
        })}
      </div>
    </div>

    <div className="flex flex-col gap-1">
      {processGroups.length === 0 ? (
        <div className="rounded-[8px] py-3 text-center text-[11px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}>
          {t("systools:popover.noProcs")}
        </div>
      ) : (
        processGroups.slice(0, 8).map((g) => {
          const expanded = expandedGroup === g.name;
          const confirmingGroup = confirmKillPid === g.primaryPid;
          const ratio = sortBy === "cpu" ? Math.min(100, g.cpuPercent) : Math.min(100, (g.memoryMb / maxProcMem) * 100);
          return (
            <div key={g.name} data-testid={`perf-proc-${g.displayName}`} className="overflow-hidden rounded-[8px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
              <div className="relative flex h-[32px] items-center justify-between gap-1.5 px-2">
                <div
                  className="pointer-events-none absolute bottom-0 left-0 h-[1.5px] transition-all duration-300"
                  style={{ width: `${Math.max(4, ratio)}%`, backgroundColor: sortBy === "cpu" ? barHeatColor(g.cpuPercent, "var(--motehalo-accent)") : "#8B5CF6", opacity: 0.72 }}
                />
                <button type="button" onClick={() => onToggleExpand(g.name)} className="flex min-w-0 flex-1 items-center gap-1 text-left cursor-pointer" title={g.exePath || g.name}>
                  {g.count > 1 ? (
                    <span style={{ color: "var(--motehalo-text-tertiary)" }}>{expanded ? <ChevronDown size={11} /> : <ChevronRight size={11} />}</span>
                  ) : (
                    <span className="w-[11px] shrink-0" />
                  )}
                  <span className="truncate text-[11.5px] font-medium">{g.displayName}</span>
                  {g.count > 1 && (
                    <span className="shrink-0 rounded px-1 py-[0.5px] font-mono text-[9.5px] tabular-nums" style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-tertiary)" }}>
                      ×{g.count}
                    </span>
                  )}
                  {g.protected && (
                    <span title={t("systools:popover.protectedProc")} style={{ color: "var(--motehalo-text-tertiary)" }}><Shield size={10} /></span>
                  )}
                </button>

                <div className="flex shrink-0 items-center gap-1.5">
                  <span className="font-mono text-[10.5px] font-semibold tabular-nums">
                    {sortBy === "cpu" ? `${g.cpuPercent.toFixed(1)}%` : formatMemMbCompact(g.memoryMb)}
                  </span>

                  {!g.protected && confirmingGroup ? (
                    <div className="flex items-center gap-1">
                      <button
                        type="button"
                        data-testid={`perf-confirm-kill-${g.primaryPid}`}
                        disabled={killingPid === g.primaryPid}
                        onClick={() => onKillPID(g.primaryPid, g.displayName)}
                        className="h-[20px] rounded px-1.5 text-[10px] font-semibold cursor-pointer"
                        style={{ backgroundColor: "#DC2626", color: "#FFFFFF" }}
                      >
                        {killingPid === g.primaryPid ? "..." : t("systools:popover.kill")}
                      </button>
                      <button type="button" onClick={() => onRequestKillPid(null)} className="h-[20px] rounded px-1 text-[10px] cursor-pointer" style={{ color: "var(--motehalo-text-secondary)" }}>
                        {t("systools:popover.cancel")}
                      </button>
                    </div>
                  ) : (
                    <div className="flex w-[42px] shrink-0 items-center justify-end gap-0.5">
                      {g.exePath ? (
                        <button type="button" title={t("systools:popover.revealExeTitle")} onClick={() => onRevealExe(g.exePath!)} className="inline-flex h-5 w-5 items-center justify-center rounded cursor-pointer transition-colors hover:bg-[var(--motehalo-surface)]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                          <FolderOpen size={11} />
                        </button>
                      ) : (
                        <span aria-hidden="true" className="inline-flex h-5 w-5 shrink-0" />
                      )}
                      {!g.protected ? (
                        <button
                          type="button"
                          data-testid={`perf-kill-${g.primaryPid}`}
                          title={t("systools:popover.killMainTitle", { name: g.displayName, pid: g.primaryPid })}
                          onClick={() => onRequestKillPid(g.primaryPid)}
                          className="inline-flex h-5 w-5 items-center justify-center rounded cursor-pointer transition-colors hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger-text)]"
                          style={{ color: "var(--motehalo-text-tertiary)" }}
                        >
                          <X size={11.5} />
                        </button>
                      ) : (
                        <span aria-hidden="true" className="inline-flex h-5 w-5 shrink-0" />
                      )}
                    </div>
                  )}
                </div>
              </div>

              {expanded && g.pids.length > 1 && (
                <div className="flex flex-col gap-0.5 px-2.5 pb-1.5 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
                  {g.pids.slice(0, 5).map((sub) => (
                    <div key={sub.pid} className="flex h-[22px] items-center justify-between gap-2 text-[10px]">
                      <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>PID {sub.pid}</span>
                      <div className="flex items-center gap-2">
                        <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                          {sub.cpuPercent.toFixed(1)}% · {formatMemMbCompact(sub.memoryMb)}
                        </span>
                        {!g.protected && (
                          <button type="button" onClick={() => onKillPID(sub.pid, g.displayName)} title={t("systools:popover.killPidTitle", { pid: sub.pid })} className="inline-flex h-4 w-4 items-center justify-center rounded cursor-pointer hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger)]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                            <X size={10} />
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          );
        })
      )}
    </div>
  </div>
  );
};

export const PerfDiskStrip: React.FC<{
  readonly disks: PerfRadarSnapshot["disks"];
  readonly onOpenDrive: (drive: string) => void;
}> = ({ disks, onOpenDrive }) => {
  useAppLocale();
  return (
  <div
    data-testid="perf-disk-strip"
    className="grid gap-1.5"
    style={{ gridTemplateColumns: disks.length === 1 ? "1fr" : "repeat(auto-fill, minmax(140px, 1fr))" }}
  >
    {disks.slice(0, 4).map((d) => {
      const warnCol = d.usedPercent >= 92 ? "#DC2626" : d.usedPercent >= 85 ? "#D97706" : "var(--motehalo-accent)";
      return (
        <button
          key={d.drive}
          type="button"
          data-testid={`perf-disk-${d.drive.replace(":", "")}`}
          title={t("systools:popover.openDriveTitle", { drive: d.drive, label: d.label || t("systools:popover.localDisk"), used: d.usedGb, total: d.totalGb })}
          onClick={() => onOpenDrive(d.drive)}
          className="motehalo-focus-ring flex flex-col gap-1 rounded-[10px] px-2.5 py-1.5 text-left cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center justify-between gap-1 text-[10.5px]">
            <span className="inline-flex items-center gap-1 font-semibold">
              <HardDrive size={11} style={{ color: warnCol }} />
              <span>{d.drive}</span>
            </span>
            <span className="font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("systools:popover.freeGb", { value: d.freeGb.toFixed(0) })}
            </span>
          </div>
          <div className="h-[3px] w-full overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
            <div className="h-full rounded-full" style={{ width: `${Math.min(100, d.usedPercent)}%`, backgroundColor: warnCol }} />
          </div>
        </button>
      );
    })}
  </div>
  );
};

export const PerfPopoverFooterBar: React.FC<{
  readonly trimBusy: boolean;
  readonly onTrimMemory: () => void;
  readonly onOpenUnlocker: () => void;
  readonly onOpenTaskManager: () => void;
}> = ({ trimBusy, onTrimMemory, onOpenUnlocker, onOpenTaskManager }) => {
  useAppLocale();
  const ua = typeof navigator !== "undefined" ? navigator.userAgent : "";
  const isMac = /Mac|Darwin/i.test(ua);
  const isLinux = /Linux/i.test(ua) && !/Android/i.test(ua);
  const isUnixDesktop = isMac || isLinux;
  const monitorLabel = t(
    isMac ? "systools:popover.activityMonitor" : isLinux ? "systools:popover.systemMonitor" : "systools:popover.taskManager",
  );
  return (
    <div
      className={`grid h-[42px] shrink-0 ${isUnixDesktop ? "grid-cols-1" : "grid-cols-3"} gap-1.5 px-2.5 py-1.5`}
      style={{ backgroundColor: "var(--motehalo-surface)", borderTop: "1px solid var(--motehalo-border)" }}
    >
      {!isUnixDesktop && (
        <button
          type="button"
          data-testid="perf-action-trim-memory"
          disabled={trimBusy}
          onClick={onTrimMemory}
          className="motehalo-focus-ring inline-flex items-center justify-center gap-1 rounded-[8px] text-[11px] font-semibold cursor-pointer transition-opacity hover:opacity-90"
          style={{ backgroundColor: "var(--motehalo-accent-soft)", border: "1px solid var(--motehalo-accent-ring, var(--motehalo-accent))", color: "var(--motehalo-accent-text)" }}
        >
          {trimBusy ? <Loader2 size={11.5} className="animate-spin" /> : <Sparkles size={11.5} />}
          <span>{t("systools:popover.trimMemory")}</span>
        </button>
      )}
      {!isUnixDesktop && (
        <button
          type="button"
          data-testid="perf-action-unlocker"
          onClick={onOpenUnlocker}
          className="motehalo-focus-ring inline-flex items-center justify-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-primary)" }}
        >
          <Unlock size={11.5} />
          <span>{t("systools:popover.unlocker")}</span>
        </button>
      )}
      <button
        type="button"
        data-testid="perf-action-taskmgr"
        onClick={onOpenTaskManager}
        className="motehalo-focus-ring inline-flex items-center justify-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{ border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-primary)" }}
      >
        <Activity size={11.5} />
        <span>{monitorLabel}</span>
      </button>
    </div>
  );
};
