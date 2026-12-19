import React from "react";
import { Loader2 } from "lucide-react";
import { MoteHaloBadge, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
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
        <MoteHaloBadge tone={planBadgeTone(q?.planBadge)}>{q?.planLabel || "待刷新"}</MoteHaloBadge>
      </div>
      <div className="flex items-baseline justify-between gap-2">
        <span
          className="font-mono text-[18px] font-bold tabular-nums"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {q?.unlimited ? "无限制" : q?.hasTotalLeft ? formatCredits(q.totalLeft) : "--"}
          {!q?.unlimited && q?.hasTotalLeft && (
            <span
              className="ml-1 text-[11px] font-normal"
              style={{ color: "var(--motehalo-text-tertiary)" }}
            >
              积分
            </span>
          )}
        </span>
        <div className="flex items-center gap-1.5">
          {q && (q.expiring24h ?? 0) > 0 && (
            <MoteHaloBadge tone="warning">24h到期 {formatCredits(q.expiring24h)}</MoteHaloBadge>
          )}
          {p.checkin?.checkedInToday && <MoteHaloBadge tone="success">今日已签</MoteHaloBadge>}
        </div>
      </div>
    </div>
  );
};

export const FloatingWorkBuddyBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<WorkBuddyPayload, WorkBuddyQuota>;
}> = ({ ctx }) => {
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
              title="正在刷新配额"
              aria-label="正在刷新配额"
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(q?.planBadge)}>{q?.planLabel || "待刷新"}</MoteHaloBadge>
      </div>
      <div className="flex items-baseline justify-between gap-2">
        <span className="font-mono text-[16px] font-bold tabular-nums">
          {q?.unlimited ? "无限制" : q?.hasTotalLeft ? `${formatCredits(q.totalLeft)} 积分` : "--"}
        </span>
        {q && (q.expiring24h ?? 0) > 0 && (
          <MoteHaloBadge tone="warning">24h到期 {formatCredits(q.expiring24h)}</MoteHaloBadge>
        )}
      </div>
    </>
  );
};

export const WorkBuddyAutoGuardSection: React.FC<{
  readonly ctx: PlatformAutoGuardRenderContext<WorkBuddySettings>;
}> = ({ ctx }) => {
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
        label="剩余积分触发阈值（自动按国内/国际版严格隔离）"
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
        label: "一键签到",
        testId: "wb-checkin-all-btn",
        onCheckinAll: () =>
          void performCheckinAll("workbuddy", "manual")
            .then((log) =>
              showMoteHaloToast(
                `WorkBuddy 批量签到完成：新签 ${log.successCount} · 已签 ${log.alreadyCheckedCount} · 失败 ${log.failedCount}`,
              ),
            )
            .catch((e) => showMoteHaloToast(e instanceof Error ? e.message : "批量签到失败")),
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
  const cur = ctx.partitionKey === "workbuddy_ai" ? "workbuddy_ai" : "cn";
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        WorkBuddy 版本（国内 / 国际隔离）：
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

export const WorkBuddyLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<WorkBuddySettings>;
}> = ({ ctx }) => {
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
          切号时共享本地历史会话
        </div>
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          切号前自动备份并迁移本地 workbuddy.db 会话索引、置顶任务与历史正文至新账号
        </div>
      </div>
      <MoteHaloSwitch
        checked={Boolean(s.shareSessionsOnSwitch)}
        onChange={(v) => ctx.onChange({ ...s, shareSessionsOnSwitch: v })}
        ariaLabel="WorkBuddy 切号时共享本地历史会话"
      />
    </div>
  );
};
