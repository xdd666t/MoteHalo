import React from "react";
import { Layers, Settings } from "lucide-react";
import {
  getRegisteredFeatureManifest,
  MainRouteIds,
  type MainRouteId,
} from "@motehalo/core-navigation";

/**
 * 「百宝箱」专属模块化扩展图标：3 枚圆角功能基座 + 右上角旋转跃出模块。
 */
const ToolboxGlyph: React.FC<{ readonly size: number }> = ({ size }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="currentColor"
    aria-hidden="true"
    data-motehalo-icon="toolbox"
  >
    <rect x="2.75" y="2.75" width="7.75" height="7.75" rx="2.3" opacity="0.38" />
    <rect x="2.75" y="13.5" width="7.75" height="7.75" rx="2.3" opacity="0.88" />
    <rect x="13.5" y="13.5" width="7.75" height="7.75" rx="2.3" opacity="0.38" />
    <rect
      x="13.75"
      y="3.1"
      width="7.1"
      height="7.1"
      rx="2"
      transform="rotate(45 17.3 6.65)"
    />
  </svg>
);

export const RouteGlyph: React.FC<{
  readonly routeId: MainRouteId;
  readonly size?: number;
  readonly strokeWidth?: number;
}> = ({ routeId, size = 18, strokeWidth = 1.75 }) => {
  const manifest = getRegisteredFeatureManifest(routeId);
  if (manifest) {
    const Icon = manifest.icon;
    return <Icon size={size} strokeWidth={strokeWidth} />;
  }
  if (routeId === MainRouteIds.toolbox) {
    return <ToolboxGlyph size={size} />;
  }
  if (routeId === MainRouteIds.settings) {
    return <Settings size={size} strokeWidth={strokeWidth} />;
  }
  return <Layers size={size} strokeWidth={strokeWidth} />;
};
