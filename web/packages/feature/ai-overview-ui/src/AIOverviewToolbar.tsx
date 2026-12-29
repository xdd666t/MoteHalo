import React, { useState } from "react";
import {
  Archive,
  CalendarCheck2,
  ChevronDown,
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
  TerminalSquare,
  Trash2,
} from "lucide-react";
import {
  getAIPlatformPlugin,
  type OverviewSnapshot,
} from "@motehalo/ai-sdk";
import { ToolbarMenuItem, ToolbarSearchInput } from "@motehalo/ai-workbench";
import { MoteHaloButton, MoteHaloIconButton, MoteHaloPopover } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

export interface AIOverviewToolbarProps {
  readonly overview: OverviewSnapshot | null;
  readonly privacyMode: boolean;
  readonly refreshingAll: boolean;
  readonly reconciling: boolean;
  readonly batchBusy: boolean;
  readonly searchQuery: string;
  readonly refreshStrategyBadge?: string;
  readonly cliUpdateBadge?: string;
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
  readonly onOpenCliManager: () => void;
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
  cliUpdateBadge,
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
  onOpenCliManager,
  onOpenSettings,
  onCheckinAllPlatform,
}) => {
  useAppLocale();
  const [menuOpen, setMenuOpen] = useState(false);
  const [checkinMenuOpen, setCheckinMenuOpen] = useState(false);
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

  const checkinTotalDone = checkinButtons.reduce((sum, b) => sum + b.done, 0);
  const checkinTotalCapable = checkinButtons.reduce((sum, b) => sum + b.total, 0);

  return (
    <div
      data-testid="ai-overview-toolbar"
      className="flex shrink-0 flex-wrap items-center justify-between gap-x-2 gap-y-1.5 rounded-[14px] px-2.5 py-1.5 xl:flex-nowrap xl:px-3"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      {/* 左侧：全平台紧凑健康态势摘要 + 弹性跨平台搜索框 */}
      <div
        className="flex min-w-0 max-w-full flex-1 flex-wrap items-center gap-x-2 gap-y-1.5 xl:flex-nowrap xl:gap-x-2.5"
        data-testid="ai-overview-toolbar-left"
      >
        <div
          className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs xl:flex-nowrap xl:gap-x-2.5"
          data-testid="ai-overview-summary-pills"
        >
          <SummaryStat label={t("aiOverview:toolbar.managedAccounts")} value={String(overview?.totalAccounts ?? 0)} />
          <SummaryStat label={t("aiOverview:toolbar.healthy")} value={String(overview?.healthyAccounts ?? 0)} tone="success" />
          {(overview?.abnormalAccounts ?? 0) > 0 && (
            <SummaryStat
              label={t("aiOverview:toolbar.abnormal")}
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

        <ToolbarSearchInput
          value={searchQuery}
          onChange={onSearchChange}
          placeholder={t("aiOverview:toolbar.searchPlaceholder")}
          className="w-auto xl:w-auto min-w-[160px] max-w-none flex-1 shrink px-2 xl:px-2.5"
        />
      </div>

      {/* 右侧：聚合签到胶囊 + 隐私/刷新 + 导入 + 更多 */}
      <div className="ml-auto flex max-w-full shrink-0 flex-wrap items-center justify-end gap-1.5 xl:flex-nowrap">
        {checkinButtons.length > 0 && (
          <MoteHaloPopover
            open={checkinMenuOpen}
            onOpenChange={setCheckinMenuOpen}
            side="bottom"
            align="end"
            sideOffset={8}
            collisionPadding={12}
            role="menu"
            ariaLabel={t("aiOverview:toolbar.checkinMenuAria")}
            testId="ai-overview-checkin-dropdown"
            contentClassName="flex w-[224px] max-w-[calc(100vw-24px)] max-h-[min(360px,calc(100vh-88px))] flex-col gap-0.5 overflow-y-auto rounded-[12px] p-1.5"
            contentStyle={{
              backgroundColor: "var(--motehalo-surface)",
              border: "1px solid var(--motehalo-border)",
              boxShadow: "var(--motehalo-shadow-float)",
            }}
            trigger={
              <button
                type="button"
                data-testid="ai-overview-checkin-menu"
                aria-expanded={checkinMenuOpen}
                aria-haspopup="menu"
                disabled={batchBusy}
                title={t("aiOverview:toolbar.checkinMenuAria")}
                className="motehalo-focus-ring inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[9px] px-2.5 text-xs font-medium whitespace-nowrap cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-hover)] disabled:cursor-not-allowed disabled:opacity-45"
                style={{
                  backgroundColor: checkinMenuOpen ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                  color: checkinMenuOpen ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: checkinMenuOpen ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                }}
              >
                <CalendarCheck2 size={13} className="shrink-0" />
                <span className="tabular-nums">
                  {t("aiOverview:toolbar.checkinMenuBtn", { done: checkinTotalDone, total: checkinTotalCapable })}
                </span>
                <ChevronDown
                  size={12}
                  className={`shrink-0 transition-transform duration-150 ${checkinMenuOpen ? "rotate-180" : ""}`}
                />
              </button>
            }
          >
            {checkinButtons.map((btn) => (
              <button
                key={btn.platform}
                type="button"
                role="menuitem"
                data-testid={`ai-checkin-all-${btn.platform}`}
                disabled={batchBusy}
                onClick={() => {
                  setCheckinMenuOpen(false);
                  onCheckinAllPlatform(btn.platform);
                }}
                className="flex w-full items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-left text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:cursor-not-allowed disabled:opacity-45"
                style={{ color: "var(--motehalo-text-primary)" }}
              >
                <span className="flex min-w-0 items-center gap-2">
                  <CalendarCheck2 size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
                  <span className="truncate">
                    {t("aiOverview:toolbar.checkinAllBtn", { label: btn.label, done: btn.done, total: btn.total })}
                  </span>
                </span>
              </button>
            ))}
          </MoteHaloPopover>
        )}

        <div className="flex shrink-0 items-center gap-1.5" data-testid="aihub-toolbar-actions">
          <div
            className="flex shrink-0 items-center gap-1"
            data-testid="aihub-toolbar-utility-actions"
          >
            <MoteHaloIconButton
              title={privacyMode ? t("aiOverview:toolbar.privacyOff") : t("aiOverview:toolbar.privacyOn")}
              aria-label={t("aiOverview:toolbar.privacyAria")}
              data-testid="ai-toggle-privacy"
              active={privacyMode}
              onClick={onTogglePrivacy}
            >
              {privacyMode ? <EyeOff size={14} /> : <Eye size={14} />}
            </MoteHaloIconButton>
            <MoteHaloIconButton
              title={t("aiOverview:toolbar.refreshAllTitle")}
              aria-label={t("aiOverview:toolbar.refreshAllAria")}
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
            <span>{t("aiOverview:toolbar.importShort")}</span>
            <span className="hidden xl:inline">{t("aiOverview:toolbar.importSuffix")}</span>
          </MoteHaloButton>

          <MoteHaloPopover
            open={menuOpen}
            onOpenChange={setMenuOpen}
            side="bottom"
            align="end"
            sideOffset={8}
            collisionPadding={12}
            role="menu"
            ariaLabel={t("aiOverview:toolbar.moreMenuAria")}
            testId="ai-more-dropdown"
            contentClassName="flex w-[228px] max-w-[calc(100vw-24px)] max-h-[min(520px,calc(100vh-88px))] flex-col gap-0.5 overflow-y-auto rounded-[12px] p-1.5"
            contentStyle={{
              backgroundColor: "var(--motehalo-surface)",
              border: "1px solid var(--motehalo-border)",
              boxShadow: "var(--motehalo-shadow-float)",
            }}
            trigger={
              <MoteHaloIconButton
                title={t("aiOverview:toolbar.moreMenuTitle")}
                aria-label={t("aiOverview:toolbar.moreMenuAria")}
                data-testid="ai-more-menu"
                active={menuOpen}
              >
                <MoreHorizontal size={15} />
              </MoteHaloIconButton>
            }
          >
            <ToolbarMenuItem
              icon={<Database size={13} />}
              label={t("aiOverview:toolbar.menuUsageRecovery")}
              testId="ai-open-usage-recovery-all"
              onClick={() => {
                setMenuOpen(false);
                onOpenUsageRecovery();
              }}
            />
            <ToolbarMenuItem
              icon={<SlidersHorizontal size={13} />}
              label={t("aiOverview:toolbar.menuRefreshStrategy")}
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
              label={reconciling ? t("aiOverview:toolbar.menuReconciling") : t("aiOverview:toolbar.menuReconcile")}
              onClick={() => {
                setMenuOpen(false);
                onReconcileLocal();
              }}
            />
            <ToolbarMenuItem
              icon={<FolderKanban size={13} />}
              label={t("aiOverview:toolbar.menuGroupTags")}
              testId="ai-menu-group-tags"
              onClick={() => {
                setMenuOpen(false);
                onOpenGroupTagManager();
              }}
            />
            <ToolbarMenuItem
              icon={<Archive size={13} />}
              label={t("aiOverview:toolbar.menuBackup")}
              testId="ai-menu-backup"
              onClick={() => {
                setMenuOpen(false);
                onOpenBackupExport();
              }}
            />
            <ToolbarMenuItem
              icon={<Trash2 size={13} />}
              label={t("aiOverview:toolbar.menuRecycle")}
              badge={recycledCount > 0 ? String(recycledCount) : undefined}
              testId="ai-menu-recycle"
              onClick={() => {
                setMenuOpen(false);
                onOpenRecycleBin();
              }}
            />
            <ToolbarMenuItem
              icon={<History size={13} />}
              label={t("aiOverview:toolbar.menuHistory")}
              testId="ai-menu-history"
              onClick={() => {
                setMenuOpen(false);
                onOpenSwitchHistory();
              }}
            />
            <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
            <ToolbarMenuItem
              icon={<TerminalSquare size={13} />}
              label={t("aiOverview:toolbar.menuCliManager")}
              badge={cliUpdateBadge}
              testId="ai-open-cli-manager"
              onClick={() => {
                setMenuOpen(false);
                onOpenCliManager();
              }}
            />
            <ToolbarMenuItem
              icon={<Settings2 size={13} />}
              label={t("aiOverview:toolbar.menuSettings")}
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
      ? "var(--motehalo-success-text)"
      : tone === "warning"
        ? "var(--motehalo-warning-text)"
        : tone === "danger"
          ? "var(--motehalo-danger-text)"
          : "var(--motehalo-text-primary)";
  return (
    <div className="inline-flex shrink-0 items-baseline gap-1 whitespace-nowrap">
      <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {label}
      </span>
      <span className="font-mono text-[13px] font-bold tabular-nums" style={{ color }}>
        {value}
      </span>
      {extra && (
        <span
          className="font-mono text-[10px] tabular-nums"
          style={{ color: "var(--motehalo-warning-text)" }}
        >
          ({extra})
        </span>
      )}
    </div>
  );
};
