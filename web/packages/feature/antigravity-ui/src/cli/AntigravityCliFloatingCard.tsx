import "../locales/zh-CN";
import React from "react";
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Download,
  FolderOpen,
  Loader2,
  RefreshCw,
  Terminal,
  X,
} from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AgyCLIInstallStatus } from "../types";
import {
  useAgyCliController,
  useOptionalAgyCliController,
  type AgyCliController,
} from "./useAgyCliInstaller";

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes < 1024) return `${bytes} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb.toFixed(0)} KB`;
  const mb = kb / 1024;
  return `${mb.toFixed(1)} MB`;
}

function phaseLabel(status: AgyCLIInstallStatus): string {
  switch (status.phase) {
    case "checking":
      return t("antigravity:cli.phaseChecking");
    case "downloading":
      return status.targetVersion
        ? t("antigravity:cli.phaseDownloadingVersion", { version: status.targetVersion })
        : t("antigravity:cli.phaseDownloading");
    case "verifying":
      return t("antigravity:cli.phaseVerifying");
    case "installing":
      return t("antigravity:cli.phaseInstalling");
    default:
      return "";
  }
}

function friendlyErrorText(status: AgyCLIInstallStatus): string {
  if (status.errorDetail) return status.errorDetail;
  switch (status.error) {
    case "ANTIGRAVITY_CLI_MANIFEST_DOWNLOAD_FAILED":
    case "ANTIGRAVITY_CLI_DOWNLOAD_FAILED":
      return t("antigravity:cli.errDownload");
    case "ANTIGRAVITY_CLI_INSTALL_TIMEOUT":
      return t("antigravity:cli.errTimeout");
    case "ANTIGRAVITY_CLI_CHECKSUM_MISMATCH":
      return t("antigravity:cli.errChecksum");
    case "ANTIGRAVITY_CLI_PERMISSION_DENIED":
      return t("antigravity:cli.errPermission");
    case "ANTIGRAVITY_CLI_PROBE_FAILED":
      return t("antigravity:cli.errProbe");
    default:
      return status.error || t("antigravity:cli.errFallback");
  }
}

export interface AntigravityCliFloatingCardProps {
  readonly visible: boolean;
  readonly controller?: AgyCliController;
  readonly onPickManualPath: () => Promise<string | null>;
  readonly onSaveManualPath: (exePath: string) => Promise<void>;
  readonly onCopyText: (text: string, label: string) => Promise<void>;
  readonly onRefreshAfterInstall?: () => Promise<void>;
}

export const AntigravityCliFloatingCard: React.FC<AntigravityCliFloatingCardProps> = ({
  visible,
  controller,
  onPickManualPath,
  onSaveManualPath,
  onCopyText,
  onRefreshAfterInstall,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const ctxCtrl = useOptionalAgyCliController();
  const externalCtrl = controller ?? ctxCtrl;
  const internal = useAgyCliController(env, { enabled: !externalCtrl && visible });
  const ctrl = externalCtrl ?? internal;
  const { status, busy, justInstalled, dismissed } = ctrl;

  if (!visible || !status) return null;
  if (status.ready && !busy && !justInstalled) return null;
  if (dismissed && !busy && !justInstalled) return null;

  const isOutdated = status.state === "outdated";
  const failed = status.phase === "failed" && !busy && !status.ready;
  const pct =
    status.phase === "downloading" && status.totalBytes && status.totalBytes > 0
      ? Math.max(2, Math.min(99, Math.round((status.receivedBytes / status.totalBytes) * 100)))
      : status.phase === "verifying"
        ? 94
        : status.phase === "installing"
          ? 97
          : status.phase === "checking"
            ? 8
            : null;

  const handlePickManual = async () => {
    const picked = await onPickManualPath();
    if (!picked) return;
    await onSaveManualPath(picked);
    await ctrl.fetchStatus(true);
  };

  return (
    <aside
      data-testid="agy-cli-install-floating"
      role="status"
      aria-live="polite"
      className="motehalo-animate-panel pointer-events-auto flex w-[348px] max-w-[calc(100vw-32px)] flex-col gap-2.5 rounded-[13px] p-3.5 backdrop-blur-md"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: `1px solid ${failed ? "var(--motehalo-danger)" : justInstalled ? "var(--motehalo-success)" : "var(--motehalo-border-strong)"}`,
        boxShadow: "var(--motehalo-shadow-float)",
      }}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span
            className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
            style={{
              backgroundColor: justInstalled
                ? "var(--motehalo-success-soft)"
                : failed
                  ? "var(--motehalo-danger-soft)"
                  : "var(--motehalo-accent-soft)",
              color: justInstalled
                ? "var(--motehalo-success)"
                : failed
                  ? "var(--motehalo-danger)"
                  : "var(--motehalo-accent)",
            }}
          >
            {justInstalled ? (
              <CheckCircle2 size={15} />
            ) : failed ? (
              <AlertTriangle size={15} />
            ) : busy ? (
              <Loader2 size={15} className="animate-spin" />
            ) : (
              <Terminal size={15} />
            )}
          </span>
          <div className="min-w-0">
            <div
              className="truncate text-xs font-semibold"
              style={{ color: "var(--motehalo-text-primary)" }}
            >
              {justInstalled
                ? t("antigravity:cli.titleReady", { version: status.installedVersion ? `v${status.installedVersion} ` : "" })
                : isOutdated
                  ? t("antigravity:cli.titleOutdated", { installed: status.installedVersion || "?", min: status.minimumVersion })
                  : t("antigravity:cli.titleMissing")}
            </div>
            <div className="text-[11px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {justInstalled
                ? t("antigravity:cli.descReady")
                : failed
                  ? friendlyErrorText(status)
                  : t("antigravity:cli.descDefault")}
            </div>
          </div>
        </div>
        {!busy && (
          <button
            type="button"
            data-testid="agy-cli-floating-dismiss"
            aria-label={t("antigravity:cli.dismissAria")}
            onClick={() => ctrl.dismiss()}
            className="shrink-0 rounded p-0.5 cursor-pointer hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            <X size={13} />
          </button>
        )}
      </div>

      {busy && (
        <div className="flex flex-col gap-1">
          <div className="flex items-center justify-between gap-2 text-[11px]">
            <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
              {phaseLabel(status)}
            </span>
            <span
              className="shrink-0 font-mono tabular-nums"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              {status.phase === "downloading" && status.totalBytes
                ? `${formatBytes(status.receivedBytes)} / ${formatBytes(status.totalBytes)}`
                : status.receivedBytes > 0
                  ? formatBytes(status.receivedBytes)
                  : pct !== null
                    ? `${pct}%`
                    : "..."}
            </span>
          </div>
          <MoteHaloProgressBar percent={pct ?? 18} tone="accent" height={4} />
        </div>
      )}

      <div className="flex flex-wrap items-center justify-end gap-1.5">
        {justInstalled ? (
          onRefreshAfterInstall && (
            <MoteHaloButton
              size="sm"
              variant="primary"
              icon={<RefreshCw size={12} />}
              onClick={() => {
                ctrl.clearJustInstalled();
                void onRefreshAfterInstall();
              }}
            >
              {t("antigravity:cli.refreshNow")}
            </MoteHaloButton>
          )
        ) : busy ? (
          <MoteHaloButton
            size="sm"
            variant="secondary"
            data-testid="agy-cli-cancel-btn"
            onClick={() => void ctrl.cancelInstall()}
          >
            {t("antigravity:cli.cancelInstall")}
          </MoteHaloButton>
        ) : (
          <>
            {failed && (
              <>
                {status.installCommand && (
                  <MoteHaloButton
                    size="sm"
                    variant="ghost"
                    icon={<Copy size={12} />}
                    onClick={() => void onCopyText(status.installCommand!, t("antigravity:cli.officialCmdLabel"))}
                  >
                    {t("antigravity:cli.copyCmd")}
                  </MoteHaloButton>
                )}
                <MoteHaloButton
                  size="sm"
                  variant="ghost"
                  icon={<RefreshCw size={12} />}
                  onClick={() => void ctrl.fetchStatus(true)}
                >
                  {t("antigravity:cli.recheck")}
                </MoteHaloButton>
              </>
            )}
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={<FolderOpen size={12} />}
              onClick={() => void handlePickManual()}
            >
              {t("antigravity:cli.pickManual")}
            </MoteHaloButton>
            {status.supported && (
              <MoteHaloButton
                size="sm"
                variant="primary"
                data-testid="agy-cli-install-btn"
                icon={<Download size={12} />}
                onClick={() => void ctrl.startInstall()}
              >
                {t(failed ? "antigravity:cli.retryInstall" : isOutdated ? "antigravity:cli.upgradeNow" : "antigravity:cli.installNow")}
              </MoteHaloButton>
            )}
          </>
        )}
      </div>
    </aside>
  );
};
