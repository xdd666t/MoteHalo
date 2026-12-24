import "../locales/zh-CN";
import React from "react";
import { CheckCircle2, Play, RefreshCw, Square } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  MoteHaloBadge,
  MoteHaloButton,
  MoteHaloCard,
  MoteHaloProgressBar,
} from "@motehalo/core-design-system";
import { FreebiesStoreContext } from "../store/freebiesStore";
import { formatShortTime, type FreebiesToolId } from "../types";

export interface OverviewStudioProps {
  readonly onJumpTool: (tool: FreebiesToolId) => void;
}

export const OverviewStudio: React.FC<OverviewStudioProps> = ({ onJumpTool }) => {
  useAppLocale();
  const snapshot = FreebiesStoreContext.useSelector((s) => s.snapshot);
  const loading = FreebiesStoreContext.useSelector((s) => s.loading);
  const runningBatch = FreebiesStoreContext.useSelector((s) => s.runningBatch);
  const runAllDueCheckins = FreebiesStoreContext.useSelector((s) => s.runAllDueCheckins);
  const cancelTask = FreebiesStoreContext.useSelector((s) => s.cancelTask);
  const triggerAICheckinAll = FreebiesStoreContext.useSelector((s) => s.triggerAICheckinAll);

  if (loading && !snapshot) {
    return (
      <div className="flex flex-col gap-3 p-4">
        <div className="h-24 animate-pulse rounded-[14px]" style={{ backgroundColor: "var(--motehalo-surface)" }} />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <div key={i} className="h-24 animate-pulse rounded-[14px]" style={{ backgroundColor: "var(--motehalo-surface)" }} />
          ))}
        </div>
      </div>
    );
  }

  const ov = snapshot?.overview;
  const aiPlatforms = ov?.aiPlatforms ?? [];
  const totalAccounts = ov?.totalAllAccounts ?? 0;
  const doneToday = ov?.doneAllToday ?? 0;
  const pendingToday = ov?.pendingAllToday ?? 0;
  const donePct = totalAccounts > 0 ? Math.round((doneToday / totalAccounts) * 100) : 0;

  return (
    <div className="flex flex-col gap-3.5 p-4" data-testid="freebies-overview-studio">
      {/* 顶栏 AI 平台协议签到主战报 */}
      <MoteHaloCard className="p-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h2 className="text-[15px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("freebies:overview.reportTitle")}
              </h2>
              <MoteHaloBadge tone={donePct === 100 && totalAccounts > 0 ? "success" : "accent"}>
                {t("freebies:overview.reportProgress", { date: ov?.date || "--", done: doneToday, total: totalAccounts })}
              </MoteHaloBadge>
            </div>
            <p className="mt-1 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
              {t("freebies:overview.reportDesc")}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <MoteHaloButton
              variant="primary"
              size="sm"
              disabled={!runningBatch && totalAccounts === 0}
              icon={runningBatch ? <Square size={11} fill="currentColor" strokeWidth={0} /> : <Play size={13} />}
              data-testid="freebies-checkin-batch-btn"
              onClick={() => (runningBatch ? void cancelTask("run_all_due_checkins") : void runAllDueCheckins())}
            >
              {runningBatch ? t("freebies:overview.stopBatch") : t("freebies:overview.runBatch", { count: pendingToday })}
            </MoteHaloButton>
          </div>
        </div>
        <div className="mt-3">
          <MoteHaloProgressBar
            percent={donePct}
            tone={donePct === 100 && totalAccounts > 0 ? "success" : "accent"}
            height={6}
          />
        </div>
      </MoteHaloCard>

      {/* 3 格核心外围资产卡片 */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <MoteHaloCard
          interactive
          className="min-w-0 cursor-pointer p-3.5"
          onClick={() => onJumpTool("radar")}
        >
          <div className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("freebies:overview.radarCardTitle")}
          </div>
          <div className="mt-1.5 flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5">
            <span className="whitespace-nowrap font-mono text-xl font-bold tabular-nums">
              ≈¥{ov?.totalCnyValue ?? 0}
            </span>
            <MoteHaloBadge tone={(ov?.newOffersCount ?? 0) > 0 ? "accent" : "neutral"} className="shrink-0 whitespace-nowrap">
              {t("freebies:overview.offersCount", { count: ov?.activeOffersCount ?? 0 })}
              {(ov?.newOffersCount ?? 0) > 0 ? t("freebies:overview.newOffersBadge", { count: ov?.newOffersCount ?? 0 }) : ""}
            </MoteHaloBadge>
          </div>
        </MoteHaloCard>

        <MoteHaloCard
          interactive
          className="min-w-0 cursor-pointer p-3.5"
          onClick={() => onJumpTool("vault")}
        >
          <div className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("freebies:overview.vaultCardTitle")}
          </div>
          <div className="mt-1.5 flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5">
            <span className="whitespace-nowrap font-mono text-xl font-bold tabular-nums">
              {ov?.vaultHealthyCount ?? 0}/{ov?.vaultKeysCount ?? 0}
            </span>
            <MoteHaloBadge tone={(ov?.vaultExpiringCount ?? 0) > 0 ? "warning" : "success"} className="shrink-0 whitespace-nowrap">
              {(ov?.vaultExpiringCount ?? 0) > 0
                ? t("freebies:overview.expiringCount", { count: ov?.vaultExpiringCount ?? 0 })
                : t("freebies:overview.encryptedBadge")}
            </MoteHaloBadge>
          </div>
        </MoteHaloCard>

        <MoteHaloCard
          interactive
          className="min-w-0 cursor-pointer p-3.5 sm:col-span-2 lg:col-span-1"
          onClick={() => onJumpTool("policy")}
        >
          <div className="truncate text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("freebies:overview.policyCardTitle")}
          </div>
          <div className="mt-1.5 flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5">
            <span className="whitespace-nowrap font-mono text-base font-bold tabular-nums">
              {t("freebies:overview.syncEveryHours", { hours: snapshot?.policy?.autoRefreshFeedHours ?? 6 })}
            </span>
            <MoteHaloBadge tone="neutral" className="shrink-0 whitespace-nowrap">
              {t("freebies:overview.proxyCount", { count: snapshot?.proxies?.length ?? 0 })}
            </MoteHaloBadge>
          </div>
        </MoteHaloCard>
      </div>

      {/* MoteHalo AI 平台每日签到聚合列表 */}
      <MoteHaloCard className="p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold">{t("freebies:overview.platformsTitle")}</span>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("freebies:overview.platformsDesc")}
          </span>
        </div>
        {aiPlatforms.length === 0 ? (
          <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("freebies:overview.noPlatforms")}
          </div>
        ) : (
          <div className="mt-3 grid grid-cols-1 gap-2.5 xl:grid-cols-2">
            {aiPlatforms.map((plat, idx) => {
              const allDone = plat.pendingCount === 0 && plat.totalAccounts > 0;
              const spanLastOdd =
                aiPlatforms.length >= 3 && aiPlatforms.length % 2 === 1 && idx === aiPlatforms.length - 1;
              return (
                <div
                  key={plat.platformId}
                  className={`flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-2 rounded-[11px] px-3.5 py-3 text-xs lg:flex-nowrap ${spanLastOdd ? "xl:col-span-2" : ""}`}
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                >
                  <div className="min-w-[160px] flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {allDone && (
                        <CheckCircle2 size={14} style={{ color: "var(--motehalo-success)" }} className="shrink-0" />
                      )}
                      <span className="text-[13px] font-semibold">{plat.displayName}</span>
                      <MoteHaloBadge tone={allDone ? "success" : "neutral"} className="shrink-0 whitespace-nowrap">
                        {t("freebies:overview.checkedInRatio", { done: plat.checkedInTodayCount, total: plat.totalAccounts })}
                      </MoteHaloBadge>
                      {plat.pendingCount > 0 && (
                        <MoteHaloBadge tone="accent" className="shrink-0 whitespace-nowrap">{t("freebies:overview.pendingBadge", { count: plat.pendingCount })}</MoteHaloBadge>
                      )}
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {plat.lastCheckinAt ? (
                        <span className="whitespace-nowrap">{t("freebies:overview.lastRun", { time: formatShortTime(plat.lastCheckinAt) })}</span>
                      ) : null}
                      {plat.lastMessage ? (
                        <span className="min-w-0 truncate" title={plat.lastMessage}>{plat.lastMessage}</span>
                      ) : null}
                    </div>
                  </div>
                  <MoteHaloButton
                    size="sm"
                    variant={allDone ? "secondary" : "soft"}
                    className="shrink-0 whitespace-nowrap"
                    disabled={runningBatch || plat.totalAccounts === 0}
                    icon={<RefreshCw size={12} />}
                    onClick={() => void triggerAICheckinAll(plat.platformId)}
                  >
                    {t("freebies:overview.checkinAll")}
                  </MoteHaloButton>
                </div>
              );
            })}
          </div>
        )}
      </MoteHaloCard>
    </div>
  );
};
