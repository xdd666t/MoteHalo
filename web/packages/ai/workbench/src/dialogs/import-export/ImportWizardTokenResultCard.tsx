import React from "react";
import { CheckCircle2, RotateCcw } from "lucide-react";
import { MoteBadge, MoteButton } from "@mote/core-design-system";
import {
  PlatformBrandIcon,
  getAIPlatformPlugin,
  type ImportCommitResult,
  type ImportPlatformPreview,
} from "@mote/ai-sdk";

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
}) => (
  <div
    data-testid="token-import-result-card"
    className="mote-animate-panel flex flex-col gap-3.5 rounded-[12px] p-4"
    style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
  >
    <div className="flex items-start justify-between gap-3">
      <div className="flex items-start gap-2.5">
        <span
          className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full"
          style={{ backgroundColor: "var(--mote-success-soft)", color: "var(--mote-success)" }}
        >
          <CheckCircle2 size={16} />
        </span>
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[13px] font-semibold" style={{ color: "var(--mote-text-primary)" }}>
              识别并导入完成
            </span>
            <MoteBadge tone={importResult.encrypted ? "accent" : "neutral"}>
              {importResult.encrypted ? "Mote 加密授权" : "自动识别"}
            </MoteBadge>
          </div>
          <div className="mt-0.5 font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
            新增 {importResult.importedCount} · 更新 {importResult.updatedCount}
            {importResult.groupCount > 0 ? ` · 同步 ${importResult.groupCount} 个分组` : ""}
          </div>
        </div>
      </div>
      <MoteBadge tone="success">共 {resultTotal} 账号</MoteBadge>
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
          const softBg = pPlugin?.brandSoftBg ?? "var(--mote-accent-soft)";
          const accent = pPlugin?.brandColorLight ?? "var(--mote-accent)";
          return (
            <div
              key={p.platform}
              data-testid={`token-result-platform-${p.platform}`}
              className="flex flex-col gap-1.5 rounded-[10px] p-3 transition-colors"
              style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span
                    className="flex h-6 w-6 shrink-0 items-center justify-center rounded-[7px]"
                    style={{ backgroundColor: softBg, color: accent }}
                  >
                    <PlatformBrandIcon platformId={p.platform} size={13} />
                  </span>
                  <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                    {pPlugin?.displayName ?? p.label ?? p.platform}
                  </span>
                </div>
                <MoteBadge tone="accent">{p.count} 账号</MoteBadge>
              </div>
              <div className="font-mono text-[11px] tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                新增 {p.newCount} · 更新 {p.mergeCount}
              </div>
              {p.samples && p.samples.length > 0 && (
                <div className="flex flex-wrap gap-1 pt-0.5">
                  {p.samples.map((sample) => (
                    <span
                      key={sample}
                      className="max-w-full truncate rounded-[6px] px-1.5 py-0.5 font-mono text-[10px]"
                      style={{ backgroundColor: "var(--mote-surface-subtle)", color: "var(--mote-text-tertiary)" }}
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
      <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
        后台已自动同步刷新导入账号的配额状态
      </span>
      <div className="flex items-center gap-2">
        <MoteButton
          size="sm"
          variant="secondary"
          data-testid="token-import-more-btn"
          icon={<RotateCcw size={12} />}
          onClick={onResetForNext}
        >
          继续导入
        </MoteButton>
        <MoteButton size="sm" variant="primary" data-testid="token-import-done-btn" onClick={onClose}>
          完成
        </MoteButton>
      </div>
    </div>
  </div>
);
