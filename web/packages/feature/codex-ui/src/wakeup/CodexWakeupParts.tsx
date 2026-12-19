import React from "react";
import { AlertCircle, CheckCircle2, RefreshCw, Search } from "lucide-react";
import { MoteHaloBadge, MoteHaloInput } from "@motehalo/core-design-system";
import { maskIdentity, planBadgeTone, quotaTone, type PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { codexPlanLabel, getCodexWindowLabels, getEffectiveCodexQuota } from "../codexHelpers";
import type { CodexModelOption, CodexPayload, CodexQuota, CodexWakeupRecord } from "../types";

type CodexAccount = PublicAccountEnvelope<CodexPayload, CodexQuota>;
export type WakeupSortBy = "hourly" | "weekly" | "email";

const EFFORT_LABELS: Record<string, string> = {
  low: "低 (low)",
  medium: "中 (medium)",
  high: "高 (high)",
  xhigh: "超高 (xhigh)",
  max: "最大 (max)",
  ultra: "极致 (ultra)",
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
}) => (
  <div
    className="grid grid-cols-1 gap-2.5 rounded-[11px] p-2.5 sm:grid-cols-3"
    style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
  >
    <label className="flex flex-col gap-1">
      <div className="flex items-center justify-between gap-1">
        <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>唤醒模型</span>
        <button
          type="button"
          disabled={loadingModels || running}
          onClick={onRefreshModels}
          title="从官方 Codex CLI 刷新最新可用模型列表"
          className="inline-flex cursor-pointer items-center gap-0.5 text-[10px] hover:underline disabled:opacity-50"
          style={{ color: "var(--motehalo-accent)" }}
        >
          <RefreshCw size={9} className={loadingModels ? "animate-spin" : ""} />
          刷新
        </button>
      </div>
      <select
        data-testid="codex-wakeup-model-select"
        value={model}
        disabled={running}
        onChange={(e) => onSelectModel(e.target.value)}
        className="h-8 rounded-[8px] px-2 text-xs outline-none"
        style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
      >
        {models.map((preset) => (
          <option key={preset.id} value={preset.id}>{preset.displayName || preset.id}</option>
        ))}
        {!models.some((p) => p.id === model) && <option value={model}>{model}</option>}
      </select>
    </label>

    <label className="flex flex-col gap-1">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>推理强度</span>
      <select
        data-testid="codex-wakeup-effort-select"
        value={effort}
        disabled={running}
        onChange={(e) => onSelectEffort(e.target.value)}
        className="h-8 rounded-[8px] px-2 text-xs outline-none"
        style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-text-primary)", border: "1px solid var(--motehalo-border)" }}
      >
        {availableEfforts.map((item) => (
          <option key={item} value={item}>{EFFORT_LABELS[item] ?? item}</option>
        ))}
      </select>
    </label>

    <label className="flex flex-col gap-1">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>唤醒提示词</span>
      <MoteHaloInput
        data-testid="codex-wakeup-prompt-input"
        value={prompt}
        disabled={running}
        onChange={(e) => onChangePrompt(e.target.value)}
        placeholder="留空默认发送：hi"
      />
    </label>
  </div>
);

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
}) => (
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
          placeholder="搜索邮箱、工作区或备注..."
          className="h-full min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
          style={{ color: "var(--motehalo-text-primary)" }}
        />
      </div>

      <div className="flex flex-wrap items-center gap-1">
        {(
          [
            { id: "hourly", label: "按 5h 额度" },
            { id: "weekly", label: "按 7d 额度" },
            { id: "email", label: "按邮箱" },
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
              color: sortBy === opt.id ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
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
            style={{ color: "var(--motehalo-success)", border: "1px solid var(--motehalo-border)" }}
          >
            仅选满额 ({fullQuotaIds.length})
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
          {allFilteredSelected ? "取消全选" : "全选"}
        </button>
      </div>
    </div>

    <div
      className="flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto rounded-[11px] p-2"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      {filteredAccounts.length === 0 ? (
        <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          没有匹配的可唤醒 Codex OAuth 账号
        </div>
      ) : (
        filteredAccounts.map((acc) => {
          const checked = selectedSet.has(acc.id);
          const email = maskIdentity(acc.identity || acc.displayName || acc.id, privacyMode);
          const workspace = acc.payload?.accountName || "";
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
                    <div className="truncate text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>{email}</div>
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
                    <MoteHaloBadge tone="neutral">待刷新</MoteHaloBadge>
                  )}
                </div>
              </div>

              {rec && (
                <div
                  data-testid={`codex-wakeup-result-${acc.id}`}
                  className="flex items-start gap-1.5 pl-5 text-[11px]"
                  style={{ color: rec.success ? "var(--motehalo-success)" : "var(--motehalo-danger)" }}
                >
                  {rec.success ? <CheckCircle2 size={12} className="mt-0.5 shrink-0" /> : <AlertCircle size={12} className="mt-0.5 shrink-0" />}
                  <span className="min-w-0 break-all">
                    {rec.success
                      ? `成功 (${(rec.durationMs / 1000).toFixed(1)}s)${rec.reply ? ` · 回复：${rec.reply}` : ""}${rec.quotaRefreshError ? ` · 配额刷新提示：${rec.quotaRefreshError}` : ""}`
                      : `失败：${rec.error || "未知错误"}`}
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
