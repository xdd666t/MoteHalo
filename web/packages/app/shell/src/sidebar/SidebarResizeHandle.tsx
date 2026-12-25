// SidebarResizeHandle：桌面端侧边栏右缘 0px 物理占宽叠层拖拽手柄（对标 easy_kit）
// 支持指针实时调宽、键盘微调与双击/Home 恢复响应式默认宽度。

import React, { useEffect, useRef, useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { ShellTestTags } from "../ShellContracts";
import "../locales/zh-CN";
import { ShellLayoutSpec } from "../ShellSpecs";

export interface SidebarResizeHandleProps {
  readonly currentWidth: number;
  readonly minWidth: number;
  readonly maxWidth: number;
  readonly onPreviewWidth: (width: number) => void;
  readonly onCommitWidth: (width: number) => void;
  readonly onResetWidth: () => void;
  readonly onDraggingChange?: (dragging: boolean) => void;
}

interface ResizeDragSession {
  readonly startClientX: number;
  readonly startWidth: number;
  latestWidth: number;
}

function clampWidth(width: number, minWidth: number, maxWidth: number): number {
  return Math.max(minWidth, Math.min(maxWidth, Math.round(width)));
}

export const SidebarResizeHandle: React.FC<SidebarResizeHandleProps> = ({
  currentWidth,
  minWidth,
  maxWidth,
  onPreviewWidth,
  onCommitWidth,
  onResetWidth,
  onDraggingChange,
}) => {
  useAppLocale();
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [dragging, setDragging] = useState(false);
  const dragSessionRef = useRef<ResizeDragSession | null>(null);
  const callbacksRef = useRef({ onPreviewWidth, onCommitWidth, onDraggingChange });
  callbacksRef.current = { onPreviewWidth, onCommitWidth, onDraggingChange };

  useEffect(() => {
    callbacksRef.current.onDraggingChange?.(dragging);
  }, [dragging]);

  useEffect(() => {
    if (!dragging) return;

    const previousCursor = document.body.style.cursor;
    const previousUserSelect = document.body.style.userSelect;
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";

    const handlePointerMove = (event: PointerEvent) => {
      const session = dragSessionRef.current;
      if (!session) return;
      const nextWidth = clampWidth(
        session.startWidth + (event.clientX - session.startClientX),
        minWidth,
        maxWidth,
      );
      if (nextWidth !== session.latestWidth) {
        session.latestWidth = nextWidth;
        callbacksRef.current.onPreviewWidth(nextWidth);
      }
    };

    const finishDrag = () => {
      const session = dragSessionRef.current;
      dragSessionRef.current = null;
      setDragging(false);
      if (session && session.latestWidth !== session.startWidth) {
        callbacksRef.current.onCommitWidth(session.latestWidth);
      }
    };

    window.addEventListener("pointermove", handlePointerMove);
    window.addEventListener("pointerup", finishDrag);
    window.addEventListener("pointercancel", finishDrag);
    window.addEventListener("blur", finishDrag);

    return () => {
      document.body.style.cursor = previousCursor;
      document.body.style.userSelect = previousUserSelect;
      window.removeEventListener("pointermove", handlePointerMove);
      window.removeEventListener("pointerup", finishDrag);
      window.removeEventListener("pointercancel", finishDrag);
      window.removeEventListener("blur", finishDrag);
    };
  }, [dragging, minWidth, maxWidth]);

  const hitWidth = ShellLayoutSpec.sidebarResizeHandleHitWidth;
  const indicatorWidth = ShellLayoutSpec.sidebarResizeHandleIndicatorWidth;
  const activeIndicatorWidth = dragging || focused ? Math.max(3, indicatorWidth) : indicatorWidth;
  const indicatorColor = dragging || focused
    ? "var(--motehalo-accent)"
    : hovered
      ? "var(--motehalo-accent-ring)"
      : "transparent";

  return (
    <div
      style={{
        position: "relative",
        width: 0,
        height: "100%",
        flexShrink: 0,
        zIndex: 20,
      }}
    >
      <div
        data-testid={ShellTestTags.sidebarResizeHandle}
        data-focused={focused ? "true" : undefined}
        className="group/resize outline-none"
        role="separator"
        tabIndex={0}
        aria-orientation="vertical"
        aria-label={t("shell:sidebar.resizeAria")}
        aria-valuemin={minWidth}
        aria-valuemax={maxWidth}
        aria-valuenow={currentWidth}
        title={t("shell:sidebar.resizeAria")}
        onMouseEnter={() => setHovered(true)}
        onMouseLeave={() => setHovered(false)}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onPointerDown={(event) => {
          if (event.button !== 0) return;
          event.preventDefault();
          event.stopPropagation();
          dragSessionRef.current = {
            startClientX: event.clientX,
            startWidth: currentWidth,
            latestWidth: currentWidth,
          };
          setDragging(true);
        }}
        onDoubleClick={(event) => {
          event.preventDefault();
          event.stopPropagation();
          dragSessionRef.current = null;
          setDragging(false);
          onResetWidth();
        }}
        onKeyDown={(event) => {
          if (event.key === "ArrowLeft") {
            event.preventDefault();
            onCommitWidth(
              clampWidth(
                currentWidth - ShellLayoutSpec.sidebarResizeStep,
                minWidth,
                maxWidth,
              ),
            );
          } else if (event.key === "ArrowRight") {
            event.preventDefault();
            onCommitWidth(
              clampWidth(
                currentWidth + ShellLayoutSpec.sidebarResizeStep,
                minWidth,
                maxWidth,
              ),
            );
          } else if (event.key === "Home") {
            event.preventDefault();
            onResetWidth();
          }
        }}
        style={
          {
            position: "absolute",
            top: 0,
            bottom: 0,
            left: `${-hitWidth / 2}px`,
            width: `${hitWidth}px`,
            display: "flex",
            alignItems: "stretch",
            justifyContent: "center",
            cursor: "col-resize",
            userSelect: "none",
            touchAction: "none",
            WebkitAppRegion: "no-drag",
          } as React.CSSProperties
        }
      >
        <span
          aria-hidden="true"
          data-testid="motehalo-sidebar-resize-indicator"
          className="group-focus-visible/resize:!w-[3px] group-focus-visible/resize:!bg-[var(--motehalo-accent)] group-focus-visible/resize:shadow-[0_0_0_1px_var(--motehalo-accent-ring)]"
          style={{
            width: `${activeIndicatorWidth}px`,
            height: "100%",
            backgroundColor: indicatorColor,
            boxShadow: focused ? "0 0 0 1px var(--motehalo-accent-ring)" : undefined,
            transition: dragging ? "none" : "background-color 140ms ease, width 140ms ease",
            pointerEvents: "none",
          }}
        />
      </div>
    </div>
  );
};
