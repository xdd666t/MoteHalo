import React, { useEffect, useState } from "react";
import {
  ArrowRight,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Flame,
  PlayCircle,
  ShieldAlert,
  UserCheck,
  Users,
} from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloBadge, MoteHaloInput, MoteHaloSwitch } from "@motehalo/core-design-system";
import {
  formatShortDateTime,
  maskIdentity,
  type AutoSwitchCandidateView,
  type AutoSwitchGuardTunables,
  type AutoSwitchRuntimeView,
  type AutoSwitchSkippedAccount,
  type PlatformSnapshot,
  type TaskResumeMode,
  type TaskResumeResult,
} from "@motehalo/ai-sdk";

const RESUME_MODE_OPTIONS: readonly {
  readonly id: TaskResumeMode;
  readonly label: string;
  readonly badge?: string;
  readonly desc: string;
}[] = [
  {
    id: "auto",
    get label() { return t("aiWorkbench:relay.modeAutoLabel"); },
    get badge() { return t("aiWorkbench:relay.recommended"); },
    get desc() { return t("aiWorkbench:relay.modeAutoDesc"); },
  },
  {
    id: "direct_only",
    get label() { return t("aiWorkbench:relay.modeDirectLabel"); },
    get desc() { return t("aiWorkbench:relay.modeDirectDesc"); },
  },
  {
    id: "handoff_only",
    get label() { return t("aiWorkbench:relay.modeHandoffLabel"); },
    get desc() { return t("aiWorkbench:relay.modeHandoffDesc"); },
  },
];

const MIN_CUSTOM_RELAYS = 1;
const MAX_CUSTOM_RELAYS = 100;

const MAX_RELAY_PRESETS: readonly { readonly value: number; readonly label: string }[] = [
  { value: 2, get label() { return t("aiWorkbench:relay.relayCountUnit", { count: 2 }); } },
  { value: 3, get label() { return t("aiWorkbench:relay.relayCountUnit", { count: 3 }); } },
  { value: 5, get label() { return t("aiWorkbench:relay.relayCountUnit", { count: 5 }); } },
  { value: 8, get label() { return t("aiWorkbench:relay.relayCountUnit", { count: 8 }); } },
];
const MAX_RELAY_PRESET_VALUES = new Set(MAX_RELAY_PRESETS.map((p) => p.value));

function clampRelayCount(v: number): number {
  if (!Number.isFinite(v)) return 3;
  return Math.max(MIN_CUSTOM_RELAYS, Math.min(MAX_CUSTOM_RELAYS, Math.floor(v)));
}

function resolveResumeBadge(
  enabled: boolean,
  lastResume?: TaskResumeResult,
): { readonly tone: "success" | "warning" | "danger" | "neutral"; readonly text: string } {
  if (!lastResume) {
    return enabled
      ? { tone: "success", text: t("aiWorkbench:relay.badgeReady") }
      : { tone: "neutral", text: t("aiWorkbench:relay.badgeDisabled") };
  }
  if (lastResume.mode === "circuit_open") return { tone: "warning", text: t("aiWorkbench:relay.badgeCircuitOpen") };
  const tone = lastResume.succeeded ? "success" : "danger";
  if (lastResume.mode === "native_resumed") return { tone, text: t("aiWorkbench:relay.badgeNativeResumed") };
  if (lastResume.mode === "direct_resume") return { tone, text: t("aiWorkbench:relay.badgeDirectOk") };
  if (lastResume.mode === "handoff_relay") return { tone, text: t("aiWorkbench:relay.badgeHandoffOk") };
  if (lastResume.mode === "skipped") return { tone, text: t("aiWorkbench:relay.badgeSkipped") };
  return { tone, text: t("aiWorkbench:relay.badgeFailed") };
}

export const AutoSwitchTaskResumeCard: React.FC<{
  readonly displayName: string;
  readonly tunables: AutoSwitchGuardTunables;
  readonly lastResume?: TaskResumeResult;
  readonly onPatchImmediate: (patch: Partial<AutoSwitchGuardTunables>) => void;
  readonly onPatchDebounced: (patch: Partial<AutoSwitchGuardTunables>) => void;
}> = ({ displayName, tunables, lastResume, onPatchImmediate, onPatchDebounced }) => {
  useAppLocale();
  const enabled = tunables.autoResumeEnabled === true;
  const mode: TaskResumeMode =
    tunables.autoResumeMode === "direct_only" || tunables.autoResumeMode === "handoff_only"
      ? tunables.autoResumeMode
      : "auto";
  const maxRelays =
    tunables.autoResumeMaxRelays && tunables.autoResumeMaxRelays > 0
      ? clampRelayCount(tunables.autoResumeMaxRelays)
      : 3;
  const isPresetRelay = MAX_RELAY_PRESET_VALUES.has(maxRelays);
  // @ephemeral-state: 输入框本地编辑草稿，失焦后立刻落盘至平台设置
  const [customRelayDraft, setCustomRelayDraft] = useState<string>(() =>
    isPresetRelay ? "" : String(maxRelays),
  );
  // @ephemeral-state: 输入框聚焦瞬态标记
  const [editingCustomRelay, setEditingCustomRelay] = useState(false);

  useEffect(() => {
    if (!editingCustomRelay) {
      setCustomRelayDraft(isPresetRelay ? "" : String(maxRelays));
    }
  }, [editingCustomRelay, isPresetRelay, maxRelays]);

  const includeGit = tunables.autoResumeIncludeGit !== false;
  const resumeBadge = resolveResumeBadge(enabled, lastResume);

  return (
    <section
      data-testid="autoswitch-task-resume-card"
      className="flex min-w-0 flex-col gap-3 rounded-[14px] p-4"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      <div className="flex items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 items-center gap-2.5">
          <span
            className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
            style={{
              backgroundColor: enabled ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
              color: enabled ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)",
            }}
          >
            <PlayCircle size={14} />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[13px] font-semibold tracking-tight" style={{ color: "var(--motehalo-text-primary)" }}>
                {t("aiWorkbench:relay.resumeCardTitle")}
              </span>
              {enabled && <MoteHaloBadge tone={resumeBadge.tone}>{resumeBadge.text}</MoteHaloBadge>}
            </div>
            <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:relay.resumeCardDesc", { name: displayName })}
            </div>
          </div>
        </div>
        <MoteHaloSwitch
          checked={enabled}
          ariaLabel={t("aiWorkbench:relay.resumeToggleAria")}
          onChange={(autoResumeEnabled) => onPatchImmediate({ autoResumeEnabled })}
        />
      </div>

      {lastResume && (lastResume.message || lastResume.error) && (
        <div
          data-testid="autoswitch-last-resume-status"
          className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex min-w-0 items-center gap-1.5">
            {lastResume.succeeded ? (
              <CheckCircle2 size={12} style={{ color: "var(--motehalo-success)" }} className="shrink-0" />
            ) : (
              <ShieldAlert size={12} style={{ color: "var(--motehalo-warning)" }} className="shrink-0" />
            )}
            <span className="truncate" style={{ color: "var(--motehalo-text-secondary)" }}>
              {lastResume.error || lastResume.message}
            </span>
          </div>
          {lastResume.executedAtMs ? (
            <span className="shrink-0 font-mono text-[10px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {formatShortDateTime(lastResume.executedAtMs)}
            </span>
          ) : null}
        </div>
      )}

      {/* 0px 条件渲染：仅开启续跑时展开详细配置 */}
      {enabled && (
        <div
          data-testid="autoswitch-task-resume-options"
          className="flex flex-col gap-3.5 pt-3.5"
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3" role="radiogroup" aria-label={t("aiWorkbench:relay.resumeModeAria")}>
            {RESUME_MODE_OPTIONS.map((opt) => {
              const active = mode === opt.id;
              return (
                <button
                  key={opt.id}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  data-testid={`resume-mode-${opt.id}`}
                  onClick={() => onPatchImmediate({ autoResumeMode: opt.id })}
                  className="motehalo-focus-ring flex min-w-0 flex-col items-start gap-1 rounded-[10px] px-3 py-2.5 text-left cursor-pointer transition-colors hover:border-[var(--motehalo-border-strong)]"
                  style={{
                    backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                    border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                  }}
                >
                  <div className="flex w-full items-center justify-between gap-1.5">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span
                        className="truncate text-xs font-semibold"
                        style={{ color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)" }}
                      >
                        {opt.label}
                      </span>
                      {opt.badge && (
                        <span
                          className="shrink-0 whitespace-nowrap rounded px-1.5 py-0.5 text-[9px] font-semibold leading-none"
                          style={{
                            backgroundColor: active ? "var(--motehalo-accent)" : "var(--motehalo-surface)",
                            color: active ? "var(--motehalo-on-accent)" : "var(--motehalo-text-tertiary)",
                            border: active ? "1px solid transparent" : "1px solid var(--motehalo-border)",
                          }}
                        >
                          {opt.badge}
                        </span>
                      )}
                    </div>
                    <span
                      aria-hidden="true"
                      className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full transition-colors"
                      style={{
                        backgroundColor: active ? "var(--motehalo-accent)" : "transparent",
                        border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border-strong)",
                        color: "var(--motehalo-on-accent)",
                      }}
                    >
                      {active && <Check size={10} strokeWidth={2.5} />}
                    </span>
                  </div>
                  <span className="text-[11px] leading-4" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {opt.desc}
                  </span>
                </button>
              );
            })}
          </div>

          <div className="grid grid-cols-1 items-start gap-4 md:grid-cols-2">
            <div className="flex min-w-0 flex-col gap-2">
              <div className="flex h-5 items-center justify-between gap-2 text-xs">
                <span className="truncate font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {t("aiWorkbench:relay.maxRelaysTitle")}
                </span>
                <span className="shrink-0 text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {t("aiWorkbench:relay.maxRelaysHint")}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {MAX_RELAY_PRESETS.map((p) => {
                  const active = maxRelays === p.value;
                  return (
                    <button
                      key={p.value}
                      type="button"
                      data-testid={`resume-max-relays-${p.value}`}
                      aria-pressed={active}
                      onClick={() => {
                        setEditingCustomRelay(false);
                        setCustomRelayDraft("");
                        onPatchImmediate({ autoResumeMaxRelays: p.value });
                      }}
                      className="motehalo-focus-ring inline-flex h-8 items-center whitespace-nowrap rounded-[8px] px-2.5 text-xs font-medium cursor-pointer transition-colors hover:border-[var(--motehalo-border-strong)]"
                      style={{
                        backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                        color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                        border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                      }}
                    >
                      {p.label}
                    </button>
                  );
                })}
                <label
                  data-testid="resume-max-relays-custom-box"
                  title={t("aiWorkbench:relay.customRelaysTitle")}
                  className="inline-flex h-8 items-center gap-1 rounded-[8px] px-2.5 text-xs font-medium cursor-text transition-colors focus-within:ring-2 focus-within:ring-[var(--motehalo-accent)]/25"
                  style={{
                    backgroundColor: !isPresetRelay ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                    color: !isPresetRelay ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                    border: !isPresetRelay ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                  }}
                >
                  <input
                    type="text"
                    inputMode="numeric"
                    pattern="[0-9]*"
                    data-testid="resume-max-relays-custom-input"
                    aria-label={t("aiWorkbench:relay.customRelaysAria")}
                    placeholder={t("aiWorkbench:relay.customRelaysPlaceholder")}
                    value={customRelayDraft}
                    onFocus={() => setEditingCustomRelay(true)}
                    onChange={(e) => {
                      const digits = e.target.value.replace(/\D/g, "");
                      if (!digits) {
                        setCustomRelayDraft("");
                        return;
                      }
                      const parsed = Number.parseInt(digits, 10);
                      if (parsed <= 0) {
                        setCustomRelayDraft(digits);
                        return;
                      }
                      const clamped = clampRelayCount(parsed);
                      setCustomRelayDraft(String(clamped));
                      onPatchDebounced({ autoResumeMaxRelays: clamped });
                    }}
                    onBlur={() => {
                      setEditingCustomRelay(false);
                      if (!customRelayDraft) {
                        setCustomRelayDraft(isPresetRelay ? "" : String(maxRelays));
                        return;
                      }
                      const parsed = Number.parseInt(customRelayDraft, 10);
                      const clamped = clampRelayCount(parsed);
                      if (clamped !== maxRelays) {
                        onPatchImmediate({ autoResumeMaxRelays: clamped });
                      }
                      setCustomRelayDraft(MAX_RELAY_PRESET_VALUES.has(clamped) ? "" : String(clamped));
                    }}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        const parsed = Number.parseInt(customRelayDraft, 10);
                        if (Number.isFinite(parsed)) {
                          const clamped = clampRelayCount(parsed);
                          onPatchImmediate({ autoResumeMaxRelays: clamped });
                          setCustomRelayDraft(MAX_RELAY_PRESET_VALUES.has(clamped) ? "" : String(clamped));
                        }
                        e.currentTarget.blur();
                      }
                    }}
                    className="w-10 bg-transparent text-center font-mono text-xs font-medium tabular-nums outline-none placeholder:font-sans placeholder:text-[var(--motehalo-text-tertiary)]"
                    style={{
                      color: !isPresetRelay ? "var(--motehalo-accent-text)" : "var(--motehalo-text-primary)",
                    }}
                  />
                  <span
                    className="select-none text-[11px]"
                    style={{ color: !isPresetRelay ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}
                  >
                    {t("aiWorkbench:relay.relayUnitSuffix")}
                  </span>
                </label>
              </div>
            </div>

            <div className="flex min-w-0 flex-col gap-2">
              <div className="flex h-5 items-center justify-between gap-2 text-xs">
                <span className="truncate font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                  {t("aiWorkbench:relay.includeGitTitle")}
                </span>
                <MoteHaloSwitch
                  checked={includeGit}
                  ariaLabel={t("aiWorkbench:relay.includeGitAria")}
                  onChange={(autoResumeIncludeGit) => onPatchImmediate({ autoResumeIncludeGit })}
                />
              </div>
              <MoteHaloInput
                data-testid="resume-prompt-input"
                className="h-8 text-xs"
                value={tunables.autoResumePrompt ?? ""}
                placeholder={t("aiWorkbench:relay.customPromptPlaceholder")}
                onChange={(e) => onPatchDebounced({ autoResumePrompt: e.target.value })}
              />
            </div>
          </div>
        </div>
      )}
    </section>
  );
};

function buildFallbackRuntimeView(snapshot: PlatformSnapshot): AutoSwitchRuntimeView {
  const active = snapshot.accounts.find((a) => a.id === snapshot.activeAccountId);
  const candidates: AutoSwitchCandidateView[] = [];
  const skipped: AutoSwitchSkippedAccount[] = [];
  for (const acc of snapshot.accounts) {
    if (acc.id === snapshot.activeAccountId) continue;
    const title = acc.projection.title || acc.identity;
    if (!acc.projection.canSwitch || !acc.projection.eligibleForAuto || acc.projection.health === "abnormal") {
      skipped.push({ id: acc.id, title, reason: "abnormal", detail: acc.projection.statusWarning });
      continue;
    }
    candidates.push({
      id: acc.id,
      title,
      subtitle: acc.projection.subtitle,
      planLabel: acc.projection.planLabel,
      primaryMetric: acc.projection.primaryMetric,
      effectivePct: acc.projection.remainingPct,
      reasonTag: acc.projection.unlimited
        ? t("aiWorkbench:relay.unlimitedQuota")
        : t("aiWorkbench:relay.remainingMetric", { metric: acc.projection.primaryMetric }),
    });
  }
  return {
    enabled: false,
    state: candidates.length > 0 ? "monitoring" : "no_candidate",
    detectionMode: "adaptive_poll",
    executionMode: "turn_boundary",
    selectionStrategy: "fefo",
    activeAccountId: active?.id,
    activeTitle: active ? active.projection.title || active.identity : undefined,
    activeMetric: active?.projection.primaryMetric,
    activeHealth: active?.projection.health,
    candidates,
    skipped,
    abnormalCount: skipped.length,
  };
}

export const AutoSwitchRelayQueue: React.FC<{
  readonly snapshot: PlatformSnapshot;
  readonly embedded?: boolean;
  readonly onOpenCandidatePicker?: () => void;
}> = ({ snapshot, embedded = false, onOpenCandidatePicker }) => {
  useAppLocale();
  const privacy = snapshot.globalSettings.privacyMode;
  const view = snapshot.autoSwitchView ?? buildFallbackRuntimeView(snapshot);
  const candidates = view.candidates ?? [];
  const skipped = view.skipped ?? [];
  const topThree = candidates.slice(0, 3);
  const restCount = Math.max(0, candidates.length - topThree.length);
  // @ephemeral-state: 跳过账号明细的临时展开面板，无需跨会话持久化
  const [showSkippedDetail, setShowSkippedDetail] = useState(false);

  const activeAccount = snapshot.accounts.find((a) => a.id === (view.activeAccountId || snapshot.activeAccountId));

  const wrapperClass = embedded
    ? "flex flex-col gap-2.5 px-4 py-3.5"
    : "flex flex-col gap-2.5 rounded-[14px] p-4";
  const wrapperStyle: React.CSSProperties = embedded
    ? { borderTop: "1px solid var(--motehalo-border)" }
    : {
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      };

  return (
    <div data-testid="autoswitch-relay-queue" className={wrapperClass} style={wrapperStyle}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5 text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
          <UserCheck size={13} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
          <span>{t("aiWorkbench:relay.queueTitle")}</span>
          {view.triggerHint && (
            <span className="truncate text-[11px] font-normal" style={{ color: "var(--motehalo-text-tertiary)" }}>
              · {view.triggerHint}
            </span>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
          {onOpenCandidatePicker ? (
            <button
              type="button"
              data-testid="relay-candidates-picker-btn"
              title={t("aiWorkbench:relay.pickerBtnTitle")}
              onClick={onOpenCandidatePicker}
              className="motehalo-focus-ring inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[11px] font-semibold cursor-pointer transition-colors hover:brightness-95"
              style={{
                backgroundColor:
                  candidates.length > 0
                    ? "var(--motehalo-success-soft, rgba(22,163,74,0.11))"
                    : "var(--motehalo-warning-soft, rgba(217,119,6,0.12))",
                color:
                  candidates.length > 0
                    ? "var(--motehalo-success, #16A34A)"
                    : "var(--motehalo-warning, #D97706)",
                border:
                  candidates.length > 0
                    ? "1px solid rgba(22,163,74,0.24)"
                    : "1px solid rgba(217,119,6,0.28)",
              }}
            >
              <span>{t("aiWorkbench:relay.availableCount", { count: candidates.length })}</span>
              <span className="opacity-75">{t("aiWorkbench:relay.customSuffix")}</span>
            </button>
          ) : (
            <MoteHaloBadge tone={candidates.length > 0 ? "success" : "warning"}>
              {t("aiWorkbench:relay.availableCount", { count: candidates.length })}
            </MoteHaloBadge>
          )}
          {(view.quarantinedCount ?? 0) > 0 && (
            <MoteHaloBadge tone="warning">{t("aiWorkbench:relay.quarantinedCount", { count: view.quarantinedCount })}</MoteHaloBadge>
          )}
          {skipped.length > 0 && (
            <button
              type="button"
              data-testid="relay-skipped-toggle"
              onClick={() => setShowSkippedDetail((prev) => !prev)}
              className="motehalo-focus-ring inline-flex items-center gap-0.5 rounded-full px-2 py-0.5 text-[11px] cursor-pointer transition-colors hover:border-[var(--motehalo-border-strong)]"
              style={{
                color: "var(--motehalo-text-secondary)",
                backgroundColor: "var(--motehalo-surface-subtle)",
                border: "1px solid var(--motehalo-border)",
              }}
            >
              <span>{t("aiWorkbench:relay.skippedCount", { count: skipped.length })}</span>
              {showSkippedDetail ? <ChevronUp size={11} /> : <ChevronDown size={11} />}
            </button>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-2 sm:flex-row sm:items-stretch">
        {/* 当前活跃号 */}
        <div
          className="flex min-w-0 flex-col justify-between gap-1.5 rounded-[10px] px-3 py-2.5 sm:w-[224px] sm:shrink-0"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          <div className="flex items-center justify-between gap-1.5">
            <span className="inline-flex items-center gap-1.5 text-[10px] font-semibold" style={{ color: "var(--motehalo-text-tertiary)" }}>
              <span
                className="h-1.5 w-1.5 rounded-full"
                style={{ backgroundColor: view.activeTitle || activeAccount ? "var(--motehalo-success)" : "var(--motehalo-border-strong)" }}
              />
              {t("aiWorkbench:relay.currentDuty")}
            </span>
            {activeAccount?.projection.planLabel && (
              <MoteHaloBadge tone="accent">{activeAccount.projection.planLabel}</MoteHaloBadge>
            )}
          </div>
          {view.activeTitle || activeAccount ? (
            <>
              <div className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                {maskIdentity(
                  view.activeTitle || activeAccount?.projection.title || activeAccount?.identity || "",
                  privacy,
                )}
              </div>
              <div
                className="flex items-center justify-between gap-1.5 font-mono text-[11px] tabular-nums"
                style={{ color: "var(--motehalo-text-secondary)" }}
              >
                <span>{t("aiWorkbench:relay.remainingMetric", { metric: view.activeMetric || activeAccount?.projection.primaryMetric || "--" })}</span>
                {activeAccount?.projection.resetHint && (
                  <span className="text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                    {activeAccount.projection.resetHint}
                  </span>
                )}
              </div>
            </>
          ) : (
            <div className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
              {t("aiWorkbench:relay.noActiveAccount")}
            </div>
          )}
        </div>

        <div className="hidden shrink-0 items-center justify-center sm:flex">
          <span
            className="flex h-6 w-6 items-center justify-center rounded-full"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
              color: "var(--motehalo-text-tertiary)",
            }}
          >
            <ArrowRight size={12} />
          </span>
        </div>

        {/* Top-3 顺位候选（后端真值） */}
        {topThree.length === 0 ? (
          <div
            className="flex min-h-[72px] min-w-0 flex-1 items-center justify-center gap-2.5 rounded-[10px] px-4 py-3 text-left"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px dashed var(--motehalo-border-strong)",
            }}
          >
            <Users size={15} className="shrink-0" style={{ color: "var(--motehalo-text-tertiary)" }} />
            <div className="min-w-0">
              <div className="text-xs font-medium" style={{ color: "var(--motehalo-text-secondary)" }}>
                {t("aiWorkbench:relay.noCandidateTitle")}
              </div>
              <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:relay.noCandidateHint")}
              </div>
            </div>
          </div>
        ) : (
          <div className="grid min-w-0 flex-1 grid-cols-1 gap-2 sm:grid-cols-3">
            {topThree.map((item, idx) => (
              <div
                key={item.id}
                data-testid={`relay-candidate-${idx + 1}`}
                className="flex min-w-0 flex-col justify-between gap-1.5 rounded-[10px] px-3 py-2.5"
                style={{
                  backgroundColor: idx === 0 ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                  border: idx === 0 ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                }}
              >
                <div className="flex items-center justify-between gap-1">
                  <span
                    className="inline-flex min-w-0 items-center gap-1 text-[10px] font-semibold"
                    style={{ color: idx === 0 ? "var(--motehalo-accent-text)" : "var(--motehalo-text-tertiary)" }}
                  >
                    <span className="shrink-0">{idx === 0 ? t("aiWorkbench:relay.rankFirst") : t("aiWorkbench:relay.rankNth", { rank: idx + 1 })}</span>
                    {item.prewarmed && (
                      <span
                        data-testid={`relay-prewarmed-${idx + 1}`}
                        title={t("aiWorkbench:relay.prewarmedTitle")}
                        className="inline-flex shrink-0 items-center gap-0.5 rounded px-1 py-0.5 text-[9px] leading-none"
                        style={{ backgroundColor: "var(--motehalo-success-soft, rgba(22,163,74,0.12))", color: "var(--motehalo-success)" }}
                      >
                        <Flame size={9} />
                        {t("aiWorkbench:relay.prewarmedBadge")}
                      </span>
                    )}
                  </span>
                  <span
                    className="shrink-0 font-mono text-[11px] font-semibold tabular-nums"
                    style={{ color: "var(--motehalo-text-primary)" }}
                  >
                    {item.primaryMetric}
                  </span>
                </div>
                <div className="truncate text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                  {maskIdentity(item.title, privacy)}
                </div>
                <div className="truncate text-[10px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {item.reasonTag}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {restCount > 0 && (
        <div className="flex items-center justify-end gap-2 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          <span>{t("aiWorkbench:relay.moreCandidates", { count: restCount })}</span>
          {onOpenCandidatePicker && (
            <button
              type="button"
              onClick={onOpenCandidatePicker}
              className="cursor-pointer font-medium hover:underline"
              style={{ color: "var(--motehalo-accent-text)" }}
            >
              {t("aiWorkbench:relay.manageCandidatesBtn")}
            </button>
          )}
        </div>
      )}

      {showSkippedDetail && skipped.length > 0 && (
        <div
          data-testid="relay-skipped-list"
          className="flex flex-wrap gap-1.5 pt-2.5 text-[11px]"
          style={{ borderTop: "1px solid var(--motehalo-border)" }}
        >
          {skipped.map((sk) => (
            <span
              key={sk.id}
              className="inline-flex items-center gap-1 rounded-[8px] px-2 py-0.5"
              style={{
                backgroundColor: "var(--motehalo-surface-subtle)",
                border: "1px solid var(--motehalo-border)",
                color: "var(--motehalo-text-secondary)",
              }}
            >
              <span className="max-w-[120px] truncate font-medium">{maskIdentity(sk.title, privacy)}</span>
              <span style={{ color: "var(--motehalo-text-tertiary)" }}>· {sk.detail || sk.reason}</span>
            </span>
          ))}
        </div>
      )}
    </div>
  );
};
