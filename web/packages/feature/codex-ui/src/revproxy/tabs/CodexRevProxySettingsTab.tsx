import "../../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { Copy, Download, KeyRound, Loader2, RefreshCw, RotateCcw, Server, Terminal, Trash2 } from "lucide-react";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloInput,
  MoteHaloProgressBar,
  MoteHaloSwitch,
  showMoteHaloToast,
} from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { CodexOAuthBindingRow } from "../../components/CodexOAuthBindingPicker";
import type { RevProxyConfigPatch } from "../useCodexRevProxy";
import type { CodexRevProxyEngineInfo, CodexRevProxySnapshot } from "../types";

export interface CodexRevProxySettingsTabProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode?: boolean;
  readonly busyAction: string | null;
  readonly onUpdateConfig: (patch: RevProxyConfigPatch) => Promise<void>;
  readonly onOpenOAuthBind: () => void;
  readonly onQuickRebindOAuth?: (accountId: string) => Promise<unknown>;
  readonly onCheckEngine: () => Promise<unknown>;
  readonly onDownloadEngine: () => Promise<unknown>;
  readonly onUninstallEngine: () => Promise<unknown>;
  readonly onCopyEndpoint: () => Promise<void>;
  readonly onCopyApiKey: () => Promise<void>;
}

const UninstallEngineConfirmModal: React.FC<{
  readonly open: boolean;
  readonly runningOrActive: boolean;
  readonly engine: CodexRevProxyEngineInfo;
  readonly busy: boolean;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
}> = ({ open, runningOrActive, engine, busy, onCancel, onConfirm }) => {
  useAppLocale();
  const isCustom = engine.source === "custom";
  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={busy ? () => {} : onCancel}
      tier="confirm"
      size="sm"
      maxWidth="440px"
      testId="codex-revproxy-uninstall-modal"
      title={t("codex:revproxy.tabs.settings.uninstallTitle")}
      subtitle={isCustom ? t("codex:revproxy.tabs.settings.uninstallCustomSub") : t("codex:revproxy.tabs.settings.uninstallManagedSub")}
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{
            backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 14%, transparent)",
            color: "var(--motehalo-danger-text)",
          }}
        >
          <Trash2 size={17} />
        </span>
      }
      footer={
        <div className="flex items-center justify-end gap-2">
          <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={onCancel}>
            {t("codex:revproxy.tabs.settings.cancel")}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="danger"
            data-testid="codex-revproxy-uninstall-confirm"
            disabled={busy}
            icon={busy ? <Loader2 size={12} className="animate-spin" /> : <Trash2 size={12} />}
            onClick={onConfirm}
          >
            {busy ? t("codex:revproxy.tabs.settings.uninstalling") : t("codex:revproxy.tabs.settings.uninstallConfirm")}
          </MoteHaloButton>
        </div>
      }
    >
      <div className="flex flex-col gap-2.5 text-xs leading-relaxed" style={{ color: "var(--motehalo-text-secondary)" }}>
        {runningOrActive && (
          <div
            className="rounded-[10px] px-3 py-2"
            style={{
              backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 10%, var(--motehalo-surface))",
              border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, transparent)",
              color: "var(--motehalo-danger-text)",
            }}
          >
            {t("codex:revproxy.tabs.settings.uninstallActiveWarn")}
          </div>
        )}
        <p>
          {isCustom
            ? t("codex:revproxy.tabs.settings.uninstallCustomDesc")
            : t("codex:revproxy.tabs.settings.uninstallManagedDesc")}
        </p>
        <p className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:revproxy.tabs.settings.uninstallKeepNote")}
        </p>
      </div>
    </MoteHaloDialogFrame>
  );
};

export const CodexRevProxySettingsTab: React.FC<CodexRevProxySettingsTabProps> = ({
  snapshot,
  privacyMode = false,
  busyAction,
  onUpdateConfig,
  onOpenOAuthBind,
  onQuickRebindOAuth,
  onCheckEngine,
  onDownloadEngine,
  onUninstallEngine,
  onCopyEndpoint,
  onCopyApiKey,
}) => {
  useAppLocale();
  const { config, engine } = snapshot;
  const processLogs = Array.isArray(snapshot.recentProcessLogs) ? snapshot.recentProcessLogs : [];
  // @ephemeral-state: 表单草稿输入与卸载二次确认弹窗开关，禁止持久化
  const [portText, setPortText] = useState(String(config.port));
  const [binaryDraft, setBinaryDraft] = useState(config.customBinaryPath ?? "");
  const [confirmUninstallOpen, setConfirmUninstallOpen] = useState(false);

  useEffect(() => {
    setPortText(String(config.port));
    setBinaryDraft(config.customBinaryPath ?? "");
  }, [config.port, config.customBinaryPath]);

  const handleSavePort = () => {
    const parsed = Number.parseInt(portText, 10);
    if (!Number.isFinite(parsed) || parsed < 1024 || parsed > 65535) {
      showMoteHaloToast(t("codex:revproxy.tabs.settings.portInvalid"));
      return;
    }
    void onUpdateConfig({ port: parsed });
  };

  const handleCopyEnvSnippet = () => {
    const snippet = `OPENAI_BASE_URL=${snapshot.baseUrl}`;
    void navigator.clipboard?.writeText(snippet).catch(() => {});
    showMoteHaloToast(t("codex:revproxy.tabs.settings.envCopied"));
  };

  const handleConfirmUninstall = async () => {
    const res = await onUninstallEngine();
    if (res) {
      setConfirmUninstallOpen(false);
    }
  };

  return (
    <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2" data-testid="codex-revproxy-tab-settings">
      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between">
          <span
            className="inline-flex items-center gap-1.5 text-xs font-semibold"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            <Server size={13} className="text-accent-ink" />
            {t("codex:revproxy.tabs.settings.gatewayTitle")}
          </span>
          <MoteHaloBadge tone="success">{t("codex:revproxy.tabs.settings.loopbackOnly")}</MoteHaloBadge>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codex:revproxy.tabs.settings.portLabel")}
          </span>
          <div className="flex items-center gap-2">
            <MoteHaloInput type="number" value={portText} onChange={(e) => setPortText(e.target.value)} className="font-mono" />
            <MoteHaloButton
              size="sm"
              variant="secondary"
              disabled={busyAction !== null || portText === String(config.port)}
              onClick={handleSavePort}
            >
              {t("codex:revproxy.tabs.settings.savePort")}
            </MoteHaloButton>
          </div>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codex:revproxy.tabs.settings.oauthLabel")}
          </span>
          <CodexOAuthBindingRow
            boundEmail={snapshot.boundOAuth?.email}
            status={
              !snapshot.boundOAuth
                ? "unbound"
                : snapshot.boundOAuth.status === "missing"
                  ? "missing"
                  : snapshot.boundOAuth.status === "warning" || snapshot.boundOAuth.status === "expiring"
                    ? "warning"
                    : "healthy"
            }
            statusDetail={snapshot.boundOAuth?.statusDetail}
            privacyMode={privacyMode}
            busy={busyAction === "bindOAuth"}
            testId="codex-revproxy-settings-oauth-row"
            buttonTestId="codex-revproxy-settings-oauth-bind-btn"
            onBindClick={onOpenOAuthBind}
          />
          {snapshot.boundOAuth &&
            snapshot.boundOAuth.status !== "healthy" &&
            snapshot.boundOAuth.suggestedAccountId &&
            onQuickRebindOAuth && (
              <div className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-[11px]" style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning-text)" }}>
                <span className="truncate">{snapshot.boundOAuth.statusDetail || t("codex:revproxy.tabs.settings.oauthRiskFallback")}</span>
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  disabled={busyAction !== null}
                  onClick={() => void onQuickRebindOAuth(snapshot.boundOAuth!.suggestedAccountId!)}
                >
                  {t("codex:revproxy.tabs.settings.quickRebind")}
                </MoteHaloButton>
              </div>
            )}
        </div>

        <div
          className="flex flex-col gap-2 rounded-[10px] p-2.5"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center justify-between gap-2 text-[11px]">
            <span className="inline-flex items-center gap-1 font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              <KeyRound size={12} />
              {t("codex:revproxy.tabs.settings.localKeyTitle")}
            </span>
            <code className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-primary)" }}>
              {config.apiKeyMasked}
            </code>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <MoteHaloButton size="sm" variant="secondary" icon={<Copy size={11} />} onClick={() => void onCopyEndpoint()}>
              {t("codex:revproxy.tabs.settings.copyEndpoint")}
            </MoteHaloButton>
            <MoteHaloButton size="sm" variant="secondary" icon={<KeyRound size={11} />} onClick={() => void onCopyApiKey()}>
              {t("codex:revproxy.tabs.settings.copyKey")}
            </MoteHaloButton>
            <MoteHaloButton size="sm" variant="secondary" icon={<Terminal size={11} />} onClick={handleCopyEnvSnippet}>
              {t("codex:revproxy.tabs.settings.copyEnv")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={<RotateCcw size={11} />}
              disabled={busyAction !== null}
              onClick={() => void onUpdateConfig({ regenerateApiKey: true })}
            >
              {t("codex:revproxy.tabs.settings.rotateKey")}
            </MoteHaloButton>
          </div>
        </div>

        <div className="flex flex-col gap-2 pt-1">
          <div className="flex items-center justify-between gap-2 text-xs">
            <div>
              <div className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("codex:revproxy.tabs.settings.autoRestartTitle")}
              </div>
              <div className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("codex:revproxy.tabs.settings.autoRestartHint")}
              </div>
            </div>
            <MoteHaloSwitch
              checked={config.autoRestartCodex}
              ariaLabel={t("codex:revproxy.tabs.settings.autoRestartAria")}
              onChange={(v) => void onUpdateConfig({ autoRestartCodex: v })}
            />
          </div>
          <div className="flex items-center justify-between gap-2 text-xs">
            <div>
              <div className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("codex:revproxy.tabs.settings.syncWslTitle")}
              </div>
              <div className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("codex:revproxy.tabs.settings.syncWslHint")}
              </div>
            </div>
            <MoteHaloSwitch
              checked={config.syncWsl}
              ariaLabel={t("codex:revproxy.tabs.settings.syncWslAria")}
              onChange={(v) => void onUpdateConfig({ syncWsl: v })}
            />
          </div>
        </div>
      </div>

      <div
        className="flex flex-col gap-3 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between">
          <span
            className="inline-flex items-center gap-1.5 text-xs font-semibold"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            <Download size={13} style={{ color: "var(--motehalo-accent-text)" }} />
            {t("codex:revproxy.tabs.settings.engineTitle")}
          </span>
          <MoteHaloBadge tone={engine.installed ? "success" : "warning"}>
            {engine.installed ? engine.version || t("codex:revproxy.tabs.settings.engineReady") : t("codex:revproxy.tabs.settings.engineMissing")}
          </MoteHaloBadge>
        </div>

        <div className="flex flex-col gap-1 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          <div>{t("codex:revproxy.tabs.settings.engineSource")}</div>
          {engine.latestVersion && <div>{t("codex:revproxy.tabs.settings.engineLatest", { version: engine.latestVersion })}</div>}
          {engine.binaryPath && (
            <div
              className="truncate font-mono text-[10.5px]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
              title={engine.binaryPath}
            >
              {t("codex:revproxy.tabs.settings.enginePath", { path: engine.binaryPath })}
            </div>
          )}
        </div>

        {engine.downloading && (
          <div
            className="flex flex-col gap-1.5 rounded-[10px] p-2.5"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex items-center justify-between text-[11px]">
              <span style={{ color: "var(--motehalo-text-primary)" }}>{engine.downloadStage || t("codex:revproxy.tabs.settings.downloading")}</span>
              <span className="font-mono font-semibold">{engine.downloadPercent}%</span>
            </div>
            <MoteHaloProgressBar percent={engine.downloadPercent} tone="accent" height={4} />
          </div>
        )}

        {engine.downloadError && (
          <div
            className="rounded-[9px] px-2.5 py-2 text-[11px]"
            style={{
              backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 10%, var(--motehalo-surface))",
              color: "var(--motehalo-danger-text)",
              border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, transparent)",
            }}
          >
            {engine.downloadError}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <MoteHaloButton
            size="sm"
            variant="primary"
            icon={
              engine.downloading || busyAction === "downloadEngine" ? (
                <Loader2 size={12} className="animate-spin" />
              ) : (
                <Download size={12} />
              )
            }
            disabled={engine.downloading || busyAction !== null}
            onClick={() => void onDownloadEngine()}
          >
            {engine.installed ? (engine.updateAvailable ? t("codex:revproxy.tabs.settings.engineUpgrade") : t("codex:revproxy.tabs.settings.engineRedownload")) : t("codex:revproxy.tabs.settings.engineDownload")}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={busyAction === "checkEngine" ? <Loader2 size={12} className="animate-spin" /> : <RefreshCw size={12} />}
            disabled={engine.downloading || busyAction === "checkEngine"}
            onClick={() => void onCheckEngine()}
          >
            {t("codex:revproxy.tabs.settings.checkUpdate")}
          </MoteHaloButton>
          {engine.installed && (
            <MoteHaloButton
              size="sm"
              variant="danger"
              data-testid="codex-revproxy-uninstall-engine"
              icon={busyAction === "uninstallEngine" ? <Loader2 size={12} className="animate-spin" /> : <Trash2 size={12} />}
              disabled={engine.downloading || busyAction !== null}
              onClick={() => setConfirmUninstallOpen(true)}
            >
              {t("codex:revproxy.tabs.settings.uninstallBtn")}
            </MoteHaloButton>
          )}
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codex:revproxy.tabs.settings.customBinaryLabel")}
          </span>
          <div className="flex items-center gap-2">
            <MoteHaloInput
              value={binaryDraft}
              placeholder={t("codex:revproxy.tabs.settings.customBinaryPlaceholder")}
              onChange={(e) => setBinaryDraft(e.target.value)}
              className="font-mono text-[11px]"
            />
            <MoteHaloButton
              size="sm"
              variant="secondary"
              disabled={busyAction !== null || binaryDraft.trim() === (config.customBinaryPath ?? "")}
              onClick={() => void onUpdateConfig({ customBinaryPath: binaryDraft.trim() })}
            >
              {t("codex:revproxy.tabs.settings.apply")}
            </MoteHaloButton>
          </div>
        </div>

        <div className="flex min-h-0 flex-1 flex-col gap-1">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codex:revproxy.tabs.settings.logsTitle")}
          </span>
          <div
            className="max-h-[120px] overflow-y-auto rounded-[9px] p-2 font-mono text-[10px] leading-relaxed"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              border: "1px solid var(--motehalo-border)",
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            {processLogs.length > 0 ? processLogs.slice(-15).join("\n") : t("codex:revproxy.tabs.settings.logsEmpty")}
          </div>
        </div>
      </div>

      <UninstallEngineConfirmModal
        open={confirmUninstallOpen}
        runningOrActive={snapshot.running || snapshot.activeMode}
        engine={engine}
        busy={busyAction === "uninstallEngine"}
        onCancel={() => setConfirmUninstallOpen(false)}
        onConfirm={() => void handleConfirmUninstall()}
      />
    </div>
  );
};
