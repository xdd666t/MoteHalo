import "../../locales/zh-CN";
import React, { useMemo, useState } from "react";
import { AlertTriangle, ChevronDown, RefreshCw } from "lucide-react";
import { useTraceBool, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloInput, MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { CodexCliBanner } from "../../cli/CodexCliBanner";
import { isCodexWakeupEligible } from "../../wakeup/CodexWakeupDialog";
import { resolveHourlyPct } from "../../wakeup/CodexWakeupParts";
import { CODEXTraceDefaults, CODEXTraceKeys } from "../../generated/traceKeys";
import {
  CODEX_DEGRADE_CONCURRENCY_OPTIONS,
  normalizeCodexDegradeConcurrency,
  type CodexCLIStatus,
  type CodexModelOption,
  type CodexPayload,
  type CodexQuota,
} from "../../types";
import {
  CODEX_DEGRADE_BENCHMARKS,
  findDegradeBenchmark,
  type DegradeBenchmarkCategory,
} from "../engine/benchmarks";
import { CodexDegradeAccountPicker } from "../CodexDegradeAccountPicker";
import { hasCodexDegradeTag } from "../engine/degradeTagHelper";

type CodexAccount = PublicAccountEnvelope<CodexPayload, CodexQuota>;

const EFFORT_LABELS: Record<string, string> = {
  get low() { return t("codex:wakeup.effortLow"); },
  get medium() { return t("codex:wakeup.effortMedium"); },
  get high() { return t("codex:wakeup.effortHigh"); },
  get xhigh() { return t("codex:wakeup.effortXhigh"); },
  get max() { return t("codex:wakeup.effortMax"); },
  get ultra() { return t("codex:wakeup.effortUltra"); },
};

export function resolveDegradeSelection(models: readonly CodexModelOption[], modelRaw: string, effortRaw: string) {
  const model = modelRaw.trim() || CODEXTraceDefaults[CODEXTraceKeys.codexDegradeModel];
  const preset = models.find((item) => item.id === model);
  const availableEfforts = preset?.supportedEfforts.length ? preset.supportedEfforts : Object.keys(EFFORT_LABELS);
  const preferred = effortRaw.trim() || CODEXTraceDefaults[CODEXTraceKeys.codexDegradeReasoningEffort];
  const effort = [preferred, preset?.defaultEffort].find((value) => value && availableEfforts.includes(value))
    ?? availableEfforts[0] ?? preferred;
  return { model, effort, availableEfforts };
}

const CATEGORY_TABS: readonly { id: "all" | DegradeBenchmarkCategory; label: string }[] = [
  { id: "all", get label() { return t("codex:degrade.setup.catAll"); } },
  { id: "visual", get label() { return t("codex:degrade.setup.catVisual"); } },
  { id: "fingerprint", get label() { return t("codex:degrade.setup.catFingerprint"); } },
  { id: "reasoning", get label() { return t("codex:degrade.setup.catReasoning"); } },
  { id: "custom", get label() { return t("codex:degrade.setup.catCustom"); } },
];

export interface CodexDegradeSetupTabProps {
  readonly accounts: readonly CodexAccount[];
  readonly visibleAccounts: readonly CodexAccount[];
  readonly privacyMode: boolean;
  readonly selectedIds: readonly string[];
  readonly customPrompt: string;
  readonly starting: boolean;
  readonly checkingCli: boolean;
  readonly checkingUpdate: boolean;
  readonly cliStatus: CodexCLIStatus | null;
  readonly models: readonly CodexModelOption[];
  readonly loadingModels: boolean;
  readonly onRefreshModels: () => void;
  readonly onChangeSelectedIds: (next: readonly string[]) => void;
  readonly onChangeCustomPrompt: (next: string) => void;
  readonly onProbeCli: () => void;
  readonly onInstallCli: () => void;
  readonly onCancelInstallCli: () => void;
  readonly onCheckCliUpdate: () => void;
}

export const CodexDegradeSetupTab: React.FC<CodexDegradeSetupTabProps> = ({
  accounts,
  visibleAccounts,
  privacyMode,
  selectedIds,
  customPrompt,
  starting,
  checkingCli,
  checkingUpdate,
  cliStatus,
  models,
  loadingModels,
  onRefreshModels,
  onChangeSelectedIds,
  onChangeCustomPrompt,
  onProbeCli,
  onInstallCli,
  onCancelInstallCli,
  onCheckCliUpdate,
}) => {
  useAppLocale();
  const [benchmarkIdRaw, setBenchmarkIdRaw] = useTraceString(CODEXTraceKeys.codexDegradeBenchmarkId);
  const [modelRaw, setModelRaw] = useTraceString(CODEXTraceKeys.codexDegradeModel);
  const [effortRaw, setEffortRaw] = useTraceString(CODEXTraceKeys.codexDegradeReasoningEffort);
  const [concurrencyRaw, setConcurrencyRaw] = useTraceString(CODEXTraceKeys.codexDegradeConcurrency);
  const [refreshAfter, setRefreshAfter] = useTraceBool(CODEXTraceKeys.codexDegradeRefreshAfter);

  // @ephemeral-state: 弹窗新建检测区临时题库分类筛选与账号搜索词
  const [categoryFilter, setCategoryFilter] = useState<"all" | DegradeBenchmarkCategory>("all");
  // @ephemeral-state: 弹窗新建检测账号过滤词
  const [accountSearch, setAccountSearch] = useState("");
  const [customModelMode, setCustomModelMode] = useState(false);
  // @ephemeral-state: 可编辑题型（非 custom）的本地编辑标记
  const [animationEdited, setAnimationEdited] = useState(false);

  const activeBenchmark = findDegradeBenchmark(benchmarkIdRaw) ?? CODEX_DEGRADE_BENCHMARKS[0]!;
  const { model, effort, availableEfforts } = resolveDegradeSelection(models, modelRaw, effortRaw);
  const concurrency = normalizeCodexDegradeConcurrency(concurrencyRaw);

  const nowMs = Date.now();

  const eligibleAccounts = useMemo(() => {
    const base = visibleAccounts.length > 0 ? visibleAccounts : accounts;
    const list = base.filter(isCodexWakeupEligible);
    const finalList = list.length > 0 ? list.slice() : accounts.filter(isCodexWakeupEligible);
    finalList.sort((a, b) => {
      const diff = resolveHourlyPct(b, nowMs) - resolveHourlyPct(a, nowMs);
      if (diff !== 0) return diff;
      return (a.identity || a.displayName || a.id).localeCompare(b.identity || b.displayName || b.id);
    });
    return finalList;
  }, [accounts, visibleAccounts, nowMs]);

  const filteredAccounts = useMemo(() => {
    const q = accountSearch.trim().toLowerCase();
    if (!q) return eligibleAccounts;
    return eligibleAccounts.filter((acc) =>
      [acc.identity, acc.displayName, acc.payload?.accountName, acc.payload?.planType, acc.notes]
        .filter(Boolean)
        .join(" ")
        .toLowerCase()
        .includes(q),
    );
  }, [eligibleAccounts, accountSearch]);

  const visibleBenchmarks = useMemo(
    () => (categoryFilter === "all" ? CODEX_DEGRADE_BENCHMARKS : CODEX_DEGRADE_BENCHMARKS.filter((b) => b.category === categoryFilter)),
    [categoryFilter],
  );

  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds]);
  const fullQuotaIds = useMemo(
    () => eligibleAccounts.filter((a) => resolveHourlyPct(a, nowMs) >= 100).map((a) => a.id),
    [eligibleAccounts, nowMs],
  );
  const nonDegradedIds = useMemo(
    () => eligibleAccounts.filter((a) => !hasCodexDegradeTag(a.tags)).map((a) => a.id),
    [eligibleAccounts],
  );
  const hasAnyTaggedDegraded = nonDegradedIds.length < eligibleAccounts.length;
  const allFilteredSelected = filteredAccounts.length > 0 && filteredAccounts.every((a) => selectedSet.has(a.id));

  const displayedPrompt =
    activeBenchmark.id === "custom"
      ? customPrompt
      : activeBenchmark.id === "animation" && (animationEdited || customPrompt.trim().length > 0)
        ? customPrompt
        : activeBenchmark.prompt;

  return (
    <div className="flex h-full min-h-0 flex-col gap-2.5 text-xs">
      <CodexCliBanner
        testIdPrefix="codex-degrade"
        checkingCli={checkingCli}
        checkingUpdate={checkingUpdate}
        cliStatus={cliStatus}
        readyTitle={t("codex:degrade.setup.cliReadyTitle")}
        readyHint={t("codex:degrade.setup.cliReadyHint")}
        onProbeCli={onProbeCli}
        onInstallCli={onInstallCli}
        onCancelInstallCli={onCancelInstallCli}
        onCheckUpdate={onCheckCliUpdate}
      />

      <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 lg:grid-cols-[minmax(0,1.18fr)_minmax(0,0.82fr)]">
        <div className="flex min-h-0 flex-col gap-2.5 overflow-y-auto pr-0.5">
          <div className="flex flex-wrap items-center justify-between gap-1.5">
            <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("codex:degrade.setup.bankLabel")}
            </span>
            <div className="flex flex-wrap items-center gap-1">
              {CATEGORY_TABS.map((cat) => {
                const active = categoryFilter === cat.id;
                return (
                  <button
                    key={cat.id}
                    type="button"
                    onClick={() => setCategoryFilter(cat.id)}
                    className="h-6 cursor-pointer rounded-[6px] px-2 text-[10.5px] font-medium transition-colors"
                    style={{
                      backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                      color: active ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
                      border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                    }}
                  >
                    {cat.label}
                  </button>
                );
              })}
            </div>
          </div>

          <div
            className="grid max-h-[168px] grid-cols-1 gap-1.5 overflow-y-auto rounded-[11px] p-1.5 sm:grid-cols-2"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            {visibleBenchmarks.map((b) => {
              const selected = b.id === activeBenchmark.id;
              return (
                <button
                  key={b.id}
                  type="button"
                  disabled={starting}
                  data-testid={`codex-degrade-bench-${b.id}`}
                  onClick={() => {
                    setBenchmarkIdRaw(b.id);
                    setAnimationEdited(false);
                    if (b.id === "animation") onChangeCustomPrompt("");
                  }}
                  className="flex cursor-pointer flex-col gap-1 rounded-[8px] px-2.5 py-2 text-left transition-colors disabled:opacity-60"
                  style={{
                    backgroundColor: selected ? "var(--motehalo-surface)" : "transparent",
                    border: selected ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                    boxShadow: selected ? "var(--motehalo-shadow-pill)" : undefined,
                  }}
                >
                  <div className="flex items-center justify-between gap-1.5">
                    <span className="truncate text-[11.5px] font-semibold" style={{ color: selected ? "var(--motehalo-accent)" : "var(--motehalo-text-primary)" }}>
                      {b.title}
                    </span>
                    <MoteHaloBadge tone={b.source === "Magpie" ? "purple" : b.source === "Cockpit" ? "accent" : "neutral"}>
                      {b.source}
                    </MoteHaloBadge>
                  </div>
                  <div className="line-clamp-2 text-[10px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>{b.summary}</div>
                </button>
              );
            })}
          </div>

          <div className="flex flex-col gap-1">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("codex:degrade.setup.promptLabel")}{activeBenchmark.editablePrompt ? t("codex:degrade.setup.promptEditable") : t("codex:degrade.setup.promptLocked")}
              </span>
              <span className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{activeBenchmark.shortBadge}</span>
            </div>
            <textarea
              data-testid="codex-degrade-prompt-input"
              rows={3}
              readOnly={!activeBenchmark.editablePrompt}
              disabled={starting}
              value={displayedPrompt}
              onChange={(e) => {
                if (activeBenchmark.id === "animation") setAnimationEdited(true);
                onChangeCustomPrompt(e.target.value);
              }}
              placeholder={t("codex:degrade.setup.promptPlaceholder")}
              className="w-full resize-y rounded-[9px] px-2.5 py-2 font-mono text-[11px] leading-relaxed outline-none"
              style={{
                backgroundColor: activeBenchmark.editablePrompt ? "var(--motehalo-surface)" : "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-primary)",
                border: "1px solid var(--motehalo-border)",
                minHeight: "74px",
                maxHeight: "150px",
              }}
            />
          </div>

          {(activeBenchmark.reference || activeBenchmark.guidance || activeBenchmark.licenseNote) && (
            <details className="rounded-[9px] px-2.5 py-1.5 text-[11px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
              <summary className="flex cursor-pointer list-none items-center justify-between font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                <span>{t("codex:degrade.setup.refSummary")}</span>
                <ChevronDown size={13} />
              </summary>
              <div className="mt-1.5 flex flex-col gap-1 text-[10.5px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {activeBenchmark.reference && <div>{t("codex:degrade.setup.refAnswer", { text: activeBenchmark.reference })}</div>}
                {activeBenchmark.guidance && <div>{t("codex:degrade.setup.refGuidance", { text: activeBenchmark.guidance })}</div>}
                {activeBenchmark.licenseNote && <div>{t("codex:degrade.setup.refLicense", { text: activeBenchmark.licenseNote })}</div>}
              </div>
            </details>
          )}

          <div className="flex flex-col gap-2 rounded-[10px] p-2.5 sm:flex-row sm:flex-wrap" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
            <label className="flex flex-col gap-1 sm:min-w-[7rem] sm:flex-1">
              <div className="flex items-center justify-between gap-1">
                <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:degrade.setup.modelLabel")}</span>
                <div className="flex items-center gap-2">
                  {!customModelMode && (
                    <button
                      type="button"
                      disabled={loadingModels || starting}
                      onClick={onRefreshModels}
                      title={t("codex:degrade.setup.refreshModelsTitle")}
                      className="inline-flex cursor-pointer items-center gap-0.5 text-[10px] hover:underline disabled:opacity-50"
                      style={{ color: "var(--motehalo-text-secondary)" }}
                    >
                      <RefreshCw size={9} className={loadingModels ? "animate-spin" : ""} />
                      {t("codex:degrade.setup.refreshBtn")}
                    </button>
                  )}
                  <button type="button" onClick={() => setCustomModelMode((v) => !v)} className="cursor-pointer text-[10px] underline" style={{ color: "var(--motehalo-accent)" }}>
                    {customModelMode ? t("codex:degrade.setup.useList") : t("codex:degrade.setup.manualInput")}
                  </button>
                </div>
              </div>
              {customModelMode ? (
                <MoteHaloInput data-testid="codex-degrade-model-input" value={model} disabled={starting} onChange={(e) => setModelRaw(e.target.value)} placeholder={t("codex:degrade.setup.modelPlaceholder")} />
              ) : (
                <select
                  data-testid="codex-degrade-model-select"
                  value={model}
                  disabled={starting}
                  onChange={(e) => {
                    const next = resolveDegradeSelection(models, e.target.value, effortRaw);
                    setModelRaw(next.model);
                    if (next.effort !== effortRaw) setEffortRaw(next.effort);
                  }}
                  className="h-8 rounded-[8px] px-2 text-xs outline-none"
                  style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
                >
                  {models.map((p) => (<option key={p.id} value={p.id}>{p.displayName || p.id}</option>))}
                  {!models.some((p) => p.id === model) && <option value={model}>{model}</option>}
                </select>
              )}
            </label>

            <label className="flex flex-col gap-1 sm:min-w-[7rem] sm:flex-1">
              <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:degrade.setup.effortLabel")}</span>
              <select
                data-testid="codex-degrade-effort-select"
                value={effort}
                disabled={starting}
                onChange={(e) => setEffortRaw(e.target.value)}
                className="h-8 rounded-[8px] px-2 text-xs outline-none"
                style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
              >
                {availableEfforts.map((item) => (<option key={item} value={item}>{EFFORT_LABELS[item] ?? item}</option>))}
              </select>
            </label>

            <label className="flex flex-col gap-1 sm:min-w-max sm:flex-1">
              <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:degrade.setup.concurrencyLabel")}</span>
              <select
                data-testid="codex-degrade-concurrency-select"
                value={String(concurrency)}
                disabled={starting}
                onChange={(e) => setConcurrencyRaw(e.target.value)}
                className="h-8 rounded-[8px] px-2 text-xs outline-none"
                style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
              >
                {CODEX_DEGRADE_CONCURRENCY_OPTIONS.map(({ value, label }) => (
                  <option key={value} value={value}>{label}</option>
                ))}
              </select>
            </label>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 px-0.5">
            <div className="flex items-center gap-2">
              <MoteHaloSwitch checked={refreshAfter} onChange={setRefreshAfter} ariaLabel={t("codex:degrade.setup.refreshAfterAria")} />
              <span className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:degrade.setup.refreshAfterLabel")}</span>
            </div>
            {concurrency > 1 && (
              <span className="inline-flex items-center gap-1 text-[10.5px]" style={{ color: "var(--motehalo-warning)" }}>
                <AlertTriangle size={11} />
                {t("codex:degrade.setup.sameIpWarn")}
              </span>
            )}
          </div>
        </div>

        <CodexDegradeAccountPicker
          eligibleAccounts={eligibleAccounts}
          filteredAccounts={filteredAccounts}
          selectedIds={selectedIds}
          selectedSet={selectedSet}
          fullQuotaIds={fullQuotaIds}
          nonDegradedIds={nonDegradedIds}
          hasAnyTaggedDegraded={hasAnyTaggedDegraded}
          allFilteredSelected={allFilteredSelected}
          accountSearch={accountSearch}
          starting={starting}
          privacyMode={privacyMode}
          nowMs={nowMs}
          onSearchChange={setAccountSearch}
          onChangeSelectedIds={onChangeSelectedIds}
        />
      </div>
    </div>
  );
};
