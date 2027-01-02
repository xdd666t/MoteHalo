import "../locales/zh-CN";
import React, { useEffect, useMemo, useRef, useState } from "react";
import { Check, ChevronLeft, ChevronRight, Copy, Download, ShieldAlert, ShieldCheck, X } from "lucide-react";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloDialogFrame,
  MoteHaloSegmentedTabs,
  showMoteHaloToast,
  type SegmentedTabItem,
} from "@motehalo/core-design-system";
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
  readonly navIndex?: number;
  readonly navTotal?: number;
  readonly onStepPrev?: () => void;
  readonly onStepNext?: () => void;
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
  navIndex = -1,
  navTotal = 0,
  onStepPrev,
  onStepNext,
  onToggleDegradeTag,
  onCopyText,
}) => {
  useAppLocale();
  const hasHtml = Boolean(artifact?.html);
  const hasTrace = Boolean(traceReport);
  type DetailTab = "preview" | "trace" | "raw" | "html";
  // @ephemeral-state: 详情灯箱内临时查看页签
  const [tab, setTab] = useState<DetailTab>(
    hasHtml ? "preview" : hasTrace ? "trace" : "raw",
  );
  const [copied, setCopied] = useState(false);
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const wasOpenRef = useRef(false);

  useEffect(() => {
    setCopied(false);
    if (copyTimerRef.current) clearTimeout(copyTimerRef.current);
  }, [item?.id]);

  useEffect(() => {
    const justOpened = open && !wasOpenRef.current;
    wasOpenRef.current = open;
    if (!open) return;
    if (justOpened) {
      setTab(hasHtml ? "preview" : hasTrace ? "trace" : "raw");
      return;
    }
    setTab((prev) => {
      if (prev === "preview" && hasHtml) return prev;
      if (prev === "trace" && hasTrace) return prev;
      if (prev === "html" && hasHtml) return prev;
      if (prev === "raw") return prev;
      return hasHtml ? "preview" : hasTrace ? "trace" : "raw";
    });
  }, [open, item?.id, hasHtml, hasTrace]);

  useEffect(() => () => {
    if (copyTimerRef.current) clearTimeout(copyTimerRef.current);
  }, []);

  const handleDialogKeyDownCapture = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (!open || navTotal <= 1) return;
    if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || e.nativeEvent.isComposing) return;
    const target = e.target as HTMLElement | null;
    const tag = target?.tagName?.toLowerCase();
    if (tag === "input" || tag === "textarea" || tag === "select" || target?.isContentEditable) return;
    if (e.key === "ArrowLeft" && onStepPrev) {
      e.preventDefault();
      e.stopPropagation();
      onStepPrev();
    } else if (e.key === "ArrowRight" && onStepNext) {
      e.preventDefault();
      e.stopPropagation();
      onStepNext();
    }
  };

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
  const detailSandboxDoc = useMemo(
    () => (artifact?.html ? buildDegradeSandboxDocument(artifact.html, { fitToViewport: true }) : ""),
    [artifact?.html],
  );

  const handleCopy = () => {
    if (!copySource) return;
    onCopyText(copySource);
    setCopied(true);
    if (copyTimerRef.current) clearTimeout(copyTimerRef.current);
    copyTimerRef.current = setTimeout(() => setCopied(false), 1500);
  };

  const handleExportHtml = () => {
    if (!artifact?.html || !item) return;
    const safeName = accountLabel.replace(/[^a-zA-Z0-9._-]+/g, "_") || item.id;
    downloadDegradeHtmlFile(`codex-pelican-${safeName}.html`, artifact.html);
    showMoteHaloToast(t("codex:degrade.detail.exportedHtml"));
  };

  const tabItems: SegmentedTabItem<DetailTab>[] = [];
  if (hasHtml) {
    tabItems.push({ id: "preview", label: t("codex:degrade.detail.tabPreview"), testId: "codex-degrade-detail-tab-preview" });
  }
  if (hasTrace) {
    tabItems.push({ id: "trace", label: t("codex:degrade.detail.tabTrace"), testId: "codex-degrade-detail-tab-trace" });
  }
  tabItems.push({ id: "raw", label: t("codex:degrade.detail.tabRaw"), testId: "codex-degrade-detail-tab-raw" });
  if (hasHtml) {
    tabItems.push({ id: "html", label: t("codex:degrade.detail.tabHtml"), testId: "codex-degrade-detail-tab-html" });
  }

  const subtitleText = item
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
    : undefined;

  const customHeader = (
    <div
      className="grid shrink-0 grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3 px-5 py-2.5"
      style={{ borderBottom: "1px solid var(--motehalo-border)" }}
    >
      <div className="min-w-0">
        <h2
          className="truncate text-[14.5px] font-semibold leading-snug tracking-tight"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {t("codex:degrade.detail.title", { label: accountLabel })}
        </h2>
        {subtitleText && (
          <p
            className="truncate text-[11px] leading-snug tabular-nums"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            {subtitleText}
          </p>
        )}
      </div>

      <div className="flex shrink-0 items-center justify-center" data-testid="codex-degrade-detail-tabs">
        <MoteHaloSegmentedTabs
          variant="subtle"
          size="sm"
          className="flex-nowrap"
          items={tabItems}
          value={effectiveTab}
          onChange={setTab}
        />
      </div>

      <div className="flex min-w-0 shrink-0 items-center justify-end gap-2">
        {(hasDegradeTag || score) && (
          <div className="flex min-w-0 items-center gap-1.5">
            {hasDegradeTag && (
              <span className="motehalo-animate-icon-pop inline-flex">
                <MoteHaloBadge tone="danger">#{CODEX_DEGRADE_TAG}</MoteHaloBadge>
              </span>
            )}
            {score && (
              <MoteHaloBadge tone={score.status === "passed" ? "success" : score.status === "partial" ? "warning" : "danger"}>
                {t("codex:degrade.detail.scoreBadge", { passed: score.passed, total: score.total })}
              </MoteHaloBadge>
            )}
          </div>
        )}
        <button
          type="button"
          aria-label={t("codex:degrade.detail.close")}
          onClick={onClose}
          className="motehalo-focus-ring inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[8px] transition-[background-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface-subtle)] active:scale-90"
          style={{ color: "var(--motehalo-text-secondary)" }}
        >
          <X size={16} />
        </button>
      </div>
    </div>
  );

  return (
    <MoteHaloDialogFrame
      open={Boolean(open && item)}
      onClose={onClose}
      title={t("codex:degrade.detail.title", { label: accountLabel })}
      customHeader={customHeader}
      tier="lightbox"
      size="xl"
      maxWidth="min(1040px, 90vw)"
      fixedHeight="min(680px, 86vh)"
      surfaceStyle={{ maxHeight: "86vh" }}
      scrollable={false}
      bodyClassName="flex min-h-0 flex-1 flex-col overflow-hidden p-3"
      onKeyDownCapture={handleDialogKeyDownCapture}
      testId="codex-degrade-detail-modal"
      footer={
        <div className="flex w-full items-center justify-between gap-3">
          <div className="flex shrink-0 items-center gap-1.5">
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
              icon={
                <span key={copied ? "copied" : "copy"} className="motehalo-animate-icon-pop inline-flex">
                  {copied ? <Check size={12} /> : <Copy size={12} />}
                </span>
              }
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
          {effectiveTab === "preview" && artifact?.html ? (
            <div
              className="hidden min-w-0 flex-1 items-center justify-center gap-1.5 px-2 text-[11px] sm:flex"
              style={{ color: "var(--motehalo-text-tertiary)" }}
              title={t("codex:degrade.detail.sandboxNotice")}
            >
              <ShieldCheck size={12} className="shrink-0 opacity-80" />
              <span className="truncate">{t("codex:degrade.detail.sandboxNotice")}</span>
            </div>
          ) : (
            <div className="flex-1" />
          )}
          <div className="flex shrink-0 items-center gap-2">
            {navTotal > 1 && navIndex >= 0 && (
              <div
                title={t("codex:degrade.detail.navTitle")}
                className="inline-flex h-8 items-center gap-0.5 rounded-[10px] px-0.5"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
              >
                <button
                  type="button"
                  data-testid="codex-degrade-detail-prev"
                  aria-label={t("codex:degrade.detail.prevAria")}
                  disabled={!onStepPrev}
                  onClick={onStepPrev}
                  className="motehalo-focus-ring inline-flex h-[26px] w-[26px] cursor-pointer items-center justify-center rounded-[7px] transition-[background-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface)] active:scale-90 disabled:cursor-not-allowed disabled:opacity-35"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  <ChevronLeft size={13} />
                </button>
                <span className="min-w-[34px] text-center font-mono text-[11px] font-medium tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {navIndex + 1}/{navTotal}
                </span>
                <button
                  type="button"
                  data-testid="codex-degrade-detail-next"
                  aria-label={t("codex:degrade.detail.nextAria")}
                  disabled={!onStepNext}
                  onClick={onStepNext}
                  className="motehalo-focus-ring inline-flex h-[26px] w-[26px] cursor-pointer items-center justify-center rounded-[7px] transition-[background-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface)] active:scale-90 disabled:cursor-not-allowed disabled:opacity-35"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  <ChevronRight size={13} />
                </button>
              </div>
            )}
          </div>
        </div>
      }
    >
      {effectiveTab === "preview" && artifact?.html ? (
        <div
          key={`preview-${item?.id ?? ""}`}
          className="motehalo-animate-stage-fast flex min-h-0 flex-1 flex-col"
        >
          <iframe
            aria-label={t("codex:degrade.detail.iframeTitle")}
            sandbox="allow-scripts"
            srcDoc={detailSandboxDoc}
            className="min-h-0 w-full flex-1 rounded-[10px] bg-white"
            style={{ border: "1px solid var(--motehalo-border)" }}
          />
        </div>
      ) : effectiveTab === "trace" && traceReport ? (
        <div
          key={`trace-${item?.id ?? ""}`}
          className="motehalo-animate-stage-fast flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-1 text-xs"
        >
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
                      className="h-full rounded-full transition-[width] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)]"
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
          key={`${effectiveTab}-${item?.id ?? ""}`}
          className="motehalo-animate-stage-fast min-h-0 flex-1 overflow-auto rounded-[10px] p-3.5 font-mono text-[11.5px] leading-relaxed whitespace-pre-wrap break-words select-text"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-primary)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          {effectiveTab === "html" && artifact?.html ? artifact.html : rawText || t("codex:degrade.detail.emptyOutput")}
        </pre>
      )}
    </MoteHaloDialogFrame>
  );
};
