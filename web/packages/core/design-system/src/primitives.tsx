import React from "react";
import { Search, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { cn } from "./cn";
import "./locales/zh-CN";

/**
 * 极简圆角白底工具栏容器（对标顶级开源桌面软件，单行高信息密度，零视觉噪音）。
 */
export const MoteHaloToolbar: React.FC<{
  readonly className?: string;
  readonly children: React.ReactNode;
}> = ({ className, children }) => (
  <div
    className={cn(
      "flex flex-wrap items-center justify-between gap-2.5 rounded-[14px] px-3 py-2",
      className,
    )}
    style={{
      backgroundColor: "var(--motehalo-surface)",
      border: "1px solid var(--motehalo-border)",
      boxShadow: "var(--motehalo-shadow-card)",
    }}
  >
    {children}
  </div>
);

export interface SegmentedTabItem<T extends string> {
  readonly id: T;
  readonly label: string;
  readonly icon?: React.ReactNode;
  readonly count?: number;
  readonly testId?: string;
}

/**
 * 悬浮白底胶囊分段切换器：激活项柔和浅主题底 + 强调色文字，零廉价实心大色块。
 */
export function MoteHaloSegmentedTabs<T extends string>({
  items,
  value,
  onChange,
  variant = "surface",
  size = "md",
  className,
}: {
  readonly items: readonly SegmentedTabItem<T>[];
  readonly value: T;
  readonly onChange: (id: T) => void;
  readonly variant?: "surface" | "subtle";
  readonly size?: "md" | "sm";
  readonly className?: string;
}) {
  const isSm = size === "sm";
  return (
    <div
      role="tablist"
      className={cn(
        "inline-flex flex-wrap items-center rounded-full",
        isSm ? "gap-0.5 p-0.5" : "gap-1 p-1",
        className,
      )}
      style={{
        backgroundColor: variant === "surface" ? "var(--motehalo-surface)" : "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: variant === "surface" ? "var(--motehalo-shadow-pill)" : "none",
      }}
    >
      {items.map((item) => {
        const active = value === item.id;
        return (
          <button
            key={item.id}
            type="button"
            role="tab"
            aria-selected={active}
            data-testid={item.testId}
            onClick={() => onChange(item.id)}
            className={cn(
              "motehalo-focus-ring inline-flex items-center rounded-full font-medium cursor-pointer transition-all duration-150 whitespace-nowrap shrink-0",
              isSm ? "h-7 gap-1 px-2.5 text-[11px]" : "h-8 gap-1.5 px-3.5 text-xs",
            )}
            style={{
              backgroundColor: active
                ? variant === "surface"
                  ? "var(--motehalo-accent-soft)"
                  : "var(--motehalo-surface)"
                : "transparent",
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              boxShadow:
                active && variant === "subtle" ? "var(--motehalo-shadow-pill)" : "none",
            }}
          >
            {item.icon && <span className="inline-flex shrink-0 opacity-90">{item.icon}</span>}
            <span>{item.label}</span>
            {item.count !== undefined && (
              <span
                className="ml-0.5 inline-flex h-4 min-w-[18px] items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold tabular-nums"
                style={{
                  backgroundColor: active ? "var(--motehalo-accent-soft-strong)" : "var(--motehalo-surface-subtle)",
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)",
                }}
              >
                {item.count}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

/**
 * 极瘦胶囊分组筛选条（柔和灰底槽 + 激活白底蓝边微胶囊 + 计数徽标）。
 */
export function MoteHaloFilterPills<T extends string>({
  items,
  value,
  onChange,
  className,
}: {
  readonly items: readonly SegmentedTabItem<T>[];
  readonly value: T;
  readonly onChange: (id: T) => void;
  readonly className?: string;
}) {
  return (
    <div
      className={cn(
        "inline-flex flex-wrap items-center gap-1 rounded-[14px] p-1",
        className,
      )}
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      {items.map((item) => {
        const active = value === item.id;
        return (
          <button
            key={item.id}
            type="button"
            data-testid={item.testId}
            onClick={() => onChange(item.id)}
            className="motehalo-focus-ring inline-flex h-7 items-center gap-1.5 rounded-full px-3 text-xs font-medium cursor-pointer transition-all duration-150 whitespace-nowrap shrink-0"
            style={{
              backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
              boxShadow: active ? "var(--motehalo-shadow-pill)" : "none",
            }}
          >
            {item.icon && <span className="inline-flex shrink-0">{item.icon}</span>}
            <span>{item.label}</span>
            {item.count !== undefined && (
              <span
                className="inline-flex h-4 min-w-[18px] items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold tabular-nums"
                style={{
                  backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-border)",
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                }}
              >
                {item.count}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

/**
 * 规整单线图标按钮（工具栏与卡片底栏统一 32px / 30px 秩序感）。
 */
export const MoteHaloIconButton: React.FC<
  React.ButtonHTMLAttributes<HTMLButtonElement> & {
    readonly variant?: "subtle" | "ghost" | "primary" | "danger";
    readonly size?: "sm" | "md";
    readonly active?: boolean;
    readonly badge?: number | string;
  }
> = ({
  variant = "subtle",
  size = "md",
  active = false,
  badge,
  className,
  style,
  children,
  disabled,
  ...rest
}) => {
  const sizeCls = size === "sm" ? "h-7 w-7 rounded-[8px]" : "h-8 w-8 rounded-[9px]";
  const colorStyle: React.CSSProperties =
    variant === "primary"
      ? {
          backgroundColor: "var(--motehalo-accent)",
          color: "var(--motehalo-on-accent)",
          border: "1px solid transparent",
        }
      : variant === "danger"
        ? {
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-secondary)",
            border: "1px solid transparent",
          }
        : variant === "ghost"
          ? {
              backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: "1px solid transparent",
            }
          : {
              backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
            };

  return (
    <button
      type="button"
      disabled={disabled}
      className={cn(
        "motehalo-focus-ring relative inline-flex shrink-0 items-center justify-center transition-all duration-150",
        sizeCls,
        disabled
          ? "opacity-40 cursor-not-allowed"
          : variant === "danger"
            ? "cursor-pointer hover:bg-[var(--motehalo-danger-soft)] hover:text-[var(--motehalo-danger-text)] active:scale-95"
            : variant === "primary"
              ? "cursor-pointer hover:brightness-95 active:scale-95"
              : "cursor-pointer hover:bg-[var(--motehalo-surface-hover)] hover:text-[var(--motehalo-text-primary)] active:scale-95",
        className,
      )}
      style={{ ...colorStyle, ...style }}
      {...rest}
    >
      {children}
      {badge !== undefined && badge !== 0 && badge !== "" && (
        <span
          className="pointer-events-none absolute -right-1 -top-1 inline-flex h-4 min-w-[16px] items-center justify-center rounded-full px-1 font-mono text-[9px] font-bold leading-none"
          style={{
            backgroundColor: "var(--motehalo-accent)",
            color: "var(--motehalo-on-accent)",
          }}
        >
          {badge}
        </span>
      )}
    </button>
  );
};

/**
 * 一体化圆角搜索框（内置放大镜 + 一键清空，聚焦不伸缩）。
 */
export const MoteHaloSearchInput: React.FC<{
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly placeholder?: string;
  readonly ariaLabel?: string;
  readonly className?: string;
}> = ({ value, onChange, placeholder, ariaLabel, className }) => {
  useAppLocale();
  const resolvedPlaceholder = placeholder ?? t("designSystem:search.placeholder");
  return (
  <div
    className={cn(
      "relative flex h-8 items-center rounded-full px-3 transition-colors focus-within:border-[var(--motehalo-accent)]",
      className,
    )}
    style={{
      backgroundColor: "var(--motehalo-surface-subtle)",
      border: "1px solid var(--motehalo-border)",
    }}
  >
    <Search size={13} className="mr-2 shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
    <input
      type="text"
      value={value}
      aria-label={ariaLabel ?? resolvedPlaceholder}
      onChange={(e) => onChange(e.target.value)}
      placeholder={resolvedPlaceholder}
      className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
      style={{ color: "var(--motehalo-text-primary)" }}
    />
    {value && (
      <button
        type="button"
        aria-label={t("designSystem:search.clear")}
        onClick={() => onChange("")}
        className="ml-1 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full cursor-pointer hover:bg-[var(--motehalo-border)]"
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <X size={10} />
      </button>
    )}
  </div>
  );
};
