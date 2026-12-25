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
import type { WindsurfPayload, WindsurfQuota } from "./types";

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

export const ActiveWindsurfSummary: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<WindsurfPayload, WindsurfQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("windsurf:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })
      : t("windsurf:common.normal");

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[13px] font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          {maskIdentity(account.identity || p.email || p.name, privacyMode)}
        </span>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniCell label="Prompt" pct={q.isUnlimited ? 100 : q.remainingPercent} hint={hint} />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("windsurf:overview.noQuotaHint")}
        </div>
      )}
    </div>
  );
};

export const FloatingWindsurfBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<WindsurfPayload, WindsurfQuota>;
}> = ({ ctx }) => {
  useAppLocale();
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs
      ? t("windsurf:common.resetIn", { wait: formatRemainingDuration(q.resetAtMs, nowMs) })
      : t("windsurf:common.normal");

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-xs font-semibold">
            {maskIdentity(account.identity || p.email || p.name, privacyMode)}
          </span>
          {refreshing && (
            <span
              role="status"
              title={t("windsurf:common.refreshingQuota")}
              aria-label={t("windsurf:common.refreshingQuota")}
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
        <MiniCell label="Prompt" pct={q.isUnlimited ? 100 : q.remainingPercent} hint={hint} compact />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("windsurf:common.pendingRefreshQuota")}
        </div>
      )}
    </>
  );
};

export const WindsurfPasswordLoginExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  useAppLocale();
  const { backend } = useAppEnvironment();
  // @ephemeral-state: 敏感登录表单草稿，严禁持久化
  const [email, setEmail] = useState("");
  // @ephemeral-state: 敏感登录密码输入，严禁持久化
  const [password, setPassword] = useState("");
  // @ephemeral-state: 登录按钮提交中瞬态
  const [submitting, setSubmitting] = useState(false);

  const handleLogin = async () => {
    if (!email.trim() || !password) {
      showMoteHaloToast(t("windsurf:passwordLogin.missingFields"), { tone: "warning" });
      return;
    }
    setSubmitting(true);
    try {
      await backend.call("windsurf.loginPassword", { email: email.trim(), password });
      setPassword("");
      showMoteHaloToast(t("windsurf:passwordLogin.success"), { tone: "success" });
      ctx.onDone();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("windsurf:passwordLogin.failed"), { tone: "error" });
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
        <span>{t("windsurf:passwordLogin.title")}</span>
      </div>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <MoteHaloInput
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          placeholder={t("windsurf:passwordLogin.emailPlaceholder")}
          disabled={submitting}
        />
        <MoteHaloInput
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder={t("windsurf:passwordLogin.passwordPlaceholder")}
          disabled={submitting}
        />
      </div>
      <div className="flex justify-end">
        <MoteHaloButton size="sm" variant="primary" disabled={submitting} onClick={() => void handleLogin()}>
          {submitting ? t("windsurf:passwordLogin.submitting") : t("windsurf:passwordLogin.submit")}
        </MoteHaloButton>
      </div>
    </div>
  );
};
