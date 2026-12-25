import React from "react";
import { BarChart3, Minus, RefreshCw, Square, X } from "lucide-react";
import { MoteHaloIconButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

const DragRegionStyle = { WebkitAppRegion: "drag" } as React.CSSProperties;
const NoDragStyle = { WebkitAppRegion: "no-drag" } as React.CSSProperties;

export interface PlatformUsageHeaderProps {
  readonly platformLabel: string;
  readonly visibleTabs: ReadonlyArray<{ readonly id: string; readonly label: string }>;
  readonly activeTab: string;
  readonly officialShiftCount: number;
  readonly isSnapshotOnlyMode: boolean;
  readonly currency: string;
  readonly scanTitle: string;
  readonly scanning: boolean;
  readonly standaloneWindow: boolean;
  readonly isScrolled: boolean;
  readonly onStartWindowDrag?: () => void;
  readonly onSelectTab: (id: string) => void;
  readonly onToggleCurrency: () => void;
  readonly onManualScan: () => void;
  readonly onMinimize?: () => void;
  readonly onMaximize?: () => void;
  readonly onClose: () => void;
}

export const PlatformUsageHeader: React.FC<PlatformUsageHeaderProps> = ({
  platformLabel,
  visibleTabs,
  activeTab,
  officialShiftCount,
  isSnapshotOnlyMode,
  currency,
  scanTitle,
  scanning,
  standaloneWindow,
  isScrolled,
  onStartWindowDrag,
  onSelectTab,
  onToggleCurrency,
  onManualScan,
  onMinimize,
  onMaximize,
  onClose,
}) => {
  useAppLocale();
  return (
  <header
    data-testid="platform-usage-header"
    onMouseDown={
      standaloneWindow
        ? (e) => {
            if (e.button !== 0) return;
            if ((e.target as HTMLElement).closest('button, input, a, [role="tab"], [data-no-drag="true"]')) return;
            onStartWindowDrag?.();
          }
        : undefined
    }
    onDoubleClick={
      standaloneWindow && onMaximize
        ? (e) => {
            if (e.button !== 0) return;
            if ((e.target as HTMLElement).closest('button, input, a, [role="tab"], [data-no-drag="true"]')) return;
            onMaximize();
          }
        : undefined
    }
    className="flex shrink-0 flex-wrap items-center justify-between gap-x-2 gap-y-2 px-4 pt-3 pb-2.5 select-none transition-[border-color] duration-150 lg:grid lg:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] lg:gap-3 lg:px-6 lg:pt-3.5 lg:pb-3"
    style={{
      ...(standaloneWindow ? DragRegionStyle : undefined),
      backgroundColor: "var(--usage-canvas)",
      borderBottom: isScrolled ? "1px solid var(--usage-card-border)" : "1px solid transparent",
    }}
  >
    <div className="order-1 flex min-w-0 flex-1 items-center gap-2 lg:order-none lg:flex-none" data-testid="platform-usage-header-left-spacer">
      <BarChart3 size={16} className="shrink-0" style={{ color: "var(--usage-primary)" }} />
      <h2
        title={t("aiUsage:header.title", { name: platformLabel })}
        className="truncate text-[15px] font-semibold tracking-[-0.02em]"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        {t("aiUsage:header.title", { name: platformLabel })}
      </h2>
    </div>

    <div className="order-3 flex w-full min-w-0 justify-center lg:order-none lg:w-auto lg:shrink-0" data-testid="platform-usage-header-tabs-wrap">
      {visibleTabs.length > 0 && (
        <div
          role="tablist"
          aria-label={t("aiUsage:header.tablistAria")}
          data-no-drag="true"
          style={{
            ...(standaloneWindow ? NoDragStyle : undefined),
            backgroundColor: "var(--usage-pill-track)",
            border: "1px solid var(--usage-card-border)",
          }}
          className="inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-full p-[3px]"
        >
          {visibleTabs.map((tab) => {
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                data-testid={`platform-usage-tab-${tab.id}`}
                onClick={() => onSelectTab(tab.id)}
                className="motehalo-focus-ring inline-flex h-[28px] shrink-0 items-center justify-center rounded-full px-2.5 text-[12px] whitespace-nowrap cursor-pointer transition-colors sm:text-[12.5px] lg:px-3.5 lg:text-[13px]"
                style={{
                  fontWeight: active ? 500 : 400,
                  backgroundColor: active ? "var(--usage-pill-active)" : "transparent",
                  color: active ? "var(--motehalo-text-primary)" : "var(--motehalo-text-secondary)",
                  boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
                }}
              >
                {tab.label}
                {tab.id === "weekly_history" && officialShiftCount > 0 && (
                  <span
                    className="ml-1.5 inline-block h-1.5 w-1.5 rounded-full"
                    style={{ backgroundColor: "var(--motehalo-warning)" }}
                    title={officialShiftCount === 1 ? t("aiUsage:header.shiftBadgeTitleOne") : t("aiUsage:header.shiftBadgeTitle", { count: officialShiftCount })}
                  />
                )}
              </button>
            );
          })}
        </div>
      )}
    </div>

    <div className="order-2 flex shrink-0 items-center justify-end lg:order-none" data-testid="platform-usage-header-right-spacer">
      <div
        className="inline-flex shrink-0 items-center gap-1 lg:gap-1.5"
        data-no-drag="true"
        style={standaloneWindow ? NoDragStyle : undefined}
      >
        {!isSnapshotOnlyMode && (
          <button
            type="button"
            data-testid="platform-usage-toggle-currency"
            title={t("aiUsage:header.currencyTitle")}
            onClick={onToggleCurrency}
            className="motehalo-focus-ring inline-flex h-8 shrink-0 items-center whitespace-nowrap rounded-full px-2.5 text-[12px] font-medium tabular-nums cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] lg:px-3"
            style={{
              backgroundColor: "var(--usage-card-bg)",
              color: "var(--motehalo-text-secondary)",
              border: "1px solid var(--usage-card-border)",
            }}
          >
            {currency === "USD" ? "USD $" : "CNY ¥"}
          </button>
        )}
        <MoteHaloIconButton
          title={scanTitle}
          aria-label={t("aiUsage:header.rescanAria")}
          data-testid="platform-usage-rescan"
          disabled={scanning}
          onClick={onManualScan}
          className="rounded-full"
        >
          <RefreshCw size={14} className={scanning ? "animate-spin" : ""} />
        </MoteHaloIconButton>

        {standaloneWindow && (onMinimize || onMaximize) && (
          <span className="mx-0.5 h-4 w-px shrink-0" style={{ backgroundColor: "var(--usage-card-border)" }} />
        )}

        {standaloneWindow && onMinimize && (
          <button
            type="button"
            aria-label={t("aiUsage:header.minimizeAria")}
            title={t("aiUsage:header.minimizeTitle")}
            data-testid="platform-usage-minimize"
            onClick={onMinimize}
            className="motehalo-focus-ring inline-flex h-8 w-8 items-center justify-center rounded-full cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <Minus size={14} />
          </button>
        )}
        {standaloneWindow && onMaximize && (
          <button
            type="button"
            aria-label={t("aiUsage:header.maximizeAria")}
            title={t("aiUsage:header.maximizeTitle")}
            data-testid="platform-usage-maximize"
            onClick={onMaximize}
            className="motehalo-focus-ring inline-flex h-8 w-8 items-center justify-center rounded-full cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <Square size={12} />
          </button>
        )}

        <button
          type="button"
          aria-label={t("aiUsage:header.closeAria")}
          title={t("aiUsage:header.closeTitle")}
          data-testid="platform-usage-close"
          onClick={onClose}
          className={`motehalo-focus-ring inline-flex h-8 w-8 items-center justify-center rounded-full cursor-pointer transition-colors ${
            standaloneWindow
              ? "hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger-text)]"
              : "hover:bg-[var(--motehalo-surface-subtle)]"
          }`}
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <X size={16} />
        </button>
      </div>
    </div>
  </header>
  );
};
