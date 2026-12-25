import "../../locales/zh-CN";
import React from "react";
import { maskIdentity } from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCompactTokens as tokens,
  formatShortTime,
  formatUsd,
  type CodexRevProxySnapshot as Snapshot,
  type CodexRevProxyLogRecord as Row,
} from "../types";

export const outcomes: Record<string, string> = {
  get active() { return t("codex:revproxy.tabs.logs.outActive"); },
  get ok() { return t("codex:revproxy.tabs.logs.outOk"); },
  get rate_limit() { return t("codex:revproxy.tabs.logs.outRateLimit"); },
  get auth_error() { return t("codex:revproxy.tabs.logs.outAuthError"); },
  get error() { return t("codex:revproxy.tabs.logs.outError"); },
  get canceled() { return t("codex:revproxy.tabs.logs.outCanceled"); },
  get incomplete() { return t("codex:revproxy.tabs.logs.outIncomplete"); },
};

export const timing = (v?: number) => (v && v > 0 ? (v >= 1000 ? `${(v / 1000).toFixed(2)}s` : `${v}ms`) : "—");

export const client = (s: Snapshot, r: Row) =>
  s.config.clients.find((c) => c.id === r.clientId)?.name ?? (r.clientId ? t("codex:revproxy.tabs.logs.clientRemoved") : t("codex:revproxy.tabs.logs.clientUnassigned"));

export const transportLabel = (r: Row) =>
  r.method === "GET" || r.method === "WS" ? "WS" : r.stream ? "SSE" : "HTTP";

export function RequestHeader() {
  useAppLocale();
  return (
    <div className="rp-row text-[11px] font-medium text-ink-muted">
      <span>{t("codex:revproxy.tabs.logs.hTime")}</span>
      <span>{t("codex:revproxy.tabs.logs.hStatus")}</span>
      <span className="rp-extra">{t("codex:revproxy.tabs.logs.hProto")}</span>
      <span className="rp-extra">{t("codex:revproxy.tabs.logs.hClient")}</span>
      <span>{t("codex:revproxy.tabs.logs.hModel")}</span>
      <span>{t("codex:revproxy.tabs.logs.hAccount")}</span>
      <span className="rp-wide rp-extra">{t("codex:revproxy.tabs.logs.hTtft")}</span>
      <span>{t("codex:revproxy.tabs.logs.hLatency")}</span>
      <span className="rp-medium">Token</span>
      <span className="rp-wide rp-extra">{t("codex:revproxy.tabs.logs.hCost")}</span>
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
  useAppLocale();
  const isLive = r.outcome === "active";
  const statusColor =
    r.outcome === "ok"
      ? "var(--motehalo-success-text)"
      : isLive
        ? "var(--motehalo-accent-text)"
        : r.outcome === "canceled"
          ? "var(--motehalo-text-tertiary)"
          : r.outcome === "rate_limit"
            ? "var(--motehalo-warning-text)"
            : "var(--motehalo-danger-text)";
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
        <span className="truncate">{outcomes[r.outcome] ?? t("codex:revproxy.tabs.logs.unknown")}</span>
      </span>
      <span className="rp-extra">
        <span
          className="inline-flex rounded-[5px] px-1.5 py-0.5 font-mono text-[9.5px] font-semibold"
          style={{
            backgroundColor: proto === "WS" ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
            color: proto === "WS" ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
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
          <span className="text-[9.5px]" style={{ color: "var(--motehalo-success-text)" }} title={t("codex:revproxy.tabs.logs.cacheTip", { pct: hitPct })}>
            {hitPct}%
          </span>
        )}
      </span>
      <span className="rp-wide rp-extra font-mono text-[11px] text-ink-muted">{formatUsd(r.estimatedCostUsd)}</span>
    </button>
  );
};
