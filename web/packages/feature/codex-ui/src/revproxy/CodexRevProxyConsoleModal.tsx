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
  X,
} from "lucide-react";
import { MoteBadge, MoteButton, MoteDialogFrame } from "@mote/core-design-system";
import type { CodexRevProxyController } from "./useCodexRevProxy";
import { CodexRevProxyLogsTab } from "./tabs/CodexRevProxyLogsTab";
import { CodexRevProxyOverviewTab } from "./tabs/CodexRevProxyOverviewTab";
import { CodexRevProxyPoolTab } from "./tabs/CodexRevProxyPoolTab";
import { CodexRevProxySettingsTab } from "./tabs/CodexRevProxySettingsTab";
import type { CodexRevProxyModalTab, CodexRevProxySnapshot } from "./types";

export interface CodexRevProxyConsoleModalProps {
  readonly open: boolean;
  readonly privacyMode: boolean;
  readonly controller: CodexRevProxyController;
  readonly onClose: () => void;
  readonly onRequestStart: (launchCodex: boolean) => void;
  readonly onOpenOAuthBind: () => void;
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

const ConsoleHeaderEndpointPill: React.FC<{
  readonly baseUrl: string;
  readonly apiKeyMasked: string;
  readonly onCopyEndpoint: () => void;
  readonly onCopyApiKey: () => void;
}> = ({ baseUrl, apiKeyMasked, onCopyEndpoint, onCopyApiKey }) => (
  <div
    className="inline-flex h-8 shrink-0 items-center overflow-hidden rounded-[9px]"
    style={{
      backgroundColor: "var(--mote-surface-subtle)",
      border: "1px solid var(--mote-border)",
    }}
  >
    <button
      type="button"
      onClick={onCopyEndpoint}
      title={`复制反代端点 ${baseUrl}`}
      aria-label="复制反代端点"
      className="mote-focus-ring inline-flex h-full cursor-pointer items-center gap-1.5 px-2.5 font-mono text-[11px] transition-colors hover:bg-[var(--mote-surface)]"
      style={{ color: "var(--mote-text-primary)" }}
    >
      <span className="max-[849px]:hidden">{baseUrl}</span>
      <Copy size={11} style={{ color: "var(--mote-text-tertiary)" }} />
    </button>
    <span className="h-3.5 w-px shrink-0" style={{ backgroundColor: "var(--mote-border)" }} />
    <button
      type="button"
      onClick={onCopyApiKey}
      title="点击复制本机随机 API Key"
      aria-label="复制本机 API Key"
      className="mote-focus-ring inline-flex h-full cursor-pointer items-center gap-1 px-2.5 font-mono text-[11px] transition-colors hover:bg-[var(--mote-surface)]"
      style={{ color: "var(--mote-text-secondary)" }}
    >
      <KeyRound size={11} />
      <span className="max-[959px]:hidden">{apiKeyMasked}</span>
    </button>
  </div>
);

const ConsoleCustomHeader: React.FC<{
  readonly snapshot: CodexRevProxySnapshot | null;
  readonly busyAction: string | null;
  readonly onClose: () => void;
  readonly onRequestStart: (launchCodex: boolean) => void;
  readonly onOpenCodex: () => void;
  readonly onStopProxy: () => void;
  readonly onCopyEndpoint: () => void;
  readonly onCopyApiKey: () => void;
}> = ({
  snapshot,
  busyAction,
  onClose,
  onRequestStart,
  onOpenCodex,
  onStopProxy,
  onCopyEndpoint,
  onCopyApiKey,
}) => {
  const running = Boolean(snapshot?.running);
  const activeMode = Boolean(snapshot?.activeMode);

  return (
    <div
      className="flex shrink-0 items-center justify-between gap-2 px-4 py-2"
      style={{
        borderBottom: "1px solid var(--mote-border)",
        background: running
          ? "linear-gradient(135deg, color-mix(in srgb, var(--mote-accent) 7%, var(--mote-surface)) 0%, var(--mote-surface) 60%)"
          : undefined,
      }}
    >
      <div className="flex min-w-0 items-center gap-2">
        <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] bg-[var(--mote-accent-soft)] text-accent-ink max-[679px]:hidden">
          <Network size={15} />
        </span>
        <h2
          className="truncate text-sm font-semibold tracking-tight"
          style={{ color: "var(--mote-text-primary)" }}
        >
          Codex 本地反代控制台
        </h2>
        <MoteBadge tone={running ? "success" : activeMode ? "warning" : "neutral"} dot>
          {running ? (activeMode ? "已接管" : "运行中") : "待机"}
        </MoteBadge>
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        {snapshot && (
          <>
            <ConsoleHeaderEndpointPill
              baseUrl={snapshot.baseUrl}
              apiKeyMasked={snapshot.config.apiKeyMasked}
              onCopyEndpoint={onCopyEndpoint}
              onCopyApiKey={onCopyApiKey}
            />
            {running ? (
              <>
                <MoteButton
                  size="sm"
                  variant="primary"
                  icon={busyAction === "open" ? <Loader2 size={12} className="animate-spin" /> : <ExternalLink size={12} />}
                  disabled={busyAction === "open"}
                  title="打开 Codex"
                  onClick={onOpenCodex}
                >
                  <span className="max-[639px]:sr-only">打开 Codex</span>
                </MoteButton>
                <MoteButton
                  size="sm"
                  variant="danger"
                  icon={busyAction === "stop" ? <Loader2 size={11} className="animate-spin" /> : <Square size={11} />}
                  disabled={busyAction === "stop"}
                  title="停止并恢复直连"
                  onClick={onStopProxy}
                >
                  <span className="max-[639px]:sr-only">停止并恢复直连</span>
                </MoteButton>
              </>
            ) : (
              <MoteButton
                size="sm"
                variant="primary"
                data-testid="codex-revproxy-console-start"
                icon={busyAction === "start" ? <Loader2 size={12} className="animate-spin" /> : <Play size={12} />}
                disabled={busyAction === "start"}
                title="切换反代并打开 Codex"
                onClick={() => onRequestStart(true)}
              >
                <span className="max-[639px]:sr-only">切换反代并打开 Codex</span>
              </MoteButton>
            )}
          </>
        )}
        <button
          type="button"
          aria-label="关闭弹窗"
          onClick={onClose}
          className="mote-focus-ring inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:bg-[var(--mote-surface-subtle)]"
          style={{ color: "var(--mote-text-secondary)" }}
        >
          <X size={16} />
        </button>
      </div>
    </div>
  );
};

export const CodexRevProxyConsoleModal: React.FC<CodexRevProxyConsoleModalProps> = ({
  open,
  privacyMode,
  controller,
  onClose,
  onRequestStart,
  onOpenOAuthBind,
}) => {
  const { snapshot, busyAction, modalTab, setModalTab } = controller;

  return (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      size="lg"
      maxWidth="920px"
      fixedHeight="min(84vh, 720px)"
      bodyClassName="!pt-2.5"
      scrollResetKey={modalTab}
      testId="codex-revproxy-console-modal"
      title="Codex 本地反代控制台"
      customHeader={
        <ConsoleCustomHeader
          snapshot={snapshot}
          busyAction={busyAction}
          onClose={onClose}
          onRequestStart={onRequestStart}
          onOpenCodex={() => void controller.openCodex()}
          onStopProxy={() => void controller.stopProxy(true)}
          onCopyEndpoint={() => void controller.copyEndpoint()}
          onCopyApiKey={() => void controller.copyApiKey()}
        />
      }
    >
      {!snapshot ? (
        <div className="flex h-48 items-center justify-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
          正在读取反代网关状态...
        </div>
      ) : (
        <div className="flex flex-col gap-2.5">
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
            className="inline-flex w-fit max-w-full items-center gap-0.5 overflow-x-auto rounded-[10px] p-0.5"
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
                  aria-pressed={active}
                  className="mote-focus-ring inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-[7px] px-2.5 text-xs font-medium transition-colors"
                  style={{
                    backgroundColor: active ? "var(--mote-surface)" : "transparent",
                    color: active ? "var(--mote-accent)" : "var(--mote-text-secondary)",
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
              privacyMode={privacyMode}
              busyAction={busyAction}
              onUpdateConfig={controller.updateConfig}
              onOpenOAuthBind={onOpenOAuthBind}
              onCheckEngine={controller.checkEngine}
              onDownloadEngine={controller.downloadEngine}
              onUninstallEngine={controller.uninstallEngine}
              onCopyEndpoint={controller.copyEndpoint}
              onCopyApiKey={controller.copyApiKey}
            />
          )}
        </div>
      )}
    </MoteDialogFrame>
  );
};
