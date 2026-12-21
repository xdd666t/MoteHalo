import React from "react";
import { AlertCircle, RefreshCw } from "lucide-react";
import { t } from "@motehalo/core-i18n";

export const AIHubLoadingSkeleton: React.FC = () => (
  <div data-testid="aihub-loading-skeleton" className="flex flex-col gap-3 animate-pulse">
    <div
      className="h-10 rounded-[12px]"
      style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
    />
    <div className="grid gap-3" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(308px, 1fr))" }}>
      {[0, 1, 2].map((idx) => (
        <div
          key={idx}
          className="flex h-[268px] flex-col justify-between gap-3 rounded-[15px] p-4"
          style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
        >
          <div className="flex items-center gap-2.5">
            <div className="h-8 w-8 rounded-[10px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
            <div className="flex flex-1 flex-col gap-1.5">
              <div className="h-3.5 w-24 rounded" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
              <div className="h-3 w-16 rounded" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
            </div>
          </div>
          <div className="h-24 rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
          <div className="h-14 rounded-[12px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
          <div className="h-6 rounded-[8px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }} />
        </div>
      ))}
    </div>
  </div>
);

export interface AIHubLoadErrorCardProps {
  readonly error: string;
  readonly onRetry: () => void;
}

export const AIHubLoadErrorCard: React.FC<AIHubLoadErrorCardProps> = ({ error, onRetry }) => (
  <div
    data-testid="aihub-load-error"
    className="flex flex-col items-center justify-center gap-3 rounded-[15px] px-6 py-10 text-center"
    style={{
      backgroundColor: "var(--motehalo-surface)",
      border: "1px solid var(--motehalo-border)",
    }}
  >
    <AlertCircle size={28} style={{ color: "var(--motehalo-danger)" }} />
    <div className="flex flex-col gap-1">
      <div className="text-[14px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        {t("aiWorkbench:empty.loadErrorTitle")}
      </div>
      <div className="max-w-[520px] text-[12px]" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("aiWorkbench:empty.loadErrorDesc")}
      </div>
      {error && (
        <div
          className="mt-1 max-w-[560px] break-all rounded-[8px] px-2.5 py-1.5 font-mono text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-tertiary)",
          }}
        >
          {error}
        </div>
      )}
    </div>
    <button
      type="button"
      onClick={onRetry}
      className="motehalo-focus-ring inline-flex h-8 items-center gap-1.5 rounded-[9px] px-3.5 text-[12px] font-semibold cursor-pointer"
      style={{
        backgroundColor: "var(--motehalo-accent)",
        color: "var(--motehalo-on-accent)",
      }}
    >
      <RefreshCw size={13} />
      {t("aiWorkbench:common.retry")}
    </button>
  </div>
);
