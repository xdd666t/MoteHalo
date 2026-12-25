import "../../locales/zh-CN";
import React, { useEffect, useRef, useState } from "react";
import { Download, Pause, Play, RefreshCw, RotateCcw, Trash2 } from "lucide-react";
import { maskIdentity } from "@motehalo/ai-sdk";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloDrawer, MoteHaloSelect, showMoteHaloToast } from "@motehalo/core-design-system";
import { useTraceString } from "@motehalo/app-desktop-ipc";
import { formatLocaleDateTime, t, useAppLocale } from "@motehalo/core-i18n";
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
    [t("codex:revproxy.tabs.logs.fTime")]: formatLocaleDateTime(r.timestampMs),
    [t("codex:revproxy.tabs.logs.fStatus")]: outcomes[r.outcome] ?? r.outcome,
    HTTP: r.statusCode || "—",
    [t("codex:revproxy.tabs.logs.fClient")]: client(s, r),
    [t("codex:revproxy.tabs.logs.fReqModel")]: r.requestModel || r.model,
    [t("codex:revproxy.tabs.logs.fRespModel")]: r.responseModel || r.model || "—",
    [t("codex:revproxy.tabs.logs.fReasoning")]: r.reasoning || "—",
    [t("codex:revproxy.tabs.logs.fTier")]: r.tier || "—",
    [t("codex:revproxy.tabs.logs.fProto")]: transportLabel(r),
    [t("codex:revproxy.tabs.logs.fTtft")]: timing(r.ttftMs),
    [t("codex:revproxy.tabs.logs.fLatency")]: timing(r.latencyMs),
    [t("codex:revproxy.tabs.logs.fSpeed")]: speed ? `${speed.toFixed(1)} tok/s` : "—",
    [t("codex:revproxy.tabs.logs.fInputTokens")]: r.inputTokens,
    [t("codex:revproxy.tabs.logs.fCachedTokens")]: r.cachedTokens,
    [t("codex:revproxy.tabs.logs.fCacheHit")]: r.inputTokens ? `${((100 * r.cachedTokens) / r.inputTokens).toFixed(1)}%` : "—",
    [t("codex:revproxy.tabs.logs.fOutputTokens")]: r.outputTokens,
    [t("codex:revproxy.tabs.logs.fReasoningTokens")]: r.reasoningTokens ?? "—",
    [t("codex:revproxy.tabs.logs.fCost")]: formatUsd(r.estimatedCostUsd),
    [t("codex:revproxy.tabs.logs.fSaved")]: formatUsd(r.savedUsd ?? 0),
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
    showMoteHaloToast(t("codex:revproxy.tabs.logs.exportEmpty"));
    return;
  }
  const url = URL.createObjectURL(new Blob(parts, { type: "text/csv;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = "motehalo-revproxy-requests.csv";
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
      if (id === seq.current) setFailure(t("codex:revproxy.tabs.logs.readFailed"));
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
  useAppLocale();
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
          aria-label={t("codex:revproxy.tabs.logs.searchAria")}
          placeholder={t("codex:revproxy.tabs.logs.searchPlaceholder")}
          value={q.search ?? ""}
          onChange={(e) => patch({ search: e.target.value })}
        />
        <MoteHaloSelect
          compact
          aria-label={t("codex:revproxy.tabs.logs.outcomeAria")}
          value={q.outcome ?? ""}
          onValueChange={(val) => patch({ outcome: val })}
          style={{ backgroundColor: "var(--motehalo-surface)" }}
          className="h-[30px] w-auto min-w-[104px] rounded-[8px] pl-2.5 pr-2 text-xs"
        >
          <option value="">{t("codex:revproxy.tabs.logs.allStatus")}</option>
          <option value="failed">{t("codex:revproxy.tabs.logs.allFailed")}</option>
          {Object.entries(outcomes)
            .filter(([k]) => k !== "active")
            .map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
        </MoteHaloSelect>
        <MoteHaloSelect
          compact
          aria-label={t("codex:revproxy.tabs.logs.clientAria")}
          value={q.clientId ?? ""}
          onValueChange={(val) => patch({ clientId: val })}
          style={{ backgroundColor: "var(--motehalo-surface)" }}
          className="h-[30px] w-auto min-w-[104px] max-w-36 rounded-[8px] pl-2.5 pr-2 text-xs"
        >
          <option value="">{t("codex:revproxy.tabs.logs.allClients")}</option>
          {s.config.clients.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </MoteHaloSelect>
        <MoteHaloSelect
          compact
          aria-label={t("codex:revproxy.tabs.logs.accountAria")}
          value={q.accountId ?? ""}
          onValueChange={(val) => patch({ accountId: val })}
          style={{ backgroundColor: "var(--motehalo-surface)" }}
          className="h-[30px] w-auto min-w-[108px] max-w-40 rounded-[8px] pl-2.5 pr-2 text-xs"
        >
          <option value="">{t("codex:revproxy.tabs.logs.allAccounts")}</option>
          {s.poolAccounts.map((a) => (
            <option key={a.accountId} value={a.accountId}>
              {maskIdentity(a.email, privacy)}
            </option>
          ))}
        </MoteHaloSelect>
        <MoteHaloSelect
          compact
          aria-label={t("codex:revproxy.tabs.logs.modelAria")}
          value={q.model ?? ""}
          onValueChange={(val) => patch({ model: val })}
          style={{ backgroundColor: "var(--motehalo-surface)" }}
          className="h-[30px] w-auto min-w-[108px] max-w-40 rounded-[8px] pl-2.5 pr-2 text-xs"
        >
          <option value="">{t("codex:revproxy.tabs.logs.allModels")}</option>
          {s.modelStats.map((a) => (
            <option key={a.model} value={a.model}>{a.model}</option>
          ))}
        </MoteHaloSelect>
        <button type="button" className="rp-pill" aria-pressed={Boolean(q.minLatency)} onClick={() => patch({ minLatency: q.minLatency ? 0 : 5000 })}>
          {t("codex:revproxy.tabs.logs.slowPill")}
        </button>
        <button type="button" className="rp-pill" aria-pressed={Boolean(q.missOnly)} onClick={() => patch({ missOnly: !q.missOnly })}>
          {t("codex:revproxy.tabs.logs.missPill")}
        </button>
        <MoteHaloButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={() => patch({}, true)}>
          {t("codex:revproxy.tabs.logs.reset")}
        </MoteHaloButton>
      </div>

      <div className="rp-title">
        <div className="flex items-center gap-2">
          <span className="font-medium">{failure || t("codex:revproxy.tabs.logs.totalRecords", { count: data.total })}</span>
          <small>
            {q.from ? `${formatLocaleDateTime(q.from)} – ${formatLocaleDateTime(q.to ?? Date.now())}` : t("codex:revproxy.tabs.logs.recent30d")}
          </small>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={paused || selected ? <Play size={11} /> : <Pause size={11} />}
            onClick={() => (paused || selected ? resume() : pause(true))}
          >
            {paused || selected ? (delta ? t("codex:revproxy.tabs.logs.resumeDelta", { delta }) : t("codex:revproxy.tabs.logs.resumeFollow")) : t("codex:revproxy.tabs.logs.pauseFollow")}
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="secondary" icon={<RefreshCw size={11} />} onClick={() => { resume(); void load(); }}>
            {t("codex:revproxy.tabs.logs.refresh")}
          </MoteHaloButton>
          <button
            type="button"
            className="rp-pill"
            aria-pressed={columns === "compact"}
            onClick={() => setColumns(columns === "compact" ? "default" : "compact")}
          >
            {t("codex:revproxy.tabs.logs.compactCols")}
          </button>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={<Download size={11} />}
            disabled={exporting}
            onClick={() => {
              setExporting(true);
              void exportCSV(q, s, onQueryLogs)
                .catch(() => showMoteHaloToast(t("codex:revproxy.tabs.logs.exportFailed")))
                .finally(() => setExporting(false));
            }}
          >
            {exporting ? t("codex:revproxy.tabs.logs.exporting") : t("codex:revproxy.tabs.logs.exportCsv")}
          </MoteHaloButton>
          <MoteHaloButton size="sm" variant="danger" icon={<Trash2 size={11} />} onClick={() => setConfirm(true)}>
            {t("codex:revproxy.tabs.logs.clear")}
          </MoteHaloButton>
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
          {!rows.length && <div className="py-12 text-center text-xs text-ink-muted">{busy ? t("codex:revproxy.tabs.logs.loadingLogs") : t("codex:revproxy.tabs.logs.emptyLogs")}</div>}
          {data.hasMore && (
            <MoteHaloButton
              size="sm"
              variant="secondary"
              className="my-2 w-full"
              disabled={busy}
              onClick={() => {
                pause(true);
                void load(true);
              }}
            >
              {t("codex:revproxy.tabs.logs.loadOlder")}
            </MoteHaloButton>
          )}
        </div>
      </div>

      <MoteHaloDrawer
        open={Boolean(selected)}
        onClose={() => select(null)}
        title={t("codex:revproxy.tabs.logs.drawerTitle")}
        badge={
          selected ? (
            <MoteHaloBadge tone={selected.outcome === "ok" ? "success" : selected.outcome === "active" ? "accent" : "danger"}>
              {outcomes[selected.outcome] ?? selected.outcome}
            </MoteHaloBadge>
          ) : undefined
        }
        tier="modal"
        width="430px"
        bodyClassName="flex flex-col gap-3 p-4"
      >
        {selected && (
          <>
            <div className="rounded-[9px] px-3 py-2 text-xs" style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}>
              <div className="font-mono text-[11px] text-ink-muted">{selected.method} {selected.path}</div>
              <div className="mt-0.5 break-all font-semibold">
                {selected.accountLabel ? maskIdentity(selected.accountLabel, privacy) : t("codex:revproxy.tabs.logs.unassignedAccount")}
              </div>
            </div>

            {selected.errorMessage && (
              <div
                className="rounded-[9px] px-3 py-2 font-mono text-[11px] break-words"
                style={{ backgroundColor: "var(--motehalo-danger-soft)", color: "var(--motehalo-danger-text)", border: "1px solid color-mix(in srgb, var(--motehalo-danger) 30%, transparent)" }}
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

            <div className="flex flex-col divide-y divide-[var(--motehalo-border)] text-xs">
              {Object.entries(buildFields(selected, s)).map(([k, v]) => (
                <div className="flex items-center justify-between gap-2 py-2" key={k}>
                  <span style={{ color: "var(--motehalo-text-tertiary)" }}>{k}</span>
                  <span className="max-w-[66%] break-all text-right font-mono">{v}</span>
                </div>
              ))}
            </div>

            <MoteHaloButton
              size="sm"
              variant="secondary"
              onClick={() =>
                void navigator.clipboard.writeText(JSON.stringify(buildFields(selected, s), null, 2)).then(
                  () => showMoteHaloToast(t("codex:revproxy.tabs.logs.copiedDiag")),
                  () => showMoteHaloToast(t("codex:revproxy.tabs.logs.copyFailed")),
                )
              }
            >
              {t("codex:revproxy.tabs.logs.copyDiag")}
            </MoteHaloButton>
          </>
        )}
      </MoteHaloDrawer>

      <MoteHaloDialogFrame
        open={confirm}
        onClose={() => setConfirm(false)}
        title={t("codex:revproxy.tabs.logs.clearTitle")}
        tier="confirm"
        size="sm"
        footer={
          <MoteHaloButton
            size="sm"
            variant="danger"
            onClick={() => {
              resume();
              void onClearLogs();
              setConfirm(false);
            }}
          >
            {t("codex:revproxy.tabs.logs.clearConfirm")}
          </MoteHaloButton>
        }
      >
        {t("codex:revproxy.tabs.logs.clearDesc")}
      </MoteHaloDialogFrame>
    </div>
  );
};
