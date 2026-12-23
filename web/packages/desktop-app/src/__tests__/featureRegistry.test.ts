// @vitest-environment node
import { beforeEach, describe, expect, it } from "vitest";
import {
  analyzeDroppedFiles,
  clearFeatureManifests,
  getDefaultPinnedRouteIds,
  getRegisteredExtraView,
  getRegisteredRoutes,
  registerFeatureManifests,
  unregisterFeatureManifests,
  type FeatureManifest,
} from "@motehalo/core-navigation";
import { DESKTOP_FEATURE_MANIFESTS } from "../featureRegistry";

describe("Desktop FeatureRegistry integration", () => {
  beforeEach(() => {
    clearFeatureManifests();
    registerFeatureManifests(DESKTOP_FEATURE_MANIFESTS);
  });

  it("registers split AI sidebar tabs, systools, settings, and extra views (taskbar-popover, platform-usage, file-unlocker)", () => {
    expect(getDefaultPinnedRouteIds()).toEqual([
      "ai-overview",
      "codex",
      "antigravity",
      "workbuddy",
      "systools",
      "freebies",
    ]);
    expect(getRegisteredRoutes().map((r) => r.id)).toEqual([
      "ai-overview",
      "codex",
      "antigravity",
      "workbuddy",
      "trae",
      "qoder",
      "kiro",
      "cursor",
      "copilot",
      "windsurf",
      "zed",
      "grok",
      "codebuddy",
      "zcode",
      "minimaxcode",
      "t3code",
      "systools",
      "freebies",
      "toolbox",
      "settings",
    ]);
    expect(getRegisteredExtraView("taskbar-popover")).not.toBeNull();
    expect(getRegisteredExtraView("platform-usage")).not.toBeNull();
    expect(getRegisteredExtraView("file-unlocker")).not.toBeNull();
  });

  it("dynamically mounts and cleanly unmounts extension manifests with drop rules", () => {
    const docManifest: FeatureManifest = {
      id: "doc",
      order: 40,
      defaultPinned: false,
      route: {
        id: "doc",
        label: "文档处理扩展",
        shortLabel: "文档",
        description: "PDF 与文档离线处理",
        phaseStatus: "live",
        keywords: ["pdf", "docx"],
        pinEligible: true,
        fixedSelectable: false,
        visibleInToolbox: true,
      },
      icon: () => null,
      renderPage: () => null,
      matchDroppedFiles: (_names, counts) =>
        counts.doc > 0
          ? [
              {
                id: "doc-drop",
                title: `处理 ${counts.doc} 份文档`,
                subtitle: "PDF / Office",
                targetRoute: "doc",
                badge: "文档",
              },
            ]
          : [],
    };

    registerFeatureManifests([docManifest]);

    expect(getRegisteredRoutes().map((r) => r.id)).toContain("doc");

    const dropped = analyzeDroppedFiles(["contract-scan.pdf"]);
    expect(dropped.suggestions.some((s) => s.targetRoute === "doc")).toBe(true);

    unregisterFeatureManifests(["doc"], { purgePinned: true });

    expect(getRegisteredRoutes().map((r) => r.id)).toEqual([
      "ai-overview",
      "codex",
      "antigravity",
      "workbuddy",
      "trae",
      "qoder",
      "kiro",
      "cursor",
      "copilot",
      "windsurf",
      "zed",
      "grok",
      "codebuddy",
      "zcode",
      "minimaxcode",
      "t3code",
      "systools",
      "freebies",
      "toolbox",
      "settings",
    ]);
  });
});
