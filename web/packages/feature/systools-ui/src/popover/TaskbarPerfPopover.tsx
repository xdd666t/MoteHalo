import "../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Cpu, RefreshCw } from "lucide-react";
import { useAppEnvironment, useTraceState, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { SysToolsTraceKeys } from "../generated/traceKeys";
import type { PerfRadarSnapshot } from "../types";
import { formatMemMbCompact, formatUptime } from "../formatters";
import {
  PerfCpuRamCard,
  PerfDiskStrip,
  PerfPopoverFooterBar,
  PerfProcessGroupsCard,
} from "./PerfPopoverParts";
import {
  PopoverFloatingNotice,
  PopoverPureHeader,
  SysToolsPopoverSkeleton,
  type PopoverNoticeState,
} from "./PopoverChrome";

const MAX_HISTORY_POINTS = 60;
let cachedPerfSnap: PerfRadarSnapshot | null = null;
const normalizePerfSort = (raw: string): "mem" | "cpu" => (raw === "cpu" ? "cpu" : "mem");

export const TaskbarPerfPopover: React.FC = () => {
  const locale = useAppLocale();
  const env = useAppEnvironment();
  const [snap, setSnap] = useState<PerfRadarSnapshot | null>(() => cachedPerfSnap);
  const [sortBy, setSortBy] = useTraceState<"mem" | "cpu">(SysToolsTraceKeys.systoolsPerfSortBy, normalizePerfSort);
  const [loading, setLoading] = useState(() => cachedPerfSnap === null);
  const [refreshing, setRefreshing] = useState(false);
  const [expandedGroup, setExpandedGroup] = useTraceString(SysToolsTraceKeys.systoolsPerfExpandedGroup);
  const [confirmKillPid, setConfirmKillPid] = useState<number | null>(null);
  const [killingPid, setKillingPid] = useState<number | null>(null);
  const [trimBusy, setTrimBusy] = useState(false);
  const [notice, setNotice] = useState<PopoverNoticeState | null>(null);
  const noticeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const sortByRef = useRef<"mem" | "cpu">(sortBy);
  sortByRef.current = sortBy;

  const showNotice = useCallback((text: string, tone: "ok" | "err" = "ok") => {
    if (noticeTimerRef.current) clearTimeout(noticeTimerRef.current);
    setNotice({ text, tone });
    noticeTimerRef.current = setTimeout(() => setNotice(null), 3500);
  }, []);

  const loadSnapshot = useCallback(
    async (nextSort?: "mem" | "cpu", silent = false) => {
      const targetSort = nextSort ?? sortByRef.current;
      if (!silent) setRefreshing(true);
      try {
        const parsed = await env.backend.call("systools.perfRadar", { sortBy: targetSort });
        if (parsed && typeof parsed === "object") {
          cachedPerfSnap = parsed;
          setSnap(parsed);
        }
      } catch (err) {
        if (!silent) showNotice(err instanceof Error ? err.message : t("systools:popover.loadPerfFailed"), "err");
      } finally {
        setLoading(false);
        setRefreshing(false);
      }
    },
    [env, showNotice],
  );

  useEffect(() => {
    if (typeof document !== "undefined") {
      document.title = t("systools:popover.perfWindowTitle");
    }
  }, [locale]);

  useEffect(() => {
    let popoverVisible = typeof document === "undefined" ? true : !document.hidden;
    void loadSnapshot(sortByRef.current, cachedPerfSnap !== null);
    const pollTimer = setInterval(() => {
      if (!popoverVisible || (typeof document !== "undefined" && document.hidden)) return;
      void loadSnapshot(sortByRef.current, true);
    }, 2200);
    const unsubVis = env.backend.subscribe("host.popoverVisibility", (payload) => {
      const next = Boolean((payload as { visible?: unknown } | null)?.visible);
      const wasHidden = !popoverVisible;
      popoverVisible = next;
      if (next && wasHidden) void loadSnapshot(sortByRef.current, true);
    });
    const onDocVis = () => {
      if (typeof document !== "undefined" && !document.hidden && popoverVisible) void loadSnapshot(sortByRef.current, true);
    };
    if (typeof document !== "undefined") document.addEventListener("visibilitychange", onDocVis);
    const unsubMetrics = env.backend.subscribe("systools.metrics", (sample) => {
      if (!popoverVisible || !sample || typeof sample.cpuPercent !== "number") return;
      setSnap((prev) => {
        if (!prev) return prev;
        const updated: PerfRadarSnapshot = {
          ...prev,
          latest: sample,
          uptimeSec: sample.uptimeSec ?? prev.uptimeSec,
          history: [...prev.history, sample].slice(-MAX_HISTORY_POINTS),
        };
        cachedPerfSnap = updated;
        return updated;
      });
    });
    const onKeyDown = (ev: KeyboardEvent) => { if (ev.key === "Escape" && !ev.defaultPrevented) window.close(); };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      clearInterval(pollTimer);
      unsubVis();
      unsubMetrics();
      if (typeof document !== "undefined") document.removeEventListener("visibilitychange", onDocVis);
      window.removeEventListener("keydown", onKeyDown);
      if (noticeTimerRef.current) clearTimeout(noticeTimerRef.current);
    };
  }, [env, loadSnapshot]);

  const cpuSeries = useMemo(() => (snap?.history ?? []).map((s) => s.cpuPercent), [snap?.history]);
  const memSeries = useMemo(() => (snap?.history ?? []).map((s) => s.memPercent), [snap?.history]);
  const commitPct = useMemo(() => {
    const used = snap?.latest.commitUsedMb ?? 0;
    const total = snap?.latest.commitTotalMb ?? 0;
    return total ? Math.min(100, Math.round((used * 100) / total)) : null;
  }, [snap?.latest.commitUsedMb, snap?.latest.commitTotalMb]);
  const maxProcMem = useMemo(() => Math.max(256, ...(snap?.processGroups ?? []).map((g) => g.memoryMb)), [snap?.processGroups]);

  const handleTrimMemory = async () => {
    setTrimBusy(true);
    try {
      const res = await env.backend.call("systools.trimMemory", {});
      const freedText = res.freedMb > 0 ? t("systools:popover.trimFreed", { value: formatMemMbCompact(res.freedMb) }) : t("systools:popover.trimCompact");
      showNotice(t("systools:popover.trimSummary", { count: res.trimmedCount, detail: freedText }));
      void loadSnapshot(sortByRef.current, true);
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.trimFailed"), "err");
    } finally {
      setTrimBusy(false);
    }
  };

  const handleKillPID = async (pid: number, label: string) => {
    setKillingPid(pid);
    try {
      await env.backend.call("systools.killProcess", { pid });
      setConfirmKillPid(null);
      showNotice(t("systools:popover.killedLabel", { label, pid }));
      void loadSnapshot(sortByRef.current, true);
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.killFailed"), "err");
    } finally {
      setKillingPid(null);
    }
  };

  const handleRevealExe = async (exePath: string) => {
    if (!exePath) return;
    try {
      await env.backend.call("systools.revealInExplorer", { targetPath: exePath });
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.revealFailed"), "err");
    }
  };

  return (
    <div
      data-testid="taskbar-perf-popover"
      className="relative flex h-screen w-screen flex-col overflow-hidden select-none"
      style={{ backgroundColor: "var(--motehalo-app-bg)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
    >
      <PopoverPureHeader
        testId="perf-popover-header"
        icon={<Cpu size={13.5} />}
        title={t("systools:popover.perfTitle")}
        badge={snap && snap.uptimeSec > 0 ? <MoteHaloBadge tone="neutral">{t("systools:popover.uptimeBadge", { value: formatUptime(snap.uptimeSec) })}</MoteHaloBadge> : undefined}
        refreshing={refreshing}
        onRefresh={() => void loadSnapshot(sortBy, false)}
        onOpenMainWindow={() => void env.backend.call("systools.openMainTool", { tool: "taskbar-monitor" }).catch(() => {})}
        onClose={() => window.close()}
      />

      {loading && !snap ? (
        <SysToolsPopoverSkeleton />
      ) : !snap ? (
        <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 p-5 text-center">
          <p className="text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:popover.loadPerfEmpty")}</p>
          <button
            type="button"
            onClick={() => void loadSnapshot(sortBy, false)}
            className="inline-flex h-7 items-center gap-1 rounded-[8px] px-2.5 text-xs font-medium cursor-pointer"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
          >
            <RefreshCw size={11} />
            {t("systools:popover.retry")}
          </button>
        </div>
      ) : (
        <>
          <div className="motehalo-animate-fade flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto p-2.5">
            <PerfCpuRamCard snap={snap} cpuSeries={cpuSeries} memSeries={memSeries} commitPct={commitPct} />
            <PerfProcessGroupsCard
              processGroups={snap.processGroups}
              sortBy={sortBy}
              maxProcMem={maxProcMem}
              expandedGroup={expandedGroup}
              confirmKillPid={confirmKillPid}
              killingPid={killingPid}
              onSortChange={(next) => { setSortBy(next); setConfirmKillPid(null); void loadSnapshot(next, false); }}
              onToggleExpand={(name) => setExpandedGroup((cur) => (cur === name ? "" : name))}
              onRequestKillPid={setConfirmKillPid}
              onKillPID={(pid, label) => void handleKillPID(pid, label)}
              onRevealExe={(exePath) => void handleRevealExe(exePath)}
            />
            {snap.disks.length > 0 && (
              <PerfDiskStrip
                disks={snap.disks}
                onOpenDrive={(drive) => void env.backend.call("systools.openDrive", { drive }).catch(() => {})}
              />
            )}
          </div>
          <PerfPopoverFooterBar
            trimBusy={trimBusy}
            onTrimMemory={() => void handleTrimMemory()}
            onOpenUnlocker={() => void env.backend.call("systools.openUnlockerWindow", { targetPath: "" }).catch(() => {})}
            onOpenTaskManager={() => void env.backend.call("systools.openTaskManager", {}).catch(() => {})}
          />
          <PopoverFloatingNotice notice={notice} onDismiss={() => setNotice(null)} testId="perf-popover-notice" />
        </>
      )}
    </div>
  );
};
