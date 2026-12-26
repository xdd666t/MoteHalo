import React, { useState } from "react";
import { AlertTriangle, Check, Copy, Search, X } from "lucide-react";
import { MoteHaloButton, MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { UsageErrorNotice } from "../components/UsageErrorNotice";
import "../locales/zh-CN";
import {
  cacheHitColor,
  formatCredits,
  formatTtftShort,
  formatUsageDateTime,
  formatUsageMoney,
  formatUsageTokens,
  maskIdentity,
  type CacheAnomaly,
  type UsageEvent,
  type UsageEventsPage,
} from "@motehalo/ai-sdk";

export interface UsageEventsTabProps {
  readonly errorsOnly: boolean;
  readonly page: UsageEventsPage | null;
  readonly items: readonly UsageEvent[];
  readonly loading: boolean;
  readonly error?: string;
  readonly query: string;
  readonly accountEmail: string;
  readonly model: string;
  readonly modelGroup: string;
  readonly status: string;
  readonly privacyMode: boolean;
  readonly hasLatencyMetrics?: boolean;
  readonly onChangeQuery: (q: string) => void;
  readonly onChangeAccount: (email: string) => void;
  readonly onChangeModel: (model: string) => void;
  readonly onClearModelGroup: () => void;
  readonly onChangeStatus: (status: string) => void;
  readonly onLoadMore: () => void;
  readonly onRetry?: () => void;
  readonly onResetFilters: () => void;
}

function anomalyBadgeText(anom: CacheAnomaly): string {
  if (anom.kind === "cleared") return t("aiUsage:events.anomCleared");
  if (anom.kind === "missed") return t("aiUsage:events.anomMissed");
  return t("aiUsage:events.anomDrop");
}

function anomalyTooltip(anom: CacheAnomaly): string {
  const sec = Math.round(anom.gapMs / 1000);
  if (anom.kind === "missed") {
    return t("aiUsage:events.anomTipMissed", { prev: formatUsageTokens(anom.prevTotalIn), sec });
  }
  return t("aiUsage:events.anomTipDrop", {
    kind: anom.kind === "cleared" ? t("aiUsage:events.anomCleared") : t("aiUsage:events.anomDrop"),
    sec,
    prev: anom.prevHit.toFixed(1),
    cur: anom.curHit.toFixed(1),
  });
}

function formatSpeedSubline(ev: UsageEvent, isCompact: boolean): string {
  if (ev.ttftMs != null) return formatTtftShort(ev.ttftMs);
  if (ev.durationMs != null) {
    return isCompact ? formatTtftShort(ev.durationMs) : t("aiUsage:events.totalShort", { dur: formatTtftShort(ev.durationMs) });
  }
  return "-";
}

function formatSpeedTooltip(ev: UsageEvent): string | undefined {
  const parts: string[] = [];
  if (ev.tps != null) {
    parts.push(
      ev.tpsMode === "stream"
        ? t("aiUsage:events.speedStream", { tps: ev.tps.toFixed(1) })
        : t("aiUsage:events.speedStep", { tps: ev.tps.toFixed(1) }),
    );
  }
  if (ev.ttftMs != null) parts.push(t("aiUsage:events.speedTtft", { dur: formatTtftShort(ev.ttftMs) }));
  if (ev.streamingMs != null) parts.push(t("aiUsage:events.speedStreaming", { dur: formatTtftShort(ev.streamingMs) }));
  if (ev.durationMs != null) parts.push(t("aiUsage:events.speedTotal", { dur: formatTtftShort(ev.durationMs) }));
  return parts.length > 0 ? parts.join(" · ") : undefined;
}

interface UsageEventRowProps {
  readonly ev: UsageEvent;
  readonly errorsOnly: boolean;
  readonly showAccountSubline: boolean;
  readonly showLatencyCol: boolean;
  readonly privacyMode: boolean;
  readonly currency: string;
  readonly fxRate: number;
  readonly copiedId: string;
  readonly onCopyError: (ev: UsageEvent) => void;
}

const UsageEventRow: React.FC<UsageEventRowProps> = ({
  ev,
  errorsOnly,
  showAccountSubline,
  showLatencyCol,
  privacyMode,
  currency,
  fxRate,
  copiedId,
  onCopyError,
}) => {
  const isCompact = ev.kind === "compaction" || ev.role === "compaction";
  const anom = ev.cacheAnomaly;
  const statusColor =
    ev.status === "error"
      ? "var(--usage-danger-text, var(--motehalo-danger))"
      : ev.status === "success"
        ? "var(--usage-success-text, var(--motehalo-success))"
        : "var(--usage-primary, var(--motehalo-accent))";
  const statusDotColor =
    ev.status === "error"
      ? "var(--usage-danger-fill, var(--motehalo-danger))"
      : ev.status === "success"
        ? "var(--usage-success-fill, var(--motehalo-success))"
        : "var(--usage-primary, var(--motehalo-accent))";
  const statusLabel =
    ev.status === "error"
      ? t("aiUsage:events.statusError")
      : ev.status === "success"
        ? t("aiUsage:events.statusSuccess")
        : t("aiUsage:events.statusRecorded");
  const highCost = ev.costUsd != null && ev.costUsd >= 1;

  const stickyCellBg = anom
    ? "color-mix(in srgb, var(--motehalo-danger) 6%, var(--usage-card-bg, var(--motehalo-surface)))"
    : "var(--usage-card-bg, var(--motehalo-surface))";

  return (
    <tr
      className="group h-12 border-b transition-colors last:border-b-0 hover:bg-[var(--motehalo-surface-subtle)]"
      style={{
        borderColor: "var(--usage-card-border, var(--motehalo-border))",
        backgroundColor: anom
          ? "color-mix(in srgb, var(--motehalo-danger) 6%, transparent)"
          : undefined,
      }}
    >
      <td className="whitespace-nowrap px-3 text-[12px] tabular-nums lg:px-4" style={{ color: "var(--motehalo-text-secondary)" }}>
        <div className="whitespace-nowrap">{formatUsageDateTime(ev.timestampMs, true)}</div>
        {showAccountSubline && ev.accountEmail && (
          <div className="max-w-[140px] truncate text-[11px]" title={maskIdentity(ev.accountEmail, privacyMode)} style={{ color: "var(--motehalo-text-tertiary)" }}>
            {maskIdentity(ev.accountEmail, privacyMode)}
          </div>
        )}
      </td>

      <td className="max-w-[168px] px-2.5 lg:max-w-[196px] lg:px-3 xl:max-w-[260px]" style={{ color: "var(--motehalo-text-primary)" }}>
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="min-w-0 truncate whitespace-nowrap font-medium" title={ev.model || t("aiUsage:events.unknownModel")}>
            {ev.model || t("aiUsage:events.unknownModel")}
          </span>
          {isCompact && (
            <span
              className="shrink-0 whitespace-nowrap rounded px-1.5 py-0.5 text-[10px] font-medium"
              style={{
                backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
                color: "var(--usage-primary, var(--motehalo-accent))",
              }}
            >
              {t("aiUsage:events.compactedBadge")}
            </span>
          )}
        </div>
        {ev.projectName && (
          <div className="truncate text-[11px]" title={ev.projectName} style={{ color: "var(--motehalo-text-tertiary)" }}>
            {ev.projectName}
          </div>
        )}
      </td>

      {errorsOnly ? (
        <>
          <td
            className="max-w-[360px] px-3 text-[12px]"
            style={{ color: "var(--usage-danger-text, var(--motehalo-danger))" }}
          >
            <div className="line-clamp-2 break-all" title={ev.error}>
              {ev.error || t("aiUsage:events.unknownError")}
            </div>
          </td>
          <td
            className="sticky right-0 whitespace-nowrap px-3 text-right group-hover:bg-[var(--motehalo-surface-subtle)]"
            style={{ backgroundColor: stickyCellBg }}
          >
            <button
              type="button"
              onClick={() => onCopyError(ev)}
              title={t("aiUsage:events.copyErrorTitle")}
              className="inline-flex h-7 w-7 items-center justify-center rounded-full cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
              style={{
                color:
                  copiedId === ev.id
                    ? "var(--usage-success-text, var(--motehalo-success))"
                    : "var(--motehalo-text-secondary)",
              }}
            >
              {copiedId === ev.id ? <Check size={13} /> : <Copy size={13} />}
            </button>
          </td>
        </>
      ) : (
        <>
          <td className="whitespace-nowrap px-2">
            <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-[12px]" style={{ color: statusColor }}>
              <span className="h-1.5 w-1.5 shrink-0 rounded-full" style={{ backgroundColor: statusDotColor }} />
              {statusLabel}
            </span>
          </td>
          {showLatencyCol && (
            <td className="hidden whitespace-nowrap px-2 text-right tabular-nums lg:table-cell" title={formatSpeedTooltip(ev)}>
              <div style={{ color: "var(--motehalo-text-primary)" }}>
                {ev.tps != null ? `${ev.tps.toFixed(1)} tok/s` : "-"}
              </div>
              <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {formatSpeedSubline(ev, isCompact)}
              </div>
            </td>
          )}
          <td className="whitespace-nowrap px-2 text-right tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {formatUsageTokens(ev.inputTokens)}
          </td>
          <td className="hidden whitespace-nowrap px-2 text-right tabular-nums lg:table-cell" style={{ color: "var(--motehalo-text-secondary)" }}>
            {formatUsageTokens(ev.cacheReadTokens)}
          </td>
          <td className="whitespace-nowrap px-2 text-right tabular-nums" title={anom ? anomalyTooltip(anom) : undefined}>
            <div
              className="font-medium"
              style={{
                color:
                  !anom && ev.cacheHitPercent != null && ev.cacheHitPercent >= 80
                    ? "var(--usage-success-text, var(--motehalo-success))"
                    : cacheHitColor(ev.cacheHitPercent, Boolean(anom)),
              }}
            >
              {ev.cacheHitPercent != null ? `${ev.cacheHitPercent.toFixed(1)}%` : "-"}
            </div>
            {anom && (
              <span
                data-testid="usage-cache-anomaly-badge"
                className="mt-0.5 inline-flex shrink-0 items-center gap-0.5 whitespace-nowrap rounded px-1 py-0.5 text-[9.5px] font-medium"
                style={{
                  backgroundColor: "var(--motehalo-danger-soft)",
                  color: "var(--usage-danger-text, var(--motehalo-danger))",
                }}
              >
                <AlertTriangle size={9} className="shrink-0" />
                {anomalyBadgeText(anom)}
              </span>
            )}
          </td>
          <td className="whitespace-nowrap px-2 text-right tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
            {formatUsageTokens(ev.outputTokens)}
          </td>
          <td
            className="sticky right-0 whitespace-nowrap px-3 text-right font-medium tabular-nums group-hover:bg-[var(--motehalo-surface-subtle)] lg:px-4"
            style={{
              backgroundColor: stickyCellBg,
              color: highCost ? "var(--motehalo-warning)" : "var(--motehalo-text-primary)",
            }}
          >
            <div>{ev.costUsd != null ? formatUsageMoney(ev.costUsd, currency, fxRate) : "-"}</div>
            {ev.credits != null && ev.credits > 0 && (
              <div className="text-[11px] font-normal" style={{ color: "var(--usage-primary, var(--motehalo-accent))" }}>
                {formatCredits(ev.credits)} Cr
              </div>
            )}
          </td>
        </>
      )}
    </tr>
  );
};

export const UsageEventsTab: React.FC<UsageEventsTabProps> = ({
  errorsOnly,
  page,
  items,
  loading,
  error,
  query,
  accountEmail,
  model,
  modelGroup,
  status,
  privacyMode,
  hasLatencyMetrics = true,
  onChangeQuery,
  onChangeAccount,
  onChangeModel,
  onClearModelGroup,
  onChangeStatus,
  onLoadMore,
  onRetry,
  onResetFilters,
}) => {
  useAppLocale();
  const [copiedId, setCopiedId] = useState("");
  const currency = page?.currency || "USD";
  const fxRate = page?.fxRate || 1;
  const accounts = page?.availableAccounts ?? [];
  const models = page?.availableModels ?? [];
  const showAccountSubline = !accountEmail || accountEmail === "all";
  const showLatencyCol = !errorsOnly && (hasLatencyMetrics || items.some((ev) => ev.tps != null || ev.ttftMs != null || ev.durationMs != null));

  const copyError = async (ev: UsageEvent) => {
    try {
      await navigator.clipboard.writeText(ev.error || "");
      setCopiedId(ev.id);
      setTimeout(() => setCopiedId((prev) => (prev === ev.id ? "" : prev)), 1500);
    } catch {
      // ignore
    }
  };

  return (
    <div className="flex flex-col gap-3.5">
      {/* 顶部搜索与多维筛选条 */}
      <div className="flex flex-wrap items-center gap-2.5">
        <div
          className="flex h-[34px] min-w-[210px] flex-1 items-center rounded-full px-3.5 transition-colors focus-within:border-[var(--usage-primary,var(--motehalo-accent))]"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <Search size={14} className="mr-2 shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
          <input
            type="text"
            data-testid={errorsOnly ? "usage-errors-search" : "usage-requests-search"}
            value={query}
            onChange={(e) => onChangeQuery(e.target.value)}
            placeholder={
              errorsOnly
                ? t("aiUsage:events.searchPlaceholderErrors")
                : t("aiUsage:events.searchPlaceholderRequests")
            }
            className="h-full min-w-0 flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
            style={{ color: "var(--motehalo-text-primary)" }}
          />
          {query && (
            <button
              type="button"
              onClick={() => onChangeQuery("")}
              className="ml-1 inline-flex h-4 w-4 items-center justify-center rounded-full cursor-pointer hover:bg-[var(--motehalo-surface-subtle)]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
              aria-label={t("aiUsage:events.clearSearchAria")}
            >
              <X size={10} />
            </button>
          )}
        </div>

        <MoteHaloSelect
          compact
          aria-label={t("aiUsage:events.accountFilterAria")}
          value={accountEmail || "all"}
          onValueChange={onChangeAccount}
          className="h-[34px] w-auto min-w-[124px] max-w-[210px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <option value="all">{t("aiUsage:events.allAccounts")}</option>
          {accounts.map((email) => (
            <option key={email} value={email}>
              {maskIdentity(email, privacyMode)}
            </option>
          ))}
          {page?.hasUnattributed && <option value="__unattributed__">{t("aiUsage:events.unattributed")}</option>}
        </MoteHaloSelect>

        <MoteHaloSelect
          compact
          aria-label={t("aiUsage:events.modelFilterAria")}
          value={model || "all"}
          onValueChange={onChangeModel}
          className="h-[34px] w-auto min-w-[124px] max-w-[200px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <option value="all">{t("aiUsage:events.allModels")}</option>
          {models.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </MoteHaloSelect>

        {!errorsOnly && (
          <MoteHaloSelect
            compact
            aria-label={t("aiUsage:events.statusFilterAria")}
            data-testid="usage-requests-status-select"
            value={status || "all"}
            onValueChange={onChangeStatus}
            className="h-[34px] w-auto min-w-[116px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
            style={{
              backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
              border: "1px solid var(--usage-card-border, var(--motehalo-border))",
            }}
          >
            <option value="all">{t("aiUsage:events.allStatuses")}</option>
            <option value="success">{t("aiUsage:events.statusSuccess")}</option>
            <option value="error">{t("aiUsage:events.statusError")}</option>
            <option value="recorded">{t("aiUsage:events.statusRecorded")}</option>
            <option value="cache-drop">
              {t("aiUsage:events.statusCacheDrop")}
              {page && page.anomalyCount > 0 ? ` (${page.anomalyCount})` : ""}
            </option>
          </MoteHaloSelect>
        )}

        {modelGroup && (
          <span
            className="inline-flex h-6 items-center gap-1 rounded-full px-2.5 text-[11.5px] font-medium"
            style={{
              backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
              color: "var(--motehalo-text-primary)",
              border: "1px solid color-mix(in srgb, var(--usage-primary, var(--motehalo-accent)) 30%, var(--motehalo-border))",
            }}
          >
            <span>{t("aiUsage:events.modelGroupChip", { group: modelGroup })}</span>
            <button type="button" onClick={onClearModelGroup} className="cursor-pointer" aria-label={t("aiUsage:events.clearModelGroupAria")}>
              <X size={10} />
            </button>
          </span>
        )}
      </div>

      {error && items.length > 0 && (
        <UsageErrorNotice stale message={error} testId="usage-events-stale-error" onRetry={onRetry} />
      )}

      {/* 事件表格主体 */}
      <div
        className="overflow-hidden rounded-[14px]"
        style={{
          backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
          border: "1px solid var(--usage-card-border, var(--motehalo-border))",
        }}
      >
        {loading && items.length === 0 ? (
          <div className="flex flex-col gap-2 p-4">
            {[0, 1, 2, 3, 4].map((i) => (
              <div
                key={i}
                className="h-10 animate-pulse rounded-[8px]"
                style={{ backgroundColor: "var(--usage-cell-empty, var(--motehalo-surface-subtle))" }}
              />
            ))}
          </div>
        ) : error && items.length === 0 ? (
          <UsageErrorNotice message={error} testId="usage-events-error" onRetry={onRetry} />
        ) : items.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 py-12 text-center">
            <span className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {errorsOnly ? t("aiUsage:events.emptyErrors") : t("aiUsage:events.emptyRequests")}
            </span>
            <MoteHaloButton size="sm" variant="secondary" onClick={onResetFilters}>
              {t("aiUsage:events.clearFilters")}
            </MoteHaloButton>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table
              data-testid={errorsOnly ? "usage-errors-table" : "usage-requests-table"}
              className="w-full border-collapse text-left text-[13px] tabular-nums"
            >
              <thead>
                <tr
                  className="h-9 text-[12px]"
                  style={{
                    color: "var(--motehalo-text-tertiary)",
                    borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))",
                  }}
                >
                  <th className="whitespace-nowrap px-3 font-normal lg:px-4">{t("aiUsage:events.colTime")}</th>
                  <th className="whitespace-nowrap px-2.5 font-normal lg:px-3">{t("aiUsage:events.colModel")}</th>
                  {errorsOnly ? (
                    <>
                      <th className="whitespace-nowrap px-3 font-normal">{t("aiUsage:events.colErrorDetail")}</th>
                      <th
                        className="sticky right-0 w-[56px] whitespace-nowrap px-3 text-right font-normal"
                        style={{ backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))" }}
                      >
                        {t("aiUsage:events.colCopy")}
                      </th>
                    </>
                  ) : (
                    <>
                      <th className="whitespace-nowrap px-2 font-normal">{t("aiUsage:events.colStatus")}</th>
                      {showLatencyCol && (
                        <th className="hidden whitespace-nowrap px-2 text-right font-normal lg:table-cell">
                          {t("aiUsage:events.colSpeedLatency")}
                        </th>
                      )}
                      <th className="whitespace-nowrap px-2 text-right font-normal">{t("aiUsage:events.colInput")}</th>
                      <th className="hidden whitespace-nowrap px-2 text-right font-normal lg:table-cell">
                        {t("aiUsage:events.colCacheRead")}
                      </th>
                      <th className="whitespace-nowrap px-2 text-right font-normal">{t("aiUsage:events.colCacheHitRate")}</th>
                      <th className="whitespace-nowrap px-2 text-right font-normal">{t("aiUsage:events.colOutput")}</th>
                      <th
                        className="sticky right-0 whitespace-nowrap px-3 text-right font-normal lg:px-4"
                        style={{ backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))" }}
                      >
                        {t("aiUsage:events.colCost")}
                      </th>
                    </>
                  )}
                </tr>
              </thead>
              <tbody>
                {items.map((ev, idx) => (
                  <UsageEventRow
                    key={`${ev.id}-${idx}`}
                    ev={ev}
                    errorsOnly={errorsOnly}
                    showAccountSubline={showAccountSubline}
                    showLatencyCol={showLatencyCol}
                    privacyMode={privacyMode}
                    currency={currency}
                    fxRate={fxRate}
                    copiedId={copiedId}
                    onCopyError={(item) => void copyError(item)}
                  />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* 底部计数与增量加载 */}
      <div className="flex items-center justify-between text-[12px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span className="tabular-nums">
          {(page?.total ?? items.length) === 1 ? t("aiUsage:events.shownCountOne", { shown: items.length }) : t("aiUsage:events.shownCount", { shown: items.length, total: page?.total ?? items.length })}
        </span>
        {page?.hasMore && (
          <MoteHaloButton size="sm" variant="secondary" disabled={loading} onClick={onLoadMore}>
            {loading ? t("aiUsage:events.loadingMore") : t("aiUsage:events.loadMore")}
          </MoteHaloButton>
        )}
      </div>
    </div>
  );
};
