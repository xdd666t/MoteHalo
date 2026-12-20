import type React from "react";
import { classifyFileExt } from "@motehalo/core-foundation";
import { t } from "@motehalo/core-i18n";
import "./locales/zh-CN";

export type MainRouteId = string;

export const MainRouteIds = {
  toolbox: "toolbox",
  settings: "settings",
} as const;

export interface RouteMeta {
  readonly id: MainRouteId;
  readonly label: string;
  readonly shortLabel: string;
  readonly description: string;
  readonly phaseStatus: "live" | "roadmap";
  readonly engineCategory?: string;
  readonly sourceModuleId?: string;
  readonly sourceBadge?: string;
  readonly keywords: readonly string[];
  readonly pinEligible: boolean;
  readonly pinPlacement?: "main" | "bottom";
  readonly fixedSelectable: boolean;
  readonly visibleInToolbox: boolean;
}

export interface DropActionSuggestion {
  readonly id: string;
  readonly title: string;
  readonly subtitle: string;
  readonly targetRoute: MainRouteId;
  readonly subTab?: string;
  readonly engineId?: string;
  readonly badge: string;
}

export interface FileKindCounts {
  readonly image: number;
  readonly doc: number;
  readonly media: number;
  readonly archive: number;
  readonly total: number;
}

export interface FeatureCommandEntry {
  readonly id: string;
  readonly label: string;
  readonly shortLabel?: string;
  readonly description: string;
  readonly category: string;
  readonly keywords: readonly string[];
  readonly targetRoute: MainRouteId;
  readonly subTab?: string;
}

export interface FeatureManifest {
  readonly id: MainRouteId;
  readonly route: RouteMeta;
  readonly defaultPinned?: boolean;
  readonly order?: number;
  readonly icon: React.ComponentType<{ readonly size?: number; readonly strokeWidth?: number }>;
  readonly renderPage: () => React.ReactNode;
  readonly extraViews?: Readonly<Record<string, () => React.ReactNode>>;
  readonly commandEntries?: readonly FeatureCommandEntry[];
  readonly matchDroppedFiles?: (
    fileNames: readonly string[],
    counts: FileKindCounts,
  ) => readonly DropActionSuggestion[];
}

export const BuiltInToolboxRouteMeta: RouteMeta = {
  id: MainRouteIds.toolbox,
  get label() {
    return t("navigation:toolbox.label");
  },
  get shortLabel() {
    return t("navigation:toolbox.shortLabel");
  },
  get description() {
    return t("navigation:toolbox.description");
  },
  phaseStatus: "live",
  // @i18n-ignore: bilingual search keywords for command palette
  keywords: ["toolbox", "all", "feature", "pin", "百宝箱", "全部功能", "侧边栏", "固定"],
  pinEligible: false,
  fixedSelectable: true,
  visibleInToolbox: false,
};

export interface ToolboxExtensionSection {
  readonly id: string;
  readonly order?: number;
  readonly render: () => React.ReactNode;
}

const manifestMap = new Map<MainRouteId, FeatureManifest>();
let orderedManifests: FeatureManifest[] = [];
const toolboxExtensionMap = new Map<string, ToolboxExtensionSection>();
let orderedToolboxExtensions: ToolboxExtensionSection[] = [];
let registryRevision = 0;
const registryListeners = new Set<() => void>();
const purgeListeners = new Set<(routeIds: readonly MainRouteId[]) => void>();

function emitRegistryChange(): void {
  registryRevision += 1;
  for (const listener of registryListeners) {
    listener();
  }
}

export function subscribeFeatureManifests(listener: () => void): () => void {
  registryListeners.add(listener);
  return () => {
    registryListeners.delete(listener);
  };
}

export function subscribePurgedFeatureRoutes(
  listener: (routeIds: readonly MainRouteId[]) => void,
): () => void {
  purgeListeners.add(listener);
  return () => {
    purgeListeners.delete(listener);
  };
}

export function getFeatureRegistryRevision(): number {
  return registryRevision;
}

/**
 * 在应用装配根（desktop-app）、运行期扩展桥或单测中注册功能模块清单。
 * 重复注册同 ID 清单时原地替换，按 order 升序保持稳定展示顺序。
 */
export function registerFeatureManifests(manifests: readonly FeatureManifest[]): void {
  if (manifests.length === 0) return;
  for (const manifest of manifests) {
    manifestMap.set(manifest.id, manifest);
  }
  orderedManifests = Array.from(manifestMap.values()).sort(
    (a, b) => (a.order ?? 100) - (b.order ?? 100),
  );
  emitRegistryChange();
}

/**
 * 运行期卸载动态挂载的功能节点（卸载时即时移除其侧栏、百宝箱、命令面板与拖拽规则）。
 */
export function unregisterFeatureManifests(
  ids: readonly MainRouteId[],
  opts?: { readonly purgePinned?: boolean },
): void {
  if (ids.length === 0) return;
  const removed: MainRouteId[] = [];
  for (const id of ids) {
    const existing = manifestMap.get(id);
    if (!existing) continue;
    manifestMap.delete(id);
    removed.push(id);
  }
  if (removed.length > 0) {
    orderedManifests = Array.from(manifestMap.values()).sort(
      (a, b) => (a.order ?? 100) - (b.order ?? 100),
    );
    emitRegistryChange();
  }
  if (opts?.purgePinned && ids.length > 0) {
    for (const fn of purgeListeners) {
      fn(ids);
    }
  }
}

export function registerToolboxExtensions(sections: readonly ToolboxExtensionSection[]): void {
  if (sections.length === 0) return;
  for (const s of sections) {
    toolboxExtensionMap.set(s.id, s);
  }
  orderedToolboxExtensions = Array.from(toolboxExtensionMap.values()).sort(
    (a, b) => (a.order ?? 100) - (b.order ?? 100),
  );
  emitRegistryChange();
}

export function unregisterToolboxExtensions(ids: readonly string[]): void {
  let changed = false;
  for (const id of ids) {
    if (toolboxExtensionMap.delete(id)) changed = true;
  }
  if (changed) {
    orderedToolboxExtensions = Array.from(toolboxExtensionMap.values()).sort(
      (a, b) => (a.order ?? 100) - (b.order ?? 100),
    );
    emitRegistryChange();
  }
}

export function getRegisteredToolboxExtensions(): readonly ToolboxExtensionSection[] {
  return orderedToolboxExtensions;
}

export function clearFeatureManifests(): void {
  manifestMap.clear();
  orderedManifests = [];
  toolboxExtensionMap.clear();
  orderedToolboxExtensions = [];
  emitRegistryChange();
}

export function getRegisteredFeatureManifests(): readonly FeatureManifest[] {
  return orderedManifests;
}

export function getRegisteredFeatureManifest(id: string | null | undefined): FeatureManifest | undefined {
  if (!id) return undefined;
  return manifestMap.get(id.trim());
}

export function getRegisteredRoutes(): readonly RouteMeta[] {
  const routes: RouteMeta[] = [];
  let toolboxInserted = false;
  for (const m of orderedManifests) {
    if (m.id === MainRouteIds.settings && !toolboxInserted) {
      routes.push(BuiltInToolboxRouteMeta);
      toolboxInserted = true;
    }
    routes.push(m.route);
  }
  if (!toolboxInserted) {
    routes.push(BuiltInToolboxRouteMeta);
  }
  return routes;
}

export function getDefaultPinnedRouteIds(): readonly MainRouteId[] {
  return orderedManifests
    .filter((m) => m.route.pinEligible && m.defaultPinned !== false)
    .map((m) => m.id);
}

export function getDefaultHomeRouteId(): MainRouteId {
  const firstPinned = getDefaultPinnedRouteIds()[0];
  return firstPinned ?? MainRouteIds.toolbox;
}

export function getRegisteredCommandEntries(): readonly FeatureCommandEntry[] {
  const out: FeatureCommandEntry[] = [];
  for (const m of orderedManifests) {
    if (m.commandEntries && m.commandEntries.length > 0) {
      out.push(...m.commandEntries);
    }
  }
  return out;
}

export function getRegisteredRouteRenderers(): Record<MainRouteId, () => React.ReactNode> {
  const map: Record<MainRouteId, () => React.ReactNode> = {};
  for (const m of orderedManifests) {
    map[m.id] = m.renderPage;
  }
  return map;
}

export function getRegisteredExtraView(viewKey: string | null | undefined): (() => React.ReactNode) | null {
  if (!viewKey) return null;
  for (const m of orderedManifests) {
    const renderer = m.extraViews?.[viewKey];
    if (renderer) return renderer;
  }
  return null;
}

/**
 * 汇总已注册功能的拖拽投递规则，零硬编码分析拖入的任意文件组合。
 */
export function analyzeDroppedFiles(fileNames: readonly string[]): {
  readonly total: number;
  readonly summary: string;
  readonly suggestions: readonly DropActionSuggestion[];
} {
  let image = 0;
  let doc = 0;
  let media = 0;
  let archive = 0;

  for (const name of fileNames) {
    const kind = classifyFileExt(name);
    if (kind === "image") image += 1;
    else if (kind === "pdf" || kind === "office") doc += 1;
    else if (kind === "video" || kind === "audio") media += 1;
    else if (kind === "archive") archive += 1;
  }

  const counts: FileKindCounts = { image, doc, media, archive, total: fileNames.length };
  const suggestions: DropActionSuggestion[] = [];
  for (const m of orderedManifests) {
    if (m.matchDroppedFiles) {
      suggestions.push(...m.matchDroppedFiles(fileNames, counts));
    }
  }

  const parts: string[] = [];
  if (image > 0) parts.push(t("navigation:dropSummary.images", { count: image }));
  if (doc > 0) parts.push(t("navigation:dropSummary.docs", { count: doc }));
  if (media > 0) parts.push(t("navigation:dropSummary.media", { count: media }));
  if (archive > 0) parts.push(t("navigation:dropSummary.archives", { count: archive }));
  const summary = parts.length > 0 ? parts.join(" · ") : t("navigation:dropSummary.localFiles", { count: fileNames.length });

  return { total: fileNames.length, summary, suggestions };
}
