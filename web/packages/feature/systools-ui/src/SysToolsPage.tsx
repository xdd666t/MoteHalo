import React, { useEffect, useMemo, useState } from "react";
import { useAppEnvironment, useRpcQuery, useTraceState } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, SplitWorkbenchLayout } from "@motehalo/core-design-system";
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
  readonly title: string;
  readonly items: readonly { id: SysToolsItemId; label: string; icon: React.ReactNode }[];
}[] = [
  {
    title: "桌面增强",
    items: [
      { id: "taskbar-monitor", label: "任务栏监控", icon: <TaskbarMonitorIcon size={15} /> },
      { id: "file-unlocker", label: "文件解除占用", icon: <FileUnlockerIcon size={15} /> },
    ],
  },
  {
    title: "系统运维",
    items: [
      { id: "ports", label: "端口与进程透视", icon: <PortsRadarIcon size={15} /> },
      { id: "hosts", label: "Hosts 组合方案", icon: <HostsRouteIcon size={15} /> },
      { id: "env", label: "双轨 PATH 环境", icon: <EnvPathIcon size={15} /> },
    ],
  },
];

const EMPTY_HOST_PARAMS = {} as const;

export const SysToolsPage: React.FC = () => {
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
    const monitorLabel =
      hostOS === "darwin" ? "菜单栏监控" : hostOS === "linux" ? "悬浮监控与托盘" : "任务栏监控";
    return TOOL_GROUPS.map((group) => ({
      ...group,
      items: group.items
        .filter((item) => supportsFileUnlocker || item.id !== "file-unlocker")
        .map((item) => (item.id === "taskbar-monitor" ? { ...item, label: monitorLabel } : item)),
    })).filter((group) => group.items.length > 0);
  }, [hostOS, supportsFileUnlocker]);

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
            <span>系统工具</span>
            <MoteHaloBadge tone="accent">原生桌面增强 · 零管理员优先</MoteHaloBadge>
          </div>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {supportsFileUnlocker
              ? "任务栏三联胶囊 · 右键解除占用 · 端口 / Hosts / PATH"
              : hostOS === "darwin"
                ? "顶部菜单栏实时监控 · 端口 / Hosts / PATH"
                : "托盘悬浮监控卡片 · 端口 / Hosts / PATH"}
          </span>
        </>
      }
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
                      color: active ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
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
