import "./locales/zh-CN";
import React from "react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatShortDateTime,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import { formatCodeBuddyPartitionLabel, type CodeBuddyPayload, type CodeBuddyQuota } from "./types";

export const CodeBuddyDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<CodeBuddyPayload, CodeBuddyQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? { partition: account.partitionKey || "codebuddy_cn" };
  const q = account.quota;
  const part = p.partition || account.partitionKey || "codebuddy_cn";
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();

  return (
    <div className="flex flex-col gap-3 text-xs">
      <div className="grid grid-cols-2 gap-2">
        <div className="rounded-[9px] p-2.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codebuddy:detail.accountEmail")}
          </div>
          <div className="mt-0.5 truncate font-semibold">
            {maskIdentity(p.email || p.nickname || account.identity, privacyMode)}
          </div>
        </div>
        <div className="rounded-[9px] p-2.5" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("codebuddy:detail.partitionPlan")}
          </div>
          <div className="mt-0.5 flex items-center gap-1.5">
            <MoteHaloBadge tone="neutral">{formatCodeBuddyPartitionLabel(part)}</MoteHaloBadge>
            <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
          </div>
        </div>
      </div>

      {q?.hasUsage || q?.isUnlimited ? (
        <div className="flex flex-col gap-1.5 rounded-[10px] p-3" style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}>
          <div className="flex items-center justify-between text-[11px]">
            <span className="font-semibold">
              {q.isEnterprise ? t("codebuddy:detail.enterpriseCycle") : t("codebuddy:detail.packageTotal")}
            </span>
            <span className="font-mono tabular-nums">
              {q.isUnlimited
                ? t("codebuddy:detail.unlimited")
                : t("codebuddy:detail.remainingSummary", {
                    remaining: Math.round(q.remainingCredits),
                    total: Math.round(q.totalCredits),
                    pct: q.remainingPercent,
                  })}
            </span>
          </div>
          <MoteHaloProgressBar
            percent={q.isUnlimited ? 100 : q.remainingPercent}
            tone={q.isUnlimited ? "success" : quotaTone(q.remainingPercent)}
            height={6}
          />
          {q.groups && q.groups.length > 0 ? (
            <div className="mt-1 flex flex-col gap-1.5 border-t pt-2" style={{ borderColor: "var(--motehalo-border)" }}>
              <div className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("codebuddy:detail.groupBreakdown")}
              </div>
              {q.groups.map((grp, idx) => (
                <div key={`${grp.key}-${idx}`} className="flex flex-col gap-1">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
                      {grp.label || grp.key}
                    </span>
                    <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {Math.round(grp.remaining)} / {Math.round(grp.total)} ({grp.percentage}%)
                    </span>
                  </div>
                  <MoteHaloProgressBar percent={grp.percentage} tone={quotaTone(grp.percentage)} height={4} />
                </div>
              ))}
            </div>
          ) : null}
          {q.packages && q.packages.length > 0 ? (
            <div className="mt-1 flex flex-col gap-1 border-t pt-2" style={{ borderColor: "var(--motehalo-border)" }}>
              {q.packages.map((pkg, idx) => (
                <div key={`${pkg.code}-${idx}`} className="flex items-center justify-between text-[11px]">
                  <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {pkg.name || pkg.code}
                  </span>
                  <span className="font-mono tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {Math.round(pkg.remaining)} / {Math.round(pkg.total)}
                  </span>
                </div>
              ))}
            </div>
          ) : null}
        </div>
      ) : null}

      {q && q.dosageNormal === false && (q.dosageMessage || p.dosageNotifyZh) ? (
        <div
          className="rounded-[9px] px-3 py-2 text-[11px]"
          style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning)" }}
        >
          {t("codebuddy:detail.dosageAlert", { message: q.dosageMessage || p.dosageNotifyZh || "" })}
        </div>
      ) : null}

      <div className="grid grid-cols-2 gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
        <div>{t("codebuddy:detail.uid", { value: p.uid || "--" })}</div>
        <div>{t("codebuddy:detail.enterprise", { value: p.enterpriseName || p.enterpriseId || t("codebuddy:detail.personal") })}</div>
        <div>{t("codebuddy:detail.resetAt", { value: q?.resetAtMs ? formatShortDateTime(q.resetAtMs) : "--" })}</div>
        <div>{t("codebuddy:detail.domain", { value: p.domain || (part === "codebuddy_cn" ? "www.codebuddy.cn" : "www.codebuddy.ai") })}</div>
        {q?.paymentType || p.paymentType ? (
          <div>{t("codebuddy:detail.billing", { value: q?.paymentType || p.paymentType || "" })}</div>
        ) : null}
        {q?.expiring24h && q.expiring24h > 0 ? (
          <div>{t("codebuddy:detail.expiring24h", { value: Math.round(q.expiring24h) })}</div>
        ) : null}
      </div>
    </div>
  );
};
