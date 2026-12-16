import React, { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Check, Link2, Loader2, Search, Unlink } from "lucide-react";
import { MoteBadge, MoteButton, MoteDialogFrame, MoteProgressBar } from "@mote/core-design-system";
import { maskIdentity, quotaTone, type PublicAccountEnvelope } from "@mote/ai-sdk";
import { isCodexDisabled } from "../codexHelpers";
import type { CodexPayload, CodexQuota } from "../types";

export interface CodexOAuthCandidate {
  readonly accountId: string;
  readonly email: string;
  readonly workspaceName?: string;
  readonly planType?: string;
  readonly eligible: boolean;
  readonly ineligibleReason?: string;
  readonly hasHourly: boolean;
  readonly hourlyPct: number;
  readonly hasWeekly: boolean;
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
  accounts: readonly PublicAccountEnvelope<Record<string, unknown>, Record<string, unknown>>[],
  poolIds?: readonly string[],
): CodexOAuthCandidate[] {
  const poolSet = new Set(poolIds ?? []);
  const out: CodexOAuthCandidate[] = [];
  for (const acc of accounts) {
    const pl = readCodexPayload(acc.payload);
    if (pl.authMode === "apikey") continue;
    const disabled = isCodexDisabled({ ...acc, payload: pl, quota: undefined });
    let reason: string | undefined;
    if (acc.requiresReauth || pl.tokenRevoked) {
      reason = acc.reauthReason || "授权已失效，需重新授权";
    } else if (disabled) {
      reason = pl.disabledReason || "账号已被停用";
    } else if (pl.deviceRestricted) {
      reason = pl.deviceRestrictedReason || "触发设备限制";
    }
    const q = readCodexQuota(acc.quota);
    out.push({
      accountId: acc.id,
      email: acc.identity || acc.displayName || acc.id,
      workspaceName: pl.accountName,
      planType: pl.planType ? pl.planType.toUpperCase() : undefined,
      eligible: !reason,
      ineligibleReason: reason,
      hasHourly: Boolean(q.hourlyPresent),
      hourlyPct: typeof q.hourlyPercentage === "number" ? q.hourlyPercentage : 0,
      hasWeekly: Boolean(q.weeklyPresent),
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
  readonly inPool?: boolean;
  readonly privacyMode?: boolean;
  readonly busy?: boolean;
  readonly compact?: boolean;
  readonly testId?: string;
  readonly buttonTestId?: string;
  readonly onBindClick: (e: React.MouseEvent) => void;
}

export const CodexOAuthBindingRow: React.FC<CodexOAuthBindingRowProps> = ({
  label = "OAuth 绑定",
  boundEmail,
  status = boundEmail ? "healthy" : "unbound",
  statusDetail,
  inPool = false,
  privacyMode = false,
  busy = false,
  compact = false,
  testId,
  buttonTestId,
  onBindClick,
}) => {
  const isWarning = status === "warning" || status === "missing";
  const displayEmail = boundEmail ? maskIdentity(boundEmail, privacyMode) : "未绑定";
  const borderColor = isWarning
    ? "color-mix(in srgb, var(--mote-warning) 48%, var(--mote-border))"
    : "color-mix(in srgb, var(--mote-border) 62%, transparent)";
  const bgColor = isWarning
    ? "color-mix(in srgb, var(--mote-warning) 7%, var(--mote-surface-subtle))"
    : "var(--mote-surface-subtle)";

  return (
    <div
      data-testid={testId}
      className={`flex items-center justify-between gap-2 rounded-[9px] ${compact ? "px-2 py-1 text-[10.5px]" : "px-2.5 py-1.5 text-[11px]"}`}
      style={{ backgroundColor: bgColor, border: `1px solid ${borderColor}` }}
      onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => e.stopPropagation()}
    >
      <div className="flex min-w-0 flex-1 items-center gap-1.5">
        <span className="shrink-0 font-medium" style={{ color: "var(--mote-text-tertiary)" }}>
          {label}:
        </span>
        <span
          className="truncate font-mono"
          title={statusDetail || (boundEmail && !privacyMode ? boundEmail : undefined)}
          style={{
            color: isWarning
              ? "var(--mote-warning)"
              : boundEmail
                ? "var(--mote-text-primary)"
                : "var(--mote-text-tertiary)",
          }}
        >
          {displayEmail}
        </span>
        {isWarning && (
          <AlertTriangle size={11} className="shrink-0" style={{ color: "var(--mote-warning)" }} />
        )}
        {inPool && !isWarning && !compact && (
          <span
            className="shrink-0 rounded px-1 py-[1px] text-[9.5px] font-medium"
            title="该账号同时在反代白名单号池中，建议优先绑定独立 OAuth 账号以防 refresh_token 并发轮转"
            style={{
              backgroundColor: "var(--mote-warning-soft)",
              color: "var(--mote-warning)",
            }}
          >
            号池共用
          </span>
        )}
      </div>

      <button
        type="button"
        data-testid={buttonTestId}
        disabled={busy}
        onClick={onBindClick}
        className="mote-focus-ring inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-[7px] px-2 py-0.5 text-[10.5px] font-semibold transition-colors hover:brightness-95 disabled:opacity-55"
        style={{
          backgroundColor: "color-mix(in srgb, var(--mote-accent) 12%, var(--mote-surface))",
          color: "var(--mote-accent)",
          border: "1px solid color-mix(in srgb, var(--mote-accent) 28%, transparent)",
        }}
      >
        {busy ? <Loader2 size={10} className="animate-spin" /> : <Link2 size={10} />}
        <span>绑定</span>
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
        ? "color-mix(in srgb, #10A37F 9%, var(--mote-surface))"
        : "var(--mote-surface)",
      border: selected
        ? "1px solid color-mix(in srgb, #10A37F 52%, var(--mote-border))"
        : "1px solid var(--mote-border)",
    }}
  >
    <div className="flex min-w-0 flex-1 items-center gap-2.5">
      <span
        className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full border"
        style={{
          backgroundColor: selected ? "#10A37F" : "transparent",
          borderColor: selected ? "#10A37F" : "var(--mote-border-strong)",
          color: "#FFFFFF",
        }}
      >
        {selected && <Check size={10} strokeWidth={2.6} />}
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
            {maskIdentity(item.email, privacyMode)}
          </span>
          {item.planType && <MoteBadge tone="neutral">{item.planType}</MoteBadge>}
          {isCurrentBound && <MoteBadge tone="success">当前已绑</MoteBadge>}
          {item.inPool && <MoteBadge tone="warning">在号池中</MoteBadge>}
          {!item.eligible && <MoteBadge tone="danger">{item.ineligibleReason || "不可用"}</MoteBadge>}
        </div>
        {item.workspaceName && (
          <div className="mt-0.5 truncate text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
            {item.workspaceName}
          </div>
        )}
      </div>
    </div>

    <div className="grid w-[144px] shrink-0 grid-cols-2 gap-2 font-mono text-[10.5px] tabular-nums">
      <div className="flex flex-col gap-1">
        <div className="flex justify-between">
          <span style={{ color: "var(--mote-text-tertiary)" }}>5h</span>
          <span style={{ color: "var(--mote-text-primary)" }}>{item.hasHourly ? `${item.hourlyPct}%` : "--"}</span>
        </div>
        <MoteProgressBar percent={item.hasHourly ? item.hourlyPct : 0} tone={quotaTone(item.hourlyPct)} height={3} />
      </div>
      <div className="flex flex-col gap-1">
        <div className="flex justify-between">
          <span style={{ color: "var(--mote-text-tertiary)" }}>7d</span>
          <span style={{ color: "var(--mote-text-primary)" }}>{item.hasWeekly ? `${item.weeklyPct}%` : "--"}</span>
        </div>
        <MoteProgressBar percent={item.hasWeekly ? item.weeklyPct : 0} tone={quotaTone(item.weeklyPct)} height={3} />
      </div>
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
  confirmLabel = "确认绑定",
  hotApplyNotice,
  onCancel,
  onConfirm,
  onUnbind,
}) => {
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
    <MoteDialogFrame
      open={open}
      onClose={busy ? () => {} : onCancel}
      size="md"
      maxWidth="560px"
      testId="codex-oauth-binding-picker-modal"
      title={title}
      subtitle={subtitle || "双轨模式：auth.json 保留官方 OAuth 登录态，config.toml 承载代理/中转端点与密钥"}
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
              <MoteButton
                size="sm"
                variant="secondary"
                data-testid="codex-oauth-bind-unbind"
                disabled={busy}
                icon={<Unlink size={12} />}
                onClick={() => void onUnbind()}
              >
                解除绑定
              </MoteButton>
            )}
          </div>
          <div className="flex items-center gap-2">
            <MoteButton size="sm" variant="secondary" disabled={busy} onClick={onCancel}>
              取消
            </MoteButton>
            <MoteButton
              size="sm"
              variant="primary"
              data-testid="codex-oauth-bind-confirm"
              disabled={busy || !selectedId || !selectedCandidate?.eligible}
              icon={busy ? <Loader2 size={12} className="animate-spin" /> : <Link2 size={12} />}
              onClick={() => void onConfirm(selectedId)}
            >
              {busy ? "应用中..." : confirmLabel}
            </MoteButton>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div
            className="flex h-8 min-w-[180px] flex-1 items-center gap-1.5 rounded-[8px] px-2.5"
            style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
          >
            <Search size={12} style={{ color: "var(--mote-text-tertiary)" }} />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索邮箱、工作区或套餐..."
              className="h-full w-full bg-transparent text-xs outline-none"
              style={{ color: "var(--mote-text-primary)" }}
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
                      backgroundColor: active ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                      color: active ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                      border: active ? "1px solid var(--mote-accent-ring)" : "1px solid var(--mote-border)",
                    }}
                  >
                    {pl === "ALL" ? "全部" : pl}
                  </button>
                );
              })}
            </div>
          )}
        </div>

        {selectedCandidate?.inPool && (
          <div
            className="flex items-start gap-2 rounded-[10px] px-3 py-2 text-[11px] leading-relaxed"
            style={{
              backgroundColor: "var(--mote-warning-soft)",
              border: "1px solid color-mix(in srgb, var(--mote-warning) 35%, transparent)",
              color: "var(--mote-warning)",
            }}
          >
            <AlertTriangle size={13} className="mt-0.5 shrink-0" />
            <span>
              当前所选账号同时在反代「白名单号池」中：Codex 客户端与 CLIProxyAPI 可能并发轮转同一个{" "}
              <code>refresh_token</code>，建议优先选择未入池的独立 OAuth 账号。
            </span>
          </div>
        )}

        {hotApplyNotice && (
          <div
            className="rounded-[10px] px-3 py-2 text-[11px]"
            style={{
              backgroundColor: "var(--mote-surface-subtle)",
              border: "1px solid var(--mote-border)",
              color: "var(--mote-text-secondary)",
            }}
          >
            {hotApplyNotice}
          </div>
        )}

        <div className="flex max-h-[300px] flex-col gap-1.5 overflow-y-auto pr-0.5">
          {filtered.length === 0 ? (
            <div className="py-10 text-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
              {candidates.length === 0
                ? "暂无可绑定的 Codex OAuth 账号，请先添加或导入官方 OAuth 账号"
                : "没有匹配的 Codex OAuth 账号"}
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
    </MoteDialogFrame>
  );
};
