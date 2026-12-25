import "../locales/zh-CN";
import React, { useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  Activity,
  Check,
  ChevronDown,
  Copy,
  Download,
  ExternalLink,
  KeyRound,
  Layers,
  Loader2,
  Network,
  Play,
  RefreshCw,
  ScrollText,
  SlidersHorizontal,
  Square,
  X,
} from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton, MoteHaloPopover, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import { formatShortDateTime, useAIStore, quotaTone, type PlatformLeadingCardContext } from "@motehalo/ai-sdk";
import { CodexOAuthBindingRow } from "../components/CodexOAuthBindingPicker";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";
import {
  dispatchOpenCodexRevProxyConsole,
  dispatchOpenCodexRevProxyOAuthBind,
  dispatchRequestCodexRevProxyStart,
} from "./revproxyEvents";
import { formatCompactTokens, formatUsd, type CodexRevProxyModalTab, type CodexRevProxySnapshot } from "./types";
import { useCodexRevProxy, type CodexRevProxyController } from "./useCodexRevProxy";

const idleCardStyle: React.CSSProperties = {
  border: "1px solid var(--motehalo-border)",
  background: "radial-gradient(ellipse 90% 65% at 0% 0%, var(--motehalo-accent-soft), transparent), var(--motehalo-surface)",
};

const ProxyWindowTile: React.FC<{
  readonly label: string;
  readonly hasValue: boolean;
  readonly pct: number;
  readonly hint: string;
  readonly samples: number;
}> = ({ label, hasValue, pct, hint, samples }) => {
  const clamped = hasValue ? pct / Math.max(1, samples) : 0;
  const tone = hasValue ? quotaTone(clamped) : "neutral";
  return (
    <div
      className="flex min-w-0 flex-col gap-1.5 rounded-[10px] px-3 py-2"
      title={hasValue ? t("codex:revproxy.card.tileTooltip", { max: samples * 100 }) : t("codex:revproxy.card.noKnownQuota")}
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid color-mix(in srgb, var(--motehalo-border) 55%, transparent)",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {label}
        </span>
        <span
          className="font-mono text-[13px] font-bold leading-none tabular-nums"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {hasValue ? `${pct}%` : "--"}
        </span>
      </div>
      <MoteHaloProgressBar percent={clamped} tone={tone === "neutral" ? "accent" : tone} height={4} />
      <div className="truncate font-mono text-[10px] leading-[14px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {hint}
      </div>
    </div>
  );
};

function quotaHint(samples = 0, available = 0, total = 0) {
  if (!total) return t("codex:revproxy.card.hintSelect");
  if (!samples) return t("codex:revproxy.card.noKnownQuota");
  const rest = samples < total ? t("codex:revproxy.card.hintUnaccounted", { count: total - samples }) : t("codex:revproxy.card.hintMax", { max: samples * 100 });
  return t("codex:revproxy.card.hintAvail", { avail: available, rest });
}

function statusLabelForCard(snap: CodexRevProxySnapshot | null): { readonly text: string; readonly tone: "success" | "warning" | "neutral" } {
  if (!snap || !snap.engine || !snap.poolQuota) return { text: t("codex:revproxy.card.stLoading"), tone: "neutral" };
  if (snap.lastError || (snap.activeMode && !snap.running)) return { text: t("codex:revproxy.card.stActionNeeded"), tone: "warning" };
  if (snap.running && snap.activeMode) return { text: t("codex:revproxy.card.stProxyRunning"), tone: "success" };
  if (snap.running) return { text: t("codex:revproxy.card.stServiceRunning"), tone: "success" };
  if (snap.engine.downloading) return { text: snap.engine.downloadPercent > 0 ? t("codex:revproxy.card.stInstallingPct", { pct: snap.engine.downloadPercent }) : t("codex:revproxy.card.stInstalling"), tone: "warning" };
  if (!snap.engine.installed) return { text: t("codex:revproxy.card.stNeedEngine"), tone: "warning" };
  if (snap.poolQuota.healthyCount === 0) return { text: t("codex:revproxy.card.stNeedWhitelist"), tone: "neutral" };
  return { text: t("codex:revproxy.card.stReady"), tone: "neutral" };
}

const EngineQuickInstallPill: React.FC<{
  readonly downloading: boolean;
  readonly percent: number;
  readonly stage?: string;
  readonly compact?: boolean;
  readonly onInstall: (e: React.MouseEvent) => void;
}> = ({ downloading, percent, stage, compact = false, onInstall }) => (
  <button
    type="button"
    data-testid="codex-revproxy-quick-install"
    disabled={downloading}
    title={downloading ? stage || t("codex:revproxy.card.installTitleBusy") : t("codex:revproxy.card.installTitleIdle")}
    onClick={onInstall}
    onPointerDown={(e) => e.stopPropagation()}
    className="motehalo-focus-ring inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full px-2 py-0.5 text-[10.5px] font-semibold transition-all hover:brightness-95 active:scale-[0.98] disabled:cursor-wait disabled:opacity-80"
    style={
      downloading
        ? {
            backgroundColor: "var(--motehalo-accent-soft)",
            color: "var(--motehalo-accent-text)",
            border: "1px solid color-mix(in srgb, var(--motehalo-accent) 42%, transparent)",
          }
        : {
            backgroundColor: "var(--motehalo-warning-soft)",
            color: "var(--motehalo-warning-text)",
            border: "1px solid color-mix(in srgb, var(--motehalo-warning) 45%, transparent)",
          }
    }
  >
    {downloading ? <Loader2 size={10} className="animate-spin" /> : <Download size={10} />}
    <span className="whitespace-nowrap">
      {downloading ? (percent > 0 ? t("codex:revproxy.card.stInstallingPct", { pct: percent }) : t("codex:revproxy.card.stInstalling")) : compact ? t("codex:revproxy.card.installCompact") : t("codex:revproxy.card.installFull")}
    </span>
  </button>
);

const ProxyMenuRow: React.FC<{
  readonly icon: React.ReactNode;
  readonly label: string;
  readonly danger?: boolean;
  readonly onClick: () => void;
}> = ({ icon, label, danger = false, onClick }) => (
  <button
    type="button"
    role="menuitem"
    onClick={onClick}
    className={`flex w-full cursor-pointer items-center gap-2 rounded-[8px] px-2.5 py-1.5 text-left text-xs font-medium transition-colors ${
      danger ? "hover:bg-[var(--motehalo-danger-soft)]" : "hover:bg-[var(--motehalo-surface-subtle)]"
    }`}
    style={{ color: danger ? "var(--motehalo-danger-text)" : "var(--motehalo-text-primary)" }}
  >
    <span className="shrink-0">{icon}</span>
    <span className="truncate">{label}</span>
  </button>
);

const PoolQuotaRefresh: React.FC<{
  ids: readonly string[];
  accounts: PlatformLeadingCardContext<CodexPayload, CodexQuota, CodexSettings>["snapshot"]["accounts"];
  refresh: CodexRevProxyController["refresh"];
}> = ({ ids, accounts, refresh }) => {
  const refreshAccount = useAIStore((s) => s.refreshAccount);
  const [busy, setBusy] = useState(false);
  const times = new Map(accounts.map((a) => [a.id, a.quota?.updatedAt ?? 0]));
  const oldest = ids.reduce((at, id) => Math.min(at, times.get(id) ?? 0), Infinity);
  const label = oldest > 0 ? t("codex:revproxy.card.oldestQuota", { time: formatShortDateTime(oldest) }) : t("codex:revproxy.card.missingQuotaLog");
  const refreshPool = async () => {
    setBusy(true);
    let failures = 0;
    try {
      for (const id of new Set(ids)) {
        try {
          await refreshAccount("codex", id, true);
        } catch {
          failures++;
        }
      }
      await refresh();
      showMoteHaloToast(failures ? t("codex:revproxy.card.poolQuotaFailed", { count: failures }) : t("codex:revproxy.card.poolQuotaRefreshed"));
    } finally {
      setBusy(false);
    }
  };
  return (
    <MoteHaloIconButton
      size="sm"
      variant="ghost"
      title={ids.length > 0 ? t("codex:revproxy.card.refreshPoolWithLabel", { label }) : t("codex:revproxy.card.refreshPoolTitle")}
      aria-label={t("codex:revproxy.card.refreshPoolTitle")}
      disabled={busy || ids.length === 0}
      onClick={(e) => {
        e.stopPropagation();
        void refreshPool();
      }}
    >
      <RefreshCw size={13} className={busy ? "animate-spin" : undefined} />
    </MoteHaloIconButton>
  );
};
const ProxyCardFooter: React.FC<{
  readonly running: boolean;
  readonly activeMode: boolean;
  readonly rev: CodexRevProxyController;
  readonly quotaRefresh?: React.ReactNode;
  readonly onPrimary: (e: React.MouseEvent) => void;
  readonly onOpenTab: (tab?: CodexRevProxyModalTab) => void;
}> = ({ running, activeMode, rev, quotaRefresh, onPrimary, onOpenTab }) => {
  // @ephemeral-state: 卡片左下角快捷启动下拉菜单开关
  const [menuOpen, setMenuOpen] = useState(false);
  const isBusy = rev.busyAction === "start" || rev.busyAction === "open" || rev.busyAction === "stop";
  const isActive = running && activeMode;

  const runMenu = (fn: () => void) => {
    setMenuOpen(false);
    fn();
  };

  return (
    <div
      className="flex items-center justify-between gap-2 pt-2.5"
      style={{ borderTop: "1px solid color-mix(in srgb, var(--motehalo-border) 68%, transparent)" }}
      onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
    >
      <div
        className={`motehalo-card-switch-group ${isActive ? "motehalo-card-switch-group-active" : ""}`}
        data-testid="codex-revproxy-switch-group"
      >
        <button
          type="button"
          data-testid="codex-revproxy-card-primary"
          title={isActive ? t("codex:revproxy.card.primaryActiveTitle") : t("codex:revproxy.card.primaryIdleTitle")}
          disabled={isBusy}
          onClick={onPrimary}
          className="motehalo-focus-ring motehalo-card-switch-main inline-flex h-7 cursor-pointer items-center gap-1.5 px-2.5 text-xs font-medium whitespace-nowrap disabled:opacity-50"
        >
          <span className="inline-flex shrink-0">
            {isBusy ? <Loader2 size={12} className="animate-spin" /> : isActive ? <Check size={12} /> : <Play size={11} />}
          </span>
          {isActive ? t("codex:revproxy.card.started") : t("codex:revproxy.card.start")}
        </button>

        <MoteHaloPopover
          open={menuOpen}
          onOpenChange={setMenuOpen}
          side="bottom"
          align="start"
          sideOffset={6}
          role="menu"
          ariaLabel={t("codex:revproxy.card.menuAria")}
          contentClassName="flex w-[184px] flex-col gap-0.5 rounded-[12px] p-1.5"
          contentStyle={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border)",
            boxShadow: "var(--motehalo-shadow-float)",
          }}
          trigger={
            <button
              type="button"
              title={t("codex:revproxy.card.menuTitle")}
              aria-label={t("codex:revproxy.card.menuTitle")}
              data-testid="codex-revproxy-card-dropdown"
              className="motehalo-focus-ring motehalo-card-switch-trigger inline-flex h-7 w-6 cursor-pointer items-center justify-center"
            >
              <ChevronDown size={12} />
            </button>
          }
        >
          {isActive ? (
            <>
              <ProxyMenuRow
                icon={<ExternalLink size={13} />}
                label={t("codex:revproxy.card.openCodex")}
                onClick={() => runMenu(() => void rev.openCodex())}
              />
              <ProxyMenuRow
                icon={<Copy size={13} />}
                label={t("codex:revproxy.card.copyEndpointUrl")}
                onClick={() => runMenu(() => void rev.copyEndpoint())}
              />
              <ProxyMenuRow
                icon={<KeyRound size={13} />}
                label={t("codex:revproxy.card.copyLocalKey")}
                onClick={() => runMenu(() => void rev.copyApiKey())}
              />
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
              <ProxyMenuRow
                icon={<Square size={12} />}
                label={t("codex:revproxy.card.stopAndRestore")}
                danger
                onClick={() => runMenu(() => void rev.stopProxy(true))}
              />
            </>
          ) : (
            <>
              <ProxyMenuRow
                icon={<Play size={12} />}
                label={t("codex:revproxy.card.startAndOpen")}
                onClick={() => runMenu(() => dispatchRequestCodexRevProxyStart(true))}
              />
              <ProxyMenuRow
                icon={<Network size={13} />}
                label={t("codex:revproxy.card.switchOnly")}
                onClick={() => runMenu(() => dispatchRequestCodexRevProxyStart(false))}
              />
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
              <ProxyMenuRow
                icon={<Layers size={13} />}
                label={t("codex:revproxy.card.configPool")}
                onClick={() => runMenu(() => onOpenTab("pool"))}
              />
              <ProxyMenuRow
                icon={<ScrollText size={13} />}
                label={t("codex:revproxy.card.viewLogs")}
                onClick={() => runMenu(() => onOpenTab("logs"))}
              />
            </>
          )}
        </MoteHaloPopover>
      </div>

      <div className="flex shrink-0 items-center gap-0.5 opacity-80 transition-opacity duration-150 group-hover:opacity-100">
        {quotaRefresh}
        <MoteHaloIconButton
          size="sm"
          variant="ghost"
          title={t("codex:revproxy.card.copyEndpoint")}
          aria-label={t("codex:revproxy.card.copyEndpoint")}
          onClick={() => void rev.copyEndpoint()}
        >
          <Copy size={13} />
        </MoteHaloIconButton>
        <MoteHaloIconButton
          size="sm"
          variant="ghost"
          title={t("codex:revproxy.card.console")}
          aria-label={t("codex:revproxy.card.console")}
          data-testid="codex-revproxy-card-console"
          onClick={() => onOpenTab()}
        >
          <SlidersHorizontal size={13} />
        </MoteHaloIconButton>
      </div>
    </div>
  );
};

export const CodexRevProxyCard: React.FC<{
  readonly ctx: PlatformLeadingCardContext<CodexPayload, CodexQuota, CodexSettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const rev = useCodexRevProxy();
  if (rev.cardHidden) {
    return null;
  }

  const snap = rev.snapshot;
  const running = Boolean(snap?.running);
  const activeMode = Boolean(snap?.activeMode);
  const cardClass = activeMode ? "motehalo-account-card motehalo-account-card-active" : "motehalo-card-interactive";
  const proxyIconClass = `relative flex shrink-0 items-center justify-center ${
    activeMode ? "bg-[var(--motehalo-accent)] text-[var(--motehalo-on-accent)]" : "bg-[var(--motehalo-accent-soft)] text-accent-ink"
  }`;
  const engineMissing = Boolean(snap && !snap.engine.installed);
  const engineInstalling = Boolean(snap?.engine.downloading) || rev.busyAction === "downloadEngine";
  const status = statusLabelForCard(snap);
  const pq = snap?.poolQuota;
  const stats = snap?.stats;
  const quotaRefresh = <PoolQuotaRefresh ids={snap?.config.whitelistAccountIds ?? []} accounts={ctx.snapshot.accounts} refresh={rev.refresh} />;
  const poolBadgeText = pq ? t("codex:revproxy.card.poolBadge", { healthy: pq.healthyCount, total: pq.totalCount }) : t("codex:revproxy.card.poolBadgeZero");

  const handleQuickInstall = (e: React.MouseEvent) => {
    e.stopPropagation();
    void rev.downloadEngine();
  };

  const handlePrimaryAction = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (running && activeMode) {
      void rev.openCodex();
      return;
    }
    dispatchRequestCodexRevProxyStart(true);
  };

  const handleStopAction = (e: React.MouseEvent) => {
    e.stopPropagation();
    void rev.stopProxy(true);
  };

  const handleHideCard = (e: React.MouseEvent) => {
    e.stopPropagation();
    rev.hideCard();
  };

  const handleOpenOAuthBind = (e: React.MouseEvent) => {
    e.stopPropagation();
    dispatchOpenCodexRevProxyOAuthBind();
  };

  const boundOAuth = snap?.boundOAuth;
  const boundStatus: "healthy" | "warning" | "missing" | "unbound" = !boundOAuth
    ? "unbound"
    : boundOAuth.status === "missing"
      ? "missing"
      : boundOAuth.status === "warning" || boundOAuth.status === "expiring"
        ? "warning"
        : "healthy";
  const activeCount = snap?.active?.length ?? 0;
  const quotaAwareOn = Boolean(snap?.config?.options?.quotaAware);

  const openConsole = (tab?: CodexRevProxyModalTab) => dispatchOpenCodexRevProxyConsole(tab);

  if (ctx.variant === "list") {
    return (
      <tr
        data-testid="codex-revproxy-leading-list-row"
        onClick={() => openConsole()}
        className="cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{
          backgroundColor: activeMode
            ? "color-mix(in srgb, var(--motehalo-accent) 7%, var(--motehalo-surface))"
            : "var(--motehalo-surface)",
          borderBottom: "1px solid var(--motehalo-border)",
        }}
      >
        <td colSpan={99} className="px-3 py-2">
          <div className="flex flex-wrap items-center justify-between gap-2 xl:flex-nowrap">
            <div className="flex min-w-0 flex-wrap items-center gap-1.5 xl:flex-nowrap xl:gap-2">
              <span className={`${proxyIconClass} h-7 w-7 rounded-[8px]`}>
                <Network size={14} />
              </span>
              <span className="shrink-0 whitespace-nowrap text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("codex:revproxy.card.listTitle")}
              </span>
              {engineMissing ? (
                <EngineQuickInstallPill
                  downloading={engineInstalling}
                  percent={snap?.engine.downloadPercent ?? 0}
                  stage={snap?.engine.downloadStage}
                  onInstall={handleQuickInstall}
                />
              ) : (
                <MoteHaloBadge tone={status.tone} dot>
                  {status.text}
                </MoteHaloBadge>
              )}
              <MoteHaloBadge tone="neutral">{poolBadgeText}</MoteHaloBadge>
              <CodexOAuthBindingRow
                compact
                boundEmail={boundOAuth?.email}
                status={boundStatus}
                statusDetail={boundOAuth?.statusDetail}
                privacyMode={ctx.privacyMode}
                busy={rev.busyAction === "bindOAuth"}
                onBindClick={handleOpenOAuthBind}
              />
              <span className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                5h {pq?.hasHourly ? `${pq.hourlyTotalPct}%` : "--"} · 7d {pq?.hasWeekly ? `${pq.weeklyTotalPct}%` : "--"}
              </span>
            </div>
            <div className="ml-auto flex shrink-0 items-center gap-1" data-testid="codex-revproxy-list-actions" onClick={(e) => e.stopPropagation()}>
              {quotaRefresh}
              <MoteHaloButton size="sm" variant={running ? "secondary" : "primary"} onClick={handlePrimaryAction}>
                {running && activeMode ? t("codex:revproxy.card.started") : t("codex:revproxy.card.start")}
              </MoteHaloButton>
              {running && (
                <MoteHaloIconButton
                  size="sm"
                  variant="ghost"
                  title={t("codex:revproxy.card.stopAndDirectTitle")}
                  aria-label={t("codex:revproxy.card.stopAria")}
                  onClick={handleStopAction}
                >
                  <Square size={12} />
                </MoteHaloIconButton>
              )}
              <MoteHaloIconButton
                size="sm"
                variant="ghost"
                title={t("codex:revproxy.card.hideTitle")}
                aria-label={t("codex:revproxy.card.hideAria")}
                data-testid="codex-revproxy-hide-btn"
                onClick={handleHideCard}
              >
                <X size={13} />
              </MoteHaloIconButton>
            </div>
          </div>
        </td>
      </tr>
    );
  }

  if (ctx.variant === "compact") {
    return (
      <div
        role="button"
        tabIndex={0}
        data-testid="codex-revproxy-leading-compact"
        aria-current={activeMode || undefined}
        onClick={() => openConsole()}
        onKeyDown={(e) => {
          if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
            e.preventDefault();
            openConsole();
          }
        }}
        className={`${cardClass} relative flex cursor-pointer flex-col justify-between gap-2 rounded-[13px] p-3`}
        style={activeMode ? undefined : idleCardStyle}
      >
        <div className="flex items-center justify-between gap-1.5">
          <div className="flex min-w-0 items-center gap-1.5">
            <span className={`${proxyIconClass} h-5 w-5 rounded-[6px]`}>
              <Network size={11} />
            </span>
            <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {t("codex:revproxy.card.compactTitle")}
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {engineMissing ? (
              <EngineQuickInstallPill
                downloading={engineInstalling}
                percent={snap?.engine.downloadPercent ?? 0}
                stage={snap?.engine.downloadStage}
                compact
                onInstall={handleQuickInstall}
              />
            ) : (
              <MoteHaloBadge tone={status.tone} dot>
                {poolBadgeText}
              </MoteHaloBadge>
            )}
            <button
              type="button"
              data-testid="codex-revproxy-hide-btn"
              title={t("codex:revproxy.card.hideTitle")}
              aria-label={t("codex:revproxy.card.hideAria")}
              onClick={handleHideCard}
              className="inline-flex h-5 w-5 cursor-pointer items-center justify-center rounded-[6px] opacity-65 transition-opacity hover:bg-[var(--motehalo-surface-subtle)] hover:opacity-100"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <X size={12} />
            </button>
          </div>
        </div>
        <div
          className="flex items-center justify-between font-mono text-[11px] tabular-nums"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <span>5h {pq?.hasHourly ? `${pq.hourlyTotalPct}%` : "--"}</span>
          <span>7d {pq?.hasWeekly ? `${pq.weeklyTotalPct}%` : "--"}</span>
          <span>{stats ? t("codex:revproxy.card.todayReqShort", { count: stats.todayRequests }) : t("codex:revproxy.card.console")}</span>
        </div>
        <div
          className="flex items-center justify-between gap-1 pt-1"
          style={{ borderTop: "1px solid color-mix(in srgb, var(--motehalo-border) 60%, transparent)" }}
          onClick={(e) => e.stopPropagation()}
        >
          <div className={`motehalo-card-switch-group ${running && activeMode ? "motehalo-card-switch-group-active" : ""}`}>
            <button
              type="button"
              onClick={handlePrimaryAction}
              className="motehalo-focus-ring motehalo-card-switch-main inline-flex h-6 cursor-pointer items-center gap-1 px-2 text-[11px] font-medium"
            >
              {running && activeMode ? <Check size={11} /> : <Play size={10} />}
              {running && activeMode ? t("codex:revproxy.card.started") : t("codex:revproxy.card.start")}
            </button>
          </div>
          <div className="flex shrink-0 items-center gap-0.5">
            {quotaRefresh}
            <MoteHaloIconButton size="sm" variant="ghost" title={t("codex:revproxy.card.console")} aria-label={t("codex:revproxy.card.console")} onClick={() => openConsole()}>
              <SlidersHorizontal size={12} />
            </MoteHaloIconButton>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      role="button"
      tabIndex={0}
      data-testid="codex-revproxy-leading-card"
      aria-current={activeMode || undefined}
      onClick={() => openConsole()}
      onKeyDown={(e) => {
        if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
          e.preventDefault();
          openConsole();
        }
      }}
      className={`${cardClass} group relative flex cursor-pointer flex-col justify-between gap-2.5 overflow-hidden rounded-[14px] p-3.5`}
      style={activeMode ? undefined : idleCardStyle}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className={`${proxyIconClass} h-8 w-8 rounded-[10px] border border-[var(--motehalo-accent-ring)]`}>
            <Network size={16} />
            {activeMode && (
              <span className="absolute -bottom-1 -right-1 grid h-4 w-4 place-items-center rounded-full border-2 border-[var(--motehalo-surface)] bg-[var(--motehalo-accent)] text-[var(--motehalo-on-accent)]">
                <Check size={10} strokeWidth={3} />
              </span>
            )}
          </span>
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("codex:revproxy.card.compactTitle")}
              </span>
              {engineMissing ? (
                <EngineQuickInstallPill
                  downloading={engineInstalling}
                  percent={snap?.engine.downloadPercent ?? 0}
                  stage={snap?.engine.downloadStage}
                  onInstall={handleQuickInstall}
                />
              ) : (
                <MoteHaloBadge tone={status.tone} dot>
                  {status.text}
                </MoteHaloBadge>
              )}
            </div>
            <div
              data-testid="codex-revproxy-card-subtitle"
              className="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-1 font-mono text-[10.5px] text-ink-muted"
            >
              {engineInstalling && snap?.engine.downloadStage ? (
                <span className="truncate">{snap.engine.downloadStage}</span>
              ) : (
                <>
                  <span className="whitespace-nowrap">{snap?.listenAddr ?? "127.0.0.1:8317"}</span>
                  <span className="inline-flex whitespace-nowrap rounded bg-[var(--motehalo-surface-subtle)] px-1.5 py-px font-sans text-[10px]">
                    {poolBadgeText}
                  </span>
                  {quotaAwareOn && (
                    <span className="inline-flex whitespace-nowrap rounded bg-[var(--motehalo-surface-subtle)] px-1.5 py-px font-sans text-[10px]">
                      {t("codex:revproxy.card.quotaAware")}
                    </span>
                  )}
                </>
              )}
              {running && activeCount > 0 && (
                <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full bg-[var(--motehalo-accent-soft)] px-1.5 py-0.5 font-sans text-[9.5px] font-semibold text-accent-ink">
                  <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-[var(--motehalo-accent)]" />
                  {t("codex:revproxy.card.activeCount", { count: activeCount })}
                </span>
              )}
            </div>
          </div>
        </div>

        <button
          type="button"
          data-testid="codex-revproxy-hide-btn"
          title={t("codex:revproxy.card.hideTitle")}
          aria-label={t("codex:revproxy.card.hideCodexAria")}
          onClick={handleHideCard}
          className="motehalo-focus-ring inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-[7px] opacity-55 transition-all hover:bg-[var(--motehalo-surface-subtle)] hover:opacity-100"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <X size={13} />
        </button>
      </div>

      <CodexOAuthBindingRow
        boundEmail={boundOAuth?.email}
        status={boundStatus}
        statusDetail={boundOAuth?.statusDetail}
        privacyMode={ctx.privacyMode}
        busy={rev.busyAction === "bindOAuth"}
        testId="codex-revproxy-oauth-row"
        buttonTestId="codex-revproxy-oauth-bind-btn"
        onBindClick={handleOpenOAuthBind}
      />

      <button
        type="button"
        className="grid w-full cursor-pointer grid-cols-2 gap-2 text-left"
        aria-label={t("codex:revproxy.card.viewPoolAria")}
        onClick={(event) => {
          event.stopPropagation();
          openConsole("pool");
        }}
      >
        <ProxyWindowTile
          label={t("codex:revproxy.card.pool5h")}
          hasValue={Boolean(pq?.hasHourly)}
          pct={pq?.hourlyTotalPct ?? 0}
          samples={pq?.hourlySamples ?? 0}
          hint={quotaHint(pq?.hourlySamples, pq?.hourlyAvailable, pq?.totalCount)}
        />
        <ProxyWindowTile
          label={t("codex:revproxy.card.pool7d")}
          hasValue={Boolean(pq?.hasWeekly)}
          pct={pq?.weeklyTotalPct ?? 0}
          samples={pq?.weeklySamples ?? 0}
          hint={quotaHint(pq?.weeklySamples, pq?.weeklyAvailable, pq?.totalCount)}
        />
      </button>

      <div
        className="flex items-center justify-between gap-2 rounded-[9px] px-2.5 py-1.5 text-[11px]"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid color-mix(in srgb, var(--motehalo-border) 55%, transparent)",
        }}
      >
        <span className="inline-flex min-w-0 items-center gap-1.5 whitespace-nowrap tabular-nums text-ink-muted">
          <Activity size={12} className="shrink-0 text-accent-ink" />
          <span>
            {t("codex:revproxy.card.todayLabel")} <b className="font-mono text-ink">{stats?.todayRequests ?? "—"}</b> {t("codex:revproxy.card.timesUnit")}
          </span>
          <span className="text-ink-subtle">·</span>
          <span>
            <b className="font-mono text-ink">{stats ? formatCompactTokens(stats.todayTokens) : "—"}</b> Token
          </span>
          <span className="text-ink-subtle">·</span>
          <b className="font-mono text-accent-ink" title={t("codex:revproxy.card.estCostTitle")}>
            {stats ? formatUsd(stats.todayCostUsd) : "—"}
          </b>
        </span>
        <span className="shrink-0 text-[10.5px] font-medium text-accent-ink">{t("codex:revproxy.card.detailArrow")}</span>
      </div>

      <ProxyCardFooter
        running={running}
        activeMode={activeMode}
        rev={rev}
        quotaRefresh={quotaRefresh}
        onPrimary={handlePrimaryAction}
        onOpenTab={openConsole}
      />
    </div>
  );
};
