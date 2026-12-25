import "./locales/zh-CN";
import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
        className={`flex items-center gap-0.5 truncate font-sans tabular-nums ${compact ? "text-[10px] leading-[14px]" : "text-[10.5px] leading-[15px]"}`}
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
  useAppLocale();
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
          label={q.isEnterpriseManaged ? t("qoder:overview.enterpriseQuota") : t("qoder:overview.totalQuota")}
          pct={q.remainingPercent}
          hint={
            q.expiresAt && q.expiresAt > nowMs
              ? t("qoder:overview.expiresIn", { duration: formatRemainingDuration(q.expiresAt, nowMs) })
              : p.checkin?.checkedInToday
                ? t("qoder:overview.checkedInToday")
                : t("qoder:overview.normal")
          }
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("qoder:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingQoderBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<QoderPayload, QoderQuota>;
}> = ({ ctx }) => {
  useAppLocale();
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
              title={t("qoder:overview.refreshingQuota")}
              aria-label={t("qoder:overview.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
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
              ? t("qoder:overview.expiresIn", { duration: formatRemainingDuration(q.expiresAt, nowMs) })
              : t("qoder:overview.normal")
          }
          compact
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("qoder:overview.pendingQuota")}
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
  useAppLocale();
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
        label: t("qoder:overview.checkinAllLabel"),
        testId: "ai-checkin-all-qoder",
        onCheckinAll: () =>
          void performCheckinAll("qoder", "manual")
            .then((log) =>
              showMoteHaloToast(
                t("qoder:overview.checkinAllDone", {
                  success: log.successCount,
                  already: log.alreadyCheckedCount,
                  failed: log.failedCount,
                }),
              ),
            )
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("qoder:overview.checkinAllFailed"))),
      }}
    />
  );
};

export const QoderChannelPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  useAppLocale();
  const cur = ctx.partitionKey === "qoder" ? "qoder" : "qoder_cn";
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("qoder:overview.channelPickerLabel")}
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
              color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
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
