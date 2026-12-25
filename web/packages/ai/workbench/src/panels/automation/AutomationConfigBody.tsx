import React from "react";
import { Activity, CalendarCheck2, Info, ShieldAlert, SlidersHorizontal } from "lucide-react";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type {
  AccountGroup,
  AIPlatformClientPlugin,
  AutoSwitchExecutionMode,
  AutoSwitchGuardTunables,
  AutoSwitchSelectionStrategy,
  PercentAutoSwitchConfig,
  PlatformSnapshot,
} from "@motehalo/ai-sdk";
import {
  AutoGuardAdvancedSection,
  AutoGuardExecutionModeSelector,
  AutoGuardNumberField,
  AutoGuardScopeSelector,
  AutoGuardSettingCard,
  AutoGuardStrategySelector,
  type AutoCheckinBrief,
} from "../PlatformAutoGuardSection";
import { AutoSwitchTaskResumeCard } from "./AutoSwitchRelayPreview";
import { AutoSwitchDebugLogRow } from "./AutoSwitchStatusBanners";

export interface AutomationConfigBodyProps {
  readonly platform: string;
  readonly displayName: string;
  readonly snapshot: PlatformSnapshot;
  readonly plugin?: AIPlatformClientPlugin;
  readonly draftSettings: Record<string, unknown>;
  readonly scopedGroups: readonly AccountGroup[];
  readonly privacy: boolean;
  readonly savingGuard: boolean;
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
  onOpenCandidatePicker,
  onSaveAll,
  onPatchImmediate,
  onPatchDebounced,
  onOpenRefreshStrategy,
  onOpenCheckinSettings,
  onToggleAdvanced,
}) => {
  useAppLocale();
  return (
  <>
    {/* 核心切号策略与时机：三段等宽分层，杜绝左右高度失衡与大片留白 */}
    <AutoGuardSettingCard
      title={t("aiWorkbench:automation.cardTitle")}
      icon={<SlidersHorizontal size={14} style={{ color: "var(--motehalo-accent-text)" }} />}
      extra={
        <span className="text-[11px]" style={{ color: "var(--motehalo-text-tertiary)" }}>
          {t("aiWorkbench:automation.autoSaveHint")}
        </span>
      }
    >
      {/* 第一段：触发阈值 + 候选账号范围（等高两栏） */}
      <div className="grid grid-cols-1 items-start gap-4 md:grid-cols-2">
        <div className="min-w-0">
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
              label={t("aiWorkbench:automation.thresholdLabel")}
              value={config.threshold}
              min={1}
              max={90}
              onChange={(threshold) => onPatchDebounced({ threshold })}
            />
          )}
        </div>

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
      </div>

      {/* 第二段：选号策略（三列全宽卡） */}
      <div className="pt-3.5" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        <AutoGuardStrategySelector
          value={selectionStrategy}
          onChange={(nextStrategy) => onPatchImmediate({ selectionStrategy: nextStrategy })}
        />
      </div>

      {/* 第三段：重启切号时机（双列全宽卡 / 平台能力提示条） */}
      <div className="pt-3.5" style={{ borderTop: "1px solid var(--motehalo-border)" }}>
        {snapshot.autoSwitchView?.credentialsOnly ? (
          <div
            className="flex items-center gap-2 rounded-[10px] px-3 py-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              border: "1px solid var(--motehalo-border)",
              color: "var(--motehalo-text-secondary)",
            }}
          >
            <Info size={14} className="shrink-0" style={{ color: "var(--motehalo-accent-text)" }} />
            <span>{t("aiWorkbench:automation.credentialsOnlyNotice")}</span>
          </div>
        ) : snapshot.autoSwitchView?.turnAware === false ? (
          <div
            className="flex items-center gap-2 rounded-[10px] px-3 py-2.5 text-xs"
            style={{
              backgroundColor: "var(--motehalo-warning-soft)",
              border: "1px solid var(--motehalo-warning)",
              color: "var(--motehalo-warning)",
            }}
          >
            <ShieldAlert size={14} className="shrink-0" />
            <span>{t("aiWorkbench:automation.turnUnawareNotice")}</span>
          </div>
        ) : (
          <AutoGuardExecutionModeSelector
            value={execMode}
            onChange={(nextMode) => onPatchImmediate({ executionMode: nextMode })}
          />
        )}
      </div>
    </AutoGuardSettingCard>

    {/* 独立卡片：切号后任务自动续跑（未开启仅占单行，开启就地对称展开） */}
    {supportsTaskResume && (
      <AutoSwitchTaskResumeCard
        displayName={displayName}
        tunables={tunables}
        lastResume={snapshot.lastTaskResume}
        onPatchImmediate={(p) => onPatchImmediate(p as Record<string, unknown>)}
        onPatchDebounced={(p) => onPatchDebounced(p as Record<string, unknown>)}
      />
    )}

    {/* 折叠卡片：高级护栏 */}
    <AutoGuardAdvancedSection
      tunables={tunables}
      open={advancedOpen}
      onToggle={onToggleAdvanced}
      onPatch={(p) => onPatchImmediate(p as Record<string, unknown>)}
    />

    {/* 底部精简运行通道与排障条 */}
    <section
      className="rounded-[14px] px-4 py-3"
      style={{
        backgroundColor: "var(--motehalo-surface)",
        border: "1px solid var(--motehalo-border)",
        boxShadow: "var(--motehalo-shadow-card)",
      }}
    >
      <AutoSwitchDebugLogRow
        enabled={Boolean(tunables.debugLogEnabled)}
        logPath={snapshot.autoSwitchView?.debugLogPath}
        onToggle={(debugLogEnabled) => onPatchImmediate({ debugLogEnabled })}
        leading={
          <>
            <div className="flex items-center gap-2">
              <span className="inline-flex items-center gap-1.5" style={{ color: "var(--motehalo-text-secondary)" }}>
                <Activity
                  size={13}
                  className="shrink-0"
                  style={{ color: isRealtimeWatcher ? "var(--motehalo-success)" : "var(--motehalo-text-tertiary)" }}
                />
                <span>{t("aiWorkbench:automation.channelLabel")}</span>
                <span className="font-medium" style={{ color: "var(--motehalo-text-primary)" }}>
                  {isRealtimeWatcher ? t("aiWorkbench:automation.channelRealtime") : t("aiWorkbench:automation.channelPoll")}
                </span>
              </span>
              <button
                type="button"
                onClick={onOpenRefreshStrategy}
                className="motehalo-focus-ring rounded text-[11px] font-medium cursor-pointer hover:underline"
                style={{ color: "var(--motehalo-accent-text)" }}
              >
                {t("aiWorkbench:automation.adjustFreqBtn")}
              </button>
            </div>

            {autoCheckin && (
              <>
                <span
                  aria-hidden="true"
                  className="hidden h-3.5 w-px sm:inline-block"
                  style={{ backgroundColor: "var(--motehalo-border)" }}
                />
                <div className="flex items-center gap-2">
                  <span className="inline-flex items-center gap-1.5" style={{ color: "var(--motehalo-text-secondary)" }}>
                    <CalendarCheck2 size={13} className="shrink-0" />
                    <span>{t("aiWorkbench:automation.checkinLabel")}</span>
                    <span className="font-mono font-medium tabular-nums" style={{ color: "var(--motehalo-text-primary)" }}>
                      {autoCheckin.enabled ? `${autoCheckin.startTime} - ${autoCheckin.endTime}` : t("aiWorkbench:automation.checkinOff")}
                    </span>
                  </span>
                  <button
                    type="button"
                    onClick={onOpenCheckinSettings}
                    className="motehalo-focus-ring rounded text-[11px] font-medium cursor-pointer hover:underline"
                    style={{ color: "var(--motehalo-accent-text)" }}
                  >
                    {t("aiWorkbench:automation.configWindowBtn")}
                  </button>
                </div>
              </>
            )}
          </>
        }
      />
    </section>
  </>
  );
};
