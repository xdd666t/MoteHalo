import React from "react";
import {
  Activity,
  Copy,
  ExternalLink,
  KeyRound,
  Layers,
  Loader2,
  Network,
  Play,
  ScrollText,
  Settings2,
  Square,
} from "lucide-react";
import { MoteBadge, MoteButton, MoteDialogFrame } from "@mote/core-design-system";
import type { CodexRevProxyController } from "./useCodexRevProxy";
import { CodexRevProxyLogsTab } from "./CodexRevProxyLogsTab";
import { CodexRevProxyOverviewTab } from "./CodexRevProxyOverviewTab";
import { CodexRevProxyPoolTab } from "./CodexRevProxyPoolTab";
import { CodexRevProxySettingsTab } from "./CodexRevProxySettingsTab";
import { formatUptime, type CodexRevProxyModalTab } from "./types";

export interface CodexRevProxyConsoleModalProps {
  readonly open: boolean;
  readonly privacyMode: boolean;
  readonly controller: CodexRevProxyController;
  readonly onClose: () => void;
  readonly onRequestStart: (launchCodex: boolean) => void;
}

const MODAL_TABS: readonly {
  readonly id: CodexRevProxyModalTab;
  readonly label: string;
  readonly icon: React.ReactNode;
}[] = [
  { id: "overview", label: "概览与统计", icon: <Activity size={13} /> },
  { id: "pool", label: "白名单号池", icon: <Layers size={13} /> },
  { id: "logs", label: "实时请求日志", icon: <ScrollText size={13} /> },
  { id: "settings", label: "网关与引擎", icon: <Settings2 size={13} /> },
];

export const CodexRevProxyConsoleModal: React.FC<CodexRevProxyConsoleModalProps> = ({
  open,
  privacyMode,
  controller,
  onClose,
  onRequestStart,
}) => {
  const { snapshot, busyAction, modalTab, setModalTab } = controller;
  const running = Boolean(snapshot?.running);
  const activeMode = Boolean(snapshot?.activeMode);

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      size="lg"
      maxWidth="920px"
      fixedHeight="min(84vh, 720px)"
      scrollResetKey={modalTab}
      testId="codex-revproxy-console-modal"
      title="Codex 本地反代控制台"
      subtitle="CLIProxyAPI（MIT）本地托管 · 白名单聚合与实时监控"
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{ backgroundColor: "rgba(16, 163, 127, 0.14)", color: "#10A37F" }}
        >
          <Network size={17} />
        </span>
      }
      headerExtra={
        <div className="flex items-center gap-1.5">
          <MoteBadge tone={running ? "success" : activeMode ? "warning" : "neutral"} dot>
            {running ? (activeMode ? "运行中 · 已接管 Codex" : "运行中") : "待机"}
          </MoteBadge>
          {running && snapshot && (
            <span className="font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
              {formatUptime(snapshot.uptimeSec)}
            </span>
          )}
        </div>
      }
    >
      {!snapshot ? (
        <div className="flex h-48 items-center justify-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
          正在读取反代网关状态...
        </div>
      ) : (
        <div className="flex flex-col gap-3.5">
          {/* 顶部实时状态与操作条 */}
          <div
            className="flex flex-wrap items-center justify-between gap-2.5 rounded-[12px] px-3.5 py-2.5"
            style={{
              background: running
                ? "linear-gradient(135deg, color-mix(in srgb, #10A37F 10%, var(--mote-surface)) 0%, var(--mote-surface-subtle) 100%)"
                : "var(--mote-surface-subtle)",
              border: running
                ? "1px solid color-mix(in srgb, #10A37F 36%, var(--mote-border))"
                : "1px solid var(--mote-border)",
            }}
          >
            <div className="flex min-w-0 flex-wrap items-center gap-2 text-xs">
              <button
                type="button"
                onClick={() => void controller.copyEndpoint()}
                title="点击复制反代端点"
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-[8px] px-2.5 py-1 font-mono text-[11.5px] transition-colors hover:opacity-85"
                style={{
                  backgroundColor: "var(--mote-surface)",
                  border: "1px solid var(--mote-border)",
                  color: "var(--mote-text-primary)",
                }}
              >
                <span>{snapshot.baseUrl}</span>
                <Copy size={11} style={{ color: "var(--mote-text-tertiary)" }} />
              </button>
              <button
                type="button"
                onClick={() => void controller.copyApiKey()}
                title="点击复制本机随机 API Key"
                className="inline-flex cursor-pointer items-center gap-1 rounded-[8px] px-2 py-1 font-mono text-[11px] transition-colors hover:opacity-85"
                style={{
                  backgroundColor: "var(--mote-surface)",
                  border: "1px solid var(--mote-border)",
                  color: "var(--mote-text-secondary)",
                }}
              >
                <KeyRound size={11} />
                <span>{snapshot.config.apiKeyMasked}</span>
              </button>
              {snapshot.pid ? (
                <span className="font-mono text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                  PID {snapshot.pid}
                </span>
              ) : null}
            </div>

            <div className="flex items-center gap-1.5">
              {running ? (
                <>
                  <MoteButton
                    size="sm"
                    variant="primary"
                    icon={busyAction === "open" ? <Loader2 size={12} className="animate-spin" /> : <ExternalLink size={12} />}
                    disabled={busyAction === "open"}
                    onClick={() => void controller.openCodex()}
                  >
                    打开 Codex
                  </MoteButton>
                  <MoteButton
                    size="sm"
                    variant="danger"
                    icon={busyAction === "stop" ? <Loader2 size={11} className="animate-spin" /> : <Square size={11} />}
                    disabled={busyAction === "stop"}
                    onClick={() => void controller.stopProxy(true)}
                  >
                    停止并恢复直连
                  </MoteButton>
                </>
              ) : (
                <MoteButton
                  size="sm"
                  variant="primary"
                  data-testid="codex-revproxy-console-start"
                  icon={busyAction === "start" ? <Loader2 size={12} className="animate-spin" /> : <Play size={12} />}
                  disabled={busyAction === "start"}
                  onClick={() => onRequestStart(true)}
                >
                  切换反代并打开 Codex
                </MoteButton>
              )}
            </div>
          </div>

          {snapshot.lastError && (
            <div
              className="rounded-[10px] px-3 py-2 text-xs"
              style={{
                backgroundColor: "color-mix(in srgb, var(--mote-danger) 10%, var(--mote-surface))",
                border: "1px solid color-mix(in srgb, var(--mote-danger) 30%, transparent)",
                color: "var(--mote-danger)",
              }}
            >
              {snapshot.lastError}
            </div>
          )}

          {/* 4 栏分段导航 */}
          <div
            className="inline-flex w-fit items-center gap-1 rounded-[10px] p-1"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px solid var(--mote-border)",
            }}
          >
            {MODAL_TABS.map((t) => {
              const active = modalTab === t.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  data-testid={`codex-revproxy-nav-${t.id}`}
                  onClick={() => setModalTab(t.id)}
                  className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-[7px] px-3 text-xs font-medium transition-colors"
                  style={{
                    backgroundColor: active ? "var(--mote-surface)" : "transparent",
                    color: active ? "#10A37F" : "var(--mote-text-secondary)",
                    boxShadow: active ? "var(--mote-shadow-pill)" : "none",
                  }}
                >
                  {t.icon}
                  <span>{t.label}</span>
                  {t.id === "pool" && (
                    <span className="font-mono text-[10.5px] opacity-75">
                      ({snapshot.poolQuota.healthyCount})
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          {modalTab === "overview" && (
            <CodexRevProxyOverviewTab
              snapshot={snapshot}
              privacyMode={privacyMode}
              onGoPool={() => setModalTab("pool")}
            />
          )}
          {modalTab === "pool" && (
            <CodexRevProxyPoolTab
              snapshot={snapshot}
              privacyMode={privacyMode}
              busy={busyAction !== null}
              onUpdateWhitelist={controller.updateWhitelist}
            />
          )}
          {modalTab === "logs" && (
            <CodexRevProxyLogsTab
              privacyMode={privacyMode}
              updatedAtMs={snapshot.updatedAtMs}
              busy={busyAction !== null}
              onQueryLogs={controller.queryLogs}
              onClearLogs={controller.clearLogs}
            />
          )}
          {modalTab === "settings" && (
            <CodexRevProxySettingsTab
              snapshot={snapshot}
              busyAction={busyAction}
              onUpdateConfig={controller.updateConfig}
              onCheckEngine={controller.checkEngine}
              onDownloadEngine={controller.downloadEngine}
              onCopyEndpoint={controller.copyEndpoint}
              onCopyApiKey={controller.copyApiKey}
            />
          )}
        </div>
      )}
    </MoteDialogFrame>
  );
};
