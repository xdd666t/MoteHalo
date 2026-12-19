import React, { useState } from "react";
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
      title={hasValue ? `健康及冷却账号的已知余量相加，满额 ${samples * 100}%。不同套餐的实际容量可能不同` : "暂无已知额度"}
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
  if (!total) return "点此选择账号";
  if (!samples) return "暂无已知额度";
  return `可用 ${available}% · ${samples < total ? total - samples + " 未计" : "满额 " + samples * 100 + "%"}`;
}

function statusLabelForCard(snap: CodexRevProxySnapshot | null): {
  readonly text: string;
  readonly tone: "success" | "warning" | "neutral";
} {
  if (!snap || !snap.engine || !snap.poolQuota) return { text: "读取中", tone: "neutral" };
  if (snap.lastError || (snap.activeMode && !snap.running)) return { text: "需要处理", tone: "warning" };
  if (snap.running && snap.activeMode) return { text: "反代运行中", tone: "success" };
  if (snap.running) return { text: "服务运行中", tone: "success" };
  if (snap.engine.downloading) {
    return {
      text: snap.engine.downloadPercent > 0 ? `安装中 ${snap.engine.downloadPercent}%` : "安装中...",
      tone: "warning",
    };
  }
  if (!snap.engine.installed) return { text: "需安装引擎", tone: "warning" };
  if (snap.poolQuota.healthyCount === 0) return { text: "待选白名单", tone: "neutral" };
  return { text: "待机就绪", tone: "neutral" };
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
    title={downloading ? stage || "正在下载并安装 CLIProxyAPI 引擎..." : "未安装 CLIProxyAPI 引擎，点击一键下载安装"}
    onClick={onInstall}
    onPointerDown={(e) => e.stopPropagation()}
    className="motehalo-focus-ring inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full px-2 py-0.5 text-[10.5px] font-semibold transition-all hover:brightness-95 active:scale-[0.98] disabled:cursor-wait disabled:opacity-80"
    style={
      downloading
        ? {
            backgroundColor: "var(--motehalo-accent-soft)",
            color: "var(--motehalo-accent)",
            border: "1px solid color-mix(in srgb, var(--motehalo-accent) 42%, transparent)",
          }
        : {
            backgroundColor: "var(--motehalo-warning-soft)",
            color: "var(--motehalo-warning)",
            border: "1px solid color-mix(in srgb, var(--motehalo-warning) 45%, transparent)",
          }
    }
  >
    {downloading ? <Loader2 size={10} className="animate-spin" /> : <Download size={10} />}
    <span className="whitespace-nowrap">
      {downloading ? (percent > 0 ? `安装中 ${percent}%` : "安装中...") : compact ? "安装引擎" : "一键安装引擎"}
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
    style={{ color: danger ? "var(--motehalo-danger)" : "var(--motehalo-text-primary)" }}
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
  const label = oldest > 0 ? `最早查额 ${formatShortDateTime(oldest)}` : "部分账号尚无查额记录";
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
      showMoteHaloToast(failures ? `号池中有 ${failures} 个账号查额失败` : "号池额度已刷新");
    } finally {
      setBusy(false);
    }
  };
  return (
    <MoteHaloIconButton
      size="sm"
      variant="ghost"
      title={ids.length > 0 ? `刷新号池额度（${label}）` : "刷新号池额度"}
      aria-label="刷新号池额度"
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
          title={isActive ? "反代已接管本机 Codex，点击直接打开 Codex" : "启动本地反代并切换 Codex 接入"}
          disabled={isBusy}
          onClick={onPrimary}
          className="motehalo-focus-ring motehalo-card-switch-main inline-flex h-7 cursor-pointer items-center gap-1.5 px-2.5 text-xs font-medium whitespace-nowrap disabled:opacity-50"
        >
          <span className="inline-flex shrink-0">
            {isBusy ? <Loader2 size={12} className="animate-spin" /> : isActive ? <Check size={12} /> : <Play size={11} />}
          </span>
          {isActive ? "已启动" : "启动"}
        </button>

        <MoteHaloPopover
          open={menuOpen}
          onOpenChange={setMenuOpen}
          side="bottom"
          align="start"
          sideOffset={6}
          role="menu"
          ariaLabel="反代启动与快捷操作"
          contentClassName="flex w-[184px] flex-col gap-0.5 rounded-[12px] p-1.5"
          contentStyle={{
            backgroundColor: "var(--motehalo-surface)",
            border: "1px solid var(--motehalo-border)",
            boxShadow: "var(--motehalo-shadow-float)",
          }}
          trigger={
            <button
              type="button"
              title="反代启动与快捷选项"
              aria-label="反代启动与快捷选项"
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
                label="打开 Codex 客户端"
                onClick={() => runMenu(() => void rev.openCodex())}
              />
              <ProxyMenuRow
                icon={<Copy size={13} />}
                label="复制反代端点 URL"
                onClick={() => runMenu(() => void rev.copyEndpoint())}
              />
              <ProxyMenuRow
                icon={<KeyRound size={13} />}
                label="复制本地 API Key"
                onClick={() => runMenu(() => void rev.copyApiKey())}
              />
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
              <ProxyMenuRow
                icon={<Square size={12} />}
                label="停止并恢复官方直连"
                danger
                onClick={() => runMenu(() => void rev.stopProxy(true))}
              />
            </>
          ) : (
            <>
              <ProxyMenuRow
                icon={<Play size={12} />}
                label="启动并打开 Codex"
                onClick={() => runMenu(() => dispatchRequestCodexRevProxyStart(true))}
              />
              <ProxyMenuRow
                icon={<Network size={13} />}
                label="仅切换配置不拉起窗口"
                onClick={() => runMenu(() => dispatchRequestCodexRevProxyStart(false))}
              />
              <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
              <ProxyMenuRow
                icon={<Layers size={13} />}
                label="配置白名单号池"
                onClick={() => runMenu(() => onOpenTab("pool"))}
              />
              <ProxyMenuRow
                icon={<ScrollText size={13} />}
                label="查看实时请求日志"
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
          title="复制本地反代端点"
          aria-label="复制本地反代端点"
          onClick={() => void rev.copyEndpoint()}
        >
          <Copy size={13} />
        </MoteHaloIconButton>
        <MoteHaloIconButton
          size="sm"
          variant="ghost"
          title="反代控制台"
          aria-label="反代控制台"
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
  const poolBadgeText = pq ? `${pq.healthyCount}/${pq.totalCount} 号` : "0 号";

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
        <td colSpan={99} className="px-3.5 py-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex min-w-0 items-center gap-2.5">
              <span className={`${proxyIconClass} h-7 w-7 rounded-[8px]`}>
                <Network size={14} />
              </span>
              <span className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                Codex 本地反代池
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
            <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
              {quotaRefresh}
              <MoteHaloButton size="sm" variant={running ? "secondary" : "primary"} onClick={handlePrimaryAction}>
                {running && activeMode ? "已启动" : "启动"}
              </MoteHaloButton>
              {running && (
                <MoteHaloIconButton
                  size="sm"
                  variant="ghost"
                  title="停止反代并恢复直连"
                  aria-label="停止反代"
                  onClick={handleStopAction}
                >
                  <Square size={12} />
                </MoteHaloIconButton>
              )}
              <MoteHaloIconButton
                size="sm"
                variant="ghost"
                title="隐藏反代卡片（可在右上角 ⋯ 菜单重新开启）"
                aria-label="隐藏反代卡片"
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
              Codex 反代池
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
              title="隐藏反代卡片（可在右上角 ⋯ 菜单重新开启）"
              aria-label="隐藏反代卡片"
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
          <span>{stats ? `${stats.todayRequests} 次` : "控制台"}</span>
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
              {running && activeMode ? "已启动" : "启动"}
            </button>
          </div>
          <div className="flex shrink-0 items-center gap-0.5">
            {quotaRefresh}
            <MoteHaloIconButton size="sm" variant="ghost" title="反代控制台" aria-label="反代控制台" onClick={() => openConsole()}>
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
                Codex 反代池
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
            <div className="mt-0.5 flex items-center gap-1.5 truncate font-mono text-[10.5px] text-ink-muted">
              <span className="truncate">
                {engineInstalling && snap?.engine.downloadStage
                  ? snap.engine.downloadStage
                  : `${snap?.listenAddr ?? "127.0.0.1:8317"} · ${poolBadgeText}${quotaAwareOn ? " · 配额感知" : ""}`}
              </span>
              {running && activeCount > 0 && (
                <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-[var(--motehalo-accent-soft)] px-1.5 py-0.5 text-[9.5px] font-semibold text-accent-ink">
                  <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-[var(--motehalo-accent)]" />
                  {activeCount} 活跃
                </span>
              )}
            </div>
          </div>
        </div>

        <button
          type="button"
          data-testid="codex-revproxy-hide-btn"
          title="隐藏反代卡片（可在右上角 ⋯ 菜单重新开启）"
          aria-label="隐藏 Codex 反代卡片"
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
        aria-label="查看号池余量"
        onClick={(event) => {
          event.stopPropagation();
          openConsole("pool");
        }}
      >
        <ProxyWindowTile
          label="号池 5h"
          hasValue={Boolean(pq?.hasHourly)}
          pct={pq?.hourlyTotalPct ?? 0}
          samples={pq?.hourlySamples ?? 0}
          hint={quotaHint(pq?.hourlySamples, pq?.hourlyAvailable, pq?.totalCount)}
        />
        <ProxyWindowTile
          label="号池 7d"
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
            今日 <b className="font-mono text-ink">{stats?.todayRequests ?? "—"}</b> 次
          </span>
          <span className="text-ink-subtle">·</span>
          <span>
            <b className="font-mono text-ink">{stats ? formatCompactTokens(stats.todayTokens) : "—"}</b> Token
          </span>
          <span className="text-ink-subtle">·</span>
          <b className="font-mono text-accent-ink" title="今日估算费用">
            {stats ? formatUsd(stats.todayCostUsd) : "—"}
          </b>
        </span>
        <span className="shrink-0 text-[10.5px] font-medium text-accent-ink">详情 →</span>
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
