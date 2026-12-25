import "../locales/zh-CN";
import React, { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Check, Link2, Loader2, Search, Unlink } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloDialogFrame, MoteHaloProgressBar } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { maskIdentity, quotaTone, resolveAccountAuthAlert, type PublicAccountEnvelope } from "@motehalo/ai-sdk";
import { getCodexWindowLabels, isCodexDisabled } from "../codexHelpers";
import type { CodexPayload, CodexQuota } from "../types";

export interface CodexOAuthCandidate {
  readonly accountId: string;
  readonly email: string;
  readonly workspaceName?: string;
  readonly planType?: string;
  readonly eligible: boolean;
  readonly ineligibleReason?: string;
  readonly hasHourly: boolean;
  readonly hourlyLabel?: string;
  readonly hourlyPct: number;
  readonly hasWeekly: boolean;
  readonly weeklyLabel?: string;
  readonly weeklyPct: number;
  readonly inPool: boolean;
}

function readCodexPayload(raw: Record<string, unknown> | CodexPayload | undefined): CodexPayload {
  return (raw ?? {}) as CodexPayload;
}

function readCodexQuota(raw: Record<string, unknown> | CodexQuota | undefined): Partial<CodexQuota> {
  return (raw ?? {}) as Partial<CodexQuota>;
}

export function buildCodexOAuthCandidates(
  accounts: readonly PublicAccountEnvelope<CodexPayload | Record<string, unknown>, CodexQuota | Record<string, unknown>>[],
  poolIds?: readonly string[],
): CodexOAuthCandidate[] {
  const poolSet = new Set(poolIds ?? []);
  const out: CodexOAuthCandidate[] = [];
  for (const acc of accounts) {
    const pl = readCodexPayload(acc.payload);
    if (pl.authMode === "apikey") continue;
    const disabled = isCodexDisabled({ ...acc, payload: pl, quota: undefined });
    const authAlert = !pl.deviceRestricted
      ? resolveAccountAuthAlert({
          requiresReauth: acc.requiresReauth,
          reauthReason: acc.reauthReason,
          quotaError: acc.quotaError,
          tokenRevoked: pl.tokenRevoked,
          platformLabel: "Codex",
        })
      : null;
    let reason: string | undefined;
    if (authAlert) {
      reason = authAlert.summary;
    } else if (disabled) {
      reason = pl.disabledReason || t("codex:binder.accountDisabled");
    } else if (pl.deviceRestricted) {
      reason = pl.deviceRestrictedReason || t("codex:binder.deviceRestricted");
    }
    const q = readCodexQuota(acc.quota);
    const winLabels = getCodexWindowLabels(q);
    out.push({
      accountId: acc.id,
      email: acc.identity || acc.displayName || acc.id,
      workspaceName: pl.accountName,
      planType: pl.planType ? pl.planType.toUpperCase() : undefined,
      eligible: !reason,
      ineligibleReason: reason,
      hasHourly: Boolean(q.hourlyPresent),
      hourlyLabel: winLabels.hourlyShort,
      hourlyPct: typeof q.hourlyPercentage === "number" ? q.hourlyPercentage : 0,
      hasWeekly: Boolean(q.weeklyPresent),
      weeklyLabel: winLabels.weeklyShort,
      weeklyPct: typeof q.weeklyPercentage === "number" ? q.weeklyPercentage : 0,
      inPool: poolSet.has(acc.id),
    });
  }
  return out.sort((a, b) => {
    if (a.eligible !== b.eligible) return a.eligible ? -1 : 1;
    if (a.inPool !== b.inPool) return a.inPool ? 1 : -1;
    return b.hourlyPct - a.hourlyPct;
  });
}

export function pickSuggestedOAuthAccountId(
  candidates: readonly CodexOAuthCandidate[],
  activeAccountId?: string,
): string {
  const eligible = candidates.filter((c) => c.eligible);
  if (eligible.length === 0) return "";
  if (activeAccountId) {
    const activeMatch = eligible.find((c) => c.accountId === activeAccountId);
    if (activeMatch) return activeMatch.accountId;
  }
  const nonPool = eligible.find((c) => !c.inPool);
  return (nonPool ?? eligible[0])?.accountId ?? "";
}

export interface CodexOAuthBindingRowProps {
  readonly label?: string;
  readonly boundEmail?: string;
  readonly status?: "healthy" | "warning" | "missing" | "unbound";
  readonly statusDetail?: string;
  readonly privacyMode?: boolean;
  readonly busy?: boolean;
  readonly compact?: boolean;
  readonly testId?: string;
  readonly buttonTestId?: string;
  readonly onBindClick: (e: React.MouseEvent) => void;
}

export const CodexOAuthBindingRow: React.FC<CodexOAuthBindingRowProps> = ({
  label,
  boundEmail,
  status = boundEmail ? "healthy" : "unbound",
  statusDetail,
  privacyMode = false,
  busy = false,
  compact = false,
  testId,
  buttonTestId,
  onBindClick,
}) => {
  useAppLocale();
  const resolvedLabel = label ?? t("codex:binder.rowLabel");
  const isWarning = status === "warning" || status === "missing";
  const displayEmail = boundEmail ? maskIdentity(boundEmail, privacyMode) : t("codex:binder.unbound");
  const borderColor = isWarning
    ? "color-mix(in srgb, var(--motehalo-warning) 48%, var(--motehalo-border))"
    : "color-mix(in srgb, var(--motehalo-border) 62%, transparent)";
  const bgColor = isWarning
    ? "color-mix(in srgb, var(--motehalo-warning) 7%, var(--motehalo-surface-subtle))"
    : "var(--motehalo-surface-subtle)";

  return (
    <div
      data-testid={testId}
      className={`flex items-center justify-between gap-2 rounded-[9px] ${compact ? "px-2 py-1 text-[10.5px]" : "px-2.5 py-1.5 text-[11px]"}`}
      style={{ backgroundColor: bgColor, border: `1px solid ${borderColor}` }}
      onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
    >
      <div className="flex min-w-0 flex-1 items-center gap-1.5">
        <span className="shrink-0 font-medium" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {resolvedLabel}:
        </span>
        <span
          className="truncate font-mono"
          title={statusDetail || (boundEmail && !privacyMode ? boundEmail : undefined)}
          style={{
            color: isWarning
              ? "var(--motehalo-warning-text)"
              : boundEmail
                ? "var(--motehalo-text-primary)"
                : "var(--motehalo-text-tertiary)",
          }}
        >
          {displayEmail}
        </span>
        {isWarning && (
          <AlertTriangle size={11} className="shrink-0" style={{ color: "var(--motehalo-warning-text)" }} />
        )}
      </div>

      <button
        type="button"
        data-testid={buttonTestId}
        disabled={busy}
        onClick={onBindClick}
        className="motehalo-focus-ring inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-[7px] px-2 py-0.5 text-[10.5px] font-semibold transition-colors hover:brightness-95 disabled:opacity-55"
        style={{
          backgroundColor: "color-mix(in srgb, var(--motehalo-accent) 12%, var(--motehalo-surface))",
          color: "var(--motehalo-accent-text)",
          border: "1px solid color-mix(in srgb, var(--motehalo-accent) 28%, transparent)",
        }}
      >
        {busy ? <Loader2 size={10} className="animate-spin" /> : <Link2 size={10} />}
        <span>{t("codex:binder.bindBtn")}</span>
      </button>
    </div>
  );
};

const CandidateRow: React.FC<{
  readonly item: CodexOAuthCandidate;
  readonly selected: boolean;
  readonly isCurrentBound: boolean;
  readonly privacyMode: boolean;
  readonly onSelect: () => void;
}> = ({ item, selected, isCurrentBound, privacyMode, onSelect }) => (
  <button
    type="button"
    disabled={!item.eligible}
    data-testid={`codex-oauth-bind-item-${item.accountId}`}
    onClick={onSelect}
    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded-[10px] px-3 py-2 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-55"
    style={{
      backgroundColor: selected
        ? "color-mix(in srgb, #10A37F 9%, var(--motehalo-surface))"
        : "var(--motehalo-surface)",
      border: selected
        ? "1px solid color-mix(in srgb, #10A37F 52%, var(--motehalo-border))"
        : "1px solid var(--motehalo-border)",
    }}
  >
    <div className="flex min-w-0 flex-1 items-center gap-2.5">
      <span
        className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full border"
        style={{
          backgroundColor: selected ? "#10A37F" : "transparent",
          borderColor: selected ? "#10A37F" : "var(--motehalo-border-strong)",
          color: "#FFFFFF",
        }}
      >
        {selected && <Check size={10} strokeWidth={2.6} />}
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
            {maskIdentity(item.email, privacyMode)}
          </span>
          {item.planType && <MoteHaloBadge tone="neutral">{item.planType}</MoteHaloBadge>}
          {isCurrentBound && <MoteHaloBadge tone="success">{t("codex:binder.currentlyBound")}</MoteHaloBadge>}
          {item.inPool && <MoteHaloBadge tone="neutral">{t("codex:binder.inPool")}</MoteHaloBadge>}
          {!item.eligible && <MoteHaloBadge tone="danger">{item.ineligibleReason || t("codex:binder.unavailable")}</MoteHaloBadge>}
        </div>
        {item.workspaceName && (
          <div className="mt-0.5 truncate text-[10.5px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
            {item.workspaceName}
          </div>
        )}
      </div>
    </div>

    <div className={`grid w-[144px] shrink-0 gap-2 font-mono text-[10.5px] tabular-nums ${item.hasHourly !== item.hasWeekly ? "grid-cols-1" : "grid-cols-2"}`}>
      {(item.hasHourly || !item.hasWeekly) && (
        <div className="flex flex-col gap-1">
          <div className="flex justify-between">
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>{item.hourlyLabel || "5h"}</span>
            <span style={{ color: "var(--motehalo-text-primary)" }}>{item.hasHourly ? `${item.hourlyPct}%` : "--"}</span>
          </div>
          <MoteHaloProgressBar percent={item.hasHourly ? item.hourlyPct : 0} tone={quotaTone(item.hourlyPct)} height={3} />
        </div>
      )}
      {(item.hasWeekly || !item.hasHourly) && (
        <div className="flex flex-col gap-1">
          <div className="flex justify-between">
            <span style={{ color: "var(--motehalo-text-tertiary)" }}>{item.weeklyLabel || "7d"}</span>
            <span style={{ color: "var(--motehalo-text-primary)" }}>{item.hasWeekly ? `${item.weeklyPct}%` : "--"}</span>
          </div>
          <MoteHaloProgressBar percent={item.hasWeekly ? item.weeklyPct : 0} tone={quotaTone(item.weeklyPct)} height={3} />
        </div>
      )}
    </div>
  </button>
);

export interface CodexOAuthBindingPickerProps {
  readonly open: boolean;
  readonly title: string;
  readonly subtitle?: string;
  readonly candidates: readonly CodexOAuthCandidate[];
  readonly currentBoundId?: string;
  readonly initialSelectedId?: string;
  readonly privacyMode?: boolean;
  readonly busy?: boolean;
  readonly allowUnbind?: boolean;
  readonly confirmLabel?: string;
  readonly hotApplyNotice?: string;
  readonly onCancel: () => void;
  readonly onConfirm: (accountId: string) => void | Promise<void>;
  readonly onUnbind?: () => void | Promise<void>;
}

export const CodexOAuthBindingPicker: React.FC<CodexOAuthBindingPickerProps> = ({
  open,
  title,
  subtitle,
  candidates,
  currentBoundId,
  initialSelectedId,
  privacyMode = false,
  busy = false,
  allowUnbind = true,
  confirmLabel,
  hotApplyNotice,
  onCancel,
  onConfirm,
  onUnbind,
}) => {
  useAppLocale();
  const resolvedConfirmLabel = confirmLabel ?? t("codex:binder.confirmBind");
  // @ephemeral-state: OAuth 绑定弹窗内的检索词、套餐过滤与待确认草稿选中项，每次打开重置
  const [search, setSearch] = useState("");
  const [planFilter, setPlanFilter] = useState("ALL");
  const [selectedId, setSelectedId] = useState("");

  useEffect(() => {
    if (!open) return;
    setSearch("");
    setPlanFilter("ALL");
    const preferred = initialSelectedId || currentBoundId || "";
    const validPreferred = candidates.find((c) => c.accountId === preferred && c.eligible);
    if (validPreferred) {
      setSelectedId(validPreferred.accountId);
    } else {
      setSelectedId(pickSuggestedOAuthAccountId(candidates));
    }
  }, [open, initialSelectedId, currentBoundId, candidates]);

  const planOptions = useMemo(() => {
    const set = new Set<string>();
    for (const c of candidates) {
      if (c.planType) set.add(c.planType);
    }
    return ["ALL", ...Array.from(set)];
  }, [candidates]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return candidates.filter((c) => {
      if (planFilter !== "ALL" && c.planType !== planFilter) return false;
      if (!q) return true;
      return (
        c.email.toLowerCase().includes(q) ||
        (c.workspaceName ?? "").toLowerCase().includes(q) ||
        (c.planType ?? "").toLowerCase().includes(q)
      );
    });
  }, [candidates, planFilter, search]);

  const selectedCandidate = useMemo(
    () => candidates.find((c) => c.accountId === selectedId),
    [candidates, selectedId],
  );

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={busy ? () => {} : onCancel}
      size="md"
      maxWidth="560px"
      testId="codex-oauth-binding-picker-modal"
      title={title}
      subtitle={subtitle || t("codex:binder.defaultSubtitle")}
      icon={
        <span
          className="flex h-8 w-8 items-center justify-center rounded-[10px]"
          style={{ backgroundColor: "rgba(16, 163, 127, 0.14)", color: "#10A37F" }}
        >
          <Link2 size={16} />
        </span>
      }
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <div>
            {allowUnbind && currentBoundId && onUnbind && (
              <MoteHaloButton
                size="sm"
                variant="secondary"
                data-testid="codex-oauth-bind-unbind"
                disabled={busy}
                icon={<Unlink size={12} />}
                onClick={() => void onUnbind()}
              >
                {t("codex:binder.unbindBtn")}
              </MoteHaloButton>
            )}
          </div>
          <div className="flex items-center gap-2">
            <MoteHaloButton size="sm" variant="secondary" disabled={busy} onClick={onCancel}>
              {t("codex:binder.cancel")}
            </MoteHaloButton>
            <MoteHaloButton
              size="sm"
              variant="primary"
              data-testid="codex-oauth-bind-confirm"
              disabled={busy || !selectedId || !selectedCandidate?.eligible}
              icon={busy ? <Loader2 size={12} className="animate-spin" /> : <Link2 size={12} />}
              onClick={() => void onConfirm(selectedId)}
            >
              {busy ? t("codex:binder.applying") : resolvedConfirmLabel}
            </MoteHaloButton>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div
            className="flex h-8 min-w-[180px] flex-1 items-center gap-1.5 rounded-[8px] px-2.5"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
          >
            <Search size={12} style={{ color: "var(--motehalo-text-tertiary)" }} />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t("codex:binder.searchPlaceholder")}
              className="h-full w-full bg-transparent text-xs outline-none"
              style={{ color: "var(--motehalo-text-primary)" }}
            />
          </div>
          {planOptions.length > 2 && (
            <div className="flex flex-wrap items-center gap-1">
              {planOptions.map((pl) => {
                const active = planFilter === pl;
                return (
                  <button
                    key={pl}
                    type="button"
                    onClick={() => setPlanFilter(pl)}
                    className="cursor-pointer rounded-[7px] px-2 py-1 text-[10.5px] font-medium transition-colors"
                    style={{
                      backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                      color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                      border: active ? "1px solid var(--motehalo-accent-ring)" : "1px solid var(--motehalo-border)",
                    }}
                  >
                    {pl === "ALL" ? t("codex:binder.all") : pl}
                  </button>
                );
              })}
            </div>
          )}
        </div>

        {hotApplyNotice && (
          <div
            className="rounded-[10px] px-3 py-2 text-[11px]"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
              color: "var(--motehalo-text-secondary)",
            }}
          >
            {hotApplyNotice}
          </div>
        )}

        <div className="flex max-h-[300px] flex-col gap-1.5 overflow-y-auto pr-0.5">
          {filtered.length === 0 ? (
            <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {candidates.length === 0
                ? t("codex:binder.emptyCandidates")
                : t("codex:binder.noMatching")}
            </div>
          ) : (
            filtered.map((item) => (
              <CandidateRow
                key={item.accountId}
                item={item}
                selected={selectedId === item.accountId}
                isCurrentBound={currentBoundId === item.accountId}
                privacyMode={privacyMode}
                onSelect={() => setSelectedId(item.accountId)}
              />
            ))
          )}
        </div>
      </div>
    </MoteHaloDialogFrame>
  );
};
