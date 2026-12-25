import "../locales/zh-CN";
import "./tabs/console.css";
import React from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  Activity,
  BarChart3,
  Copy,
  KeyRound,
  Layers,
  Loader2,
  Network,
  PanelLeftClose,
  PanelLeftOpen,
  Play,
  Route,
  ScrollText,
  Settings2,
  Square,
  X,
} from "lucide-react";
import { useAppEnvironment, useTraceBool, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, WindowControls, useRetainedPresence } from "@motehalo/core-design-system";
import { CODEXTraceKeys as K } from "../generated/traceKeys";
import { CodexRevProxyAccessTab } from "./tabs/CodexRevProxyAccessTab";
import { CodexRevProxyAnalysisTab } from "./tabs/CodexRevProxyAnalysisTab";
import { CodexRevProxyLogsTab } from "./tabs/CodexRevProxyLogsTab";
import { CodexRevProxyOverviewTab } from "./tabs/CodexRevProxyOverviewTab";
import { CodexRevProxyPoolTab } from "./tabs/CodexRevProxyPoolTab";
import { CodexRevProxyRoutingTab } from "./tabs/CodexRevProxyRoutingTab";
import type { CodexRevProxyModalTab, CodexRevProxySnapshot } from "./types";
import type { CodexRevProxyController } from "./useCodexRevProxy";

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

const RAIL_TABS: readonly {
  readonly id: CodexRevProxyModalTab;
  readonly label: string;
  readonly icon: React.ReactNode;
}[] = [
  { id: "overview", get label() { return t("codex:revproxy.console.tabOverview"); }, icon: <Activity size={15} /> },
  { id: "pool", get label() { return t("codex:revproxy.console.tabPool"); }, icon: <Layers size={15} /> },
  { id: "routing", get label() { return t("codex:revproxy.console.tabRouting"); }, icon: <Route size={15} /> },
  { id: "logs", get label() { return t("codex:revproxy.console.tabLogs"); }, icon: <ScrollText size={15} /> },
  { id: "analysis", get label() { return t("codex:revproxy.console.tabAnalysis"); }, icon: <BarChart3 size={15} /> },
  { id: "settings", get label() { return t("codex:revproxy.console.tabSettings"); }, icon: <Settings2 size={15} /> },
];

const ConsoleHeaderEndpointPill: React.FC<{
  readonly baseUrl: string;
  readonly apiKeyMasked: string;
  readonly onCopyEndpoint: () => void;
  readonly onCopyApiKey: () => void;
}> = ({ baseUrl, apiKeyMasked, onCopyEndpoint, onCopyApiKey }) => (
  <div
    className="inline-flex max-[1050px]:hidden h-8 shrink-0 items-center overflow-hidden rounded-[9px]"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <button
      type="button"
      onClick={onCopyEndpoint}
      title={t("codex:revproxy.console.copyEndpointTitle", { url: baseUrl })}
      aria-label={t("codex:revproxy.console.copyEndpointAria")}
      className="motehalo-focus-ring inline-flex h-full cursor-pointer items-center gap-1.5 px-2.5 font-mono text-[11px] transition-colors hover:bg-[var(--motehalo-surface)]"
      style={{ color: "var(--motehalo-text-primary)" }}
    >
      <span className="max-[849px]:hidden">{baseUrl}</span>
      <Copy size={11} style={{ color: "var(--motehalo-text-tertiary)" }} />
    </button>
    <span className="h-3.5 w-px shrink-0" style={{ backgroundColor: "var(--motehalo-border)" }} />
    <button
      type="button"
      onClick={onCopyApiKey}
      title={t("codex:revproxy.console.copyKeyTitle")}
      aria-label={t("codex:revproxy.console.copyKeyAria")}
      className="motehalo-focus-ring inline-flex h-full cursor-pointer items-center gap-1 px-2.5 font-mono text-[11px] transition-colors hover:bg-[var(--motehalo-surface)]"
      style={{ color: "var(--motehalo-text-secondary)" }}
    >
      <KeyRound size={11} />
      <span className="max-[959px]:hidden">{apiKeyMasked}</span>
    </button>
  </div>
);

const ConsoleWindowControls: React.FC<{ onClose: () => void }> = ({ onClose }) => {
  const { backend } = useAppEnvironment();
  // @ephemeral-state: 镜像当前原生窗口最大化状态
  const [maximized, setMaximized] = React.useState(false);
  const syncMaximized = React.useCallback(async () => {
    const current = await window.mygo?.call<boolean>("mygo:window.IsMaximized");
    if (typeof current === "boolean") setMaximized(current);
  }, []);
  React.useEffect(() => {
    void syncMaximized();
    window.addEventListener("resize", syncMaximized);
    return () => window.removeEventListener("resize", syncMaximized);
  }, [syncMaximized]);

  return (
    <WindowControls
      maximized={maximized}
      onMinimize={() => void backend.call("host.serviceWindow", { action: "minimize" })}
      onMaximize={() => void backend.call("host.serviceWindow", { action: "maximize" }).then(syncMaximized)}
      onClose={onClose}
    />
  );
};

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
  const running = Boolean(snapshot?.running);
  const activeMode = Boolean(snapshot?.activeMode);

  return (
    <div
      className="flex shrink-0 items-center justify-between gap-2 px-4 py-2"
      style={{
        borderBottom: "1px solid var(--motehalo-border)",
        background: running
          ? "linear-gradient(135deg, color-mix(in srgb, var(--motehalo-accent) 6%, var(--motehalo-surface)) 0%, var(--motehalo-surface) 60%)"
          : "var(--motehalo-surface)",
      }}
    >
      <div
        className="flex min-w-0 flex-1 items-center gap-2"
        style={{ "--app-region": standalone ? "drag" : "no-drag" } as React.CSSProperties}
      >
        <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] bg-[var(--motehalo-accent-soft)] text-accent-ink max-[679px]:hidden">
          <Network size={15} />
        </span>
        <h2 className="truncate text-sm font-semibold tracking-tight" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("codex:revproxy.console.title")}
        </h2>
        <MoteHaloBadge tone={running ? "success" : activeMode ? "warning" : "neutral"} dot>
          {running ? (activeMode ? t("codex:revproxy.console.stActive") : t("codex:revproxy.console.stRunning")) : activeMode ? t("codex:revproxy.console.stNeedsFix") : t("codex:revproxy.console.stIdle")}
        </MoteHaloBadge>
        {snapshot && snapshot.active.length > 0 && (
          <MoteHaloBadge tone="accent" dot>
            {t("codex:revproxy.console.activeCount", { count: snapshot.active.length })}
          </MoteHaloBadge>
        )}
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        {snapshot && (
          <>
            {!running && (
              <MoteHaloButton size="sm" variant="secondary" disabled={Boolean(busyAction)} onClick={onService}>
                {activeMode ? t("codex:revproxy.console.fixService") : t("codex:revproxy.console.startServiceOnly")}
              </MoteHaloButton>
            )}
            {activeMode ? (
              <MoteHaloButton
                size="sm"
                variant="danger"
                icon={busyAction === "stop" ? <Loader2 size={11} className="animate-spin" /> : <Square size={11} />}
                disabled={busyAction === "stop"}
                title={t("codex:revproxy.console.restoreDirect")}
                onClick={onStopProxy}
              >
                <span className="max-[639px]:sr-only">{t("codex:revproxy.console.restoreDirect")}</span>
              </MoteHaloButton>
            ) : (
              <MoteHaloButton
                size="sm"
                variant="primary"
                data-testid="codex-revproxy-console-start"
                icon={busyAction === "start" ? <Loader2 size={12} className="animate-spin" /> : <Play size={12} />}
                disabled={busyAction === "start"}
                title={t("codex:revproxy.console.connectCodexTitle")}
                onClick={() => onRequestStart(true)}
              >
                <span className="max-[639px]:sr-only">{t("codex:revproxy.console.connectCodex")}</span>
              </MoteHaloButton>
            )}
            <ConsoleHeaderEndpointPill
              baseUrl={snapshot.baseUrl}
              apiKeyMasked={snapshot.config.apiKeyMasked}
              onCopyEndpoint={onCopyEndpoint}
              onCopyApiKey={onCopyApiKey}
            />
          </>
        )}
        {standalone ? (
          <ConsoleWindowControls onClose={onClose} />
        ) : (
          <button
            type="button"
            aria-label={t("codex:revproxy.console.closeConsoleAria")}
            onClick={onClose}
            className="motehalo-focus-ring inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <X size={16} />
          </button>
        )}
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
  useAppLocale();
  const { snapshot, busyAction, modalTab, setModalTab } = controller;
  const [collapsed, setCollapsed] = useTraceBool(K.codexRevproxySidebarCollapsed);
  const [, setPoolFilter] = useTraceString(K.codexRevproxyPoolFilter);
  const [, setGroup] = useTraceString(K.codexRevproxyPoolGroup);
  const [, setSearch] = useTraceString(K.codexRevproxyPoolSearch);
  const [, setFilters] = useTraceString(K.codexRevproxyFilters);

  const modalPresence = useRetainedPresence(!standalone && open ? true : null, "modal");

  if (!standalone && !modalPresence.present) return null;

  const header = (
    <ConsoleCustomHeader
      snapshot={snapshot}
      busyAction={busyAction}
      onClose={onClose}
      onRequestStart={onRequestStart}
      onStopProxy={() => void controller.stopProxy(true)}
      onCopyEndpoint={() => void controller.copyEndpoint()}
      onCopyApiKey={() => void controller.copyApiKey()}
      onService={onService}
      standalone={standalone}
    />
  );

  const openLogsWith = (q: Record<string, unknown>) => {
    setFilters(JSON.stringify(q));
    setModalTab("logs");
  };

  const content = (
    <div className="rp-console flex min-h-0 flex-1 flex-col">
      {!snapshot ? (
        <div className="flex h-48 items-center justify-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:revproxy.console.loadingState")}
        </div>
      ) : (
        <div className="rp-shell">
          <aside className="rp-rail" data-collapsed={collapsed ? "true" : "false"} aria-label={t("codex:revproxy.console.navAria")}>
            <nav className="rp-rail-list flex flex-col gap-1" aria-label={t("codex:revproxy.console.pagesAria")}>
              {RAIL_TABS.map((t) => {
                const active = modalTab === t.id;
                const badge =
                  t.id === "pool"
                    ? `${snapshot.poolQuota.healthyCount}/${snapshot.poolQuota.totalCount}`
                    : t.id === "logs" && snapshot.active.length > 0
                      ? String(snapshot.active.length)
                      : undefined;
                return (
                  <button
                    key={t.id}
                    type="button"
                    data-testid={`codex-revproxy-nav-${t.id}`}
                    aria-current={active ? "page" : undefined}
                    aria-pressed={active}
                    title={collapsed ? t.label : undefined}
                    onClick={() => setModalTab(t.id)}
                    className="rp-rail-item"
                  >
                    <span className="shrink-0">{t.icon}</span>
                    {!collapsed && <span className="truncate">{t.label}</span>}
                    {!collapsed && badge && (
                      <span
                        className="ml-auto rounded-full px-1.5 py-0.5 font-mono text-[10px]"
                        style={{
                          backgroundColor: active ? "var(--motehalo-surface)" : "var(--motehalo-surface-subtle)",
                          color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)",
                        }}
                      >
                        {badge}
                      </span>
                    )}
                  </button>
                );
              })}
            </nav>

            <div className="rp-rail-footer flex flex-col gap-1.5 pt-2" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
              {!collapsed && (
                <div className="px-2 text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  <div className="truncate font-mono">{snapshot.engine.version || (snapshot.engine.installed ? t("codex:revproxy.console.engineReady") : t("codex:revproxy.console.engineMissing"))}</div>
                  <div className="truncate">
                    {snapshot.config.options.quotaAware ? t("codex:revproxy.console.quotaAwareOn") : t("codex:revproxy.console.staticMode")}
                  </div>
                </div>
              )}
              <button
                type="button"
                aria-label={collapsed ? t("codex:revproxy.console.expandSidebar") : t("codex:revproxy.console.collapseSidebar")}
                title={collapsed ? t("codex:revproxy.console.expandSidebar") : t("codex:revproxy.console.collapseSidebar")}
                onClick={() => setCollapsed(!collapsed)}
                className="rp-rail-item"
              >
                {collapsed ? <PanelLeftOpen size={15} /> : <PanelLeftClose size={15} />}
                {!collapsed && <span>{t("codex:revproxy.console.collapseSidebar")}</span>}
              </button>
            </div>
          </aside>

          <div className="rp-canvas">
            {(snapshot.lastError || snapshot.meterError) && (
              <div
                className="max-h-20 shrink-0 overflow-y-auto break-words rounded-[10px] px-3 py-2 text-xs"
                style={{
                  backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 10%, var(--motehalo-surface))",
                  border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, transparent)",
                  color: "var(--motehalo-danger-text)",
                }}
              >
                {snapshot.lastError || t("codex:revproxy.console.meterError", { error: snapshot.meterError })}
              </div>
            )}

            {modalTab === "overview" && (
              <CodexRevProxyOverviewTab
                snapshot={snapshot}
                privacyMode={privacyMode}
                onGoPool={(filter) => {
                  setPoolFilter(filter);
                  setGroup("");
                  setSearch("");
                  setModalTab("pool");
                }}
                open={openLogsWith}
              />
            )}
            {modalTab === "pool" && (
              <CodexRevProxyPoolTab
                snapshot={snapshot}
                privacyMode={privacyMode}
                busy={busyAction !== null}
                onUpdateWhitelist={controller.updateWhitelist}
                onUpdateConfig={controller.updateConfig}
                onProbeAccount={controller.probeAccount}
                onRefresh={controller.refresh}
              />
            )}
            {modalTab === "routing" && (
              <CodexRevProxyRoutingTab
                snapshot={snapshot}
                busy={busyAction !== null}
                onUpdateConfig={controller.updateConfig}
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
            {modalTab === "analysis" && (
              <CodexRevProxyAnalysisTab
                snapshot={snapshot}
                privacyMode={privacyMode}
                open={openLogsWith}
              />
            )}
            {modalTab === "settings" && (
              <CodexRevProxyAccessTab
                snapshot={snapshot}
                privacyMode={privacyMode}
                controller={controller}
                onOpenOAuthBind={onOpenOAuthBind}
              />
            )}
          </div>
        </div>
      )}
    </div>
  );

  return standalone ? (
    <main className="rp-console flex h-screen flex-col overflow-hidden bg-[var(--motehalo-bg)]" data-testid="codex-revproxy-console-window">
      {header}
      {content}
    </main>
  ) : (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      size="lg"
      maxWidth="1180px"
      fixedHeight="min(90vh, 780px)"
      scrollable={false}
      bodyClassName="!p-0"
      testId="codex-revproxy-console-modal"
      title={t("codex:revproxy.console.title")}
      customHeader={header}
    >
      {content}
    </MoteHaloDialogFrame>
  );
};
