import type React from "react";
import { createStore } from "zustand/vanilla";
import { getOverlayExitMs, prefersReducedMotion, type MoteHaloOverlayMotion } from "./motionTokens";
import type { MoteHaloDialogSize } from "./modal/MoteHaloDialogSurface";
import { getActiveDeclarativeOverlayCount } from "./overlayStack";

export interface MoteHaloDialogRenderActions {
  readonly dismiss: <TResult = unknown>(result?: TResult) => Promise<void>;
  readonly nudging: boolean;
}

export interface ShowMoteHaloDialogOptions {
  readonly tag?: string;
  readonly title?: string;
  readonly subtitle?: string;
  readonly icon?: React.ReactNode;
  readonly headerExtra?: React.ReactNode;
  readonly customHeader?: React.ReactNode;
  readonly size?: MoteHaloDialogSize;
  readonly maxWidth?: string;
  readonly fixedHeight?: string;
  readonly maxHeight?: string;
  readonly motion?: MoteHaloOverlayMotion;
  readonly dismissible?: boolean;
  readonly closeOnBackdrop?: boolean;
  readonly closeOnEscape?: boolean;
  readonly permanent?: boolean;
  readonly bindPage?: boolean;
  readonly bare?: boolean;
  readonly testId?: string;
  readonly footer?: React.ReactNode | ((actions: MoteHaloDialogRenderActions) => React.ReactNode);
  readonly render: (actions: MoteHaloDialogRenderActions) => React.ReactNode;
  readonly onDismiss?: () => void;
}

export interface ImperativeDialogEntry {
  readonly instanceId: number;
  readonly tag: string;
  readonly open: boolean;
  readonly options: ShowMoteHaloDialogOptions;
  readonly resolve: (value: unknown) => void;
  settled: boolean;
  exitTimer: ReturnType<typeof setTimeout> | null;
}

interface ImperativeOverlayState {
  readonly entries: readonly ImperativeDialogEntry[];
}

export const imperativeOverlayStore = createStore<ImperativeOverlayState>()(() => ({
  entries: [],
}));

let nextInstanceId = 1;
let autoTagSeed = 1;

function clearExitTimer(entry: ImperativeDialogEntry): void {
  if (entry.exitTimer !== null) {
    clearTimeout(entry.exitTimer);
    entry.exitTimer = null;
  }
}

function settleEntry(entry: ImperativeDialogEntry, result: unknown): void {
  if (entry.settled) return;
  entry.settled = true;
  entry.resolve(result);
  entry.options.onDismiss?.();
}

function removeEntryNow(instanceId: number): void {
  imperativeOverlayStore.setState((state) => {
    const target = state.entries.find((e) => e.instanceId === instanceId);
    if (!target) return state;
    clearExitTimer(target);
    return { entries: state.entries.filter((e) => e.instanceId !== instanceId) };
  });
}

export function closeImperativeEntry(
  instanceId: number,
  result?: unknown,
  immediate = false,
): void {
  const current = imperativeOverlayStore.getState().entries.find((e) => e.instanceId === instanceId);
  if (!current) return;

  settleEntry(current, result);

  if (immediate) {
    removeEntryNow(instanceId);
    return;
  }

  if (current.open) {
    imperativeOverlayStore.setState((state) => ({
      entries: state.entries.map((e) => (e.instanceId === instanceId ? { ...e, open: false } : e)),
    }));
  }

  const latest = imperativeOverlayStore.getState().entries.find((e) => e.instanceId === instanceId);
  if (!latest) return;
  clearExitTimer(latest);
  const exitWaitMs = prefersReducedMotion() ? 16 : getOverlayExitMs(latest.options.motion ?? "modal") + 60;
  latest.exitTimer = setTimeout(() => {
    removeEntryNow(instanceId);
  }, exitWaitMs);
}

/**
 * 原地热更新已挂载的命令式弹窗（零动画重播、零闪烁）。
 */
export function updateMoteHaloDialog(tag: string, patch: Partial<ShowMoteHaloDialogOptions>): boolean {
  let updated = false;
  imperativeOverlayStore.setState((state) => {
    const idx = state.entries.findIndex((e) => e.tag === tag && e.open);
    if (idx < 0) return state;
    updated = true;
    const next = [...state.entries];
    const target = next[idx]!;
    next[idx] = { ...target, options: { ...target.options, ...patch } };
    return { entries: next };
  });
  return updated;
}

/**
 * 弹出与声明式 MoteHaloDialogFrame 100% 同源的命令式弹窗（基于 Radix MoteHaloOverlayPortal 渲染）。
 */
export function showMoteHaloDialog<T = unknown>(
  options: ShowMoteHaloDialogOptions,
): Promise<T | undefined> {
  const tag = options.tag ?? `motehalo-imp-${autoTagSeed++}`;

  // 同 tag 已处于开启态时原地热更新，不重挂载、不重播入场动画
  const existing = imperativeOverlayStore.getState().entries.find((e) => e.tag === tag && e.open);
  if (existing) {
    imperativeOverlayStore.setState((state) => ({
      entries: state.entries.map((e) =>
        e.instanceId === existing.instanceId ? { ...e, options } : e,
      ),
    }));
    return Promise.resolve(undefined);
  }

  return new Promise<T | undefined>((resolve) => {
    const entry: ImperativeDialogEntry = {
      instanceId: nextInstanceId++,
      tag,
      open: true,
      options,
      resolve: (value) => resolve(value as T | undefined),
      settled: false,
      exitTimer: null,
    };
    imperativeOverlayStore.setState((state) => ({
      entries: [...state.entries, entry],
    }));
  });
}

export function dismissMoteHaloDialog<T = unknown>(
  tagOrOptions?: string | { readonly tag?: string; readonly result?: T; readonly force?: boolean },
): Promise<void> {
  const tag = typeof tagOrOptions === "string" ? tagOrOptions : tagOrOptions?.tag;
  const result = typeof tagOrOptions === "string" ? undefined : tagOrOptions?.result;
  const force = typeof tagOrOptions === "string" ? true : Boolean(tagOrOptions?.force);

  const entries = imperativeOverlayStore.getState().entries;
  if (tag) {
    const targets = entries.filter((e) => e.tag === tag);
    for (const target of targets) {
      closeImperativeEntry(target.instanceId, result, force);
    }
    return Promise.resolve();
  }

  if (force) {
    for (const target of [...entries]) {
      closeImperativeEntry(target.instanceId, result, true);
    }
    return Promise.resolve();
  }

  const topOpen = [...entries].reverse().find((e) => e.open);
  if (topOpen) {
    closeImperativeEntry(topOpen.instanceId, result, false);
  }
  return Promise.resolve();
}

/**
 * 感知当前是否存在任意活跃顶层弹层（声明式 Radix 弹层 + 命令式 Radix 弹层）。
 */
export function checkMoteHaloOverlayExist(tag?: string): boolean {
  const entries = imperativeOverlayStore.getState().entries;
  if (tag) {
    return entries.some((e) => e.tag === tag && e.open);
  }
  return getActiveDeclarativeOverlayCount() > 0 || entries.some((e) => e.open);
}
