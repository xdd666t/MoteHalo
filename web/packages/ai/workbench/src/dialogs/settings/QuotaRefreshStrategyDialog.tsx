import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { t, useAppLocale } from "@motehalo/core-i18n";
import { MoteHaloConfirmDialog, MoteHaloDialogFrame, MoteHaloSegmentedTabs } from "@motehalo/core-design-system";
import {
  AITraceKeys,
  getAIPlatformPlugin,
  isPlatformAutoRefreshEnabled,
  PlatformBrandIcon,
  refreshStrategyTabTraceKey,
  resolvePlatformRefreshStrategy,
  type GlobalAISettings,
  type PlatformDescriptor,
  type PlatformQuotaStrategyEntry,
  type QuotaRefreshStrategySettings,
} from "@motehalo/ai-sdk";
import { LocalCalcStrategySection } from "../../panels/QuotaRefreshLocalSection";
import { PlatformScheduleSection } from "./QuotaRefreshStrategySections";
import {
  buildPresetStrategy,
  describePollingRisk,
  ModeMeta,
  normalizeStrategyTab,
  QuotaRefreshModeBadges,
  type PendingPollingRiskConfirm,
  type QuotaRefreshMode,
  type QuotaRefreshStrategyTab,
} from "./quotaRefreshStrategyMeta";
import { useQuotaStrategyAutosave } from "./useQuotaStrategyAutosave";

export { QuotaRefreshModeBadges, resolveOverviewRefreshBadge, type QuotaRefreshMode } from "./quotaRefreshStrategyMeta";

function getTabs() {
  return [
    { id: "schedule", label: t("aiWorkbench:refreshStrategy.tabSchedule") },
    { id: "local", label: t("aiWorkbench:refreshStrategy.tabLocal") },
  ] as const;
}

const emptyPluginSettings: Record<string, unknown> = {};
const emptyPluginSettingsByPlatform: Readonly<Record<string, Record<string, unknown>>> = {};

function isPresetPreservingPatch(
  patch: Partial<QuotaRefreshStrategySettings>,
  hasPricingOrPlugin: boolean,
): boolean {
  if (hasPricingOrPlugin) return false;
  const keys = Object.keys(patch);
  return keys.length === 1 && (keys[0] === "tokenKeepaliveEnabled" || keys[0] === "localCalcDebugLog");
}

export interface QuotaRefreshStrategyDialogProps {
  readonly open: boolean;
  readonly initialPlatform?: string;
  readonly initialTab?: QuotaRefreshStrategyTab;
  readonly traceManager?: AppEnvironment["traceManager"];
  readonly catalog: readonly PlatformDescriptor[];
  readonly settings: GlobalAISettings;
  readonly platformSettingsByPlatform?: Readonly<Record<string, Record<string, unknown>>>;
  readonly liveQuotaLogPath?: string;
  readonly onClose: () => void;
  readonly onSaveStrategy: (platform: string, entry: PlatformQuotaStrategyEntry) => Promise<PlatformQuotaStrategyEntry | void>;
  readonly onAfterSaveRecompute?: (platform: string) => void;
  readonly onOpenPath?: (path: string) => void;
  readonly onCopyText?: (text: string, label?: string) => void;
}

export const QuotaRefreshStrategyDialog: React.FC<QuotaRefreshStrategyDialogProps> = ({
  open,
  initialPlatform,
  initialTab,
  traceManager,
  catalog,
  settings,
  platformSettingsByPlatform = emptyPluginSettingsByPlatform,
  liveQuotaLogPath,
  onClose,
  onSaveStrategy,
  onAfterSaveRecompute,
  onOpenPath,
  onCopyText,
}) => {
  useAppLocale();
  const tabs = getTabs();
  const readPlatformTab = (platformId: string): QuotaRefreshStrategyTab => {
    if (!platformId) return "schedule";
    return normalizeStrategyTab(traceManager?.get(refreshStrategyTabTraceKey(platformId) as never));
  };
  const resolvePlatform = () => {
    const saved = traceManager?.get(AITraceKeys.aiRefreshStrategyPlatform)?.trim().toLowerCase();
    return catalog.find((p) => p.id === initialPlatform)?.id
      ?? catalog.find((p) => p.id === saved)?.id
      ?? catalog[0]?.id
      ?? "";
  };
  const initPlatformTabs = (focusPlatform: string): Record<string, QuotaRefreshStrategyTab> => {
    const out: Record<string, QuotaRefreshStrategyTab> = {};
    for (const p of catalog) {
      out[p.id] = readPlatformTab(p.id);
    }
    if (initialTab && focusPlatform) {
      out[focusPlatform] = initialTab;
    }
    return out;
  };
  // @ephemeral-state: 镜像 OperationTrace，优先展示打开弹窗的平台。
  const [selectedPlatform, setSelectedPlatform] = useState(resolvePlatform);
  // @ephemeral-state: 镜像按平台拆分的 OperationTrace 子标签，各平台互不干扰。
  const [tabsByPlatform, setTabsByPlatform] = useState<Readonly<Record<string, QuotaRefreshStrategyTab>>>(() =>
    initPlatformTabs(resolvePlatform()),
  );
  // @ephemeral-state: 风险确认只在当前弹窗有效。
  const [pendingRisk, setPendingRisk] = useState<{ platform: PlatformDescriptor; risk: PendingPollingRiskConfirm } | null>(null);
  const { drafts, statuses, change, flush, reset } = useQuotaStrategyAutosave(onSaveStrategy, onAfterSaveRecompute);
  const scrollRef = useRef<HTMLDivElement>(null);
  const wasOpen = useRef(false);
  const closing = useRef(false);
  const resolveRef = useRef({ resolvePlatform, initPlatformTabs });
  resolveRef.current = { resolvePlatform, initPlatformTabs };
  const descriptor = catalog.find((p) => p.id === selectedPlatform) ?? catalog.find((p) => p.id === resolvePlatform());
  const tab: QuotaRefreshStrategyTab = descriptor
    ? (tabsByPlatform[descriptor.id] ?? readPlatformTab(descriptor.id))
    : "schedule";

  useEffect(() => {
    if (open === wasOpen.current) return;
    wasOpen.current = open;
    setPendingRisk(null);
    if (open) {
      closing.current = false;
      reset();
      const focusPlatform = resolveRef.current.resolvePlatform();
      setSelectedPlatform(focusPlatform);
      setTabsByPlatform(resolveRef.current.initPlatformTabs(focusPlatform));
    } else {
      void flush();
    }
  }, [open, flush, reset]);

  useLayoutEffect(() => {
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
  }, [open, descriptor?.id, tab]);

  function selectTab(next: QuotaRefreshStrategyTab) {
    if (!descriptor) return;
    setTabsByPlatform((prev) => ({ ...prev, [descriptor.id]: next }));
    traceManager?.set(refreshStrategyTabTraceKey(descriptor.id) as never, next);
  }

  function selectPlatform(next: string) {
    void flush();
    setSelectedPlatform(next);
    traceManager?.set(AITraceKeys.aiRefreshStrategyPlatform, next);
  }

  async function close() {
    if (closing.current) return;
    closing.current = true;
    try {
      await flush();
      onClose();
    } finally {
      closing.current = false;
    }
  }

  function getEntry(platform: PlatformDescriptor) {
    return drafts[platform.id] ?? resolvePlatformRefreshStrategy(settings, platform);
  }

  function getPluginSettings(platform: PlatformDescriptor, entry: PlatformQuotaStrategyEntry) {
    const plugin = getAIPlatformPlugin(platform.id);
    const native: Record<string, unknown> = platformSettingsByPlatform[platform.id] ?? emptyPluginSettings;
    const isCustom = entry.strategy.mode === "custom";
    const mode = isCustom ? "hybrid" : entry.strategy.mode;
    const defaults = (plugin?.resolveRefreshPresetPatch?.(mode, native) ?? emptyPluginSettings) as Record<string, unknown>;
    const effective: Record<string, unknown> = isCustom
      ? { ...defaults, ...native, ...entry.pluginSettings }
      : { ...native, ...entry.pluginSettings, ...defaults };
    const snapshot = Object.fromEntries(Object.keys(defaults).map((key) => [key, effective[key]]));
    return { effective, snapshot };
  }

  function edit(
    platform: PlatformDescriptor,
    patch: Partial<QuotaRefreshStrategySettings>,
    options: { pricing?: PlatformQuotaStrategyEntry["pricingMode"]; pluginPatch?: Record<string, unknown>; local?: boolean; debounce?: boolean } = {},
  ) {
    const entry = getEntry(platform);
    const autoPatch = { ...patch };
    const pluginSmartEnabled =
      (options.pluginPatch?.smartRefresh as { enabled?: boolean } | undefined)?.enabled === true;
    if (
      !autoPatch.platformAutoRefresh &&
      !isPlatformAutoRefreshEnabled(entry.strategy, platform) &&
      (autoPatch.foregroundRefreshEnabled === true ||
        (autoPatch.activeRefreshMinutes ?? 0) > 0 ||
        (autoPatch.autoRefreshMinutes ?? 0) > 0 ||
        autoPatch.resetDueAutoVerify === true ||
        pluginSmartEnabled)
    ) {
      autoPatch.platformAutoRefresh = { [platform.id]: true };
    }
    const liveOff = entry.strategy.mode === "manual_only" || entry.strategy.platformLiveProjection?.[platform.id] === false;
    if (
      !autoPatch.platformLiveProjection &&
      liveOff &&
      (autoPatch.localPollSeconds !== undefined ||
        autoPatch.budgetSourceMode !== undefined ||
        autoPatch.floorClampPct !== undefined ||
        autoPatch.crossResetVirtualAnchor !== undefined ||
        autoPatch.remoteGapAntiPollution !== undefined ||
        autoPatch.lowQuotaPreGuardVerify !== undefined)
    ) {
      autoPatch.platformLiveProjection = { [platform.id]: true };
    }
    if (isPresetPreservingPatch(autoPatch, Boolean(options.pricing || options.pluginPatch))) {
      const strategy: QuotaRefreshStrategySettings = { ...entry.strategy, ...autoPatch };
      const customProfile = entry.customProfile ? { ...entry.customProfile, ...autoPatch } : undefined;
      change(platform.id, { ...entry, strategy, customProfile }, false, !!options.debounce);
      return;
    }
    const strategy: QuotaRefreshStrategySettings = { ...entry.strategy, ...autoPatch, mode: "custom" };
    const pluginSettings = { ...getPluginSettings(platform, entry).snapshot, ...entry.pluginSettings, ...options.pluginPatch };
    change(platform.id, {
      strategy,
      customProfile: strategy,
      pricingMode: options.pricing ?? entry.pricingMode,
      pluginSettings,
      customPluginSettings: pluginSettings,
    }, !!options.local || (platform.supportsLive && entry.strategy.mode !== "custom"), !!options.debounce);
  }

  function setMode(platform: PlatformDescriptor, mode: QuotaRefreshMode) {
    const entry = getEntry(platform);
    const { effective, snapshot } = getPluginSettings(platform, entry);
    const currentMode = entry.strategy.mode;
    if (mode === currentMode) return;
    const preserved = {
      tokenKeepaliveEnabled: entry.strategy.tokenKeepaliveEnabled ?? true,
      localCalcDebugLog: entry.strategy.localCalcDebugLog,
    };
    const customProfile = currentMode === "custom" ? entry.strategy : entry.customProfile;
    const customPluginSettings = currentMode === "custom" ? snapshot : entry.customPluginSettings;
    if (mode === "custom") {
      const strategy: QuotaRefreshStrategySettings = {
        ...(customProfile ?? entry.strategy),
        mode,
        ...preserved,
      };
      const pluginSettings = customPluginSettings ?? snapshot;
      change(platform.id, {
        ...entry, strategy, customProfile: strategy, pluginSettings, customPluginSettings: pluginSettings,
      }, platform.supportsLive, false);
      return;
    }
    const strategy: QuotaRefreshStrategySettings = {
      ...buildPresetStrategy(mode, platform),
      ...preserved,
    };
    const pluginSettings = getAIPlatformPlugin(platform.id)?.resolveRefreshPresetPatch?.(mode, effective) ?? undefined;
    change(platform.id, { ...entry, strategy, customProfile, pluginSettings, customPluginSettings }, platform.supportsLive, false);
  }

  function patchSchedule(platform: PlatformDescriptor, patch: Partial<QuotaRefreshStrategySettings>, debounce?: boolean) {
    const { strategy } = getEntry(platform);
    if (strategy.activeRefreshMinutes === 0 && (patch.activeRefreshMinutes ?? 0) > 0) {
      setPendingRisk({ platform, risk: { kind: "active_refresh", minutes: patch.activeRefreshMinutes! } });
    } else if (strategy.autoRefreshMinutes === 0 && (patch.autoRefreshMinutes ?? 0) > 0) {
      setPendingRisk({ platform, risk: { kind: "auto_refresh", minutes: patch.autoRefreshMinutes! } });
    } else {
      edit(platform, patch, { debounce });
    }
  }

  function confirmRisk() {
    if (!pendingRisk) return;
    const { platform, risk } = pendingRisk;
    setPendingRisk(null);
    if (risk.kind === "remote_first_preset") setMode(platform, "remote_first");
    else if (risk.kind === "active_refresh") edit(platform, { activeRefreshMinutes: risk.minutes });
    else edit(platform, { autoRefreshMinutes: risk.minutes });
  }

  const entry = descriptor && getEntry(descriptor);
  const status = descriptor && statuses[descriptor.id];
  const riskCopy = describePollingRisk(pendingRisk?.risk ?? null);

  return (
    <>
      <MoteHaloDialogFrame
        open={open}
        onClose={close}
        title={t("aiWorkbench:refreshStrategy.dialogTitle")}
        size="lg"
        maxWidth="min(820px, 94vw)"
        fixedHeight="660px"
        hideHeader
        scrollable={false}
        bodyClassName="p-0"
      >
        <div className="flex min-h-0 flex-1 overflow-hidden" data-testid="quota-refresh-strategy-dialog">
          <nav
            aria-label={t("aiWorkbench:refreshStrategy.navAria")}
            className="motehalo-scroll-stable h-full w-[168px] shrink-0 space-y-0.5 overflow-y-auto border-r border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] p-2 max-[580px]:w-36"
          >
            {catalog.map((platform) => {
              const { strategy } = getEntry(platform);
              const active = platform.id === descriptor?.id;
              return (
                <button
                  key={platform.id}
                  type="button"
                  data-testid={`qrs-plat-tab-${platform.id}`}
                  aria-current={active ? "page" : undefined}
                  onClick={() => selectPlatform(platform.id)}
                  className="motehalo-focus-ring flex h-10 w-full cursor-pointer items-center gap-1.5 rounded-lg px-1.5 text-left text-xs font-medium transition-colors hover:bg-[var(--motehalo-surface)]"
                  style={{
                    backgroundColor: active ? "var(--motehalo-accent-soft)" : undefined,
                    color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  }}
                >
                  <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-md bg-[var(--motehalo-surface)]">
                    <PlatformBrandIcon platformId={platform.id} descriptor={platform} size={14} />
                  </span>
                  <span className="min-w-0 flex-1 truncate" title={platform.displayName}>{platform.displayName}</span>
                  <span className="shrink-0 rounded bg-[var(--motehalo-surface)] px-1 py-0.5 text-[9px]">
                    {QuotaRefreshModeBadges[strategy.mode]}
                  </span>
                </button>
              );
            })}
          </nav>
          <div className="flex min-w-0 flex-1 flex-col overflow-hidden" data-testid="qrs-right-pane">
            <div className="relative flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-[var(--motehalo-border)] py-2 pl-3.5 pr-12">
              <div className="flex min-w-0 items-center gap-2">
                {descriptor && entry && (
                  <MoteHaloSegmentedTabs items={tabs} value={tab} onChange={selectTab} size="sm" variant="subtle" />
                )}
                <span
                  role="status"
                  aria-hidden={!status}
                  className={`whitespace-nowrap rounded-full bg-[var(--motehalo-surface-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--motehalo-text-secondary)] transition-opacity duration-300 motion-reduce:transition-none ${status ? "opacity-100" : "pointer-events-none opacity-0"}`}
                >
                  {status === "saving" ? t("aiWorkbench:refreshStrategy.saving") : t("aiWorkbench:refreshStrategy.saved")}
                </span>
              </div>
              {descriptor && entry && (
                <div role="radiogroup" aria-label={t("aiWorkbench:refreshStrategy.modeGroupAria")} className="inline-flex shrink-0 rounded-full border border-[var(--motehalo-border)] bg-[var(--motehalo-surface-subtle)] p-0.5">
                  {ModeMeta.filter(
                    (mode) => mode.id !== "local_first" || descriptor.supportsLive || entry.strategy.mode === "local_first",
                  ).map((mode) => {
                    const active = entry.strategy.mode === mode.id;
                    return (
                      <button
                        type="button"
                        role="radio"
                        key={mode.id}
                        title={mode.hint}
                        aria-checked={active}
                        data-testid={`qrs-mode-${mode.id}`}
                        className={`motehalo-focus-ring h-7 cursor-pointer rounded-full px-2 text-[11px] font-medium ${active ? "bg-[var(--motehalo-accent-soft)] text-[var(--motehalo-accent-text)]" : "text-[var(--motehalo-text-secondary)] hover:bg-[var(--motehalo-surface)]"}`}
                        onClick={() => {
                          if (active) return;
                          if (mode.id === "remote_first") setPendingRisk({ platform: descriptor, risk: { kind: "remote_first_preset" } });
                          else setMode(descriptor, mode.id);
                        }}
                      >
                        {mode.shortLabel}
                      </button>
                    );
                  })}
                </div>
              )}
              <button
                type="button"
                aria-label={t("aiWorkbench:refreshStrategy.closeAria")}
                className="motehalo-focus-ring absolute right-2.5 top-2 flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--motehalo-text-secondary)] hover:bg-[var(--motehalo-surface-subtle)]"
                onClick={close}
              >
                <X size={16} />
              </button>
            </div>
            {descriptor && entry && (
              <div
                ref={scrollRef}
                className="motehalo-scroll-stable min-h-0 flex-1 overflow-y-auto p-3.5"
                data-testid="qrs-platform-content-scroll"
              >
                <div key={descriptor.id} data-testid={`qrs-platform-panel-${descriptor.id}`}>
                  {tab === "schedule" ? (
                    <PlatformScheduleSection
                      descriptor={descriptor}
                      strategy={entry.strategy}
                      platformSettings={getPluginSettings(descriptor, entry).effective}
                      onPatchStrategy={(patch, debounce) => patchSchedule(descriptor, patch, debounce)}
                      onChangePlatformSettings={(pluginPatch, debounce) => edit(descriptor, {}, { pluginPatch, debounce })}
                    />
                  ) : (
                    <LocalCalcStrategySection
                      descriptor={descriptor}
                      strategy={entry.strategy}
                      pricingMode={entry.pricingMode}
                      liveQuotaLogPath={liveQuotaLogPath}
                      onPatchStrategy={(patch) => edit(descriptor, patch, { local: true })}
                      onChangePricingMode={(pricing) => edit(descriptor, {}, { pricing, local: true })}
                      onOpenPath={onOpenPath}
                      onCopyText={onCopyText}
                    />
                  )}
                </div>
              </div>
            )}
          </div>
        </div>
      </MoteHaloDialogFrame>
      <MoteHaloConfirmDialog
        open={Boolean(pendingRisk)}
        danger
        title={riskCopy.title}
        description={riskCopy.description}
        confirmLabel={riskCopy.confirmLabel}
        cancelLabel={pendingRisk?.risk.kind === "remote_first_preset" ? t("aiWorkbench:refreshStrategy.cancel") : t("aiWorkbench:refreshStrategy.keepOff")}
        onCancel={() => setPendingRisk(null)}
        onConfirm={confirmRisk}
      />
    </>
  );
};

