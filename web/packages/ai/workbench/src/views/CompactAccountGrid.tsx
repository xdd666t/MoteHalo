import React from "react";
import {
  DndContext,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import { SortableContext, arrayMove, rectSortingStrategy, useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  AlertTriangle,
  Check,
  ChevronDown,
  Copy,
  Download,
  Loader2,
  Play,
  RefreshCw,
} from "lucide-react";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  planBadgeTone,
  quotaTone,
  type AccountDetailTab,
  type CompactAccountItem,
} from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloIconButton, MoteHaloProgressBar, MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { AccountOverflowMenu } from "../cards/AccountCardFooter";
import { CardSelectionBadge, shouldIgnoreCardSelectClick } from "../cards/CardSelectionSupport";

export interface CompactAccountGridProps {
  readonly items: readonly CompactAccountItem[];
  readonly leadingSlot?: React.ReactNode;
  readonly singlePlatform: string | null;
  readonly canDragSort?: boolean;
  readonly selectionMode?: boolean;
  readonly selectedKeys: ReadonlySet<string>;
  readonly busyRefreshKey: string | null;
  readonly busySwitchKey: string | null;
  readonly busyCheckinId: string | null;
  readonly onReorder?: (platform: string, orderedIds: string[]) => void;
  readonly onToggleSelect: (platform: string, id: string) => void;
  readonly onCopyIdentity: (identity: string) => void;
  readonly onOpenDetail: (platform: string, id: string, initialTab?: AccountDetailTab) => void;
  readonly onSwitch: (platform: string, id: string) => void;
  readonly onOpenLaunchOptions: (platform: string, id: string, label: string) => void;
  readonly onRefresh: (platform: string, id: string) => void;
  readonly onCheckin?: (platform: string, id: string) => void;
  readonly onExport?: (platform: string, id: string, label: string) => void;
}

export const CompactAccountGrid: React.FC<CompactAccountGridProps> = ({
  items,
  leadingSlot,
  singlePlatform,
  canDragSort = false,
  selectionMode,
  selectedKeys,
  busyRefreshKey,
  busySwitchKey,
  busyCheckinId,
  onReorder,
  onToggleSelect,
  onCopyIdentity,
  onOpenDetail,
  onSwitch,
  onOpenLaunchOptions,
  onRefresh,
  onCheckin,
  onExport,
}) => {
  useAppLocale();
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 6 } }));
  const effectiveSelectionMode = selectionMode ?? selectedKeys.size > 0;
  const dndEnabled = Boolean(canDragSort && singlePlatform && onReorder && items.length > 1);
  const sortableEnabled = dndEnabled && !effectiveSelectionMode;

  const gridBody = (
    <div
      data-testid="aihub-compact-grid"
      className="grid gap-3"
      style={{ gridTemplateColumns: "repeat(auto-fill, minmax(238px, 1fr))" }}
    >
      {leadingSlot}
      {items.map((item) => {
        const plugin = getAIPlatformPlugin(item.platform);
        const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
        const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
        const key = `${item.platform}:${item.id}`;
        const checked = selectedKeys.has(key);
        const switching = busySwitchKey === key;
        const refreshing = busyRefreshKey === key;
        const checkingIn = busyCheckinId === key || busyCheckinId === item.id;
        const warnColor =
          item.warningTone === "warning"
            ? "var(--motehalo-warning-text)"
            : "var(--motehalo-danger-text)";

        return (
          <SortableCompactCard
            key={key}
            id={item.id}
            sortable={sortableEnabled}
            selectionMode={effectiveSelectionMode}
            onToggleSelect={() => onToggleSelect(item.platform, item.id)}
            testId={`compact-card-${item.platform}-${item.id}`}
            isActive={item.isActive}
            checked={checked}
          >
            <div className="flex items-center justify-between gap-1.5">
              <div className="flex min-w-0 items-center gap-1.5" onPointerDown={(e) => e.stopPropagation()}>
                <span
                  className="flex h-5 w-5 shrink-0 items-center justify-center rounded-[6px]"
                  style={{ backgroundColor: softBg, color: accent }}
                >
                  <PlatformBrandIcon platformId={item.platform} size={11} />
                </span>
                <span
                  className="truncate text-xs font-semibold"
                  title={item.title}
                  data-motehalo-tooltip-truncated-only="true"
                  style={{ color: "var(--motehalo-text-primary)" }}
                >
                  {item.title}
                </span>
                <button
                  type="button"
                  title={t("aiWorkbench:views.copyAccount")}
                  aria-label={t("aiWorkbench:views.copyAccount")}
                  onClick={() => onCopyIdentity(item.rawIdentity)}
                  className="shrink-0 rounded p-0.5 opacity-55 cursor-pointer hover:opacity-100"
                  style={{ color: "var(--motehalo-text-tertiary)" }}
                >
                  <Copy size={10} />
                </button>
              </div>
              <div className="flex shrink-0 items-center gap-1">
                {item.isActive && (
                  <span
                    className="h-2 w-2 rounded-full"
                    title={t("aiWorkbench:views.currentActiveTitle")}
                    style={{ backgroundColor: "var(--motehalo-success)" }}
                  />
                )}
                <MoteHaloBadge tone={planBadgeTone(item.planLabel)}>{item.planLabel}</MoteHaloBadge>
              </div>
            </div>

            {item.chips.length > 0 ? (
              <div className="grid grid-cols-2 gap-1.5">
                {item.chips.map((c) => {
                  const tone = quotaTone(c.pct);
                  return (
                    <div
                      key={c.label}
                      title={
                        c.tooltip
                          ? `${c.label}: ${c.pct}% · ${c.tooltip}`
                          : c.hint
                            ? `${c.label}: ${c.pct}% (${c.hint})`
                            : `${c.label}: ${c.pct}%`
                      }
                      className="flex flex-col gap-1 rounded-[7px] px-2 py-1"
                      style={{
                        backgroundColor: "var(--motehalo-surface-subtle)",
                        border: "1px solid color-mix(in srgb, var(--motehalo-border) 55%, transparent)",
                      }}
                    >
                      <div className="flex items-center justify-between gap-1 text-[10px]">
                        <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
                          {c.label}
                        </span>
                        <span
                          className="font-mono font-bold tabular-nums"
                          style={{
                            color:
                              tone === "danger"
                                ? "var(--motehalo-danger)"
                                : tone === "warning"
                                  ? "var(--motehalo-warning)"
                                  : "var(--motehalo-text-primary)",
                          }}
                        >
                          {c.pct}%
                        </span>
                      </div>
                      <MoteHaloProgressBar percent={c.pct} tone={tone} height={3} />
                    </div>
                  );
                })}
              </div>
            ) : (
              <div
                className="truncate rounded-[7px] px-2 py-1.5 font-mono text-[11px] tabular-nums"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
              >
                {item.creditsText || t("aiWorkbench:views.pendingQuota")}
              </div>
            )}

            {item.warning && (
              <div
                data-testid={`compact-warning-${item.platform}-${item.id}`}
                data-tone={item.warningTone ?? "danger"}
                className="flex items-center justify-between gap-1.5 text-[10px]"
                style={{ color: warnColor }}
              >
                <MoteHaloTooltip
                  variant="card"
                  side="top"
                  delayMs={140}
                  maxWidth="min(340px, calc(100vw - 16px))"
                  content={
                    <div className="flex max-w-[320px] flex-col gap-1">
                      <div className="text-[11px] font-semibold" style={{ color: warnColor }}>
                        {t("aiWorkbench:cards.riskDetailTitle")}
                      </div>
                      <div className="whitespace-pre-wrap break-words text-[11.5px] leading-[1.45]" style={{ color: "var(--motehalo-text-primary)" }}>
                        {item.warning}
                      </div>
                      <div className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                        {t("aiWorkbench:cards.openRiskTimelineHint")}
                      </div>
                    </div>
                  }
                >
                  <button
                    type="button"
                    onPointerDown={(e) => e.stopPropagation()}
                    onClick={(e) => {
                      e.stopPropagation();
                      onOpenDetail(item.platform, item.id, "risk");
                    }}
                    className="flex min-w-0 flex-1 items-center gap-1 truncate text-left cursor-pointer hover:underline"
                    style={{ color: warnColor }}
                  >
                    <AlertTriangle size={10} className="shrink-0" />
                    <span className="truncate">{item.warning}</span>
                  </button>
                </MoteHaloTooltip>
                {item.alertAction}
              </div>
            )}

            <div
              className="flex items-center justify-between gap-1 pt-1.5"
              style={{ borderTop: "1px solid color-mix(in srgb, var(--motehalo-border) 68%, transparent)" }}
              onPointerDown={(e) => e.stopPropagation()}
            >
              <div
                className={`motehalo-card-switch-group ${item.isActive ? "motehalo-card-switch-group-active" : ""} ${
                  switching ? "opacity-45" : ""
                }`}
                style={{ borderRadius: "7px" }}
                data-disabled={switching ? "true" : undefined}
              >
                <button
                  type="button"
                  title={
                    item.isActive
                      ? t("aiWorkbench:views.switchActiveTitle")
                      : t("aiWorkbench:views.switchTitle")
                  }
                  disabled={switching}
                  onClick={() => onSwitch(item.platform, item.id)}
                  className={`motehalo-focus-ring motehalo-card-switch-main inline-flex h-6 items-center gap-1 px-2 text-[11px] font-medium ${
                    switching ? "cursor-not-allowed" : "cursor-pointer"
                  }`}
                >
                  {switching ? <Loader2 size={10} className="animate-spin" /> : item.isActive ? <Check size={10} /> : <Play size={10} />}
                  {item.isActive ? t("aiWorkbench:views.reapplyBtn") : t("aiWorkbench:cards.switchBtn")}
                </button>
                <button
                  type="button"
                  title={t("aiWorkbench:views.switchTargetOptions")}
                  aria-label={t("aiWorkbench:views.switchTargetOptions")}
                  disabled={switching}
                  onClick={() => onOpenLaunchOptions(item.platform, item.id, item.title)}
                  className={`motehalo-focus-ring motehalo-card-switch-trigger inline-flex h-6 w-5 items-center justify-center ${
                    switching ? "cursor-not-allowed" : "cursor-pointer"
                  }`}
                >
                  <ChevronDown size={11} />
                </button>
              </div>

              <div className="flex shrink-0 items-center gap-0.5 opacity-80 transition-opacity duration-150 group-hover/card:opacity-100">
                {onExport && (
                  <MoteHaloIconButton
                    size="sm"
                    variant="ghost"
                    title={t("aiWorkbench:cards.exportAccount")}
                    aria-label={t("aiWorkbench:cards.exportAccount")}
                    onClick={() => onExport(item.platform, item.id, item.rawIdentity)}
                  >
                    <Download size={12} />
                  </MoteHaloIconButton>
                )}
                {item.canRefresh && (
                  <MoteHaloIconButton
                    size="sm"
                    variant="ghost"
                    title={t("aiWorkbench:cards.refreshQuotaDefault")}
                    aria-label={t("aiWorkbench:cards.refreshQuotaDefault")}
                    disabled={refreshing}
                    onClick={() => onRefresh(item.platform, item.id)}
                  >
                    <RefreshCw size={12} className={refreshing ? "animate-spin" : ""} />
                  </MoteHaloIconButton>
                )}
                <AccountOverflowMenu
                  moreButtonTestId={`compact-more-${item.platform}-${item.id}`}
                  selected={checked}
                  selectTestId={`compact-select-${item.platform}-${item.id}`}
                  onToggleSelect={() => onToggleSelect(item.platform, item.id)}
                  checkin={
                    item.canCheckin && onCheckin
                      ? {
                          checkedInToday: Boolean(item.checkedInToday),
                          busy: checkingIn,
                          onClick: () => onCheckin(item.platform, item.id),
                        }
                      : undefined
                  }
                  onOpenDetail={() => onOpenDetail(item.platform, item.id)}
                />
              </div>
            </div>
          </SortableCompactCard>
        );
      })}
    </div>
  );

  if (!dndEnabled || !singlePlatform || !onReorder) {
    return gridBody;
  }

  const ids = items.map((i) => i.id);
  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    const oldIdx = ids.indexOf(String(active.id));
    const newIdx = ids.indexOf(String(over.id));
    if (oldIdx < 0 || newIdx < 0) return;
    onReorder(singlePlatform, arrayMove([...ids], oldIdx, newIdx));
  };

  return (
    <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
      <SortableContext items={ids} strategy={rectSortingStrategy}>
        {gridBody}
      </SortableContext>
    </DndContext>
  );
};

const SortableCompactCard: React.FC<{
  readonly id: string;
  readonly sortable: boolean;
  readonly selectionMode: boolean;
  readonly onToggleSelect: () => void;
  readonly testId: string;
  readonly isActive: boolean;
  readonly checked: boolean;
  readonly children: React.ReactNode;
}> = ({ id, sortable, selectionMode, onToggleSelect, testId, isActive, checked, children }) => {
  const effectiveSortable = sortable && !selectionMode;
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id,
    disabled: !effectiveSortable,
  });
  const stateClass = [
    isActive ? "motehalo-account-card-active" : "",
    checked ? "motehalo-account-card-selected" : "",
  ]
    .filter(Boolean)
    .join(" ");
  return (
    <div
      ref={setNodeRef}
      data-testid={testId}
      data-active={isActive ? "true" : undefined}
      data-selected={checked ? "true" : undefined}
      data-selection-mode={selectionMode ? "true" : undefined}
      onClick={
        selectionMode
          ? (e) => {
              if (shouldIgnoreCardSelectClick(e)) return;
              onToggleSelect();
            }
          : undefined
      }
      className={`group/card motehalo-account-card ${stateClass} ${isDragging ? "motehalo-account-card-dragging" : ""} relative flex flex-col justify-between gap-2 rounded-[12px] p-2.5 ${
        selectionMode
          ? "cursor-pointer select-none"
          : effectiveSortable
            ? isDragging
              ? "cursor-grabbing"
              : "cursor-pointer"
            : ""
      }`}
      style={{
        transform: CSS.Transform.toString(transform),
        transition,
      }}
      {...(effectiveSortable ? attributes : {})}
      {...(effectiveSortable ? listeners : {})}
    >
      {selectionMode && (
        <CardSelectionBadge
          compact
          selected={checked}
          onToggleSelect={onToggleSelect}
          testId={`${testId}-select-badge`}
        />
      )}
      {children}
    </div>
  );
};
