import React, { useMemo, useState } from "react";
import { CheckSquare, Search, Square } from "lucide-react";
import { MoteBadge, MoteButton, MoteProgressBar } from "@mote/core-design-system";
import { maskIdentity, quotaTone } from "@mote/ai-sdk";
import { formatCompactTokens, type CodexRevProxySnapshot } from "../types";

export interface CodexRevProxyPoolTabProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly privacyMode: boolean;
  readonly busy: boolean;
  readonly onUpdateWhitelist: (ids: readonly string[]) => Promise<void>;
}

export const CodexRevProxyPoolTab: React.FC<CodexRevProxyPoolTabProps> = ({
  snapshot,
  privacyMode,
  busy,
  onUpdateWhitelist,
}) => {
  // @ephemeral-state: 弹窗内白名单临时检索关键词
  const [query, setQuery] = useState("");

  const poolAccounts = useMemo(
    () => (Array.isArray(snapshot.poolAccounts) ? snapshot.poolAccounts : []),
    [snapshot.poolAccounts],
  );
  const whitelistSet = useMemo(
    () => new Set(Array.isArray(snapshot.config.whitelistAccountIds) ? snapshot.config.whitelistAccountIds : []),
    [snapshot.config.whitelistAccountIds],
  );
  const eligibleIds = useMemo(
    () => poolAccounts.filter((a) => a.eligible).map((a) => a.accountId),
    [poolAccounts],
  );
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return poolAccounts;
    return poolAccounts.filter(
      (a) =>
        a.email.toLowerCase().includes(q) ||
        (a.workspaceName ?? "").toLowerCase().includes(q) ||
        (a.planType ?? "").toLowerCase().includes(q),
    );
  }, [query, poolAccounts]);

  const toggleOne = (id: string) => {
    const next = new Set(whitelistSet);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    void onUpdateWhitelist([...next]);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3" data-testid="codex-revproxy-tab-pool">
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] p-2.5"
        style={{
          backgroundColor: "var(--mote-surface-subtle)",
          border: "1px solid var(--mote-border)",
        }}
      >
        <div
          className="flex h-8 min-w-[180px] flex-1 items-center gap-1.5 rounded-[8px] px-2.5"
          style={{
            backgroundColor: "var(--mote-surface)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <Search size={12} style={{ color: "var(--mote-text-tertiary)" }} />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索账号邮箱、工作区或套餐..."
            className="h-full w-full bg-transparent text-xs outline-none"
            style={{ color: "var(--mote-text-primary)" }}
          />
        </div>
        <div className="flex items-center gap-1.5">
          <MoteBadge tone="accent">
            已勾选 {snapshot.poolQuota.healthyCount}/{eligibleIds.length} 可用号
          </MoteBadge>
          <MoteButton
            size="sm"
            variant="secondary"
            disabled={busy || eligibleIds.length === 0}
            onClick={() => void onUpdateWhitelist(eligibleIds)}
          >
            全选健康号
          </MoteButton>
          <MoteButton
            size="sm"
            variant="secondary"
            disabled={busy || whitelistSet.size === 0}
            onClick={() => void onUpdateWhitelist([])}
          >
            清空
          </MoteButton>
        </div>
      </div>

      <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
        白名单默认为空，仅手动勾选的账号会同步入池并自动继承各账号/平台独立代理配置；建议专号专用，勿将主力工作号放入号池。
      </div>

      <div className="mote-scroll-stable flex min-h-0 flex-1 flex-col gap-1.5 overflow-y-auto overscroll-contain [&>*]:shrink-0">
        {filtered.length === 0 ? (
          <div className="py-10 text-center text-xs" style={{ color: "var(--mote-text-tertiary)" }}>
            没有匹配的 Codex 账号
          </div>
        ) : (
          filtered.map((acc) => {
            const checked = whitelistSet.has(acc.accountId);
            const hTone = quotaTone(acc.hourlyPct);
            const wTone = quotaTone(acc.weeklyPct);
            return (
              <button
                key={acc.accountId}
                type="button"
                disabled={busy || (!acc.eligible && !checked)}
                data-testid={`codex-revproxy-pool-item-${acc.accountId}`}
                onClick={() => toggleOne(acc.accountId)}
                className="flex w-full items-center justify-between gap-3 rounded-[11px] px-3 py-2.5 text-left transition-colors cursor-pointer disabled:cursor-not-allowed disabled:opacity-55"
                style={{
                  backgroundColor: checked
                    ? "color-mix(in srgb, #10A37F 8%, var(--mote-surface))"
                    : "var(--mote-surface)",
                  border: checked
                    ? "1px solid color-mix(in srgb, #10A37F 42%, var(--mote-border))"
                    : "1px solid var(--mote-border)",
                }}
              >
                <div className="flex min-w-0 flex-1 items-center gap-2.5">
                  <span style={{ color: checked ? "#10A37F" : "var(--mote-text-tertiary)" }}>
                    {checked ? <CheckSquare size={15} /> : <Square size={15} />}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
                        {maskIdentity(acc.email, privacyMode)}
                      </span>
                      {acc.planType && <MoteBadge tone="neutral">{acc.planType}</MoteBadge>}
                      {!acc.eligible && (
                        <MoteBadge tone="danger">{acc.ineligibleReason || "不可入池"}</MoteBadge>
                      )}
                      {acc.eligible && acc.health === "cooldown" && (
                        <MoteBadge tone="warning">{acc.statusDetail || "限流冷却"}</MoteBadge>
                      )}
                    </div>
                    <div className="mt-0.5 truncate text-[10.5px]" style={{ color: "var(--mote-text-tertiary)" }}>
                      {[acc.workspaceName, acc.requests > 0 ? `已代理 ${acc.requests} 次 · ${formatCompactTokens(acc.totalTokens)} tok` : "尚未承载反代请求"]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  </div>
                </div>

                <div className="grid w-[160px] shrink-0 grid-cols-2 gap-2 font-mono text-[10.5px] tabular-nums">
                  <div className="flex flex-col gap-1">
                    <div className="flex justify-between">
                      <span style={{ color: "var(--mote-text-tertiary)" }}>5h</span>
                      <span style={{ color: "var(--mote-text-primary)" }}>{acc.hasHourly ? `${acc.hourlyPct}%` : "--"}</span>
                    </div>
                    <MoteProgressBar percent={acc.hasHourly ? acc.hourlyPct : 0} tone={hTone} height={3} />
                  </div>
                  <div className="flex flex-col gap-1">
                    <div className="flex justify-between">
                      <span style={{ color: "var(--mote-text-tertiary)" }}>7d</span>
                      <span style={{ color: "var(--mote-text-primary)" }}>{acc.hasWeekly ? `${acc.weeklyPct}%` : "--"}</span>
                    </div>
                    <MoteProgressBar percent={acc.hasWeekly ? acc.weeklyPct : 0} tone={wTone} height={3} />
                  </div>
                </div>
              </button>
            );
          })
        )}
      </div>
    </div>
  );
};
