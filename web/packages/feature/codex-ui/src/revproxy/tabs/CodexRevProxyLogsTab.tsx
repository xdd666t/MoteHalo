import React, { useCallback, useEffect, useRef, useState } from "react";
import { Loader2, RefreshCw, Search, Trash2 } from "lucide-react";
import { MoteBadge, MoteButton } from "@mote/core-design-system";
import { maskIdentity } from "@mote/ai-sdk";
import type { RevProxyLogQuery } from "../useCodexRevProxy";
import {
  formatCompactTokens,
  formatShortTime,
  formatUsd,
  type CodexRevProxyLogRecord,
  type CodexRevProxyLogsPage,
} from "../types";

export interface CodexRevProxyLogsTabProps {
  readonly privacyMode: boolean;
  readonly updatedAtMs: number;
  readonly busy: boolean;
  readonly onQueryLogs: (params: RevProxyLogQuery) => Promise<CodexRevProxyLogsPage>;
  readonly onClearLogs: () => Promise<void>;
}

const OUTCOME_FILTERS = [
  { id: "all", label: "全部" },
  { id: "ok", label: "成功" },
  { id: "rate_limit", label: "429 限流" },
  { id: "auth_error", label: "鉴权异常" },
  { id: "canceled", label: "客户端取消" },
  { id: "error", label: "其他错误" },
] as const;

function outcomeBadge(rec: CodexRevProxyLogRecord): { label: string; tone: "success" | "warning" | "danger" | "neutral" } {
  switch (rec.outcome) {
    case "ok":
      return { label: `${rec.statusCode || 200}`, tone: "success" };
    case "rate_limit":
      return { label: "429", tone: "warning" };
    case "auth_error":
      return { label: `${rec.statusCode || 401}`, tone: "danger" };
    case "canceled":
      return { label: "取消", tone: "neutral" };
    default:
      return { label: `${rec.statusCode || "ERR"}`, tone: "danger" };
  }
}

export const CodexRevProxyLogsTab: React.FC<CodexRevProxyLogsTabProps> = ({
  privacyMode,
  updatedAtMs,
  busy,
  onQueryLogs,
  onClearLogs,
}) => {
  // @ephemeral-state: 请求日志筛选器为临时排查视图状态
  const [outcome, setOutcome] = useState("all");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState<CodexRevProxyLogsPage>({ items: [], total: 0, hasMore: false });
  const [loading, setLoading] = useState(false);

  const latestQuery = useRef(0);
  const load = useCallback(async (manual = false) => {
    const id = ++latestQuery.current;
    if (manual) setLoading(true);
    try {
      const res = await onQueryLogs({ outcome, search, offset: 0, limit: 80 });
      if (id === latestQuery.current) setPage(res);
    } finally {
      if (id === latestQuery.current) setLoading(false);
    }
  }, [onQueryLogs, outcome, search]);

  useEffect(() => {
    void load();
  }, [load, updatedAtMs]);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3" data-testid="codex-revproxy-tab-logs">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1">
          {OUTCOME_FILTERS.map((f) => {
            const active = outcome === f.id;
            return (
              <button
                key={f.id}
                type="button"
                onClick={() => setOutcome(f.id)}
                className="cursor-pointer rounded-[8px] px-2.5 py-1 text-[11px] font-medium transition-colors"
                style={{
                  backgroundColor: active ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                  color: active ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                  border: active ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
                }}
              >
                {f.label}
              </button>
            );
          })}
        </div>

        <div className="flex items-center gap-1.5">
          <div
            className="flex h-7 w-[170px] items-center gap-1.5 rounded-[8px] px-2"
            style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
          >
            <Search size={11} style={{ color: "var(--mote-text-tertiary)" }} />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜模型/账号/错误..."
              className="h-full w-full bg-transparent text-[11px] outline-none"
              style={{ color: "var(--mote-text-primary)" }}
            />
          </div>
          <MoteButton
            size="sm"
            variant="secondary"
            icon={loading ? <Loader2 size={12} className="animate-spin" /> : <RefreshCw size={12} />}
            disabled={loading}
            onClick={() => void load(true)}
          >
            刷新
          </MoteButton>
          <MoteButton
            size="sm"
            variant="secondary"
            icon={<Trash2 size={12} />}
            disabled={busy || page.total === 0}
            onClick={() => void onClearLogs()}
          >
            清空
          </MoteButton>
        </div>
      </div>

      <div
        className="mote-scroll-stable min-h-0 flex-1 overflow-auto overscroll-contain rounded-[12px]"
        style={{ backgroundColor: "var(--mote-surface)", border: "1px solid var(--mote-border)" }}
      >
        <table className="w-full border-collapse text-left text-[11px]">
          <thead className="sticky top-0 z-10 whitespace-nowrap">
            <tr
              style={{
                backgroundColor: "var(--mote-surface-subtle)",
                borderBottom: "1px solid var(--mote-border)",
                color: "var(--mote-text-tertiary)",
              }}
            >
              <th className="px-2.5 py-2 font-medium">时间</th>
              <th className="px-2.5 py-2 font-medium">状态</th>
              <th className="px-2.5 py-2 font-medium">模型</th>
              <th className="px-2.5 py-2 font-medium">路由账号</th>
              <th className="px-2.5 py-2 font-medium">Token (输入/缓/输出)</th>
              <th className="px-2.5 py-2 text-right font-medium">耗时</th>
              <th className="px-2.5 py-2 text-right font-medium">折算</th>
            </tr>
          </thead>
          <tbody>
            {page.items.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-10 text-center" style={{ color: "var(--mote-text-tertiary)" }}>
                  暂无反代请求流水（本地自动滚动保留最近 1000 条真实请求）
                </td>
              </tr>
            ) : (
              page.items.map((rec) => {
                const badge = outcomeBadge(rec);
                return (
                  <tr
                    key={rec.id}
                    title={rec.errorMessage || rec.path}
                    style={{ borderTop: "1px solid var(--mote-border)" }}
                  >
                    <td className="whitespace-nowrap px-2.5 py-2 font-mono tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
                      {formatShortTime(rec.timestampMs)}
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2">
                      <MoteBadge tone={badge.tone}>{badge.label}</MoteBadge>
                    </td>
                    <td className="max-w-[160px] truncate px-2.5 py-2 font-mono font-medium" style={{ color: "var(--mote-text-primary)" }}>
                      {rec.model}
                    </td>
                    <td className="max-w-[150px] truncate px-2.5 py-2" style={{ color: "var(--mote-text-secondary)" }}>
                      {rec.accountLabel ? maskIdentity(rec.accountLabel, privacyMode) : "号池自动路由"}
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2 font-mono tabular-nums" style={{ color: "var(--mote-text-secondary)" }}>
                      {rec.totalTokens > 0
                        ? `${formatCompactTokens(rec.inputTokens)} / ${formatCompactTokens(rec.cachedTokens)} / ${formatCompactTokens(rec.outputTokens)}`
                        : rec.errorMessage
                          ? rec.errorMessage.slice(0, 36)
                          : "--"}
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2 text-right font-mono tabular-nums" style={{ color: "var(--mote-text-tertiary)" }}>
                      {rec.latencyMs}ms
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2 text-right font-mono tabular-nums" style={{ color: "var(--mote-text-primary)" }}>
                      {formatUsd(rec.estimatedCostUsd)}
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
};
