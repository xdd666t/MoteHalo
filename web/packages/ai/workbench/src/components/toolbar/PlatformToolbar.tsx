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
  TerminalSquare,
  Trash2,
} from "lucide-react";
import { getAIPlatformPlugin, type AIViewMode } from "@motehalo/ai-sdk";
import { MoteHaloButton, MoteHaloConfirmDialog, MoteHaloIconButton, MoteHaloPopover } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import { AccountFilterPopover, type AccountFilterPopoverProps } from "../AccountFilterPopover";
import {
  PlatformSubTabs,
  ToolbarSearchInput,
  type PlatformSubTabContext,
} from "./PlatformToolbarControls";

export type ToolbarFilterConfig = Omit<AccountFilterPopoverProps, "activePlatform"> & {
  readonly visible?: boolean;
};

const ViewModeLabelKeys: Record<AIViewMode, string> = {
  grid: "aiWorkbench:toolbar.viewGrid",
  compact: "aiWorkbench:toolbar.viewCompact",
  list: "aiWorkbench:toolbar.viewList",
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
  readonly cliUpdateBadge?: string;
  readonly onOpenRefreshStrategy?: () => void;
  readonly onOpenCliManager?: () => void;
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
  cliUpdateBadge,
  onOpenRefreshStrategy,
  onOpenCliManager,
  onOpenSettings,
}) => {
  useAppLocale();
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
              title={privacyMode ? t("aiWorkbench:toolbar.privacyOff") : t("aiWorkbench:toolbar.privacyOn")}
              aria-label={t("aiWorkbench:toolbar.privacyAria")}
              data-testid="ai-toggle-privacy"
              active={privacyMode}
              onClick={onTogglePrivacy}
            >
              {privacyMode ? <EyeOff size={14} /> : <Eye size={14} />}
            </MoteHaloIconButton>
            <MoteHaloIconButton
              title={t("aiWorkbench:toolbar.refreshPlatformTitle", { name: platformLabel })}
              aria-label={t("aiWorkbench:toolbar.refreshPlatformAria", { name: platformLabel })}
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
              <span>{t("aiWorkbench:toolbar.importShort")}</span>
              <span className="hidden xl:inline">{t("aiWorkbench:toolbar.importSuffix")}</span>
            </MoteHaloButton>
            <MoteHaloPopover
              open={menuOpen}
              onOpenChange={setMenuOpen}
              side="bottom"
              align="end"
              sideOffset={8}
              collisionPadding={12}
              role="menu"
              ariaLabel={t("aiWorkbench:toolbar.moreMenuAria")}
              testId="ai-more-dropdown"
              contentClassName="flex w-[232px] max-w-[calc(100vw-24px)] max-h-[min(520px,calc(100vh-88px))] flex-col gap-0.5 overflow-y-auto rounded-[12px] p-1.5"
              contentStyle={{
                backgroundColor: "var(--motehalo-surface)",
                border: "1px solid var(--motehalo-border)",
                boxShadow: "var(--motehalo-shadow-float)",
              }}
              trigger={
                <MoteHaloIconButton
                  title={t("aiWorkbench:toolbar.moreMenuTitle")}
                  aria-label={t("aiWorkbench:toolbar.moreMenuAria")}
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
                label={t("aiWorkbench:toolbar.switchViewMode")}
                badge={t(ViewModeLabelKeys[viewMode])}
                testId="ai-toggle-view"
                onClick={() => {
                  setMenuOpen(false);
                  onToggleViewMode();
                }}
              />
              {onOpenPlatformUsage && (
                <ToolbarMenuItem
                  icon={<BarChart3 size={13} />}
                  label={usageMenuLabel ?? t("aiWorkbench:toolbar.platformUsageDefault", { name: platformLabel })}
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
                  label={t("aiWorkbench:toolbar.usageRecovery")}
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
                  label={t("aiWorkbench:toolbar.refreshStrategy")}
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
                label={t("aiWorkbench:toolbar.importLocalPlatform", { name: platformLabel })}
                testId={`ai-import-local-${platform}`}
                onClick={() => {
                  setMenuOpen(false);
                  onImportLocal();
                }}
              />
              <ToolbarMenuItem
                icon={<ScanSearch size={13} />}
                label={reconciling ? t("aiWorkbench:toolbar.reconcilingLocal") : t("aiWorkbench:toolbar.reconcileLocal")}
                onClick={() => {
                  setMenuOpen(false);
                  onReconcileLocal();
                }}
              />
              {canRestartClient && onRestartClient && (
                <ToolbarMenuItem
                  icon={<Power size={13} />}
                  label={t("aiWorkbench:toolbar.restartPlatform", { name: platformLabel })}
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
                  label={t("aiWorkbench:toolbar.groupTagManager")}
                  testId="ai-menu-group-tags"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenGroupTagManager();
                  }}
                />
              )}
              <ToolbarMenuItem
                icon={<Archive size={13} />}
                label={t("aiWorkbench:toolbar.backupExport")}
                testId="ai-menu-backup"
                onClick={() => {
                  setMenuOpen(false);
                  onOpenBackupExport();
                }}
              />
              <ToolbarMenuItem
                icon={<Trash2 size={13} />}
                label={t("aiWorkbench:toolbar.recycleBin")}
                badge={recycledCount > 0 ? String(recycledCount) : undefined}
                testId="ai-menu-recycle"
                onClick={() => {
                  setMenuOpen(false);
                  onOpenRecycleBin();
                }}
              />
              <ToolbarMenuItem
                icon={<History size={13} />}
                label={t("aiWorkbench:toolbar.switchHistory")}
                testId="ai-menu-history"
                onClick={() => {
                  setMenuOpen(false);
                  onOpenSwitchHistory();
                }}
              />
              {moreMenuExtra ? moreMenuExtra(() => setMenuOpen(false)) : null}
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
              {onOpenCliManager && (
                <ToolbarMenuItem
                  icon={<TerminalSquare size={13} />}
                  label={t("aiWorkbench:toolbar.cliManager")}
                  badge={cliUpdateBadge}
                  testId="ai-open-cli-manager"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenCliManager();
                  }}
                />
              )}
              <ToolbarMenuItem
                icon={<Settings2 size={13} />}
                label={t("aiWorkbench:toolbar.aiSettings")}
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
          title={t("aiWorkbench:toolbar.restartTitle", { name: platformLabel })}
          description={t("aiWorkbench:toolbar.restartDesc", { name: platformLabel })}
          confirmLabel={t("aiWorkbench:toolbar.restartConfirm")}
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
    <span className="flex min-w-0 items-center gap-2">
      <span className="shrink-0">{icon}</span>
      <span className="truncate">{label}</span>
    </span>
    {badge && (
      <span
        className="inline-flex h-4 min-w-[16px] shrink-0 items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold tabular-nums"
        style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent-text)" }}
      >
        {badge}
      </span>
    )}
  </button>
);
