import React, { useEffect, useMemo, useRef, useState } from "react";
import { FlaskConical, History, Loader2, Repeat, SlidersHorizontal, X } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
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
  if (etaSeconds < 60) return t("aiWorkbench:automation.etaUnderMin");
  const mins = Math.round(etaSeconds / 60);
  if (mins < 60) return t("aiWorkbench:automation.etaMins", { mins });
  const hrs = Math.floor(mins / 60);
  const rem = mins % 60;
  return rem > 0 ? t("aiWorkbench:automation.etaHoursMins", { hrs, rem }) : t("aiWorkbench:automation.etaHours", { hrs });
}

function formatPlannedAction(action: string): string {
  if (action === "sync_idle_credentials") return t("aiWorkbench:automation.actionSyncIdle");
  if (action === "turn_boundary_wait") return t("aiWorkbench:automation.actionTurnWait");
  if (action === "immediate_restart") return t("aiWorkbench:automation.actionImmediate");
  return t("aiWorkbench:automation.actionNone");
}

function resolveAutomationStatusBadge(
  enabled: boolean,
  view: PlatformSnapshot["autoSwitchView"],
  candidateCount: number,
  isRealtimeWatcher: boolean,
): { readonly tone: "neutral" | "warning" | "success"; readonly text: string; readonly dot: boolean } {
  if (!enabled) return { tone: "neutral", text: t("aiWorkbench:automation.statusOff"), dot: false };
  const executionLabels: Record<string, string> = {
    verifying: t("aiWorkbench:automation.execVerifying"),
    switching: t("aiWorkbench:automation.execSwitching"),
    confirming: t("aiWorkbench:automation.execConfirming"),
    paused: t("aiWorkbench:automation.execPaused"),
    refresh_blocked: t("aiWorkbench:automation.execRefreshBlocked"),
    retry_wait: t("aiWorkbench:automation.execRetryWait"),
  };
  const executionLabel = view && executionLabels[view.state];
  if (executionLabel) return { tone: "warning", text: executionLabel, dot: true };
  if (view?.state === "storm_cooldown" || view?.stormActive) {
    return { tone: "warning", text: t("aiWorkbench:automation.statusStorm", { sec: view?.cooldownRemainingSec ?? 0 }), dot: true };
  }
  if (view?.state === "waiting_turn_end") {
    const text = view.pendingTurnWaitSec
      ? t("aiWorkbench:automation.statusTurnWaitSec", { sec: view.pendingTurnWaitSec })
      : t("aiWorkbench:automation.statusTurnWait");
    return { tone: "warning", text, dot: true };
  }
  if (view?.state === "cooldown") {
    return { tone: "neutral", text: t("aiWorkbench:automation.statusCooldown", { sec: view.cooldownRemainingSec ?? 0 }), dot: false };
  }
  if (candidateCount === 0) return { tone: "warning", text: t("aiWorkbench:automation.statusNoCandidate"), dot: true };
  return {
    tone: "success",
    text: isRealtimeWatcher ? t("aiWorkbench:automation.statusRunningRealtime") : t("aiWorkbench:automation.statusRunningPoll"),
    dot: true,
  };
}

function useAutomationDraftSync(
  platform: string,
  snapshotSettings: Record<string, unknown>,
  updatePlatformSettings: (platform: string, next: Record<string, unknown>) => Promise<unknown>,
) {
  // @ephemeral-state: 表单防抖草稿，每次修改自动落盘同步至后端
  const [draftSettings, setDraftSettings] = useState<Record<string, unknown>>(snapshotSettings);
  // @ephemeral-state: 异步保存进行中微指示
  const [savingGuard, setSavingGuard] = useState(false);

  const platformRef = useRef(platform);
  const pendingPlatformRef = useRef<string | null>(null);
  const dirtyRef = useRef(false);
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const latestRef = useRef<Record<string, unknown>>(snapshotSettings);
  const snapshotRef = useRef<Record<string, unknown>>(snapshotSettings);
  const updateFnRef = useRef(updatePlatformSettings);

  snapshotRef.current = snapshotSettings;
  updateFnRef.current = updatePlatformSettings;

  const persistForPlatform = async (targetPlatform: string, next: Record<string, unknown>) => {
    const isCurrent = targetPlatform === platformRef.current;
    if (isCurrent) {
      latestRef.current = next;
      dirtyRef.current = true;
      setSavingGuard(true);
    }
    try {
      await updateFnRef.current(targetPlatform, next);
      if (targetPlatform === platformRef.current && latestRef.current === next) {
        dirtyRef.current = false;
      }
    } catch (err) {
      showMoteHaloToast(
        err instanceof Error ? err.message : t("aiWorkbench:automation.saveFailedToast"),
        { tone: "error" },
      );
      if (targetPlatform === platformRef.current) {
        dirtyRef.current = false;
        latestRef.current = snapshotRef.current;
        setDraftSettings(snapshotRef.current);
      }
    } finally {
      if (targetPlatform === platformRef.current) {
        setSavingGuard(false);
      }
    }
  };

  const flushPending = () => {
    if (debounceTimerRef.current) {
      clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    const pendingPlatform = pendingPlatformRef.current;
    if (!pendingPlatform) return;
    pendingPlatformRef.current = null;
    const payload = latestRef.current;
    void persistForPlatform(pendingPlatform, payload);
  };

  useEffect(() => {
    platformRef.current = platform;
    dirtyRef.current = false;
    pendingPlatformRef.current = null;
    latestRef.current = snapshotRef.current;
    setDraftSettings(snapshotRef.current);
    setSavingGuard(false);
    return () => {
      flushPending();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [platform]);

  useEffect(() => {
    if (platformRef.current !== platform || dirtyRef.current) return;
    setDraftSettings(snapshotSettings);
    latestRef.current = snapshotSettings;
  }, [platform, snapshotSettings]);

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
    pendingPlatformRef.current = null;
    const next = mergeSection(latestRef.current, patch);
    setDraftSettings(next);
    void persistForPlatform(platform, next);
  };

  const patchSectionDebounced = (patch: Record<string, unknown>) => {
    const next = mergeSection(latestRef.current, patch);
    latestRef.current = next;
    dirtyRef.current = true;
    pendingPlatformRef.current = platform;
    setDraftSettings(next);
    if (debounceTimerRef.current) clearTimeout(debounceTimerRef.current);
    debounceTimerRef.current = setTimeout(() => {
      debounceTimerRef.current = null;
      const targetPlat = pendingPlatformRef.current;
      pendingPlatformRef.current = null;
      if (targetPlat) void persistForPlatform(targetPlat, latestRef.current);
    }, 400);
  };

  const saveAll = async (merged: Record<string, unknown>) => {
    if (debounceTimerRef.current) {
      clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    pendingPlatformRef.current = null;
    setDraftSettings(merged);
    await persistForPlatform(platform, merged);
  };

  return { draftSettings, savingGuard, saveAll, patchSectionImmediate, patchSectionDebounced };
}

export const AutomationPanel: React.FC<AutomationPanelProps> = ({
  platform,
  snapshot,
  onOpenSettings,
}) => {
  useAppLocale();
  const plugin = useAIPlatformPlugin(platform);
  const updatePlatformSettings = useAIStore((s) => s.updatePlatformSettings);
  const dryRunAutoSwitch = useAIStore((s) => s.dryRunAutoSwitch);
  const resetAutoSwitchGuard = useAIStore((s) => s.resetAutoSwitchGuard);
  const openDialog = useAIStore((s) => s.openDialog);
  const [advancedOpen, setAdvancedOpen] = useTraceBool(automationAdvancedOpenTraceKey(platform) as never);

  const initialSettings = (snapshot.platformSettings ?? {}) as Record<string, unknown>;
  const { draftSettings, savingGuard, saveAll, patchSectionImmediate, patchSectionDebounced } =
    useAutomationDraftSync(platform, initialSettings, updatePlatformSettings);
  // @ephemeral-state: 演练测试结果横幅，关闭页面即释放
  const [dryRunResult, setDryRunResult] = useState<AutoSwitchDryRunResult | null>(null);
  // @ephemeral-state: 演练 RPC 执行中标记
  const [dryRunning, setDryRunning] = useState(false);
  // @ephemeral-state: 解除熔断 RPC 执行中标记
  const [resettingStorm, setResettingStorm] = useState(false);
  // @ephemeral-state: 自定义候选账号选择弹窗开关，关闭即释放
  const [candidatePickerOpen, setCandidatePickerOpen] = useState(false);

  useEffect(() => {
    setDryRunResult(null);
    setCandidatePickerOpen(false);
  }, [platform]);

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

  const statusBadge = resolveAutomationStatusBadge(enabled, view, candidateCount, isRealtimeWatcher);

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
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:automation.dryRunFailedToast"));
    } finally {
      setDryRunning(false);
    }
  };

  const handleResetStorm = async () => {
    setResettingStorm(true);
    try {
      await resetAutoSwitchGuard(platform);
      showMoteHaloToast(t("aiWorkbench:automation.stormResetDoneToast"));
    } catch (err) {
      showMoteHaloToast(err instanceof Error ? err.message : t("aiWorkbench:automation.stormResetFailedToast"));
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
                ariaLabel={t("aiWorkbench:automation.toggleAria", { name: displayName })}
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
                {t("aiWorkbench:automation.panelTitle", { name: displayName })}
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
                  {t("aiWorkbench:automation.syncing")}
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
                {t("aiWorkbench:automation.dryRunBtn")}
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<History size={12} />}
                onClick={() => openDialog({ kind: "history", platform })}
              >
                {t("aiWorkbench:automation.historyBtn")}
              </MoteHaloButton>
              <MoteHaloButton
                size="sm"
                variant="secondary"
                icon={<SlidersHorizontal size={12} />}
                onClick={() => openDialog({ kind: "refresh_strategy", scope: platform })}
              >
                {t("aiWorkbench:automation.strategyBtn")}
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
            {t("aiWorkbench:automation.unsupportedNotice", { name: displayName })}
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
                      <FlaskConical size={13} style={{ color: "var(--motehalo-accent-text)" }} className="shrink-0" />
                      <span>
                        {dryRunResult.wouldTriggerNow
                          ? t("aiWorkbench:automation.dryRunHit", { reason: dryRunResult.triggerReason || t("aiWorkbench:automation.dryRunLowQuota") })
                          : t("aiWorkbench:automation.dryRunMiss")}
                        {dryRunResult.blockedReason ? ` · ${dryRunResult.blockedReason}` : ""}
                        {dryRunResult.nextCandidate
                          ? t("aiWorkbench:automation.dryRunNext", {
                              title: maskIdentity(dryRunResult.nextCandidate.title, privacy),
                              metric: dryRunResult.nextCandidate.primaryMetric,
                              prewarmed: dryRunResult.nextCandidate.prewarmed ? t("aiWorkbench:automation.dryRunPrewarmed") : "",
                            })
                          : ""}
                        {t("aiWorkbench:automation.dryRunAction", { action: formatPlannedAction(dryRunResult.plannedAction) })}
                      </span>
                    </div>
                    <button
                      type="button"
                      aria-label={t("aiWorkbench:automation.closeDryRunAria")}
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
            onSaveAll={saveAll}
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
