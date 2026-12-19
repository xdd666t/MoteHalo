import React from "react";
import { AlertTriangle, Clock } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar } from "@motehalo/core-design-system";
import {
  formatCredits,
  formatRemainingDuration,
  formatShortDateTime,
  planBadgeTone,
  quotaTone,
  type PlatformDetailRenderContext,
} from "@motehalo/ai-sdk";
import type { WorkBuddyPayload, WorkBuddyQuota } from "./types";

const WBGroupKindLabel: Record<string, string> = {
  planBase: "套餐基础",
  planBonus: "套餐赠送",
  benefit: "奖励权益",
  addon: "加量包",
};

export const WorkBuddyDetailBody: React.FC<{
  readonly ctx: PlatformDetailRenderContext<WorkBuddyPayload, WorkBuddyQuota>;
}> = ({ ctx }) => {
  const { account, nowMs } = ctx;
  const q = account.quota;
  const packages = q?.packages ?? [];
  return (
    <div className="flex flex-col gap-3">
      <div
        className="flex items-center justify-between rounded-[11px] px-3.5 py-2.5"
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          border: "1px solid var(--motehalo-border)",
        }}
      >
        <div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            总剩余可用积分（对齐 resourceSummary.Packages）
          </div>
          <div className="mt-0.5 flex items-center gap-2">
            <span
              className="font-mono text-xl font-bold tabular-nums"
              style={{ color: "var(--motehalo-text-primary)" }}
            >
              {q?.unlimited ? "无限制" : formatCredits(q?.totalLeft)}
            </span>
            <MoteHaloBadge tone={planBadgeTone(q?.planBadge)}>{q?.planLabel || "国内版"}</MoteHaloBadge>
          </div>
        </div>
        {q && (q.expiring24h ?? 0) > 0 && (
          <div
            className="flex items-center gap-1.5 rounded-[9px] px-2.5 py-1.5 text-xs font-medium"
            style={{ backgroundColor: "var(--motehalo-warning-soft)", color: "var(--motehalo-warning)" }}
          >
            <AlertTriangle size={13} />
            24h 到期 {formatCredits(q.expiring24h)}
          </div>
        )}
      </div>

      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        活跃积分包明细 ({packages.length})
      </div>
      {packages.length === 0 ? (
        <div className="py-6 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
          暂无活跃积分包明细，请先刷新该账号。
        </div>
      ) : (
        <div className="flex flex-col gap-2">
          {packages.map((pkg, idx) => {
            const pct = pkg.unlimited
              ? 100
              : pkg.total > 0
                ? Math.round((pkg.left / pkg.total) * 100)
                : 0;
            const usesExpiry = pkg.groupKind === "benefit" || pkg.groupKind === "addon";
            const timeMs = usesExpiry ? pkg.expireAt : pkg.refreshAt;
            const soon =
              usesExpiry && Boolean(pkg.expireAt) && (pkg.expireAt ?? 0) - nowMs <= 86_400_000;
            return (
              <div
                key={`${pkg.id}-${idx}`}
                className="flex flex-col gap-1.5 rounded-[10px] px-3 py-2"
                style={{
                  backgroundColor: "var(--motehalo-surface-subtle)",
                  border: "1px solid var(--motehalo-border)",
                }}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <span
                      className="truncate text-xs font-semibold"
                      style={{ color: "var(--motehalo-text-primary)" }}
                    >
                      {pkg.name}
                    </span>
                    <MoteHaloBadge tone={soon ? "warning" : "neutral"}>
                      {WBGroupKindLabel[pkg.groupKind] ?? pkg.groupKind}
                    </MoteHaloBadge>
                  </div>
                  <span
                    className="shrink-0 font-mono text-xs font-semibold tabular-nums"
                    style={{ color: "var(--motehalo-text-primary)" }}
                  >
                    {pkg.unlimited
                      ? "无限制"
                      : `${formatCredits(pkg.left)} / ${formatCredits(pkg.total)}`}
                  </span>
                </div>
                <MoteHaloProgressBar
                  percent={pct}
                  tone={pkg.unlimited ? "success" : quotaTone(pct)}
                  height={4}
                />
                <div
                  className="flex items-center justify-between text-[10px]"
                  style={{ color: soon ? "var(--motehalo-warning)" : "var(--motehalo-text-tertiary)" }}
                >
                  <span className="font-mono">{pkg.packageCode}</span>
                  {timeMs && timeMs > 0 ? (
                    <span className="inline-flex items-center gap-1 font-mono tabular-nums">
                      <Clock size={10} />
                      {usesExpiry ? "到期" : "刷新"} {formatShortDateTime(timeMs)} (
                      {formatRemainingDuration(timeMs, nowMs)})
                    </span>
                  ) : (
                    <span>长期有效</span>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
