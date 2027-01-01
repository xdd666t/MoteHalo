import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { MOTEHALO_OVERLAY_RANK } from "../overlayStack";

export type MoteHaloTooltipVariant = "pill" | "card";
export type MoteHaloTooltipSide = "top" | "bottom" | "left" | "right";

interface TooltipPosition {
  readonly left: number;
  readonly top: number;
  readonly placement: MoteHaloTooltipSide;
}

const DEFAULT_OPEN_DELAY_MS = 340;
const GLOBAL_OPEN_DELAY_MS = 380;
const WARM_OPEN_DELAY_MS = 90;
const WARM_WINDOW_MS = 300;
const VIEWPORT_MARGIN = 8;
const ANCHOR_GAP = 8;

let lastTooltipClosedAt = 0;
let activeGlobalDismiss: (() => void) | null = null;
let mountedGlobalHosts = 0;

function markTooltipClosed(): void {
  lastTooltipClosedAt = Date.now();
}

function resolveHoverDelay(coldDelayMs: number): number {
  return Date.now() - lastTooltipClosedAt < WARM_WINDOW_MS ? WARM_OPEN_DELAY_MS : coldDelayMs;
}

function dismissGlobalTooltipIfAny(): void {
  activeGlobalDismiss?.();
}

function computeTooltipPosition(
  anchorRect: DOMRect,
  tipRect: DOMRect,
  preferredSide: MoteHaloTooltipSide,
): TooltipPosition {
  const vw = typeof window !== "undefined" ? window.innerWidth : 1280;
  const vh = typeof window !== "undefined" ? window.innerHeight : 800;

  if (preferredSide === "left" || preferredSide === "right") {
    const leftX = anchorRect.left - tipRect.width - ANCHOR_GAP;
    const rightX = anchorRect.right + ANCHOR_GAP;
    const fitsLeft = leftX >= VIEWPORT_MARGIN;
    const fitsRight = rightX + tipRect.width <= vw - VIEWPORT_MARGIN;

    let placement: MoteHaloTooltipSide = preferredSide;
    if (preferredSide === "right") {
      if (!fitsRight && (fitsLeft || anchorRect.left > vw - anchorRect.right)) {
        placement = "left";
      }
    } else if (!fitsLeft && (fitsRight || vw - anchorRect.right > anchorRect.left)) {
      placement = "right";
    }

    const rawLeft = placement === "left" ? leftX : rightX;
    const maxLeft = Math.max(VIEWPORT_MARGIN, vw - tipRect.width - VIEWPORT_MARGIN);
    const left = Math.round(Math.max(VIEWPORT_MARGIN, Math.min(rawLeft, maxLeft)));

    const rawTop = anchorRect.top + anchorRect.height / 2 - tipRect.height / 2;
    const maxTop = Math.max(VIEWPORT_MARGIN, vh - tipRect.height - VIEWPORT_MARGIN);
    const top = Math.round(Math.max(VIEWPORT_MARGIN, Math.min(rawTop, maxTop)));

    return { left, top, placement };
  }

  const aboveTop = anchorRect.top - tipRect.height - ANCHOR_GAP;
  const belowTop = anchorRect.bottom + ANCHOR_GAP;
  const fitsAbove = aboveTop >= VIEWPORT_MARGIN;
  const fitsBelow = belowTop + tipRect.height <= vh - VIEWPORT_MARGIN;

  let placement: MoteHaloTooltipSide = preferredSide;
  if (preferredSide === "top") {
    if (!fitsAbove && (fitsBelow || vh - anchorRect.bottom > anchorRect.top)) {
      placement = "bottom";
    }
  } else {
    if (!fitsBelow && (fitsAbove || anchorRect.top > vh - anchorRect.bottom)) {
      placement = "top";
    }
  }

  const rawTop = placement === "top" ? aboveTop : belowTop;
  const maxTop = Math.max(VIEWPORT_MARGIN, vh - tipRect.height - VIEWPORT_MARGIN);
  const top = Math.round(Math.max(VIEWPORT_MARGIN, Math.min(rawTop, maxTop)));

  const rawLeft = anchorRect.left + anchorRect.width / 2 - tipRect.width / 2;
  const maxLeft = Math.max(VIEWPORT_MARGIN, vw - tipRect.width - VIEWPORT_MARGIN);
  const left = Math.round(Math.max(VIEWPORT_MARGIN, Math.min(rawLeft, maxLeft)));

  return { left, top, placement };
}

interface MoteHaloTooltipPortalProps {
  readonly anchorEl: HTMLElement;
  readonly content: React.ReactNode;
  readonly variant: MoteHaloTooltipVariant;
  readonly side: MoteHaloTooltipSide;
  readonly maxWidth?: string;
  readonly testId?: string;
}

const MoteHaloTooltipPortal: React.FC<MoteHaloTooltipPortalProps> = ({
  anchorEl,
  content,
  variant,
  side,
  maxWidth,
  testId,
}) => {
  const tipRef = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<TooltipPosition | null>(null);

  useLayoutEffect(() => {
    const tipEl = tipRef.current;
    if (!tipEl || !anchorEl.isConnected) return;
    const anchorRect = anchorEl.getBoundingClientRect();
    const tipRect = tipEl.getBoundingClientRect();
    setPos(computeTooltipPosition(anchorRect, tipRect, side));
  }, [anchorEl, content, side, variant, maxWidth]);

  if (typeof document === "undefined") return null;

  const isCard = variant === "card";
  const measured = pos !== null;

  const surfaceStyle: React.CSSProperties = isCard
    ? {
        zIndex: MOTEHALO_OVERLAY_RANK.tooltip,
        backgroundColor: "var(--motehalo-tooltip-card-bg, var(--motehalo-surface, #ffffff))",
        color: "var(--motehalo-text-primary, #111827)",
        border: "1px solid var(--motehalo-tooltip-card-border, var(--motehalo-border-strong, #d0d7e2))",
        boxShadow:
          "var(--motehalo-tooltip-card-shadow, var(--motehalo-shadow-float, 0 16px 38px -10px rgba(15, 23, 42, 0.18)))",
        maxWidth: maxWidth ?? "min(316px, calc(100vw - 16px))",
        left: measured ? pos.left : -9999,
        top: measured ? pos.top : -9999,
        visibility: measured ? "visible" : "hidden",
      }
    : {
        zIndex: MOTEHALO_OVERLAY_RANK.tooltip,
        backgroundColor: "var(--motehalo-tooltip-bg, rgba(20, 26, 38, 0.96))",
        color: "var(--motehalo-tooltip-text, #f8fafc)",
        border: "1px solid var(--motehalo-tooltip-border, rgba(255, 255, 255, 0.1))",
        boxShadow:
          "var(--motehalo-tooltip-shadow, 0 12px 28px -8px rgba(15, 23, 42, 0.24))",
        maxWidth: maxWidth ?? "min(280px, calc(100vw - 16px))",
        left: measured ? pos.left : -9999,
        top: measured ? pos.top : -9999,
        visibility: measured ? "visible" : "hidden",
      };

  const className = isCard
    ? `${measured ? "motehalo-tooltip-enter " : ""}pointer-events-none fixed rounded-[11px] p-2.5 text-[11.5px] leading-[1.45] break-words`
    : `${measured ? "motehalo-tooltip-enter " : ""}pointer-events-none fixed rounded-[8px] px-2.5 py-1.5 text-[11.5px] leading-[1.45] font-medium break-words`;

  return createPortal(
    <div
      ref={tipRef}
      role="tooltip"
      data-testid={testId}
      data-motehalo-tooltip="true"
      data-variant={variant}
      data-placement={pos?.placement ?? side}
      className={className}
      style={surfaceStyle}
    >
      {content}
    </div>,
    document.body,
  );
};

export interface MoteHaloTooltipProps {
  readonly content: React.ReactNode;
  readonly variant?: MoteHaloTooltipVariant;
  readonly side?: MoteHaloTooltipSide;
  readonly delayMs?: number;
  readonly maxWidth?: string;
  readonly disabled?: boolean;
  readonly testId?: string;
  readonly children: React.ReactElement;
}

/**
 * 声明式 MoteHalo 悬浮提示组件（支持紧凑暗色胶囊 pill 与结构化悬浮卡片 card 双形态）：
 * - Portal 挂载 document.body，独立顶层（z=5360），不受局部 overflow/transform 裁切
 * - 测量前保持 visibility: hidden 杜绝 (0,0) 首帧闪现，自动视口边缘夹紧并外侧避让不遮当前项
 * - 悬停响应克制（冷启 340ms / 连续扫过 90ms），点击、滚动、按键或离焦即时消失
 */
export const MoteHaloTooltip: React.FC<MoteHaloTooltipProps> = ({
  content,
  variant = "pill",
  side = "top",
  delayMs = DEFAULT_OPEN_DELAY_MS,
  maxWidth,
  disabled = false,
  testId,
  children,
}) => {
  const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const openRef = useRef(false);

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const hide = useCallback(() => {
    clearTimer();
    if (openRef.current) {
      openRef.current = false;
      markTooltipClosed();
      setAnchorEl(null);
    }
  }, [clearTimer]);

  useEffect(() => {
    if (disabled) hide();
  }, [disabled, hide]);

  useEffect(() => () => clearTimer(), [clearTimer]);

  useEffect(() => {
    if (!anchorEl) return;
    const onDismiss = () => hide();
    window.addEventListener("scroll", onDismiss, true);
    window.addEventListener("wheel", onDismiss, true);
    window.addEventListener("resize", onDismiss);
    window.addEventListener("blur", onDismiss);
    window.addEventListener("keydown", onDismiss, true);
    return () => {
      window.removeEventListener("scroll", onDismiss, true);
      window.removeEventListener("wheel", onDismiss, true);
      window.removeEventListener("resize", onDismiss);
      window.removeEventListener("blur", onDismiss);
      window.removeEventListener("keydown", onDismiss, true);
    };
  }, [anchorEl, hide]);

  const scheduleOpen = useCallback(
    (target: HTMLElement) => {
      if (disabled || content == null || content === false || content === "") return;
      clearTimer();
      dismissGlobalTooltipIfAny();
      const wait = resolveHoverDelay(delayMs);
      if (wait <= 0) {
        openRef.current = true;
        setAnchorEl(target);
        return;
      }
      timerRef.current = setTimeout(() => {
        timerRef.current = null;
        if (!target.isConnected) return;
        dismissGlobalTooltipIfAny();
        openRef.current = true;
        setAnchorEl(target);
      }, wait);
    },
    [clearTimer, content, delayMs, disabled],
  );

  const origProps = (children.props ?? {}) as {
    readonly onMouseEnter?: (e: React.MouseEvent<HTMLElement>) => void;
    readonly onMouseLeave?: (e: React.MouseEvent<HTMLElement>) => void;
    readonly onPointerDown?: (e: React.PointerEvent<HTMLElement>) => void;
    readonly onMouseDown?: (e: React.MouseEvent<HTMLElement>) => void;
    readonly onBlur?: (e: React.FocusEvent<HTMLElement>) => void;
  };

  const trigger = React.cloneElement(
    children as React.ReactElement<Record<string, unknown>>,
    {
      "data-motehalo-custom-tooltip": "true",
      onMouseEnter: (e: React.MouseEvent<HTMLElement>) => {
        origProps.onMouseEnter?.(e);
        scheduleOpen(e.currentTarget);
      },
      onMouseLeave: (e: React.MouseEvent<HTMLElement>) => {
        origProps.onMouseLeave?.(e);
        hide();
      },
      onPointerDown: (e: React.PointerEvent<HTMLElement>) => {
        hide();
        origProps.onPointerDown?.(e);
      },
      onMouseDown: (e: React.MouseEvent<HTMLElement>) => {
        hide();
        origProps.onMouseDown?.(e);
      },
      onBlur: (e: React.FocusEvent<HTMLElement>) => {
        hide();
        origProps.onBlur?.(e);
      },
    },
  );

  return (
    <>
      {trigger}
      {anchorEl && !disabled && (
        <MoteHaloTooltipPortal
          anchorEl={anchorEl}
          content={content}
          variant={variant}
          side={side}
          maxWidth={maxWidth}
          testId={testId}
        />
      )}
    </>
  );
};

/* -------------------------------------------------------------------------- */
/* 全局原生 [title] 视觉托管宿主：统一替换 WebView2 丑陋原生文字提示浮窗        */
/* -------------------------------------------------------------------------- */

function findTitleHost(target: EventTarget | null): HTMLElement | null {
  if (!(target instanceof Element)) return null;
  if (target.closest('[data-motehalo-custom-tooltip="true"], [data-motehalo-tooltip-ignore="true"]')) {
    return null;
  }
  const matched = target.closest("[title]");
  if (!(matched instanceof HTMLElement)) return null;
  if (matched.closest('[data-motehalo-custom-tooltip="true"], [data-motehalo-tooltip-ignore="true"]')) {
    return null;
  }
  const text = matched.getAttribute("title")?.trim();
  return text ? matched : null;
}

function isTextHorizontallyTruncated(el: HTMLElement): boolean {
  if (el.scrollWidth > el.clientWidth + 1) return true;
  if (typeof document.createRange !== "function") return false;
  const range = document.createRange();
  range.selectNodeContents(el);
  if (typeof range.getBoundingClientRect !== "function") return false;
  const contentWidth = range.getBoundingClientRect().width;
  const elRect = el.getBoundingClientRect();
  if (elRect.width <= 0 || contentWidth <= 0) return false;
  const cs = window.getComputedStyle(el);
  const padX = (parseFloat(cs.paddingLeft) || 0) + (parseFloat(cs.paddingRight) || 0);
  return contentWidth > elRect.width - padX + 0.5;
}

function shouldShowGlobalTitleTooltip(el: HTMLElement): boolean {
  if (el.getAttribute("data-motehalo-tooltip-truncated-only") !== "true") {
    return true;
  }
  return isTextHorizontallyTruncated(el);
}

function renderTitleText(text: string): { readonly content: React.ReactNode; readonly variant: MoteHaloTooltipVariant } {
  const lines = text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  if (lines.length <= 1) {
    return { content: lines[0] ?? text, variant: "pill" };
  }
  return {
    variant: "card",
    content: (
      <div className="flex flex-col gap-1">
        {lines.map((line, idx) => (
          <div
            key={idx}
            className={idx === 0 ? "text-[11.5px] font-semibold" : "text-[11px]"}
            style={{
              color: idx === 0 ? "var(--motehalo-text-primary, #111827)" : "var(--motehalo-text-secondary, #4b5563)",
            }}
          >
            {line}
          </div>
        ))}
      </div>
    ),
  };
}

interface GlobalTooltipState {
  readonly anchorEl: HTMLElement;
  readonly text: string;
}

/**
 * 挂载在 MoteHaloOverlayProvider 内的全局原生 title 托管宿主：
 * 自动接管主窗、任务栏浮层与独立统计窗内所有 HTML [title] 元素，抑制丑陋的系统原生提示框并渲染统一 MoteHalo 悬浮提示。
 */
export const MoteHaloGlobalTooltipHost: React.FC = () => {
  const [visible, setVisible] = useState<GlobalTooltipState | null>(null);
  const activeElRef = useRef<HTMLElement | null>(null);
  const stashedTitleRef = useRef<string | null>(null);
  const observerRef = useRef<MutationObserver | null>(null);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const visibleRef = useRef(false);

  useEffect(() => {
    if (typeof document === "undefined") return;
    if (mountedGlobalHosts > 0) return;
    mountedGlobalHosts += 1;

    const clearTimer = () => {
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    };

    const disconnectObserver = () => {
      if (observerRef.current) {
        observerRef.current.disconnect();
        observerRef.current = null;
      }
    };

    const hidePopupOnly = () => {
      clearTimer();
      if (visibleRef.current) {
        visibleRef.current = false;
        setVisible(null);
      }
    };

    const releaseActive = () => {
      hidePopupOnly();
      disconnectObserver();
      const prev = activeElRef.current;
      const stashed = stashedTitleRef.current;
      activeElRef.current = null;
      stashedTitleRef.current = null;
      if (prev && stashed !== null && prev.isConnected && !prev.hasAttribute("title")) {
        prev.setAttribute("title", stashed);
      }
    };

    const activateElement = (el: HTMLElement) => {
      const rawTitle = el.getAttribute("title")?.trim();
      if (!rawTitle) return;

      releaseActive();
      activeElRef.current = el;
      stashedTitleRef.current = rawTitle;
      el.removeAttribute("title");

      const scheduleIfEligible = () => {
        clearTimer();
        if (!shouldShowGlobalTitleTooltip(el)) {
          hidePopupOnly();
          return;
        }
        timerRef.current = setTimeout(() => {
          timerRef.current = null;
          if (
            activeElRef.current !== el ||
            !el.isConnected ||
            !stashedTitleRef.current ||
            !shouldShowGlobalTitleTooltip(el)
          ) {
            return;
          }
          visibleRef.current = true;
          setVisible({ anchorEl: el, text: stashedTitleRef.current });
        }, GLOBAL_OPEN_DELAY_MS);
      };

      if (typeof MutationObserver !== "undefined") {
        const obs = new MutationObserver(() => {
          const updated = el.getAttribute("title")?.trim();
          if (!updated) return;
          stashedTitleRef.current = updated;
          el.removeAttribute("title");
          if (visibleRef.current && activeElRef.current === el) {
            if (shouldShowGlobalTitleTooltip(el)) {
              setVisible({ anchorEl: el, text: updated });
            } else {
              hidePopupOnly();
            }
          }
        });
        obs.observe(el, { attributes: true, attributeFilter: ["title"] });
        observerRef.current = obs;
      }

      scheduleIfEligible();
    };

    activeGlobalDismiss = hidePopupOnly;

    const onMouseOver = (e: MouseEvent) => {
      const target = e.target;
      const active = activeElRef.current;
      if (active && target instanceof Node && active.contains(target)) {
        // 若移入内部更近的独立 [title] 子元素，则切换过去；否则保持当前激活元素稳定不闪烁
        const nested = findTitleHost(target);
        if (nested && nested !== active) {
          activateElement(nested);
        }
        return;
      }
      const next = findTitleHost(target);
      if (next) {
        activateElement(next);
      } else if (active) {
        releaseActive();
      }
    };

    const onMouseOut = (e: MouseEvent) => {
      const active = activeElRef.current;
      if (!active) return;
      const related = e.relatedTarget;
      if (!related || !(related instanceof Node) || !active.contains(related)) {
        releaseActive();
      }
    };

    const onPointerDown = () => {
      // 点击瞬间立刻收起浮窗，同时暂留 title 隐藏态直至鼠标移出，防止点后弹出系统原生提示
      hidePopupOnly();
    };

    const onImmediateDismiss = () => {
      hidePopupOnly();
    };

    const onWindowBlur = () => {
      releaseActive();
    };

    document.addEventListener("mouseover", onMouseOver, true);
    document.addEventListener("mouseout", onMouseOut, true);
    document.addEventListener("pointerdown", onPointerDown, true);
    window.addEventListener("scroll", onImmediateDismiss, true);
    window.addEventListener("wheel", onImmediateDismiss, true);
    window.addEventListener("keydown", onImmediateDismiss, true);
    window.addEventListener("resize", onImmediateDismiss);
    window.addEventListener("blur", onWindowBlur);

    return () => {
      mountedGlobalHosts = Math.max(0, mountedGlobalHosts - 1);
      if (activeGlobalDismiss === hidePopupOnly) {
        activeGlobalDismiss = null;
      }
      releaseActive();
      document.removeEventListener("mouseover", onMouseOver, true);
      document.removeEventListener("mouseout", onMouseOut, true);
      document.removeEventListener("pointerdown", onPointerDown, true);
      window.removeEventListener("scroll", onImmediateDismiss, true);
      window.removeEventListener("wheel", onImmediateDismiss, true);
      window.removeEventListener("keydown", onImmediateDismiss, true);
      window.removeEventListener("resize", onImmediateDismiss);
      window.removeEventListener("blur", onWindowBlur);
    };
  }, []);

  if (!visible) return null;
  const rendered = renderTitleText(visible.text);
  return (
    <MoteHaloTooltipPortal
      anchorEl={visible.anchorEl}
      content={rendered.content}
      variant={rendered.variant}
      side="top"
      testId="motehalo-global-tooltip"
    />
  );
};
