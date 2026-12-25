import React from "react";
import {
  AlertTriangle,
  ArrowRight,
  CalendarCheck2,
  FolderInput,
  Loader2,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Sparkles,
} from "lucide-react";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  maskIdentity,
  planBadgeTone,
  quotaColor,
  resolvePlatformQuickView,
  type AccountProjection,
  type AccountTabFilterState,
  type ClientStatus,
  type OverviewPlatformCard,
  type OverviewSnapshot,
} from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

export interface DashboardOverviewSectionProps {
  readonly overview: OverviewSnapshot;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly refreshingAll: boolean;
  readonly busySwitchKey: string | null;
  readonly importingPlatform: string | null;
  readonly batchBusy: boolean;
  readonly hideSummaryBar?: boolean;
  readonly tabFilters?: Readonly<Record<string, AccountTabFilterState>>;
  readonly onSelectPlatform: (platform: string) => void;
  readonly onSwitchAccount: (platform: string, accountId: string) => void;
  readonly onRefreshPlatform: (platform: string) => void;
  readonly onRestartClient: (platform: string) => void;
  readonly onImportLocal: (platform: string) => void;
  readonly onOpenImport: (platform: string) => void;
  readonly onCheckinAllPlatform?: (platform: string) => void;
}

function clientStatusBadge(
  client: ClientStatus | undefined,
  totalCount: number,
): {
  readonly text: string;
  readonly tone: "success" | "warning" | "neutral";
  readonly detail: string;
} {
  if (!client) {
    return {
      text: totalCount === 0 ? t("aiOverview:dashboard.statusNotAdded") : t("aiOverview:dashboard.statusNotDetected"),
      tone: "neutral",
      detail: totalCount === 0 ? t("aiOverview:dashboard.statusNotAddedDetail") : t("aiOverview:dashboard.statusNotDetectedDetail"),
    };
  }
  const versionSuffix =
    client.installKind === "msix"
      ? `Store MSIX${client.installedVersion ? ` v${client.installedVersion}` : ""}`
      : client.clientExePath
        ? client.clientExePath
        : "";
  if (client.syncWarning) {
    return { text: t("aiOverview:dashboard.statusSyncNeeded"), tone: "warning", detail: client.syncWarning };
  }
  if (client.running) {
    return {
      text: client.installKind === "msix" ? t("aiOverview:dashboard.statusMsixRunning") : t("aiOverview:dashboard.statusRunning"),
      tone: "success",
      detail: versionSuffix || t("aiOverview:dashboard.statusRunningDetail"),
    };
  }
  if (client.diskMatched || client.detected) {
    if (totalCount === 0) {
      return {
        text: t("aiOverview:dashboard.statusNotAdded"),
        tone: "neutral",
        detail: versionSuffix || t("aiOverview:dashboard.statusNotAddedDetail"),
      };
    }
    return {
      text: client.installKind === "msix" ? t("aiOverview:dashboard.statusMsixReady") : t("aiOverview:dashboard.statusReconciled"),
      tone: "success",
      detail: versionSuffix || t("aiOverview:dashboard.statusCredsReady"),
    };
  }
  return {
    text: totalCount === 0 ? t("aiOverview:dashboard.statusNotAdded") : t("aiOverview:dashboard.statusSignedOut"),
    tone: "neutral",
    detail: versionSuffix || (totalCount === 0 ? t("aiOverview:dashboard.statusNotAddedDetail") : t("aiOverview:dashboard.statusSignedOutDetail")),
  };
}

const FallbackActiveProjectionBody: React.FC<{
  readonly projection: AccountProjection;
  readonly privacyMode: boolean;
}> = ({ projection, privacyMode }) => {
  const chips = projection.quotaChips ?? [];
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(projection.title, privacyMode)}
        </span>
        {projection.planLabel && (
          <MoteHaloBadge tone={planBadgeTone(projection.planLabel)}>{projection.planLabel}</MoteHaloBadge>
        )}
      </div>
      {chips.length > 0 ? (
        <div className="grid grid-cols-2 gap-1.5">
          {chips.slice(0, 4).map((chip, idx) => (
            <div
              key={chip.key ?? `${chip.label}-${idx}`}
              className="flex flex-col gap-1 rounded-[8px] px-2 py-1.5"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                border: "1px solid var(--motehalo-border)",
              }}
              title={chip.tooltip}
            >
              <div className="flex items-center justify-between gap-1 text-[10.5px]">
                <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {chip.label}
                </span>
                <span
                  className="font-mono font-semibold tabular-nums"
                  style={{ color: quotaColor(chip.percentage) }}
                >
                  {chip.valueText || `${Math.round(chip.percentage)}%`}
                </span>
              </div>
              <div
                className="h-1 w-full overflow-hidden rounded-full"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
              >
                <div
                  className="h-full rounded-full"
                  style={{
                    width: `${Math.max(0, Math.min(100, chip.percentage))}%`,
                    backgroundColor: quotaColor(chip.percentage),
                  }}
                />
              </div>
              {chip.resetHint && (
                <div
                  className="truncate font-sans text-[10.5px] leading-[14px] tabular-nums"
                  style={{ color: "var(--motehalo-text-tertiary)" }}
                >
                  {chip.resetHint}
                </div>
              )}
            </div>
          ))}
        </div>
      ) : (
        <div
          className="font-mono text-xs font-semibold tabular-nums"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          {projection.primaryMetric || t("aiOverview:dashboard.pendingRefresh")}
        </div>
      )}
    </div>
  );
};

export const DashboardOverviewSection: React.FC<DashboardOverviewSectionProps> = ({
  overview,
  privacyMode,
  nowMs,
  refreshingAll,
  busySwitchKey,
  importingPlatform,
  batchBusy,
  hideSummaryBar = false,
  tabFilters,
  onSelectPlatform,
  onSwitchAccount,
  onRefreshPlatform,
  onRestartClient,
  onImportLocal,
  onOpenImport,
  onCheckinAllPlatform,
}) => {
  useAppLocale();
  const extraBadges = overview.platforms
    .filter((card) => Boolean(card.summary.extraBadge && card.summary.total > 0))
    .map((card) => ({
      id: card.descriptor.id,
      label: card.descriptor.shortName,
      text: card.summary.extraBadge!,
      hint: card.summary.extraBadgeHint,
      tone: card.summary.extraBadgeTone,
    }));

  const checkinButtons = overview.platforms
    .filter(
      (card) =>
        card.descriptor.supportsCheckin &&
        (card.summary.checkinCapable ?? card.summary.total) > 0,
    )
    .map((card) => {
      const plugin = getAIPlatformPlugin(card.descriptor.id);
      return {
        platform: card.descriptor.id,
        label: plugin?.checkinTabLabel ?? card.descriptor.shortName,
        done: card.summary.checkedIn ?? 0,
        total: card.summary.checkinCapable ?? card.summary.total,
      };
    });

  return (
    <div className="flex flex-col gap-3" data-testid="aihub-dashboard-overview">
      {/* 顶部紧凑健康态势条 */}
      {!hideSummaryBar && (
        <div
          className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] px-3 py-2 text-xs"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex flex-wrap items-center gap-3">
            <StatPill label={t("aiOverview:toolbar.managedAccounts")} value={String(overview.totalAccounts)} />
            <StatPill label={t("aiOverview:toolbar.healthy")} value={String(overview.healthyAccounts)} tone="success" />
            {overview.abnormalAccounts > 0 && (
              <StatPill label={t("aiOverview:toolbar.abnormal")} value={String(overview.abnormalAccounts)} tone="danger" />
            )}
            {extraBadges.map((item) => (
              <StatPill
                key={item.id}
                label={item.label}
                value={item.text}
                extra={item.hint}
                tone={item.tone}
              />
            ))}
          </div>

          {checkinButtons.length > 0 && onCheckinAllPlatform && (
            <div className="flex flex-wrap items-center gap-1.5">
              {checkinButtons.map((btn) => (
                <MoteHaloButton
                  key={btn.platform}
                  size="sm"
                  variant="secondary"
                  disabled={batchBusy}
                  icon={<CalendarCheck2 size={12} />}
                  onClick={() => onCheckinAllPlatform(btn.platform)}
                >
                  {t("aiOverview:toolbar.checkinAllBtn", { label: btn.label, done: btn.done, total: btn.total })}
                </MoteHaloButton>
              ))}
            </div>
          )}
        </div>
      )}

      {/* 全平台双半区仪表盘卡片 */}
      <div
        data-testid="aihub-dashboard-grid"
        className="grid gap-2.5 sm:gap-3"
        style={{ gridTemplateColumns: "repeat(auto-fit, minmax(264px, 1fr))" }}
      >
        {overview.platforms.map((card) => {
          const pid = card.descriptor.id;
          const plugin = getAIPlatformPlugin(pid);
          const view = resolvePlatformQuickView(card, {
            tabFilter: tabFilters?.[pid],
            privacyMode,
          });
          const recommended = view.recommended
            ? {
                ...view.recommended,
                switching: busySwitchKey === `${pid}:${view.recommended.id}`,
                onSwitch: () => onSwitchAccount(pid, view.recommended!.id),
              }
            : null;

          const activeProj =
            card.summary.activeAccount ??
            card.accounts.find((a) => a.id === card.activeAccountId);

          let currentBody: React.ReactNode | null = null;
          if (card.activeEnvelope && plugin?.renderOverviewActiveBody) {
            currentBody = plugin.renderOverviewActiveBody({
              account: card.activeEnvelope,
              privacyMode,
              nowMs,
            });
          } else if (activeProj) {
            currentBody = (
              <FallbackActiveProjectionBody projection={activeProj} privacyMode={privacyMode} />
            );
          }

          return (
            <PlatformSplitCard
              key={pid}
              card={card}
              totalCount={view.totalCount}
              filterScoped={view.filterScoped}
              refreshing={refreshingAll}
              importing={importingPlatform === pid}
              currentBody={currentBody}
              recommended={recommended}
              onOpenAll={() => onSelectPlatform(pid)}
              onRefresh={() => onRefreshPlatform(pid)}
              onRestart={() => onRestartClient(pid)}
              onImportLocal={() => onImportLocal(pid)}
              onOpenImport={() => onOpenImport(pid)}
            />
          );
        })}
      </div>
    </div>
  );
};

const StatPill: React.FC<{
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
          style={{ color: "var(--motehalo-warning-text)" }}
        >
          ({extra})
        </span>
      )}
    </div>
  );
};

interface RecommendedCardModel {
  readonly id: string;
  readonly label: string;
  readonly tier: string;
  readonly reason: string;
  readonly switching: boolean;
  readonly onSwitch: () => void;
}

const PlatformSplitCard: React.FC<{
  readonly card: OverviewPlatformCard;
  readonly totalCount: number;
  readonly filterScoped?: boolean;
  readonly refreshing: boolean;
  readonly importing: boolean;
  readonly currentBody: React.ReactNode | null;
  readonly recommended: RecommendedCardModel | null;
  readonly onOpenAll: () => void;
  readonly onRefresh: () => void;
  readonly onRestart: () => void;
  readonly onImportLocal: () => void;
  readonly onOpenImport: () => void;
}> = ({
  card,
  totalCount,
  filterScoped = false,
  refreshing,
  importing,
  currentBody,
  recommended,
  onOpenAll,
  onRefresh,
  onRestart,
  onImportLocal,
  onOpenImport,
}) => {
  const pid = card.descriptor.id;
  const plugin = getAIPlatformPlugin(pid);
  const label = plugin?.displayName ?? card.descriptor.displayName;
  const softBg = plugin?.brandSoftBg ?? card.descriptor.brandSoftBg ?? "var(--motehalo-accent-soft)";
  const accent = plugin?.brandColorLight ?? card.descriptor.brandColorLight ?? "var(--motehalo-accent)";
  const client = card.client;
  const badge = clientStatusBadge(client, totalCount);
  const isEmpty = totalCount === 0;
  // 仅在本机客户端实际运行时展示重启电源图标，避免未运行/未纳管卡片引发误解
  const canRestart = Boolean(client && client.running && (client.clientExeExists || client.installKind === "msix"));

  return (
    <section
      data-testid={`overview-card-${pid}`}
      data-empty={isEmpty ? "true" : undefined}
      className={`flex h-full flex-col justify-between rounded-[15px] ${isEmpty ? "min-h-[176px] gap-2.5 p-3.5" : "gap-3 p-3.5 sm:p-4"}`}
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      {/* 头部：品牌 + 状态胶囊 + 平台快捷动作 */}
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2.5">
          <span
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[10px]"
            style={{ backgroundColor: softBg, color: accent }}
          >
            <PlatformBrandIcon platformId={pid} descriptor={card.descriptor} size={16} />
          </span>
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <h3
                className="truncate text-[14px] font-semibold"
                style={{ color: "var(--motehalo-text-primary)" }}
              >
                {label}
              </h3>
            </div>
            <div className="mt-0.5 flex items-center gap-1.5" title={badge.detail}>
              <MoteHaloBadge tone={badge.tone} dot>
                {badge.text}
              </MoteHaloBadge>
            </div>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1">
          {totalCount > 0 && (
            <MoteHaloIconButton
              size="sm"
              title={t("aiOverview:dashboard.refreshPlatformTitle", { name: label })}
              aria-label={t("aiOverview:dashboard.refreshPlatformAria", { name: label })}
              disabled={refreshing}
              onClick={onRefresh}
            >
              <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
            </MoteHaloIconButton>
          )}
          {canRestart && (
            <MoteHaloIconButton
              size="sm"
              data-testid={`overview-restart-${pid}`}
              title={t("aiOverview:dashboard.restartPlatformTitle", { name: label })}
              aria-label={t("aiOverview:dashboard.restartPlatformAria", { name: label })}
              onClick={onRestart}
            >
              <RotateCw size={13} />
            </MoteHaloIconButton>
          )}
        </div>
      </div>

      {/* 上半区：当前生效账号（未纳管 0 账号卡片保持一致槽位高度与按钮描边层次） */}
      <div
        className={`flex flex-1 flex-col rounded-[12px] ${isEmpty ? "justify-center gap-2 px-3 py-2.5" : "gap-2 p-3"}`}
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        {!isEmpty && (
          <div
            className="flex items-center justify-between gap-2 text-[10px] font-semibold uppercase tracking-wide"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <span>{t("aiOverview:dashboard.currentLocalAccount")}</span>
            {client?.syncWarning && (
              <span
                className="inline-flex items-center gap-1 normal-case"
                style={{ color: "var(--motehalo-warning-text)" }}
              >
                <AlertTriangle size={10} />
                {t("aiOverview:dashboard.syncDrift")}
              </span>
            )}
          </div>
        )}
        {currentBody ? (
          currentBody
        ) : (
          <div className={`flex flex-col items-start justify-center gap-2 ${isEmpty ? "py-0.5" : "flex-1 py-2"}`}>
            <div className="text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {isEmpty
                ? t("aiOverview:dashboard.noAccountsImported", { name: label })
                : t("aiOverview:dashboard.unmatchedLocalLogin")}
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {client?.detected && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  disabled={importing}
                  icon={
                    importing ? (
                      <Loader2 size={12} className="animate-spin" />
                    ) : (
                      <FolderInput size={12} />
                    )
                  }
                  onClick={onImportLocal}
                >
                  {t("aiOverview:dashboard.readLocalLogin")}
                </MoteHaloButton>
              )}
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<Plus size={12} />}
                onClick={onOpenImport}
              >
                {isEmpty ? t("aiOverview:dashboard.addInline").replace(/^\+\s*/, "") : t("aiOverview:dashboard.importOrAdd")}
              </MoteHaloButton>
            </div>
          </div>
        )}
      </div>

      {/* 下半区：推荐切换最佳备用账号（未纳管 0 账号卡片隐藏空占位区，减少首屏噪音） */}
      {!isEmpty && (
      <div
        className="flex flex-col gap-2 rounded-[12px] p-3"
        style={{
          backgroundColor: recommended ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
          border: recommended
            ? "1px solid var(--motehalo-accent-ring, var(--motehalo-border))"
            : "1px dashed var(--motehalo-border)",
        }}
      >
        <div className="flex items-center justify-between gap-2">
          <span
            className="inline-flex items-center gap-1 text-[10px] font-semibold uppercase tracking-wide"
            style={{ color: recommended ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}
          >
            <Sparkles size={11} />
            {t("aiOverview:dashboard.recommendedSwitch")}
            {filterScoped && (
              <span
                className="rounded px-1 py-0.5 text-[9px] font-medium normal-case"
                style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-accent-text)" }}
              >
                {t("aiOverview:dashboard.scopedBadge")}
              </span>
            )}
          </span>
          {recommended && recommended.tier && (
            <MoteHaloBadge tone={planBadgeTone(recommended.tier)}>{recommended.tier}</MoteHaloBadge>
          )}
        </div>

        {recommended ? (
          <div className="flex items-center justify-between gap-2">
            <div className="min-w-0 flex-1">
              <div
                className="truncate text-xs font-semibold"
                style={{ color: "var(--motehalo-text-primary)" }}
              >
                {recommended.label}
              </div>
              <div
                className="mt-0.5 truncate font-mono text-[11px] tabular-nums"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                {recommended.reason}
              </div>
            </div>
            <MoteHaloButton
              size="sm"
              variant="primary"
              disabled={recommended.switching}
              data-testid={`overview-quick-switch-${pid}`}
              icon={
                recommended.switching ? (
                  <Loader2 size={12} className="animate-spin" />
                ) : (
                  <Play size={11} />
                )
              }
              onClick={recommended.onSwitch}
            >
              {t("aiOverview:dashboard.quickSwitch")}
            </MoteHaloButton>
          </div>
        ) : (
          <div
            className="flex items-center justify-between gap-2 text-[11px]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <span>
              {filterScoped
                ? t("aiOverview:dashboard.emptyFilterScoped")
                : totalCount <= 1
                  ? t("aiOverview:dashboard.emptyFewAccounts")
                  : t("aiOverview:dashboard.emptyAlreadyBest")}
            </span>
            {currentBody && (
              <button
                type="button"
                onClick={onOpenImport}
                className="shrink-0 font-medium cursor-pointer hover:underline"
                style={{ color: "var(--motehalo-accent-text)" }}
              >
                {t("aiOverview:dashboard.addInline")}
              </button>
            )}
          </div>
        )}
      </div>
      )}

      {/* 底栏：进入完整平台视图 */}
      <button
        type="button"
        data-testid={`overview-enter-${pid}`}
        onClick={onOpenAll}
        className="group/enter motehalo-focus-ring flex items-center justify-between rounded-[9px] px-2.5 py-1.5 text-xs font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] hover:text-[var(--motehalo-text-primary)]"
        style={{ color: "var(--motehalo-text-secondary)" }}
      >
        <span>{t("aiOverview:dashboard.viewAllFooter")}</span>
        <ArrowRight
          size={13}
          className="transition-transform duration-150 group-hover/enter:translate-x-0.5"
          style={{ color: "var(--motehalo-accent-text)" }}
        />
      </button>
    </section>
  );
};
