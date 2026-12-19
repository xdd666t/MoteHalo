import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloProgressBar, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import {
  formatLiveQuotaTooltip,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  useAIStore,
  type PlatformOverviewBodyContext,
  type PlatformSettingsRenderContext,
  type PlatformToolbarRenderContext,
} from "@motehalo/ai-sdk";
import { AntigravityCliFloatingCard } from "./cli/AntigravityCliFloatingCard";
import { formatAntigravityTier, getEffectiveAntigravityQuota } from "./antigravityHelpers";
import type {
  AntigravityPayload,
  AntigravityQuota,
  AntigravitySettings,
} from "./types";

const MiniQuotaCell: React.FC<{
  readonly label: string;
  readonly pct: number;
  readonly hint: string;
  readonly tooltip?: string;
  readonly compact?: boolean;
}> = ({ label, pct, hint, tooltip, compact = false }) => {
  const tone = quotaTone(pct);
  const color =
    tone === "danger"
      ? "var(--motehalo-danger)"
      : tone === "warning"
        ? "var(--motehalo-warning)"
        : "var(--motehalo-text-primary)";
  return (
    <div
      title={tooltip}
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

export const ActiveAntigravitySummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<AntigravityPayload, AntigravityQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs } = ctx;
  const tier = formatAntigravityTier(account.quota?.subscriptionTier);
  const eff = getEffectiveAntigravityQuota(account.quota?.buckets, nowMs, {
    isForbidden: account.quota?.isForbidden,
  });

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span
          className="truncate text-[13px] font-semibold"
          style={{ color: "var(--motehalo-text-primary)" }}
        >
          {maskIdentity(account.identity || account.displayName, privacyMode)}
        </span>
        <MoteHaloBadge tone={planBadgeTone(tier)}>{tier}</MoteHaloBadge>
      </div>
      {eff.buckets.length > 0 ? (
        <div className="grid grid-cols-2 gap-2">
          {eff.buckets.slice(0, 4).map(({ bucket, effective }) => (
            <MiniQuotaCell
              key={bucket.key}
              label={bucket.label}
              pct={effective.percentage}
              hint={effective.resetLabel}
              tooltip={formatLiveQuotaTooltip(effective.live)}
            />
          ))}
        </div>
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {account.quota?.isForbidden ? "账号受限，需验证" : "尚未拉取模型配额"}
        </div>
      )}
    </div>
  );
};

export const FloatingAntigravityBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<AntigravityPayload, AntigravityQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const eff = getEffectiveAntigravityQuota(account.quota?.buckets, nowMs, {
    isForbidden: account.quota?.isForbidden,
  });
  const tier = formatAntigravityTier(account.quota?.subscriptionTier);

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(account.identity || account.displayName, privacyMode)}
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
        <MoteHaloBadge tone={planBadgeTone(tier)}>{tier}</MoteHaloBadge>
      </div>
      {eff.buckets.length > 0 ? (
        <div className="grid grid-cols-2 gap-1.5">
          {eff.buckets.slice(0, 4).map(({ bucket, effective }) => (
            <MiniQuotaCell
              key={bucket.key}
              label={bucket.label}
              pct={effective.percentage}
              hint={effective.resetLabel}
              tooltip={formatLiveQuotaTooltip(effective.live)}
              compact
            />
          ))}
        </div>
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          待刷新模型配额
        </div>
      )}
    </>
  );
};

export const AntigravityLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<AntigravitySettings>;
}> = ({ ctx }) => {
  const s = ctx.settings ?? {};
  return (
    <div
      className="flex flex-col gap-2.5 rounded-[12px] p-3.5"
      style={{
        backgroundColor: "var(--motehalo-surface-subtle)",
        border: "1px solid var(--motehalo-border)",
      }}
    >
      <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
        Antigravity 三端同步（Desktop + IDE + CLI）
      </div>
      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            同步写入 IDE `state.vscdb`
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            使用 SQLite BEGIN IMMEDIATE 排他事务原子更新 Antigravity IDE
          </div>
        </div>
        <MoteHaloSwitch
          checked={s.syncIde !== false}
          onChange={(v) => ctx.onChange({ ...s, syncIde: v })}
          ariaLabel="同步写入 Antigravity IDE"
        />
      </div>
      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            同步写入 agy CLI 会话文件
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            若已初始化 ~/.gemini/antigravity-cli，切号时同步刷新令牌
          </div>
        </div>
        <MoteHaloSwitch
          checked={s.syncCli !== false}
          onChange={(v) => ctx.onChange({ ...s, syncCli: v })}
          ariaLabel="同步写入 agy CLI"
        />
      </div>
      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            切号时清理外部 IDE 的 Antigravity ACP/CLI 进程
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            仅结束共享全局凭据的 ACP/CLI 子进程（如 Android Studio ACP，不关闭宿主 IDE），防止旧账号定时刷新回弹
          </div>
        </div>
        <MoteHaloSwitch
          checked={s.stopExternalAcp !== false}
          onChange={(v) => ctx.onChange({ ...s, stopExternalAcp: v })}
          ariaLabel="切号时清理外部 ACP/CLI 进程"
        />
      </div>
    </div>
  );
};

export const AntigravityFloatingHost: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<
    AntigravityPayload,
    AntigravityQuota,
    AntigravitySettings
  >;
}> = ({ ctx }) => {
  const env = useAppEnvironment();
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const refreshAccount = useAIStore((s) => s.refreshAccount);
  const refreshAll = useAIStore((s) => s.refreshAll);

  return (
    <AntigravityCliFloatingCard
      visible
      onPickManualPath={async () => {
        const res = await env.backend
          .call("host.pickFile", { title: "选择 Antigravity CLI (agy) 可执行文件" })
          .catch(() => null);
        return res?.path ?? null;
      }}
      onSaveManualPath={async (exePath) => {
        const cur = ctx.snapshot.globalSettings;
        await updateGlobalSettings({
          ...cur,
          customClientPaths: {
            ...(cur.customClientPaths ?? {}),
            antigravity_cli: exePath,
          },
        });
      }}
      onCopyText={async (text, label) => {
        await env.backend
          .call("host.writeClipboard", { text })
          .then(() => showMoteHaloToast(`已复制${label}`))
          .catch(() => showMoteHaloToast("复制失败"));
      }}
      onRefreshAfterInstall={async () => {
        const activeId = ctx.snapshot.activeAccountId;
        if (activeId) {
          await refreshAccount("antigravity", activeId, true);
        } else {
          await refreshAll("antigravity");
        }
      }}
    />
  );
};
