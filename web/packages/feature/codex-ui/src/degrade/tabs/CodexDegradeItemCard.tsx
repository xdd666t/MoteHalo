import "../../locales/zh-CN";
import React, { useEffect, useMemo, useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Clock,
  Eye,
  Loader2,
  Maximize2,
  RotateCcw,
  ShieldAlert,
  X,
  XCircle,
} from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, showMoteHaloToast } from "@motehalo/core-design-system";
import { maskIdentity, planBadgeTone } from "@motehalo/ai-sdk";
import type { CodexDegradeBatch, CodexDegradeItem } from "../../types";
import { formatCodexWindowShortLabel } from "../../codexHelpers";
import { CODEX_DEGRADE_TAG } from "../engine/degradeTagHelper";
import { analyzeModelTraceOutputs, loadModelTraceBank, type ModelTraceReport } from "../engine/modeltraceCore";
import { buildDegradeSandboxDocument } from "../engine/previewSandbox";
import { gradeDegradeReply } from "../engine/scoring";
import { loadDegradeArtifact, retryDegradeBatchItem, useCodexDegradeStore } from "../useCodexDegradeStore";

function formatElapsed(item: CodexDegradeItem, nowMs: number): string {
  if (!item.startedAt) return "--";
  const end = item.finishedAt || nowMs;
  return `${Math.max(0, (end - item.startedAt) / 1000).toFixed(1)}s`;
}

function formatRunningStageLabel(item: CodexDegradeItem): string {
  const rp = item.totalRounds && item.totalRounds > 1 ? t("codex:degrade.results.roundPrefix", { current: item.roundIndex || 1, total: item.totalRounds }) : "";
  if (item.stage === "streaming") return `${rp}${t("codex:degrade.results.streaming")}${item.streamChars ? t("codex:degrade.results.streamingChars", { count: item.streamChars }) : "..."}`;
  if (item.stage === "thinking") return `${rp}${t("codex:degrade.results.thinking")}`;
  if (item.stage === "reconnecting") return `${rp}${t("codex:degrade.results.reconnecting")}`;
  if (item.stage === "waiting") return `${rp}${t("codex:degrade.results.waiting")}`;
  if (item.stage === "connecting") return `${rp}${t("codex:degrade.results.connecting")}`;
  return rp ? `${rp}${t("codex:degrade.results.sandboxRunning")}` : t("codex:degrade.results.appServerRunning");
}

function runningStatusBadgeLabel(item: CodexDegradeItem): string {
  if (item.stage === "streaming" && item.streamChars) {
    return t("codex:degrade.results.badgeStreamingChars", { count: item.streamChars });
  }
  if (item.stage === "thinking") return t("codex:degrade.results.badgeThinking");
  if (item.stage === "reconnecting") return t("codex:degrade.results.badgeReconnecting");
  if (item.stage === "waiting") return t("codex:degrade.results.badgeWaiting");
  if (item.totalRounds && item.totalRounds > 1) {
    return t("codex:degrade.results.badgeRound", { current: item.roundIndex || 1, total: item.totalRounds });
  }
  return t("codex:degrade.results.badgeConnecting");
}

function itemStatusBadge(item: CodexDegradeItem): { label: string; tone: "neutral" | "accent" | "success" | "danger" | "warning" } {
  switch (item.status) {
    case "queued": return { label: t("codex:degrade.results.badgeQueued"), tone: "neutral" };
    case "running": return { label: runningStatusBadgeLabel(item), tone: "accent" };
    case "completed": return { label: t("codex:degrade.results.badgeCompleted"), tone: "success" };
    case "failed": return { label: t("codex:degrade.results.badgeFailed"), tone: "danger" };
    case "cancelled": return { label: t("codex:degrade.results.badgeCancelled"), tone: "warning" };
    case "interrupted": return { label: t("codex:degrade.results.badgeInterrupted"), tone: "warning" };
  }
}

const DegradeItemFooter: React.FC<{
  readonly item: CodexDegradeItem;
  readonly isCompact: boolean;
  readonly canToggleTag: boolean;
  readonly tagBusy: boolean;
  readonly isTaggedDegraded: boolean;
  readonly accountLabel: string;
  readonly hasHtml: boolean;
  readonly hasScore: boolean;
  readonly onToggleDegradeTag: (accountId: string, label: string, taggedNow: boolean) => void;
  readonly onOpenDetail: (item: CodexDegradeItem) => void;
}> = ({
  item,
  isCompact,
  canToggleTag,
  tagBusy,
  isTaggedDegraded,
  accountLabel,
  hasHtml,
  hasScore,
  onToggleDegradeTag,
  onOpenDetail,
}) => (
  <div className="motehalo-animate-fade mt-auto flex items-center justify-between gap-1.5 pt-0.5">
    {canToggleTag ? (
      <button
        type="button"
        disabled={tagBusy}
        data-testid={`codex-degrade-tag-btn-${item.accountId}`}
        onClick={() => onToggleDegradeTag(item.accountId, accountLabel, isTaggedDegraded)}
        className={`motehalo-focus-ring inline-flex cursor-pointer items-center gap-1 rounded-[7px] font-medium transition-[height,padding,background-color,border-color,color,transform] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)] active:scale-[0.97] disabled:opacity-50 ${
          isCompact ? "h-6 px-2 text-[10.5px]" : "h-7 px-2 text-[11px]"
        }`}
        style={
          isTaggedDegraded
            ? {
                backgroundColor: "var(--motehalo-danger-soft)",
                color: "var(--motehalo-danger-text)",
                border: "1px solid var(--motehalo-danger)",
              }
            : {
                backgroundColor: "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-secondary)",
                border: "1px solid var(--motehalo-border)",
              }
        }
      >
        {tagBusy ? (
          <Loader2 size={10} className="animate-spin" />
        ) : isTaggedDegraded ? (
          <X size={10} />
        ) : (
          <ShieldAlert size={10} style={{ color: "var(--motehalo-danger-text)" }} />
        )}
        <span>
          {isCompact
            ? isTaggedDegraded
              ? t("codex:degrade.results.compactTagClear")
              : t("codex:degrade.results.compactTagAdd")
            : isTaggedDegraded
              ? t("codex:degrade.results.clearTagBtn", { tag: CODEX_DEGRADE_TAG })
              : t("codex:degrade.results.addTagBtn", { tag: CODEX_DEGRADE_TAG })}
        </span>
      </button>
    ) : (
      <span className="truncate text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {hasHtml ? t("codex:degrade.results.hintZoom") : hasScore ? t("codex:degrade.results.hintCheck") : t("codex:degrade.results.hintRemoved")}
      </span>
    )}
    {item.status === "completed" && (
      <MoteHaloButton
        size="sm"
        variant="secondary"
        className={isCompact ? "h-6 px-2 text-[10.5px]" : ""}
        icon={<Eye size={isCompact ? 10 : 11} />}
        onClick={() => onOpenDetail(item)}
      >
        {isCompact ? t("codex:degrade.results.compactDetail") : t("codex:degrade.results.viewDetail")}
      </MoteHaloButton>
    )}
  </div>
);

export interface CodexDegradeItemCardProps {
  readonly batch: CodexDegradeBatch;
  readonly item: CodexDegradeItem;
  readonly density?: "standard" | "compact";
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly accountExists: boolean;
  readonly isTaggedDegraded: boolean;
  readonly tagBusy: boolean;
  readonly onToggleDegradeTag: (accountId: string, label: string, taggedNow: boolean) => void;
  readonly onTraceReportChange: (cacheKey: string, report: ModelTraceReport | null) => void;
  readonly onOpenDetail: (item: CodexDegradeItem) => void;
}

export const CodexDegradeItemCard: React.FC<CodexDegradeItemCardProps> = ({
  batch,
  item,
  density = "standard",
  privacyMode,
  nowMs,
  accountExists,
  isTaggedDegraded,
  tagBusy,
  onToggleDegradeTag,
  onTraceReportChange,
  onOpenDetail,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const cacheKey = `${batch.id}:${item.id}`;
  const artifact = useCodexDegradeStore((s) => s.artifacts[cacheKey] ?? null);
  const artifactError = useCodexDegradeStore((s) => s.artifactErrors[cacheKey] ?? null);
  const [retrying, setRetrying] = useState(false);
  const [traceReport, setTraceReport] = useState<ModelTraceReport | null>(null);
  const [traceErr, setTraceErr] = useState<string | null>(null);

  useEffect(() => {
    if (item.status !== "completed" || artifact || artifactError) return;
    void loadDegradeArtifact(env.backend, batch.id, item.id);
  }, [env.backend, batch.id, item.id, item.status, artifact, artifactError]);

  useEffect(() => {
    if (batch.benchmarkId !== "modeltrace" || item.status !== "completed" || !artifact) {
      setTraceReport(null);
      setTraceErr(null);
      return;
    }
    let alive = true;
    void loadModelTraceBank()
      .then((bank) => {
        if (!alive) return;
        const outputs = (artifact.subReplies ?? []).map((text, idx) => ({
          text,
          expectedCount: artifact.subExpectedCounts?.[idx],
        }));
        setTraceReport(analyzeModelTraceOutputs(outputs, bank));
        setTraceErr(null);
      })
      .catch((err) => {
        if (!alive) return;
        setTraceErr(err instanceof Error ? err.message : t("codex:degrade.results.traceFailed"));
      });
    return () => {
      alive = false;
    };
  }, [batch.benchmarkId, item.status, artifact]);

  const rawReply = artifact?.rawReply ?? item.replyPreview ?? "";
  const score = useMemo(() => {
    if (item.status !== "completed" || batch.benchmarkId === "modeltrace") return null;
    return gradeDegradeReply(batch.benchmarkId, batch.prompt, rawReply);
  }, [item.status, batch.benchmarkId, batch.prompt, rawReply]);

  const accountLabel = maskIdentity(item.accountEmail || item.accountId, privacyMode);
  const stBadge = itemStatusBadge(item);
  const canRetry = item.status === "failed" || item.status === "cancelled" || item.status === "interrupted";
  const modelMismatch =
    Boolean(item.responseModel) && item.responseModel!.toLowerCase() !== batch.model.toLowerCase();
  const canToggleTag = accountExists && item.status !== "queued" && item.status !== "running";

  useEffect(() => {
    onTraceReportChange(cacheKey, traceReport);
  }, [cacheKey, traceReport, onTraceReportChange]);

  const handleRetry = async () => {
    if (retrying) return;
    setRetrying(true);
    try {
      await retryDegradeBatchItem(env.backend, batch.id, item.id);
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("codex:degrade.results.retryFailed"));
    } finally {
      setRetrying(false);
    }
  };

  const isCancelledLike = item.status === "cancelled" || item.status === "interrupted";
  const borderColor =
    item.status === "failed"
      ? "var(--motehalo-danger)"
      : item.status === "running"
        ? "var(--motehalo-accent)"
        : isCancelledLike || item.reroutedFrom || modelMismatch
          ? "var(--motehalo-warning)"
          : "var(--motehalo-border)";

  const isCompact = density === "compact";
  const previewHeightCls = isCompact ? "h-[140px]" : "h-[152px]";
  const tokenText = item.usage?.totalTokens
    ? isCompact && item.usage.totalTokens >= 1000
      ? `${(item.usage.totalTokens / 1000).toFixed(1)}k`
      : `${item.usage.totalTokens} tok`
    : null;
  const elapsedText = formatElapsed(item, nowMs);
  const compactElapsed = isCompact ? elapsedText.replace(/\.0s$/, "s") : elapsedText;
  const headerTitle = item.workspaceName ? `${accountLabel} · ${item.workspaceName}` : accountLabel;

  return (
    <article
      data-testid={`codex-degrade-card-${item.accountId}`}
      className={`motehalo-animate-card-in flex h-full flex-col gap-1.5 transition-[padding,border-radius,border-color,box-shadow,background-color] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)] hover:shadow-[var(--motehalo-shadow-card)] ${
        isCompact ? "rounded-[10px] p-2" : "rounded-[12px] p-2.5"
      }`}
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: `1px solid ${borderColor}`,
      }}
    >
      <div className={`flex items-start justify-between gap-1.5 ${isCompact ? "min-h-[20px]" : "min-h-[30px]"}`}>
        <div className="min-w-0" title={headerTitle}>
          <div className={`truncate font-semibold ${isCompact ? "text-[11px] leading-5" : "text-xs leading-4"}`} style={{ color: "var(--motehalo-text-primary)" }}>
            {accountLabel}
          </div>
          {!isCompact && item.workspaceName && (
            <div className="truncate text-[10px] leading-[14px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {item.workspaceName}
            </div>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {isTaggedDegraded && (
            <span className="motehalo-animate-icon-pop inline-flex">
              <MoteHaloBadge tone="danger">#{CODEX_DEGRADE_TAG}</MoteHaloBadge>
            </span>
          )}
          {!isCompact && item.planType && (
            <MoteHaloBadge tone={planBadgeTone(item.planType.toUpperCase())}>
              {item.planType.toUpperCase()}
            </MoteHaloBadge>
          )}
          <MoteHaloBadge tone={stBadge.tone}>{stBadge.label}</MoteHaloBadge>
        </div>
      </div>

      <div
        className="flex h-[18px] flex-nowrap items-center gap-1.5 overflow-hidden font-mono text-[10px] whitespace-nowrap tabular-nums"
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <span className="inline-flex shrink-0 items-center gap-1">
          <Clock size={10} />
          {compactElapsed}
        </span>
        {tokenText ? <span className="shrink-0">{tokenText}</span> : null}
        {item.quota?.consumedPercent != null && (
          <span className="shrink-0">
            {isCompact
              ? `-${item.quota.consumedPercent.toFixed(1)}%`
              : `${formatCodexWindowShortLabel(item.quota.windowMinutes || 300)} -${item.quota.consumedPercent.toFixed(1)}%`}
          </span>
        )}
        {item.responseModel && (!isCompact || item.reroutedFrom || modelMismatch) ? (
          <span
            className="inline-flex min-w-0 items-center gap-0.5 truncate rounded px-1 py-[1px]"
            style={
              item.reroutedFrom || modelMismatch
                ? { backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning-text)" }
                : { color: "var(--motehalo-text-secondary)" }
            }
            title={
              item.reroutedFrom
                ? t("codex:degrade.results.reroutedTitle", { from: item.reroutedFrom, to: item.responseModel })
                : item.responseModel
            }
          >
            {(item.reroutedFrom || modelMismatch) && <AlertTriangle size={9} className="shrink-0" />}
            <span className="truncate">
              {item.reroutedFrom
                ? t("codex:degrade.results.reroutedShort", { from: item.reroutedFrom, to: item.responseModel })
                : modelMismatch
                  ? t("codex:degrade.results.actualModel", { model: item.responseModel })
                  : item.responseModel}
            </span>
          </span>
        ) : null}
      </div>

      {item.status === "queued" || item.status === "running" ? (
        <div
          className={`flex ${previewHeightCls} shrink-0 flex-col items-center justify-center gap-1.5 overflow-hidden rounded-[9px] p-2.5 text-[11px] transition-[height,background-color] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)]`}
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-secondary)",
          }}
        >
          <Loader2
            size={18}
            className={item.status === "running" ? "shrink-0 animate-spin" : "shrink-0 opacity-50"}
            style={{ color: "var(--motehalo-accent-text)" }}
          />
          <span className="truncate font-medium">
            {item.status === "queued" ? t("codex:degrade.results.queuedWait") : formatRunningStageLabel(item)}
          </span>
          {item.status === "running" && item.replyPreview ? (
            <pre
              className="line-clamp-3 w-full overflow-hidden rounded-[7px] px-2 py-1 font-mono text-[10px] leading-4 whitespace-pre-wrap"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              {item.replyPreview.slice(-260)}
            </pre>
          ) : null}
        </div>
      ) : item.status !== "completed" ? (
        <div
          className={`motehalo-animate-fade flex ${previewHeightCls} shrink-0 flex-col justify-between gap-2 rounded-[9px] p-2.5 text-[11px] transition-[height,background-color] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)]`}
          style={{
            backgroundColor: isCancelledLike ? "var(--motehalo-warning-soft)" : "var(--motehalo-danger-soft)",
            color: isCancelledLike ? "var(--motehalo-warning-text)" : "var(--motehalo-danger-text)",
          }}
        >
          <div className="flex min-h-0 flex-1 items-start gap-1.5 overflow-hidden">
            <AlertCircle size={13} className="mt-0.5 shrink-0" />
            <span
              title={item.error || undefined}
              className={`break-words leading-[1.45] ${isCompact ? "line-clamp-4" : "line-clamp-5"}`}
            >
              {item.error || t("codex:degrade.results.unfinished")}
            </span>
          </div>
          {canRetry && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              className={`shrink-0 self-start ${isCompact ? "h-6 px-2 text-[10.5px]" : ""}`}
              disabled={retrying}
              icon={retrying ? <Loader2 size={11} className="animate-spin" /> : <RotateCcw size={11} />}
              onClick={() => void handleRetry()}
            >
              {t("codex:degrade.results.retryAccount")}
            </MoteHaloButton>
          )}
        </div>
      ) : artifact?.html ? (
        <button
          type="button"
          onClick={() => onOpenDetail(item)}
          className={`motehalo-focus-ring motehalo-animate-fade group relative ${previewHeightCls} w-full shrink-0 cursor-pointer overflow-hidden rounded-[9px] bg-white text-left transition-[height,border-color,box-shadow] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)]`}
          style={{ border: "1px solid var(--motehalo-border)" }}
        >
          <iframe
            aria-label={t("codex:degrade.results.sandboxTitle", { label: accountLabel })}
            sandbox="allow-scripts"
            srcDoc={buildDegradeSandboxDocument(artifact.html, { fitToViewport: true })}
            className="pointer-events-none h-full w-full border-0"
          />
          <span className="pointer-events-none absolute right-1.5 bottom-1.5 inline-flex items-center gap-1 rounded-full bg-black/65 px-2 py-0.5 text-[10px] font-medium text-white opacity-0 backdrop-blur-sm transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100">
            <Maximize2 size={9} />
            {t("codex:degrade.results.zoomPreview")}
          </span>
        </button>
      ) : batch.benchmarkId === "modeltrace" ? (
        <button
          type="button"
          onClick={() => onOpenDetail(item)}
          className={`motehalo-focus-ring motehalo-animate-fade flex ${previewHeightCls} w-full shrink-0 cursor-pointer flex-col justify-between rounded-[9px] p-2.5 text-left text-[11px] transition-[height,border-color,filter] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)] hover:brightness-[0.98]`}
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          {traceErr ? (
            <div style={{ color: "var(--motehalo-warning-text)" }}>{traceErr}</div>
          ) : traceReport ? (
            <>
              <div className="flex items-center justify-between gap-2">
                <span className="truncate font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                  {t("codex:degrade.results.traceHit", { name: traceReport.predictionName })}
                </span>
                <MoteHaloBadge tone={traceReport.familyPrediction === "gpt" ? "success" : "warning"}>
                  {traceReport.familyPredictionName} {(traceReport.familyProbability * 100).toFixed(0)}%
                </MoteHaloBadge>
              </div>
              <div className="flex flex-col gap-1.5">
                {traceReport.results.slice(0, 4).map((r) => (
                  <div key={r.model} className="flex items-center gap-2 text-[10px]">
                    <span className="w-28 truncate font-mono" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {r.displayName}
                    </span>
                    <div className="h-1.5 flex-1 overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
                      <div
                        className="h-full rounded-full transition-[width] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)]"
                        style={{
                          width: `${Math.round(r.probability * 100)}%`,
                          backgroundColor: "var(--motehalo-accent)",
                        }}
                      />
                    </div>
                    <span className="w-9 text-right font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {(r.probability * 100).toFixed(0)}%
                    </span>
                  </div>
                ))}
              </div>
            </>
          ) : (
            <div className="flex h-full items-center justify-center gap-1.5" style={{ color: "var(--motehalo-text-tertiary)" }}>
              <Loader2 size={13} className="animate-spin" />
              <span>{t("codex:degrade.results.traceAnalyzing")}</span>
            </div>
          )}
        </button>
      ) : (
        <button
          type="button"
          onClick={() => onOpenDetail(item)}
          className={`motehalo-focus-ring motehalo-animate-fade flex ${previewHeightCls} w-full shrink-0 cursor-pointer flex-col gap-1.5 overflow-hidden rounded-[9px] p-2.5 text-left text-[11px] transition-[height,border-color] duration-200 ease-[cubic-bezier(0.22,1,0.36,1)] hover:border-[var(--motehalo-border-strong)]`}
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
        >
          {score && (
            <div className="flex w-full items-center justify-between gap-1.5">
              <span
                className="inline-flex items-center gap-1 font-semibold"
                style={{
                  color:
                    score.status === "passed"
                      ? "var(--motehalo-success)"
                      : score.status === "partial"
                        ? "var(--motehalo-warning)"
                        : "var(--motehalo-danger)",
                }}
              >
                {score.status === "passed" ? <CheckCircle2 size={12} /> : <XCircle size={12} />}
                {score.status === "passed" ? t("codex:degrade.results.scorePassed") : score.status === "partial" ? t("codex:degrade.results.scorePartial") : score.status === "invalid" ? t("codex:degrade.results.scoreInvalid") : t("codex:degrade.results.scoreFailed")}
              </span>
              <span className="font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                {score.passed}/{score.total}
              </span>
            </div>
          )}
          <div
            className="min-h-0 flex-1 overflow-hidden font-mono text-[10.5px] leading-4 whitespace-pre-wrap break-words"
            style={{ color: "var(--motehalo-text-secondary)" }}
          >
            {rawReply || t("codex:degrade.results.replyDone")}
          </div>
        </button>
      )}

      {item.status !== "queued" && item.status !== "running" && (
        <DegradeItemFooter
          item={item}
          isCompact={isCompact}
          canToggleTag={canToggleTag}
          tagBusy={tagBusy}
          isTaggedDegraded={isTaggedDegraded}
          accountLabel={accountLabel}
          hasHtml={Boolean(artifact?.html)}
          hasScore={Boolean(score)}
          onToggleDegradeTag={onToggleDegradeTag}
          onOpenDetail={onOpenDetail}
        />
      )}
    </article>
  );
};
