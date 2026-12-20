import React, { useState } from "react";
import { MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MainRouteIds } from "@motehalo/core-navigation";
import "./locales/zh-CN";
import { RouteGlyph } from "./sidebar/NavIcons";
import { ShellTestTags } from "./ShellContracts";
import { formatShellVersion, ShellFooterPixelSpec } from "./ShellSpecs";

export interface ShellFooterProps {
  readonly version: string;
  readonly settingsSelected: boolean;
  readonly compactSidebar: boolean;
  readonly iconOnly?: boolean;
  readonly onSelectSettings: () => void;
}

export const ShellFooter: React.FC<ShellFooterProps> = ({
  version,
  settingsSelected,
  compactSidebar,
  iconOnly = false,
  onSelectSettings,
}) => {
  useAppLocale();
  const [settingsHovered, setSettingsHovered] = useState(false);
  const paddingLeft = iconOnly
    ? 0
    : compactSidebar
      ? ShellFooterPixelSpec.compactPaddingStart
      : ShellFooterPixelSpec.paddingStart;
  const paddingRight = iconOnly ? 0 : ShellFooterPixelSpec.paddingEnd;
  const buttonSize = iconOnly
    ? ShellFooterPixelSpec.railSettingsButtonSize
    : ShellFooterPixelSpec.settingsButtonSize;
  const buttonRadius = iconOnly
    ? ShellFooterPixelSpec.railSettingsButtonRadius
    : ShellFooterPixelSpec.settingsButtonRadius;
  const iconSize = iconOnly
    ? ShellFooterPixelSpec.railSettingsIconSize
    : ShellFooterPixelSpec.settingsIconSize;
  const versionText = formatShellVersion(version);

  const settingsBg = settingsSelected
    ? "var(--motehalo-accent)"
    : settingsHovered
      ? "var(--motehalo-sidebar-item-hover)"
      : "transparent";

  const settingsColor = settingsSelected
    ? "var(--motehalo-on-accent)"
    : settingsHovered
      ? "var(--motehalo-text-primary)"
      : "var(--motehalo-text-secondary)";

  const settingsBtn = (
    <button
      type="button"
      data-testid={ShellTestTags.settingsButton}
      aria-label={t("shell:common.settings")}
      aria-pressed={settingsSelected}
      title={iconOnly ? undefined : t("shell:common.settings")}
      onMouseEnter={() => setSettingsHovered(true)}
      onMouseLeave={() => setSettingsHovered(false)}
      onClick={onSelectSettings}
      className="motehalo-focus-ring"
      style={{
        width: `${buttonSize}px`,
        height: `${buttonSize}px`,
        borderRadius: `${buttonRadius}px`,
        border: settingsSelected ? "1px solid transparent" : "1px solid var(--motehalo-border)",
        backgroundColor: settingsBg,
        color: settingsColor,
        display: "inline-flex",
        alignItems: "center",
        justifyContent: "center",
        cursor: "pointer",
        padding: 0,
        boxSizing: "border-box",
        flexShrink: 0,
        transition: "background-color 140ms ease, color 140ms ease, border-color 140ms ease",
      }}
    >
      <RouteGlyph
        routeId={MainRouteIds.settings}
        size={iconSize}
        strokeWidth={1.75}
      />
    </button>
  );

  return (
    <div
      data-testid={ShellTestTags.footer}
      style={{
        padding: `${ShellFooterPixelSpec.paddingTop}px ${paddingRight}px ${ShellFooterPixelSpec.paddingBottom}px ${paddingLeft}px`,
        display: "flex",
        alignItems: "center",
        justifyContent: iconOnly ? "center" : "space-between",
        gap: "8px",
        boxSizing: "border-box",
        flexShrink: 0,
      }}
    >
      {!iconOnly && (
        <span
          className="font-mono"
          style={{
            flex: 1,
            minWidth: 0,
            fontSize: "12px",
            lineHeight: "16px",
            fontWeight: 600,
            color: "var(--motehalo-text-tertiary)",
            whiteSpace: "nowrap",
            overflow: "hidden",
            textOverflow: "ellipsis",
          }}
        >
          {versionText}
        </span>
      )}

      {iconOnly ? (
        <MoteHaloTooltip content={t("shell:common.settingsWithVersion", { version: versionText })} side="right" delayMs={200}>
          {settingsBtn}
        </MoteHaloTooltip>
      ) : (
        settingsBtn
      )}
    </div>
  );
};
