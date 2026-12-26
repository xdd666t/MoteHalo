import React from "react";
import { AlertTriangle, RefreshCw } from "lucide-react";
import { MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

export const UsageErrorNotice: React.FC<{
  readonly message: string;
  readonly stale?: boolean;
  readonly testId?: string;
  readonly onRetry?: () => void;
}> = ({ message, stale = false, testId, onRetry }) => {
  useAppLocale();
  if (stale) {
    return (
      <div
        data-testid={testId}
        className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2 text-xs"
        style={{
          backgroundColor: "var(--motehalo-warning-soft)",
          color: "var(--motehalo-warning-text)",
          border: "1px solid color-mix(in srgb, var(--motehalo-warning) 30%, var(--motehalo-border))",
        }}
      >
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <AlertTriangle size={13} className="shrink-0" />
          <span className="min-w-0 break-words">
            {t("aiUsage:overview.staleLoadError", { message })}
          </span>
        </div>
        {onRetry && (
          <MoteHaloButton size="sm" variant="secondary" icon={<RefreshCw size={11} />} onClick={onRetry}>
            {t("aiUsage:overview.retryLoadBtn")}
          </MoteHaloButton>
        )}
      </div>
    );
  }
  return (
    <div
      data-testid={testId}
      className="flex flex-col items-center justify-center gap-2.5 rounded-[14px] px-5 py-10 text-center"
      style={{
        backgroundColor: "var(--motehalo-danger-soft)",
        color: "var(--motehalo-danger-text)",
        border: "1px solid color-mix(in srgb, var(--motehalo-danger) 28%, transparent)",
      }}
    >
      <AlertTriangle size={18} />
      <div className="text-xs font-semibold">{t("aiUsage:overview.loadFailedTitle")}</div>
      <div className="max-w-[420px] break-words text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
        {message}
      </div>
      {onRetry && (
        <MoteHaloButton size="sm" variant="secondary" icon={<RefreshCw size={12} />} onClick={onRetry}>
          {t("aiUsage:overview.retryLoadBtn")}
        </MoteHaloButton>
      )}
    </div>
  );
};
