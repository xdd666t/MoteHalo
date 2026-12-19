import React, { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { getOverlayExitMs, prefersReducedMotion, type MoteHaloOverlayMotion } from "./motionTokens";

/**
 * 全仓唯一顶层弹层层级阶梯（声明式 Radix 与命令式 Zustand 队列同源经由 MoteHaloOverlayPortal 渲染，互不遮挡）。
 */
export const MOTEHALO_OVERLAY_RANK = {
  popover: 2000,
  popoverNested: 2100,
  drawer: 3000,
  drawerPopover: 3100,
  modal: 4000,
  modalPopover: 4100,
  commandPalette: 4500,
  lightbox: 5000,
  lightboxPopover: 5100,
  confirm: 5200,
  dismissShield: 5290,
  imperative: 5300,
  imperativeBase: 5300,
  toast: 5340,
  tooltip: 5360,
} as const;

export const MOTEHALO_OVERLAY_Z = {
  popover: "z-[2000]",
  popoverNested: "z-[2100]",
  drawer: "z-[3000]",
  drawerPopover: "z-[3100]",
  modal: "z-[4000]",
  modalPopover: "z-[4100]",
  commandPalette: "z-[4500]",
  lightbox: "z-[5000]",
  lightboxPopover: "z-[5100]",
  confirm: "z-[5200]",
  shield: "z-[5290]",
  imperative: "z-[5300]",
  toast: "z-[5340]",
  tooltip: "z-[5360]",
} as const;

export type MoteHaloOverlayTier = "drawer" | "modal" | "commandPalette" | "lightbox" | "confirm" | "imperative";

export const MOTEHALO_BACKDROP_OPEN_GUARD_MS = 200;
export const MOTEHALO_BACKDROP_THROTTLE_MS = 200;

/* -------------------------------------------------------------------------- */
/* 全局唯一 LIFO Escape 退栈栈（统一托管声明式弹窗、命令式弹窗、抽屉、灯箱与 Popover） */
/* -------------------------------------------------------------------------- */

interface EscapeStackEntry {
  readonly id: number;
  readonly handler: (event: KeyboardEvent) => void;
}

let nextEscapeEntryId = 1;
const escapeStack: EscapeStackEntry[] = [];
let escapeListenerAttached = false;

function handleGlobalEscapeKeyDown(e: KeyboardEvent): void {
  if (e.key !== "Escape" || e.defaultPrevented || e.isComposing || e.keyCode === 229) return;
  const top = escapeStack[escapeStack.length - 1];
  if (!top) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  top.handler(e);
}

function syncGlobalEscapeListener(): void {
  if (typeof window === "undefined") return;
  if (!escapeListenerAttached) {
    window.addEventListener("keydown", handleGlobalEscapeKeyDown, true);
    escapeListenerAttached = true;
  }
}

// 在捕获阶段抢先注册全局 LIFO Escape 栈，确保所有顶层弹层与浮层严格按栈顶顺序逐层退出。
syncGlobalEscapeListener();

export function registerMoteHaloEscapeLayer(handler: (event: KeyboardEvent) => void): () => void {
  if (typeof window === "undefined") return () => {};
  const id = nextEscapeEntryId++;
  escapeStack.push({ id, handler });
  syncGlobalEscapeListener();
  return () => {
    const idx = escapeStack.findIndex((entry) => entry.id === id);
    if (idx >= 0) escapeStack.splice(idx, 1);
    syncGlobalEscapeListener();
  };
}

export function useMoteHaloEscapeLayer(active: boolean, onEscape: (event: KeyboardEvent) => void): void {
  const onEscapeRef = useRef(onEscape);
  onEscapeRef.current = onEscape;

  useEffect(() => {
    if (!active) return;
    return registerMoteHaloEscapeLayer((event) => onEscapeRef.current(event));
  }, [active]);
}

/* -------------------------------------------------------------------------- */
/* 动态同层叠放分配器 & 活跃弹层计数                                           */
/* -------------------------------------------------------------------------- */

let overlayOrderSeed = 0;
const activeOverlayIds = new Set<number>();

export function acquireOverlayStackOrder(): { readonly id: number; readonly order: number } {
  const id = ++overlayOrderSeed;
  activeOverlayIds.add(id);
  // 控制同层内偏置在 1..90 之间，避免跨越下一层阶梯
  const order = ((id - 1) % 90) + 1;
  return { id, order };
}

export function releaseOverlayStackOrder(id: number): void {
  activeOverlayIds.delete(id);
  if (activeOverlayIds.size === 0) {
    overlayOrderSeed = 0;
  }
}

export function getActiveDeclarativeOverlayCount(): number {
  return activeOverlayIds.size;
}

export function useOverlayStackOrder(open: boolean): number {
  const tokenRef = useRef<{ readonly id: number; readonly order: number } | null>(null);
  const lastOrderRef = useRef<number>(1);
  if (open && !tokenRef.current) {
    tokenRef.current = acquireOverlayStackOrder();
    lastOrderRef.current = tokenRef.current.order;
  }
  useEffect(() => {
    if (!open && tokenRef.current) {
      releaseOverlayStackOrder(tokenRef.current.id);
      tokenRef.current = null;
    }
  }, [open]);

  useEffect(
    () => () => {
      if (tokenRef.current) {
        releaseOverlayStackOrder(tokenRef.current.id);
        tokenRef.current = null;
      }
    },
    [],
  );

  return tokenRef.current?.order ?? lastOrderRef.current;
}

/* -------------------------------------------------------------------------- */
/* Tab 焦点陷阱与关后焦点归位                                                  */
/* -------------------------------------------------------------------------- */

const FOCUSABLE_SELECTOR = [
  "a[href]",
  "area[href]",
  "button:not([disabled])",
  'input:not([disabled]):not([type="hidden"])',
  "select:not([disabled])",
  "textarea:not([disabled])",
  '[tabindex]:not([tabindex="-1"])',
  '[contenteditable="true"]',
].join(", ");

export function getFocusableElements(container: HTMLElement | null): HTMLElement[] {
  if (!container) return [];
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
    (el) => !el.hidden && el.getAttribute("aria-hidden") !== "true" && !el.closest("[hidden]"),
  );
}

export function focusInitialElement(container: HTMLElement | null): void {
  if (!container) return;
  const preferred = container.querySelector<HTMLElement>('[data-autofocus="true"]:not([disabled])');
  if (preferred) {
    preferred.focus({ preventScroll: true });
    return;
  }
  container.focus({ preventScroll: true });
}

export function trapFocusOnTabKeyDown(
  e: React.KeyboardEvent | KeyboardEvent,
  container: HTMLElement | null,
): void {
  if (e.key !== "Tab" || !container) return;
  const focusables = getFocusableElements(container);
  if (focusables.length === 0) {
    e.preventDefault();
    container.focus({ preventScroll: true });
    return;
  }

  const first = focusables[0];
  const last = focusables[focusables.length - 1];
  const active = document.activeElement as HTMLElement | null;

  if (e.shiftKey) {
    if (!active || active === first || !container.contains(active)) {
      e.preventDefault();
      last.focus({ preventScroll: true });
    }
  } else if (!active || active === last || !container.contains(active)) {
    e.preventDefault();
    first.focus({ preventScroll: true });
  }
}

export function useFocusRestore(open: boolean): void {
  const prevActiveRef = useRef<HTMLElement | null>(null);
  const wasOpenRef = useRef(false);

  useEffect(() => {
    if (typeof document === "undefined") return;
    if (open && !wasOpenRef.current) {
      const current = document.activeElement;
      prevActiveRef.current = current instanceof HTMLElement ? current : null;
    } else if (!open && wasOpenRef.current) {
      const target = prevActiveRef.current;
      prevActiveRef.current = null;
      if (target && target.isConnected && !document.querySelector('[data-motehalo-overlay-layer="true"][data-state="open"]')) {
        queueMicrotask(() => {
          if (target.isConnected) {
            target.focus({ preventScroll: true });
          }
        });
      }
    }
    wasOpenRef.current = open;
  }, [open]);
}

/* -------------------------------------------------------------------------- */
/* 退场内容快照冻结（防止 open={Boolean(item)} 关闭退场期间闪白）              */
/* -------------------------------------------------------------------------- */

export function useRetainedValue<T>(value: T, active: boolean): T {
  const retainedRef = useRef<T>(value);
  if (active) {
    retainedRef.current = value;
  }
  return active ? value : retainedRef.current;
}

export interface RetainedPresenceResult<T> {
  readonly present: boolean;
  readonly open: boolean;
  readonly value: T | null;
}

/**
 * 统一退场驻留钩子：供按数据存在性切换的弹窗/浮层宿主复用。
 * 当 value 从非空变为 null/undefined 时，在退场动画期间保留最后快照并输出 open=false，
 * 播完对应动效时长后再真正卸载，彻底杜绝“打开有动画、关闭瞬间消失”。
 */
export function useRetainedPresence<T>(
  value: T | null | undefined,
  motion: MoteHaloOverlayMotion = "modal",
): RetainedPresenceResult<T> {
  const hasValue = value !== null && value !== undefined;
  const retainedRef = useRef<T | null>(hasValue ? value : null);
  if (hasValue) {
    retainedRef.current = value;
  }
  const [retainedPresent, setRetainedPresent] = useState<boolean>(hasValue);

  useEffect(() => {
    if (hasValue) {
      setRetainedPresent(true);
      return;
    }
    if (!retainedPresent) return;
    const waitMs = prefersReducedMotion() ? 16 : getOverlayExitMs(motion) + 60;
    const timer = setTimeout(() => {
      retainedRef.current = null;
      setRetainedPresent(false);
    }, waitMs);
    return () => clearTimeout(timer);
  }, [hasValue, retainedPresent, motion]);

  const present = hasValue || retainedPresent;
  return {
    present,
    open: hasValue,
    value: hasValue ? value : present ? retainedRef.current : null,
  };
}

/* -------------------------------------------------------------------------- */
/* 200ms 开启保护 + 前沿节流 + 关后透明防穿透护盾                              */
/* -------------------------------------------------------------------------- */

type ShieldListener = (active: boolean) => void;
const shieldListeners = new Set<ShieldListener>();
let shieldTimer: ReturnType<typeof setTimeout> | null = null;
let shieldActive = false;

function emitShield(next: boolean): void {
  if (shieldActive === next) return;
  shieldActive = next;
  for (const listener of shieldListeners) {
    listener(next);
  }
}

export function triggerMoteHaloDismissShield(durationMs = MOTEHALO_BACKDROP_THROTTLE_MS): void {
  if (typeof window === "undefined") return;
  if (shieldTimer !== null) {
    clearTimeout(shieldTimer);
    shieldTimer = null;
  }
  emitShield(true);
  shieldTimer = setTimeout(() => {
    shieldTimer = null;
    emitShield(false);
  }, durationMs);
}

function absorbPointer(e: React.SyntheticEvent): void {
  e.preventDefault();
  e.stopPropagation();
}

export const MoteHaloOverlayDismissShield: React.FC = () => {
  const shield = React.createElement("div", {
    "aria-hidden": "true",
    "data-motehalo-dismiss-shield": "true",
    onPointerDown: absorbPointer,
    onMouseDown: absorbPointer,
    onClick: absorbPointer,
    className: "pointer-events-auto fixed inset-0 bg-transparent",
    style: { zIndex: MOTEHALO_OVERLAY_RANK.dismissShield },
  });
  if (typeof document === "undefined") return shield;
  return createPortal(shield, document.body);
};

export const MoteHaloDismissShieldHost: React.FC = () => {
  const [active, setActive] = useState(shieldActive);
  useEffect(() => {
    const listener: ShieldListener = (next) => setActive(next);
    shieldListeners.add(listener);
    setActive(shieldActive);
    return () => {
      shieldListeners.delete(listener);
    };
  }, []);
  return active ? React.createElement(MoteHaloOverlayDismissShield) : null;
};

export interface BackdropDismissEventLike {
  stopPropagation?: () => void;
}

export function useBackdropDismiss(
  open: boolean,
  onClose: () => void,
  options?: {
    readonly guardMs?: number;
    readonly throttleMs?: number;
    readonly activateShield?: boolean;
  },
): {
  readonly trigger: (event?: BackdropDismissEventLike) => boolean;
  readonly localShieldActive: boolean;
} {
  const guardMs = options?.guardMs ?? MOTEHALO_BACKDROP_OPEN_GUARD_MS;
  const throttleMs = options?.throttleMs ?? MOTEHALO_BACKDROP_THROTTLE_MS;
  const activateShield = options?.activateShield ?? true;
  const openedAtRef = useRef<number>(open ? Date.now() : 0);
  const lastTriggeredAtRef = useRef<number>(0);
  const wasOpenRef = useRef<boolean>(open);
  const onCloseRef = useRef(onClose);
  const localTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [localShieldActive, setLocalShieldActive] = useState(false);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (open && !wasOpenRef.current) {
      openedAtRef.current = Date.now();
      lastTriggeredAtRef.current = 0;
    } else if (!open && wasOpenRef.current) {
      lastTriggeredAtRef.current = 0;
    }
    wasOpenRef.current = open;
  }, [open]);

  useEffect(
    () => () => {
      if (localTimerRef.current !== null) {
        clearTimeout(localTimerRef.current);
        localTimerRef.current = null;
      }
    },
    [],
  );

  const trigger = useCallback(
    (event?: BackdropDismissEventLike): boolean => {
      const now = Date.now();
      if (now - openedAtRef.current < guardMs) {
        event?.stopPropagation?.();
        return false;
      }
      if (lastTriggeredAtRef.current > 0 && now - lastTriggeredAtRef.current < throttleMs) {
        event?.stopPropagation?.();
        return false;
      }
      lastTriggeredAtRef.current = now;
      if (activateShield) {
        if (shieldListeners.size > 0) {
          triggerMoteHaloDismissShield(throttleMs);
        } else {
          if (localTimerRef.current !== null) clearTimeout(localTimerRef.current);
          setLocalShieldActive(true);
          localTimerRef.current = setTimeout(() => {
            localTimerRef.current = null;
            setLocalShieldActive(false);
          }, throttleMs);
        }
      }
      onCloseRef.current();
      return true;
    },
    [activateShield, guardMs, throttleMs],
  );

  return { trigger, localShieldActive };
}
