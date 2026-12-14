import type { BackendClient } from "@mote/app-desktop-ipc";
import {
  DefaultAccountTabFilterState,
  applyConfigPresetSelection,
  buildDeletedConfigPreset,
  buildSavedConfigPreset,
} from "../filters";
import type { AIStoreState, AIViewMode } from "./aiStoreTypes";
import { applyGlobalSettingsToState, applyPlatformSnapshot, type AIGetState, type AISetState } from "./aiStoreHelpers";

type SettingsAndUiKeys =
  | "updateGlobalSettings"
  | "updatePlatformQuotaStrategy"
  | "togglePrivacyMode"
  | "updatePlatformSettings"
  | "dryRunAutoSwitch"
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
  | "clearProgress"
  | "clearCheckinProgress";

export function createSettingsAndUiSlice(
  backend: BackendClient,
  set: AISetState,
  get: AIGetState,
): Pick<AIStoreState, SettingsAndUiKeys> {
  return {
    async updateGlobalSettings(next) {
      const saved = await backend.call("ai.updateGlobalSettings", next);
      applyGlobalSettingsToState(set, saved);
      void get().loadOverview();
      return saved;
    },

    async updatePlatformQuotaStrategy(platform, update) {
      const saved = await backend.call("ai.updatePlatformQuotaStrategy", {
        platform,
        ...update,
      });
      applyGlobalSettingsToState(set, saved);
      return saved;
    },

    async togglePrivacyMode() {
      const st = get();
      const current = st.overview?.globalSettings ?? Object.values(st.platforms)[0]?.globalSettings;
      if (!current) return false;
      const nextVal = !current.privacyMode;
      await st.updateGlobalSettings({ ...current, privacyMode: nextVal });
      return nextVal;
    },

    async updatePlatformSettings(platform, settings) {
      const res = await backend.call("ai.updatePlatformSettings", {
        platform: platform.trim().toLowerCase(),
        settings,
      });
      return applyPlatformSnapshot(set, res);
    },

    async dryRunAutoSwitch(platform) {
      return await backend.call("ai.dryRunAutoSwitch", { platform: platform.trim().toLowerCase() });
    },

    async setAccountProxy(platform, accountId, binding) {
      const res = await backend.call("ai.setAccountProxy", {
        platform: platform.trim().toLowerCase(),
        accountId,
        binding,
      });
      return applyPlatformSnapshot(set, res);
    },

    async setAccountFingerprint(platform, accountId, profileId) {
      const res = await backend.call("ai.setAccountFingerprint", {
        platform: platform.trim().toLowerCase(),
        accountId,
        profileId,
      });
      return applyPlatformSnapshot(set, res);
    },

    setViewMode(mode) {
      set({ viewMode: mode });
    },

    cycleViewMode() {
      const cur = get().viewMode;
      const next: AIViewMode = cur === "grid" ? "compact" : cur === "compact" ? "list" : "grid";
      set({ viewMode: next });
      return next;
    },

    setCurrentFirst(enabled) {
      set({ currentFirst: enabled });
    },

    setPlatformSubTab(platform, tab) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ platformSubTabs: { ...s.platformSubTabs, [key]: tab } }));
    },

    setTabFilter(platform, filter) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: filter } }));
    },

    resetTabFilter(platform) {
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
    },

    selectConfigPreset(platform, presetId) {
      const key = platform.trim().toLowerCase();
      const st = get();
      const cur = st.tabFilters[key] ?? DefaultAccountTabFilterState;
      const { nextFilter, nextCurrentFirst } = applyConfigPresetSelection(cur, presetId, st.currentFirst);
      set((s) => ({
        currentFirst: nextCurrentFirst,
        tabFilters: { ...s.tabFilters, [key]: nextFilter },
      }));
      return nextFilter;
    },

    saveConfigPreset(platform, name, overwriteId) {
      const key = platform.trim().toLowerCase();
      const st = get();
      const cur = st.tabFilters[key] ?? DefaultAccountTabFilterState;
      const next = buildSavedConfigPreset(cur, st.currentFirst, name, overwriteId);
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: next } }));
      return next;
    },

    deleteConfigPreset(platform, presetId) {
      const key = platform.trim().toLowerCase();
      const cur = get().tabFilters[key] ?? DefaultAccountTabFilterState;
      const next = buildDeletedConfigPreset(cur, presetId);
      set((s) => ({ tabFilters: { ...s.tabFilters, [key]: next } }));
      return next;
    },

    toggleSelectAccount(platform, id) {
      const key = platform.trim().toLowerCase();
      set((s) => {
        const cur = s.selectedIds[key] ?? [];
        const next = cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id];
        return { selectedIds: { ...s.selectedIds, [key]: next } };
      });
    },

    selectAllAccounts(platform, ids) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ selectedIds: { ...s.selectedIds, [key]: [...ids] } }));
    },

    clearSelection(platform) {
      const key = platform.trim().toLowerCase();
      set((s) => ({ selectedIds: { ...s.selectedIds, [key]: [] } }));
    },

    openDialog(dialog) {
      set({ activeDialog: dialog });
    },

    closeDialog() {
      set({ activeDialog: null });
    },

    clearProgress() {
      set({ progress: null });
    },

    clearCheckinProgress() {
      set({ checkinProgress: null });
    },
  };
}
