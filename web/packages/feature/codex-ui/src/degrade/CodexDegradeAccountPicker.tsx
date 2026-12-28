import "../locales/zh-CN";
import React from "react";
import { Check, Search, Shield, X } from "lucide-react";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { maskIdentity, planBadgeTone, quotaTone, type PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { codexPlanLabel, getCodexWindowLabels } from "../codexHelpers";
import { buildDuplicateAccountLabelCounts, resolveHourlyPct, resolveWeeklyPct } from "../wakeup/CodexWakeupParts";
import type { CodexPayload, CodexQuota } from "../types";
import { CODEX_DEGRADE_TAG, hasCodexDegradeTag } from "./engine/degradeTagHelper";

type CodexAccount = PublicAccountEnvelope<CodexPayload, CodexQuota>;

export const CodexDegradeAccountPicker: React.FC<{
  readonly eligibleAccounts: readonly CodexAccount[];
  readonly filteredAccounts: readonly CodexAccount[];
  readonly selectedIds: readonly string[];
  readonly selectedSet: ReadonlySet<string>;
  readonly fullQuotaIds: readonly string[];
  readonly nonDegradedIds: readonly string[];
  readonly hasAnyTaggedDegraded: boolean;
  readonly allFilteredSelected: boolean;
  readonly accountSearch: string;
  readonly starting: boolean;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly onSearchChange: (q: string) => void;
  readonly onChangeSelectedIds: (next: readonly string[]) => void;
}> = ({
  eligibleAccounts,
  filteredAccounts,
  selectedIds,
  selectedSet,
  fullQuotaIds,
  nonDegradedIds,
  hasAnyTaggedDegraded,
  allFilteredSelected,
  accountSearch,
  starting,
  privacyMode,
  nowMs,
  onSearchChange,
  onChangeSelectedIds,
}) => {
  useAppLocale();
  const dupLabels = React.useMemo(
    () => buildDuplicateAccountLabelCounts(eligibleAccounts, privacyMode),
    [eligibleAccounts, privacyMode],
  );
  const matchesPreset = (ids: readonly string[]) =>
    ids.length > 0 && selectedIds.length === ids.length && ids.every((id) => selectedSet.has(id));
  const nonDegradedActive = matchesPreset(nonDegradedIds);
  const fullQuotaActive = matchesPreset(fullQuotaIds);

  return (
  <div
    className="flex shrink-0 flex-col gap-1.5 rounded-[12px] p-2 lg:min-h-0 lg:shrink lg:gap-2 lg:p-2.5"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <div className="flex flex-wrap items-center justify-between gap-1.5 px-0.5">
      <span className="inline-flex items-center gap-1.5 text-[12px] font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
        <Shield size={13} style={{ color: "var(--motehalo-accent-text)" }} />
        {t("codex:degrade.picker.heading", { selected: selectedIds.length, total: eligibleAccounts.length })}
      </span>
      <div className="flex flex-wrap items-center gap-1">
        {hasAnyTaggedDegraded && nonDegradedIds.length > 0 && (
          <button
            type="button"
            aria-pressed={nonDegradedActive}
            disabled={starting}
            data-testid="codex-degrade-select-non-degraded"
            onClick={() => onChangeSelectedIds(nonDegradedIds)}
            className="h-6 cursor-pointer rounded-full px-2 text-[10.5px] font-medium transition-[background-color,border-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface)] active:scale-[0.96] disabled:opacity-50"
            style={{
              backgroundColor: nonDegradedActive ? "var(--motehalo-accent-soft)" : undefined,
              color: "var(--motehalo-accent-text)",
              border: nonDegradedActive ? "1px solid var(--motehalo-accent-ring)" : "1px solid var(--motehalo-border)",
            }}
          >
            {t("codex:degrade.picker.excludeTag", { tag: CODEX_DEGRADE_TAG, count: nonDegradedIds.length })}
          </button>
        )}
        {fullQuotaIds.length > 0 && (
          <button
            type="button"
            aria-pressed={fullQuotaActive}
            disabled={starting}
            onClick={() => onChangeSelectedIds(fullQuotaIds)}
            className="h-6 cursor-pointer rounded-full px-2 text-[10.5px] font-medium transition-[background-color,border-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface)] active:scale-[0.96] disabled:opacity-50"
            style={{
              backgroundColor: fullQuotaActive ? "var(--motehalo-success-soft)" : undefined,
              color: "var(--motehalo-success-text)",
              border: fullQuotaActive ? "1px solid var(--motehalo-success)" : "1px solid var(--motehalo-border)",
            }}
          >
            {t("codex:degrade.picker.onlyFull", { count: fullQuotaIds.length })}
          </button>
        )}
        {selectedIds.length > 0 && !allFilteredSelected && (
          <button
            type="button"
            disabled={starting}
            onClick={() => onChangeSelectedIds([])}
            className="h-6 cursor-pointer rounded-full px-2 text-[10.5px] font-medium transition-[background-color,border-color,color,transform] duration-150 hover:bg-[var(--motehalo-surface)] active:scale-[0.96]"
            style={{ color: "var(--motehalo-text-tertiary)", border: "1px solid var(--motehalo-border)" }}
          >
            {t("codex:degrade.picker.clearSelection")}
          </button>
        )}
        <button
          type="button"
          disabled={starting || filteredAccounts.length === 0}
          data-testid="codex-degrade-toggle-all"
          onClick={() => {
            const vis = new Set(filteredAccounts.map((a) => a.id));
            if (allFilteredSelected) onChangeSelectedIds(selectedIds.filter((id) => !vis.has(id)));
            else onChangeSelectedIds(Array.from(new Set([...selectedIds, ...vis])));
          }}
          className="h-6 cursor-pointer rounded-full px-2 text-[10.5px] font-medium transition-colors hover:bg-[var(--motehalo-surface)]"
          style={{ color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
        >
          {allFilteredSelected ? t("codex:degrade.picker.unselectAll") : t("codex:degrade.picker.selectAll")}
        </button>
      </div>
    </div>

    <div
      className="flex h-7 shrink-0 items-center rounded-[9px] px-2.5 transition-colors focus-within:border-[var(--motehalo-accent)] lg:h-8"
      style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
    >
      <Search size={12} className="mr-1.5 shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
      <input
        type="text"
        disabled={starting}
        data-testid="codex-degrade-account-search"
        value={accountSearch}
        onChange={(e) => onSearchChange(e.target.value)}
        placeholder={t("codex:degrade.picker.searchPlaceholder")}
        className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--motehalo-text-tertiary)] disabled:opacity-60"
        style={{ color: "var(--motehalo-text-primary)" }}
      />
      {accountSearch && !starting && (
        <button
          type="button"
          aria-label={t("codex:degrade.picker.clearSearchAria")}
          onClick={() => onSearchChange("")}
          className="motehalo-animate-icon-pop ml-1 inline-flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded-full transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{ color: "var(--motehalo-text-tertiary)" }}
        >
          <X size={10} />
        </button>
      )}
    </div>

    <div className="flex max-h-[260px] flex-col gap-1.5 overflow-y-auto pr-0.5 lg:min-h-0 lg:max-h-none lg:flex-1">
      {filteredAccounts.length === 0 ? (
        <div className="motehalo-animate-fade flex flex-1 items-center justify-center py-10 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {eligibleAccounts.length === 0 ? t("codex:degrade.picker.empty") : t("codex:degrade.picker.noMatches")}
        </div>
      ) : (
        filteredAccounts.map((acc) => {
          const checked = selectedSet.has(acc.id);
          const email = maskIdentity(acc.identity || acc.displayName || acc.id, privacyMode);
          const dupKey = `${email}|${acc.payload?.accountName ?? ""}`;
          const isDuplicate = (dupLabels.get(dupKey) ?? 0) > 1;
          const shortId = acc.id.slice(-4);
          const plan = codexPlanLabel(acc);
          const hPct = resolveHourlyPct(acc, nowMs);
          const wPct = resolveWeeklyPct(acc, nowMs);
          const winLabels = getCodexWindowLabels(acc.quota, nowMs);
          return (
            <label
              key={acc.id}
              data-testid={`codex-degrade-acc-${acc.id}`}
              className="group relative flex cursor-pointer items-center justify-between gap-2 rounded-[9px] px-2.5 py-2 transition-all hover:border-[var(--motehalo-border-strong)] hover:bg-[var(--motehalo-surface)]"
              style={{
                backgroundColor: checked ? "var(--motehalo-surface)" : "transparent",
                border: checked ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                boxShadow: checked
                  ? "0 0 0 2px var(--motehalo-accent-soft), var(--motehalo-shadow-pill)"
                  : undefined,
              }}
            >
              <div className="flex min-w-0 items-center gap-2.5">
                <input
                  type="checkbox"
                  checked={checked}
                  disabled={starting}
                  onChange={() =>
                    onChangeSelectedIds(checked ? selectedIds.filter((id) => id !== acc.id) : [...selectedIds, acc.id])
                  }
                  className="sr-only"
                />
                <span
                  aria-hidden="true"
                  className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-[5px] transition-[background-color,border-color,transform] duration-150"
                  style={
                    checked
                      ? { backgroundColor: "var(--motehalo-accent)", color: "var(--motehalo-on-accent)" }
                      : {
                          backgroundColor: "var(--motehalo-surface)",
                          border: "1.5px solid var(--motehalo-border-strong)",
                        }
                  }
                >
                  {checked && <Check size={10} strokeWidth={3} className="motehalo-animate-icon-pop" />}
                </span>
                <div className="min-w-0">
                  <div className="flex items-center gap-1 truncate text-[11.5px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                    <span className="truncate">{email}</span>
                    {isDuplicate && (
                      <span
                        title={t("codex:degrade.picker.dupIdTitle")}
                        className="shrink-0 rounded px-1 font-mono text-[9.5px]"
                        style={{ backgroundColor: "var(--motehalo-surface-hover)", color: "var(--motehalo-text-tertiary)" }}
                      >
                        #{shortId}
                      </span>
                    )}
                  </div>
                  {acc.payload?.accountName && (
                    <div className="truncate text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>{acc.payload.accountName}</div>
                  )}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1 font-mono text-[10px] tabular-nums">
                {hasCodexDegradeTag(acc.tags) && <MoteHaloBadge tone="danger">#{CODEX_DEGRADE_TAG}</MoteHaloBadge>}
                <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
                {hPct >= 0 && (
                  <MoteHaloBadge tone={quotaTone(hPct)}>{winLabels.hourlyShort} {hPct}%</MoteHaloBadge>
                )}
                {wPct >= 0 && (
                  <MoteHaloBadge tone={quotaTone(wPct)}>{winLabels.weeklyShort} {wPct}%</MoteHaloBadge>
                )}
                {hPct < 0 && wPct < 0 && (
                  <MoteHaloBadge tone="neutral">{t("codex:degrade.picker.pendingRefresh")}</MoteHaloBadge>
                )}
              </div>
            </label>
          );
        })
      )}
    </div>
    <div
      className="shrink-0 pt-2 text-[10px] leading-4"
      style={{ color: "var(--motehalo-text-tertiary)", borderTop: "1px solid var(--motehalo-border)" }}
    >
      {t("codex:degrade.picker.note")}
    </div>
  </div>
  );
};
