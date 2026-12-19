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
import { formatQoderChannelLabel, isQoderCNChannel, QoderChannelOptions } from "./qoderHelpers";
import type { QoderPayload, QoderQuota, QoderSettings } from "./types";

const MiniCell: React.FC<{
  readonly label: string;
  readonly pct: number;
  readonly hint: string;
  readonly compact?: boolean;
}> = ({ label, pct, hint, compact = false }) => {
  const tone = quotaTone(pct);
  const color =
    tone === "danger"
      ? "var(--motehalo-danger)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : "var(--motehalo-text-primary)";
  return (
    <div
      className={
        compact
          ? "flex flex-col gap-1 rounded-[7px] px-2 py-1"
          : "flex flex-col gap-1 rounded-[8px] px-2.5 py-1.5"
      }
      style={{
        backgroundColor: compact ? "var(--motehalo-surface-subtle)" : "var(--motehalo-surface)",
      }}
    >
      <div
        className={`flex items-center justify-between gap-1 ${compact ? "text-[10px]" : "text-[11px]"}`}
      >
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

export const ActiveQoderSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<QoderPayload, QoderQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? { channel: "qoder_cn" };
  const q = account.quota;
  const channel = p.channel || account.partitionKey || "qoder_cn";
  const chLabel = formatQoderChannelLabel(channel);
  const plan = (q?.planTag || p.planType || "FREE").toUpperCase();

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(p.displayName || account.identity || p.userId, privacyMode)}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          <MoteHaloBadge tone="neutral">{chLabel}</MoteHaloBadge>
          <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
        </div>
      </div>
      {q?.hasUsage ? (
        <MiniCell
          label={q.isEnterpriseManaged ? "企业配额" : "综合配额"}
          pct={q.remainingPercent}
          hint={
            q.expiresAt && q.expiresAt > nowMs
              ? `${formatRemainingDuration(q.expiresAt, nowMs)}后到期`
              : p.checkin?.checkedInToday
                ? "今日已签"
                : "正常"
          }
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          尚未拉取配额，点击右上角刷新
        </div>
      )}
    </div>
  );
};

export const FloatingQoderBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<QoderPayload, QoderQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? { channel: "qoder_cn" };
  const q = account.quota;
  const channel = p.channel || account.partitionKey || "qoder_cn";
  const plan = (q?.planTag || p.planType || formatQoderChannelLabel(channel)).toUpperCase();

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(p.displayName || account.identity || p.userId, privacyMode)}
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
        <MiniCell
          label={formatQoderChannelLabel(channel)}
          pct={q.remainingPercent}
          hint={
            q.expiresAt && q.expiresAt > nowMs
              ? `${formatRemainingDuration(q.expiresAt, nowMs)}后到期`
              : "正常"
          }
          compact
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          待刷新配额
        </div>
      )}
    </>
  );
};

export const QoderRegionFilterExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<QoderPayload, QoderQuota, QoderSettings>;
}> = ({ ctx }) => {
  const subTab = useAIStore((s) => s.platformSubTabs.qoder ?? "accounts");
  if (subTab !== "accounts") return null;
  const accounts = ctx.snapshot.accounts;
  const cnCount = accounts.filter((a) =>
    isQoderCNChannel(a.payload?.channel || a.partitionKey),
  ).length;
  const globalCount = accounts.length - cnCount;
  const val: RegionFilterValue =
    ctx.partitionKey === "cn" || ctx.partitionKey === "global" ? ctx.partitionKey : "all";

  return (
    <RegionFilterPill
      context={{
        value: val,
        cnCount,
        globalCount,
        onChange: (next) => ctx.onChangePartitionKey?.(next),
      }}
    />
  );
};

export const QoderCheckinToolbarExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<QoderPayload, QoderQuota, QoderSettings>;
}> = ({ ctx }) => {
  const batchBusy = useAIStore((s) => s.batchBusy);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);
  const cnCount = ctx.snapshot.accounts.filter((a) =>
    isQoderCNChannel(a.payload?.channel || a.partitionKey),
  ).length;
  if (cnCount <= 0) return null;

  return (
    <PlatformCheckinAllButton
      context={{
        busy: batchBusy,
        label: "CN 全签",
        testId: "ai-checkin-all-qoder",
        onCheckinAll: () =>
          void performCheckinAll("qoder", "manual")
            .then((log) =>
              showMoteHaloToast(
                `Qoder CN 批量签到完成：新签 ${log.successCount} · 已签 ${log.alreadyCheckedCount} · 失败 ${log.failedCount}`,
              ),
            )
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : "批量签到失败")),
      }}
    />
  );
};

export const QoderChannelPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  const cur = ctx.partitionKey === "qoder" ? "qoder" : "qoder_cn";
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        Qoder 渠道（严格隔离）：
      </span>
      {QoderChannelOptions.map((opt) => {
        const active = cur === opt.id;
        return (
          <button
            key={opt.id}
            type="button"
            onClick={() => ctx.onChangePartitionKey(opt.id)}
            className="h-6 rounded-full px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
            style={{
              backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
              color: active ? "var(--motehalo-accent)" : "var(--motehalo-text-secondary)",
              border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
            }}
          >
            {opt.label}
          </button>
        );
      })}
    </div>
  );
};
