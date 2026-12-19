import { useCallback, useEffect, useRef, useState } from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import type { AccountUsagePref, AccountUsagePrefPatch } from "@motehalo/ai-sdk";

type UsageTraceKey = Parameters<AppEnvironment["traceManager"]["get"]>[0];
import type { HeatmapMetric } from "./components/UsageCharts";
import type { UsageDatePreset } from "./tabs/UsageOverviewTab";

const STORAGE_PREFIX = "motehalo.ai.usage_pref.v1:";

export function normalizeUsageTab(raw: string | undefined): string {
  const clean = (raw ?? "").trim().toLowerCase();
  if (clean === "pricing") return "quota";
  return clean || "overview";
}

export function normalizeUsagePreset(raw: string | undefined): UsageDatePreset {
  switch ((raw ?? "").trim()) {
    case "today":
    case "24h":
    case "yesterday":
    case "week":
    case "30d":
    case "all":
      return (raw ?? "").trim() as UsageDatePreset;
    default:
      return "weeklyQuota";
  }
}

export function normalizeHeatmapMetric(raw: string | undefined): HeatmapMetric {
  switch ((raw ?? "").trim().toLowerCase()) {
    case "requests":
      return "requests";
    case "cost":
      return "cost";
    default:
      return "tokens";
  }
}

export function normalizeAccountPrefKey(accountKey: string | undefined): string {
  const clean = (accountKey ?? "").trim().toLowerCase();
  return clean || "all";
}

export function usageLastAccountTraceKey(platform: string): UsageTraceKey {
  const clean = platform
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_-]/g, "_");
  return `ai.usage_last_account_${clean}` as UsageTraceKey;
}

export function usageEventQueryTraceKey(platform: string): UsageTraceKey {
  const clean = platform
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_-]/g, "_");
  return `ai.usage_event_query_${clean}` as UsageTraceKey;
}

export function clearCachedAccountUsagePrefs(): void {
  if (typeof window === "undefined" || !window.localStorage) return;
  try {
    const toRemove: string[] = [];
    for (let i = 0; i < window.localStorage.length; i += 1) {
      const k = window.localStorage.key(i);
      if (k && k.startsWith(STORAGE_PREFIX)) {
        toRemove.push(k);
      }
    }
    for (const k of toRemove) {
      window.localStorage.removeItem(k);
    }
  } catch {
    // 忽略存储清理异常
  }
}

export function defaultAccountUsagePref(platform: string, accountKey: string): AccountUsagePref {
  return {
    platform: platform.trim().toLowerCase(),
    accountKey: normalizeAccountPrefKey(accountKey),
    preset: "weeklyQuota",
    activeTab: "overview",
    heatmapMetric: "tokens",
    modelFilter: "",
    eventModel: "all",
    eventModelGroup: "",
    eventStatus: "all",
    updatedAt: 0,
  };
}

function normalizePrefObject(
  raw: Partial<AccountUsagePref> | null | undefined,
  platform: string,
  accountKey: string,
): AccountUsagePref {
  const base = defaultAccountUsagePref(platform, accountKey);
  if (!raw || typeof raw !== "object") return base;
  return {
    platform: (raw.platform ?? base.platform).trim().toLowerCase() || base.platform,
    accountKey: normalizeAccountPrefKey(raw.accountKey ?? base.accountKey),
    preset: normalizeUsagePreset(raw.preset),
    activeTab: normalizeUsageTab(raw.activeTab),
    heatmapMetric: normalizeHeatmapMetric(raw.heatmapMetric),
    modelFilter: (raw.modelFilter ?? "").trim(),
    eventModel: (raw.eventModel ?? "").trim() || "all",
    eventModelGroup: (raw.eventModelGroup ?? "").trim(),
    eventStatus: (raw.eventStatus ?? "").trim() || "all",
    updatedAt: typeof raw.updatedAt === "number" && Number.isFinite(raw.updatedAt) ? raw.updatedAt : 0,
  };
}

function storageKey(platform: string, accountKey: string): string {
  return `${STORAGE_PREFIX}${platform.trim().toLowerCase()}:${normalizeAccountPrefKey(accountKey)}`;
}

export function readCachedAccountUsagePref(platform: string, accountKey: string): AccountUsagePref | null {
  if (typeof window === "undefined" || !window.localStorage) return null;
  try {
    const raw = window.localStorage.getItem(storageKey(platform, accountKey));
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<AccountUsagePref>;
    return normalizePrefObject(parsed, platform, accountKey);
  } catch {
    return null;
  }
}

export function writeCachedAccountUsagePref(pref: AccountUsagePref): void {
  if (typeof window === "undefined" || !window.localStorage) return;
  try {
    window.localStorage.setItem(storageKey(pref.platform, pref.accountKey), JSON.stringify(pref));
  } catch {
    // 忽略隐私模式或配额限制
  }
}

export async function fetchAccountUsagePref(
  env: AppEnvironment,
  platform: string,
  accountKey: string,
): Promise<AccountUsagePref> {
  const cleanPlat = platform.trim().toLowerCase();
  const cleanAcc = normalizeAccountPrefKey(accountKey);
  const cached = readCachedAccountUsagePref(cleanPlat, cleanAcc);
  try {
    const res = await env.backend.call("ai.getAccountUsagePref", {
      platform: cleanPlat,
      accountKey: cleanAcc,
    });
    if (res && typeof res === "object" && (typeof res.preset === "string" || typeof res.activeTab === "string")) {
      const normalized = normalizePrefObject(res, cleanPlat, cleanAcc);
      if (normalized.updatedAt > 0 || !cached) {
        writeCachedAccountUsagePref(normalized);
        return normalized;
      }
      if (cached && cached.updatedAt > normalized.updatedAt) {
        return cached;
      }
      return normalized;
    }
  } catch {
    // 无后端方法时优雅回退本地缓存
  }
  return cached ?? defaultAccountUsagePref(cleanPlat, cleanAcc);
}

export async function saveAccountUsagePref(
  env: AppEnvironment,
  patch: AccountUsagePrefPatch,
): Promise<AccountUsagePref> {
  const cleanPlat = patch.platform.trim().toLowerCase();
  const cleanAcc = normalizeAccountPrefKey(patch.accountKey);
  const prev = readCachedAccountUsagePref(cleanPlat, cleanAcc) ?? defaultAccountUsagePref(cleanPlat, cleanAcc);
  const optimistic = normalizePrefObject(
    {
      ...prev,
      ...patch,
      platform: cleanPlat,
      accountKey: cleanAcc,
      updatedAt: Date.now(),
    },
    cleanPlat,
    cleanAcc,
  );
  writeCachedAccountUsagePref(optimistic);
  try {
    const res = await env.backend.call("ai.setAccountUsagePref", {
      ...patch,
      platform: cleanPlat,
      accountKey: cleanAcc,
    });
    if (res && typeof res === "object" && typeof res.preset === "string") {
      const saved = normalizePrefObject(res, cleanPlat, cleanAcc);
      writeCachedAccountUsagePref(saved);
      return saved;
    }
  } catch {
    // 保留本地乐观缓存
  }
  return optimistic;
}

export function parseUsagePrefsUpdatedEvent(payload: unknown): AccountUsagePref | null {
  if (!payload || typeof payload !== "object") return null;
  const obj = payload as Partial<AccountUsagePref>;
  if (typeof obj.platform !== "string" || !obj.platform.trim()) return null;
  const normalized = normalizePrefObject(obj, obj.platform, obj.accountKey ?? "all");
  writeCachedAccountUsagePref(normalized);
  return normalized;
}

export interface UseAccountUsagePrefControllerOptions {
  readonly env: AppEnvironment;
  readonly cleanPlatform: string;
  readonly initialAccountKey: string;
  readonly initialTab: string;
  readonly targetVersion: number;
  readonly onResetTarget?: () => void;
}

interface UsagePrefSetterBundle {
  readonly setTabState: React.Dispatch<React.SetStateAction<string>>;
  readonly setPresetState: React.Dispatch<React.SetStateAction<UsageDatePreset>>;
  readonly setHeatmapMetricState: React.Dispatch<React.SetStateAction<HeatmapMetric>>;
  readonly setModelFilterState: React.Dispatch<React.SetStateAction<string>>;
  readonly setEventModelState: React.Dispatch<React.SetStateAction<string>>;
  readonly setEventModelGroupState: React.Dispatch<React.SetStateAction<string>>;
  readonly setEventStatusState: React.Dispatch<React.SetStateAction<string>>;
  readonly setAccountKeyState: React.Dispatch<React.SetStateAction<string>>;
  readonly accountKeyRef: React.MutableRefObject<string>;
  readonly cleanPlatform: string;
  readonly env: AppEnvironment;
  readonly persistPref: (
    patch: Omit<AccountUsagePrefPatch, "platform" | "accountKey">,
    targetAcc?: string,
  ) => void;
  readonly hydrateAccountPref: (
    acc: string,
    opts: { restoreTab: boolean; forceTab?: string },
  ) => void;
}

function useUsagePrefMutators({
  setTabState,
  setPresetState,
  setHeatmapMetricState,
  setModelFilterState,
  setEventModelState,
  setEventModelGroupState,
  setEventStatusState,
  setAccountKeyState,
  accountKeyRef,
  cleanPlatform,
  env,
  persistPref,
  hydrateAccountPref,
}: UsagePrefSetterBundle) {
  const setTab = useCallback(
    (next: string) => {
      const normalized = normalizeUsageTab(next);
      setTabState(normalized);
      persistPref({ activeTab: normalized });
    },
    [persistPref, setTabState],
  );
  const setPreset = useCallback(
    (next: UsageDatePreset) => {
      const normalized = normalizeUsagePreset(next);
      setPresetState(normalized);
      persistPref({ preset: normalized });
    },
    [persistPref, setPresetState],
  );
  const setHeatmapMetric = useCallback(
    (next: HeatmapMetric) => {
      const normalized = normalizeHeatmapMetric(next);
      setHeatmapMetricState(normalized);
      persistPref({ heatmapMetric: normalized });
    },
    [persistPref, setHeatmapMetricState],
  );
  const setModelFilter = useCallback(
    (updater: string | ((prev: string) => string)) => {
      setModelFilterState((prev) => {
        const next = typeof updater === "function" ? updater(prev) : updater;
        persistPref({ modelFilter: next });
        return next;
      });
    },
    [persistPref, setModelFilterState],
  );
  const setEventModel = useCallback(
    (next: string) => {
      setEventModelState(next);
      setEventModelGroupState("");
      persistPref({ eventModel: next, eventModelGroup: "" });
    },
    [persistPref, setEventModelGroupState, setEventModelState],
  );
  const setEventModelGroup = useCallback(
    (next: string) => {
      setEventModelGroupState(next);
      persistPref({ eventModelGroup: next });
    },
    [persistPref, setEventModelGroupState],
  );
  const setEventStatus = useCallback(
    (next: string) => {
      setEventStatusState(next);
      persistPref({ eventStatus: next });
    },
    [persistPref, setEventStatusState],
  );
  const drillDownToModelGroup = useCallback(
    (nextTab: string, modelGroup?: string) => {
      const normalized = normalizeUsageTab(nextTab);
      setTabState(normalized);
      if (modelGroup) {
        setEventModelState("all");
        setEventModelGroupState(modelGroup);
        persistPref({ activeTab: normalized, eventModel: "all", eventModelGroup: modelGroup });
      } else {
        persistPref({ activeTab: normalized });
      }
    },
    [persistPref, setEventModelGroupState, setEventModelState, setTabState],
  );
  const handleChangeAccountInWindow = useCallback(
    (nextAcc: string) => {
      const cleanAcc = nextAcc.trim() || "all";
      setAccountKeyState(cleanAcc);
      accountKeyRef.current = cleanAcc;
      env.traceManager?.set(usageLastAccountTraceKey(cleanPlatform), cleanAcc);
      hydrateAccountPref(cleanAcc, { restoreTab: false });
    },
    [accountKeyRef, cleanPlatform, env.traceManager, hydrateAccountPref, setAccountKeyState],
  );
  const resetEventFilters = useCallback(() => {
    setEventModelState("all");
    setEventModelGroupState("");
    setEventStatusState("all");
    persistPref({ eventModel: "all", eventModelGroup: "", eventStatus: "all" });
    handleChangeAccountInWindow("all");
  }, [handleChangeAccountInWindow, persistPref, setEventModelGroupState, setEventModelState, setEventStatusState]);

  return {
    setTab,
    setPreset,
    setHeatmapMetric,
    setModelFilter,
    setEventModel,
    setEventModelGroup,
    setEventStatus,
    drillDownToModelGroup,
    handleChangeAccountInWindow,
    resetEventFilters,
  };
}

export function useAccountUsagePrefController({
  env,
  cleanPlatform,
  initialAccountKey,
  initialTab,
  targetVersion,
  onResetTarget,
}: UseAccountUsagePrefControllerOptions) {
  const prefSeqRef = useRef(0);
  const onResetTargetRef = useRef(onResetTarget);
  onResetTargetRef.current = onResetTarget;

  const resolveOpeningAccount = useCallback(
    (rawAcc: string) => {
      const explicit = rawAcc.trim();
      if (explicit) return explicit;
      const saved = env.traceManager?.get(usageLastAccountTraceKey(cleanPlatform))?.trim();
      return saved || "all";
    },
    [cleanPlatform, env.traceManager],
  );

  const initAcc = resolveOpeningAccount(initialAccountKey);
  const initCached = readCachedAccountUsagePref(cleanPlatform, initAcc);
  const explicitInitTab = (initialTab ?? "").trim().toLowerCase();

  const [accountKey, setAccountKeyState] = useState<string>(initAcc);
  const [tab, setTabState] = useState<string>(() =>
    explicitInitTab ? normalizeUsageTab(explicitInitTab) : normalizeUsageTab(initCached?.activeTab),
  );
  const [preset, setPresetState] = useState<UsageDatePreset>(() => normalizeUsagePreset(initCached?.preset));
  const [heatmapMetric, setHeatmapMetricState] = useState<HeatmapMetric>(() =>
    normalizeHeatmapMetric(initCached?.heatmapMetric),
  );
  const [modelFilter, setModelFilterState] = useState(() => initCached?.modelFilter ?? "");
  const [eventModel, setEventModelState] = useState(() => initCached?.eventModel || "all");
  const [eventModelGroup, setEventModelGroupState] = useState(() => initCached?.eventModelGroup ?? "");
  const [eventStatus, setEventStatusState] = useState(() => initCached?.eventStatus || "all");

  const accountKeyRef = useRef(accountKey);
  accountKeyRef.current = accountKey;

  const persistPref = useCallback(
    (patch: Omit<AccountUsagePrefPatch, "platform" | "accountKey">, targetAcc?: string) => {
      const acc = normalizeAccountPrefKey(targetAcc ?? accountKeyRef.current);
      void saveAccountUsagePref(env, { platform: cleanPlatform, accountKey: acc, ...patch });
    },
    [cleanPlatform, env],
  );

  const applyPrefToState = useCallback((pref: AccountUsagePref, opts: { restoreTab: boolean; forceTab?: string }) => {
    setPresetState(normalizeUsagePreset(pref.preset));
    setHeatmapMetricState(normalizeHeatmapMetric(pref.heatmapMetric));
    setModelFilterState(pref.modelFilter ?? "");
    setEventModelState(pref.eventModel || "all");
    setEventModelGroupState(pref.eventModelGroup ?? "");
    setEventStatusState(pref.eventStatus || "all");
    if (opts.forceTab) setTabState(normalizeUsageTab(opts.forceTab));
    else if (opts.restoreTab) setTabState(normalizeUsageTab(pref.activeTab));
  }, []);

  const hydrateAccountPref = useCallback(
    (acc: string, opts: { restoreTab: boolean; forceTab?: string }) => {
      const seq = ++prefSeqRef.current;
      const cached = readCachedAccountUsagePref(cleanPlatform, acc);
      applyPrefToState(cached ?? defaultAccountUsagePref(cleanPlatform, acc), opts);
      void fetchAccountUsagePref(env, cleanPlatform, acc).then((pref) => {
        if (seq !== prefSeqRef.current) return;
        applyPrefToState(pref, opts);
      });
    },
    [applyPrefToState, cleanPlatform, env],
  );

  useEffect(() => {
    const resolvedAcc = resolveOpeningAccount(initialAccountKey);
    const forcedTab = (initialTab ?? "").trim().toLowerCase();
    setAccountKeyState(resolvedAcc);
    accountKeyRef.current = resolvedAcc;
    env.traceManager?.set(usageLastAccountTraceKey(cleanPlatform), resolvedAcc);
    onResetTargetRef.current?.();
    hydrateAccountPref(resolvedAcc, { restoreTab: !forcedTab, forceTab: forcedTab || undefined });
  }, [cleanPlatform, env.traceManager, hydrateAccountPref, initialAccountKey, initialTab, resolveOpeningAccount, targetVersion]);

  useEffect(() => {
    if (typeof env.backend?.subscribe !== "function") return;
    const unsubUpdated = env.backend.subscribe("ai.usagePrefsUpdated", (payload) => {
      const pref = parseUsagePrefsUpdatedEvent(payload);
      if (!pref || pref.platform !== cleanPlatform) return;
      if (pref.accountKey === normalizeAccountPrefKey(accountKeyRef.current)) {
        applyPrefToState(pref, { restoreTab: true });
      }
    });
    const unsubReset = env.backend.subscribe("ai.usagePrefsReset", () => {
      clearCachedAccountUsagePrefs();
      hydrateAccountPref(accountKeyRef.current, { restoreTab: true });
    });
    return () => {
      unsubUpdated();
      unsubReset();
    };
  }, [applyPrefToState, cleanPlatform, env, hydrateAccountPref]);

  const mutators = useUsagePrefMutators({
    setTabState,
    setPresetState,
    setHeatmapMetricState,
    setModelFilterState,
    setEventModelState,
    setEventModelGroupState,
    setEventStatusState,
    setAccountKeyState,
    accountKeyRef,
    cleanPlatform,
    env,
    persistPref,
    hydrateAccountPref,
  });

  return {
    accountKey,
    tab,
    preset,
    heatmapMetric,
    modelFilter,
    eventModel,
    eventModelGroup,
    eventStatus,
    ...mutators,
  };
}
