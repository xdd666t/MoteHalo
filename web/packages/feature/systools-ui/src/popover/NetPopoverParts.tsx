import "../locales/zh-CN";
import React from "react";
import {
  ArrowDown,
  ArrowUp,
  Cable,
  Check,
  Copy,
  Gauge,
  Loader2,
  Network,
  ShieldCheck,
  Wifi,
  Zap,
} from "lucide-react";
import { MoteHaloSelect, MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { LatencyProbeReport, NetworkRadarSnapshot, TaskbarSpeedUnit } from "../types";
import { formatFileSize, formatSpeed } from "../formatters";
import { MiniSparkline } from "./MiniSparkline";

function latencyToneColor(ok: boolean, ms: number): string {
  if (!ok || ms < 0) return "#DC2626";
  if (ms >= 180) return "#DC2626";
  if (ms >= 70) return "#D97706";
  return "#059669";
}

export const NetThroughputCard: React.FC<{
  readonly snap: NetworkRadarSnapshot;
  readonly unit: TaskbarSpeedUnit;
  readonly upSeries: readonly number[];
  readonly downSeries: readonly number[];
  readonly peakMax: number;
  readonly onToggleUnit: () => void;
  readonly onChangeAdapter: (name: string) => void;
}> = ({ snap, unit, upSeries, downSeries, peakMax, onToggleUnit, onChangeAdapter }) => {
  useAppLocale();
  const selectedAdapter = snap.adapters.find((a) => a.name === snap.adapterName);
  const selectedAdapterTitle = selectedAdapter
    ? `${selectedAdapter.name}${selectedAdapter.speedMbps > 0 ? ` (${selectedAdapter.speedMbps} Mbps)` : ""}`
    : t("systools:popover.autoAggregate");
  return (
  <div
    className="flex flex-col gap-2 rounded-[12px] p-2.5"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)", boxShadow: "var(--motehalo-shadow-card)" }}
  >
    <div className="flex items-center justify-between gap-2">
      <div className="flex items-center gap-3">
        <div className="flex items-center gap-1">
          <ArrowUp size={12.5} style={{ color: "#5B6EE1" }} />
          <span className="font-mono text-[13px] font-semibold tabular-nums">{formatSpeed(snap.latest.uploadBps, unit)}</span>
        </div>
        <div className="flex items-center gap-1">
          <ArrowDown size={12.5} style={{ color: "#0D946A" }} />
          <span className="font-mono text-[13px] font-semibold tabular-nums">{formatSpeed(snap.latest.downloadBps, unit)}</span>
        </div>
      </div>

      <button
        type="button"
        data-testid="net-unit-toggle"
        title={t(unit === "bytes" ? "systools:popover.toggleUnitBytesTitle" : "systools:popover.toggleUnitBitsTitle")}
        aria-label={t(unit === "bytes" ? "systools:popover.toggleUnitBytesTitle" : "systools:popover.toggleUnitBitsTitle")}
        onClick={onToggleUnit}
        className="motehalo-focus-ring inline-flex h-[22px] items-center rounded-[6px] px-1.5 font-mono text-[10px] font-medium cursor-pointer transition-colors hover:opacity-85"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-secondary)" }}
      >
        {unit === "bytes" ? "B/s" : "bps"}
      </button>
    </div>

    <MiniSparkline
      height={62}
      maxFloor={1024}
      maxLabel={peakMax > 0 ? t("systools:popover.peakLabel", { value: formatSpeed(peakMax, unit) }) : undefined}
      series={[
        { id: "down", values: downSeries, stroke: "#0D946A", fillOpacity: 0.2 },
        { id: "up", values: upSeries, stroke: "#5B6EE1", fillOpacity: 0.14 },
      ]}
    />

    <div className="flex items-center justify-between gap-2 text-[10.5px]">
      <span className="truncate font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }} title={t("systools:popover.sessionTrafficTitle")}>
        ↑ {formatFileSize(snap.sessionTxBytes)} · ↓ {formatFileSize(snap.sessionRxBytes)}
      </span>

      <MoteHaloSelect
        compact
        aria-label={t("systools:popover.adapterAria")}
        data-testid="net-adapter-select"
        title={selectedAdapterTitle}
        value={snap.adapterName}
        onValueChange={onChangeAdapter}
        className="h-[22px] w-auto max-w-[144px] rounded-[6px] px-1.5 text-[10.5px]"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-primary)" }}
      >
        <option value="" title={t("systools:popover.autoAggregate")}>{t("systools:popover.autoAggregate")}</option>
        {snap.adapters.map((a) => {
          const fullLabel = `${a.name}${a.speedMbps > 0 ? ` (${a.speedMbps} Mbps)` : ""}`;
          return (
            <option key={a.name} value={a.name} title={fullLabel}>
              {a.name}{a.speedMbps > 0 ? ` (${a.speedMbps}M)` : ""}
            </option>
          );
        })}
      </MoteHaloSelect>
    </div>
  </div>
  );
};

export const NetIdentityAndProxyCard: React.FC<{
  readonly snap: NetworkRadarSnapshot;
  readonly copiedIp: boolean;
  readonly proxyBusy: boolean;
  readonly probeReport: LatencyProbeReport | null;
  readonly onCopyIP: () => void;
  readonly onToggleProxy: (enabled: boolean) => void;
}> = ({ snap, copiedIp, proxyBusy, probeReport, onCopyIP, onToggleProxy }) => {
  useAppLocale();
  return (
  <div
    className="flex flex-col gap-1.5 rounded-[12px] p-2.5"
    style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)", boxShadow: "var(--motehalo-shadow-card)" }}
  >
    <div className="flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-1.5">
        <span style={{ color: "var(--motehalo-text-tertiary)" }}>
          {snap.activeAdapter.isWireless ? <Wifi size={12.5} /> : <Cable size={12.5} />}
        </span>
        <span className="truncate text-[11.5px] font-medium">{snap.activeAdapter.name || t("systools:popover.defaultAdapter")}</span>
        {snap.activeAdapter.speedMbps > 0 && (
          <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {snap.activeAdapter.speedMbps >= 1000 ? `${(snap.activeAdapter.speedMbps / 1000).toFixed(1)}G` : `${snap.activeAdapter.speedMbps}M`}
          </span>
        )}
      </div>

      {snap.activeAdapter.ipv4 ? (
        <button
          type="button"
          data-testid="net-copy-ip"
          onClick={onCopyIP}
          title={t("systools:popover.copyIpTitle")}
          className="motehalo-focus-ring inline-flex h-[22px] shrink-0 items-center gap-1 rounded-[6px] px-1.5 font-mono text-[10.5px] tabular-nums cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ color: copiedIp ? "#059669" : "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
        >
          <span>{snap.activeAdapter.ipv4}</span>
          {copiedIp ? <Check size={10.5} /> : <Copy size={10} />}
        </button>
      ) : (
        <span className="font-mono text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{t("systools:popover.noIpv4")}</span>
      )}
    </div>

    <div className="flex items-center justify-between gap-2 pt-1" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
      <div className="flex min-w-0 items-center gap-1.5 text-[11px]">
        <ShieldCheck
          size={12.5}
          style={{ color: snap.proxy.enabled || snap.proxy.activeTunName ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}
        />
        <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
          {snap.proxy.enabled && snap.proxy.server
            ? t("systools:popover.proxyServer", { server: snap.proxy.server })
            : snap.proxy.activeTunName
              ? t("systools:popover.tunActive", { name: snap.proxy.activeTunName })
              : snap.proxy.server
                ? t("systools:popover.proxyStopped", { server: snap.proxy.server })
                : t("systools:popover.proxyUnconfigured")}
        </span>
      </div>

      {snap.proxy.canToggle && (
        <MoteHaloSwitch checked={snap.proxy.enabled} disabled={proxyBusy} onChange={onToggleProxy} ariaLabel={t("systools:popover.toggleProxyAria")} />
      )}
    </div>

    {probeReport && probeReport.items.length > 0 && (
      <div data-testid="net-latency-strip" className="grid grid-cols-3 gap-1.5 pt-1.5" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        {probeReport.items.map((item) => (
          <div key={item.id} title={item.target} className="flex flex-col items-center rounded-[7px] px-1.5 py-1" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
            <span className="text-[9.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{item.label}</span>
            <span className="font-mono text-[11px] font-semibold tabular-nums" style={{ color: latencyToneColor(item.ok, item.latencyMs) }}>
              {item.ok ? `${item.latencyMs}ms` : item.error || t("systools:popover.timeout")}
            </span>
          </div>
        ))}
      </div>
    )}
  </div>
  );
};

export const NetPopoverFooterBar: React.FC<{
  readonly dnsBusy: boolean;
  readonly probeBusy: boolean;
  readonly onFlushDNS: () => void;
  readonly onProbeLatency: () => void;
  readonly onOpenPorts: () => void;
}> = ({ dnsBusy, probeBusy, onFlushDNS, onProbeLatency, onOpenPorts }) => {
  useAppLocale();
  return (
  <div
    className="grid h-[42px] shrink-0 grid-cols-3 gap-1.5 px-2.5 py-1.5"
    style={{ backgroundColor: "var(--motehalo-surface)", borderTop: "1px solid var(--motehalo-border)" }}
  >
    <button
      type="button"
      data-testid="net-action-flush-dns"
      disabled={dnsBusy}
      onClick={onFlushDNS}
      className="motehalo-focus-ring inline-flex items-center justify-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
      style={{ border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-primary)" }}
    >
      {dnsBusy ? <Loader2 size={11.5} className="animate-spin" /> : <Zap size={11.5} />}
      <span>{t("systools:popover.flushDns")}</span>
    </button>
    <button
      type="button"
      data-testid="net-action-probe-latency"
      disabled={probeBusy}
      onClick={onProbeLatency}
      className="motehalo-focus-ring inline-flex items-center justify-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
      style={{ border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-primary)" }}
    >
      {probeBusy ? <Loader2 size={11.5} className="animate-spin" /> : <Gauge size={11.5} />}
      <span>{t("systools:popover.probeLatency")}</span>
    </button>
    <button
      type="button"
      data-testid="net-action-open-ports"
      onClick={onOpenPorts}
      className="motehalo-focus-ring inline-flex items-center justify-center gap-1 rounded-[8px] text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
      style={{ border: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-primary)" }}
    >
      <Network size={11.5} />
      <span>{t("systools:popover.openPorts")}</span>
    </button>
  </div>
  );
};
