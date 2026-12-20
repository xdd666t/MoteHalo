import { useEffect, useState } from "react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t } from "@motehalo/core-i18n";
import type { PricingState } from "@motehalo/ai-sdk";
import type { LoadUsageEventsOptions } from "./useUsageDataLoader";

interface UseUsageMutationsArgs {
  readonly env: AppEnvironment;
  readonly cleanPlatform: string;
  readonly tab: string;
  readonly isDashTab: boolean;
  readonly propCurrency: string;
  readonly propPricingMode: string;
  readonly propCurrencyInput?: string;
  readonly propPricingModeInput?: string;
  readonly targetVersion: number;
  readonly resetTargetAccount: string;
  readonly skipPropReloadRef: React.MutableRefObject<boolean>;
  readonly loadDashboard: (forceScan?: boolean) => Promise<void>;
  readonly loadEvents: (opts: LoadUsageEventsOptions) => Promise<void>;
  readonly loadPricing: () => Promise<void>;
  readonly setPricing: React.Dispatch<React.SetStateAction<PricingState | null>>;
  readonly onUpdateDisplayPrefs?: (patch: {
    readonly displayCurrency?: string;
    readonly pricingMode?: "standard" | "promo";
  }) => Promise<void>;
  readonly onAfterManualScan?: (platform: string) => void;
}

export function useUsageMutations({
  env,
  cleanPlatform,
  tab,
  isDashTab,
  propCurrency,
  propPricingMode,
  propCurrencyInput,
  propPricingModeInput,
  targetVersion,
  resetTargetAccount,
  skipPropReloadRef,
  loadDashboard,
  loadEvents,
  loadPricing,
  setPricing,
  onUpdateDisplayPrefs,
  onAfterManualScan,
}: UseUsageMutationsArgs) {
  const [recoveryScanning, setRecoveryScanning] = useState(false);
  const [refreshingPricing, setRefreshingPricing] = useState(false);
  const [resettingCalibration, setResettingCalibration] = useState(false);
  const [scanning, setScanning] = useState(false);
  const [optimisticCurrency, setOptimisticCurrency] = useState<string | null>(null);
  const [optimisticPricingMode, setOptimisticPricingMode] = useState<"standard" | "promo" | null>(null);

  useEffect(() => { setOptimisticCurrency(null); }, [propCurrencyInput, targetVersion]);
  useEffect(() => { setOptimisticPricingMode(null); }, [propPricingModeInput, targetVersion]);

  const currency = optimisticCurrency ?? propCurrency;
  const pricingMode = optimisticPricingMode ?? propPricingMode;

  const reloadCurrentTab = async () => {
    if (isDashTab) await loadDashboard(false);
    else await loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false });
    if (tab === "quota") await loadPricing();
  };

  const applyDisplayPrefUpdate = async (
    patch: { readonly displayCurrency?: string; readonly pricingMode?: "standard" | "promo" },
    rollback: () => void,
  ) => {
    try {
      if (onUpdateDisplayPrefs) {
        skipPropReloadRef.current = true;
        await onUpdateDisplayPrefs(patch);
      }
      await reloadCurrentTab();
    } catch {
      skipPropReloadRef.current = false;
      rollback();
    }
  };

  const handleManualScan = async () => {
    setScanning(true);
    try {
      await env.backend.call("ai.triggerUsageScan", { platform: cleanPlatform, forceReparse: true });
      if (isDashTab) await loadDashboard(true);
      else await loadEvents({ errorsOnly: tab === "errors", offset: 0, append: false, forceScan: true });
      onAfterManualScan?.(cleanPlatform);
    } finally {
      setScanning(false);
    }
  };

  const handleCancelRecoveryScan = () => {
    void env.backend.call("ai.cancelTask", { taskId: "usage_recovery" }).catch(() => {});
  };

  const handleTriggerRecoveryScan = async () => {
    setRecoveryScanning(true);
    try {
      const res = await env.backend.call("ai.runUsageRecoveryScan", { scope: cleanPlatform, forceReparse: true });
      if (res?.cancelled) {
        showMoteHaloToast(t("aiUsage:mutations.recoveryCancelled"));
        return;
      }
      await loadDashboard(true);
      onAfterManualScan?.(cleanPlatform);
      showMoteHaloToast(t("aiUsage:mutations.recoveryDone"));
    } catch (e) {
      showMoteHaloToast(t("aiUsage:mutations.recoveryFailed", { error: e instanceof Error ? e.message : String(e) }));
    } finally {
      setRecoveryScanning(false);
    }
  };

  const handleToggleCurrency = () => {
    const nextCurrency = currency === "USD" ? "CNY" : "USD";
    setOptimisticCurrency(nextCurrency);
    return applyDisplayPrefUpdate({ displayCurrency: nextCurrency }, () => setOptimisticCurrency(null));
  };

  const handleChangePricingMode = (mode: "standard" | "promo") => {
    setOptimisticPricingMode(mode);
    return applyDisplayPrefUpdate({ pricingMode: mode }, () => setOptimisticPricingMode(null));
  };

  const handleResetCalibration = async () => {
    if (!resetTargetAccount) return;
    setResettingCalibration(true);
    try {
      await env.backend.call("ai.resetUsageCalibration", { platform: cleanPlatform, accountKey: resetTargetAccount });
      await loadDashboard(false);
      onAfterManualScan?.(cleanPlatform);
      showMoteHaloToast(t("aiUsage:mutations.resetDone"));
    } catch (e) {
      showMoteHaloToast(t("aiUsage:mutations.resetFailed", { error: e instanceof Error ? e.message : String(e) }));
    } finally {
      setResettingCalibration(false);
    }
  };

  const handleRefreshPricing = async () => {
    setRefreshingPricing(true);
    try {
      const res = await env.backend.call("ai.refreshUsagePricing", { platform: cleanPlatform });
      if (res) setPricing(res);
      showMoteHaloToast(t("aiUsage:mutations.pricingUpdated"));
    } catch (e) {
      showMoteHaloToast(t("aiUsage:mutations.pricingFailed", { error: e instanceof Error ? e.message : String(e) }));
    } finally {
      setRefreshingPricing(false);
    }
  };

  return {
    currency,
    pricingMode,
    recoveryScanning,
    refreshingPricing,
    resettingCalibration,
    scanning,
    handleManualScan,
    handleCancelRecoveryScan,
    handleTriggerRecoveryScan,
    handleToggleCurrency,
    handleChangePricingMode,
    handleResetCalibration,
    handleRefreshPricing,
  };
}
