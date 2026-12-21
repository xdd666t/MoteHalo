import "../../locales/zh-CN";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { Grid2x2, LayoutGrid, ShieldAlert, Square, Tag, X } from "lucide-react";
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
import { useCodexDegradeStore } from "../useCodexDegradeStore";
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
  readonly isActiveBatch: boolean;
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
  readonly onNewTest: () => void;
  readonly onDismissActive: () => void;
}> = ({
  batch,
  benchmarkTitle,
  running,
  isActiveBatch,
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
  onNewTest,
  onDismissActive,
}) => (
  <div
    className="flex flex-col gap-1.5 rounded-[11px] px-3 py-2"
    style={{
      backgroundColor: "var(--motehalo-surface-subtle)",
      border: "1px solid var(--motehalo-border)",
    }}
  >
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
        <span className="truncate text-[12.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {benchmarkTitle}
        </span>
        <MoteHaloBadge tone="neutral">{batch.model}</MoteHaloBadge>
        <MoteHaloBadge tone="neutral">{batch.effort}</MoteHaloBadge>
        <MoteHaloBadge tone={running ? "accent" : failedCount > 0 ? "warning" : "success"}>
          {doneCount}/{totalCount} · {pct}% · {running ? t("codex:degrade.results.statusRunning") : batch.status === "cancelled" ? t("codex:degrade.results.statusCancelled") : t("codex:degrade.results.statusCompleted")}
        </MoteHaloBadge>
        {runningCount > 0 && <MoteHaloBadge tone="accent">{t("codex:degrade.results.kpiRunning", { count: runningCount })}</MoteHaloBadge>}
        {totalTokens > 0 && (
          <span className="font-mono text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:degrade.results.kpiTokens", { tokens: formatCompactTokens(totalTokens) })}
          </span>
        )}
        {avgSec && (
          <span className="font-mono text-[10.5px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codex:degrade.results.kpiAvgTime", { sec: avgSec })}
          </span>
        )}
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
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
            onClick={() => onChangeDensity("standard")}
            className="inline-flex h-[22px] cursor-pointer items-center gap-1 rounded-full px-2 text-[10.5px] font-medium transition-colors"
            style={{
              backgroundColor: density === "standard" ? "var(--motehalo-accent-soft)" : "transparent",
              color: density === "standard" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
            }}
          >
            <LayoutGrid size={10} />
            {t("codex:degrade.results.densityStandard")}
          </button>
          <button
            type="button"
            data-testid="codex-degrade-density-compact"
            aria-pressed={density === "compact"}
            onClick={() => onChangeDensity("compact")}
            className="inline-flex h-[22px] cursor-pointer items-center gap-1 rounded-full px-2 text-[10.5px] font-medium transition-colors"
            style={{
              backgroundColor: density === "compact" ? "var(--motehalo-accent-soft)" : "transparent",
              color: density === "compact" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
            }}
          >
            <Grid2x2 size={10} />
            {t("codex:degrade.results.densityCompact")}
          </button>
        </div>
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
      height={3}
    />

    {(hasFinishedExisting || batch.items.length > 1) && (
      <div
        className="flex flex-wrap items-center justify-between gap-2 pt-1"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        {batch.items.length > 1 ? (
          <div className="flex flex-wrap items-center gap-1">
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
                  onClick={() => onChangeFilter(pill.id)}
                  className="h-6 cursor-pointer rounded-full px-2.5 text-[10.5px] font-medium tabular-nums transition-colors"
                  style={{
                    backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
                    color: active ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                    border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid transparent",
                    boxShadow: active ? "var(--motehalo-shadow-pill)" : undefined,
                  }}
                >
                  {pill.label}
                </button>
              );
            })}
          </div>
        ) : (
          <span className="inline-flex items-center gap-1.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
            <Tag size={11} style={{ color: "var(--motehalo-danger)" }} />
            <span>
              {t("codex:degrade.results.tagQuickLabel", { tag: CODEX_DEGRADE_TAG })}
              {taggedBatchIds.length > 0 ? t("codex:degrade.results.taggedCount", { count: taggedBatchIds.length }) : ""}
            </span>
          </span>
        )}
        {hasFinishedExisting && (
          <div className="flex flex-wrap items-center gap-1.5">
            {suspiciousUntaggedIds.length > 0 && (
              <MoteHaloButton
                size="sm"
                variant="danger"
                disabled={batchTagBusy}
                data-testid="codex-degrade-tag-suspicious-btn"
                icon={<ShieldAlert size={11} />}
                onClick={() => onBatchTag(suspiciousUntaggedIds, "add")}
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
                onClick={() => onBatchTag(untaggedBatchIds, "add")}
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
                onClick={() => onBatchTag(taggedBatchIds, "remove")}
              >
                {t("codex:degrade.results.clearTags", { tag: CODEX_DEGRADE_TAG, count: taggedBatchIds.length })}
              </MoteHaloButton>
            )}
          </div>
        )}
      </div>
    )}
  </div>
);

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
  const [densityRaw, setDensityRaw] = useTraceString(CODEXTraceKeys.codexDegradeResultDensity);
  const density: "standard" | "compact" = densityRaw === "compact" ? "compact" : "standard";
  const isCompact = density === "compact";
  // @ephemeral-state: 结果页临时状态筛选
  const [filterMode, setFilterMode] = useState<ResultFilterMode>("all");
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

  const displayedItems = useMemo(() => {
    if (filterMode === "all") return batch.items;
    if (filterMode === "completed") return batch.items.filter((it) => it.status === "completed");
    if (filterMode === "issue") return batch.items.filter((it) => issueItemIds.has(it.id));
    return batch.items.filter((it) => hasCodexDegradeTag(accountTagsById.get(it.accountId)));
  }, [batch.items, filterMode, issueItemIds, accountTagsById]);

  const detailScore = useMemo(() => {
    if (!detailState || batch.benchmarkId === "modeltrace") return null;
    const reply = detailState.artifact?.rawReply ?? detailState.item.replyPreview ?? "";
    return gradeDegradeReply(batch.benchmarkId, batch.prompt, reply);
  }, [detailState, batch.benchmarkId, batch.prompt]);

  return (
    <div className="flex h-full min-h-0 flex-col gap-2 text-xs">
      <CodexDegradeResultsSummary
        batch={batch}
        benchmarkTitle={benchmark?.title ?? batch.benchmarkId}
        running={running}
        isActiveBatch={isActiveBatch}
        doneCount={doneCount}
        totalCount={totalCount}
        pct={pct}
        failedCount={failedCount}
        runningCount={runningCount}
        totalTokens={totalTokens}
        avgSec={avgSec}
        density={density}
        filterMode={filterMode}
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
        onNewTest={onNewTest}
        onDismissActive={onDismissActive}
      />

      {displayedItems.length === 0 ? (
        <div
          className="flex min-h-0 flex-1 items-center justify-center rounded-[12px] text-[11.5px]"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
        >
          {t("codex:degrade.results.noFilteredItems")}
        </div>
      ) : (
        <div
          data-testid="codex-degrade-results-grid"
          data-density={density}
          className="grid min-h-0 flex-1 overflow-y-auto pr-0.5"
          style={{
            gridTemplateColumns: isCompact ? "repeat(auto-fill, minmax(260px, 1fr))" : "repeat(auto-fill, minmax(350px, 1fr))",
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
      )}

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
