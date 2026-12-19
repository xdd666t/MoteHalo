import React from "react";
import { CheckCircle2, Play, RefreshCw, Square } from "lucide-react";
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
                AI 平台今日签到战报
              </h2>
              <MoteHaloBadge tone={donePct === 100 && totalAccounts > 0 ? "success" : "accent"}>
                {ov?.date || "--"} · {doneToday} / {totalAccounts} 已完成
              </MoteHaloBadge>
            </div>
            <p className="mt-1 text-xs" style={{ color: "var(--motehalo-text-secondary)" }}>
              仅聚合 MoteHalo 已内置且协议明确的 AI 平台每日签到（如 WorkBuddy、Trae CN、Qoder CN），稳定直连、零网页模拟风险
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
              {runningBatch ? "终止补签" : `一键补签待签 (${pendingToday})`}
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
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <MoteHaloCard
          interactive
          className="cursor-pointer p-3.5"
          onClick={() => onJumpTool("radar")}
        >
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            全网羊毛情报池
          </div>
          <div className="mt-1.5 flex items-baseline justify-between">
            <span className="font-mono text-xl font-bold tabular-nums">
              ≈¥{ov?.totalCnyValue ?? 0}
            </span>
            <MoteHaloBadge tone={(ov?.newOffersCount ?? 0) > 0 ? "accent" : "neutral"}>
              {ov?.activeOffersCount ?? 0} 项
              {(ov?.newOffersCount ?? 0) > 0 ? ` · +${ov?.newOffersCount} 新` : ""}
            </MoteHaloBadge>
          </div>
        </MoteHaloCard>

        <MoteHaloCard
          interactive
          className="cursor-pointer p-3.5"
          onClick={() => onJumpTool("vault")}
        >
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            免费 API Key 保险箱
          </div>
          <div className="mt-1.5 flex items-baseline justify-between">
            <span className="font-mono text-xl font-bold tabular-nums">
              {ov?.vaultHealthyCount ?? 0}/{ov?.vaultKeysCount ?? 0}
            </span>
            <MoteHaloBadge tone={(ov?.vaultExpiringCount ?? 0) > 0 ? "warning" : "success"}>
              {(ov?.vaultExpiringCount ?? 0) > 0 ? `临期 ${ov?.vaultExpiringCount}` : "系统密钥加密"}
            </MoteHaloBadge>
          </div>
        </MoteHaloCard>

        <MoteHaloCard
          interactive
          className="cursor-pointer p-3.5"
          onClick={() => onJumpTool("policy")}
        >
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            情报自动同步与代理池
          </div>
          <div className="mt-1.5 flex items-baseline justify-between">
            <span className="font-mono text-base font-bold tabular-nums">
              每 {snapshot?.policy?.autoRefreshFeedHours ?? 6} 小时
            </span>
            <MoteHaloBadge tone="neutral">
              代理 {snapshot?.proxies?.length ?? 0} 个
            </MoteHaloBadge>
          </div>
        </MoteHaloCard>
      </div>

      {/* MoteHalo AI 平台每日签到聚合列表 */}
      <MoteHaloCard className="p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold">MoteHalo AI 平台每日签到</span>
          <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            基于各平台官方客户端同源协议执行，与对应平台工作台实时同步
          </span>
        </div>
        {aiPlatforms.length === 0 ? (
          <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
            暂无已接入的支持每日签到的 AI 平台账号，在对应 AI 平台页面添加账号后会自动出现在此处
          </div>
        ) : (
          <div className="mt-3 grid grid-cols-1 gap-2.5 md:grid-cols-2">
            {aiPlatforms.map((plat) => {
              const allDone = plat.pendingCount === 0 && plat.totalAccounts > 0;
              return (
                <div
                  key={plat.platformId}
                  className="flex items-center justify-between gap-3 rounded-[11px] px-3.5 py-3 text-xs"
                  style={{
                    backgroundColor: "var(--motehalo-surface-subtle)",
                    border: "1px solid var(--motehalo-border)",
                  }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      {allDone && (
                        <CheckCircle2 size={14} style={{ color: "var(--motehalo-success)" }} className="shrink-0" />
                      )}
                      <span className="text-[13px] font-semibold">{plat.displayName}</span>
                      <MoteHaloBadge tone={allDone ? "success" : "neutral"}>
                        {plat.checkedInTodayCount}/{plat.totalAccounts} 已签
                      </MoteHaloBadge>
                      {plat.pendingCount > 0 && (
                        <MoteHaloBadge tone="accent">待签 {plat.pendingCount}</MoteHaloBadge>
                      )}
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                      {plat.lastCheckinAt ? (
                        <span>最近执行：{formatShortTime(plat.lastCheckinAt)}</span>
                      ) : null}
                      {plat.lastMessage ? (
                        <span className="truncate">{plat.lastMessage}</span>
                      ) : null}
                    </div>
                  </div>
                  <MoteHaloButton
                    size="sm"
                    variant={allDone ? "secondary" : "soft"}
                    disabled={runningBatch || plat.totalAccounts === 0}
                    icon={<RefreshCw size={12} />}
                    onClick={() => void triggerAICheckinAll(plat.platformId)}
                  >
                    全部签到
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
