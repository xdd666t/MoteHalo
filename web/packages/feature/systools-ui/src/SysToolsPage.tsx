import "./locales/zh-CN";
import React, { useEffect, useMemo, useState } from "react";
import { useAppEnvironment, useRpcQuery, useTraceState } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, SplitWorkbenchLayout } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { useMoteHaloNavigation } from "@motehalo/core-navigation";
import { SysToolsTraceKeys } from "./generated/traceKeys";
import {
  EnvPathIcon,
  FileUnlockerIcon,
  HostsRouteIcon,
  PortsRadarIcon,
  TaskbarMonitorIcon,
} from "./SysToolsIcons";
import { FileUnlockerStudio } from "./studios/FileUnlockerStudio";
import { EnvVaultPanel, HostsPanel, PortsPanel } from "./studios/PortsHostsEnvPanels";
import { TaskbarMonitorStudio } from "./studios/TaskbarMonitorStudio";

type SysToolsItemId = "taskbar-monitor" | "file-unlocker" | "ports" | "hosts" | "env";

const VALID_TOOLS = new Set<SysToolsItemId>([
  "taskbar-monitor",
  "file-unlocker",
  "ports",
  "hosts",
  "env",
]);

const normalizeTool = (raw: string): SysToolsItemId =>
  VALID_TOOLS.has(raw as SysToolsItemId) ? (raw as SysToolsItemId) : "taskbar-monitor";

const TOOL_GROUPS: readonly {
  readonly titleKey: string;
  readonly items: readonly { id: SysToolsItemId; labelKey: string; mobileLabelKey?: string; icon: React.ReactNode }[];
}[] = [
  {
    titleKey: "systools:page.groupDesktop",
    items: [
      { id: "taskbar-monitor", labelKey: "systools:page.navTaskbar", icon: <TaskbarMonitorIcon size={15} /> },
      { id: "file-unlocker", labelKey: "systools:page.navUnlocker", mobileLabelKey: "systools:page.navUnlockerMobile", icon: <FileUnlockerIcon size={15} /> },
    ],
  },
  {
    titleKey: "systools:page.groupOps",
    items: [
      { id: "ports", labelKey: "systools:page.navPorts", mobileLabelKey: "systools:page.navPortsMobile", icon: <PortsRadarIcon size={15} /> },
      { id: "hosts", labelKey: "systools:page.navHosts", mobileLabelKey: "systools:page.navHostsMobile", icon: <HostsRouteIcon size={15} /> },
      { id: "env", labelKey: "systools:page.navEnv", mobileLabelKey: "systools:page.navEnvMobile", icon: <EnvPathIcon size={15} /> },
    ],
  },
];

const EMPTY_HOST_PARAMS = {} as const;

export const SysToolsPage: React.FC = () => {
  const locale = useAppLocale();
  const env = useAppEnvironment();
  const nav = useMoteHaloNavigation();
  const [tool, setTool] = useTraceState<SysToolsItemId>(SysToolsTraceKeys.systoolsActiveTool, normalizeTool);
  // @ephemeral-state: 拖拽投递到文件解除占用的瞬态路径参数
  const [relayedUnlockPath, setRelayedUnlockPath] = useState<string | undefined>(undefined);
  const hostStatusQuery = useRpcQuery("host.windowStatus", EMPTY_HOST_PARAMS, {
    staleTime: 60_000,
  });
  const hostStatus = hostStatusQuery.data;
  const hostOS = (hostStatus?.os || hostStatus?.platformKey?.split("/")[0] || "windows").toLowerCase();
  const supportsFileUnlocker = hostStatus?.capabilities
    ? Boolean(hostStatus.capabilities.fileUnlocker)
    : hostOS === "windows";

  const visibleGroups = useMemo(() => {
    const monitorLabel = t(
      hostOS === "darwin"
        ? "systools:page.navMenuBar"
        : hostOS === "linux"
          ? "systools:page.navFloatingTray"
          : "systools:page.navTaskbar",
    );
    return TOOL_GROUPS.map((group) => ({
      title: t(group.titleKey),
      items: group.items
        .filter((item) => supportsFileUnlocker || item.id !== "file-unlocker")
        .map((item) => ({
          ...item,
          label: item.id === "taskbar-monitor" ? monitorLabel : t(item.labelKey),
          mobileLabel: item.id === "taskbar-monitor"
            ? monitorLabel
            : t(item.mobileLabelKey ?? item.labelKey),
        })),
    })).filter((group) => group.items.length > 0);
  }, [hostOS, supportsFileUnlocker, locale]);

  useEffect(() => {
    if (!supportsFileUnlocker && tool === "file-unlocker") {
      setTool("taskbar-monitor");
    }
  }, [supportsFileUnlocker, tool, setTool]);

  useEffect(() => {
    const unsub = env.backend.subscribe("systools.navigateTool", (payload) => {
      if (payload?.tool && VALID_TOOLS.has(payload.tool as SysToolsItemId)) {
        setTool(payload.tool as SysToolsItemId);
      }
    });
    return () => unsub();
  }, [env, setTool]);

  useEffect(() => {
    const relay = nav.consumeRelay("systools");
    if (!relay) return;
    if (relay.files[0]?.path) {
      setRelayedUnlockPath(relay.files[0].path);
    }
    const sub = relay.subTab ?? "";
    if (sub === "taskbar-monitor") setTool("taskbar-monitor");
    else if (sub === "file-unlocker") setTool("file-unlocker");
    else if (sub === "ports") setTool("ports");
    else if (sub === "hosts") setTool("hosts");
    else if (sub === "env") setTool("env");
    else if (relay.files[0]?.path) setTool("file-unlocker");
  }, [nav, nav.pendingRelay, setTool]);

  return (
    <SplitWorkbenchLayout
      sidebarWidthClass="w-[200px]"
      header={
        <>
          <div className="flex items-center gap-2 text-xs font-semibold">
            <span>{t("systools:page.title")}</span>
            <MoteHaloBadge tone="accent">{t("systools:page.badge")}</MoteHaloBadge>
          </div>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t(
              supportsFileUnlocker
                ? "systools:page.summaryWin"
                : hostOS === "darwin"
                  ? "systools:page.summaryMac"
                  : "systools:page.summaryLinux",
            )}
          </span>
        </>
      }
      mobileNav={visibleGroups.flatMap((group) => group.items).map((item) => {
        const active = tool === item.id;
        return (
          <button
            key={item.id}
            type="button"
            data-testid={`systools-mobile-item-${item.id}`}
            title={item.label}
            onClick={() => setTool(item.id)}
            className="motehalo-focus-ring inline-flex h-7 shrink-0 items-center gap-1 rounded-[8px] px-2 text-[11.5px] font-medium whitespace-nowrap cursor-pointer transition-colors"
            style={{
              backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            }}
          >
            <span className="shrink-0">{item.icon}</span>
            <span>{item.mobileLabel}</span>
          </button>
        );
      })}
      sidebar={
        <div className="flex flex-col gap-3.5 p-2.5">
          {visibleGroups.map((group) => (
            <div key={group.title} className="flex flex-col gap-0.5">
              <span
                className="px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider"
                style={{ color: "var(--motehalo-text-tertiary)" }}
              >
                {group.title}
              </span>
              {group.items.map((item) => {
                const active = tool === item.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    data-testid={`systools-item-${item.id}`}
                    onClick={() => setTool(item.id)}
                    className="motehalo-focus-ring flex h-8 items-center gap-2 rounded-[9px] px-2.5 text-xs font-medium cursor-pointer transition-colors"
                    style={{
                      backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
                      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    }}
                  >
                    <span className="shrink-0">{item.icon}</span>
                    <span className="truncate">{item.label}</span>
                  </button>
                );
              })}
            </div>
          ))}
        </div>
      }
    >
      {tool === "taskbar-monitor" && <TaskbarMonitorStudio />}
      {tool === "file-unlocker" && supportsFileUnlocker && <FileUnlockerStudio initialPath={relayedUnlockPath} />}
      {tool === "ports" && <PortsPanel />}
      {tool === "hosts" && <HostsPanel />}
      {tool === "env" && <EnvVaultPanel />}
    </SplitWorkbenchLayout>
  );
};
