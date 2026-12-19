import React, { useState } from "react";
import { Clock, KeyRound, Loader2 } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import {
  formatRemainingDuration,
  maskIdentity,
  planBadgeTone,
  quotaTone,
  type PlatformImportTabExtraContext,
  type PlatformOverviewBodyContext,
} from "@motehalo/ai-sdk";
import type { GrokPayload, GrokQuota } from "./types";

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

export const ActiveGrokSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<GrokPayload, GrokQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isApiKey = p.authMode === "api_key";
  const plan = isApiKey ? "API KEY" : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.periodEndMs && q.periodEndMs > nowMs ? `${formatRemainingDuration(q.periodEndMs, nowMs)}后重置` : "正常";

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {maskIdentity(account.displayName || p.email || account.identity, privacyMode)}
        </span>
        <MoteHaloBadge tone={isApiKey ? "neutral" : planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {isApiKey ? (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {p.apiModel ? `第三方模型：${p.apiModel}` : "xAI API Key 环境变量注入模式"}
        </div>
      ) : q?.hasUsage ? (
        <MiniCell label="周期额度" pct={q.remainingPercent} hint={hint} />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          尚未拉取配额，点击右上角刷新
        </div>
      )}
    </div>
  );
};

export const FloatingGrokBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<GrokPayload, GrokQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isApiKey = p.authMode === "api_key";
  const plan = isApiKey ? "API KEY" : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.periodEndMs && q.periodEndMs > nowMs ? `${formatRemainingDuration(q.periodEndMs, nowMs)}后重置` : "正常";

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(account.displayName || p.email || account.identity, privacyMode)}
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
          API Key 模式
        </div>
      ) : q?.hasUsage ? (
        <MiniCell label="额度" pct={q.remainingPercent} hint={hint} compact />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          待刷新配额
        </div>
      )}
    </>
  );
};

export const GrokApiKeyExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  const { backend } = useAppEnvironment();
  // @ephemeral-state: 敏感 API Key 输入草稿，严禁持久化
  const [apiKey, setApiKey] = useState("");
  // @ephemeral-state: 第三方兼容端点表单临时草稿
  const [apiBaseUrl, setApiBaseUrl] = useState("");
  // @ephemeral-state: 第三方模型 ID 表单临时草稿
  const [apiModel, setApiModel] = useState("");
  // @ephemeral-state: 显示标签临时草稿
  const [label, setLabel] = useState("");
  // @ephemeral-state: 提交按钮瞬态
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async () => {
    if (!apiKey.trim()) {
      showMoteHaloToast("请填写 xAI 或兼容 API Key", { tone: "warning" });
      return;
    }
    setSubmitting(true);
    try {
      await backend.call("grok.addApiKey", {
        apiKey: apiKey.trim(),
        apiBaseUrl: apiBaseUrl.trim() || undefined,
        apiModel: apiModel.trim() || undefined,
        label: label.trim() || undefined,
      });
      setApiKey("");
      showMoteHaloToast("Grok API Key 账号已加密保存", { tone: "success" });
      ctx.onDone();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "添加 Grok API Key 失败", { tone: "error" });
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="flex flex-col gap-2 rounded-[10px] p-3"
      style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
    >
      <div className="flex items-center gap-1.5 text-xs font-semibold">
        <KeyRound size={13} style={{ color: "var(--motehalo-accent)" }} />
        <span>添加 xAI API Key / 第三方 OpenAI 兼容模型</span>
      </div>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <MoteHaloInput
          type="password"
          value={apiKey}
          onChange={(e) => setApiKey(e.target.value)}
          placeholder="API Key（必填，加密存储）"
          disabled={submitting}
        />
        <MoteHaloInput
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          placeholder="备注名（可选）"
          disabled={submitting}
        />
        <MoteHaloInput
          value={apiBaseUrl}
          onChange={(e) => setApiBaseUrl(e.target.value)}
          placeholder="第三方 Base URL（留空走官方 xAI）"
          disabled={submitting}
        />
        <MoteHaloInput
          value={apiModel}
          onChange={(e) => setApiModel(e.target.value)}
          placeholder="第三方模型 ID（配合 Base URL 使用）"
          disabled={submitting}
        />
      </div>
      <div className="flex justify-end">
        <MoteHaloButton size="sm" variant="primary" disabled={submitting} onClick={() => void handleSubmit()}>
          {submitting ? "保存中..." : "添加 API Key 账号"}
        </MoteHaloButton>
      </div>
    </div>
  );
};
