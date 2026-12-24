import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import {
  clearFeatureManifests,
  getDefaultPinnedRouteIds,
  MainRouteIds,
  registerFeatureManifests,
  type FeatureManifest,
} from "@motehalo/core-navigation";
import { OperationTraceKeys, OperationTraceManager, type TraceBackendTransport } from "@motehalo/core-persistence";
import {
  buildSideNavItems,
  buildSideNavSections,
  createShellStore,
  filterToolboxRoutes,
  formatShellVersion,
  isSidebarHidden,
  isSidebarRail,
  selectSideNavItems,
  selectSideNavSections,
  ShellLayoutSpec,
  ShellSidebarModes,
  SideNavItemStatus,
  sideNavItemTranslationY,
} from "../index";

const StubIcon = () => null;

const TEST_MANIFESTS: readonly FeatureManifest[] = [
  {
    id: "aihub",
    order: 10,
    route: {
      id: "aihub",
      label: "AI 额度与切号",
      shortLabel: "AI 额度",
      description: "配额看板",
      phaseStatus: "live",
      keywords: ["ai", "quota"],
      pinEligible: true,
      fixedSelectable: false,
      visibleInToolbox: true,
    },
    icon: StubIcon,
    renderPage: () => null,
  },
  {
    id: "vision",
    order: 20,
    route: {
      id: "vision",
      label: "视觉 AI",
      shortLabel: "视觉 AI",
      description: "图像处理",
      phaseStatus: "live",
      keywords: ["image", "vision"],
      pinEligible: true,
      fixedSelectable: false,
      visibleInToolbox: true,
    },
    icon: StubIcon,
    renderPage: () => null,
  },
  {
    id: "doc",
    order: 30,
    route: {
      id: "doc",
      label: "文档与 Office 处理",
      shortLabel: "Office",
      description: "PDF 与办公文档",
      phaseStatus: "live",
      keywords: ["pdf", "office"],
      pinEligible: true,
      fixedSelectable: false,
      visibleInToolbox: true,
    },
    icon: StubIcon,
    renderPage: () => null,
  },
  {
    id: "media",
    order: 40,
    route: {
      id: "media",
      label: "音视频转写",
      shortLabel: "音视频",
      description: "FFmpeg 与语音转写",
      phaseStatus: "live",
      keywords: ["video", "audio"],
      pinEligible: true,
      fixedSelectable: false,
      visibleInToolbox: true,
    },
    icon: StubIcon,
    renderPage: () => null,
  },
  {
    id: "systools",
    order: 50,
    route: {
      id: "systools",
      label: "系统工具",
      shortLabel: "系统工具",
      description: "任务栏监控、Hosts 与端口",
      phaseStatus: "live",
      keywords: ["hosts", "port"],
      pinEligible: true,
      pinPlacement: "bottom",
      fixedSelectable: false,
      visibleInToolbox: true,
    },
    icon: StubIcon,
    renderPage: () => null,
  },
  {
    id: "engines",
    order: 60,
    route: {
      id: "engines",
      label: "引擎中心",
      shortLabel: "引擎中心",
      description: "开源引擎管理",
      phaseStatus: "live",
      keywords: ["engine"],
      pinEligible: true,
      fixedSelectable: false,
      visibleInToolbox: true,
    },
    icon: StubIcon,
    renderPage: () => null,
  },
  {
    id: MainRouteIds.settings,
    order: 90,
    defaultPinned: false,
    route: {
      id: MainRouteIds.settings,
      label: "设置",
      shortLabel: "设置",
      description: "外观与备份",
      phaseStatus: "live",
      keywords: ["settings"],
      pinEligible: false,
      fixedSelectable: true,
      visibleInToolbox: false,
    },
    icon: StubIcon,
    renderPage: () => null,
  },
];

function installMemoryLocalStorage() {
  const store = new Map<string, string>();
  const mockStorage: Storage = {
    get length() {
      return store.size;
    },
    clear: () => store.clear(),
    getItem: (key: string) => store.get(key) ?? null,
    key: (index: number) => Array.from(store.keys())[index] ?? null,
    removeItem: (key: string) => {
      store.delete(key);
    },
    setItem: (key: string, value: string) => {
      store.set(key, String(value));
    },
  };
  Object.defineProperty(window, "localStorage", { value: mockStorage, configurable: true });
}

function createTestEnv(): {
  env: AppEnvironment;
  traceSetSpy: ReturnType<typeof vi.spyOn>;
  emit: (topic: string, payload: unknown) => void;
} {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const backend = {
    call: vi.fn(async (method: string) => {
      if (method === "trace.snapshot") return {};
      if (method === "host.windowStatus") {
        return { appVersion: "0.2.0", platformKey: "windows/amd64" };
      }
      return {};
    }),
    subscribe: vi.fn((topic: string, cb: (payload: unknown) => void) => {
      const set = listeners.get(topic) ?? new Set();
      set.add(cb);
      listeners.set(topic, set);
      return () => set.delete(cb);
    }),
    setHttpBaseUrl: vi.fn(),
    startWindowDrag: vi.fn(),
    stageFiles: vi.fn(async () => []),
    registerLocalFiles: vi.fn(async () => []),
  };
  const traceManager = new OperationTraceManager({
    backend: backend as unknown as TraceBackendTransport,
  });
  traceManager.set(OperationTraceKeys.shellPinnedRoutes, "aihub,systools");
  const traceSetSpy = vi.spyOn(traceManager, "set");
  return {
    env: {
      backend,
      traceManager,
    } as unknown as AppEnvironment,
    traceSetSpy,
    emit: (topic: string, payload: unknown) => {
      listeners.get(topic)?.forEach((cb) => cb(payload));
    },
  };
}

describe("ShellLayoutSpec & sideNavItemTranslationY", () => {
  it("computes responsive widths and clamps against viewport minContentWidth", () => {
    expect(ShellLayoutSpec.forWidth(1280).sidebarWidth).toBe(208);
    expect(ShellLayoutSpec.forWidth(1280).compactSidebar).toBe(false);

    expect(ShellLayoutSpec.forWidth(900).sidebarWidth).toBe(178);
    expect(ShellLayoutSpec.forWidth(900).compactSidebar).toBe(true);

    // 700px 视口下 minContentWidth=480 -> 最大侧栏宽 220px
    expect(ShellLayoutSpec.maxSidebarWidthForViewport(700)).toBe(220);
    expect(ShellLayoutSpec.forWidth(700, 320).sidebarWidth).toBe(220);

    // 低于 minSidebarWidth 钳制为 156px
    expect(ShellLayoutSpec.forWidth(1280, 90).sidebarWidth).toBe(156);
    expect(ShellLayoutSpec.forWidth(1280, 170).compactSidebar).toBe(true);
    // 单图标侧边栏模式固定 60px 且 iconOnly=true
    const railSpec = ShellLayoutSpec.forWidth(1280, 260, ShellSidebarModes.rail);
    expect(railSpec.iconOnly).toBe(true);
    expect(railSpec.sidebarWidth).toBe(60);
  });

  it("parses persisted sidebar width and falls back to null on blank/invalid input", () => {
    expect(ShellLayoutSpec.parsePersistedSidebarWidth("")).toBeNull();
    expect(ShellLayoutSpec.parsePersistedSidebarWidth("   ")).toBeNull();
    expect(ShellLayoutSpec.parsePersistedSidebarWidth("NaN")).toBeNull();
    expect(ShellLayoutSpec.parsePersistedSidebarWidth("-20")).toBeNull();
    expect(ShellLayoutSpec.parsePersistedSidebarWidth("248")).toBe(248);
    expect(ShellLayoutSpec.parsePersistedSidebarWidth("999")).toBe(360);
  });

  it("shifts sibling items smoothly during pointer drag", () => {
    const step = 51;
    // 拖拽第 0 项到第 2 项位置
    expect(sideNavItemTranslationY("aihub", "aihub", 0, 2, 102, step, 0)).toBe(102);
    expect(sideNavItemTranslationY("vision", "aihub", 0, 2, 102, step, 1)).toBe(-step);
    expect(sideNavItemTranslationY("doc", "aihub", 0, 2, 102, step, 2)).toBe(-step);
    expect(sideNavItemTranslationY("media", "aihub", 0, 2, 102, step, 3)).toBe(0);

    // 拖拽第 3 项到第 1 项位置
    expect(sideNavItemTranslationY("vision", "media", 3, 1, -100, step, 1)).toBe(step);
    expect(sideNavItemTranslationY("doc", "media", 3, 1, -100, step, 2)).toBe(step);
    expect(sideNavItemTranslationY("aihub", "media", 3, 1, -100, step, 0)).toBe(0);
  });
});

describe("createShellStore sidebar & toolbox orchestration", () => {
  beforeEach(() => {
    installMemoryLocalStorage();
    clearFeatureManifests();
    registerFeatureManifests(TEST_MANIFESTS);
  });

  it("defaults to expanded sidebar with default pinned workshops", () => {
    const { env } = createTestEnv();
    const store = createShellStore(env);

    expect(isSidebarHidden(store.getState())).toBe(false);
    expect(store.getState().sidebarWidth).toBeNull();
    expect(store.getState().pinnedRouteIds).toEqual(["aihub", "systools"]);
    expect(selectSideNavItems(store.getState()).map((i) => i.routeId)).toEqual([
      "aihub",
      "systools",
    ]);

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("previews sidebar width without persisting, commits on release, and resets on double click", () => {
    const { env, traceSetSpy } = createTestEnv();
    const store = createShellStore(env);
    traceSetSpy.mockClear();

    store.getState().previewSidebarWidth(264, 1280);
    expect(store.getState().sidebarWidth).toBe(264);
    expect(traceSetSpy).not.toHaveBeenCalled();

    store.getState().commitSidebarWidth(280, 1280);
    expect(store.getState().sidebarWidth).toBe(280);
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarWidth, "280");

    store.getState().resetSidebarWidth();
    expect(store.getState().sidebarWidth).toBeNull();
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarWidth, "");

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("toggles sidebar hidden state and persists to trace", () => {
    const { env, traceSetSpy } = createTestEnv();
    const store = createShellStore(env);
    traceSetSpy.mockClear();

    store.getState().toggleSidebarHidden();
    expect(isSidebarHidden(store.getState())).toBe(true);
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarHidden, "true");

    store.getState().toggleSidebarHidden();
    expect(isSidebarHidden(store.getState())).toBe(false);
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarHidden, "false");

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("cycles sidebar mode expanded -> rail -> hidden -> expanded and persists to trace", () => {
    const { env, traceSetSpy } = createTestEnv();
    const store = createShellStore(env);
    expect(store.getState().sidebarMode).toBe(ShellSidebarModes.expanded);
    traceSetSpy.mockClear();

    store.getState().cycleSidebarMode();
    expect(store.getState().sidebarMode).toBe(ShellSidebarModes.rail);
    expect(isSidebarRail(store.getState())).toBe(true);
    expect(isSidebarHidden(store.getState())).toBe(false);
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarMode, "rail");

    store.getState().cycleSidebarMode();
    expect(store.getState().sidebarMode).toBe(ShellSidebarModes.hidden);
    expect(isSidebarHidden(store.getState())).toBe(true);
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarMode, "hidden");
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarHidden, "true");

    store.getState().cycleSidebarMode();
    expect(store.getState().sidebarMode).toBe(ShellSidebarModes.expanded);
    expect(traceSetSpy).toHaveBeenCalledWith(OperationTraceKeys.shellSidebarMode, "expanded");

    // 持久化单图标模式后重载恢复仍保持 rail，且 doc 导航短名为 Office
    store.getState().pinRoute("doc");
    store.getState().setSidebarMode(ShellSidebarModes.rail);
    const storeRestored = createShellStore(env);
    expect(storeRestored.getState().sidebarMode).toBe(ShellSidebarModes.rail);
    expect(selectSideNavItems(storeRestored.getState()).find((i) => i.routeId === "doc")?.label).toBe(
      "Office",
    );

    store.dispose?.();
    storeRestored.dispose?.();
    env.traceManager.dispose();
  });

  it("reorders pinned workshops and persists the new sequence", () => {
    const { env } = createTestEnv();
    const store = createShellStore(env);
    store.getState().pinRoute("vision");
    store.getState().pinRoute("doc");
    store.getState().pinRoute("media");
    store.getState().pinRoute("engines");

    // 将 index 0 (aihub) 拖到 index 2 (vision) 之后 -> newIndex = 3；systools 固定在底部工具区不参与上方排序
    store.getState().moveVisiblePinnedRoute(0, 3);
    expect(store.getState().pinnedRouteIds).toEqual([
      "vision",
      "doc",
      "aihub",
      "media",
      "engines",
      "systools",
    ]);
    expect(env.traceManager.get(OperationTraceKeys.shellPinnedRoutes)).toBe(
      "vision,doc,aihub,media,engines,systools",
    );

    const sections = selectSideNavSections(store.getState());
    expect(sections.mainItems.map((i) => i.routeId)).toEqual([
      "vision",
      "doc",
      "aihub",
      "media",
      "engines",
    ]);
    expect(sections.bottomUtilityItems).toEqual([
      expect.objectContaining({
        routeId: "systools",
        status: SideNavItemStatus.Pinned,
        removable: true,
        showDragHandle: true,
      }),
    ]);

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("unpins active route with graceful fallback to toolbox and shows transient entry when reopened", () => {
    const { env } = createTestEnv();
    const store = createShellStore(env);

    store.getState().pinRoute("doc");
    store.getState().navigate("doc");
    expect(store.getState().activeRoute).toBe("doc");

    store.getState().unpinRoute("doc");
    expect(store.getState().pinnedRouteIds).not.toContain("doc");
    expect(store.getState().activeRoute).toBe(MainRouteIds.toolbox);

    // 从百宝箱或命令面板打开未固定功能 -> 侧边栏临时呈现，但不污染已固定列表
    store.getState().navigate("doc");
    expect(store.getState().activeRoute).toBe("doc");
    expect(store.getState().pinnedRouteIds).not.toContain("doc");
    const items = buildSideNavItems(
      store.getState().pinnedRouteIds,
      store.getState().activeRoute,
    );
    const transient = items.find((i) => i.routeId === "doc");
    expect(transient?.status).toBe(SideNavItemStatus.TransientSelected);
    expect(transient?.removable).toBe(false);
    expect(transient?.showDragHandle).toBe(false);

    // 重新固定回侧边栏
    store.getState().pinRoute("doc");
    expect(store.getState().pinnedRouteIds).toContain("doc");
    const pinnedItem = selectSideNavItems(store.getState()).find((i) => i.routeId === "doc");
    expect(pinnedItem?.status).toBe(SideNavItemStatus.Pinned);

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("supports unpinning all workshops and restoring empty state accurately", () => {
    const { env } = createTestEnv();
    const store = createShellStore(env);

    for (const id of [...getDefaultPinnedRouteIds()]) {
      store.getState().unpinRoute(id);
    }
    expect(store.getState().pinnedRouteIds).toEqual([]);
    expect(env.traceManager.get(OperationTraceKeys.shellPinnedRoutes)).toBe("__empty__");

    // 模拟重载恢复仍为空固定列表（不退回默认全固定）
    const store2 = createShellStore(env);
    expect(store2.getState().pinnedRouteIds).toEqual([]);

    store.dispose?.();
    store2.dispose?.();
    env.traceManager.dispose();
  });

  it("live-syncs pinnedRouteIds when receiving trace.updated SSE for shell.pinned_routes", () => {
    const { env, emit } = createTestEnv();
    const store = createShellStore(env);
    expect(store.getState().pinnedRouteIds).toEqual(["aihub", "systools"]);

    emit("trace.updated", {
      updates: {
        [OperationTraceKeys.shellPinnedRoutes]: "doc,aihub,systools",
      },
    });
    expect(store.getState().pinnedRouteIds).toEqual(["doc", "aihub", "systools"]);

    // 即使在持久化列表里 systools 排在最前，侧边栏分区仍将其锚定于底部工具区且排在临时选中项之后
    emit("trace.updated", {
      updates: {
        [OperationTraceKeys.shellPinnedRoutes]: "systools,aihub",
      },
    });
    expect(store.getState().pinnedRouteIds).toEqual(["aihub", "systools"]);
    store.getState().navigate("doc");
    const sectionsWithTransient = buildSideNavSections(
      store.getState().pinnedRouteIds,
      store.getState().activeRoute,
    );
    expect(sectionsWithTransient.mainItems.map((i) => i.routeId)).toEqual(["aihub", "doc"]);
    expect(sectionsWithTransient.bottomUtilityItems.map((i) => i.routeId)).toEqual(["systools"]);

    // 支持移除系统工具，移除后从底部工具区消失；未固定时从百宝箱打开则仅作为底部临时项出现
    store.getState().unpinRoute("systools");
    expect(store.getState().pinnedRouteIds).toEqual(["aihub"]);
    expect(selectSideNavSections(store.getState()).bottomUtilityItems).toEqual([]);
    store.getState().navigate("systools");
    const transientSysTools = selectSideNavSections(store.getState());
    expect(transientSysTools.mainItems.map((i) => i.routeId)).toEqual(["aihub"]);
    expect(transientSysTools.bottomUtilityItems).toEqual([
      expect.objectContaining({
        routeId: "systools",
        status: SideNavItemStatus.TransientSelected,
        removable: false,
        showDragHandle: false,
      }),
    ]);

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("filters toolbox routes by Chinese text, keywords, and pinyin initials", () => {
    expect(filterToolboxRoutes("").length).toBe(6);
    expect(filterToolboxRoutes("pdf").map((r) => r.id)).toEqual(["doc"]);
    expect(filterToolboxRoutes("yqzx").map((r) => r.id)).toEqual(["engines"]);
    expect(filterToolboxRoutes("音视频").map((r) => r.id)).toEqual(["media"]);
    expect(filterToolboxRoutes("不存在的功能名")).toEqual([]);
  });

  it("reorders bottom utility routes independently below the divider without moving main items", () => {
    registerFeatureManifests([
      {
        id: "freebies",
        order: 55,
        route: {
          id: "freebies",
          label: "羊毛雷达",
          shortLabel: "羊毛雷达",
          description: "羊毛与签到",
          phaseStatus: "live",
          keywords: ["freebies"],
          pinEligible: true,
          pinPlacement: "bottom",
          fixedSelectable: false,
          visibleInToolbox: true,
        },
        icon: StubIcon,
        renderPage: () => null,
      },
    ]);

    const { env } = createTestEnv();
    const store = createShellStore(env);
    store.getState().pinRoute("vision");
    store.getState().pinRoute("freebies");

    expect(selectSideNavSections(store.getState()).bottomUtilityItems.map((i) => i.routeId)).toEqual([
      "systools",
      "freebies",
    ]);

    // 将底部第 2 项 freebies (index 1) 拖到第 1 项 systools (index 0) 之前
    store.getState().moveVisibleBottomPinnedRoute(1, 0);
    expect(store.getState().pinnedRouteIds).toEqual([
      "aihub",
      "vision",
      "freebies",
      "systools",
    ]);
    expect(selectSideNavSections(store.getState()).mainItems.map((i) => i.routeId)).toEqual([
      "aihub",
      "vision",
    ]);
    expect(selectSideNavSections(store.getState()).bottomUtilityItems.map((i) => i.routeId)).toEqual([
      "freebies",
      "systools",
    ]);
    expect(env.traceManager.get(OperationTraceKeys.shellPinnedRoutes)).toBe(
      "aihub,vision,freebies,systools",
    );

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("syncs windowMaximized from host.windowStatus, host.maximizeWindow, and host.windowState events", async () => {
    const { env, emit } = createTestEnv();
    (env.backend.call as ReturnType<typeof vi.fn>).mockImplementation(async (method: string) => {
      if (method === "trace.snapshot") return {};
      if (method === "host.windowStatus") {
        return { appVersion: "0.2.0", platformKey: "windows/amd64", maximized: true };
      }
      if (method === "host.maximizeWindow") {
        return { ok: true, maximized: false };
      }
      return {};
    });

    const store = createShellStore(env);
    await vi.waitFor(() => {
      expect(store.getState().windowMaximized).toBe(true);
    });

    store.getState().maximizeWindow();
    await vi.waitFor(() => {
      expect(store.getState().windowMaximized).toBe(false);
    });

    emit("host.windowState", { maximized: true });
    expect(store.getState().windowMaximized).toBe(true);

    emit("host.windowState", { maximized: false });
    expect(store.getState().windowMaximized).toBe(false);

    store.dispose?.();
    env.traceManager.dispose();
  });

  it("formats empty app version as dash placeholder instead of stale V0.1.0", () => {
    expect(formatShellVersion("")).toBe("—");
    expect(formatShellVersion("   ")).toBe("—");
    expect(formatShellVersion("v0.2.68")).toBe("V0.2.68");
  });
});
