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
        className={`flex items-center gap-0.5 truncate font-mono ${compact ? "text-[9px]" : "text-[10px]"}`}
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
  const { account, privacyMode, nowMs } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs ? `${formatRemainingDuration(q.resetAtMs, nowMs)}后重置` : "正常";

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
          尚未拉取配额，点击右上角刷新
        </div>
      )}
    </div>
  );
};

export const FloatingWindsurfBody: React.FC<{
  readonly ctx: PlatformOverviewBodyContext<WindsurfPayload, WindsurfQuota>;
}> = ({ ctx }) => {
  const { account, privacyMode, nowMs, refreshing } = ctx;
  const p = account.payload ?? {};
  const q = account.quota;
  const plan = (account.projection?.planLabel || q?.planName || p.planName || "FREE").toUpperCase();
  const hint =
    q?.resetAtMs && q.resetAtMs > nowMs ? `${formatRemainingDuration(q.resetAtMs, nowMs)}后重置` : "正常";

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
              title="正在刷新配额"
              aria-label="正在刷新配额"
              data-testid="popover-active-refresh-spinner"
              className="inline-flex shrink-0 items-center"
            >
              <Loader2 size={12} className="animate-spin" style={{ color: "var(--motehalo-accent)" }} />
            </span>
          )}
        </div>
        <MoteHaloBadge tone={planBadgeTone(plan)}>{plan}</MoteHaloBadge>
      </div>
      {q?.hasUsage || q?.isUnlimited ? (
        <MiniCell label="Prompt" pct={q.isUnlimited ? 100 : q.remainingPercent} hint={hint} compact />
      ) : (
        <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          待刷新配额
        </div>
      )}
    </>
  );
};

export const WindsurfPasswordLoginExtra: React.FC<{
  readonly ctx: PlatformImportTabExtraContext;
}> = ({ ctx }) => {
  const { backend } = useAppEnvironment();
  // @ephemeral-state: 敏感登录表单草稿，严禁持久化
  const [email, setEmail] = useState("");
  // @ephemeral-state: 敏感登录密码输入，严禁持久化
  const [password, setPassword] = useState("");
  // @ephemeral-state: 登录按钮提交中瞬态
  const [submitting, setSubmitting] = useState(false);

  const handleLogin = async () => {
    if (!email.trim() || !password) {
      showMoteHaloToast("请填写 Windsurf / Devin 邮箱和密码", { tone: "warning" });
      return;
    }
    setSubmitting(true);
    try {
      await backend.call("windsurf.loginPassword", { email: email.trim(), password });
      setPassword("");
      showMoteHaloToast("Devin Auth 邮密登录成功，已同步账号配额", { tone: "success" });
      ctx.onDone();
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "Devin 登录失败", { tone: "error" });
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
        <span>Devin Auth 邮箱密码直连登录（不落盘明文密码）</span>
      </div>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <MoteHaloInput
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          placeholder="Windsurf 账号邮箱"
          disabled={submitting}
        />
        <MoteHaloInput
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="密码（仅单次提交换取 auth1_ 令牌）"
          disabled={submitting}
        />
      </div>
      <div className="flex justify-end">
        <MoteHaloButton size="sm" variant="primary" disabled={submitting} onClick={() => void handleLogin()}>
          {submitting ? "登录中..." : "邮密登录并导入"}
        </MoteHaloButton>
      </div>
    </div>
  );
};
