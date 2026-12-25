import "../locales/zh-CN";
import React from "react";
import { AlertTriangle, Download, Loader2 } from "lucide-react";
import { MoteHaloButton, MoteHaloDialogFrame, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { CodexRevProxyEngineInfo } from "./types";

export interface CodexRevProxyInstallModalProps {
  readonly open: boolean;
  readonly engine: CodexRevProxyEngineInfo | null;
  readonly busy: boolean;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
  readonly onManualConfig: () => void;
}

export const CodexRevProxyInstallModal: React.FC<CodexRevProxyInstallModalProps> = ({
  open,
  engine,
  busy,
  onCancel,
  onConfirm,
  onManualConfig,
}) => {
  useAppLocale();
  const downloading = Boolean(engine?.downloading) || busy;
  const pct = engine?.downloadPercent ?? 0;
  const errMsg = !downloading ? engine?.downloadError : undefined;

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onCancel}
      tier="confirm"
      size="sm"
      maxWidth="460px"
      testId="codex-revproxy-install-modal"
      title={t("codex:revproxy.install.title")}
      subtitle={t("codex:revproxy.install.subtitle")}
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning-text)" }}
        >
          <Download size={17} />
        </span>
      }
      footer={
        <div className="flex items-center justify-between gap-2">
          <MoteHaloButton size="sm" variant="ghost" disabled={downloading} onClick={onManualConfig}>
            {t("codex:revproxy.install.manualPath")}
          </MoteHaloButton>
          <div className="flex items-center gap-2">
            <MoteHaloButton size="sm" variant="secondary" onClick={onCancel}>
              {downloading ? t("codex:revproxy.install.keepBackground") : t("codex:revproxy.install.skipInstall")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              data-testid="codex-revproxy-install-confirm"
              disabled={downloading}
              icon={downloading ? <Loader2 size={12} className="animate-spin" /> : <Download size={12} />}
              onClick={onConfirm}
            >
              {downloading
                ? pct > 0
                  ? t("codex:revproxy.install.installingPct", { pct })
                  : t("codex:revproxy.install.installing")
                : errMsg
                  ? t("codex:revproxy.install.retry")
                  : t("codex:revproxy.install.confirm")}
            </MoteHaloButton>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-3 text-xs leading-relaxed">
        <div
          className="rounded-[12px] p-3"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
            color: "var(--motehalo-text-secondary)",
          }}
        >
          <div>
            {t("codex:revproxy.install.descPre")}<code className="font-mono">CLIProxyAPI</code>{t("codex:revproxy.install.descMid")}{" "}
            <code className="font-mono">router-for-me/CLIProxyAPI</code>{t("codex:revproxy.install.descPost")}
          </div>
          <div className="mt-1.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:revproxy.install.descHint")}
          </div>
        </div>

        {downloading && (
          <div
            className="flex flex-col gap-1.5 rounded-[10px] p-2.5"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
          >
            <div className="flex items-center justify-between text-[11px]">
              <span className="truncate" style={{ color: "var(--motehalo-text-primary)" }}>
                {engine?.downloadStage || t("codex:revproxy.install.stageFallback")}
              </span>
              <span className="shrink-0 font-mono font-semibold tabular-nums">{pct}%</span>
            </div>
            <MoteHaloProgressBar percent={pct} tone="accent" height={5} />
          </div>
        )}

        {errMsg && (
          <div
            className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px]"
            style={{
              backgroundColor: "color-mix(in srgb, var(--motehalo-danger) 10%, var(--motehalo-surface))",
              border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, transparent)",
              color: "var(--motehalo-danger-text)",
            }}
          >
            <AlertTriangle size={14} className="mt-0.5 shrink-0" />
            <span>{errMsg}</span>
          </div>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
