import type { BackendClient } from "@motehalo/app-desktop-ipc";
import {
  DefaultAccountTabFilterState,
  applyConfigPresetSelection,
  buildDeletedConfigPreset,
  buildSavedConfigPreset,
} from "../filters";
import type { AIStoreState, AIViewMode } from "./aiStoreTypes";
import { applyGlobalSettingsToState, applyPlatformSnapshot, type AIGetState, type AISetState } from "./aiStoreHelpers";
import { finalizeSwitchSessionFailure, finalizeSwitchSessionSuccess } from "./switchSessionHelpers";

type SettingsAndUiKeys =
  | "updateGlobalSettings"
  | "updatePlatformQuotaStrategy"
  | "togglePrivacyMode"
  | "updatePlatformSettings"
  | "dryRunAutoSwitch"
  | "resetAutoSwitchGuard"
  | "setAccountProxy"
  | "setAccountFingerprint"
  | "setViewMode"
  | "cycleViewMode"
  | "setCurrentFirst"
  | "setPlatformSubTab"
  | "setTabFilter"
  | "resetTabFilter"
  | "selectConfigPreset"
  | "saveConfigPreset"
  | "deleteConfigPreset"
  | "toggleSelectAccount"
  | "selectAllAccounts"
  | "clearSelection"
  | "openDialog"
  | "closeDialog"
  | "setCliUpdateCount"
  | "clearProgress"
  | "clearCheckinProgress"
  | "minimizeSwitchSession"
  | "restoreSwitchSession"
  | "dismissSwitchSession"
  | "beginCustomSwitchSession"
  | "completeCustomSwitchSession"
  | "failCustomSwitchSession"
  | "dismissExternalDrift";

function createPlatformSettingsActions(backend: BackendClient, set: AISetState, get: AIGetState) {
  return {
    updateGlobalSettings: (async (next) => {
      const saved = await backend.call("ai.updateGlobalSettings", next);
      applyGlobalSettingsToState(set, saved);
      void get().loadOverview();
      return saved;
    }) satisfies AIStoreState["updateGlobalSettings"],

    updatePlatformQuotaStrategy: (async (platform, update) => {
      const saved = await backend.call("ai.updatePlatformQuotaStrategy", {
        platform,
        ...update,
      });
      applyGlobalSettingsToState(set, saved);
      return saved;
    }) satisfies AIStoreState["updatePlatformQuotaStrategy"],

    togglePrivacyMode: (async () => {
      const st = get();
      const current = st.overview?.globalSettings ?? Object.values(st.platforms)[0]?.globalSettings;
      if (!current) return false;
      const nextVal = !current.privacyMode;
      await st.updateGlobalSettings({ ...current, privacyMode: nextVal });
      return nextVal;
    }) satisfies AIStoreState["togglePrivacyMode"],

    updatePlatformSettings: (async (platform, settings) => {
      const res = await backend.call("ai.updatePlatformSettings", {
        platform: platform.trim().toLowerCase(),
        settings,
      });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["updatePlatformSettings"],

    dryRunAutoSwitch: (async (platform) => {
      return await backend.call("ai.dryRunAutoSwitch", { platform: platform.trim().toLowerCase() });
    }) satisfies AIStoreState["dryRunAutoSwitch"],

    resetAutoSwitchGuard: (async (platform) => {
      const res = await backend.call("ai.resetAutoSwitchGuard", { platform: platform.trim().toLowerCase() });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["resetAutoSwitchGuard"],

    setAccountProxy: (async (platform, accountId, binding) => {
      const res = await backend.call("ai.setAccountProxy", {
        platform: platform.trim().toLowerCase(),
        accountId,
        binding,
      });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["setAccountProxy"],

    setAccountFingerprint: (async (platform, accountId, profileId) => {
      const res = await backend.call("ai.setAccountFingerprint", {
        platform: platform.trim().toLowerCase(),
        accountId,
        profileId,
      });
      return applyPlatformSnapshot(set, res);
    }) satisfies AIStoreState["setAccountFingerprint"],
  };
}

function createWorkbenchUiActions(set: AISetState, get: AIGetState) {
  return {
    setViewMode: ((platform, mode) => {
      const key = platform.trim().toLowerCase();
      if (!key) return;
      set((s) => ({ viewModes: { ...s.viewModes, [key]: mode } }));
    }) satisfies AIStoreState["setViewMode"],

    cycleViewMode: ((platform) => {
      const key = platform.trim().toLowerCase();
      const cur = get().viewModes[key] ?? "grid";
      const next: AIViewMode = cur === "grid" ? "compact" : cur === "compact" ? "list" : "grid";
      if (key) {
        set((s) => ({ viewModes: { ...s.viewModes, [key]: next } }));
      }
      return next;
    }) satisfies AIStoreState["cycleViewMode"],

    setCurrentFirst: ((platform, enabled) => {
      const key = platform.trim().toLowerCase();
      if (!key) return;
      set((s) => ({ currentFirstByPlatform: { ...s.currentFirstByPlatform, [key]: enabled } }));
    }) satisfies AIStoreState["setCurrentFirst"],

    setPlatformSubTab: ((platform, tab) => {
      const key = platform.trim().toLowerCase();
      set((s) => ({ platformSubTabs: { ...s.platformSubTabs, [key]: tab } }));
    }) satisfies AIStoreState["setPlatformSubTab"],

    setTabFilter: ((platform, filter) => {
      const key = platform.trim().toLowerCase();
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: filter } }));
    }) satisfies AIStoreState["setTabFilter"],

    resetTabFilter: ((platform) => {
      const key = platform.trim().toLowerCase();
      set((s) => {
        const cur = s.tabFilters[key] ?? DefaultAccountTabFilterState;
        return {
          tabFilters: {
            ...s.tabFilters,
            [key]: { ...DefaultAccountTabFilterState, presets: cur.presets },
          },
        };
      });
    }) satisfies AIStoreState["resetTabFilter"],

    selectConfigPreset: ((platform, presetId) => {
      const key = platform.trim().toLowerCase();
      const st = get();
      const cur = st.tabFilters[key] ?? DefaultAccountTabFilterState;
      const curFirst = st.currentFirstByPlatform[key] ?? true;
      const { nextFilter, nextCurrentFirst } = applyConfigPresetSelection(cur, presetId, curFirst);
      set((s) => ({
        currentFirstByPlatform: { ...s.currentFirstByPlatform, [key]: nextCurrentFirst },
        tabFilters: { ...s.tabFilters, [key]: nextFilter },
      }));
      return nextFilter;
    }) satisfies AIStoreState["selectConfigPreset"],

    saveConfigPreset: ((platform, name, overwriteId) => {
      const key = platform.trim().toLowerCase();
      const st = get();
      const cur = st.tabFilters[key] ?? DefaultAccountTabFilterState;
      const curFirst = st.currentFirstByPlatform[key] ?? true;
      const next = buildSavedConfigPreset(cur, curFirst, name, overwriteId);
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: next } }));
      return next;
    }) satisfies AIStoreState["saveConfigPreset"],

    deleteConfigPreset: ((platform, presetId) => {
      const key = platform.trim().toLowerCase();
      const cur = get().tabFilters[key] ?? DefaultAccountTabFilterState;
      const next = buildDeletedConfigPreset(cur, presetId);
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: next } }));
      return next;
    }) satisfies AIStoreState["deleteConfigPreset"],

    toggleSelectAccount: ((platform, id) => {
      const key = platform.trim().toLowerCase();
      set((s) => {
        const cur = s.selectedIds[key] ?? [];
        const next = cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id];
        return { selectedIds: { ...s.selectedIds, [key]: next } };
      });
    }) satisfies AIStoreState["toggleSelectAccount"],

    selectAllAccounts: ((platform, ids) => {
      const key = platform.trim().toLowerCase();
      set((s) => ({ selectedIds: { ...s.selectedIds, [key]: [...ids] } }));
    }) satisfies AIStoreState["selectAllAccounts"],

    clearSelection: ((platform) => {
      const key = platform.trim().toLowerCase();
      set((s) => ({ selectedIds: { ...s.selectedIds, [key]: [] } }));
    }) satisfies AIStoreState["clearSelection"],

    openDialog: ((dialog) => {
      set({ activeDialog: dialog });
    }) satisfies AIStoreState["openDialog"],

    closeDialog: (() => {
      set({ activeDialog: null });
    }) satisfies AIStoreState["closeDialog"],

    setCliUpdateCount: ((count) => {
      const normalized = Number.isFinite(count) && count > 0 ? Math.floor(count) : 0;
      set({ cliUpdateCount: normalized });
    }) satisfies AIStoreState["setCliUpdateCount"],

    clearProgress: (() => {
      set({ progress: null });
    }) satisfies AIStoreState["clearProgress"],

    clearCheckinProgress: (() => {
      set({ checkinProgress: null });
    }) satisfies AIStoreState["clearCheckinProgress"],

    minimizeSwitchSession: (() => {
      set((s) => (s.switchSession ? { switchSession: { ...s.switchSession, minimized: true } } : {}));
    }) satisfies AIStoreState["minimizeSwitchSession"],

    restoreSwitchSession: (() => {
      set((s) => (s.switchSession ? { switchSession: { ...s.switchSession, minimized: false } } : {}));
    }) satisfies AIStoreState["restoreSwitchSession"],

    dismissSwitchSession: (() => {
      set({ switchSession: null });
    }) satisfies AIStoreState["dismissSwitchSession"],

    dismissExternalDrift: ((platform) => {
      const key = platform.trim().toLowerCase();
      set((s) => {
        if (!s.externalDrifts[key]) return {};
        const next = { ...s.externalDrifts };
        delete next[key];
        return { externalDrifts: next };
      });
    }) satisfies AIStoreState["dismissExternalDrift"],
  };
}

function createCustomSwitchSessionActions(set: AISetState) {
  return {
    beginCustomSwitchSession: ((init) => {
      const plat = init.platform.trim().toLowerCase();
      const firstRunning = init.steps.find((s) => s.status === "running") ?? init.steps[0];
      set((s) => {
        const snap = s.platforms[plat];
        const card = s.overview?.platforms.find((p) => p.descriptor.id.toLowerCase() === plat);
        const platformLabel =
          init.platformLabel || snap?.descriptor.displayName || card?.descriptor.displayName || init.platform;
        return {
          switchSession: {
            taskId: init.taskId,
            platform: plat,
            platformLabel,
            accountId: init.accountId,
            accountLabel: init.accountLabel,
            trigger: "manual",
            minimized: false,
            status: "running",
            phase: firstRunning?.key ?? "prepare",
            message: firstRunning?.detail ?? firstRunning?.title,
            detail: firstRunning?.detail ?? firstRunning?.title,
            startedAtMs: Date.now(),
            steps: [...init.steps],
            customTitles: init.customTitles,
            customRetry: init.customRetry,
          },
        };
      });
    }) satisfies AIStoreState["beginCustomSwitchSession"],

    completeCustomSwitchSession: ((message, warning) => {
      set((s) => {
        const cur = s.switchSession;
        if (!cur) return {};
        return {
          switchSession: finalizeSwitchSessionSuccess(cur, {
            platform: cur.platform,
            accountId: cur.accountId,
            accountLabel: cur.accountLabel,
            operationId: cur.taskId,
            restarted: false,
            message,
            restartWarn: warning,
          }),
        };
      });
    }) satisfies AIStoreState["completeCustomSwitchSession"],

    failCustomSwitchSession: ((errMsg) => {
      set((s) => {
        const cur = s.switchSession;
        if (!cur) return {};
        return {
          switchSession: finalizeSwitchSessionFailure(cur, errMsg),
        };
      });
    }) satisfies AIStoreState["failCustomSwitchSession"],
  };
}

export function createSettingsAndUiSlice(
  backend: BackendClient,
  set: AISetState,
  get: AIGetState,
): Pick<AIStoreState, SettingsAndUiKeys> {
  return {
    ...createPlatformSettingsActions(backend, set, get),
    ...createWorkbenchUiActions(set, get),
    ...createCustomSwitchSessionActions(set),
  };
}
