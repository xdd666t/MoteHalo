import { maskIdentity } from "@mote/ai-sdk";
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
export const timing = (v?: number) => (v ? (v >= 1000 ? (v / 1000).toFixed(2) + "s" : v + "ms") : "—");
export const client = (s: Snapshot, r: Row) =>
  s.config.clients.find((c) => c.id === r.clientId)?.name ?? (r.clientId ? "已移除" : "未归属");
export function RequestHeader() {
  return (
    <div className="rp-row text-[11px] text-ink-muted">
      <span>时间</span>
      <span>结果</span>
      <span className="rp-extra">客户端</span>
      <span>模型</span>
      <span>账号</span>
      <span className="rp-wide rp-extra">首 Token</span>
      <span>耗时</span>
      <span className="rp-medium">Token</span>
      <span className="rp-wide rp-extra">折算</span>
    </div>
  );
}
export function RequestRow({ s, row: r, privacy, onClick }: { s: Snapshot; row: Row; privacy: boolean; onClick: () => void }) {
  return (
    <button className="rp-row" onClick={onClick}>
      <span className="text-ink-muted">{formatShortTime(r.timestampMs)}</span>
      <span
        style={{
          color:
            r.outcome === "ok"
              ? "#13956f"
              : r.outcome === "active"
                ? "var(--mote-accent)"
                : r.outcome === "canceled"
                  ? "var(--muted)"
                  : "var(--mote-danger)",
        }}
      >
        {outcomes[r.outcome] ?? "未知"}
      </span>
      <span className="rp-extra">{client(s, r)}</span>
      <span title={r.model}>{r.model || "—"}</span>
      <span>{r.accountLabel ? maskIdentity(r.accountLabel, privacy) : "—"}</span>
      <span className="rp-wide rp-extra">{timing(r.ttftMs)}</span>
      <span>{timing(r.outcome === "active" ? Date.now() - r.timestampMs : r.latencyMs)}</span>
      <span className="rp-medium">{tokens(r.totalTokens)}</span>
      <span className="rp-wide rp-extra">{formatUsd(r.estimatedCostUsd)}</span>
    </button>
  );
}
