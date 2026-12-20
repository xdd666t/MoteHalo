import React, { Suspense } from "react";
import type { FeatureManifest } from "@motehalo/core-navigation";
import { AIStoreBoundary } from "./AIRuntimeProvider";
import { StandardPlatformWorkbench } from "./StandardPlatformWorkbench";

export interface StandardPlatformFeatureSpec {
  readonly id: string;
  readonly order: number;
  readonly defaultPinned?: boolean;
  readonly label: string;
  readonly shortLabel?: string;
  readonly description: string;
  readonly keywords: readonly string[];
  readonly icon: (props: { readonly size: number }) => React.ReactNode;
  readonly phaseStatus?: FeatureManifest["route"]["phaseStatus"];
  readonly pinEligible?: boolean;
  readonly fixedSelectable?: boolean;
  readonly visibleInToolbox?: boolean;
  readonly renderCustomPage?: () => React.ReactNode;
}

export interface StandardPlatformFeatureBundle {
  readonly routeId: string;
  readonly Page: React.FC;
  readonly manifest: FeatureManifest;
}

/**
 * 声明式构造标准 AI 平台页面组件（封装 AIStoreBoundary + StandardPlatformWorkbench）。
 */
export function createStandardPlatformPage(platform: string, displayName?: string): React.FC {
  const cleanId = platform.trim().toLowerCase();
  const StandardPage: React.FC = () => (
    <AIStoreBoundary>
      <StandardPlatformWorkbench platform={cleanId} />
    </AIStoreBoundary>
  );
  StandardPage.displayName = displayName ? `${displayName}Page` : `PlatformPage(${cleanId})`;
  return StandardPage;
}

/**
 * 声明式构造标准 AI 平台前端自治模块（统一生成路由 ID、Page 组件与侧边栏 FeatureManifest），
 * 消除轻型平台包中重复的 XxxPage.tsx 与 manifest 样板，零硬编码平台名。
 */
export function defineStandardPlatformFeature(
  spec: StandardPlatformFeatureSpec,
): StandardPlatformFeatureBundle {
  const routeId = spec.id.trim().toLowerCase();
  const Page = createStandardPlatformPage(routeId, spec.label);

  const manifest: FeatureManifest = {
    id: routeId,
    order: spec.order,
    defaultPinned: spec.defaultPinned ?? false,
    route: {
      id: routeId,
      get label() {
        return spec.label;
      },
      get shortLabel() {
        return spec.shortLabel ?? spec.label;
      },
      get description() {
        return spec.description;
      },
      phaseStatus: spec.phaseStatus ?? "live",
      keywords: spec.keywords,
      pinEligible: spec.pinEligible ?? true,
      fixedSelectable: spec.fixedSelectable ?? false,
      visibleInToolbox: spec.visibleInToolbox ?? true,
    },
    icon: ({ size = 16 }) => spec.icon({ size }),
    renderPage: () => (
      <Suspense fallback={null}>
        {spec.renderCustomPage ? spec.renderCustomPage() : <Page />}
      </Suspense>
    ),
  };

  return { routeId, Page, manifest };
}
