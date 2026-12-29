import type { CLIStatusItem } from "@motehalo/ai-sdk";
import { t } from "@motehalo/core-i18n";

export function isCliBusy(item: CLIStatusItem): boolean {
  if (item.installing) return true;
  return (
    item.installPhase === "checking" ||
    item.installPhase === "downloading" ||
    item.installPhase === "verifying" ||
    item.installPhase === "installing"
  );
}

export function needsCliAction(item: CLIStatusItem): boolean {
  return !item.available || !item.compatible || Boolean(item.updateAvailable);
}

export function formatCliBytes(bytes?: number): string {
  if (!bytes || !Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes < 1024) return `${bytes} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb.toFixed(0)} KB`;
  return `${(kb / 1024).toFixed(1)} MB`;
}

export function calcCliProgressPercent(item: CLIStatusItem): number {
  switch (item.installPhase) {
    case "checking":
      return 12;
    case "downloading":
      if (item.totalBytes && item.totalBytes > 0) {
        return Math.min(90, Math.max(12, Math.round(((item.receivedBytes ?? 0) * 78) / item.totalBytes) + 12));
      }
      return 38;
    case "verifying":
      return 92;
    case "installing":
      return 96;
    case "installed":
      return 100;
    default:
      return 0;
  }
}

export function formatCliSourceLabel(source?: string): string {
  switch (source) {
    case "npm":
    case "npm_native":
      return t("aiWorkbench:cliManager.sourceNpm");
    case "pnpm":
      return "pnpm";
    case "homebrew":
      return "Homebrew";
    case "scoop":
      return "Scoop";
    case "bun":
      return "Bun";
    case "volta":
      return "Volta";
    case "cargo":
      return "Cargo";
    case "motehalo_managed":
      return t("aiWorkbench:cliManager.sourceManaged");
    case "official_managed":
      return t("aiWorkbench:cliManager.sourceOfficial");
    case "override":
      return t("aiWorkbench:cliManager.sourceOverride");
    case "desktop_bundled":
      return t("aiWorkbench:cliManager.sourceBundled");
    case "local_bin":
    case "path":
    case "unix_path":
      return t("aiWorkbench:cliManager.sourceSystemPath");
    default:
      return source || t("aiWorkbench:cliManager.sourceUnknown");
  }
}

export function formatCliPhaseLabel(item: CLIStatusItem): string {
  switch (item.installPhase) {
    case "checking":
      return t("aiWorkbench:cliManager.phaseChecking");
    case "downloading":
      return item.targetVersion
        ? t("aiWorkbench:cliManager.phaseDownloadingVer", { version: item.targetVersion })
        : t("aiWorkbench:cliManager.phaseDownloading");
    case "verifying":
      return t("aiWorkbench:cliManager.phaseVerifying");
    case "installing":
      return item.installMethod === "package_manager"
        ? t("aiWorkbench:cliManager.phaseUpgradingPkg")
        : t("aiWorkbench:cliManager.phaseInstalling");
    default:
      return item.message || t("aiWorkbench:cliManager.phaseWorking");
  }
}

export function formatCliStrategyHint(item: CLIStatusItem): string {
  if (item.upgradeStrategy === "package_manager") {
    const tool = item.upgradeCommand?.split(/\s+/)[0] || "";
    return t("aiWorkbench:cliManager.strategyPkg", { tool: tool || "package manager" });
  }
  if (item.upgradeStrategy === "managed_direct") {
    return t("aiWorkbench:cliManager.strategyDirect");
  }
  return t("aiWorkbench:cliManager.strategyNone");
}

export function parseExpandedCliIds(raw: string | null | undefined): string[] {
  if (!raw) return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((x): x is string => typeof x === "string" && x.trim().length > 0);
  } catch {
    return [];
  }
}

export function formatCheckTime(tsMs?: number): string {
  if (!tsMs || !Number.isFinite(tsMs) || tsMs <= 0) return "";
  const d = new Date(tsMs);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${hh}:${mm}`;
}
