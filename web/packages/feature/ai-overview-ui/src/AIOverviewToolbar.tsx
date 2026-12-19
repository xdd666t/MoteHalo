import React, { useState } from "react";
import {
  Archive,
  CalendarCheck2,
  Database,
  Eye,
  EyeOff,
  FolderKanban,
  History,
  MoreHorizontal,
  Plus,
  RefreshCw,
  ScanSearch,
  Settings2,
  SlidersHorizontal,
  Trash2,
} from "lucide-react";
import {
  getAIPlatformPlugin,
  type OverviewSnapshot,
} from "@motehalo/ai-sdk";
import { ToolbarMenuItem, ToolbarSearchInput } from "@motehalo/ai-workbench";
import { MoteHaloButton, MoteHaloIconButton, MoteHaloPopover } from "@motehalo/core-design-system";

export interface AIOverviewToolbarProps {
  readonly overview: OverviewSnapshot | null;
  readonly privacyMode: boolean;
  readonly refreshingAll: boolean;
  readonly reconciling: boolean;
  readonly batchBusy: boolean;
  readonly searchQuery: string;
  readonly refreshStrategyBadge?: string;
  readonly onSearchChange: (q: string) => void;
  readonly onTogglePrivacy: () => void;
  readonly onRefreshAll: () => void;
  readonly onOpenImport: () => void;
  readonly onOpenBackupExport: () => void;
  readonly onOpenRecycleBin: () => void;
  readonly onOpenSwitchHistory: () => void;
  readonly onReconcileLocal: () => void;
  readonly onOpenGroupTagManager: () => void;
  readonly onOpenUsageRecovery: () => void;
  readonly onOpenRefreshStrategy: () => void;
  readonly onOpenSettings: () => void;
  readonly onCheckinAllPlatform: (platform: string) => void;
}

export const AIOverviewToolbar: React.FC<AIOverviewToolbarProps> = ({
  overview,
  privacyMode,
  refreshingAll,
  reconciling,
  batchBusy,
  searchQuery,
  refreshStrategyBadge,
  onSearchChange,
  onTogglePrivacy,
  onRefreshAll,
  onOpenImport,
  onOpenBackupExport,
  onOpenRecycleBin,
  onOpenSwitchHistory,
  onReconcileLocal,
  onOpenGroupTagManager,
  onOpenUsageRecovery,
  onOpenRefreshStrategy,
  onOpenSettings,
  onCheckinAllPlatform,
}) => {
  const [menuOpen, setMenuOpen] = useState(false);
  const recycledCount = overview?.recycledCount ?? 0;

  const extraBadges = (overview?.platforms ?? [])
    .filter((card) => Boolean(card.summary.extraBadge && card.summary.total > 0))
    .map((card) => ({
      id: card.descriptor.id,
      label: card.descriptor.shortName,
      text: card.summary.extraBadge!,
      hint: card.summary.extraBadgeHint,
      tone: card.summary.extraBadgeTone,
    }));

  const checkinButtons = (overview?.platforms ?? [])
    .filter(
      (card) =>
        card.descriptor.supportsCheckin &&
        (card.summary.checkinCapable ?? card.summary.total) > 0,
    )
    .map((card) => {
      const plugin = getAIPlatformPlugin(card.descriptor.id);
      const label = plugin?.checkinTabLabel ?? card.descriptor.shortName;
      const total = card.summary.checkinCapable ?? card.summary.total;
      const done = card.summary.checkedIn ?? 0;
      return {
        platform: card.descriptor.id,
        label,
        done,
        total,
      };
    });

  return (
    <div
      data-testid="ai-overview-toolbar"
      className="flex shrink-0 flex-wrap items-center justify-between gap-x-3 gap-y-1.5 rounded-[14px] px-3 py-2"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      {/* 左侧：全平台紧凑健康态势摘要 + 跨平台搜索框 */}
      <div
        className="flex max-w-full flex-wrap items-center gap-x-3 gap-y-1.5"
        data-testid="ai-overview-toolbar-left"
      >
        <div
          className="flex flex-wrap items-center gap-3 text-xs"
          data-testid="ai-overview-summary-pills"
        >
          <SummaryStat label="纳管账号" value={String(overview?.totalAccounts ?? 0)} />
          <SummaryStat label="健康" value={String(overview?.healthyAccounts ?? 0)} tone="success" />
          {(overview?.abnormalAccounts ?? 0) > 0 && (
            <SummaryStat
              label="异常"
              value={String(overview?.abnormalAccounts ?? 0)}
              tone="danger"
            />
          )}
          {extraBadges.map((item) => (
            <SummaryStat
              key={item.id}
              label={item.label}
              value={item.text}
              extra={item.hint}
              tone={item.tone}
            />
          ))}
        </div>

        <ToolbarSearchInput value={searchQuery} onChange={onSearchChange} />
      </div>

      {/* 右侧：签到快捷按钮 + 隐私/刷新 + 导入 + 更多 */}
      <div className="ml-auto flex max-w-full flex-wrap items-center justify-end gap-1.5">
        {checkinButtons.map((btn) => (
          <MoteHaloButton
            key={btn.platform}
            size="sm"
            variant="secondary"
            disabled={batchBusy}
            icon={<CalendarCheck2 size={12} />}
            onClick={() => onCheckinAllPlatform(btn.platform)}
          >
            {btn.label} 全签 ({btn.done}/{btn.total})
          </MoteHaloButton>
        ))}

        <div className="flex shrink-0 items-center gap-1.5" data-testid="aihub-toolbar-actions">
          <div
            className="flex shrink-0 items-center gap-1"
            data-testid="aihub-toolbar-utility-actions"
          >
            <MoteHaloIconButton
              title={privacyMode ? "关闭隐私脱敏" : "开启隐私脱敏"}
              aria-label="切换隐私脱敏模式"
              data-testid="ai-toggle-privacy"
              active={privacyMode}
              onClick={onTogglePrivacy}
            >
              {privacyMode ? <EyeOff size={14} /> : <Eye size={14} />}
            </MoteHaloIconButton>
            <MoteHaloIconButton
              title="手动刷新全部平台配额"
              aria-label="刷新全部平台配额"
              data-testid="ai-refresh-all"
              disabled={refreshingAll}
              onClick={onRefreshAll}
            >
              <RefreshCw size={14} className={refreshingAll ? "animate-spin" : ""} />
            </MoteHaloIconButton>
          </div>

          <MoteHaloButton
            size="sm"
            variant="primary"
            data-testid="ai-add-account"
            icon={<Plus size={14} />}
            onClick={onOpenImport}
          >
            <span>导入</span>
            <span className="hidden xl:inline"> / 添加</span>
          </MoteHaloButton>

          <MoteHaloPopover
            open={menuOpen}
            onOpenChange={setMenuOpen}
            side="bottom"
            align="end"
            sideOffset={8}
            role="menu"
            ariaLabel="更多操作与设置"
            testId="ai-more-dropdown"
            contentClassName="flex w-[224px] flex-col gap-0.5 rounded-[12px] p-1.5"
            contentStyle={{
              backgroundColor: "var(--motehalo-surface)",
              border: "1px solid var(--motehalo-border)",
              boxShadow: "var(--motehalo-shadow-float)",
            }}
            trigger={
              <MoteHaloIconButton
                title="更多操作与全局设置"
                aria-label="更多操作与设置"
                data-testid="ai-more-menu"
                active={menuOpen}
              >
                <MoreHorizontal size={15} />
              </MoteHaloIconButton>
            }
          >
            <ToolbarMenuItem
              icon={<Database size={13} />}
              label="全平台扫描本地记录与校准"
              testId="ai-open-usage-recovery-all"
              onClick={() => {
                setMenuOpen(false);
                onOpenUsageRecovery();
              }}
            />
            <ToolbarMenuItem
              icon={<SlidersHorizontal size={13} />}
              label="额度刷新与本地计算"
              badge={refreshStrategyBadge}
              testId="ai-open-refresh-strategy"
              onClick={() => {
                setMenuOpen(false);
                onOpenRefreshStrategy();
              }}
            />
            <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
            <ToolbarMenuItem
              icon={<ScanSearch size={13} />}
              label={reconciling ? "正在重新对账本机..." : "重新对账本机登录态"}
              onClick={() => {
                setMenuOpen(false);
                onReconcileLocal();
              }}
            />
            <ToolbarMenuItem
              icon={<FolderKanban size={13} />}
              label="分组与标签管理"
              testId="ai-menu-group-tags"
              onClick={() => {
                setMenuOpen(false);
                onOpenGroupTagManager();
              }}
            />
            <ToolbarMenuItem
              icon={<Archive size={13} />}
              label="备份管理与安全导出"
              testId="ai-menu-backup"
              onClick={() => {
                setMenuOpen(false);
                onOpenBackupExport();
              }}
            />
            <ToolbarMenuItem
              icon={<Trash2 size={13} />}
              label="加密回收站"
              badge={recycledCount > 0 ? String(recycledCount) : undefined}
              testId="ai-menu-recycle"
              onClick={() => {
                setMenuOpen(false);
                onOpenRecycleBin();
              }}
            />
            <ToolbarMenuItem
              icon={<History size={13} />}
              label="切号审计与快照回滚"
              testId="ai-menu-history"
              onClick={() => {
                setMenuOpen(false);
                onOpenSwitchHistory();
              }}
            />
            <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
            <ToolbarMenuItem
              icon={<Settings2 size={13} />}
              label="AI 中心设置"
              testId="ai-open-settings"
              onClick={() => {
                setMenuOpen(false);
                onOpenSettings();
              }}
            />
          </MoteHaloPopover>
        </div>
      </div>
    </div>
  );
};

const SummaryStat: React.FC<{
  readonly label: string;
  readonly value: string;
  readonly extra?: string;
  readonly tone?: "neutral" | "success" | "warning" | "danger";
}> = ({ label, value, extra, tone = "neutral" }) => {
  const color =
    tone === "success"
      ? "var(--motehalo-success)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : tone === "danger"
          ? "var(--motehalo-danger)"
          : "var(--motehalo-text-primary)";
  return (
    <div className="inline-flex items-baseline gap-1.5">
      <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {label}
      </span>
      <span className="font-mono text-[13px] font-bold tabular-nums" style={{ color }}>
        {value}
      </span>
      {extra && (
        <span
          className="font-mono text-[10px] tabular-nums"
          style={{ color: "var(--motehalo-warning)" }}
        >
          ({extra})
        </span>
      )}
    </div>
  );
};
