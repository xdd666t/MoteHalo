import "../../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  AlertCircle,
  CheckCircle2,
  Clock,
  Eye,
  Loader2,
  Maximize2,
  RotateCcw,
  ShieldAlert,
  Square,
  Tag,
  X,
  XCircle,
} from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import { maskIdentity, planBadgeTone, useAIStore } from "@motehalo/ai-sdk";
import {
  countCodexDegradeCompleted,
  isCodexDegradeRunning,
  type CodexDegradeArtifact,
  type CodexDegradeBatch,
  type CodexDegradeItem,
} from "../../types";
import { formatCodexWindowShortLabel } from "../../codexHelpers";
import { resolveDegradeBenchmarkForBatch } from "../engine/benchmarks";
import { CodexDegradeDetailModal } from "../CodexDegradeDetailModal";
import {
  applyCodexDegradeTag,
  CODEX_DEGRADE_TAG,
  hasCodexDegradeTag,
  isCodexDegradeItemSuspicious,
} from "../engine/degradeTagHelper";
import {
  analyzeModelTraceOutputs,
  loadModelTraceBank,
  type ModelTraceReport,
} from "../engine/modeltraceCore";
import { buildDegradeSandboxDocument } from "../engine/previewSandbox";
import { gradeDegradeReply } from "../engine/scoring";
import {
  loadDegradeArtifact,
  retryDegradeBatchItem,
  useCodexDegradeStore,
} from "../useCodexDegradeStore";

function formatElapsed(item: CodexDegradeItem, nowMs: number): string {
  if (!item.startedAt) return "--";
  const end = item.finishedAt || nowMs;
  return `${Math.max(0, (end - item.startedAt) / 1000).toFixed(1)}s`;
}

function formatRunningStageLabel(item: CodexDegradeItem): string {
  const rp = item.totalRounds && item.totalRounds > 1 ? t("codex:degrade.results.roundPrefix", { current: item.roundIndex || 1, total: item.totalRounds }) : "";
  if (item.stage === "streaming") return `${rp}${t("codex:degrade.results.streaming")}${item.streamChars ? t("codex:degrade.results.streamingChars", { count: item.streamChars }) : "..."}`;
  if (item.stage === "thinking") return `${rp}${t("codex:degrade.results.thinking")}`;
  if (item.stage === "connecting") return `${rp}${t("codex:degrade.results.connecting")}`;
  return rp ? `${rp}${t("codex:degrade.results.sandboxRunning")}` : t("codex:degrade.results.appServerRunning");
}

function itemStatusBadge(item: CodexDegradeItem): { label: string; tone: "neutral" | "accent" | "success" | "danger" | "warning" } {
  switch (item.status) {
    case "queued": return { label: t("codex:degrade.results.badgeQueued"), tone: "neutral" };
    case "running": return { label: item.stage === "streaming" && item.streamChars ? t("codex:degrade.results.badgeStreamingChars", { count: item.streamChars }) : item.stage === "thinking" ? t("codex:degrade.results.badgeThinking") : item.totalRounds && item.totalRounds > 1 ? t("codex:degrade.results.badgeRound", { current: item.roundIndex || 1, total: item.totalRounds }) : t("codex:degrade.results.badgeConnecting"), tone: "accent" };
    case "completed": return { label: t("codex:degrade.results.badgeCompleted"), tone: "success" };
    case "failed": return { label: t("codex:degrade.results.badgeFailed"), tone: "danger" };
    case "cancelled": return { label: t("codex:degrade.results.badgeCancelled"), tone: "warning" };
    case "interrupted": return { label: t("codex:degrade.results.badgeInterrupted"), tone: "warning" };
  }
}

const DegradeItemCard: React.FC<{
  readonly batch: CodexDegradeBatch;
  readonly item: CodexDegradeItem;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly accountExists: boolean;
  readonly isTaggedDegraded: boolean;
  readonly tagBusy: boolean;
  readonly onToggleDegradeTag: (accountId: string, label: string, taggedNow: boolean) => void;
  readonly onTraceFamilyChange: (cacheKey: string, familyPrediction: string | null) => void;
  readonly onOpenDetail: (
    item: CodexDegradeItem,
    artifact: CodexDegradeArtifact | null,
    traceReport: ModelTraceReport | null,
  ) => void;
}> = ({
  batch,
  item,
  privacyMode,
  nowMs,
  accountExists,
  isTaggedDegraded,
  tagBusy,
  onToggleDegradeTag,
  onTraceFamilyChange,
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
  const canRetry =
    item.status === "failed" || item.status === "cancelled" || item.status === "interrupted";
  const modelMismatch =
    Boolean(item.responseModel) &&
    item.responseModel!.toLowerCase() !== batch.model.toLowerCase();
  const canToggleTag = accountExists && item.status !== "queued" && item.status !== "running";

  useEffect(() => {
    onTraceFamilyChange(cacheKey, traceReport?.familyPrediction ?? null);
  }, [cacheKey, traceReport?.familyPrediction, onTraceFamilyChange]);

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

  return (
    <article
      data-testid={`codex-degrade-card-${item.accountId}`}
      className="flex flex-col gap-2 rounded-[12px] p-3"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border:
          item.status === "failed"
            ? "1px solid var(--motehalo-danger)"
            : item.status === "running"
              ? "1px solid var(--motehalo-accent)"
              : "1px solid var(--motehalo-border)",
      }}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {accountLabel}
          </div>
          {item.workspaceName && (
            <div className="truncate text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {item.workspaceName}
            </div>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {isTaggedDegraded && <MoteHaloBadge tone="danger">#{CODEX_DEGRADE_TAG}</MoteHaloBadge>}
          {item.planType && (
            <MoteHaloBadge tone={planBadgeTone(item.planType.toUpperCase())}>
              {item.planType.toUpperCase()}
            </MoteHaloBadge>
          )}
          <MoteHaloBadge tone={stBadge.tone}>{stBadge.label}</MoteHaloBadge>
        </div>
      </div>

      <div
        className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-mono text-[10px] tabular-nums"
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <span className="inline-flex items-center gap-1">
          <Clock size={10} />
          {formatElapsed(item, nowMs)}
        </span>
        {item.usage?.totalTokens ? <span>{item.usage.totalTokens} tok</span> : null}
        {item.responseModel ? (
          <span
            style={{
              color: item.reroutedFrom || modelMismatch ? "var(--motehalo-warning)" : "var(--motehalo-text-secondary)",
            }}
            title={item.reroutedFrom ? t("codex:degrade.results.reroutedTitle", { from: item.reroutedFrom, to: item.responseModel }) : undefined}
          >
            {item.reroutedFrom ? t("codex:degrade.results.reroutedShort", { from: item.reroutedFrom, to: item.responseModel }) : modelMismatch ? t("codex:degrade.results.actualModel", { model: item.responseModel }) : item.responseModel}
          </span>
        ) : null}
        {item.quota?.consumedPercent != null && (
          <span>{formatCodexWindowShortLabel(item.quota.windowMinutes || 300)} -{item.quota.consumedPercent.toFixed(1)}%</span>
        )}
      </div>

      {/* 主体展示区 */}
      {item.status === "queued" || item.status === "running" ? (
        <div
          className="flex h-[132px] flex-col items-center justify-center gap-1.5 overflow-hidden rounded-[9px] p-2.5 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-secondary)",
          }}
        >
          <Loader2
            size={16}
            className={item.status === "running" ? "shrink-0 animate-spin" : "shrink-0 opacity-50"}
            style={{ color: "var(--motehalo-accent)" }}
          />
          <span className="truncate font-medium">
            {item.status === "queued" ? t("codex:degrade.results.queuedWait") : formatRunningStageLabel(item)}
          </span>
          {item.status === "running" && item.replyPreview ? (
            <pre
              className="line-clamp-3 w-full overflow-hidden rounded-[6px] px-2 py-1 font-mono text-[10px] leading-4 whitespace-pre-wrap"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-tertiary)",
              }}
            >
              {item.replyPreview.slice(-220)}
            </pre>
          ) : null}
        </div>
      ) : item.status !== "completed" ? (
        <div
          className="flex h-[132px] flex-col justify-between gap-2 rounded-[9px] p-2.5 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-danger-soft)",
            color: "var(--motehalo-danger)",
          }}
        >
          <div className="flex items-start gap-1.5 overflow-y-auto">
            <AlertCircle size={13} className="mt-0.5 shrink-0" />
            <span className="break-words">{item.error || t("codex:degrade.results.unfinished")}</span>
          </div>
          {canRetry && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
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
          onClick={() => onOpenDetail(item, artifact, traceReport)}
          className="group relative h-[132px] w-full cursor-pointer overflow-hidden rounded-[9px] bg-white text-left"
          style={{ border: "1px solid var(--motehalo-border)" }}
        >
          <iframe
            title={t("codex:degrade.results.sandboxTitle", { label: accountLabel })}
            sandbox="allow-scripts"
            srcDoc={buildDegradeSandboxDocument(artifact.html)}
            className="pointer-events-none h-[520px] w-[720px] origin-top-left border-0"
            style={{ transform: "scale(0.36)" }}
          />
          <span className="absolute right-2 bottom-2 inline-flex items-center gap-1 rounded-[6px] bg-black/65 px-2 py-0.5 text-[10px] text-white opacity-90 transition-opacity group-hover:opacity-100">
            <Maximize2 size={10} />
            {t("codex:degrade.results.zoomPreview")}
          </span>
        </button>
      ) : batch.benchmarkId === "modeltrace" ? (
        <div
          className="flex h-[132px] flex-col justify-between rounded-[9px] p-2.5 text-[11px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        >
          {traceErr ? (
            <div style={{ color: "var(--motehalo-warning)" }}>{traceErr}</div>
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
              <div className="flex flex-col gap-1">
                {traceReport.results.slice(0, 3).map((r) => (
                  <div key={r.model} className="flex items-center gap-2 text-[10px]">
                    <span className="w-28 truncate font-mono" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {r.displayName}
                    </span>
                    <div className="h-1.5 flex-1 overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
                      <div
                        className="h-full rounded-full"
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
        </div>
      ) : (
        <div
          className="flex h-[132px] flex-col gap-1.5 overflow-hidden rounded-[9px] p-2.5 text-[11px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        >
          {score && (
            <div className="flex items-center justify-between gap-1.5">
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
              <span className="font-mono text-[10px]" style={{ color: "var(--motehalo-text-secondary)" }}>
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
        </div>
      )}

      {item.status !== "queued" && item.status !== "running" && (
        <div className="flex items-center justify-between gap-2 pt-0.5">
          {canToggleTag ? (
            <button
              type="button"
              disabled={tagBusy}
              data-testid={`codex-degrade-tag-btn-${item.accountId}`}
              onClick={() => onToggleDegradeTag(item.accountId, accountLabel, isTaggedDegraded)}
              className="motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors disabled:opacity-50"
              style={
                isTaggedDegraded
                  ? {
                      backgroundColor: "var(--motehalo-danger-soft)",
                      color: "var(--motehalo-danger)",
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
                <Loader2 size={11} className="animate-spin" />
              ) : isTaggedDegraded ? (
                <X size={11} />
              ) : (
                <ShieldAlert size={11} style={{ color: "var(--motehalo-danger)" }} />
              )}
              <span>{isTaggedDegraded ? t("codex:degrade.results.clearTagBtn", { tag: CODEX_DEGRADE_TAG }) : t("codex:degrade.results.addTagBtn", { tag: CODEX_DEGRADE_TAG })}</span>
            </button>
          ) : (
            <span className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {artifact?.html ? t("codex:degrade.results.hintZoom") : score ? t("codex:degrade.results.hintCheck") : t("codex:degrade.results.hintRemoved")}
            </span>
          )}
          {item.status === "completed" && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              icon={<Eye size={11} />}
              onClick={() => onOpenDetail(item, artifact, traceReport)}
            >
              {t("codex:degrade.results.viewDetail")}
            </MoteHaloButton>
          )}
        </div>
      )}
    </article>
  );
};

export interface CodexDegradeResultsTabProps {
  readonly batch: CodexDegradeBatch;
  readonly isActiveBatch: boolean;
  readonly privacyMode: boolean;
  readonly onCancel: () => void;
  readonly onNewTest: () => void;
  readonly onDismissActive: () => void;
}

export const CodexDegradeResultsTab: React.FC<CodexDegradeResultsTabProps> = ({
  batch,
  isActiveBatch,
  privacyMode,
  onCancel,
  onNewTest,
  onDismissActive,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const codexAccounts = useAIStore((s) => s.platforms.codex?.accounts);
  const batchUpdateTags = useAIStore((s) => s.batchUpdateTags);
  const artifacts = useCodexDegradeStore((s) => s.artifacts);
  const [nowMs, setNowMs] = useState(() => Date.now());
  // @ephemeral-state: 弹窗内 ModelTrace 异步分析命中家族映射（key 为 batchId:itemId）
  const [traceFamilyMap, setTraceFamilyMap] = useState<Record<string, string | null>>({});
  const [tagBusyMap, setTagBusyMap] = useState<Record<string, boolean>>({});
  const [batchTagBusy, setBatchTagBusy] = useState(false);
  const [detailState, setDetailState] = useState<{
    item: CodexDegradeItem;
    artifact: CodexDegradeArtifact | null;
    traceReport: ModelTraceReport | null;
  } | null>(null);

  const running = isCodexDegradeRunning(batch);
  useEffect(() => {
    if (!running) return;
    const timer = setInterval(() => setNowMs(Date.now()), 500);
    return () => clearInterval(timer);
  }, [running]);

  const accountTagsById = useMemo(() => {
    const map = new Map<string, readonly string[]>();
    for (const acc of codexAccounts ?? []) {
      map.set(acc.id, acc.tags ?? []);
    }
    return map;
  }, [codexAccounts]);

  const handleTraceFamilyChange = useCallback((cacheKey: string, family: string | null) => {
    setTraceFamilyMap((prev) => {
      if ((prev[cacheKey] ?? null) === family) return prev;
      return { ...prev, [cacheKey]: family };
    });
  }, []);

  const handleToggleOneTag = useCallback(
    async (accountId: string, label: string, taggedNow: boolean) => {
      if (tagBusyMap[accountId] || batchTagBusy) return;
      setTagBusyMap((prev) => ({ ...prev, [accountId]: true }));
      try {
        await applyCodexDegradeTag(
          batchUpdateTags,
          [accountId],
          taggedNow ? "remove" : "add",
          label,
        );
      } finally {
        setTagBusyMap((prev) => ({ ...prev, [accountId]: false }));
      }
    },
    [batchUpdateTags, tagBusyMap, batchTagBusy],
  );

  const handleBatchTag = useCallback(
    async (ids: readonly string[], mode: "add" | "remove") => {
      if (batchTagBusy || ids.length === 0) return;
      setBatchTagBusy(true);
      try {
        await applyCodexDegradeTag(batchUpdateTags, ids, mode);
      } finally {
        setBatchTagBusy(false);
      }
    },
    [batchUpdateTags, batchTagBusy],
  );

  const finishedExistingAccountIds = useMemo(() => {
    const ids: string[] = [];
    for (const it of batch.items) {
      if (it.status === "queued" || it.status === "running") continue;
      if (!accountTagsById.has(it.accountId)) continue;
      if (!ids.includes(it.accountId)) ids.push(it.accountId);
    }
    return ids;
  }, [batch.items, accountTagsById]);

  const taggedBatchIds = useMemo(
    () => finishedExistingAccountIds.filter((id) => hasCodexDegradeTag(accountTagsById.get(id))),
    [finishedExistingAccountIds, accountTagsById],
  );
  const untaggedBatchIds = useMemo(
    () => finishedExistingAccountIds.filter((id) => !hasCodexDegradeTag(accountTagsById.get(id))),
    [finishedExistingAccountIds, accountTagsById],
  );
  const suspiciousUntaggedIds = useMemo(() => {
    const untaggedSet = new Set(untaggedBatchIds);
    const out: string[] = [];
    for (const it of batch.items) {
      if (it.status !== "completed" || !untaggedSet.has(it.accountId)) continue;
      if (out.includes(it.accountId)) continue;
      const cacheKey = `${batch.id}:${it.id}`;
      const raw = artifacts[cacheKey]?.rawReply ?? it.replyPreview ?? "";
      const itemScore =
        batch.benchmarkId !== "modeltrace"
          ? gradeDegradeReply(batch.benchmarkId, batch.prompt, raw)
          : null;
      const traceFam = traceFamilyMap[cacheKey] ?? null;
      if (
        isCodexDegradeItemSuspicious(
          it,
          batch.model,
          itemScore,
          traceFam ? ({ familyPrediction: traceFam } as ModelTraceReport) : null,
        )
      ) {
        out.push(it.accountId);
      }
    }
    return out;
  }, [batch.id, batch.items, batch.benchmarkId, batch.prompt, batch.model, untaggedBatchIds, artifacts, traceFamilyMap]);

  const doneCount = countCodexDegradeCompleted(batch);
  const totalCount = batch.items.length;
  const pct = totalCount > 0 ? Math.round((doneCount / totalCount) * 100) : 0;
  const benchmark = resolveDegradeBenchmarkForBatch(batch.benchmarkId, batch.prompt);
  const failedCount = batch.items.filter((it) => it.status === "failed").length;

  const detailScore = useMemo(() => {
    if (!detailState || batch.benchmarkId === "modeltrace") return null;
    const reply = detailState.artifact?.rawReply ?? detailState.item.replyPreview ?? "";
    return gradeDegradeReply(batch.benchmarkId, batch.prompt, reply);
  }, [detailState, batch.benchmarkId, batch.prompt]);

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 text-xs">
      <div
        className="flex flex-col gap-2 rounded-[11px] px-3.5 py-2.5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
              {benchmark?.title ?? batch.benchmarkId}
            </span>
            <MoteHaloBadge tone="neutral">{batch.model}</MoteHaloBadge>
            <MoteHaloBadge tone="neutral">{batch.effort}</MoteHaloBadge>
            <MoteHaloBadge tone={running ? "accent" : failedCount > 0 ? "warning" : "success"}>
              {doneCount}/{totalCount} · {running ? t("codex:degrade.results.statusRunning") : batch.status === "cancelled" ? t("codex:degrade.results.statusCancelled") : t("codex:degrade.results.statusCompleted")}
            </MoteHaloBadge>
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            {running ? (
              <MoteHaloButton
                size="sm"
                variant="danger"
                disabled={batch.status === "cancelling"}
                icon={<Square size={11} />}
                data-testid="codex-degrade-cancel-btn"
                onClick={onCancel}
              >
                {batch.status === "cancelling" ? t("codex:degrade.results.cancelling") : t("codex:degrade.results.cancelBtn")}
              </MoteHaloButton>
            ) : (
              <MoteHaloButton size="sm" variant="secondary" onClick={onNewTest}>
                {t("codex:degrade.results.newTestBtn")}
              </MoteHaloButton>
            )}
            {isActiveBatch && !running && (
              <MoteHaloButton
                size="sm"
                variant="secondary"
                data-testid="codex-degrade-dismiss-active-btn"
                onClick={onDismissActive}
              >
                {t("codex:degrade.results.dismissBtn")}
              </MoteHaloButton>
            )}
          </div>
        </div>

        <MoteHaloProgressBar
          percent={pct}
          tone={running ? "accent" : failedCount > 0 ? "warning" : "success"}
          height={4}
        />

        {finishedExistingAccountIds.length > 0 && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 pt-1"
            style={{ borderTop: "1px solid var(--motehalo-border)" }}
          >
            <span className="inline-flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
              <Tag size={11} style={{ color: "var(--motehalo-danger)" }} />
              <span>
                {t("codex:degrade.results.tagQuickLabel", { tag: CODEX_DEGRADE_TAG })}
                {taggedBatchIds.length > 0 ? t("codex:degrade.results.taggedCount", { count: taggedBatchIds.length }) : ""}
              </span>
            </span>
            <div className="flex flex-wrap items-center gap-1.5">
              {suspiciousUntaggedIds.length > 0 && (
                <MoteHaloButton
                  size="sm"
                  variant="danger"
                  disabled={batchTagBusy}
                  data-testid="codex-degrade-tag-suspicious-btn"
                  icon={<ShieldAlert size={11} />}
                  onClick={() => void handleBatchTag(suspiciousUntaggedIds, "add")}
                >
                  {t("codex:degrade.results.tagSuspicious", { tag: CODEX_DEGRADE_TAG, count: suspiciousUntaggedIds.length })}
                </MoteHaloButton>
              )}
              {untaggedBatchIds.length > 0 && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  disabled={batchTagBusy}
                  data-testid="codex-degrade-tag-all-btn"
                  icon={<Tag size={11} />}
                  onClick={() => void handleBatchTag(untaggedBatchIds, "add")}
                >
                  {untaggedBatchIds.length === 1 ? t("codex:degrade.results.tagOne", { tag: CODEX_DEGRADE_TAG }) : t("codex:degrade.results.tagAll", { tag: CODEX_DEGRADE_TAG, count: untaggedBatchIds.length })}
                </MoteHaloButton>
              )}
              {taggedBatchIds.length > 0 && (
                <MoteHaloButton
                  size="sm"
                  variant="secondary"
                  disabled={batchTagBusy}
                  data-testid="codex-degrade-clear-tags-btn"
                  icon={<X size={11} />}
                  onClick={() => void handleBatchTag(taggedBatchIds, "remove")}
                >
                  {t("codex:degrade.results.clearTags", { tag: CODEX_DEGRADE_TAG, count: taggedBatchIds.length })}
                </MoteHaloButton>
              )}
            </div>
          </div>
        )}
      </div>

      <div
        className="grid min-h-0 flex-1 gap-2.5 overflow-y-auto pr-0.5"
        style={{
          gridTemplateColumns: "repeat(auto-fill, minmax(260px, 1fr))",
          alignContent: "start",
        }}
      >
        {batch.items.map((item) => {
          const accExists = accountTagsById.has(item.accountId);
          const isTagged = hasCodexDegradeTag(accountTagsById.get(item.accountId));
          return (
            <DegradeItemCard
              key={item.id}
              batch={batch}
              item={item}
              privacyMode={privacyMode}
              nowMs={nowMs}
              accountExists={accExists}
              isTaggedDegraded={isTagged}
              tagBusy={batchTagBusy || Boolean(tagBusyMap[item.accountId])}
              onToggleDegradeTag={(accId, label, taggedNow) =>
                void handleToggleOneTag(accId, label, taggedNow)
              }
              onTraceFamilyChange={handleTraceFamilyChange}
              onOpenDetail={(it, art, trace) =>
                setDetailState({ item: it, artifact: art, traceReport: trace })
              }
            />
          );
        })}
      </div>

      <CodexDegradeDetailModal
        open={Boolean(detailState)}
        onClose={() => setDetailState(null)}
        accountLabel={
          detailState
            ? maskIdentity(detailState.item.accountEmail || detailState.item.accountId, privacyMode)
            : ""
        }
        item={detailState?.item ?? null}
        artifact={detailState?.artifact ?? null}
        score={detailScore}
        traceReport={detailState?.traceReport ?? null}
        accountExists={detailState ? accountTagsById.has(detailState.item.accountId) : false}
        hasDegradeTag={
          detailState ? hasCodexDegradeTag(accountTagsById.get(detailState.item.accountId)) : false
        }
        tagBusy={
          detailState ? batchTagBusy || Boolean(tagBusyMap[detailState.item.accountId]) : false
        }
        onToggleDegradeTag={
          detailState
            ? () => {
                const accId = detailState.item.accountId;
                const label = maskIdentity(detailState.item.accountEmail || accId, privacyMode);
                const taggedNow = hasCodexDegradeTag(accountTagsById.get(accId));
                void handleToggleOneTag(accId, label, taggedNow);
              }
            : undefined
        }
        onCopyText={(text) => {
          void env.backend.call("host.writeClipboard", { text }).then(() => showMoteHaloToast(t("codex:degrade.results.copiedToast")));
        }}
      />
    </div>
  );
};
