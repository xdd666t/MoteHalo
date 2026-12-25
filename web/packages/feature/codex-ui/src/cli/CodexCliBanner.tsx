import "../locales/zh-CN";
import React from "react";
import {
  AlertTriangle,
  ArrowUpCircle,
  CheckCircle2,
  Download,
  Loader2,
  RefreshCw,
  ShieldCheck,
} from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { CodexCLIStatus } from "../types";

export function isCliInstallBusy(st: CodexCLIStatus | null): boolean {
  if (!st) return false;
  if (st.installing) return true;
  return (
    st.installPhase === "checking" ||
    st.installPhase === "downloading" ||
    st.installPhase === "verifying" ||
    st.installPhase === "installing"
  );
}

export function isCliReadyAndCompatible(st: CodexCLIStatus | null): boolean {
  if (!st || !st.available) return false;
  return st.compatible !== false;
}

function formatMB(bytes?: number): string {
  if (!bytes || bytes <= 0) return "0 MB";
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function calcInstallPercent(st: CodexCLIStatus | null): number {
  if (!st) return 0;
  switch (st.installPhase) {
    case "checking":
      return 8;
    case "downloading":
      if (st.totalBytes && st.totalBytes > 0) {
        return Math.min(
          90,
          Math.max(10, Math.round(((st.receivedBytes ?? 0) * 80) / st.totalBytes) + 10),
        );
      }
      return 30;
    case "verifying":
      return 92;
    case "installing":
      return 96;
    case "installed":
      return 100;
    default:
      return 0;
  }
}

export interface CodexCliBannerProps {
  readonly testIdPrefix: string;
  readonly checkingCli: boolean;
  readonly checkingUpdate?: boolean;
  readonly cliStatus: CodexCLIStatus | null;
  readonly readyTitle: string;
  readonly readyHint: string;
  readonly onProbeCli: () => void;
  readonly onInstallCli: () => void;
  readonly onCancelInstallCli: () => void;
  readonly onCheckUpdate?: () => void;
}

export const CodexCliBanner: React.FC<CodexCliBannerProps> = ({
  testIdPrefix,
  checkingCli,
  checkingUpdate = false,
  cliStatus,
  readyTitle,
  readyHint,
  onProbeCli,
  onInstallCli,
  onCancelInstallCli,
  onCheckUpdate,
}) => {
  useAppLocale();
  const cliInstalling = isCliInstallBusy(cliStatus);
  const available = Boolean(cliStatus?.available);
  const compatible = isCliReadyAndCompatible(cliStatus);

  if (cliInstalling && cliStatus) {
    const verb = available ? t("codex:cli.verbUpgrade") : t("codex:cli.verbInstall");
    return (
      <div
        data-testid={`${testIdPrefix}-cli-installing`}
        className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2 text-[11px]"
        style={{
          backgroundColor: "var(--motehalo-accent-soft)",
          border: "1px solid var(--motehalo-border)",
          color: "var(--motehalo-text-primary)",
        }}
      >
        <div className="flex items-center justify-between gap-2">
          <span className="flex min-w-0 items-center gap-1.5 font-medium">
            <Loader2 size={12} className="shrink-0 animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            <span className="truncate">
              {cliStatus.installPhase === "downloading"
                ? t("codex:cli.downloading", {
                    version: cliStatus.targetVersion ? ` v${cliStatus.targetVersion}` : "",
                    received: formatMB(cliStatus.receivedBytes),
                    total: cliStatus.totalBytes ? ` / ${formatMB(cliStatus.totalBytes)}` : "",
                  })
                : cliStatus.message || t("codex:cli.workingFallback", { verb })}
            </span>
          </span>
          <button
            type="button"
            data-testid={`${testIdPrefix}-cancel-install-btn`}
            onClick={onCancelInstallCli}
            className="shrink-0 cursor-pointer font-semibold underline"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {t("codex:cli.cancelAction", { verb })}
          </button>
        </div>
        <MoteHaloProgressBar percent={calcInstallPercent(cliStatus)} tone="accent" height={4} />
      </div>
    );
  }

  if (!checkingCli && cliStatus !== null && (!available || !compatible)) {
    const isIncompatible = available && !compatible;
    const actionLabel =
      cliStatus.installPhase === "failed"
        ? isIncompatible
          ? t("codex:cli.retryUpgrade")
          : t("codex:cli.retryInstall")
        : isIncompatible
          ? t("codex:cli.oneClickUpgrade")
          : t("codex:cli.oneClickInstall");
    const headline =
      cliStatus.installPhase === "failed" && cliStatus.installError
        ? t("codex:cli.actionFailed", {
            verb: isIncompatible ? t("codex:cli.verbUpgrade") : t("codex:cli.verbInstall"),
            error: cliStatus.installError,
          })
        : isIncompatible
          ? cliStatus.compatReason ||
            t("codex:cli.incompatibleFallback", {
              version: cliStatus.version ? ` v${cliStatus.version}` : "",
            })
          : cliStatus.message || t("codex:cli.missingFallback");

    return (
      <div
        data-testid={`${testIdPrefix}-cli-missing`}
        className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-[11px]"
        style={{
          backgroundColor: "var(--motehalo-warning-soft)",
          border: "1px solid var(--motehalo-border)",
          color: "var(--motehalo-warning-text)",
        }}
      >
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex items-center gap-1.5 font-medium">
            <AlertTriangle size={13} className="shrink-0" />
            <span className="truncate">{headline}</span>
          </span>
          <span className="pl-5 text-[10px] opacity-90">
            {isIncompatible
              ? t("codex:cli.upgradeDesc")
              : t("codex:cli.installDesc")}
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <MoteHaloButton
            size="sm"
            variant="primary"
            data-testid={`${testIdPrefix}-install-cli-btn`}
            icon={isIncompatible ? <ArrowUpCircle size={12} /> : <Download size={12} />}
            onClick={onInstallCli}
          >
            {actionLabel}
          </MoteHaloButton>
          <button
            type="button"
            onClick={onProbeCli}
            className="inline-flex cursor-pointer items-center gap-1 font-semibold underline"
          >
            <RefreshCw size={11} />
            {t("codex:cli.recheck")}
          </button>
        </div>
      </div>
    );
  }

  // CLI 已就绪且协议兼容：保持安静克制，零打扰，仅在右侧提供低调的手动检查/升级入口。
  return (
    <div
      data-testid={`${testIdPrefix}-cli-ready`}
      className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-[11px]"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex min-w-0 items-center gap-2">
        {checkingCli ? (
          <Loader2 size={13} className="shrink-0 animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
        ) : (
          <ShieldCheck size={14} className="shrink-0" style={{ color: "var(--motehalo-success)" }} />
        )}
        <span className="truncate font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
          {readyTitle}
        </span>
        {compatible && (
          <MoteHaloBadge tone="success">
            <span className="inline-flex items-center gap-1">
              <CheckCircle2 size={10} />
              {cliStatus?.version ? `CLI v${cliStatus.version}` : t("codex:cli.readyBadge")}
            </span>
          </MoteHaloBadge>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2.5 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span className="hidden sm:inline">{readyHint}</span>
        {compatible && cliStatus?.updateAvailable && cliStatus.latestVersion ? (
          <button
            type="button"
            data-testid={`${testIdPrefix}-upgrade-cli-btn`}
            onClick={onInstallCli}
            className="inline-flex cursor-pointer items-center gap-1 font-medium underline"
            style={{ color: "var(--motehalo-accent-text)" }}
          >
            <ArrowUpCircle size={11} />
            {t("codex:cli.upgradeTo", { version: cliStatus.latestVersion })}
          </button>
        ) : compatible && onCheckUpdate ? (
          <button
            type="button"
            disabled={checkingUpdate}
            data-testid={`${testIdPrefix}-check-update-btn`}
            onClick={onCheckUpdate}
            className="inline-flex cursor-pointer items-center gap-1 hover:underline disabled:opacity-50"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            <RefreshCw size={10} className={checkingUpdate ? "animate-spin" : ""} />
            {checkingUpdate ? t("codex:cli.checking") : t("codex:cli.checkUpdate")}
          </button>
        ) : null}
      </div>
    </div>
  );
};
