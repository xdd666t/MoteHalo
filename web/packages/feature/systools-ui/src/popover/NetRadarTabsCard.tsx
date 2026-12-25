import "../locales/zh-CN";
import React from "react";
import { Globe, Search, X } from "lucide-react";
import { MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type {
  HostsProfileSummary,
  ProcessConnSummary,
  RadarPortEntry,
} from "../types";

export type NetTabId = "conns" | "ports" | "hosts";

export interface NetRadarTabsCardProps {
  readonly activeTab: NetTabId;
  readonly onChangeTab: (tab: NetTabId) => void;
  readonly activeConns: readonly ProcessConnSummary[];
  readonly totalListeningPorts: number;
  readonly filteredPorts: readonly RadarPortEntry[];
  readonly portQuery: string;
  readonly onPortQueryChange: (q: string) => void;
  readonly confirmKillPid: number | null;
  readonly killingPid: number | null;
  readonly onRequestKillPid: (pid: number | null) => void;
  readonly onConfirmKillPid: (pid: number) => void;
  readonly hostsProfiles: readonly HostsProfileSummary[];
  readonly hostsBusyId: string | null;
  readonly onToggleHosts: (id: string, enabled: boolean) => void;
}

export const NetRadarTabsCard: React.FC<NetRadarTabsCardProps> = ({
  activeTab,
  onChangeTab,
  activeConns,
  totalListeningPorts,
  filteredPorts,
  portQuery,
  onPortQueryChange,
  confirmKillPid,
  killingPid,
  onRequestKillPid,
  onConfirmKillPid,
  hostsProfiles,
  hostsBusyId,
  onToggleHosts,
}) => {
  useAppLocale();
  const hasHosts = hostsProfiles.length > 0;
  const tabs: ReadonlyArray<{ id: NetTabId; label: string }> = [
    { id: "conns", label: t("systools:popover.tabConns", { count: activeConns.length }) },
    { id: "ports", label: t("systools:popover.tabPorts", { count: totalListeningPorts }) },
    ...(hasHosts ? [{ id: "hosts" as const, label: t("systools:popover.tabHosts", { count: hostsProfiles.length }) }] : []),
  ];

  return (
    <div
      className="flex flex-col gap-2 rounded-[12px] p-2.5"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <div
          className="inline-flex items-center gap-0.5 rounded-[8px] p-[2px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          {tabs.map((tab) => {
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                data-testid={`net-tab-${tab.id}`}
                onClick={() => onChangeTab(tab.id)}
                className="h-[22px] rounded-[6px] px-2 text-[10.5px] cursor-pointer transition-colors"
                style={{
                  backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  fontWeight: active ? 600 : 500,
                }}
              >
                {tab.label}
              </button>
            );
          })}
        </div>
      </div>

      {activeTab === "conns" && (
        <div className="flex flex-col gap-1">
          {activeConns.length === 0 ? (
            <div
              className="rounded-[8px] py-3 text-center text-[11px]"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              {t("systools:popover.noConns")}
            </div>
          ) : (
            activeConns.slice(0, 8).map((c) => (
              <div
                key={`${c.processName}-${c.samplePid}`}
                className="flex h-[30px] items-center justify-between gap-2 rounded-[8px] px-2"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
              >
                <div className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate text-[11.5px] font-medium">{c.processName}</span>
                  <span
                    className="truncate font-mono text-[9.5px]"
                    style={{ color: "var(--motehalo-text-tertiary)" }}
                  >
                    {c.remoteHint}
                  </span>
                </div>
                <span
                  className="shrink-0 rounded-full px-1.5 py-[1px] font-mono text-[10px] font-semibold tabular-nums"
                  style={{
                    backgroundColor: "var(--motehalo-accent-soft)",
                    color: "var(--motehalo-accent-text)",
                  }}
                >
                  {t("systools:popover.connsCount", { count: c.count })}
                </span>
              </div>
            ))
          )}
        </div>
      )}

      {activeTab === "ports" && (
        <div className="flex flex-col gap-1.5">
          <div
            className="flex h-7 items-center gap-1.5 rounded-[8px] px-2"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            <Search size={11.5} style={{ color: "var(--motehalo-text-tertiary)" }} />
            <input
              type="text"
              data-testid="net-port-filter"
              value={portQuery}
              onChange={(e) => onPortQueryChange(e.target.value)}
              placeholder={t("systools:popover.portFilterPlaceholder")}
              className="min-w-0 flex-1 bg-transparent text-[11px] outline-none"
              style={{ color: "var(--motehalo-text-primary)" }}
            />
            {portQuery && (
              <button
                type="button"
                onClick={() => onPortQueryChange("")}
                className="cursor-pointer opacity-70 hover:opacity-100"
              >
                <X size={11} />
              </button>
            )}
          </div>

          {filteredPorts.length === 0 ? (
            <div
              className="rounded-[8px] py-3 text-center text-[11px]"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              {t(portQuery ? "systools:popover.noPortsMatch" : "systools:popover.noPorts")}
            </div>
          ) : (
            <div className="flex flex-col gap-1">
              {filteredPorts.map((p) => {
                const confirming = confirmKillPid === p.pid;
                const busy = killingPid === p.pid;
                return (
                  <div
                    key={`${p.protocol}:${p.port}:${p.pid}`}
                    data-testid={`net-port-row-${p.port}`}
                    className="flex h-[32px] items-center justify-between gap-1.5 rounded-[8px] px-2"
                    style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
                  >
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span
                        className="shrink-0 rounded px-1 py-[0.5px] font-mono text-[10.5px] font-semibold tabular-nums"
                        style={{
                          backgroundColor: "var(--motehalo-surface)",
                          border: "1px solid var(--motehalo-border)",
                          color: "var(--motehalo-accent-text)",
                        }}
                      >
                        :{p.port}
                      </span>
                      <span className="truncate text-[11px] font-medium">{p.processName}</span>
                      <span
                        className="shrink-0 font-mono text-[9.5px] tabular-nums"
                        style={{ color: "var(--motehalo-text-tertiary)" }}
                      >
                        {p.pid}
                      </span>
                    </div>

                    {confirming ? (
                      <div className="flex shrink-0 items-center gap-1">
                        <button
                          type="button"
                          data-testid={`net-port-confirm-kill-${p.pid}`}
                          disabled={busy}
                          onClick={() => onConfirmKillPid(p.pid)}
                          className="h-[20px] rounded px-1.5 text-[10px] font-semibold cursor-pointer"
                          style={{ backgroundColor: "#DC2626", color: "#FFFFFF" }}
                        >
                          {busy ? "..." : t("systools:popover.kill")}
                        </button>
                        <button
                          type="button"
                          onClick={() => onRequestKillPid(null)}
                          className="h-[20px] rounded px-1 text-[10px] cursor-pointer"
                          style={{ color: "var(--motehalo-text-secondary)" }}
                        >
                          {t("systools:popover.cancel")}
                        </button>
                      </div>
                    ) : (
                      <button
                        type="button"
                        data-testid={`net-port-kill-${p.pid}`}
                        title={t("systools:popover.killTitle", { name: p.processName, pid: p.pid })}
                        onClick={() => onRequestKillPid(p.pid)}
                        className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded cursor-pointer transition-colors hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger)]"
                        style={{ color: "var(--motehalo-text-tertiary)" }}
                      >
                        <X size={11.5} />
                      </button>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {activeTab === "hosts" && hasHosts && (
        <div className="flex flex-col gap-1">
          {hostsProfiles.map((hp) => (
            <div
              key={hp.id}
              className="flex h-[32px] items-center justify-between gap-2 rounded-[8px] px-2"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
            >
              <div className="flex min-w-0 items-center gap-1.5">
                <Globe size={11.5} style={{ color: "var(--motehalo-text-tertiary)" }} />
                <span className="truncate text-[11.5px] font-medium">{hp.name}</span>
                <span
                  className="shrink-0 font-mono text-[9.5px]"
                  style={{ color: "var(--motehalo-text-tertiary)" }}
                >
                  {hp.entryCount === 1
                    ? t("systools:popover.entriesCountOne")
                    : t("systools:popover.entriesCount", { count: hp.entryCount })}
                </span>
              </div>
              <MoteHaloSwitch
                checked={hp.enabled}
                disabled={hostsBusyId === hp.id}
                onChange={(v) => onToggleHosts(hp.id, v)}
                ariaLabel={t("systools:popover.toggleHostsAria", { name: hp.name })}
              />
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
