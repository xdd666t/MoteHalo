import React from "react";
import {
  DndContext,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  arrayMove,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  ArrowUpRight,
  Check,
  ChevronDown,
  Copy,
  Download,
  Edit3,
  GripVertical,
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
  type UnifiedTableRow,
} from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloIconButton, MoteHaloProgressBar, MoteHaloTooltip } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { AccountOverflowMenu } from "../cards/AccountCardFooter";
import { shouldIgnoreCardSelectClick } from "../cards/CardSelectionSupport";

export interface CompactAccountTableProps {
  readonly rows: readonly UnifiedTableRow[];
  readonly leadingRow?: React.ReactNode;
  readonly singlePlatform: string | null;
  readonly canDragSort?: boolean;
  readonly selectedKeys: ReadonlySet<string>;
  readonly busyRefreshKey: string | null;
  readonly busySwitchKey: string | null;
  readonly busyCheckinId: string | null;
  readonly hideSelection?: boolean;
  readonly onReorder?: (platform: string, orderedIds: string[]) => void;
  readonly onToggleSelect: (platform: string, id: string) => void;
  readonly onToggleSelectAll: () => void;
  readonly onCopyIdentity: (identity: string) => void;
  readonly onOpenDetail: (platform: string, id: string, initialTab?: AccountDetailTab) => void;
  readonly onOpenPlatformTab?: (platform: string) => void;
  readonly onSwitch: (platform: string, id: string) => void;
  readonly onOpenLaunchOptions?: (platform: string, id: string, label: string) => void;
  readonly onExport?: (platform: string, id: string, label: string) => void;
  readonly onEdit?: (platform: string, id: string) => void;
  readonly onRefresh: (platform: string, id: string) => void;
  readonly onCheckin?: (platform: string, id: string) => void;
  readonly onDelete: (platform: string, id: string, label: string) => void;
}

function renderQuotaSummarySegments(summaryText: string): React.ReactNode {
  const parts = summaryText
    .split(" · ")
    .map((part) => part.trim())
    .filter(Boolean);
  if (parts.length <= 1) {
    return (
      <span className="truncate whitespace-nowrap" title={summaryText}>
        {summaryText}
      </span>
    );
  }
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-1 gap-y-0.5" title={summaryText}>
      {parts.map((part, idx) => (
        <React.Fragment key={`${part}-${idx}`}>
          {idx > 0 && (
            <span aria-hidden="true" style={{ color: "var(--motehalo-text-tertiary)" }}>
              ·
            </span>
          )}
          <span className="whitespace-nowrap">{part}</span>
        </React.Fragment>
      ))}
    </span>
  );
}

export const CompactAccountTable: React.FC<CompactAccountTableProps> = ({
  rows,
  leadingRow,
  singlePlatform,
  canDragSort = false,
  selectedKeys,
  busyRefreshKey,
  busySwitchKey,
  busyCheckinId,
  hideSelection = false,
  onReorder,
  onToggleSelect,
  onToggleSelectAll,
  onCopyIdentity,
  onOpenDetail,
  onOpenPlatformTab,
  onSwitch,
  onOpenLaunchOptions,
  onExport,
  onEdit,
  onRefresh,
  onCheckin,
  onDelete,
}) => {
  useAppLocale();
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 6 } }));
  const rowSelectionMode = !hideSelection && selectedKeys.size > 0;
  const dndEnabled = Boolean(canDragSort && singlePlatform && onReorder && rows.length > 1);
  const sortableEnabled = dndEnabled && !rowSelectionMode;
  const allSelected =
    rows.length > 0 && rows.every((r) => selectedKeys.has(`${r.platform}:${r.id}`));

  const tableBody = (
    // 必须显式 shrink-0：外层工作台滚动容器为 flex-col，而设置 overflow!=visible 会导致 Flex item 的 min-height:auto 退化为 0 并被压缩裁切，失去滚动能力
    <div
      data-testid="aihub-compact-table"
      className="shrink-0 overflow-x-auto overflow-y-hidden rounded-[14px]"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      <table className="w-full min-w-[560px] table-fixed border-collapse text-left text-xs">
        <thead>
          <tr
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              borderBottom: "1px solid var(--motehalo-border)",
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            {!hideSelection && (
              <th className={`${sortableEnabled ? "w-[56px]" : "w-10"} px-3 py-2.5`}>
                <div className="flex items-center gap-1.5">
                  {sortableEnabled && (
                    <span aria-hidden="true" data-testid="table-header-drag-spacer" className="h-[13px] w-[13px] shrink-0" />
                  )}
                  <input
                    type="checkbox"
                    checked={allSelected}
                    aria-label={t("aiWorkbench:views.selectAllListAria")}
                    onChange={onToggleSelectAll}
                    className="h-3.5 w-3.5 cursor-pointer accent-[var(--motehalo-accent)]"
                  />
                </div>
              </th>
            )}
            <th className={`${hideSelection ? "w-[38%] xl:w-[30%]" : "w-[38%] xl:w-[28%]"} px-2.5 py-2.5 font-medium xl:px-3`}>
              {t("aiWorkbench:views.colPlatformAccount")}
            </th>
            <th className={`${hideSelection ? "w-[30%] xl:w-[22%]" : "w-[29%] xl:w-[20%]"} min-w-[112px] px-2.5 py-2.5 font-medium xl:px-3`}>
              {t("aiWorkbench:views.colPlanGroup")}
            </th>
            <th className={`${hideSelection ? "w-[32%] xl:w-[25%]" : "w-[33%] xl:w-[24%]"} px-2.5 py-2.5 font-medium xl:px-3`}>
              {t("aiWorkbench:views.colQuotaCredits")}
            </th>
            <th
              className="sticky right-0 z-10 w-[136px] px-2.5 py-2.5 text-right font-medium xl:w-[236px] xl:px-3"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                borderLeft: "1px solid color-mix(in srgb, var(--motehalo-border) 55%, transparent)",
              }}
            >
              {t("aiWorkbench:views.colActions")}
            </th>
          </tr>
        </thead>
        <tbody>
          {leadingRow}
          {rows.map((row) => {
            const plugin = getAIPlatformPlugin(row.platform);
            const softBg = plugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
            const accent = plugin?.brandColorLight ?? "var(--motehalo-accent)";
            const platformLabel = plugin?.displayName ?? row.platform;
            const key = `${row.platform}:${row.id}`;
            const switching = busySwitchKey === key;
            const refreshing = busyRefreshKey === key;
            const checkingIn = busyCheckinId === key || busyCheckinId === row.id;
            const checked = selectedKeys.has(key);
            const summaryText = row.quotaSummary ?? row.primaryMetric ?? "";
            const warnText = row.statusWarn ?? row.statusWarning;
            const showResetHint = Boolean(
              row.resetHint && !warnText && !summaryText.includes(row.resetHint),
            );
            const stickyCellBg = checked
              ? "color-mix(in srgb, var(--motehalo-accent) 10%, var(--motehalo-surface))"
              : "var(--motehalo-surface)";
            const warnColor =
              row.warningTone === "warning"
                ? "var(--motehalo-warning-text)"
                : "var(--motehalo-danger-text)";

            return (
              <SortableTableRow
                key={key}
                id={row.id}
                sortable={sortableEnabled}
                checked={checked}
                onRowSelect={
                  rowSelectionMode ? () => onToggleSelect(row.platform, row.id) : undefined
                }
              >
                {!hideSelection && (
                  <td className="px-3 py-2.5">
                    <div className="flex items-center gap-1.5">
                      {sortableEnabled && (
                        <GripVertical size={13} className="shrink-0 opacity-45" style={{ color: "var(--motehalo-text-tertiary)" }} />
                      )}
                      <input
                        type="checkbox"
                        checked={checked}
                        aria-label={t("aiWorkbench:views.selectRowAria", { title: row.title })}
                        onChange={() => onToggleSelect(row.platform, row.id)}
                        className="h-3.5 w-3.5 cursor-pointer accent-[var(--motehalo-accent)]"
                      />
                    </div>
                  </td>
                )}
                <CompactIdentityCell
                  row={row}
                  softBg={softBg}
                  accent={accent}
                  platformLabel={platformLabel}
                  onCopyIdentity={onCopyIdentity}
                  onOpenPlatformTab={onOpenPlatformTab}
                />
                <td className="min-w-0 overflow-hidden px-2.5 py-2.5 xl:px-3">
                  <div className="flex min-w-0 flex-col items-start gap-1 xl:flex-row xl:flex-wrap xl:items-center">
                    <MoteHaloBadge tone={planBadgeTone(row.planLabel)} className="max-w-full shrink-0 overflow-hidden">
                      <span className="block truncate" title={row.planLabel}>{row.planLabel}</span>
                    </MoteHaloBadge>
                    {(row.groupName || (row.tags && row.tags.length > 0)) && (
                      <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1" data-testid="table-row-plan-meta">
                        {row.groupName && (
                          <MoteHaloBadge tone="neutral" className="max-w-full overflow-hidden">
                            <span className="block truncate" title={row.groupName}>{row.groupName}</span>
                          </MoteHaloBadge>
                        )}
                        {(row.tags ?? []).slice(0, 2).map((tag) => (
                          <span
                            key={tag}
                            title={`#${tag}`}
                            className="max-w-full truncate rounded px-1.5 py-0.5 text-[10px]"
                            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-secondary)" }}
                          >
                            #{tag}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                </td>
                <td className="min-w-0 overflow-hidden px-2.5 py-2.5 font-mono tabular-nums xl:px-3" title={row.quotaTooltip}>
                  <div className="flex min-w-0 items-center gap-2">
                    <div className="min-w-0 flex-1" style={{ color: "var(--motehalo-text-primary)" }}>
                      {renderQuotaSummarySegments(summaryText)}
                    </div>
                    {row.quotaPercent !== undefined && (
                      <div className="hidden w-14 shrink-0 lg:block">
                        <MoteHaloProgressBar percent={row.quotaPercent} tone={quotaTone(row.quotaPercent)} height={4} />
                      </div>
                    )}
                  </div>
                  {showResetHint && (
                    <div
                      className="mt-0.5 truncate font-sans text-[10.5px] tabular-nums"
                      title={row.resetHint}
                      style={{ color: "var(--motehalo-text-tertiary)" }}
                    >
                      {row.resetHint}
                    </div>
                  )}
                  {warnText && (
                    <div
                      data-testid={`table-warning-${row.platform}-${row.id}`}
                      data-tone={row.warningTone ?? "danger"}
                      className="mt-0.5 flex min-w-0 max-w-full items-center gap-1.5 font-sans text-[10.5px]"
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
                              {warnText}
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
                            onOpenDetail(row.platform, row.id, "risk");
                          }}
                          className="min-w-0 truncate text-left cursor-pointer hover:underline"
                          style={{ color: warnColor }}
                        >
                          {warnText}
                        </button>
                      </MoteHaloTooltip>
                      {row.alertAction}
                    </div>
                  )}
                </td>
                <td
                  className="sticky right-0 z-10 px-3 py-2.5 transition-colors group-hover/row:!bg-[var(--motehalo-surface-subtle)]"
                  style={{
                    backgroundColor: stickyCellBg,
                    borderLeft: "1px solid color-mix(in srgb, var(--motehalo-border) 55%, transparent)",
                  }}
                  onPointerDown={(e) => e.stopPropagation()}
                >
                  <div className="flex items-center justify-end gap-1">
                    <div
                      className={`motehalo-card-switch-group ${row.isActive ? "motehalo-card-switch-group-active" : ""} ${
                        switching ? "opacity-45" : ""
                      }`}
                      data-disabled={switching ? "true" : undefined}
                    >
                      <button
                        type="button"
                        title={
                          row.isActive
                            ? t("aiWorkbench:views.switchActiveTitle")
                            : t("aiWorkbench:views.switchTitle")
                        }
                        disabled={switching}
                        onClick={() => onSwitch(row.platform, row.id)}
                        className={`motehalo-focus-ring motehalo-card-switch-main inline-flex h-7 items-center gap-1.5 px-2.5 text-xs font-medium whitespace-nowrap ${
                          switching ? "cursor-not-allowed" : "cursor-pointer"
                        }`}
                      >
                        {switching ? (
                          <Loader2 size={11} className="animate-spin" />
                        ) : row.isActive ? (
                          <Check size={11} />
                        ) : (
                          <Play size={11} />
                        )}
                        {row.isActive ? t("aiWorkbench:views.reapplyBtn") : t("aiWorkbench:cards.switchBtn")}
                      </button>
                      {onOpenLaunchOptions && (
                        <button
                          type="button"
                          title={t("aiWorkbench:views.launchOptions")}
                          aria-label={t("aiWorkbench:views.launchOptions")}
                          disabled={switching}
                          onClick={() => onOpenLaunchOptions(row.platform, row.id, row.title)}
                          className={`motehalo-focus-ring motehalo-card-switch-trigger inline-flex h-7 w-6 items-center justify-center ${
                            switching ? "cursor-not-allowed" : "cursor-pointer"
                          }`}
                        >
                          <ChevronDown size={12} />
                        </button>
                      )}
                    </div>
                    {onExport && (
                      <MoteHaloIconButton
                        size="sm"
                        variant="ghost"
                        className="hidden xl:inline-flex"
                        title={t("aiWorkbench:views.exportThisAccount")}
                        aria-label={t("aiWorkbench:cards.exportAccount")}
                        onClick={() => onExport(row.platform, row.id, row.rawIdentity)}
                      >
                        <Download size={13} />
                      </MoteHaloIconButton>
                    )}
                    {row.canRefresh ? (
                      <MoteHaloIconButton
                        size="sm"
                        variant="ghost"
                        className="hidden xl:inline-flex"
                        title={t("aiWorkbench:cards.refreshQuotaDefault")}
                        aria-label={t("aiWorkbench:cards.refreshQuotaDefault")}
                        disabled={refreshing}
                        onClick={() => onRefresh(row.platform, row.id)}
                      >
                        <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
                      </MoteHaloIconButton>
                    ) : (
                      <span
                        aria-hidden="true"
                        data-testid="table-action-refresh-spacer"
                        className="hidden h-7 w-7 shrink-0 xl:inline-block"
                      />
                    )}
                    {onEdit && (
                      <MoteHaloIconButton
                        size="sm"
                        variant="ghost"
                        className="hidden xl:inline-flex"
                        title={t("aiWorkbench:cards.editMetaDefault")}
                        aria-label={t("aiWorkbench:cards.editMetaDefault")}
                        onClick={() => onEdit(row.platform, row.id)}
                      >
                        <Edit3 size={13} />
                      </MoteHaloIconButton>
                    )}
                    <AccountOverflowMenu
                      moreButtonTestId={`table-more-${row.platform}-${row.id}`}
                      checkin={
                        row.canCheckin && onCheckin
                          ? {
                              checkedInToday: Boolean(row.checkedInToday),
                              busy: checkingIn,
                              onClick: () => onCheckin(row.platform, row.id),
                            }
                          : undefined
                      }
                      onRefresh={row.canRefresh ? () => onRefresh(row.platform, row.id) : undefined}
                      refreshDisabled={refreshing}
                      refreshSpinning={refreshing}
                      onEdit={onEdit ? () => onEdit(row.platform, row.id) : undefined}
                      onExport={onExport ? () => onExport(row.platform, row.id, row.rawIdentity) : undefined}
                      compactOnlyExport
                      onOpenDetail={() => onOpenDetail(row.platform, row.id)}
                      onDelete={() => onDelete(row.platform, row.id, row.title)}
                    />
                  </div>
                </td>
              </SortableTableRow>
            );
          })}
        </tbody>
      </table>
    </div>
  );

  if (!dndEnabled || !singlePlatform || !onReorder) {
    return tableBody;
  }

  const ids = rows.map((r) => r.id);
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
      <SortableContext items={ids} strategy={verticalListSortingStrategy}>
        {tableBody}
      </SortableContext>
    </DndContext>
  );
};

const CompactIdentityCell: React.FC<{
  readonly row: UnifiedTableRow;
  readonly softBg: string;
  readonly accent: string;
  readonly platformLabel: string;
  readonly onCopyIdentity: (identity: string) => void;
  readonly onOpenPlatformTab?: (platform: string) => void;
}> = ({ row, softBg, accent, platformLabel, onCopyIdentity, onOpenPlatformTab }) => (
  <td className="min-w-0 overflow-hidden px-2.5 py-2.5 xl:px-3">
    <div className="flex min-w-0 items-center gap-2 xl:gap-2.5">
      <span
        className="relative flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
        style={{ backgroundColor: softBg, color: accent }}
      >
        <PlatformBrandIcon platformId={row.platform} size={14} />
        {row.isActive && (
          <span
            aria-hidden="true"
            title={t("aiWorkbench:views.currentBadge")}
            className="absolute -right-0.5 -bottom-0.5 h-2.5 w-2.5 rounded-full ring-2 ring-[var(--motehalo-surface)] xl:hidden"
            style={{ backgroundColor: "var(--motehalo-success)" }}
          />
        )}
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-1.5">
          <span
            className="min-w-0 truncate font-medium"
            title={row.title}
            data-motehalo-tooltip-truncated-only="true"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {row.title}
          </span>
          <button
            type="button"
            title={t("aiWorkbench:views.copyAccount")}
            aria-label={t("aiWorkbench:views.copyAccount")}
            onClick={() => onCopyIdentity(row.rawIdentity)}
            className="shrink-0 rounded p-0.5 opacity-55 cursor-pointer hover:opacity-100"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <Copy size={11} />
          </button>
          {row.isActive && (
            <MoteHaloBadge tone="success" dot className="hidden shrink-0 xl:inline-flex">
              {t("aiWorkbench:views.currentBadge")}
            </MoteHaloBadge>
          )}
        </div>
        <div className="flex min-w-0 items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          <span className="truncate" title={platformLabel}>{platformLabel}</span>
          {onOpenPlatformTab && (
            <button
              type="button"
              data-testid={`table-jump-${row.platform}-${row.id}`}
              onClick={() => onOpenPlatformTab(row.platform)}
              className="inline-flex shrink-0 items-center gap-0.5 font-medium whitespace-nowrap cursor-pointer hover:underline"
              style={{ color: "var(--motehalo-accent-text)" }}
            >
              <span>{t("aiWorkbench:views.enterPlatform")}</span>
              <ArrowUpRight size={10} />
            </button>
          )}
        </div>
      </div>
    </div>
  </td>
);

const SortableTableRow: React.FC<{
  readonly id: string;
  readonly sortable: boolean;
  readonly checked: boolean;
  readonly onRowSelect?: () => void;
  readonly children: React.ReactNode;
}> = ({ id, sortable, checked, onRowSelect, children }) => {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id,
    disabled: !sortable,
  });
  return (
    <tr
      ref={setNodeRef}
      onClick={
        onRowSelect
          ? (e) => {
              if (shouldIgnoreCardSelectClick(e)) return;
              onRowSelect();
            }
          : undefined
      }
      className={`group/row motehalo-account-row transition-colors hover:bg-[var(--motehalo-surface-subtle)] ${
        onRowSelect
          ? "cursor-pointer"
          : sortable
            ? isDragging
              ? "cursor-grabbing"
              : "cursor-pointer"
            : ""
      }`}
      style={{
        transform: CSS.Transform.toString(transform),
        transition,
        opacity: isDragging ? 0.65 : 1,
        position: isDragging ? "relative" : undefined,
        zIndex: isDragging ? 20 : undefined,
        borderBottom: "1px solid var(--motehalo-border)",
        backgroundColor: isDragging
          ? "var(--motehalo-surface-subtle)"
          : checked
            ? "var(--motehalo-accent-soft)"
            : undefined,
      }}
      {...(sortable ? attributes : {})}
      {...(sortable ? listeners : {})}
    >
      {children}
    </tr>
  );
};
