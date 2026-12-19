import React, { useEffect } from "react";
import { useRpcQuery, useTraceString } from "@motehalo/app-desktop-ipc";
import { maskIdentity } from "@motehalo/ai-sdk";
import { MoteHaloProgressBar } from "@motehalo/core-design-system";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import { ActivityHeatmap } from "../charts/ActivityHeatmap";
import { TokenBreakdownBar } from "../charts/LatencyWaterfallBar";
import {
  formatCompactTokens as tokens,
  formatUsd as usd,
  type CodexRevProxySnapshot as Snapshot,
} from "../types";
import type { RevProxyLogQuery } from "../useCodexRevProxy";

const RANGES: Record<string, number> = {
  "24h": 1440,
  "7d": 10080,
  "30d": 43200,
  "365d": 525600,
};

const OUTCOME_LABELS: Record<string, string> = {
  ok: "成功",
  error: "其他错误",
  rate_limit: "限流",
  auth_error: "鉴权异常",
  canceled: "已取消",
  incomplete: "流未完成",
};

export interface CodexRevProxyAnalysisTabProps {
  readonly snapshot: Snapshot;
  readonly privacyMode: boolean;
  readonly open: (q: RevProxyLogQuery) => void;
}

export const CodexRevProxyAnalysisTab: React.FC<CodexRevProxyAnalysisTabProps> = ({
  snapshot: s,
  privacyMode,
  open,
}) => {
  const [range, setRange] = useTraceString(K.codexRevproxyRange);
  const now = s.updatedAtMs || Date.now();
  const minutes = RANGES[range] ?? 10080;
  const from = Math.ceil(now / 60000) * 60000 - minutes * 60000;

  const { data: report, refetch } = useRpcQuery("codex.revproxyReport", { from }, { placeholderData: (p) => p, staleTime: 5000 });
  const { data: yearReport } = useRpcQuery(
    "codex.revproxyReport",
    { from: new Date().setHours(0, 0, 0, 0) - 364 * 86400000 },
    { staleTime: 60000 },
  );

  useEffect(() => {
    void refetch({ cancelRefetch: false });
  }, [s.updatedAtMs, refetch]);

  const total = report?.total;
  const ranks = report
    ? ([
        ["模型分布", "model", report.models],
        ["账号分布", "accountId", report.accounts],
        ["客户端分布", "clientId", report.clients],
        ["状态分布", "outcome", report.outcomes],
      ] as const)
    : [];

  const formatRankLabel = (field: string, id: string) => {
    if (!id) return "未归属";
    if (field === "accountId") {
      return maskIdentity(s.poolAccounts.find((a) => a.accountId === id)?.email ?? "已移除账号", privacyMode);
    }
    if (field === "clientId") {
      return s.config.clients.find((c) => c.id === id)?.name ?? "已移除客户端";
    }
    return OUTCOME_LABELS[id] ?? id;
  };

  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-analysis">
      <div className="rp-title">
        <div className="flex items-baseline gap-2">
          <h3 className="text-[14px]">多维用量分析</h3>
          <small>
            {tokens(total?.tokens ?? 0)} Token · 折算 {usd(total?.cost ?? 0)} · 缓存省 {usd(total?.saved ?? 0)}
          </small>
        </div>
        <select
          className="rp-select"
          aria-label="分析时间范围"
          value={Object.hasOwn(RANGES, range) ? range : "7d"}
          onChange={(e) => setRange(e.target.value)}
        >
          {Object.keys(RANGES).map((k) => (
            <option key={k} value={k}>
              近 {k}
            </option>
          ))}
        </select>
      </div>

      {total && (
        <TokenBreakdownBar
          inputTokens={total.input}
          cachedTokens={total.cached}
          outputTokens={total.output}
          savedUsd={total.saved}
        />
      )}

      <div className="rp-grid">
        {ranks.map(([title, field, buckets]) => {
          const entries = Object.entries(buckets).sort((a, b) => b[1].n - a[1].n);
          return (
            <section key={title} className="rp-panel flex flex-col gap-2">
              <h3>{title}</h3>
              <div className="max-h-56 overflow-y-auto pr-1">
                {entries.length === 0 ? (
                  <div className="py-6 text-center text-xs text-ink-muted">暂无分布数据</div>
                ) : (
                  entries.map(([id, stat]) => (
                    <button
                      key={id}
                      type="button"
                      disabled={!id}
                      onClick={() => open({ from, [field]: id })}
                      className="mb-2.5 block w-full rounded-[8px] p-1.5 text-left transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                    >
                      <div className="mb-1 flex items-center justify-between gap-2 text-xs">
                        <span className="truncate font-medium">{formatRankLabel(field, id)}</span>
                        <span className="font-mono font-semibold">{stat.n}</span>
                      </div>
                      <MoteHaloProgressBar percent={(100 * stat.n) / Math.max(total?.n ?? 1, 1)} height={3} tone="accent" />
                      <small className="mt-0.5 block">
                        {tokens(stat.tokens)} Token · {usd(stat.cost)} · 失败 {stat.errors}
                      </small>
                    </button>
                  ))
                )}
              </div>
            </section>
          );
        })}
      </div>

      <section className="rp-panel flex flex-col gap-2">
        <h3>过去 365 天活跃热力图</h3>
        <ActivityHeatmap yearReport={yearReport} onSelectDay={(r) => open(r)} />
      </section>
    </div>
  );
};
