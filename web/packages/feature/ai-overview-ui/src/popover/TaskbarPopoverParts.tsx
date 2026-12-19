import React from "react";
import { Check, Loader2, Play, Sparkles } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton } from "@motehalo/core-design-system";
import {
  maskIdentity,
  planBadgeTone,
  type AccountProjection,
  type QuickSwitcherAccountRow,
  type UnifiedRecommendedAccount,
} from "@motehalo/ai-sdk";

export function normalizePopoverAccountKey(key: string | null | undefined): string | null {
  if (!key) return null;
  const idx = key.indexOf(":");
  if (idx <= 0) return null;
  const plat = key.slice(0, idx).trim().toLowerCase();
  const id = key.slice(idx + 1).trim();
  return plat && id ? `${plat}:${id}` : null;
}

function quotaToneColor(pct: number | null): string {
  if (pct === null) return "var(--motehalo-text-secondary)";
  if (pct < 20) return "#DC2626";
  if (pct < 45) return "#D97706";
  return "#059669";
}

export const EmptyFloatingBody: React.FC<{ readonly label: string }> = ({ label }) => (
  <div className="py-3 text-center text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
    {label}
  </div>
);

export const FallbackFloatingProjectionBody: React.FC<{
  readonly projection: AccountProjection;
  readonly privacy: boolean;
  readonly refreshing?: boolean;
}> = ({ projection, privacy, refreshing = false }) => {
  const chips = projection.quotaChips ?? [];
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-[12.5px] font-semibold">
            {maskIdentity(projection.title, privacy)}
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
        {projection.planLabel && (
          <MoteHaloBadge tone={planBadgeTone(projection.planLabel)}>{projection.planLabel}</MoteHaloBadge>
        )}
      </div>
      {chips.length > 0 ? (
        <div className="grid grid-cols-2 gap-1.5">
          {chips.slice(0, 4).map((c, idx) => (
            <div
              key={c.key ?? `${c.label}-${idx}`}
              className="flex flex-col gap-1 rounded-[7px] px-2 py-1.5"
              style={{ backgroundColor: "var(--motehalo-surface-subtle)" }}
              title={c.tooltip}
            >
              <div className="flex items-center justify-between gap-1 text-[10px]">
                <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>{c.label}</span>
                <span className="font-mono font-bold tabular-nums" style={{ color: quotaToneColor(c.percentage) }}>
                  {c.valueText || `${Math.round(c.percentage)}%`}
                </span>
              </div>
              <div className="h-1 w-full overflow-hidden rounded-full" style={{ backgroundColor: "var(--motehalo-border)" }}>
                <div
                  className="h-full rounded-full"
                  style={{ width: `${Math.max(0, Math.min(100, c.percentage))}%`, backgroundColor: quotaToneColor(c.percentage) }}
                />
              </div>
              {c.resetHint && (
                <div className="truncate font-mono text-[9px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {c.resetHint}
                </div>
              )}
            </div>
          ))}
        </div>
      ) : (
        <div className="font-mono text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
          {projection.primaryMetric || "待刷新"}
        </div>
      )}
    </div>
  );
};

export const PopoverRecommendedSection: React.FC<{
  readonly recInfo: UnifiedRecommendedAccount | null;
  readonly totalCount: number;
  readonly filterScoped: boolean;
  readonly emptyHint: string;
  readonly switchingRec: boolean;
  readonly onSwitch: (accountId: string) => void;
}> = ({ recInfo, totalCount, filterScoped, emptyHint, switchingRec, onSwitch }) => {
  if (recInfo) {
    return (
      <div
        data-testid="popover-recommended-card"
        className="flex items-center justify-between gap-2 rounded-[10px] px-2.5 py-2"
        style={{ backgroundColor: "var(--motehalo-accent-soft)", border: "1px solid var(--motehalo-accent-ring, var(--motehalo-accent))" }}
      >
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5 text-[10px] font-semibold" style={{ color: "var(--motehalo-accent)" }}>
            <Sparkles size={10} />
            <span>推荐切换</span>
            {filterScoped && (
              <span className="rounded px-1 py-[1px] text-[9px] font-medium" style={{ backgroundColor: "var(--motehalo-surface)", color: "var(--motehalo-accent)" }}>
                按筛选范围
              </span>
            )}
          </div>
          <div className="mt-0.5 flex items-center gap-1.5">
            <span className="truncate text-[11.5px] font-semibold">{recInfo.label}</span>
            {recInfo.tier && <MoteHaloBadge tone={planBadgeTone(recInfo.tier)}>{recInfo.tier}</MoteHaloBadge>}
          </div>
          <div className="truncate font-mono text-[10px]" style={{ color: "var(--motehalo-text-secondary)" }}>{recInfo.reason}</div>
        </div>
        <MoteHaloButton
          size="sm"
          variant="primary"
          data-testid="popover-switch-recommended"
          disabled={switchingRec}
          icon={switchingRec ? <Loader2 size={11} className="animate-spin" /> : <Play size={10} />}
          onClick={() => onSwitch(recInfo.id)}
        >
          切号
        </MoteHaloButton>
      </div>
    );
  }
  if (totalCount > 0) {
    return (
      <div
        data-testid="popover-recommended-empty"
        className="rounded-[10px] px-2.5 py-1.5 text-center text-[10.5px]"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px dashed var(--motehalo-border)", color: "var(--motehalo-text-tertiary)" }}
      >
        {emptyHint}
      </div>
    );
  }
  return null;
};

export const PopoverAccountRowsSection: React.FC<{
  readonly effectivePlatform: string;
  readonly accountRows: readonly QuickSwitcherAccountRow[];
  readonly filterScoped: boolean;
  readonly busySwitchKey: string | null;
  readonly activeRefreshKey: string | null;
  readonly onSwitch: (accountId: string) => void;
}> = ({ effectivePlatform, accountRows, filterScoped, busySwitchKey, activeRefreshKey, onSwitch }) => (
  <div className="flex flex-col gap-1">
    <div className="flex items-center justify-between px-0.5 text-[10.5px] font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
      <span className="inline-flex items-center gap-1">
        <span>点击账号立即切换</span>
        {filterScoped && (
          <span className="rounded px-1 py-[0.5px] text-[9.5px]" style={{ backgroundColor: "var(--motehalo-accent-soft)", color: "var(--motehalo-accent)" }}>
            已筛选
          </span>
        )}
      </span>
      <span className="font-mono tabular-nums">{accountRows.length} 个</span>
    </div>
    {accountRows.length === 0 ? (
      <div className="rounded-[9px] py-4 text-center text-[11px]" style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}>
        {filterScoped ? "当前筛选范围内暂无匹配账号" : "尚未添加该平台账号"}
      </div>
    ) : (
      accountRows.map((row) => {
        const rowKey = normalizePopoverAccountKey(`${effectivePlatform}:${row.id}`);
        const busy = busySwitchKey === `${effectivePlatform}:${row.id}`;
        const rowRefreshing = Boolean(rowKey && activeRefreshKey === rowKey);
        return (
          <button
            key={row.id}
            type="button"
            data-testid={`popover-account-${row.id}`}
            aria-busy={rowRefreshing || busy || undefined}
            disabled={busy || row.active}
            onClick={() => onSwitch(row.id)}
            className="flex w-full items-center justify-between gap-2 rounded-[9px] px-2.5 py-2 text-left cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)] disabled:cursor-default"
            style={{
              backgroundColor: row.active ? "var(--motehalo-surface-subtle)" : "transparent",
              border: row.active ? "1px solid var(--motehalo-border)" : "1px solid transparent",
            }}
          >
            <div className="flex min-w-0 flex-1 items-center gap-2">
              <span
                className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-full"
                style={{
                  backgroundColor: row.active ? "rgba(16,185,129,0.16)" : "var(--motehalo-surface-subtle)",
                  color: row.active ? "#059669" : "var(--motehalo-text-tertiary)",
                }}
              >
                {busy ? <Loader2 size={10} className="animate-spin" /> : row.active ? <Check size={10} strokeWidth={2.8} /> : <Play size={8} />}
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate text-[11.5px] font-medium">{row.label}</span>
                  {row.plan && <MoteHaloBadge tone={planBadgeTone(row.plan)}>{row.plan}</MoteHaloBadge>}
                  {rowRefreshing && (
                    <span role="status" title="正在刷新配额" aria-label="正在刷新配额" data-testid={`popover-account-refreshing-${row.id}`} className="inline-flex shrink-0 items-center">
                      <Loader2 size={11} className="animate-spin" style={{ color: "var(--motehalo-accent)" }} />
                    </span>
                  )}
                </div>
              </div>
            </div>
            <span className="shrink-0 font-mono text-[10.5px] font-semibold tabular-nums" style={{ color: quotaToneColor(row.pct) }}>
              {row.quotaSummary}
            </span>
          </button>
        );
      })
    )}
  </div>
);
