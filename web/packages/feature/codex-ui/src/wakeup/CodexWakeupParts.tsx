import "../locales/zh-CN";
import React from "react";
import { AlertCircle, CheckCircle2, RefreshCw, Search } from "lucide-react";
import { MoteHaloBadge, MoteHaloInput, MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { maskIdentity, planBadgeTone, quotaTone, type PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { codexPlanLabel, getCodexWindowLabels, getEffectiveCodexQuota } from "../codexHelpers";
import type { CodexModelOption, CodexPayload, CodexQuota, CodexWakeupRecord } from "../types";

type CodexAccount = PublicAccountEnvelope<CodexPayload, CodexQuota>;
export type WakeupSortBy = "hourly" | "weekly" | "email";

const EFFORT_LABEL_KEYS: Record<string, string> = {
  low: "codex:wakeup.effortLow",
  medium: "codex:wakeup.effortMedium",
  high: "codex:wakeup.effortHigh",
  xhigh: "codex:wakeup.effortXhigh",
  max: "codex:wakeup.effortMax",
  ultra: "codex:wakeup.effortUltra",
};

export function resolveHourlyPct(acc: CodexAccount, nowMs: number): number {
  const eff = getEffectiveCodexQuota(acc.quota, nowMs);
  if (eff?.hourly) return eff.hourly.percentage;
  if (acc.quota?.hourlyPresent) return acc.quota.hourlyPercentage;
  return -1;
}

export function resolveWeeklyPct(acc: CodexAccount, nowMs: number): number {
  const eff = getEffectiveCodexQuota(acc.quota, nowMs);
  if (eff?.weekly) return eff.weekly.percentage;
  if (acc.quota?.weeklyPresent) return acc.quota.weeklyPercentage;
  return -1;
}

export function buildDuplicateAccountLabelCounts(
  accounts: readonly CodexAccount[],
  privacyMode: boolean,
): Map<string, number> {
  const counts = new Map<string, number>();
  for (const acc of accounts) {
    const key = `${maskIdentity(acc.identity || acc.displayName || acc.id, privacyMode)}|${acc.payload?.accountName ?? ""}`;
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  return counts;
}

export const CodexWakeupModelConfigBar: React.FC<{
  readonly models: readonly CodexModelOption[];
  readonly loadingModels: boolean;
  readonly model: string;
  readonly effort: string;
  readonly availableEfforts: readonly string[];
  readonly prompt: string;
  readonly running: boolean;
  readonly onRefreshModels: () => void;
  readonly onSelectModel: (m: string) => void;
  readonly onSelectEffort: (e: string) => void;
  readonly onChangePrompt: (p: string) => void;
}> = ({
  models,
  loadingModels,
  model,
  effort,
  availableEfforts,
  prompt,
  running,
  onRefreshModels,
  onSelectModel,
  onSelectEffort,
  onChangePrompt,
}) => {
  useAppLocale();
  return (
  <div
    className="grid grid-cols-1 gap-2.5 rounded-[11px] p-2.5 sm:grid-cols-3"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <div className="flex flex-col gap-1">
      <div className="flex items-center justify-between gap-1">
        <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:wakeup.modelLabel")}</span>
        <button
          type="button"
          disabled={loadingModels || running}
          onClick={onRefreshModels}
          title={t("codex:wakeup.refreshModelsTitle")}
          className="inline-flex cursor-pointer items-center gap-0.5 text-[10px] hover:underline disabled:opacity-50"
          style={{ color: "var(--motehalo-accent-text)" }}
        >
          <RefreshCw size={9} className={loadingModels ? "animate-spin" : ""} />
          {t("codex:wakeup.refreshBtn")}
        </button>
      </div>
      <MoteHaloSelect
        compact
        aria-label={t("codex:wakeup.modelLabel")}
        data-testid="codex-wakeup-model-select"
        value={model}
        disabled={running}
        style={{ backgroundColor: "var(--motehalo-surface)" }}
        className="rounded-[8px] pl-2.5 pr-2 text-xs"
        onValueChange={onSelectModel}
        options={[
          ...models.map((preset) => ({ value: preset.id, label: preset.displayName || preset.id })),
          ...(!models.some((p) => p.id === model) ? [{ value: model, label: model }] : []),
        ]}
      />
    </div>

    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:wakeup.effortLabel")}</span>
      <MoteHaloSelect
        compact
        aria-label={t("codex:wakeup.effortLabel")}
        data-testid="codex-wakeup-effort-select"
        value={effort}
        disabled={running}
        style={{ backgroundColor: "var(--motehalo-surface)" }}
        className="rounded-[8px] pl-2.5 pr-2 text-xs"
        onValueChange={onSelectEffort}
        options={availableEfforts.map((item) => ({
          value: item,
          label: EFFORT_LABEL_KEYS[item] ? t(EFFORT_LABEL_KEYS[item]) : item,
        }))}
      />
    </div>

    <label className="flex flex-col gap-1">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>{t("codex:wakeup.promptLabel")}</span>
      <MoteHaloInput
        data-testid="codex-wakeup-prompt-input"
        value={prompt}
        disabled={running}
        onChange={(e) => onChangePrompt(e.target.value)}
        placeholder={t("codex:wakeup.promptPlaceholder")}
      />
    </label>
  </div>
  );
};

export const CodexWakeupAccountSection: React.FC<{
  readonly accountSearch: string;
  readonly sortBy: WakeupSortBy;
  readonly running: boolean;
  readonly filteredAccounts: readonly CodexAccount[];
  readonly selectedSet: ReadonlySet<string>;
  readonly fullQuotaIds: readonly string[];
  readonly allFilteredSelected: boolean;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly recordByAccountId: ReadonlyMap<string, CodexWakeupRecord>;
  readonly onSearchChange: (q: string) => void;
  readonly onSortChange: (s: WakeupSortBy) => void;
  readonly onSelectFullQuota: () => void;
  readonly onToggleSelectAll: () => void;
  readonly onToggleAccount: (id: string) => void;
}> = ({
  accountSearch,
  sortBy,
  running,
  filteredAccounts,
  selectedSet,
  fullQuotaIds,
  allFilteredSelected,
  privacyMode,
  nowMs,
  recordByAccountId,
  onSearchChange,
  onSortChange,
  onSelectFullQuota,
  onToggleSelectAll,
  onToggleAccount,
}) => {
  useAppLocale();
  const dupLabels = React.useMemo(
    () => buildDuplicateAccountLabelCounts(filteredAccounts, privacyMode),
    [filteredAccounts, privacyMode],
  );
  return (
  <>
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div
        className="flex h-8 min-w-[180px] flex-1 items-center rounded-[8px] px-2.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <Search size={12} className="mr-1.5 shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
        <input
          type="text"
          data-testid="codex-wakeup-search"
          value={accountSearch}
          onChange={(e) => onSearchChange(e.target.value)}
          placeholder={t("codex:wakeup.searchPlaceholder")}
          className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
          style={{ color: "var(--motehalo-text-primary)" }}
        />
      </div>

      <div className="flex flex-wrap items-center gap-1">
        {(
          [
            { id: "hourly", label: t("codex:wakeup.sortHourly") },
            { id: "weekly", label: t("codex:wakeup.sortWeekly") },
            { id: "email", label: t("codex:wakeup.sortEmail") },
          ] as const
        ).map((opt) => (
          <button
            key={opt.id}
            type="button"
            data-testid={`codex-wakeup-sort-${opt.id}`}
            onClick={() => onSortChange(opt.id)}
            className="h-7 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors"
            style={{
              backgroundColor: sortBy === opt.id ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: sortBy === opt.id ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
              border: sortBy === opt.id ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            {opt.label}
          </button>
        ))}

        {fullQuotaIds.length > 0 && (
          <button
            type="button"
            disabled={running}
            data-testid="codex-wakeup-select-full"
            onClick={onSelectFullQuota}
            className="h-7 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-50"
            style={{ color: "var(--motehalo-success-text)", border: "1px solid var(--motehalo-border)" }}
          >
            {t("codex:wakeup.selectFull", { count: fullQuotaIds.length })}
          </button>
        )}

        <button
          type="button"
          disabled={running || filteredAccounts.length === 0}
          data-testid="codex-wakeup-toggle-all"
          onClick={onToggleSelectAll}
          className="h-7 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:opacity-50"
          style={{ color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
        >
          {allFilteredSelected ? t("codex:wakeup.unselectAll") : t("codex:wakeup.selectAll")}
        </button>
      </div>
    </div>

    <div
      className="flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto rounded-[11px] p-2"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      {filteredAccounts.length === 0 ? (
        <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:wakeup.empty")}
        </div>
      ) : (
        filteredAccounts.map((acc) => {
          const checked = selectedSet.has(acc.id);
          const email = maskIdentity(acc.identity || acc.displayName || acc.id, privacyMode);
          const workspace = acc.payload?.accountName || "";
          const dupKey = `${email}|${workspace}`;
          const isDuplicate = (dupLabels.get(dupKey) ?? 0) > 1;
          const shortId = acc.id.slice(-4);
          const plan = codexPlanLabel(acc);
          const hPct = resolveHourlyPct(acc, nowMs);
          const wPct = resolveWeeklyPct(acc, nowMs);
          const winLabels = getCodexWindowLabels(acc.quota, nowMs);
          const rec = recordByAccountId.get(acc.id);

          return (
            <label
              key={acc.id}
              data-testid={`codex-wakeup-row-${acc.id}`}
              className="flex cursor-pointer flex-col gap-1 rounded-[9px] px-2.5 py-2 transition-colors"
              style={{
                backgroundColor: checked ? "var(--motehalo-surface)" : "transparent",
                border: checked ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
              }}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <input
                    type="checkbox"
                    checked={checked}
                    disabled={running}
                    onChange={() => onToggleAccount(acc.id)}
                    className="h-3.5 w-3.5 shrink-0 accent-[var(--motehalo-accent)]"
                  />
                  <div className="min-w-0">
                    <div className="flex items-center gap-1 truncate text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                      <span className="truncate">{email}</span>
                      {isDuplicate && (
                        <span
                          title={t("codex:degrade.picker.dupIdTitle")}
                          data-testid={`codex-wakeup-dup-${acc.id}`}
                          className="shrink-0 rounded px-1 font-mono text-[9.5px]"
                          style={{ backgroundColor: "var(--motehalo-surface-hover)", color: "var(--motehalo-text-tertiary)" }}
                        >
                          #{shortId}
                        </span>
                      )}
                    </div>
                    {workspace && <div className="truncate text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{workspace}</div>}
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5 font-mono text-[11px] tabular-nums">
                  <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
                  {hPct >= 0 && (
                    <MoteHaloBadge tone={quotaTone(hPct)}>{winLabels.hourlyShort} {hPct}%</MoteHaloBadge>
                  )}
                  {wPct >= 0 && (
                    <MoteHaloBadge tone={quotaTone(wPct)}>{winLabels.weeklyShort} {wPct}%</MoteHaloBadge>
                  )}
                  {hPct < 0 && wPct < 0 && (
                    <MoteHaloBadge tone="neutral">{t("codex:wakeup.pendingRefresh")}</MoteHaloBadge>
                  )}
                </div>
              </div>

              {rec && (
                <div
                  data-testid={`codex-wakeup-result-${acc.id}`}
                  className="flex items-start gap-1.5 pl-5 text-[11px]"
                  style={{ color: rec.success ? "var(--motehalo-success-text)" : "var(--motehalo-danger-text)" }}
                >
                  {rec.success ? <CheckCircle2 size={12} className="mt-0.5 shrink-0" /> : <AlertCircle size={12} className="mt-0.5 shrink-0" />}
                  <span className="min-w-0 break-all">
                    {rec.success
                      ? t("codex:wakeup.recSuccess", {
                          sec: (rec.durationMs / 1000).toFixed(1),
                          reply: rec.reply ? t("codex:wakeup.recReplySuffix", { reply: rec.reply }) : "",
                          err: rec.quotaRefreshError ? t("codex:wakeup.recQuotaErrSuffix", { err: rec.quotaRefreshError }) : "",
                        })
                      : t("codex:wakeup.recFail", { error: rec.error || t("codex:wakeup.unknownError") })}
                  </span>
                </div>
              )}
            </label>
          );
        })
      )}
    </div>
  </>
  );
};
