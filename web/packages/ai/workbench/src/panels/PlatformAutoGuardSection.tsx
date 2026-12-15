import React from "react";
import { ChevronDown, ChevronRight, ListOrdered, ShieldAlert, Sliders, Zap } from "lucide-react";
import { MoteInput, MoteSwitch } from "@mote/core-design-system";
import {
  maskIdentity,
  type AccountGroup,
  type AutoSwitchExecutionMode,
  type AutoSwitchGuardTunables,
  type AutoSwitchSelectionStrategy,
  type PercentAutoSwitchConfig,
  type PublicAccountEnvelope,
} from "@mote/ai-sdk";

export const DefaultPercentAutoSwitchConfig: PercentAutoSwitchConfig = {
  alertEnabled: false,
  autoSwitchEnabled: false,
  threshold: 15,
  scopeMode: "all",
  candidateGroupId: "",
  candidateAccountIds: [],
  selectionStrategy: "fefo",
  executionMode: "turn_boundary",
  cooldownSeconds: 30,
  urgentBypassCooldown: true,
  minCandidateRemaining: 0,
  failQuarantineMinutes: 5,
  autoResumeEnabled: false,
  debugLogEnabled: false,
};

export interface AutoCheckinBrief {
  readonly enabled: boolean;
  readonly startTime: string;
  readonly endTime: string;
}

export const AutoGuardSettingCard: React.FC<{ readonly children: React.ReactNode }> = ({ children }) => (
  <div
    className="flex flex-col gap-3 rounded-[12px] p-3.5"
    style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
  >
    {children}
  </div>
);

export const AutoGuardToggleRow: React.FC<{
  readonly title: string;
  readonly desc: string;
  readonly checked: boolean;
  readonly onChange: (v: boolean) => void;
}> = ({ title, desc, checked, onChange }) => (
  <div className="flex items-center justify-between gap-3">
    <div className="min-w-0">
      <div className="text-xs font-medium" style={{ color: "var(--mote-text-primary)" }}>
        {title}
      </div>
      <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
        {desc}
      </div>
    </div>
    <MoteSwitch checked={checked} onChange={onChange} ariaLabel={title} />
  </div>
);

export const AutoGuardNumberField: React.FC<{
  readonly label: string;
  readonly value: number;
  readonly min: number;
  readonly max: number;
  readonly onChange: (v: number) => void;
}> = ({ label, value, min, max, onChange }) => (
  <label className="flex flex-col gap-1 text-xs">
    <span className="font-medium" style={{ color: "var(--mote-text-secondary)" }}>
      {label}
    </span>
    <MoteInput
      type="number"
      min={min}
      max={max}
      value={String(value)}
      onChange={(e) => {
        const parsed = Number(e.target.value);
        if (Number.isFinite(parsed)) {
          onChange(Math.max(min, Math.min(max, parsed)));
        }
      }}
    />
  </label>
);

export const AutoGuardScopeSelector: React.FC<{
  readonly scopeMode: "all" | "group" | "selected";
  readonly groupId: string;
  readonly selectedAccountIds?: readonly string[];
  readonly groups: readonly AccountGroup[];
  readonly accounts?: readonly PublicAccountEnvelope[];
  readonly privacyMode?: boolean;
  readonly onOpenCandidatePicker?: () => void;
  readonly onChange: (
    mode: "all" | "group" | "selected",
    groupId: string,
    selectedIds?: readonly string[],
  ) => void;
}> = ({
  scopeMode,
  groupId,
  selectedAccountIds = [],
  groups,
  accounts = [],
  privacyMode = false,
  onOpenCandidatePicker,
  onChange,
}) => {
  const candidateAccounts = accounts.filter((a) => a.projection.canSwitch);
  const selectedAccounts = candidateAccounts.filter((a) => selectedAccountIds.includes(a.id));
  return (
    <div className="flex flex-col gap-1.5 text-xs">
      <div className="flex items-center justify-between gap-2">
        <span className="inline-flex items-center gap-1 font-medium" style={{ color: "var(--mote-text-secondary)" }}>
          <ShieldAlert size={12} />
          候选账号范围
        </span>
        {onOpenCandidatePicker && candidateAccounts.length > 0 && (
          <button
            type="button"
            data-testid="guard-open-candidate-picker"
            onClick={onOpenCandidatePicker}
            className="mote-focus-ring text-[11px] font-medium cursor-pointer hover:underline"
            style={{ color: "var(--mote-accent)" }}
          >
            {scopeMode === "selected" ? `自定义账号 (${selectedAccounts.length}) ›` : "详细挑选账号 ›"}
          </button>
        )}
      </div>
      <div className="flex items-center gap-1.5">
        <select
          data-testid="guard-scope-select"
          aria-label="自动切换候选范围"
          value={scopeMode}
          onChange={(e) => {
            const v = e.target.value;
            if (v === "group" || v === "selected" || v === "all") {
              onChange(v, groupId, selectedAccountIds);
            }
          }}
          className="h-8 flex-1 rounded-[8px] px-2 text-xs outline-none"
          style={{
            backgroundColor: "var(--mote-surface)",
            color: "var(--mote-text-primary)",
            border: "1px solid var(--mote-border)",
          }}
        >
          <option value="all">全部可用健康账号</option>
          <option value="group" disabled={groups.length === 0}>
            仅限指定分组
          </option>
          <option value="selected" disabled={candidateAccounts.length === 0}>
            仅限指定账号池
          </option>
        </select>
        {scopeMode === "group" && groups.length > 0 && (
          <select
            value={groupId}
            onChange={(e) => onChange("group", e.target.value, selectedAccountIds)}
            className="h-8 flex-1 rounded-[8px] px-2 text-xs outline-none"
            style={{
              backgroundColor: "var(--mote-surface)",
              color: "var(--mote-text-primary)",
              border: "1px solid var(--mote-border)",
            }}
          >
            <option value="">选择分组...</option>
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </select>
        )}
      </div>

      {scopeMode === "selected" && candidateAccounts.length > 0 && (
        onOpenCandidatePicker ? (
          <button
            type="button"
            onClick={onOpenCandidatePicker}
            data-testid="guard-selected-summary-btn"
            className="mote-focus-ring flex w-full flex-wrap items-center gap-1.5 rounded-[8px] px-2.5 py-2 text-left cursor-pointer transition-colors"
            style={{
              backgroundColor: "var(--mote-surface)",
              border: "1px solid var(--mote-border)",
            }}
          >
            {selectedAccounts.length === 0 ? (
              <span className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
                尚未选择候选账号，点击打开账号选择弹窗...
              </span>
            ) : (
              <>
                {selectedAccounts.slice(0, 5).map((acc) => (
                  <span
                    key={acc.id}
                    className="inline-flex h-5 max-w-[150px] items-center rounded-full px-2 text-[10px] font-medium"
                    style={{
                      backgroundColor: "var(--mote-accent-soft)",
                      color: "var(--mote-accent)",
                    }}
                  >
                    <span className="truncate">
                      {maskIdentity(acc.projection.title || acc.identity, privacyMode)}
                    </span>
                  </span>
                ))}
                {selectedAccounts.length > 5 && (
                  <span className="text-[10px] font-medium" style={{ color: "var(--mote-text-tertiary)" }}>
                    +{selectedAccounts.length - 5}
                  </span>
                )}
              </>
            )}
          </button>
        ) : (
          <div
            className="flex max-h-[116px] flex-wrap gap-1.5 overflow-y-auto rounded-[8px] p-2"
            style={{
              backgroundColor: "var(--mote-surface)",
              border: "1px solid var(--mote-border)",
            }}
          >
            {candidateAccounts.map((acc) => {
              const checked = selectedAccountIds.includes(acc.id);
              return (
                <button
                  key={acc.id}
                  type="button"
                  aria-pressed={checked}
                  onClick={() => {
                    const next = checked
                      ? selectedAccountIds.filter((id) => id !== acc.id)
                      : [...selectedAccountIds, acc.id];
                    onChange("selected", groupId, next);
                  }}
                  className="inline-flex h-6 max-w-full items-center gap-1 rounded-full px-2 text-[11px] font-medium cursor-pointer transition-colors"
                  style={{
                    backgroundColor: checked ? "var(--mote-accent-soft)" : "var(--mote-surface-subtle)",
                    color: checked ? "var(--mote-accent)" : "var(--mote-text-secondary)",
                    border: checked ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
                  }}
                >
                  <span className="max-w-[140px] truncate">
                    {maskIdentity(acc.projection.title || acc.identity, privacyMode)}
                  </span>
                </button>
              );
            })}
          </div>
        )
      )}
    </div>
  );
};

const STRATEGY_OPTIONS: readonly {
  readonly id: AutoSwitchSelectionStrategy;
  readonly label: string;
  readonly badge?: string;
  readonly desc: string;
}[] = [
  { id: "fefo", label: "防浪费优先", badge: "推荐", desc: "先烧将重置与临期号" },
  { id: "max_quota", label: "满血续航", desc: "切向剩余最高账号" },
  { id: "priority", label: "列表顺序", desc: "按账号页顺序轮转" },
];

export const AutoGuardStrategySelector: React.FC<{
  readonly value?: AutoSwitchSelectionStrategy;
  readonly onChange: (strategy: AutoSwitchSelectionStrategy) => void;
}> = ({ value = "fefo", onChange }) => {
  const normalized: AutoSwitchSelectionStrategy =
    value === "max_quota" || value === "priority" ? value : "fefo";
  return (
    <div className="flex flex-col gap-1.5 text-xs" data-testid="guard-strategy-select" role="radiogroup" aria-label="候补选号策略">
      <span className="inline-flex items-center gap-1 font-medium" style={{ color: "var(--mote-text-secondary)" }}>
        <ListOrdered size={12} />
        选号策略
      </span>
      <div className="grid grid-cols-3 gap-1.5">
        {STRATEGY_OPTIONS.map((opt) => {
          const active = normalized === opt.id;
          return (
            <button
              key={opt.id}
              type="button"
              role="radio"
              aria-checked={active}
              data-testid={`guard-strategy-${opt.id}`}
              title={opt.desc}
              onClick={() => onChange(opt.id)}
              className="mote-focus-ring flex flex-col items-start gap-0.5 rounded-[8px] px-2.5 py-2 text-left cursor-pointer transition-colors"
              style={{
                backgroundColor: active ? "var(--mote-accent-soft)" : "var(--mote-surface)",
                border: active ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
              }}
            >
              <div className="flex w-full items-center justify-between gap-1">
                <span
                  className="whitespace-nowrap text-[11px] font-semibold"
                  style={{ color: active ? "var(--mote-accent)" : "var(--mote-text-primary)" }}
                >
                  {opt.label}
                </span>
                {opt.badge && (
                  <span
                    className="shrink-0 whitespace-nowrap rounded px-1 text-[9px] font-semibold"
                    style={{
                      backgroundColor: active ? "var(--mote-accent)" : "var(--mote-surface-subtle)",
                      color: active ? "#FFFFFF" : "var(--mote-text-tertiary)",
                    }}
                  >
                    {opt.badge}
                  </span>
                )}
              </div>
              <span className="line-clamp-1 text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                {opt.desc}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
};

const EXECUTION_MODE_OPTIONS: readonly {
  readonly id: AutoSwitchExecutionMode;
  readonly label: string;
  readonly badge?: string;
  readonly desc: string;
}[] = [
  {
    id: "turn_boundary",
    label: "回合结束安全重启",
    badge: "推荐",
    desc: "经远端核验确认后，等待当前回合结束或静默再安全重启（绝不中途硬杀）；客户端未运行时静默同步凭据不弹窗",
  },
  {
    id: "immediate_restart",
    label: "立即极速重启",
    desc: "经远端核验与候选验活通过后立即停启客户端，适合无人值守场景",
  },
];

export const AutoGuardExecutionModeSelector: React.FC<{
  readonly value: AutoSwitchExecutionMode;
  readonly onChange: (mode: AutoSwitchExecutionMode) => void;
}> = ({ value, onChange }) => {
  const activeOpt = EXECUTION_MODE_OPTIONS.find((o) => o.id === value) ?? EXECUTION_MODE_OPTIONS[0];
  return (
    <div className="flex flex-col gap-1.5 text-xs" data-testid="guard-exec-mode-select" role="radiogroup" aria-label="切号执行方式">
      <span className="inline-flex items-center gap-1 font-medium" style={{ color: "var(--mote-text-secondary)" }}>
        <Zap size={12} />
        重启切号时机
      </span>
      <div className="grid grid-cols-2 gap-1.5">
        {EXECUTION_MODE_OPTIONS.map((opt) => {
          const active = value === opt.id;
          return (
            <button
              key={opt.id}
              type="button"
              role="radio"
              aria-checked={active}
              data-testid={`guard-exec-${opt.id}`}
              onClick={() => onChange(opt.id)}
              className="mote-focus-ring flex items-center justify-center gap-1 rounded-[8px] px-2 py-2 text-[11px] font-semibold cursor-pointer transition-colors"
              style={{
                backgroundColor: active ? "var(--mote-accent-soft)" : "var(--mote-surface)",
                color: active ? "var(--mote-accent)" : "var(--mote-text-primary)",
                border: active ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
              }}
            >
              <span className="whitespace-nowrap">{opt.label}</span>
              {opt.badge && (
                <span
                  className="shrink-0 whitespace-nowrap rounded px-1 text-[9px] font-semibold"
                  style={{
                    backgroundColor: active ? "var(--mote-accent)" : "var(--mote-surface-subtle)",
                    color: active ? "#FFFFFF" : "var(--mote-text-tertiary)",
                  }}
                >
                  {opt.badge}
                </span>
              )}
            </button>
          );
        })}
      </div>
      <div className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
        {activeOpt.desc}
      </div>
    </div>
  );
};

interface PillOption<T extends number> {
  readonly value: T;
  readonly label: string;
}

const COOLDOWN_PRESETS: readonly PillOption<number>[] = [
  { value: 15, label: "15s" },
  { value: 30, label: "30s" },
  { value: 60, label: "60s" },
  { value: 180, label: "180s" },
];

const MIN_CANDIDATE_PRESETS: readonly PillOption<number>[] = [
  { value: 0, label: "> 触发阈值" },
  { value: 30, label: "≥ 30%" },
  { value: 50, label: "≥ 50%" },
  { value: 70, label: "≥ 70%" },
];

const QUARANTINE_PRESETS: readonly PillOption<number>[] = [
  { value: 2, label: "2m" },
  { value: 5, label: "5m" },
  { value: 15, label: "15m" },
  { value: 30, label: "30m" },
];

const CompactPillGroup: React.FC<{
  readonly title: string;
  readonly desc: string;
  readonly value: number;
  readonly options: readonly PillOption<number>[];
  readonly testIdPrefix: string;
  readonly onChange: (val: number) => void;
}> = ({ title, desc, value, options, testIdPrefix, onChange }) => (
  <div className="flex flex-col gap-1.5">
    <div>
      <div className="text-xs font-medium" style={{ color: "var(--mote-text-primary)" }}>
        {title}
      </div>
      <div className="text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
        {desc}
      </div>
    </div>
    <div className="flex flex-wrap gap-1.5">
      {options.map((opt) => {
        const active = value === opt.value;
        return (
          <button
            key={opt.value}
            type="button"
            data-testid={`${testIdPrefix}-${opt.value}`}
            aria-pressed={active}
            onClick={() => onChange(opt.value)}
            className="mote-focus-ring inline-flex h-7 items-center rounded-[8px] px-2.5 text-[11px] font-medium cursor-pointer transition-colors"
            style={{
              backgroundColor: active ? "var(--mote-accent-soft)" : "var(--mote-surface)",
              color: active ? "var(--mote-accent)" : "var(--mote-text-secondary)",
              border: active ? "1px solid var(--mote-accent)" : "1px solid var(--mote-border)",
            }}
          >
            {opt.label}
          </button>
        );
      })}
    </div>
  </div>
);

export const AutoGuardAdvancedSection: React.FC<{
  readonly tunables: AutoSwitchGuardTunables;
  readonly open: boolean;
  readonly onToggle: (nextOpen: boolean) => void;
  readonly onPatch: (patch: Partial<AutoSwitchGuardTunables>) => void;
}> = ({ tunables, open, onToggle, onPatch }) => {
  const cooldown = tunables.cooldownSeconds && tunables.cooldownSeconds > 0 ? tunables.cooldownSeconds : 30;
  const minCand = tunables.minCandidateRemaining && tunables.minCandidateRemaining > 0 ? tunables.minCandidateRemaining : 0;
  const quarantine = tunables.failQuarantineMinutes && tunables.failQuarantineMinutes > 0 ? tunables.failQuarantineMinutes : 5;
  const urgentBypass = tunables.urgentBypassCooldown !== false;

  const summaryText = `冷却 ${cooldown}s · 起跳 ${minCand > 0 ? `≥${minCand}%` : ">阈值"} · 隔离 ${quarantine}m · ${urgentBypass ? "归零急切" : "遵循冷却"}`;

  return (
    <div
      data-testid="guard-advanced-section"
      className="rounded-[12px]"
      style={{
        backgroundColor: "var(--mote-surface-subtle)",
        border: "1px solid var(--mote-border)",
      }}
    >
      <button
        type="button"
        data-testid="guard-advanced-toggle"
        aria-expanded={open}
        onClick={() => onToggle(!open)}
        className="mote-focus-ring flex w-full items-center justify-between gap-2 px-3.5 py-2.5 text-left cursor-pointer"
      >
        <div className="flex min-w-0 items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
          {open ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
          <Sliders size={12} style={{ color: "var(--mote-accent)" }} />
          <span>高级护栏</span>
          {!open && (
            <span className="truncate text-[11px] font-normal" style={{ color: "var(--mote-text-tertiary)" }}>
              · {summaryText}
            </span>
          )}
        </div>
      </button>

      {open && (
        <div
          data-testid="guard-advanced-body"
          className="grid gap-3 px-3.5 pb-3.5 pt-2.5 lg:grid-cols-2"
          style={{ borderTop: "1px solid var(--mote-border)" }}
        >
          <CompactPillGroup
            title="切号成功后防抖冷却"
            desc="候选验活失败会顺位检查。执行后未确认将冷却 10 分钟，最多重试一次。"
            value={cooldown}
            options={COOLDOWN_PRESETS}
            testIdPrefix="guard-cooldown"
            onChange={(cooldownSeconds) => onPatch({ cooldownSeconds })}
          />
          <CompactPillGroup
            title="候补最低起跳余量"
            desc="拒绝切入残血备用号，保证每次切换后都拥有充足续航"
            value={minCand}
            options={MIN_CANDIDATE_PRESETS}
            testIdPrefix="guard-min-cand"
            onChange={(minCandidateRemaining) => onPatch({ minCandidateRemaining })}
          />
          <CompactPillGroup
            title="失败候选临时隔离时长"
            desc="某候补写盘或令牌失效时临时移出顺位，避免反复碰撞同一坏号"
            value={quarantine}
            options={QUARANTINE_PRESETS}
            testIdPrefix="guard-quarantine"
            onChange={(failQuarantineMinutes) => onPatch({ failQuarantineMinutes })}
          />
          <div className="flex items-center">
            <AutoGuardToggleRow
              title="配额归零紧急旁路冷却"
              desc="当前账号耗尽 (0%) 或命中 429 时立即接棒"
              checked={urgentBypass}
              onChange={(urgentBypassCooldown) => onPatch({ urgentBypassCooldown })}
            />
          </div>
        </div>
      )}
    </div>
  );
};
