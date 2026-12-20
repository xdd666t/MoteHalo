import React from "react";
import { AlertTriangle, ArrowRight, Copy } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatShortDateTime,
  getAIPlatformPlugin,
  maskIdentity,
  type PublicAccountEnvelope,
} from "@motehalo/ai-sdk";
import { extractCurrentDiagnostic } from "./riskHelpers";

export interface DetailQuotaTabProps {
  readonly account: PublicAccountEnvelope;
  readonly privacyMode: boolean;
  readonly nowMs: number;
  readonly onCopyText: (text: string, label?: string) => void;
  readonly onOpenExternal: (url: string) => void;
  readonly onJumpToRiskTimeline: () => void;
}

function renderFallbackQuotaBody(account: PublicAccountEnvelope, privacyMode: boolean): React.ReactNode {
  const proj = account.projection;
  return (
    <div className="flex flex-col gap-3">
      <div
        className="flex flex-col gap-2 rounded-[12px] p-3.5"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center justify-between gap-2">
          <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {maskIdentity(proj.title || account.identity || account.id, privacyMode)}
          </span>
          {proj.planLabel && <MoteHaloBadge tone="accent">{proj.planLabel}</MoteHaloBadge>}
        </div>
        {(proj.quotaChips?.length ?? 0) > 0 && (
          <div className="grid grid-cols-2 gap-2 pt-1">
            {(proj.quotaChips ?? []).map((m, idx) => (
              <div
                key={m.key ?? `${m.label}-${idx}`}
                className="flex flex-col gap-1 rounded-[10px] px-2.5 py-2"
                style={{ backgroundColor: "var(--motehalo-surface)", border: "1px solid var(--motehalo-border)" }}
              >
                <div className="flex items-center justify-between text-[11px]">
                  <span style={{ color: "var(--motehalo-text-secondary)" }}>{m.label}</span>
                  <span className="font-mono font-semibold tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                    {m.valueText || `${Math.round(m.percentage)}%`}
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
                  <div
                    className="h-full rounded-full"
                    style={{
                      width: `${Math.max(0, Math.min(100, m.percentage))}%`,
                      backgroundColor:
                        m.tone === "danger"
                          ? "var(--motehalo-danger)"
                          : m.tone === "warning"
                            ? "var(--motehalo-warning)"
                            : "var(--motehalo-success)",
                    }}
                  />
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
      <div className="font-mono text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        {t("aiWorkbench:detail.updatedAtPrefix", { time: formatShortDateTime(account.lastRefreshedAt || account.lastUsedAt || account.createdAt) })}
      </div>
    </div>
  );
}

export const DetailQuotaTab: React.FC<DetailQuotaTabProps> = ({
  account,
  privacyMode,
  nowMs,
  onCopyText,
  onOpenExternal,
  onJumpToRiskTimeline,
}) => {
  useAppLocale();
  const plugin = getAIPlatformPlugin(account.platform);
  const diagnostic = extractCurrentDiagnostic(account);
  const showDiagBanner = Boolean(diagnostic && (account.projection.health === "abnormal" || account.requiresReauth || account.quotaError));

  return (
    <div className="flex flex-col gap-3.5" data-testid="account-detail-panel-quota">
      {showDiagBanner && (
        <div
          data-testid="account-detail-current-diagnostic"
          className="flex flex-col gap-2 rounded-[11px] p-3.5"
          style={{
            backgroundColor: "var(--motehalo-danger-soft)",
            border: "1px solid color-mix(in srgb, var(--motehalo-danger) 28%, transparent)",
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <div
              className="flex items-center gap-1.5 text-xs font-semibold"
              style={{ color: "var(--motehalo-danger)" }}
            >
              <AlertTriangle size={14} className="shrink-0" />
              <span>{t("aiWorkbench:detail.currentDiagTitle")}</span>
            </div>
            <div className="flex shrink-0 items-center gap-1.5">
              <MoteHaloButton
                size="sm"
                variant="ghost"
                icon={<Copy size={12} />}
                onClick={() => onCopyText(diagnostic, t("aiWorkbench:detail.copyDiagLabel"))}
              >
                {t("aiWorkbench:detail.copyDiagBtn")}
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<ArrowRight size={12} />}
                onClick={onJumpToRiskTimeline}
              >
                {t("aiWorkbench:detail.riskTimelineBtn")}
              </MoteHaloButton>
            </div>
          </div>
          <div
            className="select-text whitespace-pre-wrap break-words rounded-[8px] px-2.5 py-2 font-mono text-[11.5px] leading-5"
            style={{
              backgroundColor: "var(--motehalo-surface)",
              color: "var(--motehalo-text-primary)",
              border: "1px solid var(--motehalo-border)",
            }}
          >
            {diagnostic}
          </div>
        </div>
      )}

      {plugin?.renderDetailBody
        ? plugin.renderDetailBody({
            account,
            privacyMode,
            nowMs,
            onCopyText,
            onOpenExternal,
          })
        : plugin?.renderDetailSections
          ? plugin.renderDetailSections(account)
          : renderFallbackQuotaBody(account, privacyMode)}
    </div>
  );
};
