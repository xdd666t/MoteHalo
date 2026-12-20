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
    className="grid shrink-0 grid-cols-[1fr_auto_1fr] items-center gap-3 px-6 pt-3.5 pb-3 select-none transition-[border-color] duration-150"
    style={{
      ...(standaloneWindow ? DragRegionStyle : undefined),
      backgroundColor: "var(--usage-canvas)",
      borderBottom: isScrolled ? "1px solid var(--usage-card-border)" : "1px solid transparent",
    }}
  >
    <div className="flex min-w-0 items-center gap-2" data-testid="platform-usage-header-left-spacer">
      <BarChart3 size={16} className="shrink-0" style={{ color: "var(--usage-primary)" }} />
      <h2
        className="truncate text-[15px] font-semibold tracking-[-0.02em]"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        {t("aiUsage:header.title", { name: platformLabel })}
      </h2>
    </div>

    <div className="flex justify-center">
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
          className="inline-flex items-center gap-0.5 rounded-full p-[3px]"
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
                className="motehalo-focus-ring inline-flex h-[28px] items-center justify-center rounded-full px-3.5 text-[13px] whitespace-nowrap cursor-pointer transition-colors"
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
                    title={t("aiUsage:header.shiftBadgeTitle", { count: officialShiftCount })}
                  />
                )}
              </button>
            );
          })}
        </div>
      )}
    </div>

    <div className="flex items-center justify-end" data-testid="platform-usage-header-right-spacer">
      <div
        className="inline-flex items-center gap-1.5"
        data-no-drag="true"
        style={standaloneWindow ? NoDragStyle : undefined}
      >
        {!isSnapshotOnlyMode && (
          <button
            type="button"
            data-testid="platform-usage-toggle-currency"
            title={t("aiUsage:header.currencyTitle")}
            onClick={onToggleCurrency}
            className="motehalo-focus-ring inline-flex h-8 items-center rounded-full px-3 text-[12px] font-medium tabular-nums cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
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
              ? "hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger)]"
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
