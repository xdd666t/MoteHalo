import "../../locales/zh-CN";
import React, { useEffect } from "react";
import { useRpcQuery, useTraceString } from "@motehalo/app-desktop-ipc";
import { maskIdentity } from "@motehalo/ai-sdk";
import { MoteHaloProgressBar, MoteHaloSelect } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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

const OUTCOME_LABEL_KEYS: Record<string, string> = {
  ok: "codex:revproxy.tabs.analysis.outOk",
  success: "codex:revproxy.tabs.analysis.outSuccess",
  active: "codex:revproxy.tabs.analysis.outActive",
  error: "codex:revproxy.tabs.analysis.outError",
  failed: "codex:revproxy.tabs.analysis.outFailed",
  rate_limit: "codex:revproxy.tabs.analysis.outRateLimit",
  rate_limited: "codex:revproxy.tabs.analysis.outRateLimit",
  auth_error: "codex:revproxy.tabs.analysis.outAuthError",
  canceled: "codex:revproxy.tabs.analysis.outCanceled",
  cancelled: "codex:revproxy.tabs.analysis.outCanceled",
  incomplete: "codex:revproxy.tabs.analysis.outIncomplete",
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
  useAppLocale();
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
        [t("codex:revproxy.tabs.analysis.rankModel"), "model", report.models],
        [t("codex:revproxy.tabs.analysis.rankAccount"), "accountId", report.accounts],
        [t("codex:revproxy.tabs.analysis.rankClient"), "clientId", report.clients],
        [t("codex:revproxy.tabs.analysis.rankOutcome"), "outcome", report.outcomes],
      ] as const)
    : [];

  const formatRankLabel = (field: string, id: string) => {
    if (!id) return t("codex:revproxy.tabs.analysis.unassigned");
    if (field === "accountId") {
      return maskIdentity(s.poolAccounts.find((a) => a.accountId === id)?.email ?? t("codex:revproxy.tabs.analysis.removedAccount"), privacyMode);
    }
    if (field === "clientId") {
      return s.config.clients.find((c) => c.id === id)?.name ?? t("codex:revproxy.tabs.analysis.removedClient");
    }
    if (field === "outcome") {
      const normalized = id.trim().toLowerCase();
      return OUTCOME_LABEL_KEYS[normalized] ? t(OUTCOME_LABEL_KEYS[normalized]) : id;
    }
    return id;
  };

  return (
    <div className="rp-content" data-testid="codex-revproxy-tab-analysis">
      <div className="rp-title">
        <div className="flex items-baseline gap-2">
          <h3 className="text-[14px]">{t("codex:revproxy.tabs.analysis.title")}</h3>
          <small>
            {t("codex:revproxy.tabs.analysis.summary", { tokens: tokens(total?.tokens ?? 0), cost: usd(total?.cost ?? 0), saved: usd(total?.saved ?? 0) })}
          </small>
        </div>
        <MoteHaloSelect
          compact
          aria-label={t("codex:revproxy.tabs.analysis.rangeAria")}
          value={Object.hasOwn(RANGES, range) ? range : "7d"}
          onValueChange={setRange}
          style={{ backgroundColor: "var(--motehalo-surface)" }}
          className="h-[30px] w-auto min-w-[96px] rounded-[8px] pl-2.5 pr-2 text-xs"
        >
          {Object.keys(RANGES).map((k) => (
            <option key={k} value={k}>
              {t("codex:revproxy.tabs.analysis.rangeOption", { k })}
            </option>
          ))}
        </MoteHaloSelect>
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
                  <div className="py-6 text-center text-xs text-ink-muted">{t("codex:revproxy.tabs.analysis.emptyRank")}</div>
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
                        {t("codex:revproxy.tabs.analysis.rankItemStats", { tokens: tokens(stat.tokens), cost: usd(stat.cost), errors: stat.errors })}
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
        <h3>{t("codex:revproxy.tabs.analysis.heatmapTitle")}</h3>
        <ActivityHeatmap yearReport={yearReport} onSelectDay={(r) => open(r)} />
      </section>
    </div>
  );
};
