import "./locales/zh-CN";
import React, { useState } from "react";
import { Clock, KeyRound, Loader2 } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloInput, MoteHaloProgressBar, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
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
        className={`flex items-center gap-0.5 truncate font-sans tabular-nums ${compact ? "text-[10px] leading-[14px]" : "text-[10.5px] leading-[15px]"}`}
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
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isApiKey = p.authMode === "api_key";
  const plan = isApiKey ? "API KEY" : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.periodEndMs && q.periodEndMs > nowMs
      ? t("grok:common.resetIn", { wait: formatRemainingDuration(q.periodEndMs, nowMs) })
      : t("grok:common.normal");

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
          {p.apiModel ? t("grok:overview.customModel", { model: p.apiModel }) : t("grok:overview.apiKeyModeDesc")}
        </div>
      ) : q?.hasUsage ? (
        <MiniCell label={t("grok:overview.cycleQuota")} pct={q.remainingPercent} hint={hint} />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("grok:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingGrokBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<GrokPayload, GrokQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const isApiKey = p.authMode === "api_key";
  const plan = isApiKey ? "API KEY" : (account.projection?.planLabel || q?.plan || p.planType || "FREE").toUpperCase();
  const hint =
    q?.periodEndMs && q.periodEndMs > nowMs
      ? t("grok:common.resetIn", { wait: formatRemainingDuration(q.periodEndMs, nowMs) })
      : t("grok:common.normal");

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
              title={t("grok:common.refreshingQuota")}
              aria-label={t("grok:common.refreshingQuota")}
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent-text)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={isApiKey ? "neutral" : planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {isApiKey ? (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("grok:overview.apiKeyModeShort")}
        </div>
      ) : q?.hasUsage ? (
        <MiniCell label={t("grok:plugin.chipQuota")} pct={q.remainingPercent} hint={hint} compact />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("grok:common.pendingRefreshQuota")}
        </div>
      )}
    </>
  );
};

export const GrokApiKeyExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  useAppLocale();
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
      showMoteHaloToast(t("grok:overview.apiKeyRequired"), { tone: "warning" });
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
      showMoteHaloToast(t("grok:overview.apiKeySaved"), { tone: "success" });
      ctx.onDone();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("grok:overview.apiKeyAddFailed"), { tone: "error" });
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
        <KeyRound size={13} style={{ color: "var(--motehalo-accent-text)" }} />
        <span>{t("grok:overview.addHeading")}</span>
      </div>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <MoteHaloInput
          type="password"
          value={apiKey}
          onChange={(e) => setApiKey(e.target.value)}
          placeholder={t("grok:overview.apiKeyPlaceholder")}
          disabled={submitting}
        />
        <MoteHaloInput
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          placeholder={t("grok:overview.labelPlaceholder")}
          disabled={submitting}
        />
        <MoteHaloInput
          value={apiBaseUrl}
          onChange={(e) => setApiBaseUrl(e.target.value)}
          placeholder={t("grok:overview.baseUrlPlaceholder")}
          disabled={submitting}
        />
        <MoteHaloInput
          value={apiModel}
          onChange={(e) => setApiModel(e.target.value)}
          placeholder={t("grok:overview.modelPlaceholder")}
          disabled={submitting}
        />
      </div>
      <div className="flex justify-end">
        <MoteHaloButton size="sm" variant="primary" disabled={submitting} onClick={() => void handleSubmit()}>
          {submitting ? t("grok:overview.saving") : t("grok:overview.addBtn")}
        </MoteHaloButton>
      </div>
    </div>
  );
};
