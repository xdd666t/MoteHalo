import "../../locales/zh-CN";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { Maximize2, Play } from "lucide-react";
import {
  buildDegradeSandboxDocument,
  DEGRADE_PREVIEW_CONTROL_MSG,
  DEGRADE_PREVIEW_SETTLED_MSG,
} from "../engine/previewSandbox";

const MAX_CONCURRENT_SETTLES = 4;
const SETTLE_FALLBACK_MS = 450;

interface MountSlotTicket {
  readonly onGranted: () => void;
  granted: boolean;
  released: boolean;
}

let activeSettles = 0;
const waitingTickets: MountSlotTicket[] = [];

function drainMountQueue(): void {
  while (activeSettles < MAX_CONCURRENT_SETTLES && waitingTickets.length > 0) {
    const next = waitingTickets.shift();
    if (!next || next.released) continue;
    next.granted = true;
    activeSettles += 1;
    next.onGranted();
  }
}

function acquirePreviewMountSlot(onGranted: () => void): () => void {
  const ticket: MountSlotTicket = { onGranted, granted: false, released: false };
  if (activeSettles < MAX_CONCURRENT_SETTLES) {
    ticket.granted = true;
    activeSettles += 1;
    onGranted();
  } else {
    waitingTickets.push(ticket);
  }
  return () => {
    if (ticket.released) return;
    ticket.released = true;
    if (ticket.granted) {
      activeSettles = Math.max(0, activeSettles - 1);
      drainMountQueue();
      return;
    }
    const idx = waitingTickets.indexOf(ticket);
    if (idx >= 0) waitingTickets.splice(idx, 1);
  };
}

export function resetPreviewMountQueueForTest(): void {
  activeSettles = 0;
  waitingTickets.length = 0;
}

export interface CodexDegradeHtmlPreviewProps {
  readonly html: string;
  readonly accountLabel: string;
  readonly previewHeightCls: string;
  readonly scrollRootRef?: React.RefObject<HTMLDivElement | null>;
  readonly activePlay: boolean;
  readonly onHoverStart: () => void;
  readonly onHoverEnd: () => void;
  readonly onOpenDetail: () => void;
}

function postPreviewControl(iframe: HTMLIFrameElement | null, playing: boolean): void {
  try {
    iframe?.contentWindow?.postMessage(
      { type: DEGRADE_PREVIEW_CONTROL_MSG, paused: !playing },
      "*",
    );
  } catch {
    // 忽略跨域或已卸载 iframe 的瞬时通信异常
  }
}

export const CodexDegradeHtmlPreview: React.FC<CodexDegradeHtmlPreviewProps> = React.memo(
  ({
    html,
    accountLabel,
    previewHeightCls,
    scrollRootRef,
    activePlay,
    onHoverStart,
    onHoverEnd,
    onOpenDetail,
  }) => {
    useAppLocale();
    const containerRef = useRef<HTMLButtonElement | null>(null);
    const iframeRef = useRef<HTMLIFrameElement | null>(null);
    const releaseSlotRef = useRef<(() => void) | null>(null);
    const activePlayRef = useRef(activePlay);
    activePlayRef.current = activePlay;

    const hasIO = typeof IntersectionObserver !== "undefined";
    // @ephemeral-state: 缩略预览视口可见性（仅用于滚出视口时回收 iframe 内存）
    const [inViewport, setInViewport] = useState(!hasIO);
    // @ephemeral-state: 渐进挂载队列许可（防止 28+ 卡片首帧同时编译阻塞主线程）
    const [mountAllowed, setMountAllowed] = useState(false);
    // @ephemeral-state: 首帧稳定并完成动画冻结后的淡入标志
    const [settled, setSettled] = useState(false);

    const sandboxDoc = useMemo(
      () => buildDegradeSandboxDocument(html, { fitToViewport: true, thumbnailMode: true }),
      [html],
    );

    useEffect(() => {
      if (!hasIO) {
        setInViewport(true);
        return;
      }
      const el = containerRef.current;
      if (!el) return;
      const observer = new IntersectionObserver(
        (entries) => {
          const entry = entries[0];
          if (entry) setInViewport(entry.isIntersecting);
        },
        { root: scrollRootRef?.current ?? null, rootMargin: "40px 0px" },
      );
      observer.observe(el);
      return () => observer.disconnect();
    }, [hasIO, scrollRootRef]);

    useEffect(() => {
      if (!inViewport) {
        setMountAllowed(false);
        setSettled(false);
        releaseSlotRef.current?.();
        releaseSlotRef.current = null;
        return;
      }
      setSettled(false);
      let cancelled = false;
      const release = acquirePreviewMountSlot(() => {
        if (!cancelled) setMountAllowed(true);
      });
      releaseSlotRef.current = release;
      return () => {
        cancelled = true;
        release();
        if (releaseSlotRef.current === release) {
          releaseSlotRef.current = null;
        }
      };
    }, [inViewport, sandboxDoc]);

    useEffect(() => {
      if (!mountAllowed) return;
      let done = false;
      const markSettled = () => {
        if (done) return;
        done = true;
        setSettled(true);
        releaseSlotRef.current?.();
        releaseSlotRef.current = null;
        postPreviewControl(iframeRef.current, activePlayRef.current);
      };

      const onMessage = (ev: MessageEvent) => {
        const win = iframeRef.current?.contentWindow;
        if (!win || ev.source !== win) return;
        const data = ev.data as { type?: string } | null;
        if (data?.type === DEGRADE_PREVIEW_SETTLED_MSG) {
          markSettled();
        }
      };

      window.addEventListener("message", onMessage);
      const fallbackTimer = setTimeout(markSettled, SETTLE_FALLBACK_MS);
      return () => {
        window.removeEventListener("message", onMessage);
        clearTimeout(fallbackTimer);
      };
    }, [mountAllowed, sandboxDoc]);

    useEffect(() => {
      if (!mountAllowed) return;
      postPreviewControl(iframeRef.current, activePlay);
    }, [mountAllowed, activePlay, settled]);

    return (
      <button
        ref={containerRef}
        type="button"
        data-preview-playing={activePlay ? "true" : "false"}
        data-preview-settled={settled ? "true" : "false"}
        onMouseEnter={onHoverStart}
        onMouseLeave={onHoverEnd}
        onFocus={onHoverStart}
        onBlur={onHoverEnd}
        onClick={onOpenDetail}
        className={`motehalo-focus-ring group relative ${previewHeightCls} w-full shrink-0 cursor-pointer overflow-hidden rounded-[9px] text-left transition-[border-color,box-shadow] duration-150`}
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
          contain: "layout paint style",
        }}
      >
        {mountAllowed && (
          <iframe
            ref={iframeRef}
            aria-label={t("codex:degrade.results.sandboxTitle", { label: accountLabel })}
            sandbox="allow-scripts"
            srcDoc={sandboxDoc}
            className={`pointer-events-none h-full w-full border-0 bg-white transition-opacity duration-150 ${
              settled ? "opacity-100" : "opacity-0"
            }`}
          />
        )}
        <span className="pointer-events-none absolute right-1.5 bottom-1.5 inline-flex items-center gap-1 rounded-full bg-black/75 px-2 py-0.5 text-[10px] font-medium text-white opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100">
          {activePlay ? <Play size={9} className="fill-current" /> : <Maximize2 size={9} />}
          {t("codex:degrade.results.zoomPreview")}
        </span>
      </button>
    );
  },
);
