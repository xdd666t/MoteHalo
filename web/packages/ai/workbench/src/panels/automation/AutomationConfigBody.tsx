import React from "react";
import { Activity, CalendarCheck2, FlaskConical, X } from "lucide-react";
import {
  maskIdentity,
  type AccountGroup,
  type AIPlatformClientPlugin,
  type AutoSwitchDryRunResult,
  type AutoSwitchExecutionMode,
  type AutoSwitchGuardTunables,
  type AutoSwitchSelectionStrategy,
  type PercentAutoSwitchConfig,
  type PlatformSnapshot,
} from "@mote/ai-sdk";
import {
  AutoGuardAdvancedSection,
  AutoGuardExecutionModeSelector,
  AutoGuardNumberField,
  AutoGuardScopeSelector,
  AutoGuardSettingCard,
  AutoGuardStrategySelector,
  type AutoCheckinBrief,
} from "../PlatformAutoGuardSection";
import { AutoSwitchRelayQueue, AutoSwitchTaskResumeCard } from "./AutoSwitchRelayPreview";
import { AutoSwitchDebugLogRow, AutoSwitchLastEventStrip, AutoSwitchStormBanner } from "./AutoSwitchStatusBanners";

function formatPlannedAction(action: string): string {
  if (action === "sync_idle_credentials") return "客户端未运行 · 静默同步凭据不弹窗";
  if (action === "turn_boundary_wait") return "等待本轮结束安全重启（绝不中途硬杀）";
  if (action === "immediate_restart") return "验活后立即重启客户端";
  return "不执行切号";
}

export interface AutomationConfigBodyProps {
  readonly platform: string;
  readonly displayName: string;
  readonly snapshot: PlatformSnapshot;
  readonly plugin?: AIPlatformClientPlugin;
  readonly draftSettings: Record<string, unknown>;
  readonly scopedGroups: readonly AccountGroup[];
  readonly privacy: boolean;
  readonly savingGuard: boolean;
  readonly dryRunResult: AutoSwitchDryRunResult | null;
  readonly config: PercentAutoSwitchConfig;
  readonly scopeMode: "all" | "group" | "selected";
  readonly candidateGroupId: string;
  readonly candidateAccountIds: readonly string[];
  readonly selectionStrategy: AutoSwitchSelectionStrategy;
  readonly execMode: AutoSwitchExecutionMode;
  readonly supportsTaskResume: boolean;
  readonly tunables: AutoSwitchGuardTunables;
  readonly isRealtimeWatcher: boolean;
  readonly autoCheckin?: AutoCheckinBrief;
  readonly advancedOpen: boolean;
  readonly resettingStorm: boolean;
  readonly onResetStorm: () => void;
  readonly onClearDryRun: () => void;
  readonly onOpenCandidatePicker: () => void;
  readonly onSaveAll: (next: Record<string, unknown>) => Promise<void>;
  readonly onPatchImmediate: (patch: Record<string, unknown>) => void;
  readonly onPatchDebounced: (patch: Record<string, unknown>) => void;
  readonly onOpenRefreshStrategy: () => void;
  readonly onOpenCheckinSettings: () => void;
  readonly onToggleAdvanced: (open: boolean) => void;
}

export const AutomationConfigBody: React.FC<AutomationConfigBodyProps> = ({
  platform,
  displayName,
  snapshot,
  plugin,
  draftSettings,
  scopedGroups,
  privacy,
  savingGuard,
  dryRunResult,
  config,
  scopeMode,
  candidateGroupId,
  candidateAccountIds,
  selectionStrategy,
  execMode,
  supportsTaskResume,
  tunables,
  isRealtimeWatcher,
  autoCheckin,
  advancedOpen,
  resettingStorm,
  onResetStorm,
  onClearDryRun,
  onOpenCandidatePicker,
  onSaveAll,
  onPatchImmediate,
  onPatchDebounced,
  onOpenRefreshStrategy,
  onOpenCheckinSettings,
  onToggleAdvanced,
}) => (
  <>
    <AutoSwitchStormBanner view={snapshot.autoSwitchView} resetting={resettingStorm} onReset={onResetStorm} />
    <AutoSwitchLastEventStrip view={snapshot.autoSwitchView} privacy={privacy} />

    {dryRunResult && (
      <div
        data-testid="guard-dryrun-result"
        className="flex flex-wrap items-center justify-between gap-2 rounded-[8px] px-3 py-2 text-xs"
        style={{
          backgroundColor: "var(--mote-accent-soft)",
          border: "1px solid var(--mote-accent)",
          color: "var(--mote-text-primary)",
        }}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <FlaskConical size={13} style={{ color: "var(--mote-accent)" }} className="shrink-0" />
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
          onClick={onClearDryRun}
          className="cursor-pointer p-0.5"
          style={{ color: "var(--mote-text-secondary)" }}
        >
          <X size={13} />
        </button>
      </div>
    )}

    <AutoSwitchRelayQueue snapshot={snapshot} onOpenCandidatePicker={onOpenCandidatePicker} />

    <div className="grid gap-3 lg:grid-cols-2">
      <AutoGuardSettingCard>
        {plugin?.renderAutoGuardSection ? (
          plugin.renderAutoGuardSection({
            platform,
            settings: draftSettings,
            groups: scopedGroups,
            accounts: snapshot.accounts,
            privacyMode: privacy,
            saving: savingGuard,
            onSave: async (next) => {
              await onSaveAll(next as Record<string, unknown>);
            },
            onPatchImmediate,
            onPatchDebounced,
          })
        ) : (
          <AutoGuardNumberField
            label="剩余配额触发阈值 (%)"
            value={config.threshold}
            min={1}
            max={90}
            onChange={(threshold) => onPatchDebounced({ threshold })}
          />
        )}

        <AutoGuardScopeSelector
          scopeMode={scopeMode}
          groupId={candidateGroupId}
          selectedAccountIds={candidateAccountIds}
          groups={scopedGroups}
          accounts={snapshot.accounts}
          privacyMode={privacy}
          onOpenCandidatePicker={onOpenCandidatePicker}
          onChange={(nextScope, nextGroupId, nextIds) =>
            onPatchImmediate({
              scopeMode: nextScope,
              candidateGroupId: nextGroupId,
              ...(nextIds ? { candidateAccountIds: nextIds } : {}),
            })
          }
        />

        <AutoGuardStrategySelector
          value={selectionStrategy}
          onChange={(nextStrategy) => onPatchImmediate({ selectionStrategy: nextStrategy })}
        />
      </AutoGuardSettingCard>

      <AutoGuardSettingCard>
        {snapshot.autoSwitchView?.credentialsOnly ? (
          <span className="text-xs">只同步并核对 CLI 凭据，不重启客户端。</span>
        ) : snapshot.autoSwitchView?.turnAware === false ? (
          <span className="text-xs" style={{ color: "var(--mote-warning)" }}>
            此平台无法检测回合结束。验活通过后将自动重启正在运行的客户端，可能打断当前任务。
          </span>
        ) : <AutoGuardExecutionModeSelector
          value={execMode}
          onChange={(nextMode) => onPatchImmediate({ executionMode: nextMode })}
        />}

        {supportsTaskResume && (
          <AutoSwitchTaskResumeCard
            displayName={displayName}
            tunables={tunables}
            lastResume={snapshot.lastTaskResume}
            onPatchImmediate={(p) => onPatchImmediate(p as Record<string, unknown>)}
            onPatchDebounced={(p) => onPatchDebounced(p as Record<string, unknown>)}
          />
        )}

        <div
          className="mt-auto flex flex-col gap-2 pt-2.5 text-xs"
          style={{ borderTop: "1px solid var(--mote-border)" }}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5" style={{ color: "var(--mote-text-secondary)" }}>
              <Activity
                size={12}
                style={{ color: isRealtimeWatcher ? "var(--mote-success)" : "var(--mote-text-tertiary)" }}
              />
              监测通道：{isRealtimeWatcher ? "内核文件实时监听 (<50ms)" : "自适应频率轮询"}
            </span>
            <button
              type="button"
              onClick={onOpenRefreshStrategy}
              className="text-[11px] font-medium cursor-pointer hover:underline"
              style={{ color: "var(--mote-accent)" }}
            >
              调整频率 ›
            </button>
          </div>

          {autoCheckin && (
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5" style={{ color: "var(--mote-text-secondary)" }}>
                <CalendarCheck2 size={12} />
                错峰签到：{autoCheckin.enabled ? `${autoCheckin.startTime} - ${autoCheckin.endTime}` : "未开启"}
              </span>
              <button
                type="button"
                onClick={onOpenCheckinSettings}
                className="text-[11px] font-medium cursor-pointer hover:underline"
                style={{ color: "var(--mote-accent)" }}
              >
                配置窗口 ›
              </button>
            </div>
          )}

          <AutoSwitchDebugLogRow
            enabled={Boolean(tunables.debugLogEnabled)}
            logPath={snapshot.autoSwitchView?.debugLogPath}
            onToggle={(debugLogEnabled) => onPatchImmediate({ debugLogEnabled })}
          />
        </div>
      </AutoGuardSettingCard>
    </div>

    <AutoGuardAdvancedSection
      tunables={tunables}
      open={advancedOpen}
      onToggle={onToggleAdvanced}
      onPatch={(p) => onPatchImmediate(p as Record<string, unknown>)}
    />
  </>
);
