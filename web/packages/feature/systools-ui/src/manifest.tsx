import React, { Suspense } from "react";
import type {
  DropActionSuggestion,
  FeatureManifest,
} from "@motehalo/core-navigation";
import { SysToolsIcon } from "./SysToolsIcons";

const LazySysToolsPage = React.lazy(() =>
  import("./SysToolsPage").then((m) => ({ default: m.SysToolsPage })),
);
const LazyFileUnlockerWindowApp = React.lazy(() =>
  import("./floating/FileUnlockerWindowApp").then((m) => ({ default: m.FileUnlockerWindowApp })),
);
const LazyTaskbarNetPopover = React.lazy(() =>
  import("./popover/TaskbarNetPopover").then((m) => ({ default: m.TaskbarNetPopover })),
);
const LazyTaskbarPerfPopover = React.lazy(() =>
  import("./popover/TaskbarPerfPopover").then((m) => ({ default: m.TaskbarPerfPopover })),
);

export const SYSTOOLS_ROUTE_ID = "systools";

export const systoolsFeatureManifest: FeatureManifest = {
  id: SYSTOOLS_ROUTE_ID,
  order: 45,
  defaultPinned: true,
  route: {
    id: SYSTOOLS_ROUTE_ID,
    label: "系统工具",
    shortLabel: "系统工具",
    description: "任务栏三联网速状态胶囊、零管理员右键文件解除占用/强制删除、端口透视、Hosts 与 PATH",
    phaseStatus: "live",
    engineCategory: "system",
    keywords: [
      "netspeed",
      "taskbar",
      "unlocker",
      "lockhunter",
      "ports",
      "hosts",
      "path",
      "env",
      "网速",
      "任务栏",
      "解除占用",
      "强制删除",
      "系统工具",
    ],
    pinEligible: true,
    pinPlacement: "bottom",
    fixedSelectable: false,
    visibleInToolbox: true,
  },
  icon: SysToolsIcon,
  renderPage: () => (
    <Suspense fallback={null}>
      <LazySysToolsPage />
    </Suspense>
  ),
  extraViews: {
    "file-unlocker": () => (
      <Suspense fallback={null}>
        <LazyFileUnlockerWindowApp />
      </Suspense>
    ),
    "taskbar-net-popover": () => (
      <Suspense fallback={null}>
        <LazyTaskbarNetPopover />
      </Suspense>
    ),
    "taskbar-perf-popover": () => (
      <Suspense fallback={null}>
        <LazyTaskbarPerfPopover />
      </Suspense>
    ),
  },
  commandEntries: [
    {
      id: "cmd-systools-taskbar",
      label: "系统工具：任务栏网速状态胶囊",
      description: "在 Win11 任务栏展示防更新失效的实时网速、CPU 与内存胶囊",
      category: "系统工具",
      keywords: ["网速", "任务栏", "cpu", "内存", "taskbar", "speed"],
      targetRoute: SYSTOOLS_ROUTE_ID,
      subTab: "taskbar-monitor",
    },
    {
      id: "cmd-systools-unlocker",
      label: "系统工具：文件解除占用与强制删除",
      description: "双引擎扫描文件/文件夹锁定进程，温和释放句柄并支持强制删除",
      category: "系统工具",
      keywords: ["解除占用", "解锁", "删除", "lockhunter", "unlock"],
      targetRoute: SYSTOOLS_ROUTE_ID,
      subTab: "file-unlocker",
    },
    {
      id: "cmd-systools-ports",
      label: "系统工具：端口与进程透视",
      description: "实时查看本机 TCP/UDP 监听端口并安全结束异常进程",
      category: "系统工具",
      keywords: ["端口", "进程", "port", "pid"],
      targetRoute: SYSTOOLS_ROUTE_ID,
      subTab: "ports",
    },
    {
      id: "cmd-systools-hosts",
      label: "系统工具：Hosts 组合方案",
      description: "多方案叠加合成、自动备份与按需 UAC 写入系统 Hosts",
      category: "系统工具",
      keywords: ["hosts", "dns"],
      targetRoute: SYSTOOLS_ROUTE_ID,
      subTab: "hosts",
    },
    {
      id: "cmd-systools-env",
      label: "系统工具：双轨 PATH 环境变量",
      description: "HKCU 用户级与 HKLM 系统级 PATH 隔离诊断与死链清理",
      category: "系统工具",
      keywords: ["path", "env", "环境变量"],
      targetRoute: SYSTOOLS_ROUTE_ID,
      subTab: "env",
    },
  ],
  matchDroppedFiles: (fileNames) => {
    const out: DropActionSuggestion[] = [];
    if (fileNames.length > 0) {
      out.push({
        id: "systools-unlock-file",
        title: `解除文件/文件夹占用或强制删除 (${fileNames.length} 项)`,
        subtitle: "双引擎扫描锁定进程，温和释放句柄并支持回收站或彻底粉碎",
        targetRoute: SYSTOOLS_ROUTE_ID,
        subTab: "file-unlocker",
        badge: "系统工具",
      });
    }
    return out;
  },
};
