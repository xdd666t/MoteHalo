import React, { useState } from "react";
import {
  CalendarCheck2,
  Check,
  CheckSquare,
  ChevronDown,
  Download,
  Edit3,
  Info,
  Loader2,
  MoreHorizontal,
  Play,
  RefreshCw,
  Trash2,
} from "lucide-react";
import { MoteHaloIconButton, MoteHaloPopover } from "@motehalo/core-design-system";

export interface OverflowCheckinAction {
  readonly checkedInToday: boolean;
  readonly busy: boolean;
  readonly testId?: string;
  readonly onClick: () => void;
}

export interface AccountOverflowMenuProps {
  readonly moreButtonTestId?: string;
  readonly menuTestId?: string;
  readonly checkin?: OverflowCheckinAction;
  readonly exportTestId?: string;
  readonly exportTitle?: string;
  readonly onExport?: () => void;
  readonly detailLabel?: string;
  readonly detailTestId?: string;
  readonly onOpenDetail?: () => void;
  readonly selected?: boolean;
  readonly selectTestId?: string;
  readonly onToggleSelect?: () => void;
  readonly deleteTestId?: string;
  readonly onDelete?: () => void;
}

export const AccountOverflowMenu: React.FC<AccountOverflowMenuProps> = ({
  moreButtonTestId,
  menuTestId,
  checkin,
  exportTestId,
  exportTitle = "导出此账号（安全加密 / 脱敏配置）",
  onExport,
  detailLabel = "查看详情",
  detailTestId,
  onOpenDetail,
  selected = false,
  selectTestId,
  onToggleSelect,
  deleteTestId,
  onDelete,
}) => {
  const [open, setOpen] = useState(false);

  const runAction = (fn: () => void) => {
    setOpen(false);
    fn();
  };

  const hasItemsBeforeDelete = Boolean(checkin || onOpenDetail || onExport || onToggleSelect);

  return (
    <div className="relative inline-flex shrink-0" onPointerDown={(e) => e.stopPropagation()}>
      <MoteHaloPopover
        open={open}
        onOpenChange={setOpen}
        side="bottom"
        align="end"
        sideOffset={6}
        role="menu"
        ariaLabel="更多操作"
        testId={menuTestId}
        contentClassName="flex w-[176px] flex-col gap-0.5 rounded-[12px] p-1.5"
        contentStyle={{
          backgroundColor: "var(--motehalo-surface)",
          border: "1px solid var(--motehalo-border)",
          boxShadow: "var(--motehalo-shadow-float)",
        }}
        trigger={
          <MoteHaloIconButton
            size="sm"
            variant="ghost"
            title="更多操作"
            aria-label="更多操作"
            aria-haspopup="menu"
            aria-expanded={open}
            active={open}
            data-testid={moreButtonTestId}
          >
            <MoreHorizontal size={14} />
          </MoteHaloIconButton>
        }
      >
        {checkin && (
          <OverflowMenuItem
            icon={checkin.busy ? <Loader2 size={13} className="animate-spin" /> : <CalendarCheck2 size={13} />}
            label="每日签到"
            badge={checkin.checkedInToday ? "已签" : undefined}
            badgeTone="success"
            disabled={checkin.busy}
            testId={checkin.testId}
            onClick={() => runAction(checkin.onClick)}
          />
        )}
        {onOpenDetail && (
          <OverflowMenuItem
            icon={<Info size={13} />}
            label={detailLabel}
            testId={detailTestId}
            onClick={() => runAction(onOpenDetail)}
          />
        )}
        {onExport && (
          <OverflowMenuItem
            icon={<Download size={13} />}
            label="导出账号"
            title={exportTitle}
            testId={exportTestId}
            onClick={() => runAction(onExport)}
          />
        )}
        {onToggleSelect && (
          <OverflowMenuItem
            icon={<CheckSquare size={13} />}
            label="多选"
            badge={selected ? "已选" : undefined}
            badgeTone="accent"
            testId={selectTestId}
            onClick={() => runAction(onToggleSelect)}
          />
        )}
        {onDelete && (
          <>
            {hasItemsBeforeDelete && (
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
            )}
            <OverflowMenuItem
              icon={<Trash2 size={13} />}
              label="移入回收站"
              danger
              testId={deleteTestId}
              onClick={() => runAction(onDelete)}
            />
          </>
        )}
      </MoteHaloPopover>
    </div>
  );
};

const OverflowMenuItem: React.FC<{
  readonly icon: React.ReactNode;
  readonly label: string;
  readonly title?: string;
  readonly badge?: string;
  readonly badgeTone?: "accent" | "success";
  readonly danger?: boolean;
  readonly disabled?: boolean;
  readonly testId?: string;
  readonly onClick: () => void;
}> = ({ icon, label, title, badge, badgeTone = "accent", danger = false, disabled = false, testId, onClick }) => (
  <button
    type="button"
    role="menuitem"
    disabled={disabled}
    title={title}
    data-testid={testId}
    onClick={onClick}
    className={`flex w-full items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-left text-xs font-medium transition-colors ${
      disabled
        ? "opacity-45 cursor-not-allowed"
        : danger
          ? "cursor-pointer hover:bg-[var(--motehalo-danger-soft)]"
          : "cursor-pointer hover:bg-[var(--motehalo-surface-subtle)]"
    }`}
    style={{ color: danger ? "var(--motehalo-danger)" : "var(--motehalo-text-primary)" }}
  >
    <span className="flex min-w-0 items-center gap-2">
      <span className="shrink-0">{icon}</span>
      <span className="truncate">{label}</span>
    </span>
    {badge && (
      <span
        className="inline-flex h-4 shrink-0 items-center justify-center rounded-full px-1.5 text-[10px] font-semibold"
        style={{
          backgroundColor: badgeTone === "success" ? "var(--motehalo-success-soft)" : "var(--motehalo-accent-soft)",
          color: badgeTone === "success" ? "var(--motehalo-success)" : "var(--motehalo-accent)",
        }}
      >
        {badge}
      </span>
    )}
  </button>
);

export interface AccountCardFooterProps extends AccountOverflowMenuProps {
  readonly isActive: boolean;
  readonly isSwitching: boolean;
  readonly isRefreshing?: boolean;
  readonly switchTitle: string;
  readonly switchDisabled?: boolean;
  readonly onSwitch: () => void;
  readonly launchOptionsTitle?: string;
  readonly launchOptionsAriaLabel?: string;
  readonly launchOptionsDisabled?: boolean;
  readonly onOpenLaunchOptions?: () => void;
  readonly refreshTitle?: string;
  readonly refreshAriaLabel?: string;
  readonly onRefresh?: () => void;
  readonly editLabel?: string;
  readonly editTestId?: string;
  readonly onEdit?: () => void;
  readonly onOpenDetail: () => void;
}

export const AccountCardFooter: React.FC<AccountCardFooterProps> = ({
  isActive,
  isSwitching,
  isRefreshing = false,
  switchTitle,
  switchDisabled = false,
  onSwitch,
  launchOptionsTitle = "切号与重启选项",
  launchOptionsAriaLabel = "切号与重启选项",
  launchOptionsDisabled,
  onOpenLaunchOptions,
  refreshTitle = "刷新配额",
  refreshAriaLabel = "刷新配额",
  onRefresh,
  editLabel = "编辑备注与标签",
  editTestId,
  onEdit,
  detailLabel = "查看详情",
  detailTestId,
  onOpenDetail,
  ...overflowProps
}) => (
  <div
    className="flex items-center justify-between gap-2 pt-2.5"
    style={{ borderTop: "1px solid color-mix(in srgb, var(--motehalo-border) 68%, transparent)" }}
    onPointerDown={(e) => e.stopPropagation()}
  >
    <div
      className={`motehalo-card-switch-group ${isActive ? "motehalo-card-switch-group-active" : ""} ${
        switchDisabled ? "opacity-45" : ""
      }`}
      data-disabled={switchDisabled ? "true" : undefined}
    >
      <button
        type="button"
        title={switchTitle}
        disabled={switchDisabled}
        onClick={onSwitch}
        className={`motehalo-focus-ring motehalo-card-switch-main inline-flex h-7 items-center gap-1.5 px-2.5 text-xs font-medium whitespace-nowrap ${
          switchDisabled ? "cursor-not-allowed" : "cursor-pointer"
        }`}
      >
        <span className="inline-flex shrink-0">
          {isSwitching ? (
            <Loader2 size={12} className="animate-spin" />
          ) : isActive ? (
            <Check size={12} />
          ) : (
            <Play size={11} />
          )}
        </span>
        切号
      </button>
      {onOpenLaunchOptions && (
        <button
          type="button"
          title={launchOptionsTitle}
          aria-label={launchOptionsAriaLabel}
          disabled={launchOptionsDisabled ?? switchDisabled}
          onClick={onOpenLaunchOptions}
          className={`motehalo-focus-ring motehalo-card-switch-trigger inline-flex h-7 w-6 items-center justify-center ${
            (launchOptionsDisabled ?? switchDisabled) ? "cursor-not-allowed" : "cursor-pointer"
          }`}
        >
          <ChevronDown size={12} />
        </button>
      )}
    </div>
    <div className="flex shrink-0 items-center gap-0.5 opacity-80 transition-opacity duration-150 group-hover/card:opacity-100">
      <MoteHaloIconButton
        size="sm"
        variant="ghost"
        data-testid={detailTestId}
        title={detailLabel}
        aria-label={detailLabel}
        onClick={onOpenDetail}
      >
        <Info size={13} />
      </MoteHaloIconButton>
      {onRefresh && (
        <MoteHaloIconButton
          size="sm"
          variant="ghost"
          title={refreshTitle}
          aria-label={refreshAriaLabel}
          disabled={isRefreshing}
          onClick={onRefresh}
        >
          <RefreshCw size={13} className={isRefreshing ? "animate-spin" : ""} />
        </MoteHaloIconButton>
      )}
      {onEdit && (
        <MoteHaloIconButton
          size="sm"
          variant="ghost"
          data-testid={editTestId}
          title={editLabel}
          aria-label={editLabel}
          onClick={onEdit}
        >
          <Edit3 size={13} />
        </MoteHaloIconButton>
      )}
      <AccountOverflowMenu {...overflowProps} />
    </div>
  </div>
);
