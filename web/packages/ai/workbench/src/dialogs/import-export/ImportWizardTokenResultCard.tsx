import React from "react";
import { CheckCircle2, RotateCcw } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  type ImportCommitResult,
  type ImportPlatformPreview,
} from "@motehalo/ai-sdk";

export interface TokenImportResultCardProps {
  readonly importResult: ImportCommitResult;
  readonly resultSummaries: readonly ImportPlatformPreview[];
  readonly resultTotal: number;
  readonly onResetForNext: () => void;
  readonly onClose: () => void;
}

export const TokenImportResultCard: React.FC<TokenImportResultCardProps> = ({
  importResult,
  resultSummaries,
  resultTotal,
  onResetForNext,
  onClose,
}) => {
  useAppLocale();
  return (
  <div
    data-testid="token-import-result-card"
    className="motehalo-animate-panel flex flex-col gap-3.5 rounded-[12px] p-4"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <div className="flex items-start justify-between gap-3">
      <div className="flex items-start gap-2.5">
        <span
          className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full"
          style={{ backgroundColor: "var(--motehalo-success-soft)", color: "var(--motehalo-success)" }}
        >
          <CheckCircle2 size={16} />
        </span>
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {t("aiWorkbench:tokenImport.doneTitle")}
            </span>
            <MoteHaloBadge tone={importResult.encrypted ? "accent" : "neutral"}>
              {importResult.encrypted ? t("aiWorkbench:tokenImport.encryptedBadge") : t("aiWorkbench:tokenImport.autoDetectBadge")}
            </MoteHaloBadge>
          </div>
          <div className="mt-0.5 font-mono text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("aiWorkbench:tokenImport.summaryCounts", { imported: importResult.importedCount, updated: importResult.updatedCount })}
            {importResult.groupCount > 0 ? t("aiWorkbench:tokenImport.summaryGroups", { count: importResult.groupCount }) : ""}
          </div>
        </div>
      </div>
      <MoteHaloBadge tone="success">{t("aiWorkbench:tokenImport.totalAccounts", { count: resultTotal })}</MoteHaloBadge>
    </div>

    {resultSummaries.length > 0 && (
      <div
        className={
          resultSummaries.length === 1
            ? "grid grid-cols-1 gap-2"
            : resultSummaries.length === 2
              ? "grid grid-cols-2 gap-2"
              : "grid grid-cols-2 gap-2 sm:grid-cols-3"
        }
      >
        {resultSummaries.map((p) => {
          const pPlugin = getAIPlatformPlugin(p.platform);
          const softBg = pPlugin?.brandSoftBg ?? "var(--motehalo-accent-soft)";
          const accent = pPlugin?.brandColorLight ?? "var(--motehalo-accent)";
          return (
            <div
              key={p.platform}
              data-testid={`token-result-platform-${p.platform}`}
              className="flex flex-col gap-1.5 rounded-[10px] p-3 transition-colors"
              style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span
                    className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
                    style={{ backgroundColor: softBg, color: accent }}
                  >
                    <PlatformBrandIcon platformId={p.platform} size={13} />
                  </span>
                  <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                    {pPlugin?.displayName ?? p.label ?? p.platform}
                  </span>
                </div>
                <MoteHaloBadge tone="accent">{t("aiWorkbench:tokenImport.accountCountBadge", { count: p.count })}</MoteHaloBadge>
              </div>
              <div className="font-mono text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("aiWorkbench:tokenImport.summaryCounts", { imported: p.newCount, updated: p.mergeCount })}
              </div>
              {p.samples && p.samples.length > 0 && (
                <div className="flex flex-wrap gap-1 pt-0.5">
                  {p.samples.map((sample) => (
                    <span
                      key={sample}
                      className="max-w-full truncate rounded-[6px] px-1.5 py-0.5 font-mono text-[10px]"
                      style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
                    >
                      {sample}
                    </span>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
    )}

    <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
      <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiWorkbench:tokenImport.autoSyncHint")}
      </span>
      <div className="flex items-center gap-2">
        <MoteHaloButton
          size="sm"
          variant="secondary"
          data-testid="token-import-more-btn"
          icon={<RotateCcw size={12} />}
          onClick={onResetForNext}
        >
          {t("aiWorkbench:tokenImport.continueImport")}
        </MoteHaloButton>
        <MoteHaloButton size="sm" variant="primary" data-testid="token-import-done-btn" onClick={onClose}>
          {t("aiWorkbench:tokenImport.done")}
        </MoteHaloButton>
      </div>
    </div>
  </div>
  );
};
