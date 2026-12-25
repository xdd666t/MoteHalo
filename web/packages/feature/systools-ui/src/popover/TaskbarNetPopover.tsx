import "../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Activity, RefreshCw } from "lucide-react";
import { useAppEnvironment, useTraceState, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { SysToolsTraceKeys } from "../generated/traceKeys";
import type {
  LatencyProbeReport,
  NetworkRadarSnapshot,
  RadarPortEntry,
  TaskbarMonitorConfig,
  TaskbarSpeedUnit,
} from "../types";
import { NetIdentityAndProxyCard, NetPopoverFooterBar, NetThroughputCard } from "./NetPopoverParts";
import { NetRadarTabsCard, type NetTabId } from "./NetRadarTabsCard";
import {
  PopoverFloatingNotice,
  PopoverPureHeader,
  SysToolsPopoverSkeleton,
  type PopoverNoticeState,
} from "./PopoverChrome";

const MAX_HISTORY_POINTS = 60;
let cachedNetSnap: NetworkRadarSnapshot | null = null;
let cachedNetCfg: TaskbarMonitorConfig | null = null;

const normalizeNetTab = (raw: string): NetTabId =>
  raw === "ports" || raw === "hosts" ? raw : "conns";

export const TaskbarNetPopover: React.FC = () => {
  const locale = useAppLocale();
  const env = useAppEnvironment();
  const [snap, setSnap] = useState<NetworkRadarSnapshot | null>(() => cachedNetSnap);
  const [taskbarCfg, setTaskbarCfg] = useState<TaskbarMonitorConfig | null>(() => cachedNetCfg);
  const [loading, setLoading] = useState(() => cachedNetSnap === null);
  const [refreshing, setRefreshing] = useState(false);
  const [activeTab, setActiveTab] = useTraceState<NetTabId>(SysToolsTraceKeys.systoolsNetActiveTab, normalizeNetTab);
  const [portQuery, setPortQuery] = useTraceString(SysToolsTraceKeys.systoolsNetPortQuery);
  const [confirmKillPid, setConfirmKillPid] = useState<number | null>(null);
  const [killingPid, setKillingPid] = useState<number | null>(null);
  const [copiedIp, setCopiedIp] = useState(false);
  const [proxyBusy, setProxyBusy] = useState(false);
  const [dnsBusy, setDnsBusy] = useState(false);
  const [probeBusy, setProbeBusy] = useState(false);
  const [probeReport, setProbeReport] = useState<LatencyProbeReport | null>(null);
  const [hostsBusyId, setHostsBusyId] = useState<string | null>(null);
  const [notice, setNotice] = useState<PopoverNoticeState | null>(null);
  const noticeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const showNotice = useCallback((text: string, tone: "ok" | "err" = "ok") => {
    if (noticeTimerRef.current) clearTimeout(noticeTimerRef.current);
    setNotice({ text, tone });
    noticeTimerRef.current = setTimeout(() => setNotice(null), 3200);
  }, []);

  const loadSnapshot = useCallback(
    async (silent = false) => {
      if (!silent) setRefreshing(true);
      try {
        const [nextRadar, statusRaw] = await Promise.all([
          env.backend.call("systools.netRadar", {}),
          env.backend.call("systools.taskbarStatus", {}),
        ]);
        if (nextRadar && typeof nextRadar === "object") {
          cachedNetSnap = nextRadar;
          setSnap(nextRadar);
        }
        const stObj = statusRaw as { state?: { config?: TaskbarMonitorConfig } } | null;
        if (stObj?.state?.config) {
          cachedNetCfg = stObj.state.config;
          setTaskbarCfg(stObj.state.config);
        }
      } catch (err) {
        if (!silent) showNotice(err instanceof Error ? err.message : t("systools:popover.loadNetFailed"), "err");
      } finally {
        setLoading(false);
        setRefreshing(false);
      }
    },
    [env, showNotice],
  );

  useEffect(() => {
    if (typeof document !== "undefined") {
      document.title = t("systools:popover.netWindowTitle");
    }
  }, [locale]);

  useEffect(() => {
    let popoverVisible = typeof document === "undefined" ? true : !document.hidden;
    void loadSnapshot(cachedNetSnap !== null);
    const pollTimer = setInterval(() => {
      if (!popoverVisible || (typeof document !== "undefined" && document.hidden)) return;
      void loadSnapshot(true);
    }, 4000);
    const unsubVis = env.backend.subscribe("host.popoverVisibility", (payload) => {
      const next = Boolean((payload as { visible?: unknown } | null)?.visible);
      const wasHidden = !popoverVisible;
      popoverVisible = next;
      if (next && wasHidden) void loadSnapshot(true);
    });
    const onDocVis = () => {
      if (typeof document !== "undefined" && !document.hidden && popoverVisible) void loadSnapshot(true);
    };
    if (typeof document !== "undefined") document.addEventListener("visibilitychange", onDocVis);
    const unsubMetrics = env.backend.subscribe("systools.metrics", (sample) => {
      if (!popoverVisible || !sample || typeof sample.downloadBps !== "number") return;
      setSnap((prev) => {
        if (!prev) return prev;
        const updated: NetworkRadarSnapshot = {
          ...prev,
          latest: sample,
          history: [...prev.history, sample].slice(-MAX_HISTORY_POINTS),
          sessionRxBytes: sample.sessionRxBytes ?? prev.sessionRxBytes,
          sessionTxBytes: sample.sessionTxBytes ?? prev.sessionTxBytes,
          peakUpBps: Math.max(prev.peakUpBps, sample.uploadBps),
          peakDownBps: Math.max(prev.peakDownBps, sample.downloadBps),
        };
        cachedNetSnap = updated;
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

  const unit: TaskbarSpeedUnit = snap?.unit === "bits" ? "bits" : "bytes";
  const upSeries = useMemo(() => (snap?.history ?? []).map((s) => s.uploadBps), [snap?.history]);
  const downSeries = useMemo(() => (snap?.history ?? []).map((s) => s.downloadBps), [snap?.history]);

  const filteredPorts = useMemo<RadarPortEntry[]>(() => {
    const list = snap?.listeningPorts ?? [];
    const q = portQuery.trim().toLowerCase();
    if (!q) return list.slice(0, 18);
    return list
      .filter((p) => String(p.port).includes(q) || String(p.pid).includes(q) || p.processName.toLowerCase().includes(q))
      .slice(0, 18);
  }, [snap?.listeningPorts, portQuery]);

  const updateTaskbarConfigPatch = async (patch: Partial<TaskbarMonitorConfig>) => {
    if (!taskbarCfg) return;
    const nextCfg: TaskbarMonitorConfig = { ...taskbarCfg, ...patch };
    setTaskbarCfg(nextCfg);
    setSnap((prev) => (prev ? { ...prev, unit: nextCfg.unit, adapterName: nextCfg.adapterName } : prev));
    try {
      await env.backend.call("systools.setTaskbarConfig", nextCfg);
      void loadSnapshot(true);
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.saveCfgFailed"), "err");
    }
  };

  const handleCopyIP = async () => {
    const ip = snap?.activeAdapter?.ipv4;
    if (!ip) return;
    try {
      await env.backend.call("host.writeClipboard", { text: ip });
    } catch {
      await navigator.clipboard?.writeText(ip).catch(() => {});
    }
    setCopiedIp(true);
    setTimeout(() => setCopiedIp(false), 1500);
  };

  const handleToggleProxy = async (enabled: boolean) => {
    setProxyBusy(true);
    try {
      const nextProxy = await env.backend.call("systools.setSystemProxy", { enabled });
      setSnap((prev) => (prev ? { ...prev, proxy: nextProxy } : prev));
      showNotice(t(enabled ? "systools:popover.proxyOn" : "systools:popover.proxyOff"));
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.proxyToggleFailed"), "err");
    } finally {
      setProxyBusy(false);
    }
  };

  const handleFlushDNS = async () => {
    setDnsBusy(true);
    try {
      await env.backend.call("systools.flushDNS", {});
      showNotice(t("systools:popover.dnsFlushed"));
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.dnsFailed"), "err");
    } finally {
      setDnsBusy(false);
    }
  };

  const handleProbeLatency = async () => {
    setProbeBusy(true);
    try {
      setProbeReport(await env.backend.call("systools.probeLatency", {}));
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.probeFailed"), "err");
    } finally {
      setProbeBusy(false);
    }
  };

  const handleKillPortProcess = async (pid: number) => {
    setKillingPid(pid);
    try {
      await env.backend.call("systools.killProcess", { pid });
      setConfirmKillPid(null);
      showNotice(t("systools:popover.killedPid", { pid }));
      void loadSnapshot(true);
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.killFailed"), "err");
    } finally {
      setKillingPid(null);
    }
  };

  const handleToggleHosts = async (id: string, enabled: boolean) => {
    setHostsBusyId(id);
    try {
      await env.backend.call("systools.toggleHostsProfile", { id, enabled });
      showNotice(t(enabled ? "systools:popover.hostsOn" : "systools:popover.hostsOff"));
      void loadSnapshot(true);
    } catch (err) {
      showNotice(err instanceof Error ? err.message : t("systools:popover.hostsFailed"), "err");
    } finally {
      setHostsBusyId(null);
    }
  };

  const proxyBadge = useMemo(() => {
    if (!snap) return null;
    if (snap.proxy.activeTunName) return <MoteHaloBadge tone="accent">TUN</MoteHaloBadge>;
    if (snap.proxy.enabled) return <MoteHaloBadge tone="warning">{t("systools:popover.proxyBadge")}</MoteHaloBadge>;
    return <MoteHaloBadge tone="success">{t("systools:popover.directBadge")}</MoteHaloBadge>;
  }, [snap, locale]);

  return (
    <div
      data-testid="taskbar-net-popover"
      className="relative flex h-screen w-screen flex-col overflow-hidden select-none"
      style={{ backgroundColor: "var(--motehalo-app-bg)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
    >
      <PopoverPureHeader
        testId="net-popover-header"
        icon={<Activity size={13.5} />}
        title={t("systools:popover.netTitle")}
        badge={proxyBadge}
        refreshing={refreshing}
        onRefresh={() => void loadSnapshot(false)}
        onOpenMainWindow={() => {
          const targetTool = activeTab === "ports" ? "ports" : activeTab === "hosts" ? "hosts" : "taskbar-monitor";
          void env.backend.call("systools.openMainTool", { tool: targetTool }).catch(() => {});
        }}
        onClose={() => window.close()}
      />

      {loading && !snap ? (
        <SysToolsPopoverSkeleton />
      ) : !snap ? (
        <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 p-5 text-center">
          <p className="text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>{t("systools:popover.loadNetEmpty")}</p>
          <button
            type="button"
            onClick={() => void loadSnapshot(false)}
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
            <NetThroughputCard
              snap={snap}
              unit={unit}
              upSeries={upSeries}
              downSeries={downSeries}
              peakMax={Math.max(snap.peakDownBps ?? 0, snap.peakUpBps ?? 0)}
              onToggleUnit={() => void updateTaskbarConfigPatch({ unit: unit === "bytes" ? "bits" : "bytes" })}
              onChangeAdapter={(adapterName) => void updateTaskbarConfigPatch({ adapterName })}
            />
            <NetIdentityAndProxyCard
              snap={snap}
              copiedIp={copiedIp}
              proxyBusy={proxyBusy}
              probeReport={probeReport}
              onCopyIP={() => void handleCopyIP()}
              onToggleProxy={(v) => void handleToggleProxy(v)}
            />
            <NetRadarTabsCard
              activeTab={activeTab}
              onChangeTab={(tab) => { setActiveTab(tab); setConfirmKillPid(null); }}
              activeConns={snap.activeConns}
              totalListeningPorts={snap.listeningPorts.length}
              filteredPorts={filteredPorts}
              portQuery={portQuery}
              onPortQueryChange={setPortQuery}
              confirmKillPid={confirmKillPid}
              killingPid={killingPid}
              onRequestKillPid={setConfirmKillPid}
              onConfirmKillPid={(pid) => void handleKillPortProcess(pid)}
              hostsProfiles={snap.hostsProfiles}
              hostsBusyId={hostsBusyId}
              onToggleHosts={(id, enabled) => void handleToggleHosts(id, enabled)}
            />
          </div>
          <NetPopoverFooterBar
            dnsBusy={dnsBusy}
            probeBusy={probeBusy}
            onFlushDNS={() => void handleFlushDNS()}
            onProbeLatency={() => void handleProbeLatency()}
            onOpenPorts={() => void env.backend.call("systools.openMainTool", { tool: "ports" }).catch(() => {})}
          />
          <PopoverFloatingNotice notice={notice} onDismiss={() => setNotice(null)} testId="net-popover-notice" />
        </>
      )}
    </div>
  );
};
