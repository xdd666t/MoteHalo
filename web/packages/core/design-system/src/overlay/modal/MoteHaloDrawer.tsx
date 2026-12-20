import React, { useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloOverlayPortal } from "../MoteHaloOverlayPortal";
import "../../locales/zh-CN";
import { useRetainedValue, type MoteHaloOverlayTier } from "../overlayStack";

export interface MoteHaloDrawerProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly title: string;
  readonly subtitle?: string;
  readonly icon?: React.ReactNode;
  readonly badge?: React.ReactNode;
  readonly headerActions?: React.ReactNode;
  readonly customHeader?: React.ReactNode;
  readonly side?: "right" | "left";
  readonly tier?: MoteHaloOverlayTier;
  readonly width?: string;
  readonly dismissible?: boolean;
  readonly scrollable?: boolean;
  readonly bodyClassName?: string;
  readonly surfaceClassName?: string;
  readonly testId?: string;
  readonly footer?: React.ReactNode;
  readonly children: React.ReactNode;
}

/**
 * 声明式侧边滑出抽屉（基于 @radix-ui/react-dialog）：
 * 统一左/右边缘滑入滑出双程动效、标准头栏与关闭按钮、防穿透护盾与退场内容冻结。
 */
export const MoteHaloDrawer: React.FC<MoteHaloDrawerProps> = ({
  open,
  onClose,
  title,
  subtitle,
  icon,
  badge,
  headerActions,
  customHeader,
  side = "right",
  tier = "drawer",
  width = "440px",
  dismissible = true,
  scrollable = true,
  bodyClassName = "p-3",
  surfaceClassName = "",
  testId,
  footer,
  children,
}) => {
  useAppLocale();
  const [nudging, setNudging] = useState(false);

  const retainedTitle = useRetainedValue(title, open);
  const retainedSubtitle = useRetainedValue(subtitle, open);
  const retainedIcon = useRetainedValue(icon, open);
  const retainedBadge = useRetainedValue(badge, open);
  const retainedHeader = useRetainedValue(customHeader, open);
  const retainedHeaderActions = useRetainedValue(headerActions, open);
  const retainedSide = useRetainedValue(side, open);
  const retainedWidth = useRetainedValue(width, open);
  const retainedDismissible = useRetainedValue(dismissible, open);
  const retainedScrollable = useRetainedValue(scrollable, open);
  const retainedBodyClassName = useRetainedValue(bodyClassName, open);
  const retainedSurfaceClassName = useRetainedValue(surfaceClassName, open);
  const retainedFooter = useRetainedValue(footer, open);
  const retainedChildren = useRetainedValue(children, open);

  const isLeft = retainedSide === "left";
  const usesDefaultHeader = !retainedHeader;

  return (
    <MoteHaloOverlayPortal
      open={open}
      onClose={onClose}
      ariaLabel={retainedTitle}
      tier={tier}
      motion={isLeft ? "drawer-left" : "drawer-right"}
      dismissible={dismissible}
      srOnlyTitle={!usesDefaultHeader}
      containerClassName={isLeft ? "justify-start p-0" : "justify-end p-0"}
      onNudgeChange={setNudging}
    >
      <div
        data-modal-surface="true"
        data-nudging={nudging ? "true" : undefined}
        data-testid={testId}
        className={`motehalo-overlay-surface relative z-[1] flex h-full w-full flex-col ${retainedSurfaceClassName}`}
        style={{
          maxWidth: `min(${retainedWidth}, 94vw)`,
          backgroundColor: "var(--motehalo-surface)",
          color: "var(--motehalo-text-primary)",
          borderLeft: isLeft ? undefined : "1px solid var(--motehalo-border)",
          borderRight: isLeft ? "1px solid var(--motehalo-border)" : undefined,
          boxShadow: "var(--motehalo-shadow-float)",
        }}
      >
        {retainedHeader ? (
          <div className="shrink-0">{retainedHeader}</div>
        ) : (
          <div
            className="flex shrink-0 items-center justify-between gap-2 px-4 py-3"
            style={{ borderBottom: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex min-w-0 items-center gap-2">
              {retainedIcon && <span className="shrink-0">{retainedIcon}</span>}
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <Dialog.Title asChild>
                    <span
                      className="truncate text-[14px] font-semibold"
                      style={{ color: "var(--motehalo-text-primary)" }}
                    >
                      {retainedTitle}
                    </span>
                  </Dialog.Title>
                  {retainedBadge}
                </div>
                {retainedSubtitle && (
                  <p className="mt-0.5 truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {retainedSubtitle}
                  </p>
                )}
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-1">
              {retainedHeaderActions}
              {retainedDismissible && (
                <button
                  type="button"
                  aria-label={t("designSystem:overlay.closeDrawer")}
                  onClick={onClose}
                  className="motehalo-focus-ring inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  <X size={16} />
                </button>
              )}
            </div>
          </div>
        )}

        <div
          data-drawer-body="true"
          className={`min-h-0 flex-1 ${
            retainedScrollable ? "motehalo-scroll-stable overflow-y-auto" : "flex flex-col overflow-hidden"
          } ${retainedBodyClassName}`}
        >
          {retainedChildren}
        </div>

        {retainedFooter && (
          <div
            className="shrink-0 px-4 py-3"
            style={{
              borderTop: "1px solid var(--motehalo-border)",
              backgroundColor: "var(--motehalo-app-bg)",
            }}
          >
            {retainedFooter}
          </div>
        )}
      </div>
    </MoteHaloOverlayPortal>
  );
};
