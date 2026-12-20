import React from "react";
import { ChevronDown, ChevronUp, Copy, Edit3, Trash2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { AccountRiskEvent } from "@motehalo/ai-sdk";
import {
  formatDurationZh,
  formatFullDateTime,
  getRiskKindVisual,
  getRiskSourceLabel,
} from "./riskHelpers";

export interface RiskTimelineNodeProps {
  readonly ev: AccountRiskEvent;
  readonly nowMs: number;
  readonly mutating: boolean;
  readonly rawExpanded: boolean;
  readonly editing: boolean;
  readonly editingNote: string;
  readonly onToggleRaw: () => void;
  readonly onStartEditNote: () => void;
  readonly onChangeEditingNote: (next: string) => void;
  readonly onCancelEditNote: () => void;
  readonly onSaveNote: () => void;
  readonly onDeleteManual: () => void;
  readonly onCopyText: (text: string, label?: string) => void;
}

export const RiskTimelineNode: React.FC<RiskTimelineNodeProps> = ({
  ev,
  nowMs,
  mutating,
  rawExpanded,
  editing,
  editingNote,
  onToggleRaw,
  onStartEditNote,
  onChangeEditingNote,
  onCancelEditNote,
  onSaveNote,
  onDeleteManual,
  onCopyText,
}) => {
  useAppLocale();
  const visual = getRiskKindVisual(ev.kind);
  const isOngoing =
    ev.source !== "manual" &&
    (ev.kind === "risk_triggered" || ev.kind === "banned" || ev.kind === "reauth_required") &&
    !ev.resolvedAt;
  const durLabel = isOngoing
    ? t("aiWorkbench:risk.nodeOngoing", { dur: formatDurationZh(Math.max(0, nowMs - ev.occurredAt)) })
    : ev.durationMs && ev.durationMs > 0
      ? ev.kind === "recovered"
        ? t("aiWorkbench:risk.nodeRecoveredDur", { dur: formatDurationZh(ev.durationMs) })
        : t("aiWorkbench:risk.nodeDur", { dur: formatDurationZh(ev.durationMs) })
      : "";

  return (
    <div className="relative" data-testid={`risk-event-${ev.id}`}>
      <span
        aria-hidden
        className="absolute top-3.5 -left-[18px] h-2.5 w-2.5 rounded-full"
        style={{
          backgroundColor: visual.dotColor,
          boxShadow: "0 0 0 3px var(--motehalo-surface)",
        }}
      />
      <div
        className="flex flex-col gap-2 rounded-[11px] p-3"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: isOngoing
            ? "1px solid color-mix(in srgb, var(--motehalo-danger) 35%, var(--motehalo-border))"
            : "1px solid var(--motehalo-border)",
        }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <MoteHaloBadge tone={visual.tone}>{visual.label}</MoteHaloBadge>
            {ev.reasonCode && (
              <span
                className="rounded px-1.5 py-0.5 font-mono text-[10px]"
                style={{
                  backgroundColor: "var(--motehalo-surface)",
                  color: "var(--motehalo-text-secondary)",
                  border: "1px solid var(--motehalo-border)",
                }}
              >
                {ev.reasonCode}
              </span>
            )}
            <span className="text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {getRiskSourceLabel(ev.source)}
            </span>
          </div>
          <div
            className="flex items-center gap-2 font-mono text-[10.5px] tabular-nums"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          >
            {durLabel && (
              <span style={{ color: isOngoing ? "var(--motehalo-danger)" : "var(--motehalo-text-secondary)" }}>
                {durLabel}
              </span>
            )}
            <span>{formatFullDateTime(ev.occurredAt)}</span>
          </div>
        </div>

        <div className="select-text break-words text-xs leading-5" style={{ color: "var(--motehalo-text-primary)" }}>
          {ev.summary}
        </div>

        {ev.note && !editing && (
          <div
            className="rounded-[8px] px-2.5 py-1.5 text-[11px] leading-4"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              color: "var(--motehalo-text-secondary)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {t("aiWorkbench:risk.nodeNotePrefix", { note: ev.note })}
          </div>
        )}

        {editing && (
          <div className="flex items-center gap-1.5">
            <input
              type="text"
              value={editingNote}
              onChange={(e) => onChangeEditingNote(e.target.value)}
              placeholder={t("aiWorkbench:risk.nodeNotePlaceholder")}
              className="motehalo-focus-ring h-7 flex-1 rounded-[7px] px-2 text-[11px]"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-primary)",
                border: "1px solid var(--motehalo-border)",
              }}
            />
            <MoteHaloButton size="sm" variant="primary" disabled={mutating} onClick={onSaveNote}>
              {t("aiWorkbench:risk.save")}
            </MoteHaloButton>
            <MoteHaloButton size="sm" variant="ghost" onClick={onCancelEditNote}>
              {t("aiWorkbench:risk.cancel")}
            </MoteHaloButton>
          </div>
        )}

        {rawExpanded && ev.rawDetail && (
          <div
            className="select-text whitespace-pre-wrap break-words rounded-[8px] p-2.5 font-mono text-[10.5px] leading-4"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              color: "var(--motehalo-text-secondary)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {ev.rawDetail}
          </div>
        )}

        <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-[11px]">
          <div className="flex items-center gap-2.5">
            {ev.rawDetail && (
              <>
                <button
                  type="button"
                  onClick={onToggleRaw}
                  className="inline-flex items-center gap-1 cursor-pointer hover:underline"
                  style={{ color: "var(--motehalo-text-secondary)" }}
                >
                  {rawExpanded ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
                  <span>{rawExpanded ? t("aiWorkbench:risk.collapseRaw") : t("aiWorkbench:risk.expandRaw")}</span>
                </button>
                <button
                  type="button"
                  onClick={() => onCopyText(ev.rawDetail!, t("aiWorkbench:risk.rawDiagLabel"))}
                  className="inline-flex items-center gap-1 cursor-pointer hover:underline"
                  style={{ color: "var(--motehalo-text-tertiary)" }}
                >
                  <Copy size={11} />
                  <span>{t("aiWorkbench:risk.copyRaw")}</span>
                </button>
              </>
            )}
          </div>
          <div className="flex items-center gap-2.5">
            <button
              type="button"
              onClick={onStartEditNote}
              className="inline-flex items-center gap-1 cursor-pointer hover:underline"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              <Edit3 size={11} />
              <span>{ev.note ? t("aiWorkbench:risk.editNote") : t("aiWorkbench:risk.addNote")}</span>
            </button>
            {ev.source === "manual" && (
              <button
                type="button"
                disabled={mutating}
                onClick={onDeleteManual}
                className="inline-flex items-center gap-1 cursor-pointer hover:underline"
                style={{ color: "var(--motehalo-danger)" }}
              >
                <Trash2 size={11} />
                <span>{t("aiWorkbench:risk.delete")}</span>
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
