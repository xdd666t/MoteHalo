import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, ExternalLink, LayoutGrid, RefreshCw, X } from "lucide-react";
import { PlatformBrandIcon, getAIPlatformPlugin, type PlatformDescriptor } from "@motehalo/ai-sdk";
import { useRetainedPresence } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../locales/zh-CN";
import { PopoverPlatformOverflowPanel } from "./PopoverPlatformOverflowPanel";

export interface PopoverPlatformHeaderProps {
  readonly catalog: readonly PlatformDescriptor[];
  readonly activePlatform: string;
  readonly pinnedPlatforms: readonly string[];
  readonly platformCounts: Readonly<Record<string, number>>;
  readonly initialLoading?: boolean;
  readonly refreshing: boolean;
  readonly onSelectPlatform: (platform: string) => void;
  readonly onTogglePlatformPinned: (platform: string) => void;
  readonly onPinAllPlatforms: () => void;
  readonly onRefresh: () => void;
  readonly onOpenMainWindow: () => void;
  readonly onClose: () => void;
}

export const PopoverPlatformHeader: React.FC<PopoverPlatformHeaderProps> = ({
  catalog,
  activePlatform,
  pinnedPlatforms,
  platformCounts,
  initialLoading = false,
  refreshing,
  onSelectPlatform,
  onTogglePlatformPinned,
  onPinAllPlatforms,
  onRefresh,
  onOpenMainWindow,
  onClose,
}) => {
  useAppLocale();
  const [menuOpen, setMenuOpen] = useState(false);
  const [scrollOverflow, setScrollOverflow] = useState<{ left: boolean; right: boolean }>({ left: false, right: false });
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  const tablistRef = useRef<HTMLDivElement | null>(null);
  const tabBtnRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const hasCenteredRef = useRef(false);

  useEffect(() => {
    if (!menuOpen) return;
    const onDocDown = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (panelRef.current?.contains(target) || triggerRef.current?.contains(target)) return;
      setMenuOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setMenuOpen(false);
      }
    };
    document.addEventListener("mousedown", onDocDown, true);
    document.addEventListener("keydown", onKey, true);
    return () => {
      document.removeEventListener("mousedown", onDocDown, true);
      document.removeEventListener("keydown", onKey, true);
    };
  }, [menuOpen]);

  const descById = useMemo(() => new Map(catalog.map((d) => [d.id, d])), [catalog]);
  const allPlatformIds = useMemo(() => catalog.map((d) => d.id), [catalog]);
  const pinnedSet = useMemo(() => new Set<string>(pinnedPlatforms), [pinnedPlatforms]);

  const visibleTabs = useMemo<readonly string[]>(() => {
    if (pinnedPlatforms.length > 0) return pinnedPlatforms;
    const populated = allPlatformIds.filter((id) => (platformCounts[id] ?? 0) > 0);
    return populated.length > 0 ? populated : allPlatformIds.slice(0, 3);
  }, [pinnedPlatforms, platformCounts, allPlatformIds]);

  const activeInOverflow = Boolean(activePlatform && !visibleTabs.includes(activePlatform));
  const unpinnedCount = Math.max(0, allPlatformIds.length - pinnedSet.size);
  const visibleTabsKey = visibleTabs.join("|");

  const updateScrollOverflow = useCallback(() => {
    const el = tablistRef.current;
    if (!el) {
      setScrollOverflow((prev) => (prev.left || prev.right ? { left: false, right: false } : prev));
      return;
    }
    const maxScroll = Math.max(0, el.scrollWidth - el.clientWidth);
    const left = el.scrollLeft > 2;
    const right = maxScroll > 2 && el.scrollLeft < maxScroll - 2;
    setScrollOverflow((prev) => (prev.left === left && prev.right === right ? prev : { left, right }));
  }, []);

  useEffect(() => {
    if (initialLoading) return;
    const listEl = tablistRef.current;
    if (!listEl) return;

    const centerActiveTab = () => {
      const activeBtn = tabBtnRefs.current.get(activePlatform);
      if (activeBtn) {
        const maxScroll = Math.max(0, listEl.scrollWidth - listEl.clientWidth);
        if (maxScroll > 0) {
          const listRect = listEl.getBoundingClientRect();
          const tabRect = activeBtn.getBoundingClientRect();
          const targetLeft =
            listRect.width > 0 && tabRect.width > 0
              ? listEl.scrollLeft + (tabRect.left + tabRect.width / 2 - (listRect.left + listRect.width / 2))
              : activeBtn.offsetLeft + activeBtn.offsetWidth / 2 - listEl.clientWidth / 2;
          const clampedLeft = Math.max(0, Math.min(maxScroll, Math.round(targetLeft)));
          const behavior: ScrollBehavior = hasCenteredRef.current ? "smooth" : "auto";
          if (typeof listEl.scrollTo === "function") listEl.scrollTo({ left: clampedLeft, behavior });
          else listEl.scrollLeft = clampedLeft;
        }
        hasCenteredRef.current = true;
      }
      updateScrollOverflow();
    };

    centerActiveTab();
    const rafId = typeof requestAnimationFrame === "function" ? requestAnimationFrame(centerActiveTab) : 0;
    return () => {
      if (rafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rafId);
    };
  }, [activePlatform, visibleTabsKey, initialLoading, updateScrollOverflow]);

  useEffect(() => {
    if (initialLoading) return;
    const listEl = tablistRef.current;
    if (!listEl) return;
    const onWheel = (e: WheelEvent) => {
      if (listEl.scrollWidth <= listEl.clientWidth) return;
      const delta = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY;
      if (delta === 0) return;
      e.preventDefault();
      listEl.scrollLeft += delta;
      updateScrollOverflow();
    };
    listEl.addEventListener("wheel", onWheel, { passive: false });
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(() => updateScrollOverflow()) : null;
    ro?.observe(listEl);
    return () => {
      listEl.removeEventListener("wheel", onWheel);
      ro?.disconnect();
    };
  }, [initialLoading, visibleTabsKey, updateScrollOverflow]);

  const scrollTabsBy = (direction: -1 | 1) => {
    const listEl = tablistRef.current;
    if (!listEl) return;
    const step = Math.max(88, Math.round(listEl.clientWidth * 0.65));
    const maxScroll = Math.max(0, listEl.scrollWidth - listEl.clientWidth);
    const nextLeft = Math.max(0, Math.min(maxScroll, listEl.scrollLeft + direction * step));
    if (typeof listEl.scrollTo === "function") listEl.scrollTo({ left: nextLeft, behavior: "smooth" });
    else listEl.scrollLeft = nextLeft;
    updateScrollOverflow();
  };

  const resolveLabel = (pid: string) => getAIPlatformPlugin(pid)?.displayName ?? descById.get(pid)?.displayName ?? pid;
  const resolveShort = (pid: string) => getAIPlatformPlugin(pid)?.shortName ?? descById.get(pid)?.shortName ?? pid;
  const resolveSoftBg = (pid: string) =>
    getAIPlatformPlugin(pid)?.brandSoftBg ?? descById.get(pid)?.brandSoftBg ?? "var(--motehalo-accent-soft)";
  const resolveAccent = (pid: string) =>
    getAIPlatformPlugin(pid)?.brandColorLight ?? descById.get(pid)?.brandColorLight ?? "var(--motehalo-accent)";
  const activeLabel = resolveLabel(activePlatform);
  const menuPresence = useRetainedPresence(menuOpen ? true : null, "popover");

  return (
    <div
      data-testid="popover-header"
      className="relative flex h-[44px] shrink-0 items-center justify-between gap-1.5 px-2.5"
      style={{ backgroundColor: "var(--motehalo-surface)", borderBottom: "1px solid var(--motehalo-border)" }}
    >
      {initialLoading ? (
        <div
          data-testid="popover-header-skeleton-tabs"
          className="inline-flex h-[30px] items-center gap-1 rounded-full p-[3px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <span className="motehalo-shimmer h-[22px] w-[52px] rounded-full" />
          <span className="motehalo-shimmer-accent h-[22px] w-[42px] rounded-full" />
          <span className="motehalo-shimmer h-[22px] w-[42px] rounded-full" />
          <span className="motehalo-shimmer h-[22px] w-[22px] rounded-full" />
        </div>
      ) : (
        <div
          className="inline-flex h-[30px] min-w-0 max-w-full items-center gap-0.5 rounded-full p-[3px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="relative flex min-w-0 flex-1 items-center overflow-hidden rounded-full">
            {scrollOverflow.left && (
              <button
                type="button"
                data-testid="popover-tabs-scroll-left"
                aria-label={t("aiOverview:popover.scrollLeftAria")}
                title={t("aiOverview:popover.scrollLeftTitle")}
                onClick={() => scrollTabsBy(-1)}
                className="motehalo-focus-ring absolute left-0 top-0 bottom-0 z-10 inline-flex w-[22px] items-center justify-start rounded-l-full pl-0.5 cursor-pointer transition-opacity"
                style={{ background: "linear-gradient(90deg, var(--motehalo-surface-subtle) 62%, transparent 100%)", color: "var(--motehalo-text-secondary)" }}
              >
                <ChevronLeft size={12} className="shrink-0" />
              </button>
            )}
            <div
              ref={tablistRef}
              role="tablist"
              aria-label={t("aiOverview:popover.tablistAria")}
              onScroll={updateScrollOverflow}
              className="flex w-full min-w-0 flex-nowrap items-center gap-0.5 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
            >
              {visibleTabs.map((pid) => {
                const active = pid === activePlatform;
                const count = platformCounts[pid] ?? 0;
                const desc = descById.get(pid);
                return (
                  <button
                    key={pid}
                    ref={(node) => {
                      if (node) tabBtnRefs.current.set(pid, node);
                      else tabBtnRefs.current.delete(pid);
                    }}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    data-testid={`popover-tab-${pid}`}
                    title={t("aiOverview:popover.tabTooltip", { name: resolveLabel(pid), count })}
                    onClick={() => onSelectPlatform(pid)}
                    className="motehalo-focus-ring inline-flex h-[24px] shrink-0 items-center gap-1 rounded-full px-2 text-[11px] whitespace-nowrap cursor-pointer transition-all"
                    style={{
                      backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
                      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                      fontWeight: active ? 600 : 500,
                      boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
                    }}
                  >
                    <PlatformBrandIcon platformId={pid} descriptor={desc} size={11.5} />
                    <span>{resolveShort(pid)}</span>
                  </button>
                );
              })}
            </div>
            {scrollOverflow.right && (
              <button
                type="button"
                data-testid="popover-tabs-scroll-right"
                aria-label={t("aiOverview:popover.scrollRightAria")}
                title={t("aiOverview:popover.scrollRightTitle")}
                onClick={() => scrollTabsBy(1)}
                className="motehalo-focus-ring absolute right-0 top-0 bottom-0 z-10 inline-flex w-[22px] items-center justify-end rounded-r-full pr-0.5 cursor-pointer transition-opacity"
                style={{ background: "linear-gradient(270deg, var(--motehalo-surface-subtle) 62%, transparent 100%)", color: "var(--motehalo-text-secondary)" }}
              >
                <ChevronRight size={12} className="shrink-0" />
              </button>
            )}
          </div>

          <button
            ref={triggerRef}
            type="button"
            data-testid="popover-platform-overflow-trigger"
            aria-expanded={menuOpen}
            aria-haspopup="dialog"
            aria-label={t("aiOverview:popover.overflowAria")}
            title={
              unpinnedCount > 0
                ? t("aiOverview:popover.overflowTitleUnpinned", { count: unpinnedCount })
                : t("aiOverview:popover.overflowTitleAllPinned")
            }
            onClick={() => setMenuOpen((v) => !v)}
            className={`motehalo-focus-ring inline-flex h-[24px] shrink-0 items-center justify-center gap-1 rounded-full text-[11px] whitespace-nowrap cursor-pointer transition-all ${activeInOverflow ? "px-2 font-semibold" : "w-[24px]"}`}
            style={{
              backgroundColor: activeInOverflow || menuOpen ? "var(--motehalo-surface)" : "transparent",
              color: activeInOverflow || menuOpen ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)",
              boxShadow: activeInOverflow || menuOpen ? "var(--motehalo-shadow-pill)" : "none",
            }}
          >
            <LayoutGrid size={11.5} className="shrink-0" />
            {activeInOverflow && <span data-testid="popover-platform-overflow-active-label">{resolveShort(activePlatform)}</span>}
          </button>
        </div>
      )}

      <div className="flex shrink-0 items-center gap-0.5">
        <button
          type="button"
          data-testid="popover-refresh-btn"
          title={t("aiOverview:popover.refreshTitle", { name: activeLabel })}
          aria-label={t("aiOverview:popover.refreshAria")}
          disabled={refreshing || initialLoading}
          onClick={onRefresh}
          className="motehalo-focus-ring inline-flex h-[26px] w-[26px] items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-45"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <RefreshCw size={12.5} className={refreshing || initialLoading ? "animate-spin" : ""} />
        </button>
        <button
          type="button"
          data-testid="popover-open-main-window"
          title={t("aiOverview:popover.openMainTitle", { name: activeLabel })}
          aria-label={t("aiOverview:popover.openMainAria")}
          onClick={onOpenMainWindow}
          className="motehalo-focus-ring inline-flex h-[26px] w-[26px] items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <ExternalLink size={12.5} />
        </button>
        <button
          type="button"
          title={t("aiOverview:popover.closeTitle")}
          aria-label={t("aiOverview:popover.closeAria")}
          onClick={onClose}
          className="motehalo-focus-ring inline-flex h-[26px] w-[26px] items-center justify-center rounded-[7px] cursor-pointer transition-colors hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger)]"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <X size={13} />
        </button>
      </div>

      {menuPresence.present && (
        <PopoverPlatformOverflowPanel
          open={menuPresence.open}
          panelRef={panelRef}
          allPlatformIds={allPlatformIds}
          descById={descById}
          activePlatform={activePlatform}
          pinnedSet={pinnedSet}
          platformCounts={platformCounts}
          unpinnedCount={unpinnedCount}
          resolveLabel={resolveLabel}
          resolveSoftBg={resolveSoftBg}
          resolveAccent={resolveAccent}
          onSelectPlatform={(pid) => {
            onSelectPlatform(pid);
            setMenuOpen(false);
          }}
          onTogglePlatformPinned={onTogglePlatformPinned}
          onPinAllPlatforms={onPinAllPlatforms}
        />
      )}
    </div>
  );
};
