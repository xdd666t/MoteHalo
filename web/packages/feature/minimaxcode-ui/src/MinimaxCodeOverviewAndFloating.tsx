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
        className={`flex items-center gap-0.5 truncate font-sans tabular-nums ${compact ? "text-[10px] leading-[14px]" : "text-[10.5px] leading-[15px]"}`}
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
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? { region: account.partitionKey || "cn" };
  const q = account.quota;
  const regLabel = formatMinimaxRegionLabel(p.region || account.partitionKey);
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("minimaxcode:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })
      : p.checkin?.checkedInToday
        ? t("minimaxcode:card.checkedInToday")
        : t("minimaxcode:common.normal");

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
        <MiniCell label={t("minimaxcode:overview.planCredits")} pct={q.remainingPercent} hint={hint} />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("minimaxcode:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingMinimaxCodeBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<MinimaxCodePayload, MinimaxCodeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? { region: account.partitionKey || "cn" };
  const q = account.quota;
  const regLabel = formatMinimaxRegionLabel(p.region || account.partitionKey);
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("minimaxcode:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })
      : t("minimaxcode:common.normal");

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
              title={t("minimaxcode:common.refreshingQuota")}
              aria-label={t("minimaxcode:common.refreshingQuota")}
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
        <MiniCell label={regLabel} pct={q.remainingPercent} hint={hint} compact />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("minimaxcode:common.pendingRefreshQuota")}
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
  useAppLocale();
  const batchBusy = useAIStore((s) => s.batchBusy);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);
  const subTab = useAIStore((s) => s.platformSubTabs.minimaxcode ?? "accounts");
  if (subTab !== "accounts" || ctx.snapshot.accounts.length === 0) return null;
  return (
    <PlatformCheckinAllButton
      context={{
        busy: batchBusy,
        label: t("minimaxcode:overview.checkinAllBtn"),
        testId: "ai-checkin-all-minimaxcode",
        onCheckinAll: () =>
          void performCheckinAll("minimaxcode", "manual")
            .then((rec) => {
              showMoteHaloToast(
                t("minimaxcode:overview.checkinAllDone", {
                  ok: rec.successCount,
                  already: rec.alreadyCheckedCount,
                  fail: rec.failedCount,
                }),
                { tone: rec.failedCount > 0 ? "warning" : "success" },
              );
            })
            .catch((e) =>
              showMoteHaloToast(e instanceof Error ? e.message : t("minimaxcode:overview.checkinAllFailed"), { tone: "error" }),
            ),
      }}
    />
  );
};

export const MinimaxCodePartitionPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  useAppLocale();
  const active = ctx.partitionKey || "cn";
  return (
    <div className="flex flex-col gap-1.5">
      <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("minimaxcode:overview.pickerLabel")}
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
