import React from "react";
import { maskIdentity } from "@motehalo/ai-sdk";
import {
  formatCompactTokens as tokens,
  formatShortTime,
  formatUsd,
  type CodexRevProxySnapshot as Snapshot,
  type CodexRevProxyLogRecord as Row,
} from "../types";

export const outcomes: Record<string, string> = {
  active: "进行中",
  ok: "成功",
  rate_limit: "限流",
  auth_error: "鉴权异常",
  error: "错误",
  canceled: "取消",
  incomplete: "流未完成",
};

export const timing = (v?: number) => (v && v > 0 ? (v >= 1000 ? `${(v / 1000).toFixed(2)}s` : `${v}ms`) : "—");

export const client = (s: Snapshot, r: Row) =>
  s.config.clients.find((c) => c.id === r.clientId)?.name ?? (r.clientId ? "已移除" : "未归属");

export const transportLabel = (r: Row) =>
  r.method === "GET" || r.method === "WS" ? "WS" : r.stream ? "SSE" : "HTTP";

export function RequestHeader() {
  return (
    <div className="rp-row text-[11px] font-medium text-ink-muted">
      <span>时间</span>
      <span>状态</span>
      <span className="rp-extra">协议</span>
      <span className="rp-extra">客户端</span>
      <span>模型</span>
      <span>账号</span>
      <span className="rp-wide rp-extra">首字</span>
      <span>耗时</span>
      <span className="rp-medium">Token</span>
      <span className="rp-wide rp-extra">折算</span>
    </div>
  );
}

export const RequestRow: React.FC<{
  readonly s: Snapshot;
  readonly row: Row;
  readonly privacy: boolean;
  readonly nowMs?: number;
  readonly onClick: () => void;
}> = ({ s, row: r, privacy, nowMs, onClick }) => {
  const isLive = r.outcome === "active";
  const statusColor =
    r.outcome === "ok"
      ? "var(--motehalo-success)"
      : isLive
        ? "var(--motehalo-accent)"
        : r.outcome === "canceled"
          ? "var(--motehalo-text-tertiary)"
          : r.outcome === "rate_limit"
            ? "var(--motehalo-warning)"
            : "var(--motehalo-danger)";
  const proto = transportLabel(r);
  const hitPct = r.inputTokens > 0 ? Math.round((r.cachedTokens * 100) / r.inputTokens) : 0;
  const elapsed = isLive ? Math.max(100, (nowMs ?? Date.now()) - r.timestampMs) : r.latencyMs;

  return (
    <button type="button" className="rp-row" onClick={onClick}>
      <span className="font-mono text-[11px] text-ink-muted">{formatShortTime(r.timestampMs)}</span>
      <span className="inline-flex items-center gap-1.5 font-medium" style={{ color: statusColor }}>
        <span
          className={`h-1.5 w-1.5 shrink-0 rounded-full ${isLive ? "animate-pulse" : ""}`}
          style={{ backgroundColor: statusColor }}
        />
        <span className="truncate">{outcomes[r.outcome] ?? "未知"}</span>
      </span>
      <span className="rp-extra">
        <span
          className="inline-flex rounded-[5px] px-1.5 py-0.5 font-mono text-[9.5px] font-semibold"
          style={{
            backgroundColor: proto === "WS" ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
            color: proto === "WS" ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
          }}
        >
          {proto}
        </span>
      </span>
      <span className="rp-extra text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
        {client(s, r)}
      </span>
      <span className="flex items-center gap-1" title={r.requestModel && r.requestModel !== r.model ? `${r.requestModel} → ${r.model}` : r.model}>
        <span className="truncate font-mono text-[11.5px]">{r.model || "—"}</span>
        {r.reasoning && (
          <span
            className="shrink-0 rounded-[4px] px-1 font-mono text-[9px]"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            {r.reasoning}
          </span>
        )}
      </span>
      <span className="text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
        {r.accountLabel ? maskIdentity(r.accountLabel, privacy) : "—"}
      </span>
      <span className="rp-wide rp-extra font-mono text-[11px] text-ink-muted">{timing(r.ttftMs)}</span>
      <span className="font-mono text-[11px]">{timing(elapsed)}</span>
      <span className="rp-medium inline-flex items-center gap-1 font-mono text-[11px]">
        <span>{tokens(r.totalTokens)}</span>
        {hitPct >= 20 && (
          <span className="text-[9.5px]" style={{ color: "var(--motehalo-success)" }} title={`提示词缓存命中 ${hitPct}%`}>
            {hitPct}%
          </span>
        )}
      </span>
      <span className="rp-wide rp-extra font-mono text-[11px] text-ink-muted">{formatUsd(r.estimatedCostUsd)}</span>
    </button>
  );
};
