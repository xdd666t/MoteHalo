import { CODEXTraceKeys } from "../generated/traceKeys";
import { useAppEnvironment, useTraceBool } from "@motehalo/app-desktop-ipc";
import { AIStoreBoundary } from "@motehalo/ai-workbench";
import { normalizeModalTab } from "./types";
import React, { useEffect, useMemo, useState } from "react";
import { Eye, EyeOff, Loader2, Network, Play, Square, Wrench } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, showMoteHaloToast } from "@motehalo/core-design-system";
import { useAIStore, type PlatformMoreMenuRenderContext, type PlatformPopoverLeadingContext } from "@motehalo/ai-sdk";
import { dispatchOpenCodexSessionRepair } from "../components/CodexSessionRepairModal";
import {
  CodexOAuthBindingPicker,
  buildCodexOAuthCandidates,
  pickSuggestedOAuthAccountId,
} from "../components/CodexOAuthBindingPicker";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";
import { CodexRevProxyConsoleModal } from "./CodexRevProxyConsoleModal";
import { CodexRevProxyInstallModal } from "./CodexRevProxyInstallModal";
import { CodexRevProxyRiskModal } from "./CodexRevProxyRiskModal";
import {
  dispatchOpenCodexRevProxyConsole,
  dispatchOpenCodexRevProxyOAuthBind,
  subscribeOpenCodexRevProxyConsole,
  subscribeOpenCodexRevProxyOAuthBind,
  subscribeRequestCodexRevProxyStart,
} from "./revproxyEvents";
import { useCodexRevProxy } from "./useCodexRevProxy";

export function ServiceWindow() {
  return (
    <AIStoreBoundary>
      <CodexRevProxyHost standalone />
    </AIStoreBoundary>
  );
}

export const CodexRevProxyHost: React.FC<{ standalone?: boolean }> = ({ standalone = false }) => {
  const { backend } = useAppEnvironment();
  const privacyMode = useAIStore((s) => s.overview?.globalSettings?.privacyMode ?? false);
  const codexSnap = useAIStore((s) => s.platforms["codex"]);
  const loadPlatform = useAIStore((s) => s.loadPlatform);
  // @ephemeral-state: 控制台弹窗、引擎安装确认弹窗、OAuth 绑定弹窗与风险确认弹窗的当前开合状态
  const [consoleOpen, setConsoleOpen] = useState(standalone);
  const [serviceOnly, setServiceOnly] = useState(false);
  const [installPending, setInstallPending] = useState<{ readonly launchCodex: boolean } | null>(null);
  const [oauthBindPending, setOauthBindPending] = useState<
    { readonly mode: "manage" } | { readonly mode: "start_guard"; readonly launchCodex: boolean } | null
  >(null);
  const [riskPending, setRiskPending] = useState<{ readonly launchCodex: boolean } | null>(null);

  const controller = useCodexRevProxy({ pollActive: consoleOpen || Boolean(installPending) });
  const { setModalTab } = controller;
  const openWindow = async (tab?: string) => {
    if (!standalone) {
      try {
        const r = await backend.call("host.serviceWindow", { action: "open", tab });
        if (r?.standalone) return;
      } catch {
        showMoteHaloToast("独立窗口不可用，已在当前页面打开");
      }
    }
    if (tab) setModalTab(normalizeModalTab(tab));
    setConsoleOpen(true);
  };
  useEffect(() => {
    if (!standalone) return;
    document.title = "Codex 本地反代控制台 · MoteHalo";
    const tab = new URLSearchParams(window.location.search).get("tab");
    if (tab) setModalTab(normalizeModalTab(tab));
    return backend.subscribe("host.serviceTarget", (target) => {
      if (target.tab) setModalTab(normalizeModalTab(target.tab));
    });
  }, [standalone, backend, setModalTab]);

  useEffect(() => {
    if (oauthBindPending && !codexSnap) {
      void loadPlatform("codex");
    }
  }, [oauthBindPending, codexSnap, loadPlatform]);

  // 只在路由归属或用量变化后触发本地重算，避免每个卡片及轮询都扫描会话。
  const recomputeLiveQuota = useAIStore((s) => s.recomputeLiveQuota);
  const routedTokens = controller.snapshot?.poolAccounts.reduce((sum, acc) => sum + acc.totalTokens, 0);
  const lastRequest = controller.snapshot?.poolAccounts.reduce((ts, acc) => Math.max(ts, acc.lastRequestAt ?? 0), 0);
  useEffect(() => {
    if (!routedTokens) return;
    const timer = setTimeout(() => void recomputeLiveQuota("codex").catch(() => {}), 300);
    return () => clearTimeout(timer);
  }, [routedTokens, lastRequest, recomputeLiveQuota]);

  const oauthCandidates = useMemo(
    () => buildCodexOAuthCandidates(codexSnap?.accounts ?? [], controller.snapshot?.config.whitelistAccountIds),
    [codexSnap?.accounts, controller.snapshot?.config.whitelistAccountIds],
  );

  const suggestedOAuthId = useMemo(
    () => pickSuggestedOAuthAccountId(oauthCandidates, codexSnap?.client?.activeAccountId),
    [oauthCandidates, codexSnap?.client?.activeAccountId],
  );

  const [noticeRead, setNoticeRead] = useTraceBool(CODEXTraceKeys.codexRevproxyRiskNoticeRead);
  const start = (launch: boolean, only: boolean) =>
    only ? controller.startService() : controller.switchAndStart(launch);
  const requestAfterGuards = (launchCodex: boolean, only: boolean) => {
    if (noticeRead) void start(launchCodex, only);
    else setRiskPending({ launchCodex });
  };

  const handleRequestStart = async (launchCodex: boolean, only = false) => {
    setServiceOnly(only);
    const snap = controller.snapshot ?? (await controller.refresh());
    if (!snap) {
      showMoteHaloToast("正在读取反代状态，请稍后再试");
      return;
    }
    if (!snap.engine.installed) {
      setInstallPending({ launchCodex });
      return;
    }
    if (snap.poolQuota.healthyCount === 0) {
      void openWindow("pool");
      showMoteHaloToast("请先在「白名单号池」勾选至少 1 个健康 Codex OAuth 账号");
      return;
    }
    if (!only && (!snap.boundOAuth || snap.boundOAuth.status !== "healthy")) {
      setOauthBindPending({ mode: "start_guard", launchCodex });
      return;
    }
    requestAfterGuards(launchCodex, only);
  };

  useEffect(() => {
    const unsubOpen = subscribeOpenCodexRevProxyConsole((detail) => {
      void openWindow(detail.tab);
    });
    const unsubRisk = subscribeRequestCodexRevProxyStart((detail) => {
      void handleRequestStart(detail.launchCodex);
    });
    const unsubBind = subscribeOpenCodexRevProxyOAuthBind(() => {
      setOauthBindPending({ mode: "manage" });
    });
    return () => {
      unsubOpen();
      unsubRisk();
      unsubBind();
    };
  });

  const handleConfirmInstall = async () => {
    if (!installPending) return;
    const launch = installPending.launchCodex;
    const info = await controller.downloadEngine();
    if (!info?.installed) return;
    const nextSnap = await controller.refresh();
    setInstallPending(null);
    if (nextSnap && nextSnap.poolQuota.healthyCount === 0) {
      void openWindow("pool");
      showMoteHaloToast("引擎已安装完成，请先在「白名单号池」勾选至少 1 个健康账号后再启动");
      return;
    }
    if (!serviceOnly && nextSnap && (!nextSnap.boundOAuth || nextSnap.boundOAuth.status !== "healthy")) {
      setOauthBindPending({ mode: "start_guard", launchCodex: launch });
      return;
    }
    requestAfterGuards(launch, serviceOnly);
  };

  const handleManualEngineConfig = () => {
    setInstallPending(null);
    void openWindow("settings");
  };

  const handleConfirmOAuthBind = async (accountId: string) => {
    if (!oauthBindPending) return;
    const pending = oauthBindPending;
    const next = await controller.bindOAuth(accountId);
    if (!next) return;
    setOauthBindPending(null);
    if (pending.mode === "start_guard") {
      requestAfterGuards(pending.launchCodex, serviceOnly);
    }
  };

  const handleUnbindOAuth = async () => {
    const next = await controller.bindOAuth("");
    if (next) {
      setOauthBindPending(null);
    }
  };

  const handleConfirmRisk = async () => {
    if (!riskPending) return;
    const launch = riskPending.launchCodex;
    setRiskPending(null);
    setNoticeRead(true);
    await start(launch, serviceOnly);
  };

  const isStartGuard = oauthBindPending?.mode === "start_guard";
  const isActiveProxy = Boolean(controller.snapshot?.activeMode && controller.snapshot?.running);

  return (
    <>
      <CodexRevProxyConsoleModal
        open={consoleOpen}
        standalone={standalone}
        onService={() => void handleRequestStart(false, true)}
        privacyMode={privacyMode}
        controller={controller}
        onClose={() => (standalone ? void backend.call("host.serviceWindow", { action: "close" }) : setConsoleOpen(false))}
        onRequestStart={(launch) => void handleRequestStart(launch)}
        onOpenOAuthBind={() => setOauthBindPending({ mode: "manage" })}
      />
      <CodexRevProxyInstallModal
        open={Boolean(installPending)}
        engine={controller.snapshot?.engine ?? null}
        busy={controller.busyAction === "downloadEngine"}
        onCancel={() => setInstallPending(null)}
        onConfirm={() => void handleConfirmInstall()}
        onManualConfig={handleManualEngineConfig}
      />
      <CodexOAuthBindingPicker
        open={Boolean(oauthBindPending)}
        title={isStartGuard ? "启动反代前先绑定 OAuth 身份" : "设置反代 OAuth 绑定账号"}
        subtitle="双轨模式：Codex 客户端保留此 OAuth 官方登录态，推理流量走本地反代，避免 api.openai.com 报 401"
        candidates={oauthCandidates}
        currentBoundId={controller.snapshot?.config.boundOAuthAccountId}
        initialSelectedId={controller.snapshot?.config.boundOAuthAccountId || suggestedOAuthId}
        privacyMode={privacyMode}
        busy={controller.busyAction === "bindOAuth"}
        allowUnbind={!isStartGuard && !isActiveProxy}
        confirmLabel={isStartGuard ? "绑定并继续启动" : "确认绑定"}
        hotApplyNotice={
          isActiveProxy ? "当前反代正在接管本机 Codex，确认换绑后将立即热写入新的 OAuth 登录态并按设置重启客户端。" : undefined
        }
        onCancel={() => setOauthBindPending(null)}
        onConfirm={(id) => void handleConfirmOAuthBind(id)}
        onUnbind={() => void handleUnbindOAuth()}
      />
      <CodexRevProxyRiskModal
        open={Boolean(riskPending)}
        serviceOnly={serviceOnly}
        launchCodex={riskPending?.launchCodex ?? true}
        poolHealthyCount={controller.snapshot?.poolQuota.healthyCount ?? 0}
        port={controller.snapshot?.config.port ?? 8317}
        boundOAuthEmail={controller.snapshot?.boundOAuth?.email}
        privacyMode={privacyMode}
        busy={controller.busyAction === "start"}
        onCancel={() => setRiskPending(null)}
        onConfirm={() => void handleConfirmRisk()}
      />
    </>
  );
};

export const CodexRevProxyMoreMenuItem: React.FC<{
  readonly ctx: PlatformMoreMenuRenderContext<CodexPayload, CodexQuota, CodexSettings>;
}> = ({ ctx }) => {
  const rev = useCodexRevProxy();
  return (
    <>
      <div className="my-0.5" style={{ borderTop: "1px solid var(--motehalo-border)" }} />
      <button
        type="button"
        role="menuitem"
        data-testid="codex-menu-toggle-revproxy-card"
        onClick={() => {
          ctx.closeMenu();
          if (rev.cardHidden) {
            rev.showCard();
          } else {
            rev.hideCard();
          }
        }}
        className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 py-2 text-left text-xs transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        <span className="flex min-w-0 items-center gap-2">
          <span className="shrink-0 text-accent-ink">
            {rev.cardHidden ? <Eye size={13} /> : <EyeOff size={13} />}
          </span>
          <span className="truncate">{rev.cardHidden ? "开启反代卡片" : "隐藏反代卡片"}</span>
        </span>
        <span
          className="shrink-0 rounded-[5px] px-1.5 py-0.5 font-mono text-[10px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
        >
          {rev.cardHidden ? "已隐藏" : "首位"}
        </span>
      </button>
      <button
        type="button"
        role="menuitem"
        data-testid="codex-menu-open-revproxy-console"
        onClick={() => {
          ctx.closeMenu();
          dispatchOpenCodexRevProxyConsole();
        }}
        className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 py-2 text-left text-xs transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        <span className="flex min-w-0 items-center gap-2">
          <span className="shrink-0 text-accent-ink">
            <Network size={13} />
          </span>
          <span className="truncate">Codex 反代控制台</span>
        </span>
        {rev.snapshot?.running && (
          <MoteHaloBadge tone="success" dot>
            运行
          </MoteHaloBadge>
        )}
      </button>
      <button
        type="button"
        role="menuitem"
        data-testid="codex-menu-repair-sessions"
        onClick={() => {
          ctx.closeMenu();
          dispatchOpenCodexSessionRepair();
        }}
        className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 py-2 text-left text-xs transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
        style={{ color: "var(--motehalo-text-primary)" }}
      >
        <span className="flex min-w-0 items-center gap-2">
          <span className="shrink-0 text-accent-ink">
            <Wrench size={13} />
          </span>
          <span className="truncate">修复历史对话</span>
        </span>
      </button>
    </>
  );
};

export const CodexRevProxyPopoverEntry: React.FC<{
  readonly ctx: PlatformPopoverLeadingContext;
}> = ({ ctx }) => {
  const rev = useCodexRevProxy();
  const { backend } = useAppEnvironment();
  // @ephemeral-state: 浮窗内开启反代的风险二次确认弹窗
  const [noticeRead, setNoticeRead] = useTraceBool(CODEXTraceKeys.codexRevproxyRiskNoticeRead);
  const [riskOpen, setRiskOpen] = useState(false);

  const snap = rev.snapshot;
  if (rev.cardHidden && !snap?.activeMode && !snap?.running) {
    return null;
  }
  const running = Boolean(snap?.running);
  const activeMode = Boolean(snap?.activeMode);
  const pq = snap?.poolQuota;

  const startFromPopover = async () => {
    const next = await rev.switchAndStart(true);
    if (next) {
      setRiskOpen(false);
      await ctx.onSwitched();
    }
  };

  return (
    <>
      <div
        data-testid="codex-popover-revproxy-entry"
        className="flex items-center justify-between gap-2 rounded-[11px] px-2.5 py-2 transition-colors"
        style={{
          backgroundColor: activeMode ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
          border: activeMode
            ? "1px solid color-mix(in srgb, var(--motehalo-accent) 44%, var(--motehalo-border))"
            : "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex min-w-0 items-center gap-2">
          <span
            className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px] bg-[var(--motehalo-accent-soft)] text-accent-ink"
          >
            <Network size={12} />
          </span>
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <span className="truncate text-[11.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                Codex 反代池
              </span>
              <MoteHaloBadge tone={running ? "success" : "neutral"} dot>
                {pq ? `${pq.healthyCount}/${pq.totalCount}号` : "0号"}
              </MoteHaloBadge>
              {(snap?.active?.length ?? 0) > 0 && (
                <MoteHaloBadge tone="accent" dot>
                  {snap!.active.length} 活跃
                </MoteHaloBadge>
              )}
            </div>
            <div className="truncate font-mono text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              5h {pq?.hasHourly ? `${pq.hourlyTotalPct}%` : "--"} · 7d {pq?.hasWeekly ? `${pq.weeklyTotalPct}%` : "--"}
            </div>
          </div>
        </div>
        <button
          className="cursor-pointer text-[11px] text-accent-ink"
          onClick={() => void backend.call("host.serviceWindow", { action: "open" })}
        >
          控制台
        </button>
        {running && activeMode ? (
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={rev.busyAction === "stop" ? <Loader2 size={10} className="animate-spin" /> : <Square size={10} />}
            disabled={rev.busyAction === "stop"}
            onClick={() => void rev.stopProxy(true).then(() => ctx.onSwitched())}
          >
            停用
          </MoteHaloButton>
        ) : (
          <MoteHaloButton
            size="sm"
            variant="primary"
            icon={<Play size={10} />}
            disabled={!snap?.engine.installed || (pq?.healthyCount ?? 0) === 0}
            onClick={() => {
              if (!snap?.boundOAuth || snap.boundOAuth.status !== "healthy") {
                dispatchOpenCodexRevProxyOAuthBind();
                showMoteHaloToast("请先在主窗口为反代池绑定 1 个健康 OAuth 账号");
                return;
              }
              if (noticeRead) void startFromPopover();
              else setRiskOpen(true);
            }}
          >
            切入
          </MoteHaloButton>
        )}
      </div>

      <CodexRevProxyRiskModal
        open={riskOpen}
        launchCodex
        poolHealthyCount={pq?.healthyCount ?? 0}
        port={snap?.config.port ?? 8317}
        busy={rev.busyAction === "start"}
        onCancel={() => setRiskOpen(false)}
        onConfirm={() => {
          setNoticeRead(true);
          setRiskOpen(false);
          void startFromPopover();
        }}
      />
    </>
  );
};
