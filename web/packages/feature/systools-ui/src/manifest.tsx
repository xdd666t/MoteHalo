import "./locales/zh-CN";
import React, { Suspense } from "react";
import type {
  DropActionSuggestion,
  FeatureManifest,
} from "@motehalo/core-navigation";
import { t } from "@motehalo/core-i18n";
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
    get label() {
      return t("systools:manifest.label");
    },
    get shortLabel() {
      return t("systools:manifest.shortLabel");
    },
    get description() {
      return t("systools:manifest.description");
    },
    phaseStatus: "live",
    engineCategory: "system",
    // @i18n-ignore: bilingual command palette search keywords
    keywords: ["netspeed", "taskbar", "unlocker", "lockhunter", "ports", "hosts", "path", "env", "网速", "任务栏", "解除占用", "强制删除", "系统工具", "systools"],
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
  get commandEntries() {
    return [
      {
        id: "cmd-systools-taskbar",
        label: t("systools:manifest.cmdTaskbarLabel"),
        description: t("systools:manifest.cmdTaskbarDesc"),
        category: t("systools:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["网络", "网速", "任务栏", "cpu", "内存", "network", "taskbar", "speed", "memory"],
        targetRoute: SYSTOOLS_ROUTE_ID,
        subTab: "taskbar-monitor",
      },
      {
        id: "cmd-systools-unlocker",
        label: t("systools:manifest.cmdUnlockerLabel"),
        description: t("systools:manifest.cmdUnlockerDesc"),
        category: t("systools:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["解除占用", "解锁", "删除", "lockhunter", "unlock", "delete"],
        targetRoute: SYSTOOLS_ROUTE_ID,
        subTab: "file-unlocker",
      },
      {
        id: "cmd-systools-ports",
        label: t("systools:manifest.cmdPortsLabel"),
        description: t("systools:manifest.cmdPortsDesc"),
        category: t("systools:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["端口", "进程", "port", "pid", "process"],
        targetRoute: SYSTOOLS_ROUTE_ID,
        subTab: "ports",
      },
      {
        id: "cmd-systools-hosts",
        label: t("systools:manifest.cmdHostsLabel"),
        description: t("systools:manifest.cmdHostsDesc"),
        category: t("systools:manifest.category"),
        keywords: ["hosts", "dns"],
        targetRoute: SYSTOOLS_ROUTE_ID,
        subTab: "hosts",
      },
      {
        id: "cmd-systools-env",
        label: t("systools:manifest.cmdEnvLabel"),
        description: t("systools:manifest.cmdEnvDesc"),
        category: t("systools:manifest.category"),
        // @i18n-ignore: bilingual command palette search keywords
        keywords: ["path", "env", "环境变量"],
        targetRoute: SYSTOOLS_ROUTE_ID,
        subTab: "env",
      },
    ];
  },
  matchDroppedFiles: (fileNames) => {
    const out: DropActionSuggestion[] = [];
    if (fileNames.length > 0) {
      out.push({
        id: "systools-unlock-file",
        title: t("systools:manifest.dropUnlockTitle", { count: fileNames.length }),
        subtitle: t("systools:manifest.dropUnlockSubtitle"),
        targetRoute: SYSTOOLS_ROUTE_ID,
        subTab: "file-unlocker",
        badge: t("systools:manifest.category"),
      });
    }
    return out;
  },
};
