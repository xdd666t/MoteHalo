import React, { useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import { MoteOverlayPortal } from "../MoteOverlayPortal";
import { useRetainedValue } from "../overlayStack";

export interface MoteDrawerProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly title: string;
  readonly subtitle?: string;
  readonly icon?: React.ReactNode;
  readonly badge?: React.ReactNode;
  readonly headerActions?: React.ReactNode;
  readonly customHeader?: React.ReactNode;
  readonly side?: "right" | "left";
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
export const MoteDrawer: React.FC<MoteDrawerProps> = ({
  open,
  onClose,
  title,
  subtitle,
  icon,
  badge,
  headerActions,
  customHeader,
  side = "right",
  width = "440px",
  dismissible = true,
  scrollable = true,
  bodyClassName = "p-3",
  surfaceClassName = "",
  testId,
  footer,
  children,
}) => {
  const [nudging, setNudging] = useState(false);

  const retainedTitle = useRetainedValue(title, open);
  const retainedSubtitle = useRetainedValue(subtitle, open);
  const retainedHeader = useRetainedValue(customHeader, open);
  const retainedHeaderActions = useRetainedValue(headerActions, open);
  const retainedFooter = useRetainedValue(footer, open);
  const retainedChildren = useRetainedValue(children, open);

  const isLeft = side === "left";
  const usesDefaultHeader = !retainedHeader;

  return (
    <MoteOverlayPortal
      open={open}
      onClose={onClose}
      ariaLabel={retainedTitle}
      tier="drawer"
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
        className={`mote-overlay-surface relative z-[1] flex h-full w-full flex-col ${surfaceClassName}`}
        style={{
          maxWidth: `min(${width}, 94vw)`,
          backgroundColor: "var(--mote-surface)",
          color: "var(--mote-text-primary)",
          borderLeft: isLeft ? undefined : "1px solid var(--mote-border)",
          borderRight: isLeft ? "1px solid var(--mote-border)" : undefined,
          boxShadow: "var(--mote-shadow-float)",
        }}
      >
        {retainedHeader ? (
          <div className="shrink-0">{retainedHeader}</div>
        ) : (
          <div
            className="flex shrink-0 items-center justify-between gap-2 px-4 py-3"
            style={{ borderBottom: "1px solid var(--mote-border)" }}
          >
            <div className="flex min-w-0 items-center gap-2">
              {icon && <span className="shrink-0">{icon}</span>}
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <Dialog.Title asChild>
                    <span
                      className="truncate text-[14px] font-semibold"
                      style={{ color: "var(--mote-text-primary)" }}
                    >
                      {retainedTitle}
                    </span>
                  </Dialog.Title>
                  {badge}
                </div>
                {retainedSubtitle && (
                  <p className="mt-0.5 truncate text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                    {retainedSubtitle}
                  </p>
                )}
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-1">
              {retainedHeaderActions}
              {dismissible && (
                <button
                  type="button"
                  aria-label="关闭抽屉"
                  onClick={onClose}
                  className="mote-focus-ring inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:bg-[var(--mote-surface-subtle)]"
                  style={{ color: "var(--mote-text-secondary)" }}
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
            scrollable ? "mote-scroll-stable overflow-y-auto" : "flex flex-col overflow-hidden"
          } ${bodyClassName}`}
        >
          {retainedChildren}
        </div>

        {retainedFooter && (
          <div
            className="shrink-0 px-4 py-3"
            style={{
              borderTop: "1px solid var(--mote-border)",
              backgroundColor: "var(--mote-app-bg)",
            }}
          >
            {retainedFooter}
          </div>
        )}
      </div>
    </MoteOverlayPortal>
  );
};
