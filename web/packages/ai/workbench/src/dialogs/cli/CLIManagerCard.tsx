import React from "react";
import {
  AlertTriangle,
  ArrowUpCircle,
  CheckCircle2,
  ChevronDown,
  Download,
  Loader2,
  RefreshCw,
  ShieldCheck,
  X,
} from "lucide-react";
import { PlatformBrandIcon, type CLIStatusItem } from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloButton, MoteHaloIconButton, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { CLIManagerCardDetails, VersionTransitionPill } from "./CLIManagerCardDetails";
import {
  calcCliProgressPercent,
  formatCliBytes,
  formatCliPhaseLabel,
  formatCliSourceLabel,
  formatCliStrategyHint,
  isCliBusy,
} from "./cliManagerHelpers";

export interface CLIManagerCardProps {
  readonly item: CLIStatusItem;
  readonly expanded: boolean;
  readonly checking: boolean;
  readonly onToggleExpand: () => void;
  readonly onRefresh: () => void;
  readonly onUpgrade: (preferManaged?: boolean) => void;
  readonly onCancel: () => void;
  readonly onCopyText: (text: string, label: string) => void;
  readonly onOpenDir: (path: string) => void;
  readonly onOpenRelease: (url: string) => void;
  readonly onPickCustomPath: () => void;
  readonly onResetCustomPath: () => void;
}

type StatusTone = "success" | "accent" | "warning" | "danger" | "neutral";

function resolveStatusMeta(item: CLIStatusItem, busy: boolean): { label: string; tone: StatusTone } {
  if (busy) return { label: t("aiWorkbench:cliManager.statusWorking"), tone: "accent" };
  if (item.installPhase === "failed") return { label: t("aiWorkbench:cliManager.statusFailed"), tone: "danger" };
  if (!item.available) return { label: t("aiWorkbench:cliManager.statusMissing"), tone: "warning" };
  if (!item.compatible) return { label: t("aiWorkbench:cliManager.statusOutdatedCompat"), tone: "warning" };
  if (item.updateAvailable) return { label: t("aiWorkbench:cliManager.statusUpdate"), tone: "accent" };
  return { label: t("aiWorkbench:cliManager.statusLatest"), tone: "success" };
}

function renderStatusIcon(item: CLIStatusItem, busy: boolean): React.ReactNode {
  if (busy) return <Loader2 size={11} className="animate-spin" />;
  if (item.installPhase === "failed" || !item.available || !item.compatible) return <AlertTriangle size={11} />;
  if (item.updateAvailable) return <ArrowUpCircle size={11} />;
  return <CheckCircle2 size={11} />;
}

export const CLIManagerCard: React.FC<CLIManagerCardProps> = ({
  item,
  expanded,
  checking,
  onToggleExpand,
  onRefresh,
  onUpgrade,
  onCancel,
  onCopyText,
  onOpenDir,
  onOpenRelease,
  onPickCustomPath,
  onResetCustomPath,
}) => {
  useAppLocale();
  const busy = isCliBusy(item);
  const status = resolveStatusMeta(item, busy);
  const hasUpdate = Boolean(item.available && item.updateAvailable && item.latestVersion);
  const showPrimaryUpgrade = item.canUpgrade && (!item.available || !item.compatible || hasUpdate);

  const cardSurfaceStyle: React.CSSProperties = hasUpdate && !busy
    ? {
        background:
          "linear-gradient(180deg, color-mix(in srgb, var(--motehalo-accent-soft) 52%, var(--motehalo-surface)) 0%, var(--motehalo-surface) 64%)",
        border: "1px solid color-mix(in srgb, var(--motehalo-accent) 44%, var(--motehalo-border))",
        boxShadow: "0 4px 16px color-mix(in srgb, var(--motehalo-accent) 10%, transparent)",
      }
    : {
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      };

  return (
    <article
      data-testid={`cli-card-${item.id}`}
      className="flex flex-col rounded-[14px] p-3.5 transition-all duration-200"
      style={cardSurfaceStyle}
    >
      <div className="flex items-start gap-3">
        <div
          className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[11px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <PlatformBrandIcon platformId={item.platform} size={22} />
        </div>

        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <h3 className="text-[14px] font-semibold tracking-tight" style={{ color: "var(--motehalo-text-primary)" }}>
              {item.displayName}
            </h3>
            {item.packageName && (
              <span
                className="rounded-md px-1.5 py-0.5 font-mono text-[10px] font-medium"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  color: "var(--motehalo-text-tertiary)",
                  border: "1px solid var(--motehalo-border)",
                }}
              >
                {item.packageName}
              </span>
            )}
            {item.source && (
              <span
                className="rounded-md px-1.5 py-0.5 text-[10px] font-medium"
                style={{
                  backgroundColor: item.usesConfiguredPath ? "var(--motehalo-warning-soft)" : "var(--motehalo-surface-subtle)",
                  color: item.usesConfiguredPath ? "var(--motehalo-warning-text)" : "var(--motehalo-text-secondary)",
                  border: item.usesConfiguredPath
                    ? "1px solid color-mix(in srgb, var(--motehalo-warning) 35%, transparent)"
                    : "1px solid var(--motehalo-border)",
                }}
              >
                {formatCliSourceLabel(item.source)}
              </span>
            )}
          </div>
          {item.description && (
            <p className="mt-0.5 truncate text-[12px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {item.description}
            </p>
          )}
        </div>

        <MoteHaloBadge tone={status.tone}>
          <span className="inline-flex items-center gap-1 whitespace-nowrap">
            {renderStatusIcon(item, busy)}
            {status.label}
          </span>
        </MoteHaloBadge>
      </div>

      <div
        className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <VersionTransitionPill item={item} />
          <span className="hidden text-[11px] sm:inline" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {formatCliStrategyHint(item)}
          </span>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {busy ? (
            <MoteHaloButton size="sm" variant="secondary" data-testid={`cli-cancel-${item.id}`} icon={<X size={12} />} onClick={onCancel}>
              {t("aiWorkbench:cliManager.cancel")}
            </MoteHaloButton>
          ) : (
            <>
              {showPrimaryUpgrade ? (
                <MoteHaloButton
                  size="sm"
                  variant="primary"
                  data-testid={`cli-upgrade-${item.id}`}
                  icon={item.available ? <ArrowUpCircle size={13} /> : <Download size={13} />}
                  onClick={() => onUpgrade(false)}
                >
                  {item.available
                    ? item.latestVersion
                      ? t("aiWorkbench:cliManager.upgradeTo", { version: item.latestVersion })
                      : t("aiWorkbench:cliManager.oneClickUpgrade")
                    : t("aiWorkbench:cliManager.oneClickInstall")}
                </MoteHaloButton>
              ) : (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  disabled={checking}
                  data-testid={`cli-check-${item.id}`}
                  icon={<RefreshCw size={12} className={checking ? "animate-spin" : ""} />}
                  onClick={onRefresh}
                >
                  {checking ? t("aiWorkbench:cliManager.checking") : t("aiWorkbench:cliManager.checkUpdate")}
                </MoteHaloButton>
              )}
              {showPrimaryUpgrade && (
                <MoteHaloIconButton
                  size="sm"
                  title={t("aiWorkbench:cliManager.recheck")}
                  aria-label={t("aiWorkbench:cliManager.recheck")}
                  disabled={checking}
                  data-testid={`cli-refresh-${item.id}`}
                  style={{
                    backgroundColor: "var(--motehalo-surface)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                  onClick={onRefresh}
                >
                  <RefreshCw size={13} className={checking ? "animate-spin" : ""} />
                </MoteHaloIconButton>
              )}
            </>
          )}
          <MoteHaloIconButton
            size="sm"
            active={expanded}
            title={expanded ? t("aiWorkbench:cliManager.collapseDetails") : t("aiWorkbench:cliManager.expandDetails")}
            aria-label={expanded ? t("aiWorkbench:cliManager.collapseDetails") : t("aiWorkbench:cliManager.expandDetails")}
            aria-expanded={expanded}
            data-testid={`cli-expand-${item.id}`}
            style={
              expanded
                ? undefined
                : {
                    backgroundColor: "var(--motehalo-surface)",
                    border: "1px solid var(--motehalo-border)",
                  }
            }
            onClick={onToggleExpand}
          >
            <ChevronDown size={14} className={`transition-transform duration-200 ${expanded ? "rotate-180" : ""}`} />
          </MoteHaloIconButton>
        </div>
      </div>

      {busy && (
        <div
          data-testid={`cli-progress-${item.id}`}
          className="mt-2.5 flex flex-col gap-1.5 rounded-[9px] px-3 py-2"
          style={{
            backgroundColor: "var(--motehalo-accent-soft)",
            border: "1px solid color-mix(in srgb, var(--motehalo-accent) 28%, var(--motehalo-border))",
          }}
        >
          <div className="flex items-center justify-between gap-2 text-[11px]">
            <span className="flex min-w-0 items-center gap-1.5 font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
              <Loader2 size={12} className="shrink-0 animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
              <span className="truncate">{formatCliPhaseLabel(item)}</span>
            </span>
            <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
              {item.installPhase === "downloading" && item.totalBytes
                ? `${formatCliBytes(item.receivedBytes)} / ${formatCliBytes(item.totalBytes)}`
                : item.receivedBytes
                  ? formatCliBytes(item.receivedBytes)
                  : `${calcCliProgressPercent(item)}%`}
            </span>
          </div>
          <MoteHaloProgressBar percent={calcCliProgressPercent(item)} tone="accent" height={4} />
        </div>
      )}

      {!busy && item.installPhase === "failed" && item.installError && (
        <div
          data-testid={`cli-error-${item.id}`}
          className="mt-2.5 flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-danger-soft)",
            border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, var(--motehalo-border))",
            color: "var(--motehalo-danger-text)",
          }}
        >
          <span className="flex min-w-0 flex-1 items-start gap-1.5 select-text">
            <AlertTriangle size={13} className="mt-0.5 shrink-0" />
            <span className="break-words">{item.installError}</span>
          </span>
          <div className="flex shrink-0 items-center gap-1.5">
            {item.canFallbackManaged && (
              <MoteHaloButton
                size="sm"
                variant="secondary"
                data-testid={`cli-fallback-${item.id}`}
                icon={<ShieldCheck size={12} />}
                onClick={() => onUpgrade(true)}
              >
                {t("aiWorkbench:cliManager.fallbackManaged")}
              </MoteHaloButton>
            )}
            <MoteHaloButton size="sm" variant="ghost" onClick={() => onUpgrade(false)}>
              {t("aiWorkbench:cliManager.retry")}
            </MoteHaloButton>
          </div>
        </div>
      )}

      <CLIManagerCardDetails
        item={item}
        expanded={expanded}
        onCopyText={onCopyText}
        onOpenDir={onOpenDir}
        onOpenRelease={onOpenRelease}
        onPickCustomPath={onPickCustomPath}
        onResetCustomPath={onResetCustomPath}
      />
    </article>
  );
};
