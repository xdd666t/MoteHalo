import React, { useEffect, useState } from "react";
import { Eye, EyeOff, Loader2, Network, Play, Square } from "lucide-react";
import { MoteBadge, MoteButton, showMoteToast } from "@mote/core-design-system";
import { useAIStore, type PlatformMoreMenuRenderContext, type PlatformPopoverLeadingContext } from "@mote/ai-sdk";
import type { CodexPayload, CodexQuota, CodexSettings } from "../types";
import { CodexRevProxyConsoleModal } from "./CodexRevProxyConsoleModal";
import { CodexRevProxyInstallModal } from "./CodexRevProxyInstallModal";
import { CodexRevProxyRiskModal } from "./CodexRevProxyRiskModal";
import {
  dispatchOpenCodexRevProxyConsole,
  subscribeOpenCodexRevProxyConsole,
  subscribeRequestCodexRevProxyStart,
} from "./revproxyEvents";
import { useCodexRevProxy } from "./useCodexRevProxy";

export const CodexRevProxyHost: React.FC = () => {
  const privacyMode = useAIStore((s) => s.overview?.globalSettings?.privacyMode ?? false);
  // @ephemeral-state: 控制台弹窗、引擎安装确认弹窗与风险确认弹窗的当前开合状态
  const [consoleOpen, setConsoleOpen] = useState(false);
  const [installPending, setInstallPending] = useState<{ readonly launchCodex: boolean } | null>(null);
  const [riskPending, setRiskPending] = useState<{ readonly launchCodex: boolean } | null>(null);

  const controller = useCodexRevProxy({ pollActive: consoleOpen || Boolean(installPending) });

  const handleRequestStart = async (launchCodex: boolean) => {
    const snap = controller.snapshot ?? (await controller.refresh());
    if (!snap) {
      showMoteToast("正在读取反代状态，请稍后再试");
      return;
    }
    if (!snap.engine.installed) {
      setInstallPending({ launchCodex });
      return;
    }
    if (snap.poolQuota.healthyCount === 0) {
      controller.setModalTab("pool");
      setConsoleOpen(true);
      showMoteToast("请先在「白名单号池」勾选至少 1 个健康 Codex OAuth 账号");
      return;
    }
    setRiskPending({ launchCodex });
  };

  useEffect(() => {
    const unsubOpen = subscribeOpenCodexRevProxyConsole((detail) => {
      if (detail.tab) {
        controller.setModalTab(detail.tab);
      }
      setConsoleOpen(true);
      void controller.refresh();
    });
    const unsubRisk = subscribeRequestCodexRevProxyStart((detail) => {
      void handleRequestStart(detail.launchCodex);
    });
    return () => {
      unsubOpen();
      unsubRisk();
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
      controller.setModalTab("pool");
      setConsoleOpen(true);
      showMoteToast("引擎已安装完成，请先在「白名单号池」勾选至少 1 个健康账号后再启动");
      return;
    }
    setRiskPending({ launchCodex: launch });
  };

  const handleManualEngineConfig = () => {
    setInstallPending(null);
    controller.setModalTab("settings");
    setConsoleOpen(true);
  };

  const handleConfirmRisk = async () => {
    if (!riskPending) return;
    const launch = riskPending.launchCodex;
    const next = await controller.switchAndStart(launch);
    if (next) {
      setRiskPending(null);
    }
  };

  return (
    <>
      <CodexRevProxyConsoleModal
        open={consoleOpen}
        privacyMode={privacyMode}
        controller={controller}
        onClose={() => setConsoleOpen(false)}
        onRequestStart={(launch) => void handleRequestStart(launch)}
      />
      <CodexRevProxyInstallModal
        open={Boolean(installPending)}
        engine={controller.snapshot?.engine ?? null}
        busy={controller.busyAction === "downloadEngine"}
        onCancel={() => setInstallPending(null)}
        onConfirm={() => void handleConfirmInstall()}
        onManualConfig={handleManualEngineConfig}
      />
      <CodexRevProxyRiskModal
        open={Boolean(riskPending)}
        launchCodex={riskPending?.launchCodex ?? true}
        poolHealthyCount={controller.snapshot?.poolQuota.healthyCount ?? 0}
        port={controller.snapshot?.config.port ?? 8317}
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
      <div className="my-0.5" style={{ borderTop: "1px solid var(--mote-border)" }} />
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
        className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 py-2 text-left text-xs transition-colors hover:bg-[var(--mote-surface-subtle)]"
        style={{ color: "var(--mote-text-primary)" }}
      >
        <span className="flex min-w-0 items-center gap-2">
          <span className="shrink-0" style={{ color: "#10A37F" }}>
            {rev.cardHidden ? <Eye size={13} /> : <EyeOff size={13} />}
          </span>
          <span className="truncate">{rev.cardHidden ? "开启反代卡片" : "隐藏反代卡片"}</span>
        </span>
        <span
          className="shrink-0 rounded-[5px] px-1.5 py-0.5 font-mono text-[10px]"
          style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-tertiary)" }}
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
        className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 py-2 text-left text-xs transition-colors hover:bg-[var(--mote-surface-subtle)]"
        style={{ color: "var(--mote-text-primary)" }}
      >
        <span className="flex min-w-0 items-center gap-2">
          <span className="shrink-0" style={{ color: "#10A37F" }}>
            <Network size={13} />
          </span>
          <span className="truncate">Codex 反代控制台</span>
        </span>
        {rev.snapshot?.running && (
          <MoteBadge tone="success" dot>
            运行
          </MoteBadge>
        )}
      </button>
    </>
  );
};

export const CodexRevProxyPopoverEntry: React.FC<{
  readonly ctx: PlatformPopoverLeadingContext;
}> = ({ ctx }) => {
  const rev = useCodexRevProxy();
  // @ephemeral-state: 浮窗内开启反代的风险二次确认弹窗
  const [riskOpen, setRiskOpen] = useState(false);

  const snap = rev.snapshot;
  if (rev.cardHidden && !snap?.activeMode && !snap?.running) {
    return null;
  }
  const running = Boolean(snap?.running);
  const activeMode = Boolean(snap?.activeMode);
  const pq = snap?.poolQuota;

  const handleConfirm = async () => {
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
        className="flex items-center justify-between gap-2 rounded-[11px] px-2.5 py-2"
        style={{
          backgroundColor: activeMode
            ? "color-mix(in srgb, #10A37F 10%, var(--mote-surface))"
            : "var(--mote-surface)",
          border: activeMode
            ? "1px solid color-mix(in srgb, #10A37F 48%, var(--mote-border))"
            : "1px solid var(--mote-border)",
        }}
      >
        <div className="flex min-w-0 items-center gap-2">
          <span
            className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
            style={{ backgroundColor: "rgba(16, 163, 127, 0.14)", color: "#10A37F" }}
          >
            <Network size={12} />
          </span>
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <span className="truncate text-[11.5px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                Codex 反代池
              </span>
              <MoteBadge tone={running ? "success" : "neutral"} dot>
                {pq ? `${pq.healthyCount}/${pq.totalCount}号` : "0号"}
              </MoteBadge>
            </div>
            <div className="truncate font-mono text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
              5h {pq?.hasHourly ? `${pq.hourlyAvgPct}%` : "--"} · 7d {pq?.hasWeekly ? `${pq.weeklyAvgPct}%` : "--"}
            </div>
          </div>
        </div>
        {running && activeMode ? (
          <MoteButton
            size="sm"
            variant="secondary"
            icon={rev.busyAction === "stop" ? <Loader2 size={10} className="animate-spin" /> : <Square size={10} />}
            disabled={rev.busyAction === "stop"}
            onClick={() => void rev.stopProxy(true).then(() => ctx.onSwitched())}
          >
            停用
          </MoteButton>
        ) : (
          <MoteButton
            size="sm"
            variant="primary"
            icon={<Play size={10} />}
            disabled={!snap?.engine.installed || (pq?.healthyCount ?? 0) === 0}
            onClick={() => setRiskOpen(true)}
          >
            切入
          </MoteButton>
        )}
      </div>

      <CodexRevProxyRiskModal
        open={riskOpen}
        launchCodex
        poolHealthyCount={pq?.healthyCount ?? 0}
        port={snap?.config.port ?? 8317}
        busy={rev.busyAction === "start"}
        onCancel={() => setRiskOpen(false)}
        onConfirm={() => void handleConfirm()}
      />
    </>
  );
};
