import React, { useState } from "react";
import { AlertTriangle, Plus, RotateCcw, ShieldCheck } from "lucide-react";
import { MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AccountRiskEvent, AccountRiskEventKind, AccountRiskSummary } from "@motehalo/ai-sdk";
import {
  formatDurationZh,
  formatFullDateTime,
  formatRelativeAgo,
  getRiskKindVisual,
} from "./riskHelpers";
import { RiskTimelineNode } from "./RiskTimelineNode";

export interface DetailRiskTimelineTabProps {
  readonly loading: boolean;
  readonly isError?: boolean;
  readonly errorMessage?: string;
  readonly onRetry?: () => void;
  readonly summary?: AccountRiskSummary;
  readonly events: readonly AccountRiskEvent[];
  readonly nowMs: number;
  readonly mutating: boolean;
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onAddManualEvent: (input: {
    readonly kind: AccountRiskEventKind;
    readonly summary: string;
    readonly note?: string;
  }) => Promise<boolean>;
  readonly onUpdateNote: (eventId: string, note: string) => Promise<boolean>;
  readonly onDeleteManualEvent: (eventId: string) => Promise<boolean>;
}

const MANUAL_KIND_OPTIONS: ReadonlyArray<{ readonly value: AccountRiskEventKind; readonly labelKey: string }> = [
  { value: "risk_triggered", labelKey: "aiWorkbench:risk.kindRiskTriggered" },
  { value: "banned", labelKey: "aiWorkbench:risk.kindBanned" },
  { value: "reauth_required", labelKey: "aiWorkbench:risk.kindReauth" },
  { value: "recovered", labelKey: "aiWorkbench:risk.kindRecoveredShort" },
  { value: "manual_note", labelKey: "aiWorkbench:risk.kindAppealNote" },
];

export const DetailRiskTimelineTab: React.FC<DetailRiskTimelineTabProps> = ({
  loading,
  isError = false,
  errorMessage,
  onRetry,
  summary,
  events,
  nowMs,
  mutating,
  onCopyText,
  onAddManualEvent,
  onUpdateNote,
  onDeleteManualEvent,
}) => {
  useAppLocale();
  // @ephemeral-state: 弹窗内临时补录表单开关及输入草稿，不持久化
  const [composerOpen, setComposerOpen] = useState(false);
  const [draftKind, setDraftKind] = useState<AccountRiskEventKind>("manual_note");
  const [draftSummary, setDraftSummary] = useState("");
  const [draftNote, setDraftNote] = useState("");
  // @ephemeral-state: 单条诊断原文临时展开状态，随弹窗关闭重置
  const [rawOpenIds, setRawOpenIds] = useState<Readonly<Record<string, boolean>>>({});
  // @ephemeral-state: 单条风控事件备注行内编辑临时草稿
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingNote, setEditingNote] = useState("");

  const handleSubmitManual = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanSummary = draftSummary.trim();
    if (!cleanSummary) return;
    const ok = await onAddManualEvent({
      kind: draftKind,
      summary: cleanSummary,
      note: draftNote.trim() || undefined,
    });
    if (ok) {
      setDraftSummary("");
      setDraftNote("");
      setComposerOpen(false);
    }
  };

  const handleSaveNote = async (eventId: string) => {
    const ok = await onUpdateNote(eventId, editingNote);
    if (ok) {
      setEditingId(null);
      setEditingNote("");
    }
  };

  const statusVisual = summary?.currentlyAtRisk
    ? getRiskKindVisual(summary.currentKind || "risk_triggered")
    : null;
  const activeDur =
    summary?.currentlyAtRisk && summary.currentSinceAt
      ? formatDurationZh(Math.max(0, nowMs - summary.currentSinceAt))
      : "";
  const latestTs = Math.max(summary?.lastRiskAt ?? 0, summary?.lastRecoveredAt ?? 0);

  return (
    <div className="flex flex-col gap-3.5" data-testid="account-detail-panel-risk">
      <div className="grid grid-cols-4 gap-2.5">
        <SummaryKpiCard
          label={t("aiWorkbench:risk.kpiStatusLabel")}
          value={statusVisual ? statusVisual.label : t("aiWorkbench:risk.kpiStatusNormal")}
          sub={activeDur ? t("aiWorkbench:risk.kpiStatusActiveSub", { dur: activeDur }) : t("aiWorkbench:risk.kpiStatusClearSub")}
          tone={statusVisual ? statusVisual.tone : "success"}
        />
        <SummaryKpiCard
          label={t("aiWorkbench:risk.kpiTotalLabel")}
          value={t("aiWorkbench:risk.kpiTimesValue", { count: summary?.totalRiskCount ?? 0 })}
          sub={summary?.lastRiskAt ? t("aiWorkbench:risk.kpiRecentSub", { ago: formatRelativeAgo(summary.lastRiskAt, nowMs) }) : t("aiWorkbench:risk.kpiNeverSub")}
        />
        <SummaryKpiCard
          label={t("aiWorkbench:risk.kpiRecoveredLabel")}
          value={t("aiWorkbench:risk.kpiTimesValue", { count: summary?.recoveredCount ?? 0 })}
          sub={summary?.lastRecoveredAt ? t("aiWorkbench:risk.kpiRecentSub", { ago: formatRelativeAgo(summary.lastRecoveredAt, nowMs) }) : "--"}
        />
        <SummaryKpiCard
          label={t("aiWorkbench:risk.kpiLastChangeLabel")}
          value={latestTs > 0 ? formatRelativeAgo(latestTs, nowMs) : "--"}
          sub={latestTs > 0 ? formatFullDateTime(latestTs).slice(5, 16) : t("aiWorkbench:risk.kpiSilentSub")}
        />
      </div>

      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:risk.autoCaptureHint")}
        </span>
        <MoteHaloButton
          size="sm"
          variant={composerOpen ? "ghost" : "secondary"}
          icon={<Plus size={12} />}
          data-testid="risk-add-manual-toggle"
          onClick={() => setComposerOpen((v) => !v)}
        >
          {composerOpen ? t("aiWorkbench:risk.collapseComposer") : t("aiWorkbench:risk.addManualBtn")}
        </MoteHaloButton>
      </div>

      {composerOpen && (
        <form
          onSubmit={(e) => void handleSubmitManual(e)}
          data-testid="risk-manual-form"
          className="flex flex-col gap-2.5 rounded-[11px] p-3.5"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex flex-wrap items-center gap-1.5">
            {MANUAL_KIND_OPTIONS.map((opt) => {
              const selected = draftKind === opt.value;
              return (
                <button
                  key={opt.value}
                  type="button"
                  onClick={() => setDraftKind(opt.value)}
                  className="motehalo-focus-ring rounded-[7px] px-2.5 py-1 text-[11px] font-medium transition-colors cursor-pointer"
                  style={{
                    backgroundColor: selected ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                    color: selected ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    border: selected
                      ? "1px solid var(--motehalo-accent)"
                      : "1px solid var(--motehalo-border)",
                  }}
                >
                  {t(opt.labelKey)}
                </button>
              );
            })}
          </div>
          <input
            type="text"
            value={draftSummary}
            onChange={(e) => setDraftSummary(e.target.value)}
            placeholder={t("aiWorkbench:risk.summaryPlaceholder")}
            data-testid="risk-manual-summary-input"
            className="motehalo-focus-ring h-8 rounded-[8px] px-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              color: "var(--motehalo-text-primary)",
              border: "1px solid var(--motehalo-border)",
            }}
          />
          <input
            type="text"
            value={draftNote}
            onChange={(e) => setDraftNote(e.target.value)}
            placeholder={t("aiWorkbench:risk.notePlaceholder")}
            data-testid="risk-manual-note-input"
            className="motehalo-focus-ring h-8 rounded-[8px] px-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              color: "var(--motehalo-text-primary)",
              border: "1px solid var(--motehalo-border)",
            }}
          />
          <div className="flex items-center justify-end gap-2">
            <MoteHaloButton size="sm" variant="ghost" type="button" onClick={() => setComposerOpen(false)}>
              {t("aiWorkbench:risk.cancel")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              type="submit"
              disabled={mutating || !draftSummary.trim()}
              data-testid="risk-manual-submit"
            >
              {t("aiWorkbench:risk.saveNode")}
            </MoteHaloButton>
          </div>
        </form>
      )}

      {isError && events.length === 0 ? (
        <div
          data-testid="risk-timeline-error"
          className="flex flex-col items-center justify-center gap-2 rounded-[12px] py-12 text-center"
          style={{
            backgroundColor: "var(--motehalo-danger-soft)",
            border: "1px solid var(--motehalo-danger)",
          }}
        >
          <AlertTriangle size={24} style={{ color: "var(--motehalo-danger-text)" }} />
          <div className="text-xs font-semibold" style={{ color: "var(--motehalo-danger-text)" }}>
            {t("aiWorkbench:risk.loadErrorTitle")}
          </div>
          {errorMessage && (
            <div className="max-w-[360px] text-[11px] leading-5" style={{ color: "var(--motehalo-text-secondary)" }}>
              {errorMessage}
            </div>
          )}
          {onRetry && (
            <MoteHaloButton size="sm" variant="secondary" icon={<RotateCcw size={12} />} onClick={onRetry}>
              {t("aiWorkbench:detail.retryBtn")}
            </MoteHaloButton>
          )}
        </div>
      ) : loading && events.length === 0 ? (
        <div
          className="flex flex-col gap-2.5 rounded-[11px] p-4"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        >
          <div className="h-4 w-44 animate-pulse rounded" style={{ backgroundColor: "var(--motehalo-border)" }} />
          <div className="h-12 w-full animate-pulse rounded" style={{ backgroundColor: "var(--motehalo-border)" }} />
        </div>
      ) : events.length === 0 ? (
        <div
          data-testid="risk-timeline-empty"
          className="flex flex-col items-center justify-center gap-2 rounded-[12px] py-12 text-center"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px dashed var(--motehalo-border)",
          }}
        >
          <ShieldCheck size={24} style={{ color: "var(--motehalo-success)" }} />
          <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("aiWorkbench:risk.emptyTitle")}
          </div>
          <div className="max-w-[360px] text-[11px] leading-5" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("aiWorkbench:risk.emptyDesc")}
          </div>
        </div>
      ) : (
        <div className="relative flex flex-col gap-3 pl-5" data-testid="risk-timeline-list">
          {isError && (
            <div
              data-testid="risk-timeline-error-banner"
              className="flex items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-[11px]"
              style={{
                backgroundColor: "var(--motehalo-warning-soft)",
                border: "1px solid var(--motehalo-warning)",
                color: "var(--motehalo-warning-text)",
              }}
            >
              <span className="truncate">{errorMessage || t("aiWorkbench:risk.loadErrorTitle")}</span>
              {onRetry && (
                <MoteHaloButton size="sm" variant="secondary" icon={<RotateCcw size={11} />} onClick={onRetry}>
                  {t("aiWorkbench:detail.retryBtn")}
                </MoteHaloButton>
              )}
            </div>
          )}
          <span
            aria-hidden
            className="absolute top-2 bottom-2 left-[7px] w-[2px] rounded-full"
            style={{ backgroundColor: "var(--motehalo-border)" }}
          />
          {events.map((ev) => (
            <RiskTimelineNode
              key={ev.id}
              ev={ev}
              nowMs={nowMs}
              mutating={mutating}
              rawExpanded={Boolean(rawOpenIds[ev.id])}
              editing={editingId === ev.id}
              editingNote={editingNote}
              onToggleRaw={() => setRawOpenIds((prev) => ({ ...prev, [ev.id]: !prev[ev.id] }))}
              onStartEditNote={() => {
                setEditingId(ev.id);
                setEditingNote(ev.note ?? "");
              }}
              onChangeEditingNote={setEditingNote}
              onCancelEditNote={() => setEditingId(null)}
              onSaveNote={() => void handleSaveNote(ev.id)}
              onDeleteManual={() => void onDeleteManualEvent(ev.id)}
              onCopyText={onCopyText}
            />
          ))}
        </div>
      )}
    </div>
  );
};

const SummaryKpiCard: React.FC<{
  readonly label: string;
  readonly value: string;
  readonly sub: string;
  readonly tone?: "danger" | "warning" | "success" | "neutral";
}> = ({ label, value, sub, tone = "neutral" }) => {
  const color =
    tone === "danger"
      ? "var(--motehalo-danger)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : tone === "success"
          ? "var(--motehalo-success)"
          : "var(--motehalo-text-primary)";
  return (
    <div
      className="flex flex-col gap-1 rounded-[11px] px-3 py-2.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {label}
      </span>
      <span className="truncate text-[13px] font-semibold tabular-nums" style={{ color }}>
        {value}
      </span>
      <span className="truncate font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-secondary)" }}>
        {sub}
      </span>
    </div>
  );
};
