import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import {
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  useAIStore,
  type PlatformImportTabExtraContext,
  type PlatformOverviewBodyContext,
  type PlatformToolbarRenderContext,
} from "@motehalo/ai-sdk";
import {
  PlatformCheckinAllButton,
  RegionFilterPill,
  type RegionFilterValue,
} from "@motehalo/ai-workbench";
import {
  MINIMAXCODE_PARTITION_OPTIONS,
  formatMinimaxRegionLabel,
  isMinimaxCN,
  type MinimaxCodePayload,
  type MinimaxCodeQuota,
  type MinimaxCodeSettings,
} from "./types";

const MiniCell: React.FC<{
  readonly label: string;
  readonly pct: number;
  readonly hint: string;
  readonly compact?: boolean;
}> = ({ label, pct, hint, compact }) => {
  const tone = quotaTone(pct);
  const color =
    tone === "danger"
      ? "var(--motehalo-danger)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : "var(--motehalo-text-primary)";
  return (
    <div
      className={compact ? "flex flex-col gap-1 rounded-[7px] px-2 py-1" : "flex flex-col gap-1 rounded-[8px] px-2.5 py-1.5"}
      style={{ backgroundColor: compact ? "var(--motehalo-surface-subtle)" : "var(--motehalo-surface)" }}
    >
      <div className={`flex items-center justify-between gap-1 ${compact ? "text-[10px]" : "text-[11px]"}`}>
        <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
          {label}
        </span>
        <span className="font-mono font-bold tabular-nums" style={{ color }}>
          {pct}%
        </span>
      </div>
      <MoteHaloProgressBar percent={pct} tone={tone} height={3} />
      <div
        className={`flex items-center gap-0.5 truncate font-mono ${compact ? "text-[9px]" : "text-[10px]"}`}
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <Clock size={compact ? 8 : 9} className="shrink-0 opacity-75" />
        <span className="truncate">{hint}</span>
      </div>
    </div>
  );
};

export const ActiveMinimaxCodeSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<MinimaxCodePayload, MinimaxCodeQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? { region: account.partitionKey || "cn" };
  const q = account.quota;
  const regLabel = formatMinimaxRegionLabel(p.region || account.partitionKey);
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? `${formatRemainingDuration(q.resetAtMs, nowMs)}后重置`
      : p.checkin?.checkedInToday
        ? "今日已签"
        : "正常";

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {maskIdentity(p.nickname || p.email || account.identity, privacyMode)}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          <MoteHaloBadge tone="neutral">{regLabel}</MoteHaloBadge>
          <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
        </div>
      </div>
      {q?.hasUsage ? (
        <MiniCell label="套餐积分" pct={q.remainingPercent} hint={hint} />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          尚未拉取配额，点击右上角刷新
        </div>
      )}
    </div>
  );
};

export const FloatingMinimaxCodeBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<MinimaxCodePayload, MinimaxCodeQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? { region: account.partitionKey || "cn" };
  const q = account.quota;
  const regLabel = formatMinimaxRegionLabel(p.region || account.partitionKey);
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint = q?.resetAtMs && q.resetAtMs > nowMs ? `${formatRemainingDuration(q.resetAtMs, nowMs)}后重置` : "正常";

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(p.nickname || p.email || account.identity, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title="正在刷新配额"
              aria-label="正在刷新配额"
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage ? (
        <MiniCell label={regLabel} pct={q.remainingPercent} hint={hint} compact />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          待刷新配额
        </div>
      )}
    </>
  );
};

export const MinimaxCodeRegionFilterExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<MinimaxCodePayload, MinimaxCodeQuota, MinimaxCodeSettings>;
}> = ({ ctx }) => {
  const subTab = useAIStore((s) => s.platformSubTabs.minimaxcode ?? "accounts");
  if (subTab !== "accounts") return null;
  const accounts = ctx.snapshot.accounts;
  const cnCount = accounts.filter((a) => isMinimaxCN(a.payload?.region || a.partitionKey)).length;
  const enCount = accounts.length - cnCount;
  const val: RegionFilterValue =
    ctx.partitionKey === "cn" || ctx.partitionKey === "global" ? ctx.partitionKey : "all";
  return (
    <RegionFilterPill
      context={{
        value: val,
        cnCount,
        globalCount: enCount,
        onChange: (next) => ctx.onChangePartitionKey?.(next),
      }}
    />
  );
};

export const MinimaxCodeCheckinToolbarExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<MinimaxCodePayload, MinimaxCodeQuota, MinimaxCodeSettings>;
}> = ({ ctx }) => {
  const batchBusy = useAIStore((s) => s.batchBusy);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);
  const subTab = useAIStore((s) => s.platformSubTabs.minimaxcode ?? "accounts");
  if (subTab !== "accounts" || ctx.snapshot.accounts.length === 0) return null;
  return (
    <PlatformCheckinAllButton
      context={{
        busy: batchBusy,
        label: "一键签到",
        testId: "ai-checkin-all-minimaxcode",
        onCheckinAll: () =>
          void performCheckinAll("minimaxcode", "manual")
            .then((rec) => {
              showMoteHaloToast(
                `MiniMax Code 签到完成：成功 ${rec.successCount} · 已签 ${rec.alreadyCheckedCount} · 失败 ${rec.failedCount}`,
                { tone: rec.failedCount > 0 ? "warning" : "success" },
              );
            })
            .catch((e) =>
              showMoteHaloToast(e instanceof Error ? e.message : "批量签到失败", { tone: "error" }),
            ),
      }}
    />
  );
};

export const MinimaxCodePartitionPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  const active = ctx.partitionKey || "cn";
  return (
    <div className="flex flex-col gap-1.5">
      <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        目标区域（国内 CN / 国际 EN）
      </div>
      <div className="grid grid-cols-2 gap-2">
        {MINIMAXCODE_PARTITION_OPTIONS.map((opt) => {
          const selected = active === opt.value;
          return (
            <button
              key={opt.value}
              type="button"
              onClick={() => ctx.onChangePartitionKey(opt.value)}
              className="rounded-[9px] px-3 py-2 text-left text-xs font-medium transition-colors cursor-pointer"
              style={{
                border: selected ? "1.5px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                backgroundColor: selected ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                color: "var(--motehalo-text-primary)",
              }}
            >
              {opt.label}
            </button>
          );
        })}
      </div>
    </div>
  );
};
