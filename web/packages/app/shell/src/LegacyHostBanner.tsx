import React, { useEffect, useState } from "react";
import { AlertTriangle, FolderOpen, RefreshCw } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "./locales/zh-CN";

interface SiblingTarget {
  readonly exePath: string;
  readonly isWindows: boolean;
}

function resolveSiblingMoteHaloExe(cliPath: string): SiblingTarget | null {
  const clean = cliPath.trim();
  if (/[\\/]mote-cli\.exe$/i.test(clean)) {
    return {
      exePath: clean.replace(/mote-cli\.exe$/i, "MoteHalo.exe"),
      isWindows: true,
    };
  }
  if (/[\\/]mote-cli$/i.test(clean)) {
    return {
      exePath: clean.replace(/mote-cli$/i, "motehalo"),
      isWindows: false,
    };
  }
  return null;
}

export const LegacyHostBanner: React.FC = () => {
  useAppLocale();
  const env = useAppEnvironment();
  const [legacy, setLegacy] = useState(() => env.backend.isLegacyMoteHost());
  const [switching, setSwitching] = useState(false);

  useEffect(() => {
    setLegacy(env.backend.isLegacyMoteHost());
    return env.backend.subscribeLegacyHost(() => {
      setLegacy(env.backend.isLegacyMoteHost());
    });
  }, [env]);

  if (!legacy) return null;

  const openInstallFolder = async () => {
    try {
      const info = await env.backend.call("host.automationInfo", {});
      if (info?.cliPath) {
        await env.backend.call("host.showInFolder", { path: info.cliPath });
        return;
      }
      showMoteHaloToast(t("shell:legacyHost.launchFailed"));
    } catch {
      showMoteHaloToast(t("shell:legacyHost.launchFailed"));
    }
  };

  const handleSwitch = async () => {
    setSwitching(true);
    try {
      const info = await env.backend.call("host.automationInfo", {});
      const target = info?.cliPath ? resolveSiblingMoteHaloExe(info.cliPath) : null;
      if (!target) {
        await openInstallFolder();
        return;
      }
      if (!target.isWindows) {
        await env.backend.call("host.showInFolder", { path: target.exePath });
        showMoteHaloToast(t("shell:legacyHost.manualHint"));
        return;
      }
      await env.backend.call("host.openPath", { path: target.exePath });
    } catch {
      showMoteHaloToast(t("shell:legacyHost.launchFailed"));
      await openInstallFolder();
    } finally {
      setSwitching(false);
    }
  };

  return (
    <div
      role="status"
      data-testid="shell-legacy-host-banner"
      className="flex shrink-0 items-center justify-between gap-3 border-b px-4 py-2 text-[12px]"
      style={{
        backgroundColor: "color-mix(in srgb, var(--motehalo-warning) 12%, var(--motehalo-surface))",
        borderColor: "color-mix(in srgb, var(--motehalo-warning) 35%, var(--motehalo-border))",
        color: "var(--motehalo-text-primary)",
      }}
    >
      <div className="flex min-w-0 items-center gap-2">
        <AlertTriangle size={14} className="shrink-0" style={{ color: "var(--motehalo-warning)" }} />
        <span className="truncate">{t("shell:legacyHost.notice")}</span>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <button
          type="button"
          onClick={() => void openInstallFolder()}
          className="motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[7px] border px-2.5 text-[11.5px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
          style={{
            borderColor: "var(--motehalo-border)",
            backgroundColor: "var(--motehalo-surface)",
            color: "var(--motehalo-text-secondary)",
          }}
        >
          <FolderOpen size={12.5} />
          {t("shell:legacyHost.openDirBtn")}
        </button>
        <button
          type="button"
          disabled={switching}
          onClick={() => void handleSwitch()}
          className="motehalo-focus-ring inline-flex h-7 items-center gap-1 rounded-[7px] px-2.5 text-[11.5px] font-semibold cursor-pointer transition-opacity disabled:opacity-60"
          style={{
            backgroundColor: "var(--motehalo-accent)",
            color: "var(--motehalo-on-accent)",
          }}
        >
          <RefreshCw size={12.5} className={switching ? "animate-spin" : undefined} />
          {t("shell:legacyHost.switchBtn")}
        </button>
      </div>
    </div>
  );
};
