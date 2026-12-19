import React, { useState } from "react";
import { AlertTriangle, Check, Copy, Search, X } from "lucide-react";
import { MoteHaloButton, MoteHaloSelect } from "@motehalo/core-design-system";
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
  readonly onResetFilters: () => void;
}

function anomalyBadgeText(anom: CacheAnomaly): string {
  if (anom.kind === "cleared") return "缓存清空";
  if (anom.kind === "missed") return "连续未命中";
  return "命中骤降";
}

function anomalyTooltip(anom: CacheAnomaly): string {
  const sec = Math.round(anom.gapMs / 1000);
  if (anom.kind === "missed") {
    return `短间隔连续未命中：距上次同模型请求（输入 ${formatUsageTokens(anom.prevTotalIn)}）仅 ${sec}s，缓存读取仍为 0`;
  }
  return `短间隔${anom.kind === "cleared" ? "缓存清空" : "缓存骤降"}：距上次同模型请求 ${sec}s，命中率由 ${anom.prevHit.toFixed(1)}% 降至 ${anom.curHit.toFixed(1)}%`;
}

function formatSpeedSubline(ev: UsageEvent, isCompact: boolean): string {
  if (ev.ttftMs != null) return formatTtftShort(ev.ttftMs);
  if (ev.durationMs != null) return isCompact ? formatTtftShort(ev.durationMs) : `总 ${formatTtftShort(ev.durationMs)}`;
  return "-";
}

function formatSpeedTooltip(ev: UsageEvent): string | undefined {
  const parts: string[] = [];
  if (ev.tps != null) {
    parts.push(ev.tpsMode === "stream" ? `流式输出 ${ev.tps.toFixed(1)} tok/s` : `整步速率 ${ev.tps.toFixed(1)} tok/s（含首字等待）`);
  }
  if (ev.ttftMs != null) parts.push(`首字延迟 ${formatTtftShort(ev.ttftMs)}`);
  if (ev.streamingMs != null) parts.push(`流式耗时 ${formatTtftShort(ev.streamingMs)}`);
  if (ev.durationMs != null) parts.push(`总耗时 ${formatTtftShort(ev.durationMs)}`);
  return parts.length > 0 ? parts.join(" · ") : undefined;
}

export const UsageEventsTab: React.FC<UsageEventsTabProps> = ({
  errorsOnly,
  page,
  items,
  loading,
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
  onResetFilters,
}) => {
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
            placeholder={errorsOnly ? "搜索错误消息、模型或账号..." : "搜索事件、模型、项目或请求 ID..."}
            className="h-full min-w-0 flex-1 bg-transparent text-[13px] outline-none placeholder:text-[var(--motehalo-text-tertiary)]"
            style={{ color: "var(--motehalo-text-primary)" }}
          />
          {query && (
            <button
              type="button"
              onClick={() => onChangeQuery("")}
              className="ml-1 inline-flex h-4 w-4 items-center justify-center rounded-full cursor-pointer hover:bg-[var(--motehalo-surface-subtle)]"
              style={{ color: "var(--motehalo-text-tertiary)" }}
              aria-label="清空搜索"
            >
              <X size={10} />
            </button>
          )}
        </div>

        <MoteHaloSelect
          compact
          aria-label="账号筛选"
          value={accountEmail || "all"}
          onValueChange={onChangeAccount}
          className="h-[34px] w-auto min-w-[124px] max-w-[210px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <option value="all">全部账号</option>
          {accounts.map((email) => (
            <option key={email} value={email}>
              {maskIdentity(email, privacyMode)}
            </option>
          ))}
          {page?.hasUnattributed && <option value="__unattributed__">历史未归属</option>}
        </MoteHaloSelect>

        <MoteHaloSelect
          compact
          aria-label="模型筛选"
          value={model || "all"}
          onValueChange={onChangeModel}
          className="h-[34px] w-auto min-w-[124px] max-w-[200px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
          style={{
            backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
            border: "1px solid var(--usage-card-border, var(--motehalo-border))",
          }}
        >
          <option value="all">全部模型</option>
          {models.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </MoteHaloSelect>

        {!errorsOnly && (
          <MoteHaloSelect
            compact
            aria-label="结果筛选"
            data-testid="usage-requests-status-select"
            value={status || "all"}
            onValueChange={onChangeStatus}
            className="h-[34px] w-auto min-w-[116px] rounded-full pl-3.5 pr-3 text-[13px] font-normal"
            style={{
              backgroundColor: "var(--usage-card-bg, var(--motehalo-surface))",
              border: "1px solid var(--usage-card-border, var(--motehalo-border))",
            }}
          >
            <option value="all">全部结果</option>
            <option value="success">成功</option>
            <option value="error">错误</option>
            <option value="recorded">已记录</option>
            <option value="cache-drop">
              缓存异常{page && page.anomalyCount > 0 ? ` (${page.anomalyCount})` : ""}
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
            <span>模型族：{modelGroup}</span>
            <button type="button" onClick={onClearModelGroup} className="cursor-pointer" aria-label="清除模型族">
              <X size={10} />
            </button>
          </span>
        )}
      </div>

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
        ) : items.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 py-12 text-center">
            <span className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
              {errorsOnly ? "暂无匹配的错误事件" : "暂无匹配的请求事件"}
            </span>
            <MoteHaloButton size="sm" variant="secondary" onClick={onResetFilters}>
              清除筛选条件
            </MoteHaloButton>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table
              data-testid={errorsOnly ? "usage-errors-table" : "usage-requests-table"}
              className="w-full min-w-[780px] border-collapse text-left text-[13px] tabular-nums"
            >
              <thead>
                <tr
                  className="h-9 text-[12px]"
                  style={{
                    color: "var(--motehalo-text-tertiary)",
                    borderBottom: "1px solid var(--usage-card-border, var(--motehalo-border))",
                  }}
                >
                  <th className="w-[158px] px-4 font-normal">时间</th>
                  <th className="px-3 font-normal">模型</th>
                  {errorsOnly ? (
                    <>
                      <th className="px-3 font-normal">错误详情</th>
                      <th className="w-[56px] px-3 text-right font-normal">复制</th>
                    </>
                  ) : (
                    <>
                      <th className="w-[72px] px-2.5 font-normal">结果</th>
                      {showLatencyCol && <th className="w-[108px] px-2.5 text-right font-normal">速度 / 延迟</th>}
                      <th className="w-[78px] px-2.5 text-right font-normal">输入</th>
                      <th className="w-[86px] px-2.5 text-right font-normal">缓存读取</th>
                      <th className="w-[92px] px-2.5 text-right font-normal">缓存命中率</th>
                      <th className="w-[76px] px-2.5 text-right font-normal">输出</th>
                      <th className="w-[84px] px-4 text-right font-normal">费用</th>
                    </>
                  )}
                </tr>
              </thead>
              <tbody>
                {items.map((ev, idx) => {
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
                  const statusLabel = ev.status === "error" ? "错误" : ev.status === "success" ? "成功" : "已记录";
                  const highCost = ev.costUsd != null && ev.costUsd >= 1;
                  return (
                    <tr
                      key={`${ev.id}-${idx}`}
                      className="h-12 border-b transition-colors last:border-b-0 hover:bg-[var(--motehalo-surface-subtle)]"
                      style={{
                        borderColor: "var(--usage-card-border, var(--motehalo-border))",
                        backgroundColor: anom
                          ? "color-mix(in srgb, var(--motehalo-danger) 6%, transparent)"
                          : undefined,
                      }}
                    >
                      <td className="px-4 text-[12px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                        <div className="whitespace-nowrap">{formatUsageDateTime(ev.timestampMs, true)}</div>
                        {showAccountSubline && ev.accountEmail && (
                          <div className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                            {maskIdentity(ev.accountEmail, privacyMode)}
                          </div>
                        )}
                      </td>

                      <td className="min-w-[148px] px-3" style={{ color: "var(--motehalo-text-primary)" }}>
                        <div className="flex items-center gap-1.5">
                          <span className="truncate whitespace-nowrap font-medium">{ev.model || "未知模型"}</span>
                          {isCompact && (
                            <span
                              className="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium"
                              style={{
                                backgroundColor: "var(--usage-primary-soft, var(--motehalo-accent-soft))",
                                color: "var(--usage-primary, var(--motehalo-accent))",
                              }}
                            >
                              压缩
                            </span>
                          )}
                        </div>
                        {ev.projectName && (
                          <div className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                            {ev.projectName}
                          </div>
                        )}
                      </td>

                      {errorsOnly ? (
                        <>
                          <td
                            className="max-w-[420px] px-3 text-[12px]"
                            style={{ color: "var(--usage-danger-text, var(--motehalo-danger))" }}
                          >
                            <div className="line-clamp-2 break-all" title={ev.error}>
                              {ev.error || "未知错误"}
                            </div>
                          </td>
                          <td className="px-3 text-right">
                            <button
                              type="button"
                              onClick={() => void copyError(ev)}
                              title="复制错误信息"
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
                          <td className="px-2.5">
                            <span className="inline-flex items-center gap-1.5 text-[12px]" style={{ color: statusColor }}>
                              <span
                                className="h-1.5 w-1.5 rounded-full"
                                style={{ backgroundColor: statusDotColor }}
                              />
                              {statusLabel}
                            </span>
                          </td>

                          {showLatencyCol && (
                            <td className="px-2.5 text-right tabular-nums" title={formatSpeedTooltip(ev)}>
                              <div style={{ color: "var(--motehalo-text-primary)" }}>
                                {ev.tps != null ? `${ev.tps.toFixed(1)} tok/s` : "-"}
                              </div>
                              <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                                {formatSpeedSubline(ev, isCompact)}
                              </div>
                            </td>
                          )}

                          <td className="px-2.5 text-right tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                            {formatUsageTokens(ev.inputTokens)}
                          </td>

                          <td className="px-2.5 text-right tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
                            {formatUsageTokens(ev.cacheReadTokens)}
                          </td>

                          <td
                            className="px-2.5 text-right tabular-nums"
                            title={anom ? anomalyTooltip(anom) : undefined}
                          >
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
                                className="mt-0.5 inline-flex items-center gap-0.5 rounded px-1 py-0.5 text-[9.5px] font-medium"
                                style={{
                                  backgroundColor: "var(--motehalo-danger-soft)",
                                  color: "var(--usage-danger-text, var(--motehalo-danger))",
                                }}
                              >
                                <AlertTriangle size={9} />
                                {anomalyBadgeText(anom)}
                              </span>
                            )}
                          </td>

                          <td className="px-2.5 text-right tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                            {formatUsageTokens(ev.outputTokens)}
                          </td>

                          <td
                            className="px-4 text-right font-medium tabular-nums"
                            style={{ color: highCost ? "var(--motehalo-warning)" : "var(--motehalo-text-primary)" }}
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
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* 底部计数与增量加载 */}
      <div className="flex items-center justify-between text-[12px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <span className="tabular-nums">
          已显示 {items.length} / {page?.total ?? items.length} 条记录
        </span>
        {page?.hasMore && (
          <MoteHaloButton size="sm" variant="secondary" disabled={loading} onClick={onLoadMore}>
            {loading ? "加载中..." : "加载更多 (+50)"}
          </MoteHaloButton>
        )}
      </div>
    </div>
  );
};
