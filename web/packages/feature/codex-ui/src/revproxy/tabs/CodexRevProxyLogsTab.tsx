import { useEffect, useRef, useState } from "react";
import { maskIdentity } from "@mote/ai-sdk";
import { showMoteToast, MoteDialogFrame } from "@mote/core-design-system";
import { useTraceString } from "@mote/app-desktop-ipc";
import { CODEXTraceKeys as K } from "../../generated/traceKeys";
import {
  formatUsd,
  type CodexRevProxySnapshot as Snapshot,
  type CodexRevProxyLogRecord as Row,
  type CodexRevProxyLogsPage as Page,
} from "../types";
import type { RevProxyLogQuery as Query } from "../useCodexRevProxy";
import { RequestRow, RequestHeader, outcomes, timing, client } from "./RequestRow";

type Props = {
  snapshot: Snapshot;
  privacyMode: boolean;
  onQueryLogs: (q: Query) => Promise<Page>;
  onClearLogs: () => Promise<void>;
};
function parse(text: string): Query {
  try {
    return JSON.parse(text) ?? {};
  } catch {
    return {};
  }
}
function fields(r: Row, s: Snapshot) {
  const speed =
    r.ttftMs && r.latencyMs > r.ttftMs && r.outputTokens > 0 ? (r.outputTokens * 1000) / (r.latencyMs - r.ttftMs) : 0;
  return {
    时间: new Date(r.timestampMs).toLocaleString(),
    状态: outcomes[r.outcome],
    HTTP: r.statusCode || "—",
    客户端: client(s, r),
    请求模型: r.requestModel || r.model,
    响应模型: r.responseModel || "—",
    推理强度: r.reasoning || "—",
    服务层级: r.tier || "—",
    传输: r.method === "GET" || r.method === "WS" ? "WebSocket" : r.stream ? "SSE" : "HTTP",
    首Token: timing(r.ttftMs),
    总耗时: timing(r.latencyMs),
    估算生成速度: speed ? speed.toFixed(1) + " tok/s" : "—",
    输入: r.inputTokens,
    缓存读取: r.cachedTokens,
    缓存命中: r.inputTokens ? ((100 * r.cachedTokens) / r.inputTokens).toFixed(1) + "%" : "—",
    输出: r.outputTokens,
    其中推理: r.reasoningTokens ?? "—",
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
      const data = fields(row, s);
      if (parts.length === 1) parts.push(Object.keys(data).join(",") + "\r\n");
      parts.push(
        Object.values(data)
          .map(
            (v) =>
              '"' +
              String(v)
                .replace(/^([=+@\-\t\r])/, "'$1")
                .replaceAll('"', '""') +
              '"',
          )
          .join(",") + "\r\n",
      );
    }
    const last = p.items.at(-1);
    if (!last || !p.hasMore) break;
    cursor = { ...cursor, before: last.timestampMs, beforeId: last.id };
  }
  if (parts.length === 1) {
    showMoteToast("没有匹配记录");
    return;
  }
  const url = URL.createObjectURL(new Blob(parts, { type: "text/csv;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = "mote-requests.csv";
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
      const next = await ref.current({ ...parse(raw), before: last?.timestampMs, beforeId: last?.id, limit: 120 });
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

export function CodexRevProxyLogsTab({ snapshot: s, privacyMode: privacy, onQueryLogs, onClearLogs }: Props) {
  const [raw, setRaw] = useTraceString(K.codexRevproxyFilters);
  const [columns, setColumns] = useTraceString(K.codexRevproxyColumns);
  const q = parse(raw);
  // @ephemeral-state: 阅读锚点、临时暂停、详情、导出与危险操作确认，仅本次打开有效
  const [selected, select] = useState<Row | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [paused, pause] = useState(false);
  const [top, setTop] = useState(0);
  const [exporting, setExporting] = useState(false);
  const list = useRef<HTMLDivElement>(null);
  const { data, load, busy, delta, failure } = usePages(s, raw, onQueryLogs, paused || !!selected);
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
    const esc = (ev: KeyboardEvent) => {
      if (ev.key === "Escape" && !confirm) select(null);
    };
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [confirm]);
  return (
    <div className="rp-content relative !overflow-hidden" data-testid="codex-revproxy-tab-logs">
      <div className="flex flex-wrap gap-2">
        <input
          className="rp-input flex-1 !min-w-36"
          aria-label="检索流水"
          placeholder="搜索模型、账号或请求标识"
          value={q.search ?? ""}
          onChange={(e) => patch({ search: e.target.value })}
        />
        <select
          className="rp-input"
          aria-label="结果"
          value={q.outcome ?? ""}
          onChange={(e) => patch({ outcome: e.target.value })}
        >
          <option value="">全部结果</option>
          <option value="failed">全部失败</option>
          {Object.entries(outcomes)
            .filter(([k]) => k !== "active")
            .map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
        </select>
        <select
          className="rp-input max-w-36"
          aria-label="客户端"
          value={q.clientId ?? ""}
          onChange={(e) => patch({ clientId: e.target.value })}
        >
          <option value="">全部客户端</option>
          {s.config.clients.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
        <select
          className="rp-input max-w-40"
          aria-label="账号"
          value={q.accountId ?? ""}
          onChange={(e) => patch({ accountId: e.target.value })}
        >
          <option value="">全部账号</option>
          {s.poolAccounts.map((a) => (
            <option key={a.accountId} value={a.accountId}>
              {maskIdentity(a.email, privacy)}
            </option>
          ))}
        </select>
        <select
          className="rp-input max-w-40"
          aria-label="模型"
          value={q.model ?? ""}
          onChange={(e) => patch({ model: e.target.value })}
        >
          <option value="">全部模型</option>
          {s.modelStats.map((a) => (
            <option key={a.model}>{a.model}</option>
          ))}
        </select>
        <button
          className="rp-pill"
          aria-pressed={!!q.minLatency}
          onClick={() => patch({ minLatency: q.minLatency ? 0 : 5000 })}
        >
          ≥ 5s
        </button>
        <button className="rp-pill" aria-pressed={!!q.missOnly} onClick={() => patch({ missOnly: !q.missOnly })}>
          未命中
        </button>
        <button className="rp-pill" onClick={() => patch({}, true)}>
          重置
        </button>
      </div>
      <div className="rp-title">
        <span>
          {failure || `${data.total} 条记录`}　
          <small>
            {q.from ? new Date(q.from).toLocaleString() + " – " + new Date(q.to ?? Date.now()).toLocaleString() : "最近 30 天"}
          </small>
        </span>
        <div className="flex gap-2">
          <button className="rp-pill" onClick={() => (paused || selected ? resume() : pause(true))}>
            {paused || selected ? (delta ? `新增 ${delta} 条` : "恢复跟随") : "暂停跟随"}
          </button>
          <button
            className="rp-pill"
            onClick={() => {
              resume();
              void load();
            }}
          >
            刷新
          </button>
          <button
            className="rp-pill"
            aria-pressed={columns === "compact"}
            onClick={() => setColumns(columns === "compact" ? "default" : "compact")}
          >
            精简列
          </button>
          <button
            className="rp-pill"
            disabled={exporting}
            onClick={() => {
              setExporting(true);
              void exportCSV(q, s, onQueryLogs)
                .catch(() => showMoteToast("导出失败"))
                .finally(() => setExporting(false));
            }}
          >
            {exporting ? "导出中" : "导出 CSV"}
          </button>
          <button className="rp-pill" onClick={() => setConfirm(true)}>
            清空
          </button>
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
              <RequestRow key={r.id} row={r} s={s} privacy={privacy} onClick={() => select(r)} />
            ))}
          </div>
          {!rows.length && <div className="py-12 text-center text-ink-muted">{busy ? "读取中…" : "没有匹配的请求"}</div>}
          {data.hasMore && (
            <button
              className="rp-pill my-2 w-full"
              disabled={busy}
              onClick={() => {
                pause(true);
                void load(true);
              }}
            >
              加载更早记录
            </button>
          )}
        </div>
      </div>
      <aside className="rp-drawer" aria-hidden={!selected} inert={!selected}>
        {selected && (
          <>
            <div className="rp-title">
              <h3>请求详情</h3>
              <button className="rp-pill" onClick={() => select(null)}>
                关闭
              </button>
            </div>
            <p className="mt-3 break-all">{selected.accountLabel ? maskIdentity(selected.accountLabel, privacy) : "未归属"}</p>
            {Object.entries(fields(selected, s)).map(([k, v]) => (
              <div className="rp-title my-3" key={k}>
                <span className="text-ink-muted">{k}</span>
                <span className="max-w-[65%] break-all">{v}</span>
              </div>
            ))}
            <button
              className="rp-pill"
              onClick={() =>
                void navigator.clipboard.writeText(JSON.stringify(fields(selected, s), null, 2)).then(
                  () => showMoteToast("已复制脱敏摘要"),
                  () => showMoteToast("复制失败"),
                )
              }
            >
              复制诊断摘要
            </button>
          </>
        )}
      </aside>
      <MoteDialogFrame
        open={confirm}
        onClose={() => setConfirm(false)}
        title="清空反代统计？"
        tier="confirm"
        size="sm"
        footer={
          <button
            className="rp-pill"
            onClick={() => {
              resume();
              void onClearLogs();
              setConfirm(false);
            }}
          >
            确认清空
          </button>
        }
      >
        删除全部请求明细与年度汇总，无法撤销。
      </MoteDialogFrame>
    </div>
  );
}
