import React from "react";
import { useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  CardSelectionBadge,
  CardSelectionContext,
  shouldIgnoreCardSelectClick,
} from "./CardSelectionSupport";

export const SortableCardShell: React.FC<{
  readonly id: string;
  readonly sortable: boolean;
  readonly isActive: boolean;
  readonly selected?: boolean;
  readonly selectionMode?: boolean;
  readonly onToggleSelect?: () => void;
  readonly testId?: string;
  readonly children: React.ReactNode;
}> = ({
  id,
  sortable,
  isActive,
  selected = false,
  selectionMode,
  onToggleSelect,
  testId,
  children,
}) => {
  const ctxSelection = React.useContext(CardSelectionContext);
  const effectiveSelectionMode = selectionMode ?? ctxSelection.selectionMode;
  const effectiveToggleSelect = onToggleSelect ?? ctxSelection.onToggleSelect;
  const effectiveSortable = sortable && !effectiveSelectionMode;

  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id,
    disabled: !effectiveSortable,
  });

  const style: React.CSSProperties = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  const stateClass = [
    isActive ? "motehalo-account-card-active" : "",
    selected ? "motehalo-account-card-selected" : "",
  ]
    .filter(Boolean)
    .join(" ");

  const canClickSelect = Boolean(effectiveSelectionMode && effectiveToggleSelect);

  return (
    <div
      ref={setNodeRef}
      data-testid={testId}
      data-active={isActive ? "true" : undefined}
      data-selected={selected ? "true" : undefined}
      data-selection-mode={effectiveSelectionMode ? "true" : undefined}
      style={style}
      onClick={
        canClickSelect
          ? (e) => {
              if (shouldIgnoreCardSelectClick(e)) return;
              effectiveToggleSelect?.();
            }
          : undefined
      }
      className={`group/card motehalo-account-card ${stateClass} ${isDragging ? "motehalo-account-card-dragging" : ""} relative flex flex-col justify-between gap-3 rounded-[14px] p-4${
        canClickSelect
          ? " cursor-pointer select-none"
          : effectiveSortable
            ? isDragging
              ? " cursor-grabbing"
              : " cursor-pointer"
            : ""
      }`}
      {...(effectiveSortable ? attributes : {})}
      {...(effectiveSortable ? listeners : {})}
    >
      {canClickSelect && effectiveToggleSelect && (
        <CardSelectionBadge
          selected={selected}
          onToggleSelect={effectiveToggleSelect}
          testId={testId ? `${testId}-select-badge` : undefined}
        />
      )}
      {children}
    </div>
  );
};
