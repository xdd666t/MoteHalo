import React from "react";
import { Check, Pin, PinOff } from "lucide-react";
import { PlatformBrandIcon, type PlatformDescriptor } from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";

export interface PopoverPlatformOverflowPanelProps {
  readonly open: boolean;
  readonly panelRef: React.RefObject<HTMLDivElement | null>;
  readonly allPlatformIds: readonly string[];
  readonly descById: ReadonlyMap<string, PlatformDescriptor>;
  readonly activePlatform: string;
  readonly pinnedSet: ReadonlySet<string>;
  readonly platformCounts: Readonly<Record<string, number>>;
  readonly unpinnedCount: number;
  readonly resolveLabel: (pid: string) => string;
  readonly resolveSoftBg: (pid: string) => string;
  readonly resolveAccent: (pid: string) => string;
  readonly onSelectPlatform: (pid: string) => void;
  readonly onTogglePlatformPinned: (pid: string) => void;
  readonly onPinAllPlatforms: () => void;
}

export const PopoverPlatformOverflowPanel: React.FC<PopoverPlatformOverflowPanelProps> = ({
  open,
  panelRef,
  allPlatformIds,
  descById,
  activePlatform,
  pinnedSet,
  platformCounts,
  unpinnedCount,
  resolveLabel,
  resolveSoftBg,
  resolveAccent,
  onSelectPlatform,
  onTogglePlatformPinned,
  onPinAllPlatforms,
}) => {
  useAppLocale();
  return (
  <div
    ref={panelRef}
    role="dialog"
    aria-label={t("aiOverview:popover.overflowPanelAria")}
    data-testid="popover-platform-overflow-panel"
    data-state={open ? "open" : "closed"}
    data-side="bottom"
    className="motehalo-popover-surface absolute left-2.5 right-2.5 top-[42px] z-50 flex flex-col gap-2 rounded-[12px] p-2.5"
    style={{
      backgroundColor: "var(--motehalo-surface)",
      border: "1px solid var(--motehalo-border)",
      boxShadow: "var(--motehalo-shadow-float)",
      transformOrigin: "top right",
    }}
  >
    <div className="flex items-center justify-between gap-2 px-1">
      <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("aiOverview:popover.overflowHeading")}
      </span>
      <span data-testid="popover-platform-count-label" className="font-mono text-[10px] font-semibold tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {pinnedSet.size}/{allPlatformIds.length}
      </span>
    </div>

    <div className="flex max-h-[248px] flex-col gap-0.5 overflow-y-auto">
      {allPlatformIds.map((pid) => {
        const desc = descById.get(pid);
        const label = resolveLabel(pid);
        const active = pid === activePlatform;
        const pinned = pinnedSet.has(pid);
        const count = platformCounts[pid] ?? 0;
        return (
          <div
            key={pid}
            data-testid={`popover-platform-menu-row-${pid}`}
            className="flex items-center justify-between gap-1 rounded-[8px] px-1.5 py-1 transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ backgroundColor: active ? "var(--motehalo-accent-soft)" : undefined }}
          >
            <button
              type="button"
              data-testid={`popover-platform-menu-switch-${pid}`}
              onClick={() => onSelectPlatform(pid)}
              className="motehalo-focus-ring flex min-w-0 flex-1 items-center gap-2 rounded-[6px] py-0.5 text-left text-xs font-medium cursor-pointer"
              style={{ color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)" }}
            >
              <span
                className="flex h-5 w-5 shrink-0 items-center justify-center rounded-[6px]"
                style={{ backgroundColor: resolveSoftBg(pid), color: resolveAccent(pid) }}
              >
                <PlatformBrandIcon platformId={pid} descriptor={desc} size={12} />
              </span>
              <span className="truncate">{label}</span>
              <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {count}
              </span>
              {!pinned && (
                <span
                  className="shrink-0 rounded px-1 py-0.5 text-[9px] leading-none font-medium"
                  style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)", border: "1px solid var(--motehalo-border)" }}
                >
                  {t("aiOverview:popover.unpinnedBadge")}
                </span>
              )}
              {active && <Check size={12} className="ml-auto shrink-0" />}
            </button>

            <button
              type="button"
              data-testid={`popover-platform-pin-${pid}`}
              title={
                pinned
                  ? t("aiOverview:popover.unpinTitle", { name: label })
                  : t("aiOverview:popover.pinTitle", { name: label })
              }
              aria-label={
                pinned
                  ? t("aiOverview:popover.unpinAria", { name: label })
                  : t("aiOverview:popover.pinAria", { name: label })
              }
              onClick={() => onTogglePlatformPinned(pid)}
              className="motehalo-focus-ring inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-black/5"
              style={{ color: pinned ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}
            >
              {pinned ? <Pin size={12} /> : <PinOff size={12} />}
            </button>
          </div>
        );
      })}
    </div>

    <div
      className="flex items-center justify-between gap-2 pt-1.5 text-[10px]"
      style={{ borderTop: "1px solid var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}
    >
      <span>{t("aiOverview:popover.overflowFooterHint")}</span>
      {unpinnedCount > 0 && (
        <button type="button" data-testid="popover-platform-show-all" onClick={onPinAllPlatforms} className="shrink-0 font-medium cursor-pointer hover:underline" style={{ color: "var(--motehalo-accent-text)" }}>
          {t("aiOverview:popover.pinAll")}
        </button>
      )}
    </div>
  </div>
  );
};
