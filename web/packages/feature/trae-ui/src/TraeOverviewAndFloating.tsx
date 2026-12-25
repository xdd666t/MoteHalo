import "./locales/zh-CN";
import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloProgressBar, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  useAIStore,
  type PlatformImportTabExtraContext,
  type PlatformOverviewBodyContext,
  type PlatformSettingsRenderContext,
  type PlatformToolbarRenderContext,
} from "@motehalo/ai-sdk";
import {
  PlatformCheckinAllButton,
  RegionFilterPill,
  type RegionFilterValue,
} from "@motehalo/ai-workbench";
import { formatTraeVariantLabel, isTraeCNVariant, TraeVariantOptions } from "./traeHelpers";
import type { TraePayload, TraeQuota, TraeSettings } from "./types";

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

export const ActiveTraeSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<TraePayload, TraeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? { variant: "trae_cn" };
  const q = account.quota;
  const variant = p.variant || account.partitionKey || "trae_cn";
  const vLabel = formatTraeVariantLabel(variant);
  const plan = (q?.planLabel || p.planType || "FREE").toUpperCase();
  const pct = q?.creditsUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;
  const resetAt = q?.resetAt || q?.nextBillingAt;

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(p.nickname || account.identity || p.userId, privacyMode)}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          <MoteHaloBadge tone="neutral">{vLabel}</MoteHaloBadge>
          <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
        </div>
      </div>
      {q?.hasUsage || q?.creditsUnlimited ? (
        <MiniCell
          label={t(q.creditsUnlimited ? "trae:overview.unlimitedCredits" : "trae:overview.remainingQuota")}
          pct={pct}
          hint={
            resetAt && resetAt > nowMs
              ? t("trae:overview.resetIn", { duration: formatRemainingDuration(resetAt, nowMs) })
              : p.checkin?.checkedInToday
                ? t("trae:overview.checkedInToday")
                : t("trae:overview.normal")
          }
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("trae:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingTraeBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<TraePayload, TraeQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? { variant: "trae_cn" };
  const q = account.quota;
  const variant = p.variant || account.partitionKey || "trae_cn";
  const plan = (q?.planLabel || p.planType || formatTraeVariantLabel(variant)).toUpperCase();
  const pct = q?.creditsUnlimited ? 100 : q?.hasUsage ? q.remainingPercent : 0;
  const resetAt = q?.resetAt || q?.nextBillingAt;

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(p.nickname || account.identity || p.userId, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title={t("trae:overview.refreshingQuota")}
              aria-label={t("trae:overview.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.creditsUnlimited ? (
        <MiniCell
          label={formatTraeVariantLabel(variant)}
          pct={pct}
          hint={
            resetAt && resetAt > nowMs
              ? t("trae:overview.resetIn", { duration: formatRemainingDuration(resetAt, nowMs) })
              : t("trae:overview.normal")
          }
          compact
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("trae:overview.pendingQuota")}
        </div>
      )}
    </>
  );
};

export const TraeRegionFilterExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<TraePayload, TraeQuota, TraeSettings>;
}> = ({ ctx }) => {
  const subTab = useAIStore((s) => s.platformSubTabs.trae ?? "accounts");
  if (subTab !== "accounts") return null;
  const accounts = ctx.snapshot.accounts;
  const cnCount = accounts.filter((a) =>
    isTraeCNVariant(a.payload?.variant || a.partitionKey),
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

export const TraeCheckinToolbarExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<TraePayload, TraeQuota, TraeSettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const batchBusy = useAIStore((s) => s.batchBusy);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);
  const cnCount = ctx.snapshot.accounts.filter((a) =>
    isTraeCNVariant(a.payload?.variant || a.partitionKey),
  ).length;
  if (cnCount <= 0) return null;

  return (
    <PlatformCheckinAllButton
      context={{
        busy: batchBusy,
        label: t("trae:overview.checkinAllLabel"),
        testId: "ai-checkin-all-trae",
        onCheckinAll: () =>
          void performCheckinAll("trae", "manual")
            .then((log) =>
              showMoteHaloToast(
                t("trae:overview.checkinAllDone", {
                  success: log.successCount,
                  already: log.alreadyCheckedCount,
                  failed: log.failedCount,
                }),
              ),
            )
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("trae:overview.checkinAllFailed"))),
      }}
    />
  );
};

export const TraeVariantPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
  readonly allowAll?: boolean;
}> = ({ ctx, allowAll = false }) => {
  useAppLocale();
  const cur = ctx.partitionKey || (allowAll ? "" : "trae_cn");
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("trae:overview.variantPickerLabel")}
      </span>
      {allowAll && (
        <button
          type="button"
          onClick={() => ctx.onChangePartitionKey("")}
          className="h-6 rounded-full px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
          style={{
            backgroundColor: cur === "" ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
            color: cur === "" ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            border: cur === "" ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
          }}
        >
          {t("trae:overview.allInstalledVariants")}
        </button>
      )}
      {TraeVariantOptions.map((opt) => {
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

export const TraeLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<TraeSettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const s = ctx.settings;
  return (
    <div
      className="flex items-center justify-between gap-3 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div>
        <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
          {t("trae:overview.shareSessionsTitle")}
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("trae:overview.shareSessionsDesc")}
        </div>
      </div>
      <MoteHaloSwitch
        checked={Boolean(s.shareSessionsOnSwitch)}
        onChange={(v) => ctx.onChange({ ...s, shareSessionsOnSwitch: v })}
        ariaLabel={t("trae:overview.shareSessionsAria")}
      />
    </div>
  );
};
