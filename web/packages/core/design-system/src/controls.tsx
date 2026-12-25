import React from "react";
import * as Switch from "@radix-ui/react-switch";
import { cva } from "class-variance-authority";
import { Minus, Square, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { cn } from "./cn";
import "./locales/zh-CN";

export type ButtonVariant = "primary" | "secondary" | "ghost" | "danger" | "soft";
export type ButtonSize = "sm" | "md";

const motehaloButtonVariants = cva(
  "motehalo-focus-ring inline-flex shrink-0 select-none items-center justify-center whitespace-nowrap rounded-[10px] font-medium transition-[background-color,border-color,color,box-shadow] duration-150",
  {
    variants: {
      size: {
        sm: "h-8 gap-1.5 px-3 text-xs",
        md: "h-9 gap-1.5 px-3.5 text-[13px]",
      },
      variant: {
        primary: "",
        secondary: "",
        soft: "",
        danger: "",
        ghost: "",
      },
    },
    defaultVariants: {
      size: "md",
      variant: "secondary",
    },
  },
);

export interface MoteHaloButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  readonly variant?: ButtonVariant;
  readonly size?: ButtonSize;
  readonly icon?: React.ReactNode;
}

export const MoteHaloButton: React.FC<MoteHaloButtonProps> = ({
  variant = "secondary",
  size = "md",
  icon,
  className,
  children,
  style,
  disabled,
  ...rest
}) => {
  const variantStyle: React.CSSProperties =
    variant === "primary"
      ? {
          backgroundColor: "var(--motehalo-accent)",
          color: "var(--motehalo-on-accent)",
          border: "1px solid transparent",
          boxShadow: "0 1px 2px rgba(15, 23, 42, 0.12)",
        }
      : variant === "soft"
        ? {
            backgroundColor: "var(--motehalo-accent-soft)",
            color: "var(--motehalo-accent-text)",
            border: "1px solid transparent",
          }
        : variant === "danger"
          ? {
              backgroundColor: "var(--motehalo-danger-soft)",
              color: "var(--motehalo-danger-text)",
              border: "1px solid transparent",
            }
          : variant === "ghost"
            ? {
                backgroundColor: "transparent",
                color: "var(--motehalo-text-secondary)",
                border: "1px solid transparent",
              }
            : {
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-primary)",
                border: "1px solid var(--motehalo-border)",
                boxShadow: "0 1px 2px rgba(15, 23, 42, 0.03)",
              };

  return (
    <button
      type="button"
      disabled={disabled}
      className={cn(
        motehaloButtonVariants({ size, variant }),
        disabled
          ? "cursor-not-allowed opacity-45"
          : variant === "ghost"
            ? "cursor-pointer hover:bg-[var(--motehalo-surface-subtle)] hover:text-[var(--motehalo-text-primary)] active:scale-[0.985]"
            : "cursor-pointer hover:brightness-[0.97] active:scale-[0.985]",
        className,
      )}
      style={{ ...variantStyle, ...style }}
      {...rest}
    >
      {icon && <span className="inline-flex shrink-0">{icon}</span>}
      {children}
    </button>
  );
};

export type BadgeTone = "neutral" | "accent" | "success" | "warning" | "danger" | "purple";

export const MoteHaloBadge: React.FC<{
  readonly tone?: BadgeTone;
  readonly dot?: boolean;
  readonly className?: string;
  readonly children: React.ReactNode;
}> = ({ tone = "neutral", dot = false, className, children }) => {
  const palette: Record<BadgeTone, { bg: string; fg: string; dotColor: string }> = {
    neutral: {
      bg: "var(--motehalo-surface-subtle)",
      fg: "var(--motehalo-text-secondary)",
      dotColor: "var(--motehalo-text-tertiary)",
    },
    accent: {
      bg: "var(--motehalo-accent-soft)",
      fg: "var(--motehalo-accent-text)",
      dotColor: "var(--motehalo-accent-text)",
    },
    success: {
      bg: "var(--motehalo-success-soft)",
      fg: "var(--motehalo-success-text)",
      dotColor: "var(--motehalo-success)",
    },
    warning: {
      bg: "var(--motehalo-warning-soft)",
      fg: "var(--motehalo-warning-text)",
      dotColor: "var(--motehalo-warning)",
    },
    danger: {
      bg: "var(--motehalo-danger-soft)",
      fg: "var(--motehalo-danger-text)",
      dotColor: "var(--motehalo-danger)",
    },
    purple: {
      bg: "var(--motehalo-purple-soft)",
      fg: "var(--motehalo-purple-text)",
      dotColor: "var(--motehalo-purple)",
    },
  };
  const colors = palette[tone];
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-semibold leading-4 whitespace-nowrap shrink-0",
        className,
      )}
      style={{ backgroundColor: colors.bg, color: colors.fg }}
    >
      {dot && (
        <span
          className="w-1.5 h-1.5 rounded-full shrink-0"
          style={{ backgroundColor: colors.dotColor }}
        />
      )}
      {children}
    </span>
  );
};

export const MoteHaloCard: React.FC<
  React.HTMLAttributes<HTMLDivElement> & {
    readonly active?: boolean;
    readonly interactive?: boolean;
  }
> = ({ className, active = false, interactive = false, style, children, ...rest }) => (
  <div
    {...rest}
    className={cn(
      "rounded-[16px] transition-[border-color,box-shadow] duration-150",
      interactive && "motehalo-card-interactive",
      className,
    )}
    style={{
      backgroundColor: "var(--motehalo-surface)",
      border: active ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
      boxShadow: active
        ? "0 0 0 3px var(--motehalo-accent-soft), var(--motehalo-shadow-card)"
        : "var(--motehalo-shadow-card)",
      ...style,
    }}
  >
    {children}
  </div>
);

export const MoteHaloSwitch: React.FC<{
  readonly checked: boolean;
  readonly onChange: (next: boolean) => void;
  readonly disabled?: boolean;
  readonly ariaLabel: string;
}> = ({ checked, onChange, disabled = false, ariaLabel }) => (
  <Switch.Root
    checked={checked}
    onCheckedChange={onChange}
    disabled={disabled}
    aria-label={ariaLabel}
    className={cn(
      "motehalo-focus-ring relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors duration-200",
      disabled ? "cursor-not-allowed opacity-45" : "cursor-pointer",
    )}
    style={{
      backgroundColor: checked ? "var(--motehalo-accent)" : "var(--motehalo-border-strong)",
    }}
  >
    <Switch.Thumb
      className="inline-block h-3.5 w-3.5 rounded-full bg-white shadow-sm transition-transform duration-200"
      style={{ transform: checked ? "translateX(18px)" : "translateX(3px)" }}
    />
  </Switch.Root>
);

export const MoteHaloInput: React.FC<React.InputHTMLAttributes<HTMLInputElement>> = ({
  className,
  style,
  ...rest
}) => (
  <input
    className={cn(
      "motehalo-focus-ring h-9 w-full rounded-[10px] px-3 text-[13px] transition-colors placeholder:text-[var(--motehalo-text-tertiary)]",
      className,
    )}
    style={{
      backgroundColor: "var(--motehalo-surface-subtle)",
      color: "var(--motehalo-text-primary)",
      border: "1px solid var(--motehalo-border)",
      ...style,
    }}
    {...rest}
  />
);

export const MoteHaloProgressBar: React.FC<{
  readonly percent: number;
  readonly tone?: "accent" | "success" | "warning" | "danger";
  readonly height?: number;
}> = ({ percent, tone = "accent", height = 4 }) => {
  const clamped = Math.max(0, Math.min(100, percent));
  const colorVar =
    tone === "success"
      ? "var(--motehalo-success)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : tone === "danger"
          ? "var(--motehalo-danger)"
          : "var(--motehalo-accent)";
  return (
    <div
      className="w-full overflow-hidden rounded-full"
      style={{ height, backgroundColor: "var(--motehalo-border)" }}
    >
      <div
        className="h-full rounded-full transition-all duration-300"
        style={{ width: `${clamped}%`, backgroundColor: colorVar }}
      />
    </div>
  );
};

const WindowRestoreIcon: React.FC = () => (
  <svg
    width={11}
    height={11}
    viewBox="0 0 12 12"
    fill="none"
    stroke="currentColor"
    strokeWidth={1.35}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M3.5 3.5V2.2C3.5 1.81 3.81 1.5 4.2 1.5H9.8C10.19 1.5 10.5 1.81 10.5 2.2V7.8C10.5 8.19 10.19 8.5 9.8 8.5H8.5" />
    <rect x="1.5" y="3.5" width="7" height="7" rx="0.8" />
  </svg>
);

export const WindowControls: React.FC<{
  readonly maximized?: boolean;
  readonly onMinimize: () => void;
  readonly onMaximize: () => void;
  readonly onClose: () => void;
}> = ({ maximized = false, onMinimize, onMaximize, onClose }) => {
  useAppLocale();
  return (
  <div
    className="flex items-center shrink-0"
    style={{ WebkitAppRegion: "no-drag" } as React.CSSProperties}
  >
    <button
      type="button"
      aria-label={t("designSystem:window.minimize")}
      onClick={onMinimize}
      className="motehalo-focus-ring h-7 w-9 inline-flex items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
      style={{ color: "var(--motehalo-text-secondary)" }}
    >
      <Minus size={13} strokeWidth={1.75} />
    </button>
    <button
      type="button"
      data-testid="window-maximize-btn"
      aria-label={maximized ? t("designSystem:window.restoreWindow") : t("designSystem:window.maximizeWindow")}
      title={maximized ? t("designSystem:window.restore") : t("designSystem:window.maximize")}
      aria-pressed={maximized}
      onClick={onMaximize}
      className="motehalo-focus-ring h-7 w-9 inline-flex items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
      style={{ color: "var(--motehalo-text-secondary)" }}
    >
      {maximized ? <WindowRestoreIcon /> : <Square size={11} strokeWidth={1.75} />}
    </button>
    <button
      type="button"
      aria-label={t("designSystem:window.closeWindow")}
      onClick={onClose}
      className="motehalo-focus-ring h-7 w-9 inline-flex items-center justify-center rounded-[6px] cursor-pointer transition-colors hover:bg-[var(--motehalo-danger)] hover:text-white"
      style={{ color: "var(--motehalo-text-secondary)" }}
    >
      <X size={14} strokeWidth={1.75} />
    </button>
  </div>
  );
};
