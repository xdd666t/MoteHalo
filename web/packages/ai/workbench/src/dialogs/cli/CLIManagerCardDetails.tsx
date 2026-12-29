import React from "react";
import {
  ArrowRight,
  Copy,
  ExternalLink,
  FolderOpen,
  RotateCcw,
  Terminal,
} from "lucide-react";
import type { CLIStatusItem } from "@motehalo/ai-sdk";
import { MoteHaloButton, MoteHaloIconButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { formatCheckTime } from "./cliManagerHelpers";

export const VersionTransitionPill: React.FC<{ readonly item: CLIStatusItem }> = ({ item }) => {
  useAppLocale();
  const hasVer = Boolean(item.available && item.version);
  const hasLatest = Boolean(item.latestVersion);
  if (hasVer && item.updateAvailable && hasLatest) {
    return (
      <div className="inline-flex items-center gap-1.5 font-mono text-[12px] font-semibold tabular-nums">
        <span
          className="rounded-md px-2 py-0.5"
          style={{
            backgroundColor: "var(--motehalo-surface)",
            color: "var(--motehalo-text-secondary)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          v{item.version}
        </span>
        <ArrowRight size={12} style={{ color: "var(--motehalo-accent-text)" }} />
        <span
          className="rounded-md px-2 py-0.5"
          style={{
            backgroundColor: "var(--motehalo-accent-soft)",
            color: "var(--motehalo-accent-text)",
            border: "1px solid color-mix(in srgb, var(--motehalo-accent) 45%, transparent)",
          }}
        >
          v{item.latestVersion}
        </span>
      </div>
    );
  }
  if (hasVer) {
    return (
      <span
        className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[12px] font-semibold tabular-nums"
        style={{
          backgroundColor: "var(--motehalo-surface)",
          color: "var(--motehalo-text-primary)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        v{item.version}
      </span>
    );
  }
  return (
    <div className="inline-flex items-center gap-1.5 font-mono text-[11px] font-medium tabular-nums">
      <span style={{ color: "var(--motehalo-warning-text)" }}>{t("aiWorkbench:cliManager.versionMissing")}</span>
      {hasLatest && (
        <span
          className="rounded-md px-1.5 py-0.5 text-[10px]"
          style={{
            backgroundColor: "var(--motehalo-accent-soft)",
            color: "var(--motehalo-accent-text)",
          }}
        >
          {t("aiWorkbench:cliManager.latestTag", { version: item.latestVersion! })}
        </span>
      )}
    </div>
  );
};

const DetailRow: React.FC<{ readonly label: string; readonly children: React.ReactNode }> = ({ label, children }) => (
  <div className="flex flex-col gap-1 sm:flex-row sm:items-center sm:gap-2.5">
    <span className="w-[88px] shrink-0 whitespace-nowrap text-[11px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
      {label}
    </span>
    {children}
  </div>
);

export const CLIManagerCardDetails: React.FC<{
  readonly item: CLIStatusItem;
  readonly expanded: boolean;
  readonly onCopyText: (text: string, label: string) => void;
  readonly onOpenDir: (path: string) => void;
  readonly onOpenRelease: (url: string) => void;
  readonly onPickCustomPath: () => void;
  readonly onResetCustomPath: () => void;
}> = ({
  item,
  expanded,
  onCopyText,
  onOpenDir,
  onOpenRelease,
  onPickCustomPath,
  onResetCustomPath,
}) => {
  useAppLocale();
  const checkedTime = formatCheckTime(item.checkedAtMs);
  const commandText = item.upgradeCommand || item.installCommand || "";

  return (
    <div
      className="grid transition-[grid-template-rows,opacity] duration-200 ease-out"
      style={{
        gridTemplateRows: expanded ? "1fr" : "0fr",
        opacity: expanded ? 1 : 0,
      }}
      aria-hidden={!expanded}
    >
      <div className="overflow-hidden" style={{ visibility: expanded ? "visible" : "hidden" }}>
        <div
          data-testid={`cli-details-${item.id}`}
          className="mt-3 flex flex-col gap-2.5 border-t pt-3 text-[11px]"
          style={{ borderColor: "var(--motehalo-border)" }}
        >
          <DetailRow label={t("aiWorkbench:cliManager.detailPath")}>
            <div className="flex min-w-0 flex-1 items-center gap-1.5">
              <code
                className="min-w-0 flex-1 truncate rounded-md px-2 py-1 font-mono text-[11px] select-text"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  color: item.binaryPath ? "var(--motehalo-text-primary)" : "var(--motehalo-text-tertiary)",
                  border: "1px solid var(--motehalo-border)",
                }}
                title={item.binaryPath || undefined}
              >
                {item.binaryPath || t("aiWorkbench:cliManager.notInstalledPath")}
              </code>
              {item.binaryPath && (
                <>
                  <MoteHaloIconButton
                    size="sm"
                    variant="subtle"
                    title={t("aiWorkbench:cliManager.copyPath")}
                    aria-label={t("aiWorkbench:cliManager.copyPath")}
                    data-testid={`cli-copy-path-${item.id}`}
                    style={{
                      backgroundColor: "var(--motehalo-surface)",
                      border: "1px solid var(--motehalo-border)",
                    }}
                    onClick={() => onCopyText(item.binaryPath!, t("aiWorkbench:cliManager.pathLabel"))}
                  >
                    <Copy size={12} />
                  </MoteHaloIconButton>
                  <MoteHaloIconButton
                    size="sm"
                    variant="subtle"
                    title={t("aiWorkbench:cliManager.openDir")}
                    aria-label={t("aiWorkbench:cliManager.openDir")}
                    data-testid={`cli-open-dir-${item.id}`}
                    style={{
                      backgroundColor: "var(--motehalo-surface)",
                      border: "1px solid var(--motehalo-border)",
                    }}
                    onClick={() => onOpenDir(item.binaryPath!)}
                  >
                    <FolderOpen size={12} />
                  </MoteHaloIconButton>
                </>
              )}
            </div>
          </DetailRow>

          {commandText && (
            <DetailRow label={t("aiWorkbench:cliManager.detailCommand")}>
              <div className="flex min-w-0 flex-1 items-center gap-1.5">
                <code
                  className="flex min-w-0 flex-1 items-center gap-1.5 truncate rounded-md px-2 py-1 font-mono text-[11px] select-text"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    color: "var(--motehalo-text-secondary)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                  title={commandText}
                >
                  <Terminal size={11} className="shrink-0 opacity-70" />
                  <span className="truncate">{commandText}</span>
                </code>
                <MoteHaloIconButton
                  size="sm"
                  variant="subtle"
                  title={t("aiWorkbench:cliManager.copyCmd")}
                  aria-label={t("aiWorkbench:cliManager.copyCmd")}
                  data-testid={`cli-copy-cmd-${item.id}`}
                  style={{
                    backgroundColor: "var(--motehalo-surface)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                  onClick={() => onCopyText(commandText, t("aiWorkbench:cliManager.cmdLabel"))}
                >
                  <Copy size={12} />
                </MoteHaloIconButton>
                {item.binaryPath && <span className="hidden h-7 w-7 shrink-0 sm:inline-block" aria-hidden="true" />}
              </div>
            </DetailRow>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
            <div className="flex flex-wrap items-center gap-1.5">
              {item.customPathKey && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  data-testid={`cli-pick-path-${item.id}`}
                  icon={<FolderOpen size={12} />}
                  onClick={onPickCustomPath}
                >
                  {t("aiWorkbench:cliManager.pickCustomPath")}
                </MoteHaloButton>
              )}
              {item.usesConfiguredPath && (
                <MoteHaloButton
                  size="sm"
                  variant="ghost"
                  data-testid={`cli-reset-path-${item.id}`}
                  icon={<RotateCcw size={12} />}
                  onClick={onResetCustomPath}
                >
                  {t("aiWorkbench:cliManager.resetAutoPath")}
                </MoteHaloButton>
              )}
              {item.releaseUrl && (
                <MoteHaloButton
                  size="sm"
                  variant="ghost"
                  data-testid={`cli-release-link-${item.id}`}
                  icon={<ExternalLink size={12} />}
                  onClick={() => onOpenRelease(item.releaseUrl!)}
                >
                  {t("aiWorkbench:cliManager.releaseNotes")}
                </MoteHaloButton>
              )}
            </div>
            {checkedTime && (
              <span className="font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:cliManager.lastCheckedAt", { time: checkedTime })}
              </span>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
