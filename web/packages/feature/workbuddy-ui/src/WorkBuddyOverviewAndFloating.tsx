import "./locales/zh-CN";
import React from "react";
import { Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import {
  formatCredits,
  maskIdentity,
  planBadgeTone,
  useAIStore,
  type PlatformAutoGuardRenderContext,
  type PlatformImportTabExtraContext,
  type PlatformOverviewBodyContext,
  type PlatformSettingsRenderContext,
  type PlatformToolbarRenderContext,
} from "@motehalo/ai-sdk";
import {
  AutoGuardNumberField,
  PlatformCheckinAllButton,
  RegionFilterPill,
  type RegionFilterValue,
} from "@motehalo/ai-workbench";
import {
  isWorkBuddyCN,
  WORKBUDDY_PARTITION_OPTIONS,
  type WorkBuddyPayload,
  type WorkBuddyQuota,
  type WorkBuddySettings,
} from "./types";

export const ActiveWorkBuddySummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<WorkBuddyPayload, WorkBuddyQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(p.nickname || account.identity || p.uid, privacyMode)}
        </span>
        <MoteHaloBadge tone={planBadgeTone(q?.planBadge)}>{q?.planLabel || t("workbuddy:overview.pendingRefresh")}</MoteHaloBadge>
      </div>
      <div className="flex items-baseline justify-between gap-2">
        <span
          className="font-mono text-[18px] font-bold tabular-nums"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {q?.unlimited ? t("workbuddy:overview.unlimited") : q?.hasTotalLeft ? formatCredits(q.totalLeft) : "--"}
          {!q?.unlimited && q?.hasTotalLeft && (
            <span
              className="ml-1 text-[11px] font-normal"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              {t("workbuddy:overview.creditsUnit")}
            </span>
          )}
        </span>
        <div className="flex items-center gap-1.5">
          {q && (q.expiring24h ?? 0) > 0 && (
            <MoteHaloBadge tone="warning">
              {t("workbuddy:overview.expiring24h", { value: formatCredits(q.expiring24h) })}
            </MoteHaloBadge>
          )}
          {p.checkin?.checkedInToday && <MoteHaloBadge tone="success">{t("workbuddy:overview.checkedInToday")}</MoteHaloBadge>}
        </div>
      </div>
    </div>
  );
};

export const FloatingWorkBuddyBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<WorkBuddyPayload, WorkBuddyQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(p.nickname || account.identity || p.uid, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title={t("workbuddy:overview.refreshingQuota")}
              aria-label={t("workbuddy:overview.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(q?.planBadge)}>{q?.planLabel || t("workbuddy:overview.pendingRefresh")}</MoteHaloBadge>
      </div>
      <div className="flex items-baseline justify-between gap-2">
        <span className="font-mono text-[16px] font-bold tabular-nums">
          {q?.unlimited
            ? t("workbuddy:overview.unlimited")
            : q?.hasTotalLeft
              ? t("workbuddy:overview.creditsValue", { value: formatCredits(q.totalLeft) })
              : "--"}
        </span>
        {q && (q.expiring24h ?? 0) > 0 && (
          <MoteHaloBadge tone="warning">
            {t("workbuddy:overview.expiring24h", { value: formatCredits(q.expiring24h) })}
          </MoteHaloBadge>
        )}
      </div>
    </>
  );
};

export const WorkBuddyAutoGuardSection: React.FC<{
  readonly ctx: PlatformAutoGuardRenderContext<WorkBuddySettings>;
}> = ({ ctx }) => {
  useAppLocale();
  const alertCfg = ctx.settings.alert;
  const creditLeftThreshold = alertCfg?.creditLeftThreshold ?? 50;

  const patchDebounced = (patch: Record<string, unknown>) => {
    if (ctx.onPatchDebounced) {
      ctx.onPatchDebounced(patch);
      return;
    }
    void ctx.onSave({
      ...ctx.settings,
      alert: {
        alertEnabled: true,
        autoSwitchEnabled: false,
        creditLeftThreshold,
        expiryWarningHours: 24,
        scopeMode: "all",
        ...(alertCfg ?? {}),
        ...patch,
      },
    });
  };

  return (
    <div className="flex flex-col gap-1.5" data-testid="wb-autoguard-thresholds">
      <AutoGuardNumberField
        label={t("workbuddy:overview.thresholdLabel")}
        value={creditLeftThreshold}
        min={0}
        max={100000}
        onChange={(v) => patchDebounced({ creditLeftThreshold: v })}
      />
    </div>
  );
};

export const WorkBuddyToolbarExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<
    WorkBuddyPayload,
    WorkBuddyQuota,
    WorkBuddySettings
  >;
}> = ({ ctx }) => {
  useAppLocale();
  const batchBusy = useAIStore((s) => s.batchBusy);
  const performCheckinAll = useAIStore((s) => s.performCheckinAll);
  const cnCount = ctx.snapshot.accounts.filter((a) =>
    isWorkBuddyCN(a.payload?.partition || a.partitionKey, a.payload?.domain),
  ).length;
  if (cnCount === 0) return null;
  return (
    <PlatformCheckinAllButton
      context={{
        busy: batchBusy,
        label: t("workbuddy:overview.checkinAllLabel"),
        testId: "wb-checkin-all-btn",
        onCheckinAll: () =>
          void performCheckinAll("workbuddy", "manual")
            .then((log) =>
              showMoteHaloToast(
                t("workbuddy:overview.checkinAllDone", {
                  success: log.successCount,
                  already: log.alreadyCheckedCount,
                  failed: log.failedCount,
                }),
              ),
            )
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : t("workbuddy:overview.checkinAllFailed"))),
      }}
    />
  );
};

export const WorkBuddyRegionFilterExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<
    WorkBuddyPayload,
    WorkBuddyQuota,
    WorkBuddySettings
  >;
}> = ({ ctx }) => {
  const subTab = useAIStore((s) => s.platformSubTabs.workbuddy ?? "accounts");
  if (subTab !== "accounts") return null;
  const accounts = ctx.snapshot.accounts;
  const cnCount = accounts.filter((a) =>
    isWorkBuddyCN(a.payload?.partition || a.partitionKey, a.payload?.domain),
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

export const WorkBuddyPartitionPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  useAppLocale();
  const cur = ctx.partitionKey === "workbuddy_ai" ? "workbuddy_ai" : "cn";
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        {t("workbuddy:overview.partitionPickerLabel")}
      </span>
      {WORKBUDDY_PARTITION_OPTIONS.map((opt) => {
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

export const WorkBuddyLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<WorkBuddySettings>;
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
          {t("workbuddy:overview.shareSessionsTitle")}
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("workbuddy:overview.shareSessionsDesc")}
        </div>
      </div>
      <MoteHaloSwitch
        checked={Boolean(s.shareSessionsOnSwitch)}
        onChange={(v) => ctx.onChange({ ...s, shareSessionsOnSwitch: v })}
        ariaLabel={t("workbuddy:overview.shareSessionsAria")}
      />
    </div>
  );
};
