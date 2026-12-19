import React, { useState } from "react";
import { Clock, KeyRound, Loader2 } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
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
  ZCODE_PARTITION_OPTIONS,
  formatZCodeProviderLabel,
  isZCodeZai,
  type ZCodePayload,
  type ZCodeQuota,
  type ZCodeSettings,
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
        className={`flex items-center gap-0.5 truncate font-mono ${compact ? "text-[9px]" : "text-[10px]"}`}
        style={{ color: "var(--motehalo-text-tertiary)" }}
      >
        <Clock size={compact ? 8 : 9} className="shrink-0 opacity-75" />
        <span className="truncate">{hint}</span>
      </div>
    </div>
  );
};

export const ActiveZCodeSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<ZCodePayload, ZCodeQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? { provider: account.partitionKey || "bigmodel" };
  const q = account.quota;
  const isApiKey = p.authMode === "api_key";
  const provLabel = formatZCodeProviderLabel(p.provider || account.partitionKey);
  const plan = isApiKey ? "API KEY" : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint = q?.resetAt && q.resetAt * 1000 > nowMs ? `${formatRemainingDuration(q.resetAt * 1000, nowMs)}后重置` : "正常";

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {maskIdentity(p.displayName || p.email || account.identity, privacyMode)}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          <MoteHaloBadge tone="neutral">{provLabel}</MoteHaloBadge>
          <MoteHaloBadge tone={isApiKey ? "neutral" : planBadgeTone(plan)}>{plan}</MoteHaloBadge>
        </div>
      </div>
      {isApiKey ? (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {provLabel} API Key 配置模式
        </div>
      ) : q?.hasUsage ? (
        <MiniCell label="配额余额" pct={q.remainingPercent} hint={hint} />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          尚未拉取配额，点击右上角刷新
        </div>
      )}
    </div>
  );
};

export const FloatingZCodeBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<ZCodePayload, ZCodeQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? { provider: account.partitionKey || "bigmodel" };
  const q = account.quota;
  const isApiKey = p.authMode === "api_key";
  const provLabel = formatZCodeProviderLabel(p.provider || account.partitionKey);
  const plan = isApiKey ? "API KEY" : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint = q?.resetAt && q.resetAt * 1000 > nowMs ? `${formatRemainingDuration(q.resetAt * 1000, nowMs)}后重置` : "正常";

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(p.displayName || p.email || account.identity, privacyMode)}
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
        <MoteHaloBadge tone={isApiKey ? "neutral" : planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {isApiKey ? (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {provLabel} API Key
        </div>
      ) : q?.hasUsage ? (
        <MiniCell label={provLabel} pct={q.remainingPercent} hint={hint} compact />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          待刷新配额
        </div>
      )}
    </>
  );
};

export const ZCodeProviderFilterExtra: React.FC<{
  readonly ctx: PlatformToolbarRenderContext<ZCodePayload, ZCodeQuota, ZCodeSettings>;
}> = ({ ctx }) => {
  const subTab = useAIStore((s) => s.platformSubTabs.zcode ?? "accounts");
  if (subTab !== "accounts") return null;
  const accounts = ctx.snapshot.accounts;
  const zaiCount = accounts.filter((a) => isZCodeZai(a.payload?.provider || a.partitionKey)).length;
  const bmCount = accounts.length - zaiCount;
  const cur = ctx.partitionKey === "bigmodel" || ctx.partitionKey === "zai" ? ctx.partitionKey : "all";
  const items = [
    { value: "all", label: `全部 (${accounts.length})` },
    { value: "bigmodel", label: `BigModel (${bmCount})` },
    { value: "zai", label: `Z.ai (${zaiCount})` },
  ];

  return (
    <div
      className="inline-flex items-center rounded-[9px] p-0.5 text-[11px]"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      {items.map((it) => {
        const active = cur === it.value;
        return (
          <button
            key={it.value}
            type="button"
            onClick={() => ctx.onChangePartitionKey?.(it.value)}
            className="rounded-[7px] px-2.5 py-1 font-medium transition-colors cursor-pointer"
            style={{
              backgroundColor: active ? "var(--motehalo-surface)" : "transparent",
              color: active ? "var(--motehalo-text-primary)" : "var(--motehalo-text-secondary)",
            }}
          >
            {it.label}
          </button>
        );
      })}
    </div>
  );
};

export const ZCodePartitionPickerExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  const active = ctx.partitionKey || "bigmodel";
  return (
    <div className="flex flex-col gap-1.5">
      <div className="text-[11px] font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
        目标分区（BigModel 国内 / Z.ai 国际）
      </div>
      <div className="grid grid-cols-2 gap-2">
        {ZCODE_PARTITION_OPTIONS.map((opt) => {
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

export const ZCodeAuthExtras: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  const { backend } = useAppEnvironment();
  const provider = ctx.partitionKey || "bigmodel";
  // @ephemeral-state: 敏感 API Key 输入草稿，严禁持久化
  const [apiKey, setApiKey] = useState("");
  // @ephemeral-state: 账号备注标签草稿
  const [label, setLabel] = useState("");
  // @ephemeral-state: 提交按钮加载瞬态
  const [submitting, setSubmitting] = useState(false);

  const handleAddKey = async () => {
    if (!apiKey.trim()) {
      showMoteHaloToast("请填写 ZCode API Key", { tone: "warning" });
      return;
    }
    setSubmitting(true);
    try {
      await backend.call("zcode.addApiKey", {
        apiKey: apiKey.trim(),
        provider,
        label: label.trim() || undefined,
      });
      setApiKey("");
      setLabel("");
      showMoteHaloToast(`已添加 ${formatZCodeProviderLabel(provider)} API Key 账号`, { tone: "success" });
      ctx.onDone();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "添加 API Key 失败", { tone: "error" });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex flex-col gap-3">
      <ZCodePartitionPickerExtra ctx={ctx} />
      <div
        className="flex flex-col gap-2 rounded-[10px] p-3"
        style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
      >
        <div className="flex items-center gap-1.5 text-xs font-semibold">
          <KeyRound size={13} />
          <span>或直接托管 {formatZCodeProviderLabel(provider)} API Key</span>
        </div>
        <MoteHaloInput
          type="password"
          value={apiKey}
          onChange={(e) => setApiKey(e.target.value)}
          placeholder="输入 BigModel 或 Z.ai API Key"
        />
        <MoteHaloInput
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          placeholder="可选：显示名称（默认自动取末四位）"
        />
        <div className="flex justify-end">
          <MoteHaloButton size="sm" variant="secondary" disabled={submitting} onClick={() => void handleAddKey()}>
            {submitting ? "保存中..." : "保存 API Key 账号"}
          </MoteHaloButton>
        </div>
      </div>
    </div>
  );
};
