import "./tabs/console.css";
import { useAppEnvironment, useTraceString } from "@mote/app-desktop-ipc";
import { CODEXTraceKeys as K } from "../generated/traceKeys";
import { Access } from "./tabs/Access";
import React from "react";
import {
  Activity,
  BarChart3,
  Minus,
  Maximize2,
  Copy,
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
  readonly standalone: boolean;
  readonly onService: () => void;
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
  { id: "overview", label: "概览", icon: <Activity size={13} /> },
  { id: "pool", label: "号池", icon: <Layers size={13} /> },
  { id: "logs", label: "请求", icon: <ScrollText size={13} /> },
  { id: "analysis", label: "分析", icon: <BarChart3 size={14} /> },
  { id: "settings", label: "接入", icon: <Settings2 size={13} /> },
];

const ConsoleHeaderEndpointPill: React.FC<{
  readonly baseUrl: string;
  readonly apiKeyMasked: string;
  readonly onCopyEndpoint: () => void;
  readonly onCopyApiKey: () => void;
}> = ({ baseUrl, apiKeyMasked, onCopyEndpoint, onCopyApiKey }) => (
  <div
    className="inline-flex max-[1050px]:hidden h-8 shrink-0 items-center overflow-hidden rounded-[9px]"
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
  readonly standalone: boolean;
  readonly onService: () => void;
  readonly onStopProxy: () => void;
  readonly onCopyEndpoint: () => void;
  readonly onCopyApiKey: () => void;
}> = ({ snapshot, busyAction, onClose, onRequestStart, onStopProxy, standalone, onService, onCopyEndpoint, onCopyApiKey }) => {
  const { backend } = useAppEnvironment();
  const control = (action: string) => void backend.call("host.serviceWindow", { action });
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
      <div
        className="flex min-w-0 flex-1 items-center gap-2"
        style={{ WebkitAppRegion: "drag" } as React.CSSProperties}
        onDoubleClick={() => standalone && control("maximize")}
      >
        <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] bg-[var(--mote-accent-soft)] text-accent-ink max-[679px]:hidden">
          <Network size={15} />
        </span>
        <h2 className="truncate text-sm font-semibold tracking-tight" style={{ color: "var(--mote-text-primary)" }}>
          Codex 本地反代控制台
        </h2>
        <MoteBadge tone={running ? "success" : activeMode ? "warning" : "neutral"} dot>
          {running ? (activeMode ? "已接管" : "运行中") : activeMode ? "待修复" : "待机"}
        </MoteBadge>
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        {snapshot && (
          <>
            {!running && (
              <button className="rp-pill" disabled={!!busyAction} onClick={onService}>
                {activeMode ? "修复服务" : "仅启动服务"}
              </button>
            )}
            {activeMode ? (
              <MoteButton
                size="sm"
                variant="danger"
                icon={busyAction === "stop" ? <Loader2 size={11} className="animate-spin" /> : <Square size={11} />}
                disabled={busyAction === "stop"}
                title="恢复直连"
                onClick={onStopProxy}
              >
                <span className="max-[639px]:sr-only">恢复直连</span>
              </MoteButton>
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
                <span className="max-[639px]:sr-only">接入 Codex</span>
              </MoteButton>
            )}
            <ConsoleHeaderEndpointPill
              baseUrl={snapshot.baseUrl}
              apiKeyMasked={snapshot.config.apiKeyMasked}
              onCopyEndpoint={onCopyEndpoint}
              onCopyApiKey={onCopyApiKey}
            />
          </>
        )}
        {standalone && (
          <>
            <button aria-label="最小化" className="grid h-8 w-8 place-items-center" onClick={() => control("minimize")}>
              <Minus size={15} />
            </button>
            <button aria-label="最大化" className="grid h-8 w-8 place-items-center" onClick={() => control("maximize")}>
              <Maximize2 size={14} />
            </button>
          </>
        )}
        <button
          type="button"
          aria-label="关闭控制台"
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
  standalone,
  onService,
  privacyMode,
  controller,
  onClose,
  onRequestStart,
  onOpenOAuthBind,
}) => {
  const { snapshot, busyAction, modalTab, setModalTab } = controller;

  const [, setPoolFilter] = useTraceString(K.codexRevproxyPoolFilter);
  const [, setGroup] = useTraceString(K.codexRevproxyPoolGroup);
  const [, setSearch] = useTraceString(K.codexRevproxyPoolSearch);
  const [, setFilters] = useTraceString(K.codexRevproxyFilters);
  const [confirm, setConfirm] = React.useState(false);
  if (!open) return null;
  const header = (
    <ConsoleCustomHeader
      snapshot={snapshot}
      busyAction={busyAction}
      onClose={onClose}
      onRequestStart={onRequestStart}
      onStopProxy={() => void controller.stopProxy(true)}
      onCopyEndpoint={controller.copyEndpoint}
      onCopyApiKey={controller.copyApiKey}
      onService={onService}
      standalone={standalone}
    />
  );
  const content = (
    <div className="rp-console flex min-h-0 flex-1 flex-col">
      {!snapshot ? (
        <div className="flex h-48 items-center justify-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
          正在读取反代网关状态...
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col gap-3 px-4 pb-3">
          {(snapshot.lastError || snapshot.meterError) && (
            <div
              className="max-h-20 overflow-y-auto break-words rounded-[10px] px-3 py-2 text-xs"
              style={{
                backgroundColor: "color-mix(in srgb, var(--mote-danger) 10%, var(--mote-surface))",
                border: "1px solid color-mix(in srgb, var(--mote-danger) 30%, transparent)",
                color: "var(--mote-danger)",
              }}
            >
              {snapshot.lastError || "计量中断 · " + snapshot.meterError}
            </div>
          )}

          <div className="flex shrink-0 items-center justify-between">
            <nav className="rp-nav" aria-label="控制台页面">
              {MODAL_TABS.map((t) => (
                <button
                  key={t.id}
                  data-testid={`codex-revproxy-nav-${t.id}`}
                  aria-pressed={modalTab === t.id}
                  onClick={() => setModalTab(t.id)}
                >
                  {t.icon}
                  {t.label}
                </button>
              ))}
            </nav>
            {snapshot.running && (
              <button className="rp-pill" onClick={() => setConfirm(true)}>
                停止服务
              </button>
            )}
          </div>
          {(modalTab === "overview" || modalTab === "analysis") && (
            <CodexRevProxyOverviewTab
              snapshot={snapshot}
              privacyMode={privacyMode}
              analysis={modalTab === "analysis"}
              onGoPool={(filter) => {
                setPoolFilter(filter);
                setGroup("");
                setSearch("");
                setModalTab("pool");
              }}
              open={(q) => {
                setFilters(JSON.stringify(q));
                setModalTab("logs");
              }}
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
              snapshot={snapshot}
              privacyMode={privacyMode}
              onQueryLogs={controller.queryLogs}
              onClearLogs={controller.clearLogs}
            />
          )}
          {modalTab === "settings" && (
            <Access snapshot={snapshot} refresh={controller.refresh} update={controller.updateConfig} privacy={privacyMode}>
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
            </Access>
          )}
          <MoteDialogFrame
            open={confirm}
            onClose={() => setConfirm(false)}
            size="sm"
            tier="confirm"
            title="停止本地服务？"
            footer={
              <MoteButton
                variant="danger"
                disabled={!!busyAction}
                onClick={() => {
                  setConfirm(false);
                  void controller.stopProxy(true, true);
                }}
              >
                确认停止
              </MoteButton>
            }
          >
            {snapshot.activeMode ? "将先恢复 Codex 直连。" : ""}所有接入工具都会断开，当前有 {snapshot.active.length}{" "}
            个请求或连接。
          </MoteDialogFrame>
        </div>
      )}
    </div>
  );
  return standalone ? (
    <main
      className="rp-console flex h-screen flex-col overflow-hidden bg-[var(--mote-bg)]"
      data-testid="codex-revproxy-console-window"
    >
      {header}
      {content}
    </main>
  ) : (
    <MoteDialogFrame
      open={open}
      onClose={onClose}
      size="lg"
      maxWidth="1160px"
      fixedHeight="min(90vh, 780px)"
      scrollable={false}
      bodyClassName="!p-0"
      testId="codex-revproxy-console-modal"
      title="Codex 本地反代控制台"
      customHeader={header}
    >
      {content}
    </MoteDialogFrame>
  );
};
