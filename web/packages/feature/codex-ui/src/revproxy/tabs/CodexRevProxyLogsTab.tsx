import React, { useEffect, useRef, useState } from "react";
import { Download, Pause, Play, RefreshCw, RotateCcw, Trash2, X } from "lucide-react";
import { maskIdentity } from "@mote/ai-sdk";
import { MoteBadge, MoteButton, MoteDialogFrame, showMoteToast } from "@mote/core-design-system";
import { useTraceString } from "@mote/app-desktop-ipc";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import { LatencyWaterfallBar, TokenBreakdownBar } from "../charts/LatencyWaterfallBar";
import {
  formatUsd,
  type CodexRevProxySnapshot as Snapshot,
  type CodexRevProxyLogRecord as Row,
  type CodexRevProxyLogsPage as Page,
} from "../types";
import type { RevProxyLogQuery as Query } from "../useCodexRevProxy";
import { RequestRow, RequestHeader, outcomes, timing, client, transportLabel } from "./RequestRow";

type Props = {
  readonly snapshot: Snapshot;
  readonly privacyMode: boolean;
  readonly onQueryLogs: (q: Query) => Promise<Page>;
  readonly onClearLogs: () => Promise<void>;
};

function parseQuery(text: string): Query {
  try {
    return JSON.parse(text) ?? {};
  } catch {
    return {};
  }
}

function buildFields(r: Row, s: Snapshot) {
  const speed = r.ttftMs && r.latencyMs > r.ttftMs && r.outputTokens > 0 ? (r.outputTokens * 1000) / (r.latencyMs - r.ttftMs) : 0;
  return {
    时间: new Date(r.timestampMs).toLocaleString(),
    状态: outcomes[r.outcome] ?? r.outcome,
    HTTP: r.statusCode || "—",
    客户端: client(s, r),
    请求模型: r.requestModel || r.model,
    响应模型: r.responseModel || r.model || "—",
    推理强度: r.reasoning || "—",
    服务层级: r.tier || "—",
    传输协议: transportLabel(r),
    首字延迟: timing(r.ttftMs),
    总耗时: timing(r.latencyMs),
    生成速度: speed ? `${speed.toFixed(1)} tok/s` : "—",
    输入Token: r.inputTokens,
    缓存读取: r.cachedTokens,
    缓存命中: r.inputTokens ? `${((100 * r.cachedTokens) / r.inputTokens).toFixed(1)}%` : "—",
    输出Token: r.outputTokens,
    推理Token: r.reasoningTokens ?? "—",
    折算价值: formatUsd(r.estimatedCostUsd),
    缓存节省: formatUsd(r.savedUsd ?? 0),
  };
}

async function exportCSV(q: Query, s: Snapshot, query: Props["onQueryLogs"]) {
  const parts: string[] = ["\ufeff"];
  let cursor = { ...q, limit: 500 };
  while (true) {
    const p = await query(cursor);
    for (const row of p.items) {
      const data = buildFields(row, s);
      if (parts.length === 1) parts.push(`${Object.keys(data).join(",")}\r\n`);
      parts.push(
        `${Object.values(data)
          .map((v) => `"${String(v).replace(/^([=+@\-\t\r])/, "'$1").replaceAll('"', '""')}"`)
          .join(",")}\r\n`,
      );
    }
    const last = p.items.at(-1);
    if (!last || !p.hasMore) break;
    cursor = { ...cursor, before: last.timestampMs, beforeId: last.id };
  }
  if (parts.length === 1) {
    showMoteToast("没有匹配的请求记录");
    return;
  }
  const url = URL.createObjectURL(new Blob(parts, { type: "text/csv;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = "mote-revproxy-requests.csv";
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 5000);
}

function usePages(s: Snapshot, raw: string, query: Props["onQueryLogs"], paused: boolean) {
  const ref = useRef(query);
  ref.current = query;
  const seq = useRef(0);
  const [data, setData] = useState<Page>({ items: [], total: 0, hasMore: false });
  const [delta, setDelta] = useState(0);
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);
  const previous = useRef<string | null>(null);
  const pending = useRef(false);
  const frozen = useRef(paused);
  frozen.current = paused;
  const current = useRef(data);
  current.current = data;

  const load = async (more = false) => {
    if (pending.current) return;
    pending.current = true;
    const id = ++seq.current;
    const last = more ? current.current.items.at(-1) : null;
    setBusy(true);
    try {
      const next = await ref.current({ ...parseQuery(raw), before: last?.timestampMs, beforeId: last?.id, limit: 120 });
      if (id !== seq.current) return;
      setFailure("");
      if (last) {
        setData((old) => ({ ...next, total: old.total, items: [...old.items, ...next.items] }));
        return;
      }
      if (frozen.current && previous.current === raw) {
        setDelta(Math.max(0, next.total - current.current.total));
        return;
      }
      previous.current = raw;
      setData(next);
      setDelta(0);
    } catch {
      if (id === seq.current) setFailure("读取流水失败，请重试");
    } finally {
      if (id === seq.current) {
        pending.current = false;
        setBusy(false);
      }
    }
  };

  useEffect(() => {
    const t = setTimeout(() => void load(), 150);
    return () => {
      seq.current++;
      pending.current = false;
      clearTimeout(t);
    };
  }, [raw]);

  useEffect(() => {
    if (previous.current === raw) void load();
  }, [s.updatedAtMs, paused]);

  return { data, delta, load, busy, failure };
}

export const CodexRevProxyLogsTab: React.FC<Props> = ({ snapshot: s, privacyMode: privacy, onQueryLogs, onClearLogs }) => {
  const [raw, setRaw] = useTraceString(K.codexRevproxyFilters);
  const [columns, setColumns] = useTraceString(K.codexRevproxyColumns);
  const q = parseQuery(raw);
  // @ephemeral-state: 阅读锚点、暂停开关、抽屉选中行、导出与清空二次确认
  const [selected, select] = useState<Row | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [paused, pause] = useState(false);
  const [top, setTop] = useState(0);
  const [exporting, setExporting] = useState(false);
  const [tickNow, setTickNow] = useState(() => Date.now());
  const list = useRef<HTMLDivElement>(null);
  const { data, load, busy, delta, failure } = usePages(s, raw, onQueryLogs, paused || Boolean(selected));

  useEffect(() => {
    if (s.active.length === 0) return;
    const timer = setInterval(() => setTickNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [s.active.length]);

  const resume = () => {
    pause(false);
    setTop(0);
    list.current?.scrollTo?.(0, 0);
    select(null);
  };
  const patch = (p: Query, clear = false) => {
    resume();
    setRaw(JSON.stringify(clear ? {} : { ...q, ...p }));
  };

  const start = Math.max(0, Math.floor(top / 38) - 5);
  const live = useRef(s.active);
  if (!paused && !selected) live.current = s.active;
  const active = live.current.filter(
    (r) =>
      (!q.search || r.id === q.search) &&
      !q.outcome &&
      !q.from &&
      !q.accountId &&
      !q.model &&
      !q.minLatency &&
      !q.missOnly &&
      (!q.clientId || q.clientId === r.clientId),
  );
  const rows = [...active, ...data.items];

  useEffect(() => {
    const onEsc = (ev: KeyboardEvent) => {
      if (ev.key === "Escape" && !confirm) select(null);
    };
    window.addEventListener("keydown", onEsc);
    return () => window.removeEventListener("keydown", onEsc);
  }, [confirm]);

  return (
    <div className="rp-content relative !overflow-hidden" data-testid="codex-revproxy-tab-logs">
      <div className="flex flex-wrap gap-2">
        <input
          className="rp-input flex-1 !min-w-40"
          aria-label="检索流水"
          placeholder="搜索模型、账号或请求 ID..."
          value={q.search ?? ""}
          onChange={(e) => patch({ search: e.target.value })}
        />
        <select className="rp-select" aria-label="结果" value={q.outcome ?? ""} onChange={(e) => patch({ outcome: e.target.value })}>
          <option value="">全部状态</option>
          <option value="failed">全部失败</option>
          {Object.entries(outcomes)
            .filter(([k]) => k !== "active")
            .map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
        </select>
        <select className="rp-select max-w-36" aria-label="客户端" value={q.clientId ?? ""} onChange={(e) => patch({ clientId: e.target.value })}>
          <option value="">全部客户端</option>
          {s.config.clients.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
        <select className="rp-select max-w-40" aria-label="账号" value={q.accountId ?? ""} onChange={(e) => patch({ accountId: e.target.value })}>
          <option value="">全部账号</option>
          {s.poolAccounts.map((a) => (
            <option key={a.accountId} value={a.accountId}>
              {maskIdentity(a.email, privacy)}
            </option>
          ))}
        </select>
        <select className="rp-select max-w-40" aria-label="模型" value={q.model ?? ""} onChange={(e) => patch({ model: e.target.value })}>
          <option value="">全部模型</option>
          {s.modelStats.map((a) => (
            <option key={a.model}>{a.model}</option>
          ))}
        </select>
        <button type="button" className="rp-pill" aria-pressed={Boolean(q.minLatency)} onClick={() => patch({ minLatency: q.minLatency ? 0 : 5000 })}>
          ≥ 5s 慢请求
        </button>
        <button type="button" className="rp-pill" aria-pressed={Boolean(q.missOnly)} onClick={() => patch({ missOnly: !q.missOnly })}>
          未命中缓存
        </button>
        <MoteButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={() => patch({}, true)}>
          重置
        </MoteButton>
      </div>

      <div className="rp-title">
        <div className="flex items-center gap-2">
          <span className="font-medium">{failure || `${data.total} 条记录`}</span>
          <small>
            {q.from ? `${new Date(q.from).toLocaleString()} – ${new Date(q.to ?? Date.now()).toLocaleString()}` : "最近 30 天明细"}
          </small>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <MoteButton
            size="sm"
            variant="secondary"
            icon={paused || selected ? <Play size={11} /> : <Pause size={11} />}
            onClick={() => (paused || selected ? resume() : pause(true))}
          >
            {paused || selected ? (delta ? `恢复 (+${delta})` : "恢复跟随") : "暂停跟随"}
          </MoteButton>
          <MoteButton size="sm" variant="secondary" icon={<RefreshCw size={11} />} onClick={() => { resume(); void load(); }}>
            刷新
          </MoteButton>
          <button
            type="button"
            className="rp-pill"
            aria-pressed={columns === "compact"}
            onClick={() => setColumns(columns === "compact" ? "default" : "compact")}
          >
            精简列
          </button>
          <MoteButton
            size="sm"
            variant="secondary"
            icon={<Download size={11} />}
            disabled={exporting}
            onClick={() => {
              setExporting(true);
              void exportCSV(q, s, onQueryLogs)
                .catch(() => showMoteToast("导出失败"))
                .finally(() => setExporting(false));
            }}
          >
            {exporting ? "导出中..." : "导出 CSV"}
          </MoteButton>
          <MoteButton size="sm" variant="danger" icon={<Trash2 size={11} />} onClick={() => setConfirm(true)}>
            清空
          </MoteButton>
        </div>
      </div>

      <div className={`rp-panel rp-requests flex min-h-0 flex-1 flex-col !p-1 ${columns === "compact" ? "rp-reduced" : ""}`}>
        <RequestHeader />
        <div
          ref={list}
          className="min-h-0 flex-1 overflow-auto"
          onScroll={(e) => {
            const y = e.currentTarget.scrollTop;
            setTop(y);
            if (y > 15) pause(true);
          }}
        >
          <div style={{ height: rows.length * 38, paddingTop: start * 38 }}>
            {rows.slice(start, start + 64).map((r) => (
              <RequestRow key={r.id} row={r} s={s} privacy={privacy} nowMs={tickNow} onClick={() => select(r)} />
            ))}
          </div>
          {!rows.length && <div className="py-12 text-center text-xs text-ink-muted">{busy ? "读取流水中..." : "没有匹配的请求"}</div>}
          {data.hasMore && (
            <MoteButton
              size="sm"
              variant="secondary"
              className="my-2 w-full"
              disabled={busy}
              onClick={() => {
                pause(true);
                void load(true);
              }}
            >
              加载更早记录
            </MoteButton>
          )}
        </div>
      </div>

      <aside className="rp-drawer flex flex-col gap-3" aria-hidden={!selected} inert={!selected}>
        {selected && (
          <>
            <div className="rp-title">
              <div className="flex items-center gap-2">
                <h3>请求诊断详情</h3>
                <MoteBadge tone={selected.outcome === "ok" ? "success" : selected.outcome === "active" ? "accent" : "danger"}>
                  {outcomes[selected.outcome] ?? selected.outcome}
                </MoteBadge>
              </div>
              <button
                type="button"
                aria-label="关闭详情"
                onClick={() => select(null)}
                className="inline-flex h-7 w-7 items-center justify-center rounded-[7px] hover:bg-[var(--mote-surface-subtle)]"
              >
                <X size={14} />
              </button>
            </div>

            <div className="rounded-[9px] px-3 py-2 text-xs" style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}>
              <div className="font-mono text-[11px] text-ink-muted">{selected.method} {selected.path}</div>
              <div className="mt-0.5 break-all font-semibold">
                {selected.accountLabel ? maskIdentity(selected.accountLabel, privacy) : "未归属账号"}
              </div>
            </div>

            {selected.errorMessage && (
              <div
                className="rounded-[9px] px-3 py-2 font-mono text-[11px] break-words"
                style={{ backgroundColor: "var(--mote-danger-soft)", color: "var(--mote-danger)", border: "1px solid color-mix(in srgb, var(--mote-danger) 30%, transparent)" }}
              >
                {selected.errorMessage}
              </div>
            )}

            <LatencyWaterfallBar ttftMs={selected.ttftMs} latencyMs={selected.latencyMs} outputTokens={selected.outputTokens} />
            <TokenBreakdownBar
              inputTokens={selected.inputTokens}
              cachedTokens={selected.cachedTokens}
              outputTokens={selected.outputTokens}
              savedUsd={selected.savedUsd}
            />

            <div className="flex flex-col divide-y divide-[var(--mote-border)] text-xs">
              {Object.entries(buildFields(selected, s)).map(([k, v]) => (
                <div className="flex items-center justify-between gap-2 py-2" key={k}>
                  <span style={{ color: "var(--mote-text-tertiary)" }}>{k}</span>
                  <span className="max-w-[66%] break-all text-right font-mono">{v}</span>
                </div>
              ))}
            </div>

            <MoteButton
              size="sm"
              variant="secondary"
              onClick={() =>
                void navigator.clipboard.writeText(JSON.stringify(buildFields(selected, s), null, 2)).then(
                  () => showMoteToast("已复制脱敏诊断摘要"),
                  () => showMoteToast("复制失败"),
                )
              }
            >
              复制脱敏诊断摘要
            </MoteButton>
          </>
        )}
      </aside>

      <MoteDialogFrame
        open={confirm}
        onClose={() => setConfirm(false)}
        title="清空反代统计与流水？"
        tier="confirm"
        size="sm"
        footer={
          <MoteButton
            size="sm"
            variant="danger"
            onClick={() => {
              resume();
              void onClearLogs();
              setConfirm(false);
            }}
          >
            确认清空
          </MoteButton>
        }
      >
        将永久删除全部 30 天请求明细与 365 天汇总，无法撤销。
      </MoteDialogFrame>
    </div>
  );
};
