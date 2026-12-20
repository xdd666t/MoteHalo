import "../locales/zh-CN";
import React, { useEffect, useState } from "react";
import { AlertTriangle, Check, Copy, Download, ShieldAlert, X } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { CodexDegradeArtifact, CodexDegradeItem } from "../types";
import { CODEX_DEGRADE_TAG } from "./engine/degradeTagHelper";
import type { ModelTraceReport } from "./engine/modeltraceCore";
import { buildDegradeSandboxDocument, downloadDegradeHtmlFile } from "./engine/previewSandbox";
import type { DegradeScoreResult } from "./engine/scoring";

export interface CodexDegradeDetailModalProps {
  readonly open: boolean;
  readonly onClose: () => void;
  readonly accountLabel: string;
  readonly item: CodexDegradeItem | null;
  readonly artifact: CodexDegradeArtifact | null;
  readonly score: DegradeScoreResult | null;
  readonly traceReport: ModelTraceReport | null;
  readonly hasDegradeTag?: boolean;
  readonly accountExists?: boolean;
  readonly tagBusy?: boolean;
  readonly onToggleDegradeTag?: () => void;
  readonly onCopyText: (text: string) => void;
}

export const CodexDegradeDetailModal: React.FC<CodexDegradeDetailModalProps> = ({
  open,
  onClose,
  accountLabel,
  item,
  artifact,
  score,
  traceReport,
  hasDegradeTag = false,
  accountExists = true,
  tagBusy = false,
  onToggleDegradeTag,
  onCopyText,
}) => {
  useAppLocale();
  const hasHtml = Boolean(artifact?.html);
  const hasTrace = Boolean(traceReport);
  // @ephemeral-state: 详情灯箱内临时查看页签
  const [tab, setTab] = useState<"preview" | "trace" | "raw" | "html">(
    hasHtml ? "preview" : hasTrace ? "trace" : "raw",
  );
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    setTab(hasHtml ? "preview" : hasTrace ? "trace" : "raw");
    setCopied(false);
  }, [item?.id, hasHtml, hasTrace]);

  const effectiveTab =
    tab === "preview" && !hasHtml
      ? hasTrace
        ? "trace"
        : "raw"
      : tab === "trace" && !hasTrace
        ? hasHtml
          ? "preview"
          : "raw"
        : tab === "html" && !hasHtml
          ? "raw"
          : tab;

  const rawText = artifact?.rawReply ?? item?.replyPreview ?? item?.error ?? "";
  const copySource = effectiveTab === "html" && artifact?.html ? artifact.html : rawText;

  const handleCopy = () => {
    if (!copySource) return;
    onCopyText(copySource);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  const handleExportHtml = () => {
    if (!artifact?.html || !item) return;
    const safeName = accountLabel.replace(/[^a-zA-Z0-9._-]+/g, "_") || item.id;
    downloadDegradeHtmlFile(`codex-pelican-${safeName}.html`, artifact.html);
    showMoteHaloToast(t("codex:degrade.detail.exportedHtml"));
  };

  return (
    <MoteHaloDialogFrame
      open={Boolean(open && item)}
      onClose={onClose}
      title={t("codex:degrade.detail.title", { label: accountLabel })}
      subtitle={
        item
          ? [
              item.responseModel
                ? t("codex:degrade.detail.responseModel", { model: item.responseModel })
                : t("codex:degrade.detail.cliReadonly"),
              item.usage?.totalTokens ? `${item.usage.totalTokens} tokens` : "",
              item.startedAt && item.finishedAt
                ? t("codex:degrade.detail.elapsed", { sec: ((item.finishedAt - item.startedAt) / 1000).toFixed(1) })
                : "",
            ]
              .filter(Boolean)
              .join(" · ")
          : undefined
      }
      tier="lightbox"
      size="lg"
      maxWidth="min(860px, 92vw)"
      fixedHeight="min(640px, 84vh)"
      testId="codex-degrade-detail-modal"
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1.5">
            {onToggleDegradeTag && accountExists && (
              <MoteHaloButton
                size="sm"
                variant={hasDegradeTag ? "secondary" : "danger"}
                disabled={tagBusy}
                data-testid="codex-degrade-detail-tag-btn"
                icon={hasDegradeTag ? <X size={12} /> : <ShieldAlert size={12} />}
                onClick={onToggleDegradeTag}
              >
                {hasDegradeTag
                  ? t("codex:degrade.detail.clearTag", { tag: CODEX_DEGRADE_TAG })
                  : t("codex:degrade.detail.addTag", { tag: CODEX_DEGRADE_TAG })}
              </MoteHaloButton>
            )}
            <MoteHaloButton
              size="sm"
              variant="secondary"
              className="min-w-[92px]"
              icon={copied ? <Check size={12} /> : <Copy size={12} />}
              disabled={!copySource}
              onClick={handleCopy}
            >
              {copied
                ? t("codex:degrade.detail.copied")
                : effectiveTab === "html"
                  ? t("codex:degrade.detail.copySource")
                  : t("codex:degrade.detail.copyReply")}
            </MoteHaloButton>
            {hasHtml && (
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<Download size={12} />}
                onClick={handleExportHtml}
              >
                {t("codex:degrade.detail.exportHtml")}
              </MoteHaloButton>
            )}
          </div>
          <MoteHaloButton size="sm" variant="primary" onClick={onClose}>
            {t("codex:degrade.detail.close")}
          </MoteHaloButton>
        </div>
      }
    >
      <div className="flex h-full min-h-0 flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex items-center gap-1 rounded-[9px] p-0.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
            {hasHtml && (
              <button
                type="button"
                onClick={() => setTab("preview")}
                className="h-7 cursor-pointer rounded-[7px] px-2.5 text-xs font-medium"
                style={{
                  backgroundColor: effectiveTab === "preview" ? "var(--motehalo-surface)" : "transparent",
                  color: effectiveTab === "preview" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                }}
              >
                {t("codex:degrade.detail.tabPreview")}
              </button>
            )}
            {hasTrace && (
              <button
                type="button"
                onClick={() => setTab("trace")}
                className="h-7 cursor-pointer rounded-[7px] px-2.5 text-xs font-medium"
                style={{
                  backgroundColor: effectiveTab === "trace" ? "var(--motehalo-surface)" : "transparent",
                  color: effectiveTab === "trace" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                }}
              >
                {t("codex:degrade.detail.tabTrace")}
              </button>
            )}
            <button
              type="button"
              onClick={() => setTab("raw")}
              className="h-7 cursor-pointer rounded-[7px] px-2.5 text-xs font-medium"
              style={{
                backgroundColor: effectiveTab === "raw" ? "var(--motehalo-surface)" : "transparent",
                color: effectiveTab === "raw" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
              }}
            >
              {t("codex:degrade.detail.tabRaw")}
            </button>
            {hasHtml && (
              <button
                type="button"
                onClick={() => setTab("html")}
                className="h-7 cursor-pointer rounded-[7px] px-2.5 text-xs font-medium"
                style={{
                  backgroundColor: effectiveTab === "html" ? "var(--motehalo-surface)" : "transparent",
                  color: effectiveTab === "html" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                }}
              >
                {t("codex:degrade.detail.tabHtml")}
              </button>
            )}
          </div>

          <div className="flex items-center gap-1.5">
            {hasDegradeTag && <MoteHaloBadge tone="danger">#{CODEX_DEGRADE_TAG}</MoteHaloBadge>}
            {score && (
              <MoteHaloBadge tone={score.status === "passed" ? "success" : score.status === "partial" ? "warning" : "danger"}>
                {t("codex:degrade.detail.scoreBadge", { passed: score.passed, total: score.total })}
              </MoteHaloBadge>
            )}
          </div>
        </div>

        {effectiveTab === "preview" && artifact?.html ? (
          <div className="flex min-h-0 flex-1 flex-col gap-1.5">
            <div className="flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              <AlertTriangle size={12} />
              <span>{t("codex:degrade.detail.sandboxNotice")}</span>
            </div>
            <iframe
              title={t("codex:degrade.detail.iframeTitle")}
              sandbox="allow-scripts"
              srcDoc={buildDegradeSandboxDocument(artifact.html)}
              className="min-h-0 w-full flex-1 rounded-[10px] bg-white"
              style={{ border: "1px solid var(--motehalo-border)" }}
            />
          </div>
        ) : effectiveTab === "trace" && traceReport ? (
          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto pr-1 text-xs">
            <div
              className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] px-3 py-2.5"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
            >
              <div>
                <div className="font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                  {t("codex:degrade.detail.traceTop1", {
                    name: traceReport.predictionName,
                    pct: (traceReport.probability * 100).toFixed(1),
                  })}
                </div>
                <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {t("codex:degrade.detail.traceFamily", {
                    family: traceReport.familyPredictionName,
                    pct: (traceReport.familyProbability * 100).toFixed(1),
                    used: traceReport.usedOutputs,
                  })}
                </div>
              </div>
            </div>
            <div className="flex flex-col gap-1.5">
              {traceReport.results.slice(0, 8).map((cand) => {
                const pct = Math.max(0, Math.min(100, cand.probability * 100));
                return (
                  <div key={cand.model} className="flex items-center gap-2.5 text-[11px]">
                    <span className="w-40 truncate font-mono" style={{ color: "var(--motehalo-text-primary)" }}>
                      {cand.displayName}
                    </span>
                    <div className="h-2 flex-1 overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
                      <div
                        className="h-full rounded-full"
                        style={{ width: `${pct}%`, backgroundColor: "var(--motehalo-accent)" }}
                      />
                    </div>
                    <span className="w-12 text-right font-mono tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {pct.toFixed(1)}%
                    </span>
                  </div>
                );
              })}
            </div>
          </div>
        ) : (
          <pre
            className="min-h-0 flex-1 overflow-auto rounded-[10px] p-3 font-mono text-[11.5px] leading-relaxed whitespace-pre-wrap break-words select-text"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-primary)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {effectiveTab === "html" && artifact?.html ? artifact.html : rawText || t("codex:degrade.detail.emptyOutput")}
          </pre>
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
