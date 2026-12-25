import React, { useRef } from "react";
import { AlarmClock, CalendarCheck2, Layers, Repeat, Search, Users, X } from "lucide-react";
import { cn } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import type { PlatformSubTab } from "@motehalo/ai-sdk";

export type RegionFilterValue = "all" | "cn" | "global";

export interface PlatformSubTabContext {
  readonly activeSubTab: PlatformSubTab;
  readonly accountsCount: number;
  readonly instancesCount: number;
  readonly wakeupCount: number;
  readonly hideAutomationTab?: boolean;
  readonly showWakeupTab?: boolean;
  readonly onChangeSubTab: (tab: PlatformSubTab) => void;
}

export interface RegionFilterContext {
  readonly value: RegionFilterValue;
  readonly cnCount: number;
  readonly globalCount: number;
  readonly onChange: (value: RegionFilterValue) => void;
}

export interface PlatformCheckinContext {
  readonly busy: boolean;
  readonly label?: string;
  readonly testId?: string;
  readonly onCheckinAll: () => void;
}

export const RegionFilterPill: React.FC<{ readonly context: RegionFilterContext }> = ({ context }) => {
  useAppLocale();
  return (
  <div
    data-testid="aihub-region-filter"
    role="group"
    aria-label={t("aiWorkbench:toolbar.regionFilterAria")}
    className="inline-flex h-8 shrink-0 items-center gap-0.5 rounded-[9px] p-0.5"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    {(
      [
        { id: "all", label: t("aiWorkbench:toolbar.regionAll") },
        { id: "cn", label: t("aiWorkbench:toolbar.regionCn", { count: context.cnCount }) },
        { id: "global", label: t("aiWorkbench:toolbar.regionGlobal", { count: context.globalCount }) },
      ] as readonly { id: RegionFilterValue; label: string }[]
    ).map((opt) => {
      const active = context.value === opt.id;
      return (
        <button
          key={opt.id}
          type="button"
          data-testid={`region-filter-${opt.id}`}
          aria-pressed={active}
          onClick={() => context.onChange(opt.id)}
          className="motehalo-focus-ring inline-flex h-[26px] shrink-0 items-center rounded-[7px] px-2 text-[11px] font-medium whitespace-nowrap cursor-pointer transition-colors"
          style={{
            backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
            color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
          }}
        >
          {opt.label}
        </button>
      );
    })}
  </div>
  );
};

export const PlatformSubTabs: React.FC<{ readonly context: PlatformSubTabContext }> = ({ context }) => {
  useAppLocale();
  return (
  <div
    data-testid="aihub-platform-subtabs"
    className="inline-flex h-8 shrink-0 items-center gap-0.5 rounded-[9px] p-0.5"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    {(
      [
        { id: "accounts", label: t("aiWorkbench:toolbar.subTabAccounts"), icon: <Users size={11} /> },
        { id: "instances", label: t("aiWorkbench:toolbar.subTabInstances"), icon: <Layers size={11} /> },
        ...(context.hideAutomationTab
          ? []
          : [{ id: "automation" as const, label: t("aiWorkbench:toolbar.subTabAutomation"), icon: <Repeat size={11} /> }]),
        ...(context.showWakeupTab
          ? [{ id: "wakeup" as const, label: t("aiWorkbench:toolbar.subTabWakeup"), icon: <AlarmClock size={11} /> }]
          : []),
      ] as readonly { id: PlatformSubTab; label: string; icon: React.ReactNode }[]
    ).map((tab) => {
      const active = context.activeSubTab === tab.id;
      return (
        <button
          key={tab.id}
          type="button"
          data-testid={`platform-subtab-${tab.id}`}
          onClick={() => context.onChangeSubTab(tab.id)}
          className="motehalo-focus-ring inline-flex h-[26px] shrink-0 items-center gap-1 rounded-[7px] px-2 text-[11px] font-medium whitespace-nowrap cursor-pointer transition-colors"
          style={{
            backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
            color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
          }}
        >
          {tab.icon}
          <span>{tab.label}</span>
        </button>
      );
    })}
  </div>
  );
};

export const PlatformCheckinAllButton: React.FC<{ readonly context: PlatformCheckinContext }> = ({ context }) => {
  useAppLocale();
  return (
  <button
    type="button"
    data-testid={context.testId ?? "ai-checkin-all"}
    disabled={context.busy}
    onClick={context.onCheckinAll}
    className="motehalo-focus-ring inline-flex h-8 shrink-0 items-center gap-1 rounded-[9px] px-2.5 text-xs font-medium whitespace-nowrap cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-50"
    style={{
      backgroundColor: "var(--motehalo-surface-subtle)",
      color: "var(--motehalo-text-secondary)",
      border: "1px solid var(--motehalo-border)",
    }}
  >
    <CalendarCheck2 size={13} />
    {context.label ?? t("aiWorkbench:toolbar.checkinAllDefault")}
  </button>
  );
};

export const ToolbarSearchInput: React.FC<{
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly placeholder?: string;
  readonly className?: string;
}> = ({
  value,
  onChange,
  placeholder,
  className,
}) => {
  useAppLocale();
  const resolvedPlaceholder = placeholder ?? t("aiWorkbench:toolbar.searchPlaceholder");
  const inputRef = useRef<HTMLInputElement | null>(null);
  const hasQuery = value.trim().length > 0;

  return (
    <div
      data-testid="ai-search-box"
      onClick={(e) => {
        if ((e.target as HTMLElement).closest("button")) return;
        inputRef.current?.focus();
      }}
      className={cn(
        "relative box-border flex h-8 min-h-8 w-[220px] xl:w-[240px] max-w-full shrink-0 items-center rounded-[9px] border px-2.5 leading-normal cursor-text transition-colors focus-within:[box-shadow:0_0_0_2px_var(--motehalo-accent-soft)]",
        hasQuery
          ? "border-[var(--motehalo-accent)] bg-[var(--motehalo-surface)]"
          : "border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] hover:border-[var(--motehalo-border-strong)] focus-within:border-[var(--motehalo-accent)] focus-within:bg-[var(--motehalo-surface)]",
        className,
      )}
    >
      <Search
        size={13}
        className="mr-1.5 shrink-0 pointer-events-none transition-colors"
        style={{ color: hasQuery ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}
      />
      <input
        ref={inputRef}
        type="text"
        data-testid="ai-search-input"
        value={value}
        aria-label={t("aiWorkbench:toolbar.searchAria")}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            e.nativeEvent.stopPropagation();
            if (value) {
              onChange("");
            } else {
              inputRef.current?.blur();
            }
          }
        }}
        placeholder={resolvedPlaceholder}
        className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
        style={{ color: "var(--motehalo-text-primary)" }}
      />
      {value && (
        <button
          type="button"
          data-testid="ai-search-clear"
          title={t("aiWorkbench:toolbar.clearSearch")}
          aria-label={t("aiWorkbench:toolbar.clearSearch")}
          onClick={() => {
            onChange("");
            inputRef.current?.focus();
          }}
          className="motehalo-focus-ring ml-1 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full cursor-pointer transition-colors hover:bg-[var(--motehalo-border)]"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <X size={10} />
        </button>
      )}
    </div>
  );
};
