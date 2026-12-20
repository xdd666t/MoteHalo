import "./locales/zh-CN";
import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { formatShortDateTime, maskIdentity, planBadgeTone, quotaTone, type PlatformDetailRenderContext } from "@motehalo/ai-sdk";
import type { WindsurfPayload, WindsurfQuota } from "./types";

export const WindsurfDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<WindsurfPayload, WindsurfQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase();

  return (
    <div className="flex flex-col gap-3">
      <div
        className="grid grid-cols-2 gap-2 rounded-[10px] p-3 text-xs"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
      >
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("windsurf:detail.identity")}
          </div>
          <div className="mt-0.5 truncate font-semibold">
            {maskIdentity(account.identity || p.email || p.name, privacyMode)}
          </div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("windsurf:detail.plan")}
          </div>
          <div className="mt-0.5">
            <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
          </div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("windsurf:detail.authSystem")}
          </div>
          <div className="mt-0.5 font-mono text-[11px]">
            {p.tokenType === "devin-session" ? "Devin Auth (2026-04+)" : "Firebase (sk-ws-)"}
          </div>
        </div>
        <div>
          <div className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("windsurf:detail.resetAt")}
          </div>
          <div className="mt-0.5 font-mono text-[11px]">
            {q?.resetAtMs ? formatShortDateTime(q.resetAtMs) : "--"}
          </div>
        </div>
      </div>

      {q?.promptCredits?.present && (
        <div
          className="flex flex-col gap-1.5 rounded-[10px] p-3"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        >
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium">Prompt Credits</span>
            <span className="font-mono font-semibold tabular-nums">
              {Math.round(q.promptCredits.remaining)} / {Math.round(q.promptCredits.total)} ({q.promptCredits.percentage}%)
            </span>
          </div>
          <MoteHaloProgressBar percent={q.promptCredits.percentage} tone={quotaTone(q.promptCredits.percentage)} height={5} />
        </div>
      )}

      {q?.addOnCredits?.present && (
        <div
          className="flex flex-col gap-1.5 rounded-[10px] p-3"
          style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
        >
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium">Add-on / Flex Credits</span>
            <span className="font-mono font-semibold tabular-nums">
              {Math.round(q.addOnCredits.remaining)} / {Math.round(q.addOnCredits.total)} ({q.addOnCredits.percentage}%)
            </span>
          </div>
          <MoteHaloProgressBar percent={q.addOnCredits.percentage} tone="accent" height={5} />
        </div>
      )}
    </div>
  );
};
