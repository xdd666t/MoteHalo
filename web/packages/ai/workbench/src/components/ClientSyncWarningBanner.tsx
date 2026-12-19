import React from "react";
import { AlertTriangle, History, RefreshCw, X } from "lucide-react";
import { MoteHaloButton } from "@motehalo/core-design-system";
import { maskIdentity, type ClientStatus, type ExternalDriftEvent } from "@motehalo/ai-sdk";

export interface ClientSyncWarningBannerProps {
  readonly client?: ClientStatus;
  readonly externalDrift?: ExternalDriftEvent;
  readonly privacyMode: boolean;
  readonly alignTargetId?: string;
  readonly alignTargetLabel?: string;
  readonly busyAlign?: boolean;
  readonly onAlignAccount?: (accountId: string) => void;
  readonly onOpenHistory: () => void;
  readonly onDismissDrift?: () => void;
}

export const ClientSyncWarningBanner: React.FC<ClientSyncWarningBannerProps> = ({
  client,
  externalDrift,
  privacyMode,
  alignTargetId,
  alignTargetLabel,
  busyAlign,
  onAlignAccount,
  onOpenHistory,
  onDismissDrift,
}) => {
  const syncWarning = client?.syncWarning?.trim() ?? "";
  if (!syncWarning && !externalDrift) return null;

  const driftTitle = externalDrift
    ? externalDrift.rebounded
      ? `检测到凭据被外部进程回弹：${maskIdentity(externalDrift.fromLabel || externalDrift.fromAccountId || "", privacyMode)} → ${maskIdentity(externalDrift.toLabel || externalDrift.toAccountId, privacyMode)}`
      : `检测到外部凭据变更：当前已变为 ${maskIdentity(externalDrift.toLabel || externalDrift.toAccountId, privacyMode)}`
    : "";

  const detailLines = [syncWarning, externalDrift?.detail && !syncWarning.includes(externalDrift.detail) ? externalDrift.detail : ""]
    .filter(Boolean)
    .join("；");

  const effectiveAlignId = externalDrift?.rebounded && externalDrift.fromAccountId
    ? externalDrift.fromAccountId
    : alignTargetId;
  const effectiveAlignLabel = externalDrift?.rebounded && externalDrift.fromLabel
    ? maskIdentity(externalDrift.fromLabel, privacyMode)
    : alignTargetLabel
      ? maskIdentity(alignTargetLabel, privacyMode)
      : "";

  return (
    <div
      data-testid="client-sync-warning-banner"
      className="flex flex-wrap items-center justify-between gap-2.5 rounded-[11px] px-3.5 py-2.5 text-xs"
      style={{
        backgroundColor: "var(--motehalo-warning-soft)",
        border: "1px solid var(--motehalo-warning)",
        color: "var(--motehalo-warning)",
      }}
    >
      <div className="flex min-w-0 flex-1 items-start gap-2">
        <AlertTriangle size={15} className="mt-0.5 shrink-0" />
        <div className="flex min-w-0 flex-col gap-0.5">
          {driftTitle && <div className="font-semibold leading-snug">{driftTitle}</div>}
          {detailLines && (
            <div className="break-words text-[11.5px] leading-relaxed opacity-95">
              {detailLines}
            </div>
          )}
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        {effectiveAlignId && onAlignAccount && (
          <MoteHaloButton
            size="sm"
            variant="secondary"
            disabled={busyAlign}
            data-testid="client-sync-align-btn"
            onClick={() => onAlignAccount(effectiveAlignId)}
          >
            <RefreshCw size={12} className={busyAlign ? "animate-spin" : ""} />
            <span>
              {externalDrift?.rebounded && effectiveAlignLabel
                ? `切回 ${effectiveAlignLabel}`
                : "重新对齐凭据"}
            </span>
          </MoteHaloButton>
        )}
        <MoteHaloButton
          size="sm"
          variant="ghost"
          data-testid="client-sync-history-btn"
          onClick={onOpenHistory}
        >
          <History size={12} />
          <span>切号历史</span>
        </MoteHaloButton>
        {externalDrift && !syncWarning && onDismissDrift && (
          <button
            type="button"
            aria-label="关闭外部变更提示"
            onClick={onDismissDrift}
            className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-md opacity-80 hover:opacity-100"
          >
            <X size={13} />
          </button>
        )}
      </div>
    </div>
  );
};
