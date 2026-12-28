import "../../locales/zh-CN";
import React, { useMemo, useState } from "react";
import { AlertTriangle, BookOpen, Check, Lock, RefreshCw, Sparkles } from "lucide-react";
import { useTraceBool, useTraceString } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloInput, MoteHaloSelect, MoteHaloSwitch } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { CodexCliBanner, isCliInstallBusy, isCliReadyAndCompatible } from "../../cli/CodexCliBanner";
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

export function resolveDegradeSelection(
  models: readonly CodexModelOption[],
  modelRaw: string,
  effortRaw: string,
  defaultModel?: string,
) {
  const model = modelRaw.trim() || defaultModel?.trim() || CODEXTraceDefaults[CODEXTraceKeys.codexDegradeModel];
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
  readonly animationPrompt: string;
  readonly starting: boolean;
  readonly checkingCli: boolean;
  readonly checkingUpdate: boolean;
  readonly cliStatus: CodexCLIStatus | null;
  readonly models: readonly CodexModelOption[];
  readonly defaultModel?: string;
  readonly loadingModels: boolean;
  readonly onRefreshModels: () => void;
  readonly onChangeSelectedIds: (next: readonly string[]) => void;
  readonly onChangeCustomPrompt: (next: string) => void;
  readonly onChangeAnimationPrompt: (next: string) => void;
  readonly onStart: () => void;
  readonly onProbeCli: () => void;
  readonly onInstallCli: () => void;
  readonly onCancelInstallCli: () => void;
  readonly onCheckCliUpdate: () => void;
}

const CodexDegradeParamsCard: React.FC<{
  readonly models: readonly CodexModelOption[];
  readonly defaultModel?: string;
  readonly model: string;
  readonly modelRaw: string;
  readonly effort: string;
  readonly effortRaw: string;
  readonly availableEfforts: readonly string[];
  readonly concurrency: number;
  readonly refreshAfter: boolean;
  readonly customModelMode: boolean;
  readonly loadingModels: boolean;
  readonly starting: boolean;
  readonly onRefreshModels: () => void;
  readonly onToggleCustomModel: () => void;
  readonly onChangeModel: (nextModel: string) => void;
  readonly onChangeEffort: (nextEffort: string) => void;
  readonly onChangeConcurrency: (nextConcurrency: string) => void;
  readonly onChangeRefreshAfter: (next: boolean) => void;
}> = ({
  models,
  defaultModel,
  model,
  modelRaw,
  effort,
  effortRaw,
  availableEfforts,
  concurrency,
  refreshAfter,
  customModelMode,
  loadingModels,
  starting,
  onRefreshModels,
  onToggleCustomModel,
  onChangeModel,
  onChangeEffort,
  onChangeConcurrency,
  onChangeRefreshAfter,
}) => (
  <div
    className="flex shrink-0 flex-col gap-1.5 rounded-[12px] p-2 lg:gap-2.5 lg:p-3"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <div className="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1.2fr)_minmax(0,0.85fr)_minmax(0,1.05fr)] lg:gap-2.5">
      <div className="flex min-w-0 flex-col gap-1">
        <div className="flex items-center justify-between gap-1 px-0.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codex:degrade.setup.modelLabel")}
          </span>
          <div className="flex items-center gap-2">
            {!customModelMode && (
              <button
                type="button"
                disabled={loadingModels || starting}
                onClick={onRefreshModels}
                title={t("codex:degrade.setup.refreshModelsTitle")}
                className="inline-flex cursor-pointer items-center gap-1 text-[10px] hover:underline disabled:opacity-50"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                <RefreshCw size={9} className={loadingModels ? "animate-spin" : ""} />
                {t("codex:degrade.setup.refreshBtn")}
              </button>
            )}
            <button
              type="button"
              disabled={starting}
              onClick={onToggleCustomModel}
              className="cursor-pointer text-[10px] font-medium hover:underline disabled:opacity-50"
              style={{ color: "var(--motehalo-accent-text)" }}
            >
              {customModelMode ? t("codex:degrade.setup.useList") : t("codex:degrade.setup.manualInput")}
            </button>
          </div>
        </div>
        <div key={customModelMode ? "custom" : "select"} className="motehalo-animate-fade">
          {customModelMode ? (
            <MoteHaloInput
              data-testid="codex-degrade-model-input"
              value={modelRaw}
              disabled={starting}
              onChange={(e) => onChangeModel(e.target.value)}
              placeholder={model || t("codex:degrade.setup.modelPlaceholder")}
            />
          ) : (
            <MoteHaloSelect
              compact
              aria-label={t("codex:degrade.setup.modelLabel")}
              data-testid="codex-degrade-model-select"
              value={model}
              disabled={starting}
              style={{ backgroundColor: "var(--motehalo-surface)" }}
              onValueChange={(nextModel) => {
                const next = resolveDegradeSelection(models, nextModel, effortRaw, defaultModel);
                onChangeModel(next.model);
                if (next.effort !== effortRaw) onChangeEffort(next.effort);
              }}
              options={[
                ...models.map((p) => ({ value: p.id, label: p.displayName || p.id })),
                ...(!models.some((p) => p.id === model) ? [{ value: model, label: model }] : []),
              ]}
            />
          )}
        </div>
      </div>

      <div className="flex min-w-0 flex-col gap-1">
        <span className="px-0.5 text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("codex:degrade.setup.effortLabel")}
        </span>
        <MoteHaloSelect
          compact
          aria-label={t("codex:degrade.setup.effortLabel")}
          data-testid="codex-degrade-effort-select"
          value={effort}
          disabled={starting}
          style={{ backgroundColor: "var(--motehalo-surface)" }}
          onValueChange={onChangeEffort}
          options={availableEfforts.map((item) => ({ value: item, label: EFFORT_LABELS[item] ?? item }))}
        />
      </div>

      <div className="flex min-w-0 flex-col gap-1">
        <span className="px-0.5 text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("codex:degrade.setup.concurrencyLabel")}
        </span>
        <MoteHaloSelect
          compact
          aria-label={t("codex:degrade.setup.concurrencyLabel")}
          data-testid="codex-degrade-concurrency-select"
          value={String(concurrency)}
          disabled={starting}
          style={{ backgroundColor: "var(--motehalo-surface)" }}
          onValueChange={onChangeConcurrency}
          options={CODEX_DEGRADE_CONCURRENCY_OPTIONS.map(({ value, label }) => ({ value: String(value), label }))}
        />
      </div>
    </div>

    <div
      className="flex flex-wrap items-center justify-between gap-2 pt-2"
      style={{ borderTop: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center gap-2">
        <MoteHaloSwitch checked={refreshAfter} disabled={starting} onChange={onChangeRefreshAfter} ariaLabel={t("codex:degrade.setup.refreshAfterAria")} />
        <span className="text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("codex:degrade.setup.refreshAfterLabel")}
        </span>
      </div>
      {concurrency > 1 && (
        <span
          className="motehalo-animate-icon-pop inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10.5px] font-medium"
          style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning-text)" }}
        >
          <AlertTriangle size={11} />
          {t("codex:degrade.setup.sameIpWarn")}
        </span>
      )}
    </div>
  </div>
);

export const CodexDegradeSetupTab: React.FC<CodexDegradeSetupTabProps> = ({
  accounts,
  visibleAccounts,
  privacyMode,
  selectedIds,
  customPrompt,
  animationPrompt,
  starting,
  checkingCli,
  checkingUpdate,
  cliStatus,
  models,
  defaultModel,
  loadingModels,
  onRefreshModels,
  onChangeSelectedIds,
  onChangeCustomPrompt,
  onChangeAnimationPrompt,
  onStart,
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
  // @ephemeral-state: 参考解法折叠面板展开态
  const [refOpen, setRefOpen] = useState(false);

  const activeBenchmark = findDegradeBenchmark(benchmarkIdRaw) ?? CODEX_DEGRADE_BENCHMARKS[0]!;
  const { model, effort, availableEfforts } = resolveDegradeSelection(models, modelRaw, effortRaw, defaultModel);
  const concurrency = normalizeCodexDegradeConcurrency(concurrencyRaw);

  const nowMs = useMemo(() => Date.now(), [accounts, visibleAccounts]);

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

  const animationModified = activeBenchmark.id === "animation" && animationPrompt.trim().length > 0 && animationPrompt !== activeBenchmark.prompt;
  const displayedPrompt =
    activeBenchmark.id === "custom"
      ? customPrompt
      : activeBenchmark.id === "animation"
        ? animationPrompt || activeBenchmark.prompt
        : activeBenchmark.prompt;

  // CLI 已就绪且兼容时（含可升级态）仅在顶栏保留一处入口，避免新建页内双提示重复
  const showCliBanner =
    checkingCli ||
    isCliInstallBusy(cliStatus) ||
    (cliStatus !== null && !isCliReadyAndCompatible(cliStatus));
  const hasRefInfo = Boolean(activeBenchmark.reference || activeBenchmark.guidance || activeBenchmark.licenseNote);

  return (
    <div className="flex h-full min-h-0 flex-col gap-2.5 text-xs">
      {showCliBanner && (
        <div className="motehalo-animate-stage-fast shrink-0">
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
        </div>
      )}

      <div className="grid min-h-0 flex-1 grid-cols-1 gap-2 overflow-y-auto pr-0.5 lg:grid-cols-[minmax(0,1.22fr)_minmax(0,0.78fr)] lg:gap-3 lg:overflow-hidden lg:pr-0">
        <div className="flex shrink-0 flex-col gap-1.5 lg:min-h-0 lg:shrink lg:gap-2.5 lg:overflow-hidden">
          <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 px-0.5">
            <div className="flex items-center gap-1.5">
              <span className="text-[12px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("codex:degrade.setup.bankLabel")}
              </span>
              <span
                className="rounded-full px-1.5 py-0.5 font-mono text-[10px] font-semibold tabular-nums"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
              >
                {visibleBenchmarks.length}
              </span>
            </div>
            <div
              className="inline-flex flex-nowrap items-center gap-0.5 overflow-x-auto rounded-full p-0.5"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
            >
              {CATEGORY_TABS.map((cat) => {
                const active = categoryFilter === cat.id;
                return (
                  <button
                    key={cat.id}
                    type="button"
                    aria-pressed={active}
                    disabled={starting}
                    onClick={() => setCategoryFilter(cat.id)}
                    className="h-6 shrink-0 cursor-pointer rounded-full px-2.5 text-[11px] font-medium whitespace-nowrap transition-[background-color,color,box-shadow,transform] duration-150 active:scale-[0.97] disabled:opacity-50"
                    style={{
                      backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
                      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                      boxShadow: active ? "var(--motehalo-shadow-pill)" : undefined,
                    }}
                  >
                    {cat.label}
                  </button>
                );
              })}
            </div>
          </div>

          <div
            key={categoryFilter}
            className="motehalo-animate-stage-fast grid max-h-[96px] grid-cols-1 gap-1 overflow-y-auto rounded-[12px] p-1.5 sm:grid-cols-2 lg:min-h-[140px] lg:max-h-none lg:flex-1 lg:gap-2 lg:p-2"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
              alignContent: "start",
            }}
          >
            {visibleBenchmarks.map((b) => {
              const selected = b.id === activeBenchmark.id;
              return (
                <button
                  key={b.id}
                  type="button"
                  aria-pressed={selected}
                  disabled={starting}
                  data-testid={`codex-degrade-bench-${b.id}`}
                  onClick={() => {
                    setBenchmarkIdRaw(b.id);
                    setRefOpen(false);
                  }}
                  className="motehalo-focus-ring group flex cursor-pointer flex-col gap-1 rounded-[10px] px-2.5 py-1.5 text-left transition-all hover:border-[var(--motehalo-border-strong)] hover:bg-[var(--motehalo-surface)] disabled:opacity-60 lg:gap-1.5 lg:px-3 lg:py-2.5"
                  style={{
                    backgroundColor: selected ? "var(--motehalo-surface)" : "transparent",
                    border: selected ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                    boxShadow: selected
                      ? "0 0 0 2px var(--motehalo-accent-soft), var(--motehalo-shadow-pill)"
                      : undefined,
                  }}
                >
                  <div className="flex items-center justify-between gap-1.5">
                    <div className="flex min-w-0 items-center gap-1.5">
                      {selected && (
                        <span
                          className="motehalo-animate-icon-pop inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full"
                          style={{ backgroundColor: "var(--motehalo-accent)", color: "var(--motehalo-on-accent)" }}
                        >
                          <Check size={10} strokeWidth={3} />
                        </span>
                      )}
                      <span
                        className="truncate text-[12px] font-semibold"
                        style={{ color: selected ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)" }}
                      >
                        {b.title}
                      </span>
                    </div>
                    <MoteHaloBadge tone={b.source === "Magpie" ? "purple" : b.source === "Cockpit" ? "accent" : "neutral"}>
                      {b.source}
                    </MoteHaloBadge>
                  </div>
                  <div className="line-clamp-1 text-[10.5px] leading-[1.4] lg:line-clamp-2 lg:leading-[1.45]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {b.summary}
                  </div>
                </button>
              );
            })}
          </div>

          <div className="flex shrink-0 flex-col gap-1.5">
            <div className="flex items-center justify-between gap-2 px-0.5">
              <div className="flex items-center gap-1.5">
                <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {t("codex:degrade.setup.promptLabel")}
                </span>
                <span
                  className="inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 text-[10px] font-medium"
                  style={{
                    backgroundColor: activeBenchmark.editablePrompt ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                    color: activeBenchmark.editablePrompt ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)",
                  }}
                >
                  {!activeBenchmark.editablePrompt && <Lock size={9} />}
                  {activeBenchmark.editablePrompt ? t("codex:degrade.setup.promptEditable") : t("codex:degrade.setup.promptLocked")}
                </span>
                {animationModified && (
                  <button
                    type="button"
                    disabled={starting}
                    data-testid="codex-degrade-reset-prompt"
                    onClick={() => onChangeAnimationPrompt("")}
                    className="motehalo-animate-icon-pop cursor-pointer text-[10px] font-medium hover:underline disabled:opacity-50"
                    style={{ color: "var(--motehalo-accent-text)" }}
                  >
                    {t("codex:degrade.setup.resetPrompt")}
                  </button>
                )}
              </div>
              <div className="flex items-center gap-2">
                <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {activeBenchmark.shortBadge}
                </span>
                {hasRefInfo && (
                  <button
                    type="button"
                    onClick={() => setRefOpen((v) => !v)}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-full px-2 py-0.5 text-[10.5px] font-medium transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                    style={{
                      color: refOpen ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                      backgroundColor: refOpen ? "var(--motehalo-accent-soft)" : "transparent",
                    }}
                  >
                    <BookOpen size={10} />
                    {t("codex:degrade.setup.refToggle")}
                  </button>
                )}
              </div>
            </div>
            <div className="flex flex-col">
              {activeBenchmark.id === "modeltrace" ? (
                <div
                  key="modeltrace"
                  data-testid="codex-degrade-prompt-input"
                  className="motehalo-animate-fade flex items-center gap-2 rounded-[10px] px-3 py-2.5 text-[11px] leading-relaxed"
                  style={{
                    backgroundColor: "var(--motehalo-purple-soft)",
                    color: "var(--motehalo-text-secondary)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                >
                  <Sparkles size={14} className="shrink-0" style={{ color: "var(--motehalo-purple)" }} />
                  <span>{t("codex:degrade.setup.modeltraceHint")}</span>
                </div>
              ) : (
                <textarea
                  key={activeBenchmark.id}
                  data-testid="codex-degrade-prompt-input"
                  rows={3}
                  readOnly={!activeBenchmark.editablePrompt}
                  disabled={starting}
                  value={displayedPrompt}
                  title={activeBenchmark.editablePrompt ? t("codex:degrade.setup.promptShortcutHint") : undefined}
                  onKeyDown={(e) => {
                    if ((e.ctrlKey || e.metaKey) && e.key === "Enter" && !starting && selectedIds.length > 0) {
                      e.preventDefault();
                      onStart();
                    }
                  }}
                  onChange={(e) => {
                    if (activeBenchmark.id === "animation") onChangeAnimationPrompt(e.target.value);
                    else onChangeCustomPrompt(e.target.value);
                  }}
                  placeholder={t("codex:degrade.setup.promptPlaceholder")}
                  className="motehalo-animate-fade h-[44px] w-full resize-none rounded-[10px] px-3 py-1.5 font-mono text-[11px] leading-relaxed outline-none transition-colors focus:border-[var(--motehalo-accent)] lg:h-[74px] lg:py-2"
                  style={{
                    backgroundColor: activeBenchmark.editablePrompt ? "var(--motehalo-surface)" : "var(--motehalo-surface-subtle)",
                    color: "var(--motehalo-text-primary)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                />
              )}
              {hasRefInfo && (
                <div
                  data-testid="codex-degrade-ref-panel"
                  data-open={refOpen ? "true" : "false"}
                  aria-hidden={!refOpen}
                  className={`motehalo-collapse ${refOpen ? "" : "pointer-events-none"}`}
                >
                  <div className="motehalo-collapse-inner">
                    <div className="pt-1.5">
                      <div
                        className="flex max-h-[96px] flex-col gap-1 overflow-y-auto rounded-[10px] px-3 py-2 text-[10.5px] leading-relaxed"
                        style={{
                          backgroundColor: "var(--motehalo-surface-subtle)",
                          border: "1px solid var(--motehalo-border)",
                          color: "var(--motehalo-text-secondary)",
                        }}
                      >
                        {activeBenchmark.reference && <div>{t("codex:degrade.setup.refAnswer", { text: activeBenchmark.reference })}</div>}
                        {activeBenchmark.guidance && <div>{t("codex:degrade.setup.refGuidance", { text: activeBenchmark.guidance })}</div>}
                        {activeBenchmark.licenseNote && (
                          <div style={{ color: "var(--motehalo-text-tertiary)" }}>
                            {t("codex:degrade.setup.refLicense", { text: activeBenchmark.licenseNote })}
                          </div>
                        )}
                      </div>
                    </div>
                  </div>
                </div>
              )}
            </div>
          </div>

          <CodexDegradeParamsCard
            models={models}
            defaultModel={defaultModel}
            model={model}
            modelRaw={modelRaw}
            effort={effort}
            effortRaw={effortRaw}
            availableEfforts={availableEfforts}
            concurrency={concurrency}
            refreshAfter={refreshAfter}
            customModelMode={customModelMode}
            loadingModels={loadingModels}
            starting={starting}
            onRefreshModels={onRefreshModels}
            onToggleCustomModel={() => setCustomModelMode((v) => !v)}
            onChangeModel={setModelRaw}
            onChangeEffort={setEffortRaw}
            onChangeConcurrency={setConcurrencyRaw}
            onChangeRefreshAfter={setRefreshAfter}
          />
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
