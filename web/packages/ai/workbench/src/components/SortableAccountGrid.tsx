import React from "react";
import {
  DndContext,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import { SortableContext, arrayMove, rectSortingStrategy } from "@dnd-kit/sortable";
import { CardSelectionContext } from "../cards/CardSelectionSupport";

export interface SortableAccountGridProps<T extends { readonly id: string }> {
  readonly items: readonly T[];
  readonly leadingSlot?: React.ReactNode;
  readonly canDragSort: boolean;
  readonly selectionMode?: boolean;
  readonly onToggleSelect?: (id: string) => void;
  readonly onOpenRiskTimeline?: (id: string) => void;
  readonly onReorder: (orderedIds: string[]) => void;
  readonly renderCard: (item: T, sortable: boolean) => React.ReactNode;
}

export function SortableAccountGrid<T extends { readonly id: string }>({
  items,
  leadingSlot,
  canDragSort,
  selectionMode = false,
  onToggleSelect,
  onOpenRiskTimeline,
  onReorder,
  renderCard,
}: SortableAccountGridProps<T>): React.ReactElement {
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
  );
  const sortable = canDragSort && !selectionMode && items.length > 1;
  const dndEnabled = canDragSort && items.length > 1;
  const ids = items.map((item) => item.id);

  const grid = (
    <div
      className="grid gap-3.5"
      style={{ gridTemplateColumns: "repeat(auto-fill, minmax(292px, 1fr))" }}
    >
      {leadingSlot}
      {items.map((item) => {
        const card = renderCard(item, sortable);
        if (!selectionMode && !onToggleSelect && !onOpenRiskTimeline) {
          return <React.Fragment key={item.id}>{card}</React.Fragment>;
        }
        return (
          <CardSelectionContext.Provider
            key={item.id}
            value={{
              selectionMode,
              onToggleSelect: onToggleSelect ? () => onToggleSelect(item.id) : undefined,
              onOpenRiskTimeline: onOpenRiskTimeline ? () => onOpenRiskTimeline(item.id) : undefined,
            }}
          >
            {card}
          </CardSelectionContext.Provider>
        );
      })}
    </div>
  );

  if (!dndEnabled) {
    return grid;
  }

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    const oldIdx = ids.indexOf(String(active.id));
    const newIdx = ids.indexOf(String(over.id));
    if (oldIdx < 0 || newIdx < 0) return;
    onReorder(arrayMove([...ids], oldIdx, newIdx));
  };

  return (
    <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
      <SortableContext items={ids} strategy={rectSortingStrategy}>
        {grid}
      </SortableContext>
    </DndContext>
  );
}
