import React, { useState } from "react";
import { AlertTriangle, ChevronRight, Clock3, LoaderCircle, RotateCcw, Ticket } from "lucide-react";
import { formatRemainingDuration, formatShortDateTime } from "@motehalo/ai-sdk";
import { useAppEnvironment, useQueryClient, useRpcQuery } from "@motehalo/app-desktop-ipc";
import { MoteHaloButton, MoteHaloConfirmDialog, MoteHaloDialogFrame, showMoteHaloToast } from "@motehalo/core-design-system";
import { getCodexWindowLabels, isCodexDisabled, type CodexEnvelope } from "../codexHelpers";
import type { CodexQuota } from "../types";

interface ResetProps {
  readonly account: CodexEnvelope;
  readonly onRefresh: () => void;
  readonly title: string;
  readonly quota: CodexQuota;
  readonly nowMs: number;
}

const creditCacheMs = 15 * 60_000;

function validTime(ms?: number): ms is number {
  return ms != null && ms > 0 && Number.isFinite(new Date(ms).getTime());
}

function localTime(ms?: number) {
  return validTime(ms) ? formatShortDateTime(ms) : "未提供";
}

const ResetWindow: React.FC<{ label: string; at?: number; nowMs: number }> = ({ label, at, nowMs }) => (
  <div className="flex flex-col gap-1 rounded-[10px] bg-[var(--motehalo-surface-subtle)] p-3">
    <span className="flex items-center gap-1.5 font-medium text-[var(--motehalo-text-secondary)]"><Clock3 size={13} />{label}</span>
    <span className="text-sm font-semibold tabular-nums">{localTime(at)}</span>
    {validTime(at) && (
      <span className="text-[11px] text-[var(--motehalo-text-secondary)]">
        {at <= nowMs ? "已到重置点 · 待同步" : `${formatRemainingDuration(at, nowMs)}后重置`}
      </span>
    )}
  </div>
);

const CreditTimes: React.FC<ResetProps & { readonly queryKey: readonly unknown[]; readonly onClose: () => void }> = ({ account, title, quota, nowMs, queryKey, onRefresh, onClose }) => {
  const p = account.payload;
  const { backend } = useAppEnvironment();
  const client = useQueryClient();
  // @ephemeral-state: 二次确认仅对当前账号和当前查询有效。
  const [confirmation, setConfirmation] = useState("");
  const [busy, setBusy] = useState(false);
  const pending = React.useRef(false);
  const query = useRpcQuery("codex.getResetCreditTimes", { accountId: account.id }, {
    queryKey,
    enabled: false,
    retry: false,
    networkMode: "always",
    gcTime: creditCacheMs,
  });
  const blocked = isCodexDisabled(account) || account.requiresReauth || !account.hasCredentials ||
    p?.deviceRestricted || p?.tokenRevoked || Boolean(account.quotaError);
  const localKey = ["codex.cachedResetTimes", ...queryKey.slice(1), quota.updatedAt];
  const local = useRpcQuery("codex.cachedResetTimes", { accountId: account.id }, {
    queryKey: localKey,
    enabled: !blocked && !query.data,
    retry: false,
    networkMode: "always",
    staleTime: 0,
    gcTime: 0,
  });
  const record = query.data ?? local.data;
  const conflict = record && quota.updatedAt > record.checkedAt && (
    record.availableCount !== (quota.resetCreditsAvailable ?? 0) ||
    quota.resetCredits?.some((c, i) =>
      (c.expiresAt && c.expiresAt !== record.credits[i]?.expiresAt) ||
      (c.grantedAt && c.grantedAt !== record.credits[i]?.grantedAt))
  );
  const detail = conflict ? undefined : record;
  const count = detail?.availableCount ?? quota.resetCreditsAvailable ?? 0;
  const credits = detail?.credits ?? quota.resetCredits ?? [];
  const expires = credits[0]?.expiresAt;
  const hasExpired = credits.some((c) => validTime(c.expiresAt) && c.expiresAt <= nowMs);
  const complete = count > 0 && credits.length === count && !hasExpired && credits.every(c => validTime(c.expiresAt));
  const recent = detail && query.data && nowMs - detail.checkedAt < creditCacheMs;
  const candidate = recent ? query.data?.confirmation : undefined;
  const canReset = !blocked && complete && candidate;
  const verify = async () => {
    const { data, isError } = await query.refetch({ cancelRefetch: false });
    if (!isError && data?.confirmation && data.availableCount === count &&
        data.credits[0]?.expiresAt === expires && data.credits[0]?.grantedAt === credits[0]?.grantedAt) {
      setConfirmation(data.confirmation);
    }
  };
  const confirmReset = async () => {
    if (!canReset || confirmation !== candidate || pending.current) return;
    pending.current = true;
    setBusy(true);
    let success = false;
    try {
      const result = await backend.call("codex.consumeResetCredit", { accountId: account.id, confirmation });
      if (!result.reset) throw new Error("重置结果未确认，请先核对额度");
      success = true;
    } catch (error) {
      showMoteHaloToast(error instanceof Error ? error.message : "重置结果未确认，请勿重复提交");
    } finally {
      client.setQueryData(localKey, null);
      void client.resetQueries({ queryKey, exact: true });
      setConfirmation("");
      setBusy(false);
      pending.current = false;
    }
    if (success) {
      onClose();
      showMoteHaloToast("已使用 1 次重置，正在同步额度", { tone: "success" });
      onRefresh();
    }
  };

  return (
    <section className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-[13px] font-semibold">手动重置 · {hasExpired ? "上次记录" : "可用"} {count} 次</h3>
        <span className="text-[11px] text-[var(--motehalo-text-tertiary)]">
          {detail ? "查询于 " : "同步于 "}{localTime(detail?.checkedAt ?? quota.updatedAt)}
        </span>
      </div>
      {credits.map(({ grantedAt, expiresAt }, i) => {
        const soon = validTime(expiresAt) && expiresAt - nowMs < 86_400_000;
        return (
          <div key={i} className="flex items-center gap-3 rounded-xl border border-[var(--motehalo-border)] px-3 py-2.5">
            <span className="shrink-0 rounded-lg bg-[var(--motehalo-accent-soft)] p-2 text-[var(--motehalo-accent)]">
              <Ticket size={17} />
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center justify-between gap-1">
                <span className="font-semibold"><span>{localTime(expiresAt)}</span> 到期</span>
                {validTime(expiresAt) && (
                  <span className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${soon ? "bg-[var(--motehalo-warning-soft)] text-[var(--motehalo-warning)]" : "bg-[var(--motehalo-accent-soft)] text-[var(--motehalo-accent)]"}`}>
                    {expiresAt <= nowMs ? "已到期 · 待同步" : `剩余 ${formatRemainingDuration(expiresAt, nowMs)}`}
                  </span>
                )}
              </div>
              <div className="mt-1 text-[11px] text-[var(--motehalo-text-secondary)]">发放于 <span>{localTime(grantedAt)}</span></div>
            </div>
          </div>
        );
      })}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-[var(--motehalo-accent-soft)] p-3">
        <div className="min-w-[150px] flex-1 leading-5 text-[var(--motehalo-text-secondary)]">
          {blocked ? "账号暂时无法重置，仅显示本地记录。" :
            conflict || hasExpired ? "重置记录已变化，请重新查询。" :
            canReset ? "优先使用最早到期的 1 次。" :
            recent ? "当前没有可用的重置凭证，请稍后再查。" :
            complete ? "重置前会联网核对，确认后才会使用次数。" :
            "查询有效期不消耗重置次数。"}
        </div>
        {!blocked && (!recent || canReset) && (
          <MoteHaloButton size="sm" variant={complete ? "primary" : "secondary"}
            disabled={busy || query.isFetching}
            icon={query.isFetching ? <LoaderCircle className="animate-spin" size={14} /> :
              complete ? <RotateCcw size={14} /> : undefined}
            onClick={() => {
              if (canReset) setConfirmation(candidate);
              else if (complete) void verify();
              else void query.refetch({ cancelRefetch: false });
            }}>
            {query.isFetching ? "查询中…" : complete ? "手动重置" : "查询有效期"}
          </MoteHaloButton>
        )}
      </div>
      {(query.error || local.error) && (
        <div
          role="alert"
          className="flex items-start gap-2 rounded-[10px] border px-3 py-2 text-xs leading-5"
          style={{
            backgroundColor: "var(--motehalo-warning-soft)",
            borderColor: "color-mix(in srgb, var(--motehalo-warning) 35%, transparent)",
            color: "var(--motehalo-warning)",
          }}
        >
          <AlertTriangle size={14} className="mt-0.5 shrink-0" />
          <span className="min-w-0 flex-1">{(query.error ?? local.error)?.message}</span>
        </div>
      )}
      <MoteHaloConfirmDialog
        open={busy || Boolean(canReset && confirmation === candidate)}
        title="确认重置额度？"
        description={`${title} 将使用 ${localTime(expires)} 到期的 1 次重置。操作无法撤销，成功后将同步该账号额度。`}
        confirmLabel={busy ? "重置中…" : "确认使用 1 次"}
        danger
        busy={busy}
        onCancel={() => setConfirmation("")}
        onConfirm={confirmReset}
      />
    </section>
  );
};

export const CodexResetDetails: React.FC<ResetProps> = ({ account, title, quota, nowMs, onRefresh }) => {
  // @ephemeral-state: 重置弹窗随卡片关闭，不在重启后重新打开。
  const [open, setOpen] = useState(false);
  const client = useQueryClient();
  const p = account.payload;
  const winLabels = getCodexWindowLabels(quota, nowMs);
  const queryKey = ["codex.getResetCreditTimes", account.id, p?.accountId, p?.userId] as const;
  const handleClose = () => {
    if (client.getQueryState(queryKey)?.status === "error") {
      void client.resetQueries({ queryKey, exact: true });
    }
    setOpen(false);
  };
  return (
    <div className="flex" onPointerDown={(e) => e.stopPropagation()}>
      <button
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        onKeyDown={(e) => e.stopPropagation()}
        onClick={(event) => { event.stopPropagation(); setOpen(true); }}
        className="motehalo-focus-ring inline-flex cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg border border-[var(--motehalo-accent-soft-strong)] bg-[var(--motehalo-accent-soft)] px-2 py-1.5 text-[11px] font-medium leading-3 tabular-nums text-[var(--motehalo-accent)] transition-colors hover:bg-[var(--motehalo-accent-soft-strong)] active:opacity-75"
      >
        <Ticket size={13} aria-hidden />
        可重置次数 <strong>{quota.resetCreditsAvailable}</strong>
        <ChevronRight size={11} aria-hidden />
      </button>
      <MoteHaloDialogFrame
        open={open}
        onClose={handleClose}
        title="重置时间"
        subtitle={title}
        size="sm"
        maxWidth="min(480px, 94vw)"
        fixedHeight="min(420px, 82vh)"
        icon={<RotateCcw size={17} />}
      >
        <div className="flex flex-col gap-4 text-xs tabular-nums">
          {open && <CreditTimes title={title} queryKey={queryKey} onRefresh={onRefresh} onClose={handleClose} account={account} quota={quota} nowMs={nowMs} />}
          <section>
            <h3 className="mb-2 text-[13px] font-semibold">额度自动重置</h3>
            <div className="grid grid-cols-[repeat(auto-fit,minmax(150px,1fr))] gap-2">
              <ResetWindow label={winLabels.hourlyFull} at={quota.hourlyPresent ? quota.hourlyResetAt : undefined} nowMs={nowMs} />
              <ResetWindow label={winLabels.weeklyFull} at={quota.weeklyPresent ? quota.weeklyResetAt : undefined} nowMs={nowMs} />
            </div>
          </section>
          <p className="text-[11px] text-[var(--motehalo-text-secondary)]">
            时间按本机时区显示。自动重置不消耗次数。
          </p>
        </div>
      </MoteHaloDialogFrame>
    </div>
  );
};
