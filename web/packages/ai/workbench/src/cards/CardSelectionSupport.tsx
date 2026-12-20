import React from "react";
import { Check } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";

export interface CardSelectionContextValue {
  readonly selectionMode: boolean;
  readonly onToggleSelect?: () => void;
  readonly onOpenRiskTimeline?: () => void;
}

export const CardSelectionContext = React.createContext<CardSelectionContextValue>({
  selectionMode: false,
});

const INTERACTIVE_TARGET_SELECTOR =
  'button, a, input, select, textarea, [role="button"], [role="menuitem"], [role="checkbox"], [data-no-card-select="true"]';

/**
 * 过滤卡片内交互按钮及 React Portal 弹窗/菜单的点击冒泡，避免多选模式下误切换选中态。
 */
export function shouldIgnoreCardSelectClick(e: React.MouseEvent<HTMLElement>): boolean {
  const target = e.target as HTMLElement | null;
  if (!target || !e.currentTarget.contains(target)) {
    return true;
  }
  return Boolean(target.closest(INTERACTIVE_TARGET_SELECTOR));
}

export interface CardSelectionBadgeProps {
  readonly selected: boolean;
  readonly onToggleSelect: () => void;
  readonly testId?: string;
  readonly compact?: boolean;
}

export const CardSelectionBadge: React.FC<CardSelectionBadgeProps> = ({
  selected,
  onToggleSelect,
  testId,
  compact = false,
}) => {
  useAppLocale();
  return (
  <button
    type="button"
    role="checkbox"
    aria-checked={selected}
    aria-label={selected ? t("aiWorkbench:cards.unselectAccountAria") : t("aiWorkbench:cards.selectAccountAria")}
    title={selected ? t("aiWorkbench:cards.unselectTitle") : t("aiWorkbench:cards.selectTitle")}
    data-testid={testId}
    onPointerDown={(e) => e.stopPropagation()}
    onClick={(e) => {
      e.stopPropagation();
      onToggleSelect();
    }}
    className={`motehalo-focus-ring absolute z-10 inline-flex items-center justify-center rounded-full transition-all duration-150 cursor-pointer ${
      compact ? "-top-1.5 -right-1.5 h-[19px] w-[19px]" : "-top-2 -right-2 h-[22px] w-[22px]"
    }`}
    style={{
      backgroundColor: selected ? "var(--motehalo-accent)" : "var(--motehalo-surface)",
      color: selected ? "var(--motehalo-on-accent)" : "transparent",
      border: selected ? "1.5px solid var(--motehalo-accent)" : "1.5px solid var(--motehalo-border-strong)",
      boxShadow: selected
        ? "0 0 0 2px var(--motehalo-surface), 0 2px 6px rgba(37, 99, 235, 0.28)"
        : "0 0 0 2px var(--motehalo-surface), 0 1px 4px rgba(15, 23, 42, 0.14)",
    }}
  >
    {selected && <Check size={compact ? 11 : 12} strokeWidth={2.75} aria-hidden />}
  </button>
  );
};
