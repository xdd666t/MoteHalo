import React, { useEffect, useMemo, useRef, useState } from "react";
import { FlaskConical, History, Loader2, Repeat, SlidersHorizontal, X } from "lucide-react";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSwitch, showMoteHaloToast } from "@motehalo/core-design-system";
import { useTraceBool } from "@motehalo/app-desktop-ipc";
import {
  automationAdvancedOpenTraceKey,
  maskIdentity,
  useAIPlatformPlugin,
  useAIStore,
  type AutoSwitchDryRunResult,
  type AutoSwitchExecutionMode,
  type AutoSwitchGuardTunables,
  type AutoSwitchSelectionStrategy,
  type PercentAutoSwitchConfig,
  type PlatformSnapshot,
} from "@motehalo/ai-sdk";
import { DefaultPercentAutoSwitchConfig, type AutoCheckinBrief } from "../PlatformAutoGuardSection";
import { AutoSwitchCandidatePickerModal } from "./AutoSwitchCandidatePickerModal";
import { AutoSwitchRelayQueue } from "./AutoSwitchRelayPreview";
import { AutoSwitchLastEventStrip, AutoSwitchStormBanner } from "./AutoSwitchStatusBanners";
import { AutomationConfigBody } from "./AutomationConfigBody";

export interface AutomationPanelProps {
  readonly platform: string;
  readonly snapshot: PlatformSnapshot;
  readonly onOpenSettings?: () => void;
}

const EMPTY_CANDIDATE_IDS: readonly string[] = [];

function resolveSettingsSectionKey(settings: Record<string, unknown>): "autoSwitch" | "autoGuard" | "alert" {
  if ("alert" in settings && !("autoSwitch" in settings)) return "alert";
  if ("autoGuard" in settings && !("autoSwitch" in settings)) return "autoGuard";
  return "autoSwitch";
}

function readAutoSwitchRaw(settings: Record<string, unknown>): Record<string, unknown> {
  const raw = settings[resolveSettingsSectionKey(settings)];
  return raw && typeof raw === "object" ? (raw as Record<string, unknown>) : {};
}

function resolveExecutionMode(raw: Record<string, unknown>): AutoSwitchExecutionMode {
  return raw.executionMode === "immediate_restart" ? "immediate_restart" : "turn_boundary";
}

function readAutoSwitchConfig(settings: Record<string, unknown>): PercentAutoSwitchConfig {
  const raw = readAutoSwitchRaw(settings) as Partial<PercentAutoSwitchConfig>;
  return {
    ...DefaultPercentAutoSwitchConfig,
    ...raw,
    executionMode: resolveExecutionMode(raw as Record<string, unknown>),
  };
}

function readAutoCheckin(settings: Record<string, unknown>): AutoCheckinBrief | undefined {
  const raw = settings.autoCheckin as Partial<AutoCheckinBrief> | undefined;
  if (!raw || typeof raw !== "object") return undefined;
  return {
    enabled: Boolean(raw.enabled),
    startTime: typeof raw.startTime === "string" && raw.startTime ? raw.startTime : "08:30",
    endTime: typeof raw.endTime === "string" && raw.endTime ? raw.endTime : "10:30",
  };
}

function formatEtaLabel(etaSeconds?: number): string {
  if (!etaSeconds || etaSeconds <= 0) return "";
  if (etaSeconds < 60) return `预计 <1m 触阈`;
  const mins = Math.round(etaSeconds / 60);
  if (mins < 60) return `预计 ${mins}m 触阈`;
  const hrs = Math.floor(mins / 60);
  const rem = mins % 60;
  return rem > 0 ? `预计 ${hrs}h${rem}m 触阈` : `预计 ${hrs}h 触阈`;
}

function formatPlannedAction(action: string): string {
  if (action === "sync_idle_credentials") return "客户端未运行 · 静默同步凭据不弹窗";
  if (action === "turn_boundary_wait") return "等待本轮结束安全重启（绝不中途硬杀）";
  if (action === "immediate_restart") return "验活后立即重启客户端";
  return "不执行切号";
}

export const AutomationPanel: React.FC<AutomationPanelProps> = ({
  platform,
  snapshot,
  onOpenSettings,
}) => {
  const plugin = useAIPlatformPlugin(platform);
  const updatePlatformSettings = useAIStore((s) => s.updatePlatformSettings);
  const dryRunAutoSwitch = useAIStore((s) => s.dryRunAutoSwitch);
  const resetAutoSwitchGuard = useAIStore((s) => s.resetAutoSwitchGuard);
  const openDialog = useAIStore((s) => s.openDialog);
  const [advancedOpen, setAdvancedOpen] = useTraceBool(automationAdvancedOpenTraceKey(platform) as never);

  const initialSettings = (snapshot.platformSettings ?? {}) as Record<string, unknown>;
  // @ephemeral-state: 表单防抖草稿，每次修改自动落盘同步至后端
  const [draftSettings, setDraftSettings] = useState<Record<string, unknown>>(initialSettings);
  // @ephemeral-state: 异步保存进行中微指示
  const [savingGuard, setSavingGuard] = useState(false);
  // @ephemeral-state: 演练测试结果横幅，关闭页面即释放
  const [dryRunResult, setDryRunResult] = useState<AutoSwitchDryRunResult | null>(null);
  // @ephemeral-state: 演练 RPC 执行中标记
  const [dryRunning, setDryRunning] = useState(false);
  // @ephemeral-state: 解除熔断 RPC 执行中标记
  const [resettingStorm, setResettingStorm] = useState(false);
  // @ephemeral-state: 自定义候选账号选择弹窗开关，关闭即释放
  const [candidatePickerOpen, setCandidatePickerOpen] = useState(false);

  const dirtyRef = useRef(false);
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const latestRef = useRef<Record<string, unknown>>(initialSettings);

  useEffect(() => {
    if (!dirtyRef.current) {
      const next = (snapshot.platformSettings ?? {}) as Record<string, unknown>;
      setDraftSettings(next);
      latestRef.current = next;
    }
  }, [snapshot.platformSettings]);

  useEffect(() => {
    setDryRunResult(null);
    setCandidatePickerOpen(false);
  }, [platform]);

  useEffect(() => () => { if (debounceTimerRef.current) clearTimeout(debounceTimerRef.current); }, []);

  const persistPlatformSettings = async (next: Record<string, unknown>) => {
    latestRef.current = next;
    dirtyRef.current = true;
    setSavingGuard(true);
    try {
      await updatePlatformSettings(platform, next);
      dirtyRef.current = false;
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "保存自动切号策略失败");
    } finally {
      setSavingGuard(false);
    }
  };

  const mergeSection = (prev: Record<string, unknown>, patch: Record<string, unknown>) => {
    const key = resolveSettingsSectionKey(prev);
    const base =
      key === "alert"
        ? { ...readAutoSwitchRaw(prev) }
        : { ...readAutoSwitchConfig(prev), ...readAutoSwitchRaw(prev) };
    return { ...prev, [key]: { ...base, ...patch } };
  };

  const patchSectionImmediate = (patch: Record<string, unknown>) => {
    if (debounceTimerRef.current) {
      clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    const next = mergeSection(latestRef.current, patch);
    setDraftSettings(next);
    void persistPlatformSettings(next);
  };

  const patchSectionDebounced = (patch: Record<string, unknown>) => {
    const next = mergeSection(latestRef.current, patch);
    latestRef.current = next;
    dirtyRef.current = true;
    setDraftSettings(next);
    if (debounceTimerRef.current) clearTimeout(debounceTimerRef.current);
    debounceTimerRef.current = setTimeout(() => {
      debounceTimerRef.current = null;
      void persistPlatformSettings(latestRef.current);
    }, 400);
  };

  const autoSwitchUnsupported = Boolean(snapshot.descriptor.autoSwitchUnsupported);
  const supportsTaskResume = Boolean(snapshot.descriptor.supportsTaskResume);
  const displayName = plugin?.displayName ?? snapshot.descriptor.displayName ?? platform;
  const accent = plugin?.brandColorLight ?? snapshot.descriptor.brandColorLight ?? "var(--motehalo-accent)";
  const privacy = snapshot.globalSettings.privacyMode;
  const scopedGroups = useMemo(
    () => snapshot.groups.filter((g) => g.platform.trim().toLowerCase() === platform.trim().toLowerCase()),
    [platform, snapshot.groups],
  );
  const scopedTags = useMemo(
    () => snapshot.tags.filter((t) => t.platform.trim().toLowerCase() === platform.trim().toLowerCase()),
    [platform, snapshot.tags],
  );

  const rawSection = readAutoSwitchRaw(draftSettings);
  const config = readAutoSwitchConfig(draftSettings);
  const enabled = Boolean(rawSection.autoSwitchEnabled);
  const execMode = resolveExecutionMode(rawSection);
  const selectionStrategy: AutoSwitchSelectionStrategy =
    rawSection.selectionStrategy === "max_quota" || rawSection.selectionStrategy === "priority"
      ? rawSection.selectionStrategy
      : "fefo";
  const scopeMode: "all" | "group" | "selected" =
    rawSection.scopeMode === "group" || rawSection.scopeMode === "selected" ? rawSection.scopeMode : "all";
  const candidateGroupId = typeof rawSection.candidateGroupId === "string" ? rawSection.candidateGroupId : "";
  const candidateAccountIds = useMemo(
    () => (Array.isArray(rawSection.candidateAccountIds) ? (rawSection.candidateAccountIds as string[]) : EMPTY_CANDIDATE_IDS),
    [rawSection.candidateAccountIds],
  );
  const tunables = useMemo<AutoSwitchGuardTunables>(() => {
    const raw = rawSection as AutoSwitchGuardTunables;
    return {
      selectionStrategy,
      executionMode: execMode,
      cooldownSeconds: raw.cooldownSeconds,
      urgentBypassCooldown: raw.urgentBypassCooldown,
      minCandidateRemaining: raw.minCandidateRemaining,
      failQuarantineMinutes: raw.failQuarantineMinutes,
      autoResumeEnabled: raw.autoResumeEnabled,
      autoResumeMode: raw.autoResumeMode,
      autoResumePrompt: raw.autoResumePrompt,
      autoResumeMaxRelays: raw.autoResumeMaxRelays,
      autoResumeIncludeGit: raw.autoResumeIncludeGit,
      debugLogEnabled: Boolean(raw.debugLogEnabled),
    };
  }, [rawSection, selectionStrategy, execMode]);

  const view = snapshot.autoSwitchView;
  const isRealtimeWatcher = view?.detectionMode === "realtime_watcher";
  const candidateCount = view ? (view.candidates?.length ?? 0) : Math.max(0, snapshot.summary.healthy - 1);
  const etaLabel = formatEtaLabel(view?.etaSeconds);
  const autoCheckin = snapshot.descriptor.supportsCheckin ? readAutoCheckin(draftSettings) : undefined;

  const executionLabels: Record<string, string> = {
    verifying: "正在验活",
    switching: "正在切换",
    confirming: "正在核对目标凭据",
    paused: "已暂停 · 需要处理",
    refresh_blocked: "等待远端核验",
    retry_wait: "等待复查",
  };
  const executionLabel = view && executionLabels[view.state];
  const statusBadge = !enabled
    ? { tone: "neutral" as const, text: "未开启", dot: false }
    : executionLabel
      ? { tone: "warning" as const, text: executionLabel, dot: true }
      : view?.state === "storm_cooldown" || view?.stormActive
        ? { tone: "warning" as const, text: `熔断退避 · ${view?.cooldownRemainingSec ?? 0}s`, dot: true }
        : view?.state === "waiting_turn_end"
          ? { tone: "warning" as const, text: view.pendingTurnWaitSec ? `等待本轮结束 · ${view.pendingTurnWaitSec}s` : "已暂缓 · 等待会话结束", dot: true }
          : view?.state === "cooldown"
            ? { tone: "neutral" as const, text: `冷却中 · ${view.cooldownRemainingSec ?? 0}s`, dot: false }
            : candidateCount === 0
              ? { tone: "warning" as const, text: "已开启 · 待补健康号", dot: true }
              : { tone: "success" as const, text: isRealtimeWatcher ? "运行中 · 实时监听" : "运行中 · 自适应监测", dot: true };

  const hasStormAlert = Boolean(
    view?.enabled &&
      (view.stormActive || view.state === "paused" || view.state === "retry_wait" || view.state === "refresh_blocked"),
  );
  const hasLastEvent = Boolean(view?.lastEvent && !(view?.stormActive && view.lastEvent.kind === "storm_tripped"));
  const hasInlineFeedback = hasStormAlert || hasLastEvent || Boolean(dryRunResult);

  const handleDryRun = async () => {
    setDryRunning(true);
    try {
      setDryRunResult(await dryRunAutoSwitch(platform));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "演练检测失败");
    } finally {
      setDryRunning(false);
    }
  };

  const handleResetStorm = async () => {
    setResettingStorm(true);
    try {
      await resetAutoSwitchGuard(platform);
      showMoteHaloToast("已解除自动切号熔断并重置候选隔离");
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : "解除熔断失败");
    } finally {
      setResettingStorm(false);
    }
  };

  return (
    <div className="flex flex-col gap-3" data-testid={`automation-panel-${platform}`}>
      {/* 顶部总控与实时接力驾驶舱 */}
      <section
        className="flex flex-col rounded-[14px]"
        style={{
          backgroundColor: "var(--motehalo-surface)",
          border: "1px solid var(--motehalo-border)",
          boxShadow: "var(--motehalo-shadow-card)",
        }}
      >
        <div className="flex flex-wrap items-center justify-between gap-2.5 px-4 py-3.5">
          <div className="flex min-w-0 items-center gap-2.5">
            {!autoSwitchUnsupported && (
              <MoteHaloSwitch
                checked={enabled}
                ariaLabel={`开启 ${displayName} 自动切号`}
                onChange={(v) => patchSectionImmediate({ autoSwitchEnabled: v })}
              />
            )}
            <span
              className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px]"
              style={{ backgroundColor: "var(--motehalo-accent-soft)", color: accent }}
            >
              <Repeat size={14} />
            </span>
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <h3 className="text-[13px] font-semibold tracking-tight" style={{ color: "var(--motehalo-text-primary)" }}>
                {displayName} 自动切号
              </h3>
              {!autoSwitchUnsupported && (
                <MoteHaloBadge tone={statusBadge.tone} dot={statusBadge.dot}>
                  {statusBadge.text}
                </MoteHaloBadge>
              )}
              {enabled && etaLabel && (
                <span className="font-mono text-[11px] tabular-nums" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  {etaLabel}
                </span>
              )}
              {savingGuard && (
                <span className="inline-flex items-center gap-1 text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
                  <Loader2 size={11} className="animate-spin" />
                  同步中
                </span>
              )}
            </div>
          </div>

          {!autoSwitchUnsupported && (
            <div className="flex items-center gap-1.5">
              <MoteHaloButton
                size="sm"
                variant="secondary"
                disabled={dryRunning}
                data-testid="guard-dryrun-btn"
                icon={dryRunning ? <Loader2 size={12} className="animate-spin" /> : <FlaskConical size={12} />}
                onClick={() => void handleDryRun()}
              >
                演练
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<History size={12} />}
                onClick={() => openDialog({ kind: "history", platform })}
              >
                记录
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<SlidersHorizontal size={12} />}
                onClick={() => openDialog({ kind: "refresh_strategy", scope: platform })}
              >
                刷新策略
              </MoteHaloButton>
            </div>
          )}
        </div>

        {autoSwitchUnsupported ? (
          <div
            data-testid="autoguard-unsupported-notice"
            className="mx-4 mb-4 rounded-[10px] px-4 py-6 text-center text-xs"
            style={{ backgroundColor: "var(--motehalo-surface-subtle)", color: "var(--motehalo-text-tertiary)" }}
          >
            {displayName} 账号不直接持有可评估的配额余额，请在账号列表中手动切换或前往关联平台配置自动切号。
          </div>
        ) : (
          <>
            {hasInlineFeedback && (
              <div className="flex flex-col gap-2 px-4 pb-3">
                <AutoSwitchStormBanner view={snapshot.autoSwitchView} resetting={resettingStorm} onReset={() => void handleResetStorm()} />
                <AutoSwitchLastEventStrip view={snapshot.autoSwitchView} privacy={privacy} />
                {dryRunResult && (
                  <div
                    data-testid="guard-dryrun-result"
                    className="flex flex-wrap items-center justify-between gap-2 rounded-[9px] px-3 py-2 text-xs"
                    style={{
                      backgroundColor: "var(--motehalo-accent-soft)",
                      border: "1px solid var(--motehalo-accent)",
                      color: "var(--motehalo-text-primary)",
                    }}
                  >
                    <div className="flex min-w-0 flex-wrap items-center gap-2">
                      <FlaskConical size={13} style={{ color: "var(--motehalo-accent)" }} className="shrink-0" />
                      <span>
                        {dryRunResult.wouldTriggerNow
                          ? `当前已命中触发条件（${dryRunResult.triggerReason || "低额"}）`
                          : "当前未触阈（监控正常）"}
                        {dryRunResult.blockedReason ? ` · ${dryRunResult.blockedReason}` : ""}
                        {dryRunResult.nextCandidate
                          ? ` · 下一棒：${maskIdentity(dryRunResult.nextCandidate.title, privacy)}（${dryRunResult.nextCandidate.primaryMetric}${dryRunResult.nextCandidate.prewarmed ? " · 已预热" : ""}）`
                          : ""}
                        {` · 执行方式：${formatPlannedAction(dryRunResult.plannedAction)}`}
                      </span>
                    </div>
                    <button
                      type="button"
                      aria-label="关闭演练结果"
                      onClick={() => setDryRunResult(null)}
                      className="cursor-pointer p-0.5"
                      style={{ color: "var(--motehalo-text-secondary)" }}
                    >
                      <X size={13} />
                    </button>
                  </div>
                )}
              </div>
            )}

            <AutoSwitchRelayQueue
              embedded
              snapshot={snapshot}
              onOpenCandidatePicker={() => setCandidatePickerOpen(true)}
            />
          </>
        )}
      </section>

      {!autoSwitchUnsupported && (
        <>
          <AutomationConfigBody
            platform={platform}
            displayName={displayName}
            snapshot={snapshot}
            plugin={plugin}
            draftSettings={draftSettings}
            scopedGroups={scopedGroups}
            privacy={privacy}
            savingGuard={savingGuard}
            config={config}
            scopeMode={scopeMode}
            candidateGroupId={candidateGroupId}
            candidateAccountIds={candidateAccountIds}
            selectionStrategy={selectionStrategy}
            execMode={execMode}
            supportsTaskResume={supportsTaskResume}
            tunables={tunables}
            isRealtimeWatcher={isRealtimeWatcher}
            autoCheckin={autoCheckin}
            advancedOpen={advancedOpen}
            onOpenCandidatePicker={() => setCandidatePickerOpen(true)}
            onSaveAll={async (merged) => {
              setDraftSettings(merged);
              await persistPlatformSettings(merged);
            }}
            onPatchImmediate={patchSectionImmediate}
            onPatchDebounced={patchSectionDebounced}
            onOpenRefreshStrategy={() => openDialog({ kind: "refresh_strategy", scope: platform })}
            onOpenCheckinSettings={() =>
              onOpenSettings ? onOpenSettings() : openDialog({ kind: "settings", platform, initialTab: "checkin" })
            }
            onToggleAdvanced={setAdvancedOpen}
          />

          <AutoSwitchCandidatePickerModal
            open={candidatePickerOpen}
            onClose={() => setCandidatePickerOpen(false)}
            displayName={displayName}
            accounts={snapshot.accounts}
            groups={scopedGroups}
            tags={scopedTags}
            tierFilterOptions={plugin?.tierFilterOptions}
            activeAccountId={view?.activeAccountId || snapshot.activeAccountId}
            runtimeView={view}
            scopeMode={scopeMode}
            candidateGroupId={candidateGroupId}
            selectedAccountIds={candidateAccountIds}
            privacyMode={privacy}
            onApplySelected={(ids) =>
              patchSectionImmediate({ scopeMode: "selected", candidateGroupId, candidateAccountIds: [...ids] })
            }
            onResetAll={() => patchSectionImmediate({ scopeMode: "all", candidateGroupId: "" })}
          />
        </>
      )}
    </div>
  );
};
