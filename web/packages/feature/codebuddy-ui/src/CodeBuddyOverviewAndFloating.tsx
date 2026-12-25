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
  CODEBUDDY_PARTITION_OPTIONS,
  formatCodeBuddyPartitionLabel,
  isCodeBuddyCN,
  type CodeBuddyPayload,
  type CodeBuddyQuota,
  type CodeBuddySettings,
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

export const ActiveCodeBuddySummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CodeBuddyPayload, CodeBuddyQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? { partition: account.partitionKey || "codebuddy_cn" };
  const q = account.quota;
  const part = p.partition || account.partitionKey || "codebuddy_cn";
  const partLabel = formatCodeBuddyPartitionLabel(part);
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("codebuddy:overview.resetIn", { duration: formatRemainingDuration(q.resetAtMs, nowMs) })
      : p.checkin?.checkedInToday
        ? t("codebuddy:overview.checkedInToday")
        : t("codebuddy:overview.normal");

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {maskIdentity(p.nickname || p.email || account.identity, privacyMode)}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          <MoteHaloBadge tone="neutral">{partLabel}</MoteHaloBadge>
          <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
        </div>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniCell label={t("codebuddy:overview.creditsBalance")} pct={q.isUnlimited ? 100 : q.remainingPercent} hint={hint} />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codebuddy:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingCodeBuddyBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<CodeBuddyPayload, CodeBuddyQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? { partition: account.partitionKey || "codebuddy_cn" };
  const q = account.quota;
  const part = p.partition || account.partitionKey || "codebuddy_cn";
  const plan = (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("codebuddy:overview.resetIn", { duration: formatRemainingDuration(q.resetAtMs, nowMs) })
      : t("codebuddy:overview.normal");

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
              title={t("codebuddy:overview.refreshingQuota")}
              aria-label={t("codebuddy:overview.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniCell
          label={formatCodeBuddyPartitionLabel(part)}
          pct={q.isUnlimited ? 100 : q.remainingPercent}
          hint={hint}
          compact
        />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("codebuddy:overview.pendingQuota")}
        </div>
      )}
    </>
  );
};

export const CodeBuddyRegionFilterExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<CodeBuddyPayload, CodeBuddyQuota, CodeBuddySettings>;
}> = ({ ctx }) => {
  const subTab = useAIStore((s) => s.platformSubTabs.codebuddy ?? "accounts");
  if (subTab !== "accounts") return null;
  const accounts = ctx.snapshot.accounts;
  const cnCount = accounts.filter((a) => isCodeBuddyCN(a.payload?.partition || a.partitionKey)).length;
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

export const CodeBuddyCheckinToolbarExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<CodeBuddyPayload, CodeBuddyQuota, CodeBuddySettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const batchBusy = useAIStore((s) => s.batchBusy);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);
  const cnCount = ctx.snapshot.accounts.filter((a) =>
    isCodeBuddyCN(a.payload?.partition || a.partitionKey),
  ).length;
  if (cnCount <= 0) return null;

  return (
    <PlatformCheckinAllButton
      context={{
        busy: batchBusy,
        label: t("codebuddy:overview.checkinAllLabel"),
        testId: "ai-checkin-all-codebuddy",
        onCheckinAll: () =>
          void performCheckinAll("codebuddy", "manual")
            .then((log) =>
              showMoteHaloToast(
                t("codebuddy:overview.checkinAllDone", {
                  success: log.successCount,
                  already: log.alreadyCheckedCount,
                  failed: log.failedCount,
                }),
              ),
            )
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("codebuddy:overview.checkinAllFailed"))),
      }}
    />
  );
};

export const CodeBuddyPartitionPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  useAppLocale();
  const cur = ctx.partitionKey === "codebuddy" ? "codebuddy" : "codebuddy_cn";
  const isWxQR = ctx.oauthMode === "wxide_qr";
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
          {t("codebuddy:overview.partitionLabel")}
        </span>
        {CODEBUDDY_PARTITION_OPTIONS.map((opt) => {
          const active = cur === opt.id;
          return (
            <button
              key={opt.id}
              type="button"
              onClick={() => {
                ctx.onChangePartitionKey(opt.id);
                if (opt.id !== "codebuddy_cn" && ctx.onChangeOAuthMode) {
                  ctx.onChangeOAuthMode("browser");
                }
              }}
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
      {ctx.onChangeOAuthMode && cur === "codebuddy_cn" && (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
            {t("codebuddy:overview.cnChannelLabel")}
          </span>
          {[
            { id: "browser", label: t("codebuddy:overview.channelBrowser") },
            { id: "wxide_qr", label: t("codebuddy:overview.channelWxQr") },
          ].map((m) => {
            const active = m.id === "wxide_qr" ? isWxQR : !isWxQR;
            return (
              <button
                key={m.id}
                type="button"
                onClick={() => ctx.onChangeOAuthMode?.(m.id)}
                className="h-6 rounded-full px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
                style={{
                  backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                }}
              >
                {m.label}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
};
