import "../../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { ArrowLeft, Grid2x2, LayoutGrid, ShieldAlert, Square, Tag, X } from "lucide-react";
import { useAppEnvironment, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import { maskIdentity, useAIStore } from "@motehalo/ai-sdk";
import { CODEXTraceKeys } from "../../generated/traceKeys";
import {
  countCodexDegradeCompleted,
  isCodexDegradeRunning,
  type CodexDegradeArtifact,
  type CodexDegradeBatch,
  type CodexDegradeItem,
} from "../../types";
import { resolveDegradeBenchmarkForBatch } from "../engine/benchmarks";
import { CodexDegradeDetailModal } from "../CodexDegradeDetailModal";
import {
  applyCodexDegradeTag,
  CODEX_DEGRADE_TAG,
  hasCodexDegradeTag,
  isCodexDegradeItemSuspicious,
} from "../engine/degradeTagHelper";
import type { ModelTraceReport } from "../engine/modeltraceCore";
import { gradeDegradeReply } from "../engine/scoring";
import { loadDegradeArtifact, useCodexDegradeStore } from "../useCodexDegradeStore";
import { CodexDegradeItemCard } from "./CodexDegradeItemCard";

function formatCompactTokens(total: number): string {
  if (total >= 1000) return `${(total / 1000).toFixed(1)}k`;
  return String(total);
}

type ResultFilterMode = "all" | "completed" | "issue" | "tagged";

const CodexDegradeResultsSummary: React.FC<{
  readonly batch: CodexDegradeBatch;
  readonly benchmarkTitle: string;
  readonly running: boolean;
  readonly isHistoryView: boolean;
  readonly doneCount: number;
  readonly totalCount: number;
  readonly pct: number;
  readonly failedCount: number;
  readonly runningCount: number;
  readonly totalTokens: number;
  readonly avgSec: string | null;
  readonly density: "standard" | "compact";
  readonly filterMode: ResultFilterMode;
  readonly completedCount: number;
  readonly issueCount: number;
  readonly taggedBatchIds: readonly string[];
  readonly untaggedBatchIds: readonly string[];
  readonly suspiciousUntaggedIds: readonly string[];
  readonly hasFinishedExisting: boolean;
  readonly batchTagBusy: boolean;
  readonly onChangeDensity: (next: "standard" | "compact") => void;
  readonly onChangeFilter: (next: ResultFilterMode) => void;
  readonly onBatchTag: (ids: readonly string[], mode: "add" | "remove") => void;
  readonly onCancel: () => void;
  readonly onBackToHistory: () => void;
}> = ({
  batch,
  benchmarkTitle,
  running,
  isHistoryView,
  doneCount,
  totalCount,
  pct,
  failedCount,
  runningCount,
  totalTokens,
  avgSec,
  density,
  filterMode,
  completedCount,
  issueCount,
  taggedBatchIds,
  untaggedBatchIds,
  suspiciousUntaggedIds,
  hasFinishedExisting,
  batchTagBusy,
  onChangeDensity,
  onChangeFilter,
  onBatchTag,
  onCancel,
  onBackToHistory,
}) => {
  const hasFilters = batch.items.length > 1;
  const hasActions = hasFinishedExisting || running;
  return (
    <div
      className="flex flex-col gap-1.5 rounded-[11px] px-3 py-2"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div
        data-testid="codex-degrade-summary-row"
        className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5"
      >
        <div className="flex min-w-[min(100%,420px)] flex-1 items-center gap-1.5 overflow-hidden">
          {isHistoryView && (
            <button
              type="button"
              data-testid="codex-degrade-back-history-btn"
              onClick={onBackToHistory}
              className="motehalo-focus-ring mr-0.5 inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-[7px] px-2 text-[11px] font-medium transition-colors hover:brightness-95"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-secondary)",
                border: "1px solid var(--motehalo-border)",
              }}
            >
              <ArrowLeft size={12} />
              <span>{t("codex:degrade.results.backToHistory")}</span>
            </button>
          )}
          <span
            title={benchmarkTitle}
            className="min-w-0 truncate text-[12.5px] font-semibold"
            style={{ color: "var(--motehalo-text-primary)" }}
          >
            {benchmarkTitle}
          </span>
          <MoteHaloBadge tone="neutral" className="shrink-0">{batch.model}</MoteHaloBadge>
          <MoteHaloBadge tone="neutral" className="shrink-0">{batch.effort}</MoteHaloBadge>
          <MoteHaloBadge tone={running ? "accent" : failedCount > 0 ? "warning" : "success"} className="shrink-0">
            {doneCount}/{totalCount} · {pct}% · {running ? t("codex:degrade.results.statusRunning") : batch.status === "cancelled" ? t("codex:degrade.results.statusCancelled") : t("codex:degrade.results.statusCompleted")}
          </MoteHaloBadge>
          {runningCount > 0 && <MoteHaloBadge tone="accent" className="shrink-0">{t("codex:degrade.results.kpiRunning", { count: runningCount })}</MoteHaloBadge>}
          {totalTokens > 0 && (
            <span className="shrink-0 font-mono text-[10.5px] whitespace-nowrap tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("codex:degrade.results.kpiTokens", { tokens: formatCompactTokens(totalTokens) })}
            </span>
          )}
          {avgSec && (
            <span className="shrink-0 font-mono text-[10.5px] whitespace-nowrap tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("codex:degrade.results.kpiAvgTime", { sec: avgSec })}
            </span>
          )}
        </div>

        <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1.5">
          {hasFilters && (
            <div
              role="group"
              className="inline-flex h-7 items-center gap-0.5 rounded-full p-0.5"
              style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
            >
              {([
                { id: "all", label: `${t("codex:degrade.results.filterAll")} (${batch.items.length})` },
                { id: "completed", label: `${t("codex:degrade.results.filterCompleted")} (${completedCount})` },
                ...(issueCount > 0 ? [{ id: "issue", label: `${t("codex:degrade.results.filterIssue")} (${issueCount})` }] : []),
                ...(taggedBatchIds.length > 0
                  ? [{ id: "tagged", label: `${t("codex:degrade.results.filterTagged", { tag: CODEX_DEGRADE_TAG })} (${taggedBatchIds.length})` }]
                  : []),
              ] as readonly { readonly id: ResultFilterMode; readonly label: string }[]).map((pill) => {
                const active = filterMode === pill.id;
                return (
                  <button
                    key={pill.id}
                    type="button"
                    aria-pressed={active}
                    onClick={() => onChangeFilter(pill.id)}
                    className="inline-flex h-[22px] cursor-pointer items-center rounded-full px-2 text-[10.5px] font-medium whitespace-nowrap tabular-nums transition-[background-color,color,transform] duration-150 active:scale-[0.97]"
                    style={{
                      backgroundColor: active ? "var(--motehalo-accent-soft)" : "transparent",
                      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    }}
                  >
                    {pill.label}
                  </button>
                );
              })}
            </div>
          )}

          {hasFilters && (
            <span aria-hidden="true" className="hidden h-4 w-px shrink-0 lg:inline-block" style={{ backgroundColor: "var(--motehalo-border)" }} />
          )}

          <div
            role="group"
            aria-label={t("codex:degrade.results.densityAria")}
            className="inline-flex h-7 items-center gap-0.5 rounded-full p-0.5"
            style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
          >
            <button
              type="button"
              data-testid="codex-degrade-density-standard"
              aria-pressed={density === "standard"}
              title={t("codex:degrade.results.densityStandardTitle")}
              onClick={() => onChangeDensity("standard")}
              className="inline-flex h-[22px] cursor-pointer items-center gap-1 rounded-full px-2 text-[10.5px] font-medium whitespace-nowrap transition-[background-color,color,transform] duration-150 active:scale-[0.97]"
              style={{
                backgroundColor: density === "standard" ? "var(--motehalo-accent-soft)" : "transparent",
                color: density === "standard" ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              }}
            >
              <LayoutGrid size={10} />
              {t("codex:degrade.results.densityStandard")}
            </button>
            <button
              type="button"
              data-testid="codex-degrade-density-compact"
              aria-pressed={density === "compact"}
              title={t("codex:degrade.results.densityCompactTitle")}
              onClick={() => onChangeDensity("compact")}
              className="inline-flex h-[22px] cursor-pointer items-center gap-1 rounded-full px-2 text-[10.5px] font-medium whitespace-nowrap transition-[background-color,color,transform] duration-150 active:scale-[0.97]"
              style={{
                backgroundColor: density === "compact" ? "var(--motehalo-accent-soft)" : "transparent",
                color: density === "compact" ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              }}
            >
              <Grid2x2 size={10} />
              {t("codex:degrade.results.densityCompact")}
            </button>
          </div>

          {hasActions && (
            <span aria-hidden="true" className="hidden h-4 w-px shrink-0 lg:inline-block" style={{ backgroundColor: "var(--motehalo-border)" }} />
          )}

          {hasFinishedExisting && suspiciousUntaggedIds.length > 0 && (
            <MoteHaloButton
              size="sm"
              variant="danger"
              className="motehalo-animate-fade h-7 rounded-[7px] px-2 text-[11px] whitespace-nowrap"
              disabled={batchTagBusy}
              data-testid="codex-degrade-tag-suspicious-btn"
              icon={<ShieldAlert size={11} />}
              onClick={() => onBatchTag(suspiciousUntaggedIds, "add")}
            >
              {t("codex:degrade.results.tagSuspicious", { tag: CODEX_DEGRADE_TAG, count: suspiciousUntaggedIds.length })}
            </MoteHaloButton>
          )}
          {hasFinishedExisting && untaggedBatchIds.length > 0 && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              className="motehalo-animate-fade h-7 rounded-[7px] px-2 text-[11px] whitespace-nowrap"
              disabled={batchTagBusy}
              data-testid="codex-degrade-tag-all-btn"
              icon={<Tag size={11} />}
              onClick={() => onBatchTag(untaggedBatchIds, "add")}
            >
              {untaggedBatchIds.length === 1 ? t("codex:degrade.results.tagOne", { tag: CODEX_DEGRADE_TAG }) : t("codex:degrade.results.tagAll", { tag: CODEX_DEGRADE_TAG, count: untaggedBatchIds.length })}
            </MoteHaloButton>
          )}
          {hasFinishedExisting && taggedBatchIds.length > 0 && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              className="motehalo-animate-fade h-7 rounded-[7px] px-2 text-[11px] whitespace-nowrap"
              disabled={batchTagBusy}
              data-testid="codex-degrade-clear-tags-btn"
              icon={<X size={11} />}
              onClick={() => onBatchTag(taggedBatchIds, "remove")}
            >
              {t("codex:degrade.results.clearTags", { tag: CODEX_DEGRADE_TAG, count: taggedBatchIds.length })}
            </MoteHaloButton>
          )}
          {running && (
            <MoteHaloButton
              size="sm"
              variant="danger"
              className="h-7 rounded-[7px] px-2 text-[11px] whitespace-nowrap"
              disabled={batch.status === "cancelling"}
              icon={<Square size={11} />}
              data-testid="codex-degrade-cancel-btn"
              onClick={onCancel}
            >
              {batch.status === "cancelling" ? t("codex:degrade.results.cancelling") : t("codex:degrade.results.cancelBtn")}
            </MoteHaloButton>
          )}
        </div>
      </div>

      <MoteHaloProgressBar
        percent={pct}
        tone={running ? "accent" : failedCount > 0 ? "warning" : "success"}
        height={3}
      />
    </div>
  );
};

export interface CodexDegradeResultsTabProps {
  readonly batch: CodexDegradeBatch;
  readonly isHistoryView: boolean;
  readonly privacyMode: boolean;
  readonly onCancel: () => void;
  readonly onBackToHistory: () => void;
}

const EMPTY_ARTIFACTS: Readonly<Record<string, CodexDegradeArtifact>> = {};
const PREVIEW_HOVER_DELAY_MS = 120;

export const CodexDegradeResultsTab: React.FC<CodexDegradeResultsTabProps> = ({
  batch,
  isHistoryView,
  privacyMode,
  onCancel,
  onBackToHistory,
}) => {
  useAppLocale();
  const env = useAppEnvironment();
  const codexAccounts = useAIStore((s) => s.platforms.codex?.accounts);
  const batchUpdateTags = useAIStore((s) => s.batchUpdateTags);
  const benchmark = resolveDegradeBenchmarkForBatch(batch.benchmarkId, batch.prompt);
  const hasObjectiveRules = Boolean(benchmark?.rules && benchmark.rules.length > 0);
  const gradingArtifacts = useCodexDegradeStore((s) => (hasObjectiveRules ? s.artifacts : EMPTY_ARTIFACTS));
  const [nowMs, setNowMs] = useState(() => Date.now());
  // @ephemeral-state: 弹窗内 ModelTrace 异步分析报告映射（key 为 batchId:itemId）
  const [traceReportMap, setTraceReportMap] = useState<Record<string, ModelTraceReport | null>>({});
  const [tagBusyMap, setTagBusyMap] = useState<Record<string, boolean>>({});
  const [batchTagBusy, setBatchTagBusy] = useState(false);
  const tagBusyMapRef = useRef(tagBusyMap);
  tagBusyMapRef.current = tagBusyMap;
  const batchTagBusyRef = useRef(batchTagBusy);
  batchTagBusyRef.current = batchTagBusy;
  const gridScrollRef = useRef<HTMLDivElement | null>(null);
  const hoverTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [densityRaw, setDensityRaw] = useTraceString(CODEXTraceKeys.codexDegradeResultDensity);
  const density: "standard" | "compact" = densityRaw === "compact" ? "compact" : "standard";
  const isCompact = density === "compact";
  // @ephemeral-state: 结果页临时状态筛选
  const [filterMode, setFilterMode] = useState<ResultFilterMode>("all");
  const [detailItemId, setDetailItemId] = useState<string | null>(null);
  // @ephemeral-state: 网格内悬停激活播放的单个动画预览卡片 ID（全网格至多 1 张在播）
  const [playingItemId, setPlayingItemId] = useState<string | null>(null);

  useEffect(() => {
    setFilterMode("all");
    setDetailItemId(null);
    setPlayingItemId(null);
  }, [batch.id]);

  useEffect(() => {
    if (detailItemId) {
      if (hoverTimerRef.current) {
        clearTimeout(hoverTimerRef.current);
        hoverTimerRef.current = null;
      }
      setPlayingItemId(null);
    }
  }, [detailItemId]);

  useEffect(() => {
    const pauseAll = () => {
      if (hoverTimerRef.current) {
        clearTimeout(hoverTimerRef.current);
        hoverTimerRef.current = null;
      }
      setPlayingItemId(null);
    };
    const onVisibilityChange = () => {
      if (document.hidden) pauseAll();
    };
    document.addEventListener("visibilitychange", onVisibilityChange);
    window.addEventListener("blur", pauseAll);
    return () => {
      document.removeEventListener("visibilitychange", onVisibilityChange);
      window.removeEventListener("blur", pauseAll);
      if (hoverTimerRef.current) {
        clearTimeout(hoverTimerRef.current);
        hoverTimerRef.current = null;
      }
    };
  }, []);

  const handlePreviewHoverStart = useCallback((itemId: string) => {
    if (hoverTimerRef.current) {
      clearTimeout(hoverTimerRef.current);
      hoverTimerRef.current = null;
    }
    hoverTimerRef.current = setTimeout(() => {
      hoverTimerRef.current = null;
      if (!document.hidden) {
        setPlayingItemId(itemId);
      }
    }, PREVIEW_HOVER_DELAY_MS);
  }, []);

  const handlePreviewHoverEnd = useCallback((itemId: string) => {
    if (hoverTimerRef.current) {
      clearTimeout(hoverTimerRef.current);
      hoverTimerRef.current = null;
    }
    setPlayingItemId((prev) => (prev === itemId ? null : prev));
  }, []);

  const handleOpenDetail = useCallback((it: CodexDegradeItem) => {
    setDetailItemId(it.id);
  }, []);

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

  const handleTraceReportChange = useCallback((cacheKey: string, report: ModelTraceReport | null) => {
    setTraceReportMap((prev) => {
      if ((prev[cacheKey] ?? null) === report) return prev;
      return { ...prev, [cacheKey]: report };
    });
  }, []);

  const handleToggleOneTag = useCallback(
    async (accountId: string, label: string, taggedNow: boolean) => {
      if (tagBusyMapRef.current[accountId] || batchTagBusyRef.current) return;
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
    [batchUpdateTags],
  );

  const handleCardToggleDegradeTag = useCallback(
    (accId: string, label: string, taggedNow: boolean) => {
      void handleToggleOneTag(accId, label, taggedNow);
    },
    [handleToggleOneTag],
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
      const raw = gradingArtifacts[cacheKey]?.rawReply ?? it.replyPreview ?? "";
      const itemScore =
        hasObjectiveRules && batch.benchmarkId !== "modeltrace"
          ? gradeDegradeReply(batch.benchmarkId, batch.prompt, raw)
          : null;
      const traceReport = traceReportMap[cacheKey] ?? null;
      if (isCodexDegradeItemSuspicious(it, batch.model, itemScore, traceReport)) {
        out.push(it.accountId);
      }
    }
    return out;
  }, [batch.id, batch.items, batch.benchmarkId, batch.prompt, batch.model, hasObjectiveRules, untaggedBatchIds, gradingArtifacts, traceReportMap]);

  const doneCount = countCodexDegradeCompleted(batch);
  const totalCount = batch.items.length;
  const pct = totalCount > 0 ? Math.round((doneCount / totalCount) * 100) : 0;
  const failedCount = batch.items.filter((it) => it.status === "failed").length;
  const runningCount = batch.items.filter((it) => it.status === "running").length;
  const totalTokens = useMemo(
    () => batch.items.reduce((sum, it) => sum + (it.usage?.totalTokens ?? 0), 0),
    [batch.items],
  );
  const avgSec = useMemo(() => {
    const finished = batch.items.filter((it) => it.startedAt && it.finishedAt);
    if (finished.length === 0) return null;
    const sumMs = finished.reduce((acc, it) => acc + Math.max(0, (it.finishedAt ?? 0) - (it.startedAt ?? 0)), 0);
    return (sumMs / finished.length / 1000).toFixed(1);
  }, [batch.items]);
  const issueItemIds = useMemo(() => {
    const out = new Set<string>();
    const susSet = new Set(suspiciousUntaggedIds);
    for (const it of batch.items) {
      const mismatch = Boolean(it.responseModel) && it.responseModel!.toLowerCase() !== batch.model.toLowerCase();
      if (it.status !== "completed" || it.reroutedFrom || mismatch || susSet.has(it.accountId)) {
        out.add(it.id);
      }
    }
    return out;
  }, [batch.items, batch.model, suspiciousUntaggedIds]);

  const effectiveFilterMode: ResultFilterMode =
    (filterMode === "issue" && issueItemIds.size === 0) ||
    (filterMode === "tagged" && taggedBatchIds.length === 0)
      ? "all"
      : filterMode;

  const displayedItems = useMemo(() => {
    if (effectiveFilterMode === "all") return batch.items;
    if (effectiveFilterMode === "completed") return batch.items.filter((it) => it.status === "completed");
    if (effectiveFilterMode === "issue") return batch.items.filter((it) => issueItemIds.has(it.id));
    return batch.items.filter((it) => hasCodexDegradeTag(accountTagsById.get(it.accountId)));
  }, [batch.items, effectiveFilterMode, issueItemIds, accountTagsById]);

  const navigableItems = useMemo(
    () => displayedItems.filter((it) => it.status === "completed"),
    [displayedItems],
  );
  const detailItem = detailItemId ? batch.items.find((it) => it.id === detailItemId) ?? null : null;
  const detailCacheKey = detailItem ? `${batch.id}:${detailItem.id}` : "";
  const detailArtifact = useCodexDegradeStore((s) =>
    detailCacheKey ? s.artifacts[detailCacheKey] ?? null : null,
  );
  const detailTraceReport = detailCacheKey ? traceReportMap[detailCacheKey] ?? null : null;
  const detailNavIndex = detailItem ? navigableItems.findIndex((it) => it.id === detailItem.id) : -1;

  useEffect(() => {
    if (!detailItem || detailItem.status !== "completed" || detailArtifact) return;
    void loadDegradeArtifact(env.backend, batch.id, detailItem.id);
  }, [env.backend, batch.id, detailItem, detailArtifact]);

  const detailScore = useMemo(() => {
    if (!detailItem || batch.benchmarkId === "modeltrace") return null;
    const reply = detailArtifact?.rawReply ?? detailItem.replyPreview ?? "";
    return gradeDegradeReply(batch.benchmarkId, batch.prompt, reply);
  }, [detailItem, detailArtifact, batch.benchmarkId, batch.prompt]);

  return (
    <div className="flex h-full min-h-0 flex-col gap-2 text-xs">
      <CodexDegradeResultsSummary
        batch={batch}
        benchmarkTitle={benchmark?.title ?? batch.benchmarkId}
        running={running}
        isHistoryView={isHistoryView}
        doneCount={doneCount}
        totalCount={totalCount}
        pct={pct}
        failedCount={failedCount}
        runningCount={runningCount}
        totalTokens={totalTokens}
        avgSec={avgSec}
        density={density}
        filterMode={effectiveFilterMode}
        completedCount={batch.items.filter((i) => i.status === "completed").length}
        issueCount={issueItemIds.size}
        taggedBatchIds={taggedBatchIds}
        untaggedBatchIds={untaggedBatchIds}
        suspiciousUntaggedIds={suspiciousUntaggedIds}
        hasFinishedExisting={finishedExistingAccountIds.length > 0}
        batchTagBusy={batchTagBusy}
        onChangeDensity={setDensityRaw}
        onChangeFilter={setFilterMode}
        onBatchTag={(ids, mode) => void handleBatchTag(ids, mode)}
        onCancel={onCancel}
        onBackToHistory={onBackToHistory}
      />

      {displayedItems.length === 0 ? (
        <div
          className="motehalo-animate-stage-fast flex min-h-0 flex-1 flex-col items-center justify-center gap-2 rounded-[12px] text-[11.5px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
        >
          <span>{t("codex:degrade.results.noFilteredItems")}</span>
          {effectiveFilterMode !== "all" && (
            <MoteHaloButton size="sm" variant="secondary" onClick={() => setFilterMode("all")}>
              {t("codex:degrade.results.showAllBtn")}
            </MoteHaloButton>
          )}
        </div>
      ) : (
        <div
          ref={gridScrollRef}
          data-testid="codex-degrade-results-grid"
          data-density={density}
          className="grid min-h-0 flex-1 overflow-y-auto pr-0.5"
          style={{
            gridTemplateColumns: isCompact ? "repeat(auto-fill, minmax(225px, 1fr))" : "repeat(auto-fill, minmax(300px, 1fr))",
            gap: isCompact ? "8px" : "10px",
            alignContent: "start",
          }}
        >
          {displayedItems.map((item) => {
            const accExists = accountTagsById.has(item.accountId);
            const isTagged = hasCodexDegradeTag(accountTagsById.get(item.accountId));
            return (
              <CodexDegradeItemCard
                key={item.id}
                batch={batch}
                item={item}
                density={density}
                privacyMode={privacyMode}
                nowMs={item.status === "running" ? nowMs : 0}
                accountExists={accExists}
                isTaggedDegraded={isTagged}
                tagBusy={batchTagBusy || Boolean(tagBusyMap[item.accountId])}
                scrollRootRef={gridScrollRef}
                activePlay={!detailItem && playingItemId === item.id}
                onPreviewHoverStart={handlePreviewHoverStart}
                onPreviewHoverEnd={handlePreviewHoverEnd}
                onToggleDegradeTag={handleCardToggleDegradeTag}
                onTraceReportChange={handleTraceReportChange}
                onOpenDetail={handleOpenDetail}
              />
            );
          })}
        </div>
      )}

      <CodexDegradeDetailModal
        open={Boolean(detailItem)}
        onClose={() => setDetailItemId(null)}
        accountLabel={
          detailItem ? maskIdentity(detailItem.accountEmail || detailItem.accountId, privacyMode) : ""
        }
        item={detailItem}
        artifact={detailArtifact}
        score={detailScore}
        traceReport={detailTraceReport}
        navIndex={detailNavIndex}
        navTotal={navigableItems.length}
        onStepPrev={
          detailNavIndex > 0 ? () => setDetailItemId(navigableItems[detailNavIndex - 1]!.id) : undefined
        }
        onStepNext={
          detailNavIndex >= 0 && detailNavIndex < navigableItems.length - 1
            ? () => setDetailItemId(navigableItems[detailNavIndex + 1]!.id)
            : undefined
        }
        accountExists={detailItem ? accountTagsById.has(detailItem.accountId) : false}
        hasDegradeTag={detailItem ? hasCodexDegradeTag(accountTagsById.get(detailItem.accountId)) : false}
        tagBusy={detailItem ? batchTagBusy || Boolean(tagBusyMap[detailItem.accountId]) : false}
        onToggleDegradeTag={
          detailItem
            ? () => {
                const accId = detailItem.accountId;
                const label = maskIdentity(detailItem.accountEmail || accId, privacyMode);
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
