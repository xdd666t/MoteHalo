import "./locales/zh-CN";
import React from "react";
import { Clock, Loader2 } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloProgressBar, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
        className={`flex items-center gap-0.5 truncate font-sans tabular-nums ${compact ? "text-[10px] leading-[14px]" : "text-[10.5px] leading-[15px]"}`}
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
  useAppLocale();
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
          {t(account.quota?.isForbidden ? "antigravity:overview.accountRestricted" : "antigravity:overview.noQuota")}
        </div>
      )}
    </div>
  );
};

export const FloatingAntigravityBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<AntigravityPayload, AntigravityQuota>;
}> = ({ ctx }) => {
  useAppLocale();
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
              title={t("antigravity:overview.refreshingQuota")}
              aria-label={t("antigravity:overview.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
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
          {t("antigravity:overview.pendingQuota")}
        </div>
      )}
    </>
  );
};

export const AntigravityLinkageSection: React.FC<{
  readonly ctx: PlatformSettingsRenderContext<AntigravitySettings>;
}> = ({ ctx }) => {
  useAppLocale();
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
        {t("antigravity:overview.linkageTitle")}
      </div>
      <div className="flex items-center justify-between gap-3">
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("antigravity:overview.syncIdeTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("antigravity:overview.syncIdeDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={s.syncIde !== false}
          onChange={(v) => ctx.onChange({ ...s, syncIde: v })}
          ariaLabel={t("antigravity:overview.syncIdeAria")}
        />
      </div>
      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("antigravity:overview.syncCliTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("antigravity:overview.syncCliDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={s.syncCli !== false}
          onChange={(v) => ctx.onChange({ ...s, syncCli: v })}
          ariaLabel={t("antigravity:overview.syncCliAria")}
        />
      </div>
      <div
        className="flex items-center justify-between gap-3 pt-2"
        style={{ borderTop: "1px solid var(--motehalo-border)" }}
      >
        <div>
          <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
            {t("antigravity:overview.stopAcpTitle")}
          </div>
          <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {t("antigravity:overview.stopAcpDesc")}
          </div>
        </div>
        <MoteHaloSwitch
          checked={s.stopExternalAcp !== false}
          onChange={(v) => ctx.onChange({ ...s, stopExternalAcp: v })}
          ariaLabel={t("antigravity:overview.stopAcpAria")}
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
  useAppLocale();
  const env = useAppEnvironment();
  const updateGlobalSettings = useAIStore((s) => s.updateGlobalSettings);
  const refreshAccount = useAIStore((s) => s.refreshAccount);
  const refreshAll = useAIStore((s) => s.refreshAll);

  return (
    <AntigravityCliFloatingCard
      visible
      onPickManualPath={async () => {
        const res = await env.backend
          .call("host.pickFile", { title: t("antigravity:overview.pickAgyTitle") })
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
          .then(() => showMoteHaloToast(t("antigravity:overview.copiedLabel", { label })))
          .catch(() => showMoteHaloToast(t("antigravity:overview.copyFailed")));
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
