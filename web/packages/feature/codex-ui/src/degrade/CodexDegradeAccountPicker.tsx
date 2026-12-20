import "../locales/zh-CN";
import React from "react";
import { Search, Shield } from "lucide-react";
import { MoteHaloBadge } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { maskIdentity, planBadgeTone, quotaTone, type PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { codexPlanLabel, getCodexWindowLabels } from "../codexHelpers";
import { resolveHourlyPct, resolveWeeklyPct } from "../wakeup/CodexWakeupParts";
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
  return (
  <div
    className="flex min-h-0 flex-col gap-2 rounded-[11px] p-2.5"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <div className="flex items-center justify-between gap-2">
      <span className="inline-flex items-center gap-1.5 text-[11.5px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        <Shield size={12} style={{ color: "var(--motehalo-accent)" }} />
        {t("codex:degrade.picker.heading", { selected: selectedIds.length, total: eligibleAccounts.length })}
      </span>
      <div className="flex items-center gap-1">
        {hasAnyTaggedDegraded && nonDegradedIds.length > 0 && (
          <button
            type="button"
            disabled={starting}
            data-testid="codex-degrade-select-non-degraded"
            onClick={() => onChangeSelectedIds(nonDegradedIds)}
            className="h-6 cursor-pointer rounded-[6px] px-2 text-[10.5px] font-medium transition-colors hover:bg-[var(--motehalo-surface)]"
            style={{ color: "var(--motehalo-accent)", border: "1px solid var(--motehalo-border)" }}
          >
            {t("codex:degrade.picker.excludeTag", { tag: CODEX_DEGRADE_TAG, count: nonDegradedIds.length })}
          </button>
        )}
        {fullQuotaIds.length > 0 && (
          <button
            type="button"
            disabled={starting}
            onClick={() => onChangeSelectedIds(fullQuotaIds)}
            className="h-6 cursor-pointer rounded-[6px] px-2 text-[10.5px] font-medium transition-colors hover:bg-[var(--motehalo-surface)]"
            style={{ color: "var(--motehalo-success)", border: "1px solid var(--motehalo-border)" }}
          >
            {t("codex:degrade.picker.onlyFull", { count: fullQuotaIds.length })}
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
          className="h-6 cursor-pointer rounded-[6px] px-2 text-[10.5px] font-medium transition-colors hover:bg-[var(--motehalo-surface)]"
          style={{ color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
        >
          {allFilteredSelected ? t("codex:degrade.picker.unselectAll") : t("codex:degrade.picker.selectAll")}
        </button>
      </div>
    </div>

    <div
      className="flex h-8 shrink-0 items-center rounded-[8px] px-2.5"
      style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
    >
      <Search size={12} className="mr-1.5 shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
      <input
        type="text"
        data-testid="codex-degrade-account-search"
        value={accountSearch}
        onChange={(e) => onSearchChange(e.target.value)}
        placeholder={t("codex:degrade.picker.searchPlaceholder")}
        className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
        style={{ color: "var(--motehalo-text-primary)" }}
      />
    </div>

    <div className="flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto pr-0.5">
      {filteredAccounts.length === 0 ? (
        <div className="py-10 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codex:degrade.picker.empty")}
        </div>
      ) : (
        filteredAccounts.map((acc) => {
          const checked = selectedSet.has(acc.id);
          const email = maskIdentity(acc.identity || acc.displayName || acc.id, privacyMode);
          const plan = codexPlanLabel(acc);
          const hPct = resolveHourlyPct(acc, nowMs);
          const wPct = resolveWeeklyPct(acc, nowMs);
          const winLabels = getCodexWindowLabels(acc.quota, nowMs);
          return (
            <label
              key={acc.id}
              data-testid={`codex-degrade-acc-${acc.id}`}
              className="flex cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 py-2 transition-colors"
              style={{
                backgroundColor: checked ? "var(--motehalo-surface)" : "transparent",
                border: checked ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
              }}
            >
              <div className="flex min-w-0 items-center gap-2">
                <input
                  type="checkbox"
                  checked={checked}
                  disabled={starting}
                  onChange={() =>
                    onChangeSelectedIds(checked ? selectedIds.filter((id) => id !== acc.id) : [...selectedIds, acc.id])
                  }
                  className="h-3.5 w-3.5 shrink-0 accent-[var(--motehalo-accent)]"
                />
                <div className="min-w-0">
                  <div className="truncate text-[11.5px] font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{email}</div>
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
    <div className="text-[10px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
      {t("codex:degrade.picker.note")}
    </div>
  </div>
  );
};
