import React, { useState } from "react";
import {
  Archive,
  BarChart3,
  Database,
  Eye,
  EyeOff,
  FolderInput,
  FolderKanban,
  Grid2x2,
  History,
  LayoutGrid,
  List,
  MoreHorizontal,
  Plus,
  Power,
  RefreshCw,
  ScanSearch,
  Settings2,
  SlidersHorizontal,
  Trash2,
} from "lucide-react";
import { getAIPlatformPlugin, type AIViewMode } from "@motehalo/ai-sdk";
import { MoteHaloButton, MoteHaloConfirmDialog, MoteHaloIconButton, MoteHaloPopover } from "@motehalo/core-design-system";
import { AccountFilterPopover, type AccountFilterPopoverProps } from "./AccountFilterPopover";
import {
  PlatformSubTabs,
  ToolbarSearchInput,
  type PlatformSubTabContext,
} from "./PlatformToolbarControls";

export type ToolbarFilterConfig = Omit<AccountFilterPopoverProps, "activePlatform"> & {
  readonly visible?: boolean;
};

const ViewModeLabels: Record<AIViewMode, string> = {
  grid: "卡片",
  compact: "紧凑",
  list: "列表",
};

export interface PlatformToolbarProps {
  readonly platform: string;
  readonly viewMode: AIViewMode;
  readonly privacyMode: boolean;
  readonly refreshingAll: boolean;
  readonly reconciling: boolean;
  readonly searchQuery: string;
  readonly recycledCount?: number;
  readonly subTabContext: PlatformSubTabContext;
  readonly leftExtra?: React.ReactNode;
  readonly rightExtra?: React.ReactNode;
  readonly afterFilterExtra?: React.ReactNode;
  readonly moreMenuExtra?: (closeMenu: () => void) => React.ReactNode;
  readonly filterConfig?: ToolbarFilterConfig;
  readonly usageMenuLabel?: string;
  readonly onSearchChange: (q: string) => void;
  readonly onToggleViewMode: () => void;
  readonly onTogglePrivacy: () => void;
  readonly onRefreshAll: () => void;
  readonly onOpenImport: () => void;
  readonly onImportLocal: () => void;
  readonly onOpenBackupExport: () => void;
  readonly onOpenRecycleBin: () => void;
  readonly onOpenSwitchHistory: () => void;
  readonly onReconcileLocal: () => void;
  readonly onOpenGroupTagManager?: () => void;
  readonly canRestartClient?: boolean;
  readonly onRestartClient?: () => void;
  readonly onOpenPlatformUsage?: () => void;
  readonly onOpenUsageRecovery?: () => void;
  readonly refreshStrategyBadge?: string;
  readonly onOpenRefreshStrategy?: () => void;
  readonly onOpenSettings: () => void;
}

export const PlatformToolbar: React.FC<PlatformToolbarProps> = ({
  platform,
  viewMode,
  privacyMode,
  refreshingAll,
  reconciling,
  searchQuery,
  recycledCount = 0,
  subTabContext,
  leftExtra,
  rightExtra,
  afterFilterExtra,
  moreMenuExtra,
  filterConfig,
  usageMenuLabel,
  onSearchChange,
  onToggleViewMode,
  onTogglePrivacy,
  onRefreshAll,
  onOpenImport,
  onImportLocal,
  onOpenBackupExport,
  onOpenRecycleBin,
  onOpenSwitchHistory,
  onReconcileLocal,
  onOpenGroupTagManager,
  canRestartClient,
  onRestartClient,
  onOpenPlatformUsage,
  onOpenUsageRecovery,
  refreshStrategyBadge,
  onOpenRefreshStrategy,
  onOpenSettings,
}) => {
  const [menuOpen, setMenuOpen] = useState(false);
  // @ephemeral-state: 重启客户端二次确认瞬态弹窗状态，不持久化
  const [restartConfirmOpen, setRestartConfirmOpen] = useState(false);

  const plugin = getAIPlatformPlugin(platform);
  const platformLabel = plugin?.displayName ?? platform;
  const showFilterPopover = Boolean(filterConfig && filterConfig.visible !== false);

  return (
    <div
      data-testid="aihub-toolbar"
      className="flex shrink-0 flex-wrap items-center justify-between gap-x-2 gap-y-1.5 rounded-[14px] px-2.5 py-2"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      {/* 最左侧：账号 / 多开 / 守护 子页签 + 账号搜索框 + 可选平台专属左扩展 */}
      <div className="flex max-w-full flex-wrap items-center gap-2" data-testid="aihub-toolbar-left">
        <PlatformSubTabs context={subTabContext} />
        {subTabContext.activeSubTab === "accounts" && (
          <ToolbarSearchInput value={searchQuery} onChange={onSearchChange} />
        )}
        {leftExtra}
      </div>

      {/* 右侧功能区：平台快捷动作 + 区域渠道筛选 + 配置（筛选/排序）+ 隐私/刷新 + 导入 + 更多 */}
      <div className="ml-auto flex max-w-full flex-wrap items-center justify-end gap-1.5">
        {rightExtra}

        {afterFilterExtra}

        {showFilterPopover && filterConfig && (
          <AccountFilterPopover
            activePlatform={platform}
            groups={filterConfig.groups}
            allTags={filterConfig.allTags}
            availableTiers={filterConfig.availableTiers}
            healthCounts={filterConfig.healthCounts}
            tierCounts={filterConfig.tierCounts}
            groupCounts={filterConfig.groupCounts}
            tagCounts={filterConfig.tagCounts}
            groupFilters={filterConfig.groupFilters}
            tierFilters={filterConfig.tierFilters}
            healthFilters={filterConfig.healthFilters}
            tagFilters={filterConfig.tagFilters}
            excludeTagFilters={filterConfig.excludeTagFilters}
            sortBy={filterConfig.sortBy}
            currentFirst={filterConfig.currentFirst}
            presets={filterConfig.presets}
            activePresetId={filterConfig.activePresetId}
            onToggleGroup={filterConfig.onToggleGroup}
            onToggleTier={filterConfig.onToggleTier}
            onToggleHealth={filterConfig.onToggleHealth}
            onToggleTag={filterConfig.onToggleTag}
            onToggleExcludeTag={filterConfig.onToggleExcludeTag}
            onClearGroups={filterConfig.onClearGroups}
            onClearTiers={filterConfig.onClearTiers}
            onClearHealth={filterConfig.onClearHealth}
            onClearTags={filterConfig.onClearTags}
            onSortChange={filterConfig.onSortChange}
            onToggleCurrentFirst={filterConfig.onToggleCurrentFirst}
            onSelectPreset={filterConfig.onSelectPreset}
            onSavePreset={filterConfig.onSavePreset}
            onDeletePreset={filterConfig.onDeletePreset}
            onResetFilters={filterConfig.onResetFilters}
            onOpenGroupManager={filterConfig.onOpenGroupManager}
            onOpenTagManager={filterConfig.onOpenTagManager}
          />
        )}

        <div className="flex shrink-0 items-center gap-1.5" data-testid="aihub-toolbar-actions">
          <div className="flex shrink-0 items-center gap-1" data-testid="aihub-toolbar-utility-actions">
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
              title={`手动刷新 ${platformLabel} 配额（先按序刷新当前可见账号，再刷新隐藏账号）`}
              aria-label={`刷新 ${platformLabel} 配额`}
              data-testid="ai-refresh-all"
              disabled={refreshingAll}
              onClick={onRefreshAll}
            >
              <RefreshCw size={14} className={refreshingAll ? "animate-spin" : ""} />
            </MoteHaloIconButton>
          </div>

          <div className="relative flex shrink-0 items-center gap-1.5">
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
                  title="更多操作、视图、用量与设置"
                  aria-label="更多操作与设置"
                  data-testid="ai-more-menu"
                  active={menuOpen}
                >
                  <MoreHorizontal size={15} />
                </MoteHaloIconButton>
              }
            >
              <ToolbarMenuItem
                icon={
                  viewMode === "grid" ? (
                    <LayoutGrid size={13} />
                  ) : viewMode === "compact" ? (
                    <Grid2x2 size={13} />
                  ) : (
                    <List size={13} />
                  )
                }
                label="切换展示视图"
                badge={ViewModeLabels[viewMode]}
                testId="ai-toggle-view"
                onClick={() => {
                  setMenuOpen(false);
                  onToggleViewMode();
                }}
              />
              {onOpenPlatformUsage && (
                <ToolbarMenuItem
                  icon={<BarChart3 size={13} />}
                  label={usageMenuLabel ?? `${platformLabel} 用量统计`}
                  testId={`ai-open-usage-${platform}`}
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenPlatformUsage();
                  }}
                />
              )}
              {onOpenUsageRecovery && (
                <ToolbarMenuItem
                  icon={<Database size={13} />}
                  label="扫描本地记录与校准额度"
                  testId="ai-open-usage-recovery"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenUsageRecovery();
                  }}
                />
              )}
              {onOpenRefreshStrategy && (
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
              )}
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
              <ToolbarMenuItem
                icon={<FolderInput size={13} />}
                label={`读取本机 ${platformLabel} 登录态`}
                testId={`ai-import-local-${platform}`}
                onClick={() => {
                  setMenuOpen(false);
                  onImportLocal();
                }}
              />
              <ToolbarMenuItem
                icon={<ScanSearch size={13} />}
                label={reconciling ? "正在重新对账本机..." : "重新对账本机登录态"}
                onClick={() => {
                  setMenuOpen(false);
                  onReconcileLocal();
                }}
              />
              {canRestartClient && onRestartClient && (
                <ToolbarMenuItem
                  icon={<Power size={13} />}
                  label={`安全重启 ${platformLabel} 客户端`}
                  testId="ai-menu-restart-client"
                  onClick={() => {
                    setMenuOpen(false);
                    setRestartConfirmOpen(true);
                  }}
                />
              )}
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
              {onOpenGroupTagManager && (
                <ToolbarMenuItem
                  icon={<FolderKanban size={13} />}
                  label="分组与标签管理"
                  testId="ai-menu-group-tags"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenGroupTagManager();
                  }}
                />
              )}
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
              {moreMenuExtra ? moreMenuExtra(() => setMenuOpen(false)) : null}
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
      {onRestartClient && (
        <MoteHaloConfirmDialog
          open={restartConfirmOpen}
          title={`重启 ${platformLabel} 客户端`}
          description={`将关闭当前正在运行的 ${platformLabel} 客户端进程并重新启动，进行中的会话可能会被中断。确定继续吗？`}
          confirmLabel="确认重启"
          danger
          onCancel={() => setRestartConfirmOpen(false)}
          onConfirm={() => {
            setRestartConfirmOpen(false);
            onRestartClient();
          }}
        />
      )}
    </div>
  );
};

export const ToolbarMenuItem: React.FC<{
  readonly icon: React.ReactNode;
  readonly label: string;
  readonly badge?: string;
  readonly testId?: string;
  readonly onClick: () => void;
}> = ({ icon, label, badge, testId, onClick }) => (
  <button
    type="button"
    role="menuitem"
    data-testid={testId}
    onClick={onClick}
    className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
    style={{ color: "var(--motehalo-text-primary)" }}
  >
    <span className="flex items-center gap-2">
      {icon}
      <span>{label}</span>
    </span>
    {badge && (
      <span
        className="inline-flex h-4 min-w-[16px] items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold tabular-nums"
        style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}
      >
        {badge}
      </span>
    )}
  </button>
);
