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
import {
  MoteBadge,
  MoteButton,
  MoteIconButton,
  MotePopover,
  MoteProgressBar,
} from "@mote/core-design-system";
import { quotaTone, type PlatformLeadingCardContext } from "@mote/ai-sdk";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";
import {
  dispatchOpenCodexRevProxyConsole,
  dispatchRequestCodexRevProxyStart,
} from "./revproxyEvents";
import {
  formatCompactTokens,
  formatUsd,
  type CodexRevProxyModalTab,
  type CodexRevProxySnapshot,
} from "./types";
import { useCodexRevProxy, type CodexRevProxyController } from "./useCodexRevProxy";

const ProxyWindowTile: React.FC<{
  readonly label: string;
  readonly hasValue: boolean;
  readonly pct: number;
  readonly hint: string;
}> = ({ label, hasValue, pct, hint }) => {
  const clamped = hasValue ? pct : 0;
  const tone = hasValue ? quotaTone(clamped) : "neutral";
  return (
    <div
      className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2"
      style={{
        backgroundColor: "var(--mote-surface-subtle)",
        border: "1px solid color-mix(in srgb, var(--mote-border) 55%, transparent)",
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[11px] font-medium" style={{ color: "var(--mote-text-secondary)" }}>
          {label}
        </span>
        <span
          className="font-mono text-[13px] font-bold leading-none tabular-nums"
          style={{ color: "var(--mote-text-primary)" }}
        >
          {hasValue ? `${clamped}%` : "--"}
        </span>
      </div>
      <MoteProgressBar percent={clamped} tone={tone === "neutral" ? "accent" : tone} height={4} />
      <div className="truncate font-mono text-[10px] leading-[14px]" style={{ color: "var(--mote-text-tertiary)" }}>
        {hint}
      </div>
    </div>
  );
};

function statusLabelForCard(snap: CodexRevProxySnapshot | null): {
  readonly text: string;
  readonly tone: "success" | "warning" | "neutral";
} {
  if (!snap || !snap.engine || !snap.poolQuota) return { text: "读取中", tone: "neutral" };
  if (snap.running && snap.activeMode) return { text: "反代运行中", tone: "success" };
  if (snap.running) return { text: "后台待命", tone: "success" };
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
    title={
      downloading
        ? stage || "正在下载并安装 CLIProxyAPI 引擎..."
        : "未安装 CLIProxyAPI 引擎，点击一键下载安装"
    }
    onClick={onInstall}
    onPointerDown={(e) => e.stopPropagation()}
    className="mote-focus-ring inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full px-2 py-0.5 text-[10.5px] font-semibold transition-all hover:brightness-95 active:scale-[0.98] disabled:cursor-wait disabled:opacity-80"
    style={
      downloading
        ? {
            backgroundColor: "var(--mote-accent-soft)",
            color: "var(--mote-accent)",
            border: "1px solid color-mix(in srgb, var(--mote-accent) 42%, transparent)",
          }
        : {
            backgroundColor: "var(--mote-warning-soft)",
            color: "var(--mote-warning)",
            border: "1px solid color-mix(in srgb, var(--mote-warning) 45%, transparent)",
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
      danger ? "hover:bg-[var(--mote-danger-soft)]" : "hover:bg-[var(--mote-surface-subtle)]"
    }`}
    style={{ color: danger ? "var(--mote-danger)" : "var(--mote-text-primary)" }}
  >
    <span className="shrink-0">{icon}</span>
    <span className="truncate">{label}</span>
  </button>
);

const ProxyCardFooter: React.FC<{
  readonly running: boolean;
  readonly activeMode: boolean;
  readonly rev: CodexRevProxyController;
  readonly onPrimary: (e: React.MouseEvent) => void;
  readonly onStop: (e: React.MouseEvent) => void;
  readonly onOpenTab: (tab?: CodexRevProxyModalTab) => void;
}> = ({ running, activeMode, rev, onPrimary, onStop, onOpenTab }) => {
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
      style={{ borderTop: "1px solid color-mix(in srgb, var(--mote-border) 68%, transparent)" }}
      onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
    >
      <div
        className={`mote-card-switch-group ${isActive ? "mote-card-switch-group-active" : ""}`}
        data-testid="codex-revproxy-switch-group"
      >
        <button
          type="button"
          data-testid="codex-revproxy-card-primary"
          title={isActive ? "反代已接管本机 Codex，点击直接打开 Codex" : "启动本地反代并切换 Codex 接入"}
          disabled={isBusy}
          onClick={onPrimary}
          className="mote-focus-ring mote-card-switch-main inline-flex h-7 cursor-pointer items-center gap-1.5 px-2.5 text-xs font-medium whitespace-nowrap disabled:opacity-50"
        >
          <span className="inline-flex shrink-0">
            {isBusy ? (
              <Loader2 size={12} className="animate-spin" />
            ) : isActive ? (
              <Check size={12} />
            ) : (
              <Play size={11} />
            )}
          </span>
          {isActive ? "已启动" : "启动"}
        </button>

        <MotePopover
          open={menuOpen}
          onOpenChange={setMenuOpen}
          side="bottom"
          align="start"
          sideOffset={6}
          role="menu"
          ariaLabel="反代启动与快捷操作"
          contentClassName="flex w-[184px] flex-col gap-0.5 rounded-[12px] p-1.5"
          contentStyle={{
            backgroundColor: "var(--mote-surface)",
            border: "1px solid var(--mote-border)",
            boxShadow: "var(--mote-shadow-float)",
          }}
          trigger={
            <button
              type="button"
              title="反代启动与快捷选项"
              aria-label="反代启动与快捷选项"
              data-testid="codex-revproxy-card-dropdown"
              className="mote-focus-ring mote-card-switch-trigger inline-flex h-7 w-6 cursor-pointer items-center justify-center"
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
              <div className="my-0.5" style={{ borderTop: "1px solid var(--mote-border)" }} />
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
              <div className="my-0.5" style={{ borderTop: "1px solid var(--mote-border)" }} />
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
        </MotePopover>
      </div>

      <div className="flex shrink-0 items-center gap-0.5 opacity-80 transition-opacity duration-150 group-hover:opacity-100">
        <MoteIconButton
          size="sm"
          variant="ghost"
          title="复制本地反代端点"
          aria-label="复制本地反代端点"
          onClick={() => void rev.copyEndpoint()}
        >
          <Copy size={13} />
        </MoteIconButton>
        <MoteIconButton
          size="sm"
          variant="ghost"
          title="管理白名单号池"
          aria-label="管理白名单号池"
          onClick={() => onOpenTab("pool")}
        >
          <Layers size={13} />
        </MoteIconButton>
        {running ? (
          <MoteIconButton
            size="sm"
            variant="ghost"
            title="停止反代并恢复官方直连"
            aria-label="停止反代"
            data-testid="codex-revproxy-card-stop"
            onClick={onStop}
          >
            <Square size={12} />
          </MoteIconButton>
        ) : (
          <MoteIconButton
            size="sm"
            variant="ghost"
            title="刷新反代状态"
            aria-label="刷新反代状态"
            onClick={() => void rev.refresh()}
          >
            <RefreshCw size={13} />
          </MoteIconButton>
        )}
        <MoteIconButton
          size="sm"
          variant="ghost"
          title="打开反代控制台"
          aria-label="反代控制台"
          data-testid="codex-revproxy-card-console"
          onClick={() => onOpenTab("overview")}
        >
          <SlidersHorizontal size={13} />
        </MoteIconButton>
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
  const engineMissing = Boolean(snap && !snap.engine.installed);
  const engineInstalling = Boolean(snap?.engine.downloading) || rev.busyAction === "downloadEngine";
  const status = statusLabelForCard(snap);
  const pq = snap?.poolQuota;
  const stats = snap?.stats;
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

  const openConsole = (tab?: CodexRevProxyModalTab) => dispatchOpenCodexRevProxyConsole(tab);

  if (ctx.variant === "list") {
    return (
      <tr
        data-testid="codex-revproxy-leading-list-row"
        onClick={() => openConsole()}
        className="cursor-pointer transition-colors hover:bg-[var(--mote-surface-subtle)]"
        style={{
          backgroundColor: activeMode
            ? "color-mix(in srgb, #10A37F 7%, var(--mote-surface))"
            : "var(--mote-surface)",
          borderBottom: "1px solid var(--mote-border)",
        }}
      >
        <td colSpan={99} className="px-3.5 py-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex min-w-0 items-center gap-2.5">
              <span
                className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
                style={{ backgroundColor: "rgba(16, 163, 127, 0.14)", color: "#10A37F" }}
              >
                <Network size={14} />
              </span>
              <span className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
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
                <MoteBadge tone={status.tone} dot>
                  {status.text}
                </MoteBadge>
              )}
              <MoteBadge tone="neutral">{poolBadgeText}</MoteBadge>
              <span className="font-mono text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                5h {pq?.hasHourly ? `${pq.hourlyAvgPct}%` : "--"} · 7d {pq?.hasWeekly ? `${pq.weeklyAvgPct}%` : "--"}
              </span>
            </div>
            <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
              <MoteButton size="sm" variant={running ? "secondary" : "primary"} onClick={handlePrimaryAction}>
                {running && activeMode ? "已启动" : "启动"}
              </MoteButton>
              {running && (
                <MoteIconButton size="sm" variant="ghost" title="停止反代并恢复直连" aria-label="停止反代" onClick={handleStopAction}>
                  <Square size={12} />
                </MoteIconButton>
              )}
              <MoteIconButton
                size="sm"
                variant="ghost"
                title="隐藏反代卡片（可在右上角 ⋯ 菜单重新开启）"
                aria-label="隐藏反代卡片"
                data-testid="codex-revproxy-hide-btn"
                onClick={handleHideCard}
              >
                <X size={13} />
              </MoteIconButton>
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
        onClick={() => openConsole()}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            openConsole();
          }
        }}
        className="relative flex cursor-pointer flex-col justify-between gap-2 rounded-[13px] p-3 transition-all hover:border-[var(--mote-border-strong)]"
        style={{
          background: activeMode
            ? "linear-gradient(155deg, color-mix(in srgb, #10A37F 10%, var(--mote-surface)) 0%, var(--mote-surface) 100%)"
            : "var(--mote-surface)",
          border: activeMode
            ? "1px solid color-mix(in srgb, #10A37F 55%, var(--mote-border))"
            : "1px solid var(--mote-border)",
          boxShadow: "var(--mote-shadow-card)",
        }}
      >
        <div className="flex items-center justify-between gap-1.5">
          <div className="flex min-w-0 items-center gap-1.5">
            <span
              className="flex h-5 w-5 shrink-0 items-center justify-center rounded-[6px]"
              style={{ backgroundColor: "rgba(16, 163, 127, 0.14)", color: "#10A37F" }}
            >
              <Network size={11} />
            </span>
            <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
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
              <MoteBadge tone={status.tone} dot>
                {poolBadgeText}
              </MoteBadge>
            )}
            <button
              type="button"
              data-testid="codex-revproxy-hide-btn"
              title="隐藏反代卡片（可在右上角 ⋯ 菜单重新开启）"
              aria-label="隐藏反代卡片"
              onClick={handleHideCard}
              className="inline-flex h-5 w-5 cursor-pointer items-center justify-center rounded-[6px] opacity-65 transition-opacity hover:bg-[var(--mote-surface-subtle)] hover:opacity-100"
              style={{ color: "var(--mote-text-tertiary)" }}
            >
              <X size={12} />
            </button>
          </div>
        </div>
        <div className="flex items-center justify-between font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
          <span>5h {pq?.hasHourly ? `${pq.hourlyAvgPct}%` : "--"}</span>
          <span>7d {pq?.hasWeekly ? `${pq.weeklyAvgPct}%` : "--"}</span>
          <span>{stats ? `${stats.todayRequests} 次` : "控制台"}</span>
        </div>
        <div className="flex items-center justify-between gap-1 pt-1" style={{ borderTop: "1px solid color-mix(in srgb, var(--mote-border) 60%, transparent)" }} onClick={(e) => e.stopPropagation()}>
          <div className={`mote-card-switch-group ${running && activeMode ? "mote-card-switch-group-active" : ""}`}>
            <button
              type="button"
              onClick={handlePrimaryAction}
              className="mote-focus-ring mote-card-switch-main inline-flex h-6 cursor-pointer items-center gap-1 px-2 text-[11px] font-medium"
            >
              {running && activeMode ? <Check size={11} /> : <Play size={10} />}
              {running && activeMode ? "已启动" : "启动"}
            </button>
          </div>
          <MoteIconButton size="sm" variant="ghost" title="打开反代控制台" aria-label="反代控制台" onClick={() => openConsole()}>
            <SlidersHorizontal size={12} />
          </MoteIconButton>
        </div>
      </div>
    );
  }

  return (
    <div
      role="button"
      tabIndex={0}
      data-testid="codex-revproxy-leading-card"
      onClick={() => openConsole()}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          openConsole();
        }
      }}
      className="group relative flex cursor-pointer flex-col justify-between gap-2.5 overflow-hidden rounded-[14px] p-3.5 transition-all hover:border-[var(--mote-border-strong)]"
      style={{
        background: activeMode
          ? "linear-gradient(160deg, color-mix(in srgb, #10A37F 10%, var(--mote-surface)) 0%, var(--mote-surface) 60%)"
          : "linear-gradient(160deg, color-mix(in srgb, #10A37F 4%, var(--mote-surface)) 0%, var(--mote-surface) 55%)",
        border: activeMode
          ? "1px solid color-mix(in srgb, #10A37F 58%, var(--mote-border))"
          : "1px solid var(--mote-border)",
        boxShadow: activeMode
          ? "0 0 0 1px color-mix(in srgb, #10A37F 16%, transparent), var(--mote-shadow-card)"
          : "var(--mote-shadow-card)",
      }}
    >
      <div
        className="pointer-events-none absolute inset-x-0 top-0 h-[2px]"
        style={{
          background: activeMode
            ? "linear-gradient(90deg, #10A37F 0%, #34D399 60%, transparent 100%)"
            : "linear-gradient(90deg, color-mix(in srgb, #10A37F 45%, transparent) 0%, transparent 75%)",
        }}
      />

      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[10px]"
            style={{
              backgroundColor: "rgba(16, 163, 127, 0.14)",
              color: "#10A37F",
              border: "1px solid rgba(16, 163, 127, 0.22)",
            }}
          >
            <Network size={16} />
          </span>
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <span className="truncate text-[13px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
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
                <MoteBadge tone={status.tone} dot>
                  {status.text}
                </MoteBadge>
              )}
            </div>
            <div className="mt-0.5 truncate font-mono text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
              {engineInstalling && snap?.engine.downloadStage
                ? snap.engine.downloadStage
                : `CLIProxyAPI · ${snap?.listenAddr ?? "127.0.0.1:8317"} · ${poolBadgeText}`}
            </div>
          </div>
        </div>

        <button
          type="button"
          data-testid="codex-revproxy-hide-btn"
          title="隐藏反代卡片（可在右上角 ⋯ 菜单重新开启）"
          aria-label="隐藏 Codex 反代卡片"
          onClick={handleHideCard}
          className="mote-focus-ring inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-[7px] opacity-55 transition-all hover:bg-[var(--mote-surface-subtle)] hover:opacity-100"
          style={{ color: "var(--mote-text-tertiary)" }}
        >
          <X size={13} />
        </button>
      </div>

      <div className="grid grid-cols-2 gap-2">
        <ProxyWindowTile
          label="号池 5h 均值"
          hasValue={Boolean(pq?.hasHourly)}
          pct={pq?.hourlyAvgPct ?? 0}
          hint={pq && pq.totalCount > 0 ? `白名单 ${pq.healthyCount} 号健康` : "点此配置白名单"}
        />
        <ProxyWindowTile
          label="号池 7d 均值"
          hasValue={Boolean(pq?.hasWeekly)}
          pct={pq?.weeklyAvgPct ?? 0}
          hint={
            snap?.config.routingStrategy === "round-robin"
              ? "策略：轮询均衡"
              : "策略：优先保缓存"
          }
        />
      </div>

      <div
        className="flex items-center justify-between gap-2 rounded-[9px] px-2.5 py-1.5 text-[11px]"
        style={{
          backgroundColor: "var(--mote-surface-subtle)",
          border: "1px solid color-mix(in srgb, var(--mote-border) 55%, transparent)",
        }}
      >
        <span className="inline-flex min-w-0 items-center gap-1.5 truncate" style={{ color: "var(--mote-text-secondary)" }}>
          <Activity size={11} className="shrink-0" style={{ color: "#10A37F" }} />
          <span className="truncate font-mono tabular-nums">
            {stats && stats.totalRequests > 0
              ? `今日 ${stats.todayRequests} 次 · ${formatCompactTokens(stats.todayTokens)} tok · ${formatUsd(stats.todayCostUsd)}`
              : "点击卡片打开反代控制台与实时数据"}
          </span>
        </span>
        <span className="shrink-0 text-[10.5px] font-medium" style={{ color: "#10A37F" }}>
          详情 →
        </span>
      </div>

      <ProxyCardFooter
        running={running}
        activeMode={activeMode}
        rev={rev}
        onPrimary={handlePrimaryAction}
        onStop={handleStopAction}
        onOpenTab={openConsole}
      />
    </div>
  );
};
