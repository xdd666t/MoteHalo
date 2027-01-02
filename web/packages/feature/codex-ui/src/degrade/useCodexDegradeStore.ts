import "../locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import { useSyncExternalStore } from "react";
import type { BackendClient } from "@motehalo/app-desktop-ipc";
import {
  isCodexDegradeRunning,
  type CodexDegradeArtifact,
  type CodexDegradeBatch,
} from "../types";

export type CodexDegradeView = "setup" | "results" | "history";

export interface CodexDegradeStoreSnapshot {
  readonly visible: boolean;
  readonly view: CodexDegradeView;
  readonly active: CodexDegradeBatch | null;
  readonly inspectBatch: CodexDegradeBatch | null;
  readonly selectedAccountIds: readonly string[];
  readonly customPrompt: string;
  readonly animationPrompt: string;
  readonly starting: boolean;
  readonly artifacts: Readonly<Record<string, CodexDegradeArtifact>>;
  readonly artifactErrors: Readonly<Record<string, string>>;
}

let state: CodexDegradeStoreSnapshot = {
  visible: false,
  view: "setup",
  active: null,
  inspectBatch: null,
  selectedAccountIds: [],
  customPrompt: "",
  animationPrompt: "",
  starting: false,
  artifacts: {},
  artifactErrors: {},
};

const dismissedIds = new Set<string>();
const listeners = new Set<() => void>();
let pollTimer: ReturnType<typeof setInterval> | null = null;
let pollInFlight = false;
const artifactInFlight = new Map<string, Promise<CodexDegradeArtifact | null>>();

function notify(): void {
  for (const fn of listeners) fn();
}

function setState(patch: Partial<CodexDegradeStoreSnapshot>): void {
  state = { ...state, ...patch };
  notify();
}

function artifactCacheKey(batchId: string, itemId: string): string {
  return `${batchId}:${itemId}`;
}

function subscribeCodexDegradeStore(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function getCodexDegradeSnapshot(): CodexDegradeStoreSnapshot {
  return state;
}

export function useCodexDegradeStore<T>(selector: (s: CodexDegradeStoreSnapshot) => T): T {
  return useSyncExternalStore(
    subscribeCodexDegradeStore,
    () => selector(getCodexDegradeSnapshot()),
    () => selector(getCodexDegradeSnapshot()),
  );
}

export function receiveDegradeBatch(batch: CodexDegradeBatch): void {
  if (dismissedIds.has(batch.id)) return;
  const curActive = state.active;
  const nextActive =
    !curActive || curActive.id === batch.id
      ? !curActive || batch.revision >= curActive.revision
        ? batch
        : curActive
      : batch.createdAt >= curActive.createdAt
        ? batch
        : curActive;

  const curInspect = state.inspectBatch;
  const nextInspect =
    curInspect && curInspect.id === batch.id && batch.revision >= curInspect.revision
      ? batch
      : curInspect;

  setState({ active: nextActive, inspectBatch: nextInspect });
}

export function openDegradeFromToolbar(preselectedIds?: readonly string[]): void {
  const active = state.active;
  if (active && (isCodexDegradeRunning(active) || state.starting || !preselectedIds?.length)) {
    setState({ visible: true, view: "results", inspectBatch: null });
    return;
  }
  setState({
    visible: true,
    view: "setup",
    inspectBatch: null,
    ...(preselectedIds ? { selectedAccountIds: [...preselectedIds] } : {}),
  });
}

export function openDegradeFromFloating(): void {
  if (!state.active) {
    setState({ visible: true, view: "setup", inspectBatch: null });
    return;
  }
  setState({ visible: true, view: "results", inspectBatch: null });
}

export function minimizeDegradeDialog(): void {
  setState({ visible: false });
}

export function setDegradeView(view: CodexDegradeView): void {
  setState({
    visible: true,
    view,
    inspectBatch: null,
  });
}

export function setDegradeSelectedAccounts(ids: readonly string[]): void {
  setState({ selectedAccountIds: [...ids] });
}

export function setDegradeCustomPrompt(prompt: string): void {
  setState({ customPrompt: prompt });
}

export function setDegradeAnimationPrompt(prompt: string): void {
  setState({ animationPrompt: prompt });
}

export function showDegradeHistoryBatch(batch: CodexDegradeBatch): void {
  const nextBatch =
    state.active?.id === batch.id && state.active.revision > batch.revision ? state.active : batch;
  setState({
    visible: true,
    view: "results",
    inspectBatch: nextBatch.id === state.active?.id ? null : nextBatch,
  });
}

export function reuseDegradeBatchConfig(batch: CodexDegradeBatch): boolean {
  if (state.starting || isCodexDegradeRunning(state.active)) return false;
  const uniqueIds = Array.from(new Set(batch.items.map((it) => it.accountId)));
  setState({
    visible: true,
    view: "setup",
    inspectBatch: null,
    selectedAccountIds: uniqueIds,
    ...(batch.benchmarkId === "custom" ? { customPrompt: batch.prompt } : {}),
    ...(batch.benchmarkId === "animation" ? { animationPrompt: batch.prompt } : {}),
  });
  return true;
}

export async function syncActiveDegradeFromBackend(backend: BackendClient): Promise<void> {
  if (pollInFlight) return;
  pollInFlight = true;
  try {
    const res = await backend.call("codex.degradeActive", {});
    if (res?.batch) {
      receiveDegradeBatch(res.batch);
    } else if (state.active && isCodexDegradeRunning(state.active)) {
      const latest = await backend.call("codex.degradeGetBatch", { batchId: state.active.id });
      receiveDegradeBatch(latest);
    }
  } catch {
    // 忽略瞬时轮询抖动，避免干扰后台任务
  } finally {
    pollInFlight = false;
  }
}

export function ensureDegradePolling(
  backend: BackendClient,
  onFinished?: (batch: CodexDegradeBatch) => void,
): () => void {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
  const active = state.active;
  if (!active || !isCodexDegradeRunning(active)) {
    return () => {};
  }
  let prevRunning = true;
  pollTimer = setInterval(() => {
    void syncActiveDegradeFromBackend(backend).then(() => {
      const cur = state.active;
      if (prevRunning && cur && !isCodexDegradeRunning(cur)) {
        prevRunning = false;
        if (pollTimer) {
          clearInterval(pollTimer);
          pollTimer = null;
        }
        onFinished?.(cur);
      }
    });
  }, 800);
  return () => {
    if (pollTimer) {
      clearInterval(pollTimer);
      pollTimer = null;
    }
  };
}

export async function startDegradeBatch(
  backend: BackendClient,
  input: {
    readonly accountIds: readonly string[];
    readonly benchmarkId: string;
    readonly prompt?: string;
    readonly model: string;
    readonly reasoningEffort?: string;
    readonly concurrency?: number;
    readonly refreshAfter?: boolean;
  },
): Promise<CodexDegradeBatch> {
  if (state.starting) {
    throw new Error(t("codex:degrade.store.submitting"));
  }
  setState({ starting: true });
  try {
    const batch = await backend.call("codex.degradeStart", {
      accountIds: [...input.accountIds],
      benchmarkId: input.benchmarkId,
      prompt: input.prompt,
      model: input.model,
      reasoningEffort: input.reasoningEffort,
      concurrency: input.concurrency,
      refreshAfter: input.refreshAfter,
    });
    dismissedIds.delete(batch.id);
    setState({
      active: batch,
      inspectBatch: null,
      visible: true,
      view: "results",
    });
    return batch;
  } finally {
    setState({ starting: false });
  }
}

export async function retryDegradeBatchItem(
  backend: BackendClient,
  batchId: string,
  itemId: string,
): Promise<CodexDegradeBatch> {
  const key = artifactCacheKey(batchId, itemId);
  const nextArtifacts = { ...state.artifacts };
  delete nextArtifacts[key];
  const nextErrors = { ...state.artifactErrors };
  delete nextErrors[key];
  setState({ artifacts: nextArtifacts, artifactErrors: nextErrors });

  const batch = await backend.call("codex.degradeRetryItem", { batchId, itemId });
  dismissedIds.delete(batch.id);
  receiveDegradeBatch(batch);
  return batch;
}

export async function cancelDegradeBatch(
  backend: BackendClient,
  batchId: string,
): Promise<CodexDegradeBatch> {
  const batch = await backend.call("codex.degradeCancel", { batchId });
  receiveDegradeBatch(batch);
  return batch;
}

export async function dismissDegradeBatch(
  backend: BackendClient,
  batchId: string,
): Promise<void> {
  await backend.call("codex.degradeDismiss", { batchId });
  dismissedIds.add(batchId);
  setState({
    active: state.active?.id === batchId ? null : state.active,
    inspectBatch: state.inspectBatch?.id === batchId ? null : state.inspectBatch,
    visible: false,
  });
}

export function clearDegradeDeletedBatch(batchId: string): void {
  dismissedIds.add(batchId);
  setState({
    active: state.active?.id === batchId ? null : state.active,
    inspectBatch: state.inspectBatch?.id === batchId ? null : state.inspectBatch,
  });
}

export function clearAllDegradeLocalState(): void {
  const cur = state.active;
  if (cur && isCodexDegradeRunning(cur)) {
    setState({ inspectBatch: null, artifacts: {}, artifactErrors: {} });
    return;
  }
  setState({ active: null, inspectBatch: null, artifacts: {}, artifactErrors: {} });
}

export async function loadDegradeArtifact(
  backend: BackendClient,
  batchId: string,
  itemId: string,
): Promise<CodexDegradeArtifact | null> {
  const key = artifactCacheKey(batchId, itemId);
  if (state.artifacts[key]) return state.artifacts[key]!;
  const pending = artifactInFlight.get(key);
  if (pending) return pending;

  const req = backend
    .call("codex.degradeArtifact", { batchId, itemId })
    .then((art) => {
      const nextErrs = { ...state.artifactErrors };
      delete nextErrs[key];
      setState({
        artifacts: { ...state.artifacts, [key]: art },
        artifactErrors: nextErrs,
      });
      return art;
    })
    .catch((err) => {
      setState({
        artifactErrors: {
          ...state.artifactErrors,
          [key]: err instanceof Error ? err.message : t("codex:degrade.store.readArtifactFailed"),
        },
      });
      return null;
    })
    .finally(() => {
      artifactInFlight.delete(key);
    });

  artifactInFlight.set(key, req);
  return req;
}

export function resetCodexDegradeStoreForTest(): void {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
  pollInFlight = false;
  artifactInFlight.clear();
  dismissedIds.clear();
  state = {
    visible: false,
    view: "setup",
    active: null,
    inspectBatch: null,
    selectedAccountIds: [],
    customPrompt: "",
    animationPrompt: "",
    starting: false,
    artifacts: {},
    artifactErrors: {},
  };
  notify();
}
