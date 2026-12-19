import React from "react";
import { SidebarHeaderPixelSpec } from "../ShellSpecs";

export interface SidebarHeaderProps {
  readonly compactSidebar: boolean;
  readonly iconOnly?: boolean;
  readonly onStartDrag: () => void;
  readonly onMaximize: () => void;
}

export const SidebarHeader: React.FC<SidebarHeaderProps> = ({
  compactSidebar,
  iconOnly = false,
  onStartDrag,
  onMaximize,
}) => {
  const paddingLeft = iconOnly
    ? 0
    : compactSidebar
      ? SidebarHeaderPixelSpec.compactPaddingStart
      : SidebarHeaderPixelSpec.paddingStart;
  const paddingRight = iconOnly
    ? 0
    : compactSidebar
      ? SidebarHeaderPixelSpec.compactPaddingEnd
      : SidebarHeaderPixelSpec.paddingEnd;
  const paddingTop = iconOnly
    ? SidebarHeaderPixelSpec.railPaddingTop
    : SidebarHeaderPixelSpec.paddingTop;
  const logoSize = iconOnly
    ? SidebarHeaderPixelSpec.railLogoSize
    : compactSidebar
      ? SidebarHeaderPixelSpec.compactLogoSize
      : SidebarHeaderPixelSpec.logoSize;
  const logoFontSize = iconOnly
    ? SidebarHeaderPixelSpec.railLogoFontSize
    : compactSidebar
      ? SidebarHeaderPixelSpec.compactLogoFontSize
      : SidebarHeaderPixelSpec.logoFontSize;
  const brandFontSize = compactSidebar
    ? SidebarHeaderPixelSpec.compactBrandFontSize
    : SidebarHeaderPixelSpec.brandFontSize;

  return (
    <div
      data-testid="motehalo-sidebar-header"
      title={iconOnly ? "MoteHalo" : undefined}
      onMouseDown={(e) => {
        if (e.button !== 0) return;
        onStartDrag();
      }}
      onDoubleClick={(e) => {
        if (e.button !== 0) return;
        onMaximize();
      }}
      style={
        {
          padding: `${paddingTop}px ${paddingRight}px ${SidebarHeaderPixelSpec.paddingBottom}px ${paddingLeft}px`,
          display: "flex",
          alignItems: "center",
          justifyContent: iconOnly ? "center" : "flex-start",
          cursor: "default",
          userSelect: "none",
          WebkitAppRegion: "drag",
          boxSizing: "border-box",
          flexShrink: 0,
        } as React.CSSProperties
      }
    >
      <div
        style={{
          width: `${logoSize}px`,
          height: `${logoSize}px`,
          borderRadius: `${SidebarHeaderPixelSpec.logoRadius}px`,
          backgroundColor: "var(--motehalo-accent)",
          color: "var(--motehalo-on-accent)",
          display: "flex",
          alignItems: "center",
          justifyContent: "center",
          fontSize: `${logoFontSize}px`,
          lineHeight: 1,
          fontWeight: 800,
          letterSpacing: "-0.02em",
          flexShrink: 0,
        }}
      >
        M
      </div>
      {!iconOnly && (
        <>
          <span style={{ width: `${SidebarHeaderPixelSpec.titleGap}px`, flexShrink: 0 }} />
          <div
            style={{
              flex: 1,
              minWidth: 0,
              fontSize: `${brandFontSize}px`,
              lineHeight: 1.18,
              fontWeight: 800,
              letterSpacing: "-0.02em",
              color: "var(--motehalo-text-primary)",
              whiteSpace: "nowrap",
              overflow: "hidden",
              textOverflow: "ellipsis",
            }}
          >
            MoteHalo
          </div>
        </>
      )}
    </div>
  );
};
